package gui

// A sensitivity's rules left on Base (K01, ACT-164). A varied value
// a sensitivity changes is saved as the rules the user changed and, for
// the rest, a link to the product's own rules (from_base,
// yamlx/rulelinks.go), so a later change of the product reaches the rows
// left on Base. Every field that varies takes it. The items of a list
// (commissions, riders, expenses, ...) do not: a sensitivity that changes
// one holds it whole, a copy whose rates and other settings go together
// (form.js copiedLists shows its rows as the sensitivity's own).
//
// The page sends the rules whole, as they run; linkRules writes the ones
// that say what the product says as links, after the file's text is made.
// A rule the file already held of its own stays its own while it matches
// the product (heldRules tells the page, which shows it as the
// sensitivity's own) until Base is picked for it (docReq.ReleasedRules). So
// does one the user puts on Default (docReq.KeptRules).
//
// A portfolio's stress and a strategy variant do the same (ruleDoc). A
// stress's class key has one base only where its classes agree; else a row
// with no value is each class's own.

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// heldRule is a rule a sensitivity holds of its own though the product
// says the same: its conditions as the file writes them, which name it in a
// save, and as the page reads them.
type heldRule struct {
	ID   string         `json:"id"`
	When map[string]any `json:"when"`
}

// varyValue is a varying field a file gives, with the prior file's and the
// base's value of it.
type varyValue struct {
	key              string
	own, prior, base *yamlx.Node
}

// varyValues are the varying fields doc gives.
func (d ruleDoc) varyValues(doc, prior *yamlx.Node) []varyValue {
	var out []varyValue
	for _, f := range d.fields {
		if n := doc.At(f.Key); n != nil && isVarying(f.Kind) {
			out = append(out, varyValue{f.Key, n, prior.At(f.Key), d.base.At(f.Key)})
		}
	}
	return out
}

// ruleDoc is a sensitivity's file whose varying fields may leave rules to its
// base: a product sensitivity's, a portfolio's stress or a strategy variant.
type ruleDoc struct {
	kind   docKind
	path   string
	fields []assumptionField
	word   yamlx.RuleWord
	// base is the file it extends, its chain merged, as the file sees it: for
	// a stress, with each class key its classes agree on (stressBaseNode).
	base *yamlx.Node
}

// takesRules reports whether a file of kind at path, over a base, leaves
// rules to it (ruleDoc).
func (s *Server) takesRules(kind docKind, path string) bool {
	switch kind {
	case docLiability:
		return s.sensitivityOverride(path)
	case docPortfolioStress, docStrategy:
		return s.sensitivityAssetFile(kind, path)
	}
	return false
}

// ruleDocAt is the file of kind at path over the file extends (as the file
// names it, resolved).
func (s *Server) ruleDocAt(kind docKind, path, extends string) (ruleDoc, error) {
	d := ruleDoc{kind: kind, path: path, word: assumptions.Options(nil).RuleWord, fields: liabilitySchema().Fields}
	var err error
	if kind == docLiability {
		d.base, err = baseNode(extends, docDir(path))
		return d, err
	}
	sch, err := schemaFor(kind)
	if err != nil {
		return d, err
	}
	d.fields, d.word = sch.Fields, assumptions.HoldingRuleWord
	d.base, err = s.assetBaseNode(sch, path, extends)
	return d, err
}

// field is the file's field by key.
func (d ruleDoc) field(key string) (assumptionField, bool) {
	if d.kind == docLiability {
		return fieldByKey(key)
	}
	i := slices.IndexFunc(d.fields, func(f assumptionField) bool { return f.Key == key })
	if i < 0 {
		return assumptionField{}, false
	}
	return d.fields[i], true
}

// node is the file's text as a tree.
func (d ruleDoc) node(raw []byte) (*yamlx.Node, error) {
	if d.kind == docLiability {
		return docNode(raw, d.path)
	}
	return yamlx.ParseText(raw, d.path)
}

