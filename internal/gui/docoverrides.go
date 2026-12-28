package gui

// Overrides mode for the generic kinds whose loaders read extends (spec
// 19): a portfolio assumptions or strategy file that extends another opens
// as the liability files do (readOverrides): its effective values, the
// base's as seen from it, the fields it sets itself, the numbers it scales
// or adds to ({times: x}, {plus: x}) and the file of the chain each
// inherited field comes from. A save writes only the fields it sets, an
// operator as the operator, under its extends.

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// overrideKinds are the generic kinds read in overrides mode, with the
// keys of their files whose values are paths.
var overrideKinds = map[docKind][]string{
	docPortfolio:       nil,
	docAssetClass:      nil,
	docPortfolioStress: nil,
	docStrategy:        assets.StrategyPathKeys,
	// A financials override (a sensitivity's, extending the run's): its
	// page draws what it sets against the base's (SN1b §3.5). Only a
	// sensitivity's: any other financials file that extends another opens
	// and saves as it always has (overridesMode).
	docFinancials: nil,
}

// overridesMode reports whether a file of kind opens in overrides mode
// when it extends another: an overrideKinds kind, and for financials only
// a sensitivity's override (the projection page and the loans widget
// save the run's own financials file by its values).
func (s *Server) overridesMode(kind docKind, path string) bool {
	if _, ok := overrideKinds[kind]; !ok {
		return false
	}
	return kind != docFinancials || s.sensitivityAssetFile(kind, path)
}

