package gui

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/upgrade"
)

// ACT-484: a list of one item in a file that extends another was read as one
// rule with no value, so a save that touched it wrote the list as ~ and the
// file's own items were gone.

// ownLists are lists of every kind of document a page edits that a file over
// another can hold as its own, each with a file of the kind that gives it.
// (Strategies' weights and targets by year are in no fixture, and share the
// templates' code.)
var ownLists = []struct {
	kind      docKind
	base, key string
}{
	{docProjection, "examples_legacy/assets_coverage/projection.yaml", "lines_of_business"},
	{docProjection, "examples_legacy/assets_coverage/projection.yaml", "asset_portfolios"},
	{docProjection, "examples_legacy/assets_coverage/projection.yaml", "asset_strategies"},
	{docReinsurance, "examples_legacy/assets_coverage/treaties.yaml", "treaties"},
	{docSegments, "structure/group/segments.yaml", "segments"},
	{docBlocks, "structure/group/blocks.yaml", "blocks"},
	{docEntities, "structure/group/entities.yaml", "entities"},
	{docStrategy, "examples_legacy/assets_coverage/strategies/coverage_fixed.yaml", "templates"},
	{docStrategy, "strategies/assets_mix.yaml", "buckets"},
	{docPlan, "nb_fda.yaml", "issues"},
	{docValuation, "reporting/us_stat_two_entities/a/valuation.yaml", "us_stat.vm20.subgroups"},
}