// valueNode is a page's value of a field as the file writes it.
func (d ruleDoc) valueNode(f assumptionField, v any) (*yamlx.Node, error) {
	dir := docDir(d.path)
	if d.kind == docLiability {
		return valueNode(f, v, dir)
	}
	r, err := rawOf(f, v)
	if err != nil {
		return nil, err
	}
	text, err := renderLeaf(f, r, dir, "")
	if err != nil {
		return nil, err
	}
	return leafNode(text)
}

// pageValue is valueNode's inverse.
func (d ruleDoc) pageValue(key string, n *yamlx.Node) (any, error) {
	if d.kind == docLiability {
		return pageValue(key, n)
	}
	f, ok := d.field(key)
	if !ok {
		return nil, errors.New("unknown field")
	}
	text, _ := keyed(key, n).Canonical()
	values, err := parseGeneric([]assumptionField{f}, text)
	if err != nil {
		return nil, err
	}
	return jsonRound(values[key]), nil
}

// docNode is a liability file's text as a tree, its moved keys at their
// places.
func docNode(raw []byte, path string) (*yamlx.Node, error) {
	n, err := yamlx.ParseText(raw, path)
	if err == nil {
		_, err = yamlx.ApplyMoves(n, assumptions.UpgradeMoves)
	}
	return n, err
}

// baseNode is the file at base, its chain merged, as a file in dir sees it.
func baseNode(base, dir string) (*yamlx.Node, error) {
	opts := assumptions.Options(nil)
	n, _, _, err := yamlx.LoadMergedWith(base, opts)
	if err == nil {
		yamlx.RewritePaths(n, opts.PathKeys, filepath.Dir(base), dir)
	}
	return n, err
}

// linkBlankRows is a sensitivity's save with the rows that have no value
// written as rules with no value, where they are: one put on Default
// (docReq.KeptRules, or held so by the file: keptBlank), blank over any
// product, and one the product gives no value (linkRules leaves that on Base,
// as the page shows it). In an every-product file, Any other with no value:
// there is no Base for one row there. Such a row is otherwise refused, or
// written as the field's default.
func (s *Server) linkBlankRows(req docReq) docReq {
	if req.AllLines && req.Kind != docLiability || req.Extends == "" && !req.AllLines || req.Template || !req.AllLines && !s.takesRules(req.Kind, req.Path) {
		return req
	}
	d := ruleDoc{kind: docLiability}
	var prior *yamlx.Node
	cloned := false
	for _, key := range req.Overrides {
		if !req.AllLines && prior == nil && len(asList(req.Values[key])) > 1 {
			var err error
			if d, err = s.ruleDocAt(req.Kind, req.Path, req.Extends); err != nil {
				return req
			}
			prior = s.fileNode(req.Path)
		}
		f, ok := d.field(key)
		rules, _ := req.Values[key].([]any)
		if !ok || !isVarying(f.Kind) || len(rules) < 2 {
			continue
		}
		out := rowsLeftBlank(rules, func(rule *yamlx.Node) bool {
			if req.AllLines {
				return keepsDefault(f) && yamlx.RuleConditions(rule) == restRule
			}
			return req.keptBlank(f, prior, d.word)(rule) || yamlx.LeavesBlank(d.base.At(key), rule, d.word)
		})
		if out == nil {
			continue
		}
		if !cloned {
			req.Values, cloned = maps.Clone(req.Values), true
		}
		req.Values[key] = out
	}
	return req
}

// restRule is the id of the rule for every other record: no condition.
const restRule = "{}"

// keepsDefault reports whether a field's rows offer Default: a number or a
// list by year (varies.js; TestACT426WhereDefaultIsOffered holds the two
// together). The page offers and sends none for a field with no default.
func keepsDefault(f assumptionField) bool {
	return f.Kind == kindVNumber || f.Kind == kindVVector || f.Kind == kindVVectorEnding
}

// fileNode is the file at path as it is; an empty one when it cannot be read.
func (s *Server) fileNode(path string) *yamlx.Node {
	if raw, exists, err := readDoc(s.files(), path); err == nil && exists {
		if n, err := docNode(raw, path); err == nil {
			return n
		}
	}
	return &yamlx.Node{Kind: yamlx.MapNode}
}