// genericOverrides reads a file of kind that extends another.
func genericOverrides(files Files, sch documentSchema, path string, raw []byte) (*overrideView, error) {
	opts := assets.FileOptions(overrideKinds[sch.Kind], nil)
	doc, chain, _, err := yamlx.LoadMergedWith(path, opts)
	if err != nil {
		return nil, err
	}
	text, _ := doc.Canonical()
	values, err := parseGeneric(sch.Fields, text)
	if err != nil {
		return nil, err
	}
	child, _, err := yamlx.ParseFile(path)
	if err != nil {
		return nil, err
	}
	ext, err := yamlx.Extends(child)
	if err != nil {
		return nil, err
	}
	basePath, _ := filepath.Abs(yamlx.Rel(path, ext))
	baseValues, err := genericBase(sch, basePath, filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	var own map[string]any
	if err := yamlx.Unmarshal(raw, &own); err != nil {
		return nil, err
	}
	if own == nil {
		own = map[string]any{}
	}
	view := &overrideView{values: values, baseValues: baseValues, overrides: []string{}, operators: map[string]fieldOp{}, extends: ext, extendsPath: basePath, chain: chain,
		sources: map[string]string{}}
	for _, f := range sch.Fields {
		if childSets(own, f.Key) {
			view.overrides = append(view.overrides, f.Key)
		}
		if op, ok := operatorIn(own, f); ok {
			view.operators[f.Key] = op
		}
	}
	for _, b := range chain[1:] {
		m := yamlTop(files, b)
		for _, f := range sch.Fields {
			if _, ok := view.sources[f.Key]; !ok && m != nil && childSets(m, f.Key) {
				view.sources[f.Key] = filepath.Base(b)
			}
		}
	}
	return view, nil
}

// genericBase are the values of the file at basePath (its chain merged),
// as seen from a file in dir that extends it: its path keys rewritten to
// dir.
func genericBase(sch documentSchema, basePath, dir string) (map[string]any, error) {
	opts := assets.FileOptions(overrideKinds[sch.Kind], nil)
	bdoc, _, _, err := yamlx.LoadMergedWith(basePath, opts)
	if err != nil {
		return nil, err
	}
	yamlx.RewritePaths(bdoc, opts.PathKeys, filepath.Dir(basePath), dir)
	btext, _ := bdoc.Canonical()
	return parseGeneric(sch.Fields, btext)
}

// operatorIn is the operator a file's own keys give a field that takes one.
func operatorIn(own map[string]any, f assumptionField) (fieldOp, bool) {
	if !f.Operator {
		return fieldOp{}, false
	}
	v, ok := lookup(own, f.Key)
	m, isMap := v.(map[string]any)
	if !ok || !isMap || len(m) != 1 {
		return fieldOp{}, false
	}
	for k, x := range m {
		if n, err := num(x); (k == yamlx.TimesKey || k == yamlx.PlusKey) && err == nil {
			return fieldOp{Op: k, Operand: n}, true
		}
	}
	return fieldOp{}, false
}

// ownValues are the values a save in overrides mode writes: only the
// fields the file sets, an operator as the value {op: operand} (a varying
// field's one rule), every other field nil.
func ownValues(sch documentSchema, req docReq) (map[string]any, error) {
	set := setOf(req.Overrides)
	out := map[string]any{}
	for _, f := range sch.Fields {
		if !set[f.Key] {
			out[f.Key] = nil
			continue
		}
		op, ok := req.Operators[f.Key]
		if !ok {
			out[f.Key] = req.Values[f.Key]
			continue
		}
		if !f.Operator || op.Op != yamlx.TimesKey && op.Op != yamlx.PlusKey {
			return nil, fmt.Errorf("%s cannot be scaled or added to", f.Key)
		}
		v := map[string]any{op.Op: op.Operand}
		if isVarying(f.Kind) {
			out[f.Key] = []any{map[string]any{"when": map[string]any{}, "value": v}}
		} else {
			out[f.Key] = v
		}
	}
	return out, nil
}

// withExtends is a whole file's text with extends: base written under its
// format_version (or at its top).
func withExtends(text []byte, base, dir string) []byte {
	line := yamlx.ExtendsKey + ": " + yamlString(relTo(dir, base)) + "\n"
	s := string(text)
	if i := strings.Index(s, "\n"+yamlx.FormatVersionKey+":"); i >= 0 {
		end := i + 1 + strings.Index(s[i+1:], "\n") + 1
		return []byte(s[:end] + line + s[end:])
	}
	return []byte(line + s)
}

// loadAllPortfoliosDoc opens a sensitivity's all-portfolios file: the
// values it sets (an operator as its operand), every other field nil (each
// portfolio's own), and the fields it sets as Overrides, as loadAllLinesDoc
// does for lines.
func (s *Server) loadAllPortfoliosDoc(path string) (*docResp, error) {
	sch, err := schemaFor(docPortfolioStress)
	if err != nil {
		return nil, err
	}
	resp := &docResp{Kind: docPortfolioStress, Path: path, Errors: []string{}, Messages: []message{}, Version: 1, Current: upgrade.Current(upgrade.KindPortfolio), AllLines: true, Overrides: []string{}, Operators: map[string]fieldOp{}}
	raw, exists, err := readDoc(s.files(), path)
	if err != nil {
		return nil, err
	}
	resp.Exists = exists
	own := map[string]any{}
	if exists {
		if v, err := yamlx.Version(raw); err == nil {
			resp.Version = v
		}
		if err := yamlx.Unmarshal(raw, &own); err != nil {
			return nil, fmt.Errorf("cannot read %s as portfolio assumptions: %w", path, err)
		}
		if own == nil {
			own = map[string]any{}
		}
		if tree, _, err := yamlx.ParseFile(path); err == nil {
			raw, _ = yamlx.OperandsOnly(tree).Canonical()
		}
	}
	values, err := parseGeneric(sch.Fields, raw)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s as portfolio assumptions: %w", path, err)
	}
	for _, f := range sch.Fields {
		if childSets(own, f.Key) {
			resp.Overrides = append(resp.Overrides, f.Key)
			if op, ok := operatorIn(own, f); ok {
				resp.Operators[f.Key] = op
			}
		} else {
			values[f.Key] = nil
		}
	}
	resp.Values = jsonRoundMap(values)
	s.addAllPortfoliosBase(resp, sch)
	if exists {
		resp.addErr(s.checkAllPortfolios(path))
	}
	return resp, nil
}

