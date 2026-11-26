package gui

// UP2c: the places of a valuation's groups of blocks, the three subpages
// under Liabilities' groups (Exclusion test groups, Stochastic reserve
// aggregation, Amounts by group), each a kind of row any basis could use:
//
//   - vkYesNo: a yes or no the valuation's file holds (a test run or not),
//     drawn as its two-way choice, its options "true" and "false".
//   - vkGroupTable: the groups the engine forms for the valuation as it is
//     saved (compile.ExclusionGroupNames: the valuation's own groups, then
//     each category within each block no group lists), a line each, with
//     the business each tests together in words; the valuation's groups
//     (a list of {name, blocks}) combined and taken apart by name.
//   - vkGroupMarks: a list naming some of those groups (certified, not
//     material), a mark per group; a group the mark does not apply to
//     says so in words (Small) and has no control.
//   - vkBlockGroups: named sets of the valuation's blocks (a list of
//     {name, blocks}), a block in at most one.
//   - vkGroupNumbers: a number per group, one field of a list of
//     {group, <field>} (the amounts).
//
// The page draws each kind (web/pages/valuation_groups.js) and computes
// nothing: the groups, their words and what applies to each are the
// server's. A row's Parts are the words its kind draws, by key.

import (
	"fmt"
	"maps"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"weak"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

const (
	vkYesNo        = "yes_no"        // a yes or no in the file, drawn as its two-way choice (Options "true", "false")
	vkGroupTable   = "group_table"   // the groups the engine forms, the valuation's own combined and taken apart
	vkGroupNumbers = "group_numbers" // a number per group: one field of a list of {group, <field>}
)

// The words the group kinds draw (a row's Parts, by key).
const (
	textCombine      = "Combine groups…"
	textCombineTitle = "Combine groups"
	textCombineOK    = "Combine"
	textTakeApart    = "Take apart"
	textGroupHeading = "Group"
	textGroupName    = "Name"
	textGroupBlocks  = "Blocks"
	textAddSet       = "Add a set"
	textRemove       = "Remove"
	textCancel       = "Cancel"
	textNotForTerm   = "Not available for term"
	textNoGuarantee  = "None"
)

// The VM-20 reserving categories a group's marks read (regimes/us_stat/
// vm20/categories.yaml): the deterministic exclusion test is not used for
// term (6.B.1.b); only a universal life group with a secondary guarantee
// has one to call not material (6.B.1.a).
const (
	categoryTerm = "term"
	categorySG   = "ulsg"
)

// markApplies are, by a marks row's list (the key's last part), the
// category a group must hold for the mark to apply (need) or must not
// (not), and the words a group it does not apply to shows.
var markApplies = map[string]struct {
	need, not, words string
}{
	"det_certified":   {not: categoryTerm, words: textNotForTerm},
	"non_material_sg": {need: categorySG, words: textNoGuarantee},
}

var yesNoPlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		switch v := lookupPath(p.fileDoc(), h.Key).(type) {
		case bool:
			return fmt.Sprint(v)
		case nil:
			return nil
		default:
			return fmt.Sprint(v)
		}
	},
	Save: func(sv *valuationSaving, h valuationHome, in string, v any) error {
		if v == nil {
			putPath(sv.file, h.Key, nil)
			return nil
		}
		switch text := fmt.Sprint(v); text {
		case "true", "false":
			putPath(sv.file, h.Key, text == "true")
		default:
			sv.Refuse(in, fmt.Sprintf("%s: %v is not a value it takes", h.Label, v), false)
		}
		return nil
	},
}

var groupTablePlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		return lookupPath(p.fileDoc(), listPath(h))
	},
	Row: func(p *plainReader, h valuationHome, _ string, _ any, r *valuationRow) {
		gs := p.testGroups(chapterOf(h))
		r.Members = []valuationMember{}
		for _, g := range gs.groups {
			m := valuationMember{Name: g.name, Label: g.label, Small: g.business, Covered: g.named}
			for _, b := range g.blocks {
				m.Blocks = append(m.Blocks, valuationBlock{Name: b})
			}
			r.Members = append(r.Members, m)
		}
		r.Options = blockOptions(p.vc, gs.blocks)
		r.Parts = wordParts("count", countWords(len(gs.groups), "group", "groups"), "combine", textCombine, "title", textCombineTitle,
			"name", textGroupName, "blocks", textGroupBlocks, "ok", textCombineOK, "cancel", textCancel, "take_apart", textTakeApart, "group", textGroupHeading)
	},
	SaveMembers: func(sv *valuationSaving, h valuationHome, in string, byMember map[string]any) error {
		path := listPath(h)
		_, gone := saveNamedGroups(sv, path, byMember)
		// A group taken apart: its name leaves the lists naming groups.
		prefix := strings.TrimSuffix(path, ".exclusion_groups")
		for _, name := range gone {
			for _, e := range reporting.GroupElections {
				key := prefix + ".elections." + e
				names := savedStrings(sv, key)
				if i := slices.Index(names, name); i >= 0 {
					putPath(sv.file, key, nilIfEmpty(slices.Delete(names, i, i+1)))
				}
			}
			key := prefix + ".amounts"
			items := savedItems(sv, key)
			if kept := slices.DeleteFunc(slices.Clone(items), func(m map[string]any) bool { return fmt.Sprint(m["group"]) == name }); len(kept) != len(items) {
				putPath(sv.file, key, nilIfEmpty(itemsAny(kept)))
			}
		}
		return nil
	},
}

var groupMarksPlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		return lookupPath(p.fileDoc(), h.Key)
	},
	Row: func(p *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		marked := map[string]bool{}
		for _, x := range asList(raw) {
			marked[strings.TrimSpace(fmt.Sprint(x))] = true
		}
		applies, conditioned := markApplies[lastKey(h.Key)]
		r.Members = []valuationMember{}
		for _, g := range p.testGroups(chapterOf(h)).groups {
			m := valuationMember{Name: g.name, Label: g.label, Blank: h.Blank}
			if marked[g.name] {
				m.Value = "marked"
			}
			if conditioned && (applies.need != "" && !slices.Contains(g.categories, applies.need) || applies.not != "" && slices.Contains(g.categories, applies.not)) {
				m.Small = applies.words
			}
			r.Members = append(r.Members, m)
		}
	},
	SaveMembers: func(sv *valuationSaving, h valuationHome, _ string, byMember map[string]any) error {
		names := savedStrings(sv, h.Key)
		for _, g := range slices.Sorted(maps.Keys(byMember)) {
			on := fmt.Sprint(byMember[g]) == "marked"
			at := slices.Index(names, g)
			switch {
			case on && at < 0:
				names = append(names, g)
			case !on && at >= 0:
				names = slices.Delete(names, at, at+1)
			}
		}
		putPath(sv.file, h.Key, nilIfEmpty(names))
		return nil
	},
}

var blockGroupsPlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		return lookupPath(p.fileDoc(), listPath(h))
	},
	Row: func(p *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		r.Members = []valuationMember{}
		for _, x := range asList(raw) {
			m, _ := x.(map[string]any)
			name := strings.TrimSpace(fmt.Sprint(firstOf(m, "name")))
			vm := valuationMember{Name: name, Label: name}
			for _, b := range asList(m["blocks"]) {
				vm.Blocks = append(vm.Blocks, valuationBlock{Name: fmt.Sprint(b)})
			}
			r.Members = append(r.Members, vm)
		}
		r.Options = blockOptions(p.vc, p.testGroups(chapterOf(h)).blocks)
		r.Parts = wordParts("name", textGroupName, "blocks", textGroupBlocks, "add", textAddSet, "remove", textRemove)
	},
	SaveMembers: func(sv *valuationSaving, h valuationHome, in string, byMember map[string]any) error {
		saveNamedGroups(sv, listPath(h), byMember)
		return nil
	},
}

var groupNumbersPlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		return lookupEntries(p.fileDoc(), h.Key)
	},
	Row: func(p *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		given := map[string]any{}
		entries, _ := raw.([]plainEntry)
		for _, e := range entries {
			if _, seen := given[e.Name]; !seen { // a group listed twice: the first, as the engine reads it
				given[e.Name] = e.Value
			}
		}
		r.Members = []valuationMember{}
		for _, g := range p.testGroups(chapterOf(h)).groups {
			r.Members = append(r.Members, valuationMember{Name: g.name, Label: g.label, Small: g.business, Value: given[g.name], Blank: h.Blank})
		}
		r.Parts = wordParts("group", textGroupHeading)
	},
	SaveMembers: func(sv *valuationSaving, h valuationHome, in string, byMember map[string]any) error {
		path, field := listPath(h), lastKey(h.Key)
		items := savedItems(sv, path)
		for _, g := range slices.Sorted(maps.Keys(byMember)) {
			v, err := valuationValue(valuationHome{Label: h.Label + " for " + g, Kind: vkNumber}, byMember[g])
			if err != nil {
				sv.Refuse(in, uiMessage(err).Text, false)
				return nil
			}
			at := slices.IndexFunc(items, func(m map[string]any) bool { return fmt.Sprint(m["group"]) == g })
			if at < 0 {
				if v == nil {
					continue
				}
				items = append(items, map[string]any{"group": g})
				at = len(items) - 1
			}
			if v == nil {
				delete(items[at], field)
			} else {
				items[at][field] = fileNumber(v)
			}
			if len(items[at]) == 1 { // the group alone: nothing given for it
				items = slices.Delete(items, at, at+1)
			}
		}
		putPath(sv.file, path, nilIfEmpty(itemsAny(items)))
		return nil
	},
}

// saveNamedGroups writes the named groups of blocks sent (by name: its
// blocks, nil to take it apart) into the list at path: a block ticked in a
// group leaves any other (a block is in one group at most); a group with no
// block goes. It returns the list written and the names taken apart.
// Nothing is refused: the page offers only blocks of one legal entity
// together (blockOptions), and a name's "/" is written as "-".
func saveNamedGroups(sv *valuationSaving, path string, byMember map[string]any) ([]any, []string) {
	items := savedItems(sv, path)
	var gone []string
	for _, name := range slices.Sorted(maps.Keys(byMember)) {
		name := strings.TrimSpace(name)
		at := slices.IndexFunc(items, func(m map[string]any) bool { return strings.TrimSpace(fmt.Sprint(m["name"])) == name })
		var blocks []string
		for _, b := range asList(byMember[name]) {
			if b := strings.TrimSpace(fmt.Sprint(b)); b != "" && !slices.Contains(blocks, b) {
				blocks = append(blocks, b)
			}
		}
		if len(blocks) == 0 {
			if at >= 0 {
				items = slices.Delete(items, at, at+1)
				gone = append(gone, name)
			}
			continue
		}
		if name == "" {
			continue // a set with no name: nothing to write it under (the page sends none)
		}
		// A "/" names a blank group's category (<block>/<category>): a
		// name the user gives holds a "-" in its place.
		name = strings.ReplaceAll(name, "/", "-")
		if at < 0 {
			at = slices.IndexFunc(items, func(m map[string]any) bool { return strings.TrimSpace(fmt.Sprint(m["name"])) == name })
		}
		for i := range items {
			if i == at {
				continue
			}
			var kept []any
			for _, b := range asStrings(items[i]["blocks"]) {
				if !slices.Contains(blocks, b) {
					kept = append(kept, b)
				}
			}
			items[i]["blocks"] = kept
		}
		bs := make([]any, len(blocks))
		for i, b := range blocks {
			bs[i] = b
		}
		if at >= 0 {
			items[at]["blocks"] = bs
		} else {
			items = append(items, map[string]any{"name": name, "blocks": bs})
		}
	}
	// A group another's ticks left with no block goes.
	items = slices.DeleteFunc(items, func(m map[string]any) bool {
		if len(asStrings(m["blocks"])) > 0 {
			return false
		}
		gone = append(gone, strings.TrimSpace(fmt.Sprint(m["name"])))
		return true
	})
	list := itemsAny(items)
	putPath(sv.file, path, nilIfEmpty(list))
	if list == nil {
		list = []any{}
	}
	return list, gone
}