// rowsLeftBlank is a page's rules with those that have no value, and that blank
// takes, written as rules with no value; nil when there is none.
func rowsLeftBlank(rules []any, blank func(rule *yamlx.Node) bool) []any {
	var out []any
	for i, r := range rules {
		m, _ := r.(map[string]any)
		if v, _ := m["value"].([]any); m == nil || m["raw"] != nil || m["value"] != nil && m["value"] != "" && (v == nil || len(v) > 0) {
			continue
		}
		when, _ := m["when"].(map[string]any)
		cond, err := emitWhen(when)
		if err != nil {
			continue
		}
		n, err := yamlx.ParseText([]byte("v: {"+strings.TrimSuffix(cond, ", ")+"}\n"), "")
		if err != nil || !blank(n.Get("v")) {
			continue
		}
		if out == nil {
			out = slices.Clone(rules)
		}
		out[i] = map[string]any{"when": when, "no_value": true}
	}
	return out
}

// withoutStops is a merged file's rule list as the page shows it: a rule
// for policies the product has none for (yamlx.FromBaseKey) has no value.
func withoutStops(node any) any {
	list, ok := node.([]any)
	if !ok {
		return node
	}
	stops := func(r any) bool { m, _ := r.(map[string]any); _, ok := m[yamlx.FromBaseKey].(string); return ok }
	if !slices.ContainsFunc(list, stops) {
		return node
	}
	list = slices.Clone(list)
	for i, r := range list {
		if stops(r) {
			m := maps.Clone(r.(map[string]any))
			delete(m, yamlx.FromBaseKey)
			delete(m, yamlx.ApplyKey)
			list[i] = m
		}
	}
	return list
}

func blankNode(n *yamlx.Node) bool {
	return n == nil || n.Kind == yamlx.NullNode || n.Kind == yamlx.SeqNode && len(n.Items) == 0
}

// pageOptions are the options a page reads a file with: a row left on Base
// over a product that leaves the field out is a rule with no value to a page,
// whatever the loader makes of it (yamlx.Options.LeftOutRules).
func pageOptions() yamlx.Options {
	o := assumptions.Options(nil)
	o.LeftOutRules = nil
	// A number held apart from what gives it its meaning stops the run
	// (yamlx.MixedItemError), said on the page that repairs it.
	o.ItemKeys = nil
	return o
}

func (r docReq) releasedRule(key string) func(*yamlx.Node) bool {
	ids := r.ReleasedRules[key]
	return func(rule *yamlx.Node) bool { return slices.Contains(ids, yamlx.RuleConditions(rule)) }
}

// keptRule reports the rules of a field the page put on Default.
func (r docReq) keptRule(key string) func(*yamlx.Node) bool {
	ids := r.KeptRules[key]
	return func(rule *yamlx.Node) bool { return slices.Contains(ids, yamlx.RuleConditions(rule)) }
}

// keptBlank reports the rules of a field that are on Default when they have
// no value: put there on the page, or held so by the file (prior) and not put
// back to Base.
func (r docReq) keptBlank(f assumptionField, prior *yamlx.Node, word yamlx.RuleWord) func(*yamlx.Node) bool {
	kept, released := r.keptRule(f.Key), r.releasedRule(f.Key)
	return func(rule *yamlx.Node) bool {
		return keepsDefault(f) && (kept(rule) || !released(rule) && yamlx.OwnBlank(prior.At(f.Key), rule, word))
	}
}

// pinned reports the rules a save writes on Default, which are never links:
// keptBlank's, as written.
func (r docReq) pinned(f assumptionField, prior *yamlx.Node, word yamlx.RuleWord) func(*yamlx.Node) bool {
	kept := r.keptBlank(f, keyed(f.Key, prior), word)
	return func(rule *yamlx.Node) bool {
		return yamlx.GivesNone(rule) && kept(rule)
	}
}