// checkAllPortfolios checks an all-portfolios file as a sensitivity reads
// it: merged over each of the model's portfolios' assumptions (no extends
// of its own).
func (s *Server) checkAllPortfolios(path string) error {
	doc, _, err := yamlx.ReadLayer(path, yamlx.Options{Operators: true})
	if err != nil {
		return err
	}
	if err := runner.CheckAllPortfoliosFile(path, doc); err != nil {
		return err
	}
	model := s.modelPath()
	if model == "" {
		return nil
	}
	ps, _, _ := modelAssets(s.files(), model)
	var errs []error
	for _, p := range ps {
		if p.Assumptions == "" {
			continue
		}
		if err := assets.CheckLayers(portfolioSpec(filepath.Dir(model), p, resolve(filepath.Dir(model), p.Assumptions)), []yamlx.Layer{{Path: path}}); err != nil {
			errs = append(errs, fmt.Errorf("over portfolio %s: %w", p.Name, err))
		}
	}
	// A key no class of the portfolios the run selects takes, as the run
	// says (SN1b §2.4).
	if err := assets.CheckTaken(path, s.stressScope("", true), doc); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// checkPortfolioOverride checks a sensitivity's portfolio override as a
// run reads it: over each portfolio it reaches (stressScope), its chain
// down to the portfolio's file merged over that file and every class's
// (runner.PortfolioOverrideLayers); else the file alone, as portfolio keys
// and class keys together: so too a file only sensitivities another
// projection does not run name, which no run reads. An error names its
// portfolio and use (stressUse.where).
// The file is read at path, in the place of the model's file as.
func (s *Server) checkPortfolioOverride(as, path string) error {
	uses, named := s.stressUses(as)
	var scope []assets.PortfolioSpec
	if len(uses) > 0 || !named {
		scope = s.stressScopeOf(as, false, usedPortfolios(uses))
	}
	if len(scope) == 0 {
		var v any
		_, err := yamlx.LoadWith(path, yamlx.Options{Operators: true}, &v)
		return err
	}
	var errs []error
	for _, p := range scope {
		layers, err := runner.PortfolioOverrideLayers(path, p.Assumptions)
		if err == nil {
			err = assets.CheckLayers(p, layers)
		}
		if err != nil {
			use := stressUse{portfolio: p.Name, runs: true}
			if i := slices.IndexFunc(uses, func(u stressUse) bool { return u.portfolio == p.Name }); i >= 0 {
				use = uses[i]
			}
			errs = append(errs, fmt.Errorf("%s: %w", use.where(), err))
		}
	}
	return errors.Join(errs...)
}

// withMapRemovals writes null for entries missing from an edited map. Maps
// merge key by key, unlike lists, so leaving an entry out would inherit it
// again. The base is already merged through its full extends chain.
func withMapRemovals(text string, base *yamlx.Node) string {
	if base == nil || base.Kind != yamlx.MapNode {
		return text
	}
	var field yaml.MapSlice
	if err := yamlx.Unmarshal([]byte("field:"+text+"\n"), &field, yaml.UseOrderedMap()); err != nil || len(field) != 1 {
		return text
	}
	m, ok := plain(field[0].Value).(map[string]any)
	if !ok || !removeMissingMapKeys(m, base) {
		return text
	}
	return " " + flow(m)
}

func removeMissingMapKeys(m map[string]any, base *yamlx.Node) bool {
	changed := false
	for i, key := range base.Keys {
		v, found := m[key]
		if !found {
			m[key] = nil
			changed = true
		} else if nested, ok := v.(map[string]any); ok && base.Values[i].Kind == yamlx.MapNode {
			if removeMissingMapKeys(nested, base.Values[i]) {
				changed = true
			}
		}
	}
	return changed
}

// liabilityMapRemoval reports whether a liability field's value is a map
// the page shows whole, so a part it leaves out is removed from the base's
// (withMapRemovals): a rate's part on Default is its blank, never the
// base's part.
func liabilityMapRemoval(f assumptionField) bool {
	return f.Kind == kindMap || f.Kind == kindVItemList || f.Kind == kindVRate
}

// wholeRate is a rate's text (emitField's) as a one-rule list, which replaces
// a product's whole, as the map kinds are: in a template, and in an
// every-product file for a rate read whole or one it gives as rules.
func wholeRate(f assumptionField, text, ind string) string {
	m, ok := strings.CutPrefix(text, " {")
	if !ok || f.Kind != kindVRate {
		return text
	}
	if strings.HasPrefix(m, "from_") { // read whole, a rule of its own
		return "\n" + ind + "  - {" + m
	}
	return "\n" + ind + "  - {value: {" + m + "}"
}

// leftAsOpened are the values an every-product file (raw) sets that the
// page left as it opened, by field, as the file has them.
func (s *Server) leftAsOpened(req docReq, raw []byte) (map[string]any, error) {
	own, err := ownMap(raw)
	if err != nil {
		return nil, nil
	}
	d, err := s.loadAllLinesDoc(req.Path)
	if err != nil {
		return nil, err
	}
	left := map[string]any{}
	for _, f := range assumptionFields {
		v, _ := lookup(own, f.Key)
		if v == nil || !slices.Contains(req.Overrides, f.Key) || slices.Contains(req.Blanked, f.Key) {
			continue
		}
		opNow, isOp := req.Operators[f.Key]
		opWas, wasOp := d.Operators[f.Key]
		if isOp == wasOp && (!isOp || opNow == opWas) && sameValue(jsonRound(d.Values[f.Key]), jsonRound(req.Values[f.Key])) {
			left[f.Key] = v
		}
	}
	return left, nil
}

// emitAllLinesOver is an every-product save's text over the file (raw),
// each value the page left as it opened written as the file has it: a map
// stays merged over each product's, an operator an operator. Only a value
// changed on the page is written anew (partsText), and only one can be
// refused.
func (s *Server) emitAllLinesOver(req docReq, raw []byte, values map[string]any, dir string) ([]byte, error) {
	left, err := s.leftAsOpened(req, raw)
	if err != nil {
		return nil, err
	}
	set := setOf(req.Overrides)
	text, err := emitAllLines(values, set, req.Operators, dir, rulesKept(raw))
	if err != nil {
		// (A part of a rate alone, {spread: 0.01}, is no value the page
		// could write.)
		for key := range left {
			delete(set, key)
		}
		if text, err = emitAllLines(values, set, req.Operators, dir, rulesKept(raw)); err != nil {
			return nil, err
		}
	}
	now := parsedDoc(text)
	var p *yamlx.Patch
	for _, key := range slices.Sorted(maps.Keys(left)) {
		v := left[key]
		if w, _ := lookup(now, key); sameValue(jsonRound(plain(v)), jsonRound(plain(w))) {
			continue
		}
		if p == nil {
			if p, err = yamlx.NewPatch(text); err != nil {
				return nil, err
			}
		}
		if err := p.Set(key, func(string) string { return " " + flow(v) }, nil); err != nil {
			return nil, err
		}
	}
	if p == nil {
		return text, nil
	}
	return p.Bytes(), nil
}

// mergedPart is a block or rate an every-product file gives as a map with a
// setting left out: the page shows it on Default, and each product runs its
// own. None are the products that have no such block, and are not changed
// (runner.PartsAbsent); Need the settings that would add it, by their labels.
type mergedPart struct {
	Key   string   `json:"key"`
	Label string   `json:"label"`
	None  []string `json:"none,omitempty"`
	Need  []string `json:"need,omitempty"`
	// Left are the settings the file leaves to each product
	// (assumptions.PartsLeft).
	Left []string `json:"left,omitempty"`
}

// mergedParts are the merged parts of the every-product file at path (raw).
func (s *Server) mergedParts(path string, raw []byte) []mergedPart {
	doc, err := yamlx.ParseText(raw, "")
	if err != nil {
		return nil
	}
	var out []mergedPart
	for _, f := range assumptionFields {
		n := doc.At(f.Key)
		if !partKinds[f.Kind] || n == nil || n.Kind != yamlx.MapNode || yamlx.IsOperator(n) || n.Get("from_inforce") != nil || n.Get("from_table") != nil {
			continue
		}
		if left := assumptions.PartsLeft(f.Key, n); len(left) > 0 {
			out = append(out, mergedPart{Key: f.Key, Label: inputLabel(f.Key), Left: left})
		}
	}
	if len(out) == 0 {
		return nil
	}
	lines, overrides := s.everyProduct(path)
	none, _ := runner.PartsAbsent(path, lines, overrides) // (a file that does not load is said by its errors)
	for i := range out {
		if out[i].None = none[out[i].Key]; out[i].None != nil {
			for _, k := range assumptions.RulesLeft(out[i].Key, doc.At(out[i].Key)) {
				out[i].Need = append(out[i].Need, partLabel(out[i].Key, k))
			}
		}
	}
	return out
}

// blanksReverted are the fields the file holds blank (key: ~) that the save no
// longer sets: Base picked, the key goes, though its value reads as none before
// and after.
func blanksReverted(sch documentSchema, req docReq, raw []byte) map[string]bool {
	set, own, out := setOf(req.Overrides), parsedDoc(raw), map[string]bool{}
	for _, f := range sch.Fields {
		if v, present := lookup(own, f.Key); present && v == nil && !set[f.Key] {
			out[f.Key] = true
		}
	}
	return out
}

// assetRemovalOverrides writes an explicitly blank override as null. For a map
// (a strategy's allocation, the earned rate by product) it also writes the
// removed entries as nulls.
// Unchanged overrides keep their on-disk form in patch mode.
func (s *Server) assetRemovalOverrides(sch documentSchema, req docReq, raw []byte, own map[string]any) (unedited map[string]bool) {
	base, _, _, _ := yamlx.LoadMergedWith(req.Extends, assets.FileOptions(overrideKinds[sch.Kind], nil))
	set := setOf(req.Overrides)
	unedited = map[string]bool{}
	var old *overrideView
	if !req.Rewrite && yamlx.HasExtends(raw) {
		old, _ = genericOverrides(s.files(), sch, req.Path, raw)
	}
	var was map[string]bool
	if old != nil {
		was = setOf(old.overrides)
	}
	for _, f := range sch.Fields {
		k := f.Key
		if !set[k] {
			continue
		}
		if _, op := req.Operators[k]; op {
			continue
		}
		b := base.At(k)
		// Only fields with an advertised blank behavior are removed
		// this way. A blank is not a new choice for a required field.
		blank := blankValue(own[k]) && (f.Blank != "" || f.BlankDefault != nil)
		allocation := f.Kind == kindMap
		if !blank && !allocation {
			continue
		}
		if was[k] && sameValue(jsonRound(old.values[k]), req.Values[k]) {
			if _, wasOp := old.operators[k]; !wasOp {
				unedited[k] = true
			}
		}
		if blank && (b != nil || was[k] && old.values[k] == nil) {
			own[k] = rawYAML{nil}
			continue
		}
		if m, ok := own[k].(map[string]any); allocation && ok && b != nil && b.Kind == yamlx.MapNode {
			// Round to an independent copy, leaving the request's page
			// values intact.
			m, _ = jsonRound(m).(map[string]any)
			if m != nil && removeMissingMapKeys(m, b) {
				own[k] = rawYAML{m}
			}
		}
	}
	return unedited
}

// ownMapText is how a file over a base writes a map kind's one value for
// every policy (no condition): plainly, never as a one-rule list, when
// that says the same once merged over the base's value (base, nil when
// the base sets none). With no base value, the map as the kind writes
// it; over a base map, the parts that differ from the base's and those
// the file held as its own when the session first found it on disk
// (first), as the kind writes them (ownParts: the file merges a map into
// the base's key by key, within maps too, so another part kept the same
// stays the base's: it is never written as the file's own). ok is false when the plain form cannot say the value: the
// kind cannot write it, the base's value is not a map, the value leaves
// out or blanks a part the base has (a merge would keep it), nothing
// differs, or the file held the key then as something other than a map.
func ownMapText(kind string, v any, base *yamlx.Node, first firstValue, dir string) (string, bool) {
	m, ok := jsonRound(v).(map[string]any)
	if !ok || len(m) == 0 {
		return "", false
	}
	// The parts the file held as its own when the session first found it
	// on disk stay its own, at the base's value too (a pin); a value it
	// held then that was not a map (rules) is written as before.
	var fm map[string]any
	if first.has {
		if fm, ok = jsonRound(plain(first.v)).(map[string]any); !ok {
			return "", false
		}
	}
	s, err := emitValue(kind, v, dir)
	if err != nil {
		return "", false
	}
	if base == nil {
		return " " + s, true
	}
	var b any
	if base.Decode(&b) != nil {
		return "", false
	}
	bm, ok := jsonRound(plain(b)).(map[string]any)
	if !ok && fm != nil {
		return " " + s, true // replaces the base's rules whole, as it did
	}
	if !ok || !covers(m, bm) {
		return "", false
	}
	// The parts as the kind writes them, in its order, less the base's.
	var written yaml.MapSlice
	if yamlx.Unmarshal([]byte("v: "+s), &written, yaml.UseOrderedMap()) != nil || len(written) != 1 {
		return "", false
	}
	parts, ok := written[0].Value.(yaml.MapSlice)
	if !ok {
		return "", false
	}
	own := ownParts(parts, bm, fm)
	if own == "" {
		return "", false
	}
	return " " + own, true
}

// withoutInherited takes out of a block the save wrote whole (keys: the
// fields it wrote) the settings base sets to the same and first, the file
// as the session found it, does not have: a rider's page sends every
// setting, and those it only shows, or shows at the base's value again,
// stay the base's.
func withoutInherited(was map[string]any, text []byte, keys []string, base *yamlx.Node) ([]byte, error) {
	now := parsedDoc(text)
	var drop []string
	var walk func(key string, was, now, base map[string]any)
	walk = func(key string, was, now, base map[string]any) {
		for _, k := range slices.Sorted(maps.Keys(now)) {
			b, inherited := base[k]
			if !inherited {
				continue
			}
			w, own := was[k]
			if !own && sameValue(jsonRound(plain(now[k])), jsonRound(plain(b))) {
				drop = append(drop, key+"."+k)
				continue
			}
			x, ok := w.(map[string]any)
			y, ok2 := now[k].(map[string]any)
			z, ok3 := b.(map[string]any)
			if (ok || !own) && ok2 && ok3 {
				walk(key+"."+k, x, y, z) // merged setting by setting within too
			}
		}
	}
	for _, key := range keys {
		n := base.At(key)
		if n == nil || n.Kind != yamlx.MapNode {
			continue
		}
		w, _ := lookup(was, key)
		x, ok := w.(map[string]any)
		v, _ := lookup(now, key)
		y, ok2 := v.(map[string]any)
		var b any
		if !ok || !ok2 || n.Decode(&b) != nil {
			continue
		}
		if z, ok := plain(b).(map[string]any); ok {
			walk(key, x, y, z)
		}
	}
	if len(drop) == 0 {
		return text, nil
	}
	p, err := yamlx.NewPatch(text)
	if err != nil {
		return nil, err
	}
	for _, key := range drop {
		if err := p.Delete(key); err != nil {
			return nil, err
		}
	}
	return p.Bytes(), nil
}

// ownParts are the parts of a map as the kind writes it (parts, in its
// order) that a file over base writes: those that differ from base's and
// those it held as its own at first (first, nil for none), within a map
// the base also has a map for part by part (the file's map merges into
// the base's key by key, at every depth), so a part kept the same stays
// the base's. "" when there are none.
func ownParts(parts yaml.MapSlice, base, first map[string]any) string {
	var own []string
	for _, it := range parts {
		k := fmt.Sprint(it.Key)
		f, held := first[k]
		sub, isMap := it.Value.(yaml.MapSlice)
		bsub, baseMap := base[k].(map[string]any)
		fsub, firstMap := f.(map[string]any)
		if isMap && baseMap && (!held || firstMap) {
			if x := ownParts(sub, bsub, fsub); x != "" {
				own = append(own, k+": "+x)
			}
			continue
		}
		if held || !sameValue(jsonRound(plain(it.Value)), base[k]) {
			own = append(own, k+": "+flowOrdered(it.Value))
		}
	}
	if len(own) == 0 {
		return ""
	}
	return "{" + strings.Join(own, ", ") + "}"
}

// flowOrdered writes a value decoded in order (yaml.MapSlice) in flow
// style, its maps' keys in that order.
func flowOrdered(v any) string {
	switch x := v.(type) {
	case yaml.MapSlice:
		parts := make([]string, len(x))
		for i, it := range x {
			parts[i] = fmt.Sprint(it.Key) + ": " + flowOrdered(it.Value)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = flowOrdered(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return flow(v)
}

// covers reports whether v gives every part base has (maps within maps
// too), none of them blank: merged over base, v is then v itself.
func covers(v, base map[string]any) bool {
	for k, b := range base {
		x, ok := v[k]
		if !ok || x == nil {
			return false
		}
		if bm, ok := b.(map[string]any); ok {
			xm, ok := x.(map[string]any)
			if !ok || !covers(xm, bm) {
				return false
			}
		}
	}
	return true
}

// firstValue is a key's value in the file as the session first found it
// on disk (firstOwn), and whether the file held it.
type firstValue struct {
	v   any
	has bool
}

// firstAt is key's firstValue in own.
func firstAt(own map[string]any, key string) firstValue {
	v, ok := lookup(own, key)
	return firstValue{v, ok}
}