// testGroup is one group the engine forms: its name (the valuation's, or
// "<block>/<category>" for a blank one), its words, its blocks and
// reserving categories, and whether the valuation names it.
type testGroup struct {
	name, label, business string
	blocks, categories    []string
	named                 bool
}

// testGroupsOf are a chapter's groups as the engine forms them and the
// blocks they cover, in order.
type testGroupsOf struct {
	groups []testGroup
	blocks []string
}

// testGroups are the chapter's exclusion test groups as the engine forms
// them for the valuation as it is saved (compile.ExclusionGroupNames on the
// model as the current close reads it), read once per page.
func (p *plainReader) testGroups(chapter string) testGroupsOf {
	return groupsCache.of(p, chapter, func() testGroupsOf { return valuationTestGroups(p.s, p.vc, chapter) })
}

func valuationTestGroups(s *Server, vc *valuationCtx, chapter string) testGroupsOf {
	var out testGroupsOf
	if vc.plan == nil {
		return out
	}
	model, err := compile.PreviewModel(runner.Options{Projection: s.modelPath(), Reserves: vc.setup.Reserves, Nonforfeiture: vc.setup.Nonforfeiture, Financials: vc.setup.Financials}, vc.date, vc.setup.HorizonYears)
	if err != nil {
		return out // the close says why the model does not load: not this page's
	}
	plans := []*plan.Plan{vc.plan}
	names := compile.ExclusionGroupNames(vc.setup, plans, model)[chapter]
	// Each block's own groups, as a blank leaves them: the categories a
	// named group holds.
	blank := vc.setup
	blank.USStat.Chapters = maps.Clone(vc.setup.USStat.Chapters)
	if blank.USStat.Chapters == nil {
		blank.USStat.Chapters = map[string]reporting.ChapterChoices{}
	}
	cc := blank.USStat.Chapters[chapter]
	cc.ExclusionGroups = nil
	blank.USStat.Chapters[chapter] = cc
	own := compile.ExclusionGroupNames(blank, plans, model)[chapter]
	named, _ := compile.GroupsOf(vc.setup, model.Structure(), chapter, "exclusion_groups")
	cats := compile.CategoryWords(plans...)
	catWord := func(c string) string {
		if w, ok := cats[c]; ok {
			return w
		}
		return strings.ReplaceAll(c, "_", " ")
	}
	var blocks []string
	if st := model.Structure(); st != nil {
		for _, b := range st.Blocks {
			blocks = append(blocks, b.Name)
		}
	}
	// blockOf a blank group "<block>/<category>": its block and category.
	split := func(g string) (string, string) {
		for _, b := range blocks {
			if c, ok := strings.CutPrefix(g, b+"/"); ok {
				return b, c
			}
		}
		if i := strings.LastIndex(g, "/"); i >= 0 {
			return g[:i], g[i+1:] // a line in no block: "<line>/<category>"
		}
		return g, ""
	}
	for _, g := range own {
		if b, _ := split(g); !slices.Contains(out.blocks, b) {
			out.blocks = append(out.blocks, b)
		}
	}
	for _, name := range names {
		i := slices.IndexFunc(named, func(g reporting.BlockGroup) bool { return g.Name == name })
		if i < 0 {
			b, c := split(name)
			out.groups = append(out.groups, testGroup{name: name, label: b, business: b + " · " + catWord(c), blocks: []string{b}, categories: []string{c}})
			continue
		}
		g := testGroup{name: name, label: name, named: true, blocks: slices.Clone(named[i].Blocks)}
		if len(g.blocks) == 0 {
			continue // keeps no block: the engine forms no group
		}
		var words []string
		for _, b := range g.blocks {
			for _, x := range own {
				if xb, c := split(x); xb == b {
					words = append(words, b+" · "+catWord(c))
					if !slices.Contains(g.categories, c) {
						g.categories = append(g.categories, c)
					}
				}
			}
		}
		g.business = strings.Join(words, ", ")
		out.groups = append(out.groups, g)
	}
	return out
}

// groupsCache holds each page read's groups (a plainReader's), so the
// rows of one read share one load of the model; an entry goes with its
// reader.
var groupsCache = &readerCache{m: map[weak.Pointer[plainReader]]map[string]testGroupsOf{}}

