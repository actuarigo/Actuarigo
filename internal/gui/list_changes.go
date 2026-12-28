package gui

// A product sensitivity's changes to the items of a named list (K01,
// ACT-461): commissions, expenses, riders, index strategies, secondary
// guarantees, lifetime income riders (assumptions.NamedLists). The file gives
// each changed item's name and the fields changed (yamlx.ChangeByName);
// every other field and item is the product's when the file is read. An
// income rider every policy holds is a block with no name: only the keys
// changed are written in it.
//
// The page sends the list whole, as it runs; the save compares it with the
// product's by name. A field the file held that the product now matches is
// still the sensitivity's own (heldItems tells the page) until Base is
// picked for it (docReq.ReleasedItems). A sensitivity that adds, removes,
// renames or reorders items holds its list whole.
//
// A list an earlier version saved whole (or its items: ReplaceByName) runs as
// it is until a save edits that list, which writes it this way: what
// equals the product then follows it.

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

const expenseListKey = "expenses.items"

func isNamedList(key string) bool { return slices.Contains(assumptions.NamedLists, key) }

// itemFields are fields of a list's items, by the item's name ("" for a
// block with none) and the field (dotted): the rules meant (their
// conditions, yamlx.RuleConditions), or none for the whole field.
type itemFields map[string]map[string][]string

// has reports whether a field, one it is in, or a rule of either is there.
func (x itemFields) has(name, field string, rule *yamlx.Node) bool {
	fields := x[name]
	for {
		if ids, ok := fields[field]; ok && (len(ids) == 0 || rule != nil && slices.Contains(ids, yamlx.RuleConditions(rule))) {
			return true
		}
		i := strings.LastIndex(field, ".")
		if i < 0 {
			return false
		}
		field = field[:i]
	}
}

// heldField is a field of an item a sensitivity's file gives: the rules it
// gives, or none for the whole field.
type heldField struct {
	Field string     `json:"field"`
	Rules []heldRule `json:"rules,omitempty"`
}

// listChanges are a list's changes as a save writes them: entries by name,
// or the one block's.
type listChanges struct {
	how     string // yamlx.ChangeByName, or yamlx.ReplaceByName where the file holds that
	block   bool
	entries []*yamlx.Node
	// letGo: a value the page still shows went back to the product's
	// (yamlx.HoldItemKeys).
	letGo bool
}

// changesIn reads a list a file holds as changes: nil for one it holds
// whole or as replaced items (an earlier version's), or not at all. base is
// the product's: a block with every key of the product's is a whole copy.
func changesIn(list, base *yamlx.Node) *listChanges {
	if e := yamlx.NamedChanges(list); e != nil {
		return &listChanges{how: yamlx.ChangeByName, entries: e}
	}
	if list == nil || list.Kind != yamlx.MapNode || list.Get(yamlx.ReplaceByName) != nil || base == nil || base.Kind != yamlx.MapNode {
		return nil
	}
	if !slices.ContainsFunc(base.Keys, func(k string) bool { return list.Get(k) == nil }) {
		return nil
	}
	return &listChanges{block: true, entries: []*yamlx.Node{list}}
}

func nodeText(n *yamlx.Node) string {
	switch {
	case n == nil || n.Kind == yamlx.NullNode:
		return ""
	case n.IsStr:
		return n.Str
	}
	return n.Raw
}

// entry is the fields the changes give the item of a name, nil for none.
func (c *listChanges) entry(name string) *yamlx.Node {
	if c == nil {
		return nil
	}
	for _, e := range c.entries {
		if c.block {
			return e
		}
		if nodeText(e.Get("name")) == name {
			fields := *e
			fields.Delete("name")
			return &fields
		}
	}
	return nil
}

