package gui

// What a sensitivity's save writes (SN1a §1,
// SN1a_what_a_sensitivity_writes, P6): the save decides what is the
// file's own, not the click. Before a sensitivity's file is written (one
// product's override, a file the run's sensitivities name for a line; or
// an every-product file), leaveOut drops from the request's overrides:
//
//   - on one product, a key whose value equals the base's, compared after
//     the loader's normalization (the value as the file would write it);
//     a blank is kept (key: ~ where the base has none still writes the
//     block it sits in);
//   - an operator equal to its identity ({times: 1}, {plus: 0}).
//
// Any other file over a base (a product's own file extending another, a
// template's user) is saved as before.
//
// The asset side's sensitivity files take the same rule (SN1b §1,
// leaveOutAsset): a portfolio's stress, a strategy variant and a
// financials override (files in overrides mode, extending the base), and
// an every-portfolio file. A class key's base on a portfolio's stress is
// its classes' one value (stressbase.go); a blanked key is written key: ~
// (writeBlanked).
//
// A list item's schedule by policy year sent with no rate (Default on
// it) is written as left out of the item, never as an empty schedule
// (defaultEmptiedSchedules, sens_emptied_schedules.go).
//
// A key the request marks as blanked on purpose (docReq.Blanked, the
// page's Default pick) is written as its none-value (key: ~, which removes
// it from the base: it loads blank) and is never dropped. On an
// every-product file there is no one base to compare with: it writes what
// it is sent, less identity operators.
//
// A file that already holds such a key keeps it while the save changes
// nothing: opening and saving a file with no edit writes the same bytes.
// A save that changes something drops every such key, and says which
// (the response's dropped, by label).

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// droppedKey is a key a save left out of the file: equal to the base's,
// or an operator that changes nothing.
type droppedKey struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// blankedValue stands, in the emitter's values, for a key blanked on
// purpose: written key: ~ on its own, never as its block's removal.
type blankedValue struct{}

// identityOp reports whether an operator changes nothing.
func identityOp(o fieldOp) bool {
	return o.Op == yamlx.TimesKey && o.Operand == 1 || o.Op == yamlx.PlusKey && o.Operand == 0
}

// leaveOut is the request as a sensitivity's save writes it, and the keys
// it left out. Any other request is returned as it is.
func (s *Server) leaveOut(req docReq) (docReq, []droppedKey) {
	if req.Kind != docLiability {
		return s.leaveOutAsset(req)
	}
	if req.Template || req.Extends == "" && !req.AllLines || !req.AllLines && !s.sensitivityOverride(req.Path) {
		return req, nil
	}
	// Default on a list item's schedule by policy year: the key left out,
	// never an empty schedule (sens_emptied_schedules.go).
	req.Values, _ = defaultEmptiedSchedules(req.Values, setOf(req.Overrides))
	set := setOf(req.Overrides)
	blanked := setOf(req.Blanked)
	out := req
	out.Values = map[string]any{}
	for k, v := range req.Values {
		out.Values[k] = v
	}
	out.Operators = map[string]fieldOp{}
	for k, o := range req.Operators {
		out.Operators[k] = o
	}
	for k := range blanked {
		set[k] = true
		out.Values[k] = nil
		delete(out.Operators, k)
	}
	if s.untouched(req) {
		return req, nil
	}
	var base map[string]any
	if !req.AllLines {
		base = s.baseForSave(req)
	}
	dir := docDir(req.Path)
	var dropped []droppedKey
	drop := func(k string) {
		delete(set, k)
		delete(out.Operators, k)
		label := k
		if p, ok := placeOf(k); ok {
			label = p.label
		}
		dropped = append(dropped, droppedKey{Key: k, Label: label})
	}
	for _, f := range assumptionFields {
		k := f.Key
		if !set[k] || blanked[k] || k == "basis_name" {
			continue
		}
		if op, ok := out.Operators[k]; ok {
			if identityOp(op) {
				drop(k)
			}
			continue
		}
		if base != nil && out.Values[k] != nil && equalToBase(f, out.Values[k], base[k], dir) {
			if s.keepsItems(req, k) || s.keepsRules(req, k) {
				continue
			}
			drop(k)
		}
	}
	out.Overrides = []string{}
	for _, f := range assumptionFields {
		if set[f.Key] {
			out.Overrides = append(out.Overrides, f.Key)
		}
	}
	for k := range set { // a key the schema does not list, kept as sent
		if !slices.Contains(out.Overrides, k) {
			out.Overrides = append(out.Overrides, k)
		}
	}
	for k := range out.Operators {
		if !set[k] {
			delete(out.Operators, k)
		}
	}
	out.Blanked = nil
	for _, f := range assumptionFields {
		if blanked[f.Key] {
			out.Blanked = append(out.Blanked, f.Key)
		}
	}
	return out, dropped
}