type readerCache struct {
	mu sync.Mutex
	m  map[weak.Pointer[plainReader]]map[string]testGroupsOf
}

func (c *readerCache) of(p *plainReader, key string, build func() testGroupsOf) testGroupsOf {
	wp := weak.Make(p)
	c.mu.Lock()
	byKey, ok := c.m[wp]
	if ok {
		if v, ok := byKey[key]; ok {
			c.mu.Unlock()
			return v
		}
	}
	c.mu.Unlock()
	v := build()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m[wp] == nil {
		c.m[wp] = map[string]testGroupsOf{}
		runtime.AddCleanup(p, func(k weak.Pointer[plainReader]) {
			c.mu.Lock()
			delete(c.m, k)
			c.mu.Unlock()
		}, wp)
	}
	c.m[wp][key] = v
	return v
}

// chapterOf is the chapter a row's key is under (us_stat.<chapter>.…).
func chapterOf(h valuationHome) string {
	parts := strings.Split(h.Key, ".")
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

// listPath is the list a row's key is a field of (…exclusion_groups for
// …exclusion_groups.blocks).
func listPath(h valuationHome) string {
	return strings.TrimSuffix(h.Key, "."+lastKey(h.Key))
}

func lastKey(key string) string {
	return key[strings.LastIndex(key, ".")+1:]
}

// blockOptions are blocks as a row's options: value and label its name,
// Description which blocks may go together in one group or set (its legal
// entity: a group lies within one, VM-20 2.A; compile.GroupsOf).
func blockOptions(vc *valuationCtx, blocks []string) []choiceItem {
	entity := map[string]string{}
	if st := vc.set.Structure; st != nil {
		for _, b := range st.Blocks {
			entity[b.Name] = b.Entity
		}
	}
	out := []choiceItem{}
	for _, b := range blocks {
		out = append(out, choiceItem{Value: b, Label: b, Description: entity[b]})
	}
	return out
}

// wordParts are words by key as a row's Parts.
func wordParts(kv ...string) []choiceItem {
	var out []choiceItem
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, choiceItem{Value: kv[i], Label: kv[i+1]})
	}
	return out
}

// savedValue is the value at path as this save leaves it so far: what an
// earlier row of the save wrote, else the file's (merged).
func savedValue(sv *valuationSaving, path string) any {
	var cur any = sv.file
	for _, k := range strings.Split(path, ".") {
		m, _ := cur.(map[string]any)
		v, has := m[k]
		if !has {
			return lookupPath(sv.s.plainReader(sv.vc).fileDoc(), path)
		}
		cur = v
	}
	return cur
}

// savedItems are the list at path's items (maps), copied.
func savedItems(sv *valuationSaving, path string) []map[string]any {
	var out []map[string]any
	for _, x := range asList(savedValue(sv, path)) {
		if m, ok := x.(map[string]any); ok {
			out = append(out, maps.Clone(m))
		}
	}
	return out
}

// savedStrings are the list at path's strings.
func savedStrings(sv *valuationSaving, path string) []string {
	return asStrings(savedValue(sv, path))
}

func asStrings(v any) []string {
	var out []string
	switch x := v.(type) {
	case []string:
		return slices.Clone(x)
	case []any:
		for _, s := range x {
			if s := strings.TrimSpace(fmt.Sprint(s)); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func itemsAny(items []map[string]any) []any {
	if len(items) == 0 {
		return nil
	}
	out := make([]any, len(items))
	for i, m := range items {
		out[i] = m
	}
	return out
}

// fileNumber is a number as the file writes it: a whole number as one (the
// YAML writer gives a large float an exponent, 1e+06, which reads back as
// text).
func fileNumber(v any) any {
	if f, ok := v.(float64); ok && f == math.Trunc(f) && math.Abs(f) < 1<<53 {
		return int64(f)
	}
	return v
}

// nilIfEmpty is a list, nil for none (the key then leaves the file).
func nilIfEmpty[T any](xs []T) any {
	if len(xs) == 0 {
		return nil
	}
	return xs
}