// render is the text after the list's key.
func (c listChanges) render(ind string) string {
	var b strings.Builder
	field := func(ind, k string, v *yamlx.Node) {
		b.WriteString(yamlString(k) + ":")
		if !yamlx.IsRuleList(v) {
			b.WriteString(" " + blankAsTilde(v.Flow()) + "\n")
			return
		}
		b.WriteString("\n")
		for _, r := range v.Items {
			b.WriteString(ind + "  - " + blankAsTilde(r.Flow()) + "\n")
		}
	}
	if c.block {
		for i, k := range c.entries[0].Keys {
			b.WriteString(ind + "  ")
			field(ind+"  ", k, c.entries[0].Values[i])
		}
		return "\n" + strings.TrimSuffix(b.String(), "\n")
	}
	b.WriteString("\n" + ind + "  " + c.how + ":\n")
	for _, e := range c.entries {
		for i, k := range e.Keys {
			b.WriteString(ind + "    " + map[bool]string{true: "- ", false: "  "}[i == 0])
			field(ind+"      ", k, e.Values[i])
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// blankAsTilde writes a value with none as the page writes a blank.
func blankAsTilde(flow string) string {
	if flow == "null" {
		return "~"
	}
	return strings.ReplaceAll(flow, ": null", ": ~")
}

// listNode is a page's value of a list as the file writes it.
func listNode(key string, v any, dir string) (*yamlx.Node, assumptionField, error) {
	sch, err := schemaFor(docLiability)
	if err != nil {
		return nil, assumptionField{}, err
	}
	i := slices.IndexFunc(sch.Fields, func(g assumptionField) bool { return g.Key == key })
	if i < 0 {
		return nil, assumptionField{}, errors.New("unknown list")
	}
	f := sch.Fields[i]
	raw, err := rawOf(f, v)
	if err != nil {
		return nil, f, err
	}
	leaf := f
	leaf.Kind = f.Shape
	text, err := renderLeaf(leaf, raw, dir, "")
	if err != nil {
		return nil, f, err
	}
	n, err := yamlx.ParseText([]byte("v:"+text+"\n"), "")
	if err != nil {
		return nil, f, err
	}
	return n.Get("v"), f, nil
}

// namesOf are a list's names; ok is false when one is blank or given twice.
func namesOf(list *yamlx.Node) (names []string, ok bool) {
	for _, it := range list.Items {
		name := nodeText(it.Get("name"))
		if strings.TrimSpace(name) == "" || slices.Contains(names, name) {
			return nil, false
		}
		names = append(names, name)
	}
	return names, true
}

// changesTo is a page's list as changes to the product's (base, a page's
// value too), prior the changes the file held. ok is false when it can only
// be held whole; no entries: every item is the product's.
func (r docReq) changesTo(key string, items, base any, prior *listChanges) (c listChanges, ok bool) {
	if items == nil || base == nil {
		return c, false
	}
	mine, f, err1 := listNode(key, items, docDir(r.Path))
	theirs, _, err2 := listNode(key, base, docDir(r.Path))
	if errors.Join(err1, err2) != nil || mine == nil || theirs == nil || mine.Kind != theirs.Kind {
		return c, false
	}
	released, kept := r.ReleasedItems[key], r.KeptItems[key]
	change := func(name string, item, base *yamlx.Node) *yamlx.Node {
		held := prior.entry(name)
		e := yamlx.ItemChanges(item, base, held, yamlx.ItemChange{
			Word:     assumptions.Options(nil).RuleWord,
			Varies:   func(field string) bool { return itemFieldVaries(f, field) },
			Released: func(field string, rule *yamlx.Node) bool { return released.has(name, field, rule) },
			Kept: func(field string, rule *yamlx.Node) bool {
				return yamlx.GivesNone(rule) && kept.has(name, field, rule)
			},
		})
		e, letGo := yamlx.HoldItemKeys(e, item, base, held, assumptions.ItemKeys(key), func(field string) bool { return released.has(name, field, nil) })
		c.letGo = c.letGo || letGo
		return e
	}
	if mine.Kind == yamlx.MapNode {
		c.block = true
		if e := change("", mine, theirs); e != nil {
			c.entries = append(c.entries, yamlx.WithRemovals(e, theirs))
		}
		return c, true
	}
	c.how = yamlx.ChangeByName
	names, ok1 := namesOf(mine)
	was, ok2 := namesOf(theirs)
	if mine.Kind != yamlx.SeqNode || !ok1 || !ok2 || !slices.Equal(names, was) {
		return c, false
	}
	for i, name := range names {
		e := change(name, mine.Items[i], theirs.Items[i])
		if e == nil {
			continue
		}
		e.Keys = append([]string{"name"}, e.Keys...)
		e.Values = append([]*yamlx.Node{mine.Items[i].Get("name")}, e.Values...)
		e.KeyPos = append([]yamlx.Pos{{}}, e.KeyPos...)
		c.entries = append(c.entries, e)
	}
	return c, true
}

// itemFieldVaries reports whether a list at a field of an item is a varies-by
// rule list, not a schedule by age (whose rows read like rules).
func itemFieldVaries(f assumptionField, field string) bool {
	for _, g := range f.Item {
		if g.Key == field || strings.HasPrefix(field, g.Key+".") {
			return isVarying(g.Kind)
		}
	}
	return false
}

// namedListChanges are the lists of a sensitivity's save given as changes
// (each in values' place), and those written anew though the page's list
// did not change. One the file holds as an earlier version wrote it is left
// as it is by a save that does not edit it.
func (s *Server) namedListChanges(req docReq, raw []byte) (out map[string]listChanges, renew map[string]bool) {
	if req.AllLines || req.Template || !slices.ContainsFunc(req.Overrides, isNamedList) || !s.sensitivityOverride(req.Path) {
		return nil, nil
	}
	file, err := docNode(raw, req.Path)
	if err != nil {
		return nil, nil
	}
	out, renew = map[string]listChanges{}, map[string]bool{}
	var opened *docResp // the file as it runs now, read once
	edited := func(key string) bool {
		if len(req.ReleasedItems[key])+len(req.KeptItems[key]) > 0 {
			return true
		}
		if opened == nil {
			var err error
			if opened, err = s.loadDoc(docLiability, req.Path, req.Product); err != nil {
				opened = &docResp{}
			}
		}
		return !sameValue(jsonRound(opened.Values[key]), jsonRound(req.Values[key]))
	}
	base, baseDoc := s.baseForSave(req), s.baseDocOf(req)
	for _, key := range req.Overrides {
		if _, op := req.Operators[key]; op || !isNamedList(key) || slices.Contains(req.Blanked, key) || req.Values[key] == nil {
			continue
		}
		held := file.At(key)
		prior := changesIn(held, baseDoc.At(key))
		if held != nil && prior == nil && !edited(key) {
			continue
		}
		c, ok := req.listChanges[key]
		if !ok {
			c, ok = req.changesTo(key, req.Values[key], base[key], prior)
		}
		if ok {
			out[key] = c
			renew[key] = held != nil && prior == nil || req.listChanges != nil && !sameChanges(c, prior)
		}
	}
	return out, renew
}

func sameChanges(c listChanges, prior *listChanges) bool {
	return prior != nil && slices.EqualFunc(c.entries, prior.entries, yamlx.SameValue)
}

// baseDocOf is the file a request extends, merged; an empty one when it
// cannot be read.
func (s *Server) baseDocOf(req docReq) *yamlx.Node {
	if n, err := baseNode(req.Extends, docDir(req.Path)); err == nil {
		return n
	}
	return &yamlx.Node{Kind: yamlx.MapNode}
}

// keepsItems reports whether a list equal to the product's still has fields
// of the sensitivity's own.
func (s *Server) keepsItems(req docReq, key string) bool {
	if !isNamedList(key) {
		return false
	}
	c, ok := req.listChanges[key]
	if !ok {
		prior := changesIn(s.fileNode(req.Path).At(key), s.baseDocOf(req).At(key))
		if prior == nil {
			return false
		}
		c, ok = req.changesTo(key, req.Values[key], s.baseForSave(req)[key], prior)
	}
	return ok && len(c.entries) > 0
}

// heldItems are the lists the sensitivity's file at path (raw) gives as
// changes, each with the fields it gives; a list it holds whole is not there.
func (s *Server) heldItems(path string, raw []byte) map[string]map[string][]heldField {
	doc, err := docNode(raw, path)
	if err != nil {
		return nil
	}
	ext, err := yamlx.Extends(doc)
	if err != nil || ext == "" || !s.sensitivityOverride(path) {
		return nil
	}
	base, err := baseNode(yamlx.Rel(path, ext), filepath.Dir(path))
	if err != nil {
		return nil
	}
	out := map[string]map[string][]heldField{}
	for _, key := range assumptions.NamedLists {
		c := changesIn(doc.At(key), base.At(key))
		if c == nil {
			continue
		}
		out[key] = map[string][]heldField{}
		for _, e := range c.entries {
			name := ""
			if !c.block {
				name = nodeText(e.Get("name"))
			}
			out[key][name] = heldFields(e, "", !c.block)
		}
	}
	return out
}

func heldFields(e *yamlx.Node, at string, named bool) []heldField {
	var out []heldField
	for i, k := range e.Keys {
		v, field := e.Values[i], strings.TrimPrefix(at+"."+k, ".")
		switch {
		case named && field == "name":
		case yamlx.IsBlock(v):
			out = append(out, heldFields(v, field, false)...)
		case yamlx.IsRuleList(v):
			h := heldField{Field: field}
			for _, r := range yamlx.OwnRules(v) {
				id := yamlx.RuleConditions(r)
				var when map[string]any
				if yamlx.Unmarshal([]byte(id), &when) == nil {
					h.Rules = append(h.Rules, heldRule{ID: id, When: when})
				}
			}
			out = append(out, h)
		default:
			out = append(out, heldField{Field: field})
		}
	}
	return out
}

// moveItems moves a page's list from the product as the page opened it
// (opened) to the product now (current), and gives its changes: what the user
// changed stays, and the rest is the product's now. It refuses
// (errPartConflict) a change to an item the product no longer has once, and
// part of a number the product has since given another meaning.
func (s *Server) moveItems(req docReq, key string, opened, current any, prior *listChanges) (any, listChanges, error) {
	c, ok := req.changesTo(key, req.Values[key], opened, prior)
	if !ok {
		return nil, c, errPartConflict
	}
	if len(c.entries) == 0 {
		return current, c, nil
	}
	dir := docDir(req.Path)
	now, _, err := listNode(key, current, dir)
	if err != nil || now == nil || c.block != (now.Kind == yamlx.MapNode) {
		return nil, c, errPartConflict
	}
	moved, err := c.over(key, now)
	if err != nil {
		return nil, c, errPartConflict
	}
	return moved, c, nil
}

// untouchedList is a list the save does not edit, as the file (held) runs over
// the product now: the page's is the file's over the product as the page
// opened it. Such a save leaves the list's text as it is.
func (r docReq) untouchedList(key string, held *yamlx.Node, opened, current any) (any, bool) {
	if held == nil || !isNamedList(key) || len(r.ReleasedItems[key])+len(r.KeptItems[key]) > 0 {
		return nil, false
	}
	over := func(base any) (any, error) {
		list, _, err := listNode(key, base, docDir(r.Path))
		if err != nil {
			return nil, err
		}
		n, err := yamlx.ApplyList(key, list, held, assumptions.Options(nil))
		if err != nil {
			return nil, err
		}
		return pageValue(key, n)
	}
	if was, err := over(opened); err != nil || !sameValue(jsonRound(was), jsonRound(r.Values[key])) {
		return nil, false
	}
	now, err := over(current)
	return now, err == nil
}

// over is the changes applied to the product's list, as a page's value.
func (c listChanges) over(key string, list *yamlx.Node) (any, error) {
	var n *yamlx.Node
	var err error
	if c.block {
		n, err = yamlx.ApplyChanges(key, list, c.entries[0], assumptions.Options(nil))
	} else {
		n, err = yamlx.ApplyItemChanges(key, list, c.entries, assumptions.Options(nil))
	}
	if err != nil {
		return nil, err
	}
	return pageValue(key, n)
}

// settleItems puts back on a save's request the values that went back to the
// product's with one the user put on Base: a number's keys, a key's numbers.
// The page takes them too (updates).
func (s *Server) settleItems(req *docReq, updates map[string]partUpdate) map[string]partUpdate {
	if req.Kind != docLiability || req.Extends == "" || req.AllLines || req.Template || !slices.ContainsFunc(req.Overrides, isNamedList) || !s.sensitivityOverride(req.Path) {
		return updates
	}
	file, baseDoc, base := s.fileNode(req.Path), s.baseDocOf(*req), s.baseForSave(*req)
	for _, key := range slices.Clone(req.Overrides) {
		if _, op := req.Operators[key]; op || !isNamedList(key) || slices.Contains(req.Blanked, key) || req.Values[key] == nil {
			continue
		}
		c, ok := req.listChanges[key]
		if !ok {
			c, ok = req.changesTo(key, req.Values[key], base[key], changesIn(file.At(key), baseDoc.At(key)))
		}
		if !ok || !c.letGo {
			continue
		}
		value, own := base[key], len(c.entries) > 0
		if own {
			list, _, err := listNode(key, base[key], docDir(req.Path))
			if err != nil {
				continue
			}
			if value, err = c.over(key, list); err != nil {
				continue
			}
		} else {
			req.Overrides = slices.DeleteFunc(slices.Clone(req.Overrides), func(k string) bool { return k == key })
		}
		req.Values = maps.Clone(req.Values)
		req.Values[key] = value
		if updates == nil {
			updates = map[string]partUpdate{}
		}
		updates[key] = partUpdate{base[key], value, own}
	}
	return updates
}

// mixedItemWords is a number held apart from what gives it its meaning
// (yamlx.MixedItemError), in the page's words, with what to do.
func mixedItemWords(e *yamlx.MixedItemError) string {
	label := func(key string) string {
		if m, ok := liabilityItemMeta[listKey(e.Key)+"[]."+key]; ok && m.Name != "" {
			return m.Name
		}
		return "a setting"
	}
	_, noun := listNoun(e.Key)
	which := "the " + noun
	if e.Name != "" {
		which += fmt.Sprintf(" %q", e.Name)
	}
	if e.Follows {
		return fmt.Sprintf("%s of %s is not what it was in the product when this sensitivity was set, and the sensitivity keeps the earlier one. The product's own %s was not given for that. Pick Base on %s, or give %s in the sensitivity too.",
			label(e.By), which, label(e.Field), label(e.By), label(e.Field))
	}
	return fmt.Sprintf("%s of %s is not what it was in the product when this sensitivity was set, and the sensitivity gives only part of %s. The two parts would not mean the same. Pick Base on %s, or give all of it.",
		label(e.By), which, label(e.Field), label(e.Field))
}

// listNouns are what each named list's items are called, with the article,
// by the last part of the list's key (TestListNouns: every list has one).
var listNouns = map[string][2]string{
	expenseListKey:         {"an", "expense"},
	"commissions.items":    {"a", "commission"},
	"riders":               {"a", "rider"},
	"strategies":           {"an", "index strategy"},
	"secondary_guarantees": {"a", "secondary guarantee"},
	"glwb":                 {"a", "lifetime income rider"},
}

func listNoun(key string) (a, noun string) {
	n, ok := listNouns[key]
	if !ok {
		n, ok = listNouns[key[strings.LastIndex(key, ".")+1:]]
	}
	if !ok {
		return "an", "item"
	}
	return n[0], n[1]
}

// namedItemWords is a change the product no longer has a single item for,
// in the page's words: no file, line or key.
func namedItemWords(e *yamlx.NamedItemError) string {
	a, noun := listNoun(e.Key)
	switch {
	case strings.TrimSpace(e.Name) == "":
		return fmt.Sprintf("This sensitivity changes %s %s that has no name. Give it the name of %s %s in the product.", a, noun, a, noun)
	case strings.Contains(e.Reason, "multiple"):
		return fmt.Sprintf("The product has more than one %s named %q, so this sensitivity's change to it cannot be applied.", noun, e.Name)
	case strings.Contains(e.Reason, "unique"):
		return fmt.Sprintf("This sensitivity changes the %s %q twice. Keep one change.", noun, e.Name)
	}
	return fmt.Sprintf("The product no longer has %s %s named %q, which this sensitivity changes.", a, noun, e.Name)
}

// withChanges are a save's values with the lists given as changes in place.
func withChanges(values map[string]any, changes map[string]listChanges) map[string]any {
	values = maps.Clone(values)
	for k, c := range changes {
		if len(c.entries) > 0 {
			values[k] = c
		}
	}
	return values
}