// linkRules is a sensitivity's text as a save writes it (raw the
// file as it was): the rules of each value the save changed that say what
// the product says, written as links to it. The text as it is when it
// cannot be read.
func (s *Server) linkRules(req docReq, raw, text []byte) []byte {
	if req.Extends == "" || req.AllLines || req.Template || string(raw) == string(text) && len(req.ReleasedRules) == 0 || !s.takesRules(req.Kind, req.Path) {
		return text
	}
	d, err := s.ruleDocAt(req.Kind, req.Path, req.Extends)
	if err != nil {
		return text
	}
	doc, err1 := d.node(text)
	prior, err2 := d.node(raw)
	if errors.Join(err1, err2) != nil {
		return text
	}
	fields := map[string]*yamlx.Node{}
	for _, v := range d.varyValues(doc, prior) {
		if v.prior != nil && v.prior.Flow() == v.own.Flow() && len(req.ReleasedRules[v.key]) == 0 {
			continue // as the file held it
		}
		f, _ := d.field(v.key)
		if links := yamlx.LinkRules(v.own, v.base, yamlx.RuleLinks{Word: d.word, Prior: v.prior, Released: req.releasedRule(v.key), Kept: req.pinned(f, v.prior, d.word)}); links != nil {
			fields[v.key] = links
		}
	}
	if len(fields) == 0 {
		return text
	}
	p, err := yamlx.NewPatch(text)
	if err != nil {
		return text
	}
	for _, f := range d.fields {
		links := fields[f.Key]
		if links == nil {
			continue
		}
		if err := p.Set(f.Key, func(ind string) string {
			var b strings.Builder
			for _, r := range links.Items {
				text := r.Flow()
				if rest, blank := strings.CutSuffix(text, "value: null}"); blank {
					text = rest + "value: ~}" // as the page writes a blank
				}
				b.WriteString("\n" + ind + "  - " + text)
			}
			return b.String()
		}, nil); err != nil {
			return text
		}
	}
	return p.Bytes()
}

// rowsAsShown puts the file's values that leave rows to the base (raw's, in
// orig as the file writes them) as the page shows them, so that a save tells
// one it changes from one it leaves.
func (s *Server) rowsAsShown(orig map[string]any, sch documentSchema, req docReq, raw []byte) {
	n, err := yamlx.ParseText(raw, req.Path)
	if err != nil || !yamlx.HasRuleLinks(n) {
		return
	}
	d := s.assetOnDisk(sch, req.Path, raw)
	for _, f := range sch.Fields {
		if d != nil && yamlx.HasRuleLinks(n.At(f.Key)) {
			orig[f.Key] = d.Values[f.Key]
		}
	}
}

// heldRules are the rules of the file at path (raw) that are its own though
// the product says the same now, by field.
func (s *Server) heldRules(kind docKind, path string, raw []byte) map[string][]heldRule {
	tree, err := yamlx.ParseText(raw, path)
	if err != nil {
		return nil
	}
	ext, err := yamlx.Extends(tree)
	if err != nil || ext == "" || !s.takesRules(kind, path) {
		return nil
	}
	d, err := s.ruleDocAt(kind, path, yamlx.Rel(path, ext))
	if err != nil {
		return nil
	}
	doc, err := d.node(raw)
	if err != nil {
		return nil
	}
	var out map[string][]heldRule
	for _, v := range d.varyValues(doc, &yamlx.Node{}) {
		if !yamlx.IsRuleList(v.own) {
			continue // the field's own value, shown as it is
		}
		for _, r := range yamlx.HeldRules(v.own, v.base, d.word) {
			id := yamlx.RuleConditions(r)
			var when map[string]any
			if yamlx.Unmarshal([]byte(id), &when) != nil { // read as the page's rows are (parseAssumptions), so the two match
				continue
			}
			if out == nil {
				out = map[string][]heldRule{}
			}
			out[v.key] = append(out[v.key], heldRule{ID: id, When: when})
		}
	}
	return out
}

// keepsRules reports whether a value equal to the product's stays the
// sensitivity's own: some of its rules are, beside links, and the save
// releases not all of them.
func (s *Server) keepsRules(req docReq, key string) bool {
	raw, exists, err := readDoc(s.files(), req.Path)
	if err != nil || !exists {
		return false
	}
	doc, err := ruleDoc{kind: req.Kind, path: req.Path}.node(raw)
	if err != nil {
		return false
	}
	n := doc.At(key)
	if !yamlx.IsRuleList(n) || !yamlx.HasRuleLinks(n) {
		return false
	}
	released := req.releasedRule(key)
	return slices.ContainsFunc(yamlx.OwnRules(n), func(r *yamlx.Node) bool { return !released(r) })
}