// ownListTree is the test tree with a treaty file.
func ownListTree(t *testing.T) string {
	t.Helper()
	td := copyTree(t)
	err := os.WriteFile(filepath.Join(td, "examples_legacy", "assets_coverage", "treaties.yaml"), []byte("treaties:\n  - {name: first, form: coinsurance, quota_share: 0.4, allowance_pct_of_premium_by_policy_year: [0.1]}\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	return td
}

// overBase writes a file beside base that extends it and holds a list of its
// own, rows as given (nil: ~), with a note on it.
func overBase(t *testing.T, kind docKind, base, key string, rows []any) (path, text string) {
	t.Helper()
	list := "~"
	if rows != nil {
		b, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		list = string(b)
	}
	if slices.Contains(versionedKinds, kind) || kind == docProjection || kind == docPlan {
		text = fmt.Sprintf("format_version: %d\n", upgrade.Current(upgradeKind(kind)))
	}
	text += "extends: " + filepath.Base(base) + " # the base\n"
	parts, in := strings.Split(key, "."), ""
	for _, p := range parts[:len(parts)-1] {
		text += in + p + ":\n"
		in += "  "
	}
	text += in + parts[len(parts)-1] + ": " + list + " # its own\n"
	path = filepath.Join(filepath.Dir(base), "act484_child.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path, text
}

// saveTouched is the page's save of a file whose list was touched: the key is
// sent among those the file sets, whatever the list ended as.
func saveTouched(t *testing.T, kind docKind, path, key string, edit func([]any) []any) map[string]any {
	t.Helper()
	s := &Server{}
	req := reqFrom(apiGetDoc(t, s, kind, path, ""), "")
	l, _ := req.Values[key].([]any)
	req.Values[key] = edit(l)
	if !slices.Contains(req.Overrides, key) {
		req.Overrides = append(req.Overrides, key)
	}
	return apiSaveDoc(t, s, req)
}

// Touched and ended as it was (an item added and removed, moved and moved
// back), one item or two, a list leaves its file byte for byte; so does one
// the file sets to none, [] or ~.
func TestListEndsAsItWas(t *testing.T) {
	td := ownListTree(t)
	for _, c := range ownLists {
		base := filepath.Join(td, c.base)
		l := baseRows(t, c.kind, base, c.key)
		for what, rows := range map[string][]any{"one item": l[:1], "two items": {l[0], second(l)}, "[]": {}, "~": nil} {
			path, text := overBase(t, c.kind, base, c.key, rows)
			out := saveTouched(t, c.kind, path, c.key, func(l []any) []any { return append([]any{}, l...) })
			if after := string(rawText(t, path)); out["saved"] != true || after != text {
				t.Errorf("%s %s, %s: saved %v %v\n%s\nwas\n%s", c.kind, c.key, what, out["saved"], out["errors"], after, text)
			}
		}
	}
}

// A list left with one item is written with it: the only item edited, or one
// of two removed.
func TestListLeftWithOneItem(t *testing.T) {
	td := ownListTree(t)
	for _, c := range ownLists {
		base := filepath.Join(td, c.base)
		l := baseRows(t, c.kind, base, c.key)
		for what, rows := range map[string][]any{"edited": l[:1], "one of two removed": {l[0], second(l)}} {
			path, _ := overBase(t, c.kind, base, c.key, rows)
			out := saveTouched(t, c.kind, path, c.key, func(l []any) []any {
				if what == "edited" {
					m := l[0].(map[string]any)
					if _, named := m["name"]; named {
						m["name"] = "act484"
					}
				}
				return l[:1]
			})
			v, _ := lookup(parsedDoc(rawText(t, path)), c.key)
			if got, _ := v.([]any); out["saved"] != true || len(got) != 1 {
				t.Errorf("%s %s, %s: saved %v %v\n%s", c.kind, c.key, what, out["saved"], out["errors"], rawText(t, path))
			}
		}
	}
}

// Every item list of every schema, one item of it holding its first field: no
// save over a base takes it for blank.
func TestOneItemIsNotBlank(t *testing.T) {
	n := 0
	for kind := range documentSchemas {
		sch, err := schemaFor(kind)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range sch.Fields {
			if len(f.Item) == 0 {
				continue
			}
			n++
			v := []any{map[string]any{f.Item[0].Key: nil}}
			req := clearedBlanks(docReq{Kind: kind, Extends: "base.yaml", Overrides: []string{f.Key}, Values: map[string]any{f.Key: v}})
			if blankValue(v) || req.Values[f.Key] == nil || len(req.Blanked) > 0 {
				t.Errorf("%s %s: one item read as blank", kind, f.Key)
			}
		}
	}
	if n < 15 {
		t.Errorf("%d item lists, want every schema's", n)
	}
}

// baseRows are the items a base file gives a list.
func baseRows(t *testing.T, kind docKind, base, key string) []any {
	t.Helper()
	v, _ := lookup(parsedDoc(rawText(t, base)), key)
	l, _ := v.([]any)
	if len(l) == 0 {
		t.Fatalf("%s gives no %s", base, key)
	}
	return l
}

// second is a second item for a list: its own, else its first named again.
func second(l []any) any {
	if len(l) > 1 {
		return l[1]
	}
	m := maps.Clone(l[0].(map[string]any))
	m["name"] = "second"
	return m
}

// Structure › Entities: a block or an entity added and removed again before
// the save leaves the file's own list, over a base, byte for byte.
func TestStructureListEndsAsItWas(t *testing.T) {
	for kind, c := range map[string]struct {
		own     string
		changes []entityChange
	}{
		"blocks":   {"blocks:\n  - {name: a1, entity: A, fungibility: pooled, lines: [term]} # its note\n", []entityChange{{Op: "add_block", Name: "a3", Entity: "A"}, {Op: "remove_block", Name: "a3"}}},
		"entities": {"entities:\n  - {name: A, label: A, year_end: 12-31} # its note\n  - {name: B, label: Bee}\n", []entityChange{{Op: "add_entity", Name: "C"}, {Op: "remove_entity", Name: "C"}}},
	} {
		s, dir := entitiesModel(t)
		path, base := filepath.Join(dir, kind+".yaml"), filepath.Join(dir, kind+"_base.yaml")
		if err := os.Rename(path, base); err != nil {
			t.Fatal(err)
		}
		text := "format_version: 1\nextends: " + kind + "_base.yaml\n" + c.own
		os.WriteFile(path, []byte(text), 0o644)
		if _, err := saveEntities(t, s, c.changes...); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
		if after := string(rawText(t, path)); after != text {
			t.Errorf("%s:\n%s\nwas\n%s", kind, after, text)
		}
	}
}

// A product's own lists over a base (riders, strategies, guarantees, cost
// items) of one item, touched and ended as they were: the file's bytes.
func TestLiabilityListEndsAsItWas(t *testing.T) {
	td := copyTree(t)
	fx := fixtures(t, td)
	sch, err := schemaFor(docLiability)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, base := range slices.Sorted(maps.Keys(fx)) {
		if fx[base] != docLiability {
			continue
		}
		raw := parsedDoc(rawText(t, base))
		for _, f := range sch.Fields {
			v, _ := lookup(raw, f.Key)
			l, _ := v.([]any)
			if len(f.Item) == 0 || len(l) == 0 || seen[f.Key] {
				continue
			}
			seen[f.Key] = true
			path, text := overBase(t, docLiability, base, f.Key, l[:1])
			out := saveTouched(t, docLiability, path, f.Key, func(l []any) []any { return l })
			if after := string(rawText(t, path)); out["saved"] != true || after != text {
				t.Errorf("%s over %s: saved %v %v\n%s\nwas\n%s", f.Key, filepath.Base(base), out["saved"], out["errors"], after, text)
			}
		}
	}
	if len(seen) < 8 {
		t.Errorf("lists found: %v", seen)
	}
}

// Every field a file over another holds, of any kind (numbers, choices,
// paths, maps, lists of names, blocks, rules), touched and ended as it was:
// the file's bytes.
func TestEveryFieldEndsAsItWas(t *testing.T) {
	td := ownListTree(t)
	kinds := map[string]docKind{}
	for p, k := range fixtures(t, td) {
		if k == docProjection || k == docReinsurance || k == docFinancials || k == docPlan {
			kinds[p] = k
		}
	}
	for _, c := range ownLists {
		kinds[filepath.Join(td, c.base)] = c.kind
	}
	for f, k := range map[string]docKind{
		"examples_legacy/assets_coverage/assets/portfolio_assumptions.yaml": docPortfolio,
		"examples_legacy/assets_coverage/assets/bonds_assumptions.yaml":     docAssetClass,
		"examples_legacy/assets_coverage/assets/mortgage_assumptions.yaml":  docAssetClass,
	} {
		kinds[filepath.Join(td, f)] = k
	}
	fieldKinds := map[string]int{}
	for _, base := range slices.Sorted(maps.Keys(kinds)) {
		kind, raw := kinds[base], string(rawText(t, base))
		if strings.Contains(raw, "\nextends:") || strings.HasPrefix(raw, "extends:") {
			continue
		}
		sch, err := schemaFor(kind)
		if err != nil {
			t.Fatal(err)
		}
		// The file over a copy of itself: it holds every key the base has.
		baseCopy := filepath.Join(filepath.Dir(base), "act484_base.yaml")
		os.WriteFile(baseCopy, []byte(raw), 0o644)
		path, text := filepath.Join(filepath.Dir(base), "act484_child.yaml"), strings.TrimRight(raw, "\n")+"\nextends: act484_base.yaml\n"
		os.WriteFile(path, []byte(text), 0o644)
		s := &Server{}
		d, err := s.loadDoc(kind, path, "")
		if err != nil {
			t.Errorf("%s: %v", base, err)
			continue
		}
		if d.Version != d.Current && slices.Contains(versionedKinds, kind) {
			continue // a save rewrites it in the current format
		}
		req := reqFrom(apiGetDoc(t, s, kind, path, ""), "")
		doc := parsedDoc([]byte(text))
		for _, f := range sch.Fields {
			if v, held := lookup(doc, f.Key); held && v != nil {
				fieldKinds[f.Kind]++
				if !slices.Contains(req.Overrides, f.Key) {
					req.Overrides = append(req.Overrides, f.Key)
				}
			}
		}
		out := apiSaveDoc(t, s, req)
		if after := string(rawText(t, path)); out["saved"] != true || after != text {
			t.Errorf("%s %s: saved %v %v\n%s\nwas\n%s", kind, base, out["saved"], out["errors"], after, text)
		}
	}
	t.Log(fieldKinds)
}

// What is a rule with no value, and what an item: the page writes every rule
// with its when, so a rule with nothing typed is blank. A map with no key at
// all is an item nothing was typed in, never a rule.
func TestBlankRuleOrItem(t *testing.T) {
	when := map[string]any{}
	for _, c := range []struct {
		what  string
		m     map[string]any
		blank bool
	}{
		{"a rule with nothing typed", map[string]any{"when": when}, true},
		{"a rule emptied", map[string]any{"when": when, "value": nil}, true},
		{"a rule with no value", map[string]any{"when": when, "value": nil, "no_value": true}, true},
		{"a rule of 0", map[string]any{"when": when, "value": 0.0}, false},
		{"a rule for some, with no value", map[string]any{"when": map[string]any{"sex": "F"}, "value": nil}, false},
		{"a rule from a table", map[string]any{"when": when, "raw": map[string]any{"from_table": "a.csv"}}, false},
		{"an item", map[string]any{"name": "mine"}, false},
		{"an item with nothing typed", map[string]any{}, false},
	} {
		if got := blankValue([]any{c.m}); got != c.blank {
			t.Errorf("%s: blank %v, want %v", c.what, got, c.blank)
		}
	}
}