// dropRefusal is the error for a sensitivity's save that would leave a
// line's override with a value its choice does not take (DependsOn.Drop:
// the loader refuses it, and the whole run stops), set by the file or
// inherited through it: a deficit interest rate beside Waive charges. The
// page takes such a value out with its choice (form.js syncDropped); a
// save that still sends one is refused before anything is written. nil
// for any other save. req is as leaveOut leaves it: the page's values,
// the base's where the file sets nothing.
func (s *Server) dropRefusal(req docReq) error {
	if req.Kind != docLiability || req.Template || req.AllLines || req.Extends == "" || !s.sensitivityOverride(req.Path) {
		return nil
	}
	blanked := setOf(req.Blanked)
	var errs []error
	for _, f := range assumptionFields {
		d := f.DependsOn
		if d == nil || !d.Drop || blanked[f.Key] || blankValue(req.Values[f.Key]) || depOK(f, req.Values) {
			continue
		}
		if req.Product != "" && !productTakes(f.Key, req.Product) {
			continue
		}
		errs = append(errs, fmt.Errorf("%s applies with %s: %s", f.Key, d.Key, strings.Join(d.Values, " or ")))
	}
	return errors.Join(errs...)
}

// sensitivityOverride reports whether a file is a line's override in one
// of the run's sensitivities.
func (s *Server) sensitivityOverride(path string) bool {
	_, ctx, err := s.sensContext()
	if err != nil || ctx.Path == "" || !s.files().Exists(ctx.Path) {
		return false
	}
	list, err := runner.LoadSensitivities(ctx.Path)
	if err != nil {
		return false
	}
	want := filepath.Clean(path)
	for _, x := range list {
		for _, f := range x.Lines {
			if filepath.Clean(f) == want {
				return true
			}
		}
	}
	return false
}

// untouched reports whether a sensitivity's request is the file on disk
// as the page opened it: the same keys, operators and values. A key the
// request blanks (Default) is untouched when the file already holds it
// blank (key: ~): the page sends the file's own blanked keys on every save
// (SN2a), and a save that changes nothing writes the same bytes.
func (s *Server) untouched(req docReq) bool {
	if len(req.ReleasedItems)+len(req.KeptItems)+len(req.ReleasedRules)+len(req.KeptRules) > 0 {
		return false // a held field of an item or rule back to Base, or one put on Default, changes the file
	}
	raw, exists, err := readDoc(s.files(), req.Path)
	if err != nil || !exists {
		return false
	}
	var d *docResp
	if req.AllLines {
		d, err = s.loadAllLinesDoc(req.Path)
	} else {
		if !yamlx.HasExtends(raw) {
			return false
		}
		d, err = s.loadDoc(docLiability, req.Path, req.Product)
	}
	if err != nil {
		return false
	}
	was, now, blanked := setOf(d.Overrides), setOf(req.Overrides), setOf(req.Blanked)
	for k := range blanked {
		now[k] = true
	}
	if len(was) != len(now) {
		return false
	}
	for k := range now {
		if !was[k] {
			return false
		}
		if blanked[k] {
			if _, op := d.Operators[k]; op || !blankValue(d.Values[k]) {
				return false
			}
			continue
		}
		opNow, isOp := req.Operators[k]
		opWas, wasOp := d.Operators[k]
		if isOp != wasOp || isOp && opNow != opWas {
			return false
		}
		if !isOp && !sameValue(jsonRound(d.Values[k]), jsonRound(req.Values[k])) {
			return false
		}
	}
	return true
}

// baseForSave is the base's values, as the page holds them, for a save of
// a file over it: nil when the base cannot be read (nothing is dropped).
func (s *Server) baseForSave(req docReq) map[string]any {
	if req.saveBase != nil {
		return req.saveBase
	}
	if req.Kind != docLiability {
		return s.assetBaseValues(req)
	}
	basePath, err := filepath.Abs(req.Extends)
	if err != nil {
		return nil
	}
	values, err := readBaseValues(basePath, docDir(req.Path), req.Product)
	if err != nil {
		return nil
	}
	sch, err := schemaFor(docLiability)
	if err != nil {
		return nil
	}
	if err := liabilityToPage(sch, values); err != nil {
		return nil
	}
	return jsonRoundMap(values)
}