// valueNode is a page's value of a field as the file writes it.
func valueNode(f assumptionField, v any, dir string) (*yamlx.Node, error) {
	sch, err := schemaFor(docLiability)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(sch.Fields, func(g assumptionField) bool { return g.Key == f.Key })
	if i < 0 {
		return nil, errors.New("unknown field")
	}
	old, err := liabilityToOld(sch, map[string]any{f.Key: v})
	if err != nil {
		return nil, err
	}
	text, err := emitField(sch.Fields[i], old[f.Key], dir, "")
	if err != nil {
		return nil, err
	}
	return leafNode(text)
}

// leafNode is a value's text, as a file writes it after its key's colon, as a
// tree.
func leafNode(text string) (*yamlx.Node, error) {
	n, err := yamlx.ParseText([]byte("v:"+text+"\n"), "")
	if err != nil {
		return nil, err
	}
	return n.Get("v"), nil
}

// pageValue is valueNode's inverse.
func pageValue(key string, n *yamlx.Node) (any, error) {
	sch, err := schemaFor(docLiability)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(key, ".")
	var b strings.Builder
	for i, p := range parts {
		b.WriteString(strings.Repeat("  ", i) + p + ":")
		if i < len(parts)-1 {
			b.WriteString("\n")
		}
	}
	values, err := parseAssumptions([]byte(b.String() + " " + n.Flow() + "\n"))
	if err != nil {
		return nil, err
	}
	one := map[string]any{key: values[key]}
	if err := liabilityToPage(sch, one); err != nil {
		return nil, err
	}
	return jsonRound(one[key]), nil
}

// rebaseRules moves the rules a page left on Base from the product as the
// page opened it (opened) to the product now (current). ok is false for a value
// that has no rules to move; moved is nil when every rule is typed.
func (s *Server) rebaseRules(req docReq, f assumptionField, value, opened, current any, own *yamlx.Node) (moved any, ok bool, err error) {
	d, err := s.ruleDocAt(req.Kind, req.Path, req.Extends)
	if err == nil && blankNode(d.base.At(f.Key)) {
		current = nil // the page gives a blank one its default
	}
	node := func(v any) (*yamlx.Node, error) { // nil for blank
		if v == nil {
			return nil, nil
		}
		return d.valueNode(f, v)
	}
	word := d.word
	kept := req.keptBlank(f, own, word)
	if rules, _ := value.([]any); len(rules) > 1 {
		if rows := rowsLeftBlank(rules, kept); rows != nil {
			value = rows // on Default: blank, not the default as a number
		}
	}
	n, err1 := node(value)
	was, err2 := node(opened)
	now, err3 := node(current)
	if errors.Join(err1, err2, err3) != nil || n == nil {
		return nil, false, nil // no list: nothing to move
	}
	doc := func(n *yamlx.Node) *yamlx.Node {
		if n == nil { // a blank product
			return &yamlx.Node{Kind: yamlx.MapNode}
		}
		return keyed(f.Key, n)
	}
	links := yamlx.LinkRules(n, was, yamlx.RuleLinks{Word: word, Prior: own.At(f.Key), Released: req.releasedRule(f.Key), Kept: req.pinned(f, own.At(f.Key), word)})
	if links == nil {
		return nil, yamlx.IsRuleList(n), nil
	}
	over := doc(links)
	if err := yamlx.ResolveRuleLinks(doc(now), over, word); err != nil {
		return nil, false, err
	}
	if over.At(f.Key) == nil { // every row the product's, and blank
		return nil, true, nil
	}
	moved, err = d.pageValue(f.Key, over.At(f.Key))
	return moved, err == nil, err
}

// keyed is a tree holding only n, at a dotted key.
func keyed(key string, n *yamlx.Node) *yamlx.Node {
	parts := strings.Split(key, ".")
	for _, p := range slices.Backward(parts) {
		n = &yamlx.Node{Kind: yamlx.MapNode, Keys: []string{p}, Values: []*yamlx.Node{n}, KeyPos: []yamlx.Pos{{}}}
	}
	return n
}