// equalToBase reports whether a page value is the base's, compared after
// the loader's normalization: the same value, or the same text as the
// file would write it.
func equalToBase(f assumptionField, v, base any, dir string) bool {
	if sameValue(jsonRound(v), jsonRound(base)) {
		return true
	}
	if v == nil || base == nil {
		return false
	}
	sch, err := schemaFor(docLiability)
	if err != nil {
		return false
	}
	// The schema's field: a list's items (the form's field table does not
	// carry them).
	sf := f
	for _, g := range sch.Fields {
		if g.Key == f.Key {
			sf = g
		}
	}
	text := func(x any) (string, bool) {
		if f := sf; f.Item != nil {
			// A list's items as the save writes them (docapi's render): a
			// number of an item read from a table or a column kept, not
			// lost as the emitter's {} for every read alike.
			r, err := rawOf(f, x)
			if err != nil {
				return "", false
			}
			lf := f
			lf.Kind = f.Shape
			t, err := renderLeaf(lf, r, dir, "  ")
			return t, err == nil
		}
		old, err := liabilityToOld(sch, map[string]any{f.Key: x})
		if err != nil {
			return "", false
		}
		t, err := emitField(f, old[f.Key], dir, "  ")
		return t, err == nil
	}
	a, okA := text(v)
	b, okB := text(base)
	return okA && okB && a == b
}

// leaveOutAsset is leaveOut for a generic document: a sensitivity's
// portfolio stress (one portfolio's, or an every-portfolio file), strategy
// variant or financials override. Any other request is returned as it is.
func (s *Server) leaveOutAsset(req docReq) (docReq, []droppedKey) {
	overriding := s.overridesMode(req.Kind, req.Path) && req.Extends != "" && !req.AllLines
	allPortfolios := req.AllLines && (req.Kind == docPortfolio || req.Kind == docPortfolioStress)
	if !overriding && !allPortfolios || !s.sensitivityAssetFile(req.Kind, req.Path) {
		return req, nil
	}
	sch, err := schemaFor(req.Kind)
	if err != nil {
		return req, nil
	}
	label := map[string]string{}
	for _, f := range sch.Fields {
		label[f.Key] = f.Name
	}
	blanked := setOf(req.Blanked)
	out := req
	out.Values, out.Operators = map[string]any{}, map[string]fieldOp{}
	for k, v := range req.Values {
		out.Values[k] = v
	}
	for k, o := range req.Operators {
		out.Operators[k] = o
	}
	set := setOf(req.Overrides)
	for k := range blanked {
		if _, field := label[k]; field {
			set[k], out.Values[k] = true, nil
			delete(out.Operators, k)
		}
	}
	var base map[string]any
	raw, exists, _ := readDoc(s.files(), req.Path)
	if overriding {
		var d *docResp
		if exists && yamlx.HasExtends(raw) {
			d = s.assetOnDisk(sch, req.Path, raw)
		} else if b, err := genericBase(sch, req.Extends, docDir(req.Path)); err == nil {
			d = &docResp{BaseValues: jsonRoundMap(b)}
		}
		if d != nil {
			base = d.BaseValues
			if exists && len(req.ReleasedRules)+len(req.KeptRules) == 0 && sameOwn(d, req) {
				return req, nil // untouched: the same bytes
			}
		}
	} else if exists {
		if d, err := s.loadAllPortfoliosDoc(req.Path); err == nil && sameOwn(d, req) {
			return req, nil
		}
	}
	var dropped []droppedKey
	for _, f := range sch.Fields {
		k := f.Key
		if !set[k] || blanked[k] {
			continue
		}
		op, isOp := out.Operators[k]
		if !isOp && overriding && s.keepsRules(req, k) {
			continue
		}
		if isOp && identityOp(op) || !isOp && base != nil && out.Values[k] != nil && sameValue(jsonRound(out.Values[k]), jsonRound(base[k])) {
			delete(set, k)
			delete(out.Operators, k)
			dropped = append(dropped, droppedKey{Key: k, Label: label[k]})
		}
	}
	out.Overrides, out.Blanked = []string{}, nil
	for _, f := range sch.Fields {
		if set[f.Key] {
			out.Overrides = append(out.Overrides, f.Key)
		}
		if blanked[f.Key] {
			out.Blanked = append(out.Blanked, f.Key)
		}
	}
	for _, k := range req.Overrides { // a key the schema does not list, kept as sent (as leaveOut does)
		if _, field := label[k]; !field && !slices.Contains(out.Overrides, k) {
			out.Overrides = append(out.Overrides, k)
		}
	}
	for k := range out.Operators {
		if !set[k] {
			delete(out.Operators, k)
		}
	}
	return out, dropped
}

// assetBaseValues are the base's values of an asset stress or strategy
// variant's save, as its page holds them now; nil when they cannot be read.
func (s *Server) assetBaseValues(req docReq) map[string]any {
	sch, err := schemaFor(req.Kind)
	if err != nil {
		return nil
	}
	b, err := genericBase(sch, req.Extends, docDir(req.Path))
	if err != nil {
		return nil
	}
	d := &docResp{BaseValues: jsonRoundMap(b)}
	if req.Kind == docPortfolioStress {
		s.addStressBase(d, sch, req.Path)
	}
	return d.BaseValues
}

// assetOnDisk is the asset stress, strategy variant or financials override at
// path (raw, over a base) as its page opens it: its values, its base's and
// what it sets; nil when it cannot be read.
func (s *Server) assetOnDisk(sch documentSchema, path string, raw []byte) *docResp {
	v, err := genericOverrides(s.files(), sch, path, raw)
	if err != nil {
		return nil
	}
	d := &docResp{ExtendsPath: v.extendsPath, Overrides: v.overrides, Operators: v.operators, Values: jsonRoundMap(v.values), BaseValues: jsonRoundMap(v.baseValues)}
	if sch.Kind == docPortfolioStress {
		if s.linkedValues(d, sch, path) != nil {
			return nil
		}
		s.addStressBase(d, sch, path) // a class key's base: its classes' one value
	}
	return d
}

// sameOwn reports whether a request sets what the document on disk (d,
// as the page opened it) sets: the same keys, operators and values. A key
// the request blanks is the same when the file already holds it blank
// (key: ~), as untouched reads it (SN2a).
func sameOwn(d *docResp, req docReq) bool {
	was, now, blanked := setOf(d.Overrides), setOf(req.Overrides), setOf(req.Blanked)
	for k := range blanked {
		now[k] = true
	}
	if len(was) != len(now) {
		return false
	}
	for k := range now {
		if blanked[k] {
			if _, op := d.Operators[k]; op || !was[k] || !blankValue(d.Values[k]) {
				return false
			}
			continue
		}
		opNow, isOp := req.Operators[k]
		opWas, wasOp := d.Operators[k]
		if !was[k] || isOp != wasOp || isOp && opNow != opWas || !isOp && !sameValue(jsonRound(d.Values[k]), jsonRound(req.Values[k])) {
			return false
		}
	}
	return true
}

// sensitivityAssetFile reports whether a file is one of the run's
// sensitivities' asset files of its kind: a portfolio's stress or an
// every-portfolio file (portfolio_stress, any), a strategy variant, a
// financials override.
func (s *Server) sensitivityAssetFile(kind docKind, path string) bool {
	if kind == docPortfolioStress {
		return true // the kind is only ever a sensitivity's
	}
	_, ctx, err := s.sensContext()
	if err != nil || ctx.Path == "" || !s.files().Exists(ctx.Path) {
		return false
	}
	list, err := runner.LoadSensitivities(ctx.Path)
	if err != nil {
		return false
	}
	want := filepath.Clean(path)
	for _, x := range list {
		var files []string
		switch kind {
		case docStrategy:
			files = []string{x.StrategyFile}
		case docFinancials:
			files = []string{x.Financials}
		case docPortfolio:
			files = append([]string{x.AllPortfolios}, slices.Collect(maps.Values(x.Portfolios))...)
		}
		for _, f := range files {
			if f != "" && filepath.Clean(f) == want {
				return true
			}
		}
	}
	return false
}

// writeBlanked writes each blanked key of a generic save's text as its
// none-value (key: ~): what the menu's Default asks for. A liability
// file's are its emitter's (blankedValue).
func writeBlanked(text []byte, blanked []string) ([]byte, error) {
	if len(blanked) == 0 {
		return text, nil
	}
	p, err := yamlx.NewPatch(text)
	if err != nil {
		return nil, err
	}
	was := parsedDoc(text)
	for _, k := range blanked {
		if v, set := lookup(was, k); set && v == nil {
			continue // already none, as the file writes it
		}
		if err := p.Set(k, func(string) string { return " ~" }, nil); err != nil {
			return nil, err
		}
	}
	out := p.Bytes()
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return out, nil
}

// blankValue reports whether a value the page holds is blank: none, or
// one rule for every policy whose value is none. A list of one item (the
// only product of a file) is one map too, but no rule: it is never blank.
func blankValue(v any) bool {
	if v == nil {
		return true
	}
	l, ok := v.([]any)
	if !ok || len(l) != 1 {
		return false
	}
	m, ok := l[0].(map[string]any)
	if !ok || !isRule(m) || m["raw"] != nil {
		return false
	}
	if w, _ := m["when"].(map[string]any); len(w) > 0 {
		return false
	}
	return m["value"] == nil
}

// isRule reports whether a map is a rule as the page holds one (decodeRules):
// a when, a value, a raw or a no_value, and nothing else. A list's item has
// keys of its own.
func isRule(m map[string]any) bool {
	for k := range m {
		if k != "when" && k != "value" && k != "raw" && k != "no_value" {
			return false
		}
	}
	return len(m) > 0
}
