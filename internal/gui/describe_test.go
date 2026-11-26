package gui

import (
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// strategyItem is an IUL strategy as the page holds it: cap solved on an
// earned rate, the mockup's SP500_CAP.
func strategyItem() map[string]any {
	flat := func(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }
	return map[string]any{"name": "SP500_CAP", "method": "cap", "term_months": 12.0, "index": map[string]any{"fixed_growth": 0.06},
		"cap_by_policy_year": flat([]any{0.09}), "renewal.solve": "cap", "renewal.guaranteed": flat(0.01),
		"renewal.budget":             flat(map[string]any{"earned_rate": map[string]any{"tenor": "5y", "spread": 0.0125}, "target_spread": 0.0225}),
		"renewal.pricing.volatility": flat(0.17), "renewal.pricing.risk_free": map[string]any{"tenor": "1y"}}
}

// POST /api/describe puts a list item in words through its loader, a whole
// list item by item, and gives each loader error its inner key.
func TestDescribeStrategies(t *testing.T) {
	key := iulKeys + ".strategies"
	zero := 0
	d, err := describeValue(describeRequest{Product: "iul", Key: key, Index: &zero, Value: strategyItem()})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Errors) > 0 || d.Summary != "100% of the return, capped at 9% · renewal: cap solved" ||
		d.Sub != "Index at 6% a year · 1-year point to point" || !strings.HasPrefix(d.Text, "This term: 100% of the index growth over 1 year") {
		t.Errorf("one item: %+v", d)
	}
	bad := strategyItem()
	delete(bad, "renewal.guaranteed")
	list, err := describeValue(describeRequest{Product: "iul", Key: key, Value: []any{strategyItem(), bad}})
	if err != nil {
		t.Fatal(err)
	}
	// A renewal's guaranteed rate left blank is 0 (UI02_2a): read back.
	if len(list.Items) != 2 || list.Items[0].Summary != d.Summary || list.Items[1].Text == "" || len(list.Items[1].Errors) != 0 {
		t.Fatalf("the list: %+v", list)
	}
	if _, err := describeValue(describeRequest{Key: "mortality.table", Value: "x.csv"}); err == nil {
		t.Error("a field with no describer: no error")
	}
}

// innerKey finds the key a loader error names after the item's key.
func TestInnerKey(t *testing.T) {
	const k = "fixed_indexed_annuity.strategies[2]"
	for msg, want := range map[string]string{
		k + " (CAP).cap_by_policy_year: must be at least 0":    "cap_by_policy_year",
		k + " (CAP): missing required key \"method\" (one of)": "method",
		k + " (CAP): renewal: missing required key \"solve\"":  "renewal",
		k + ": term_months: not a whole number":                "term_months",
		k + " (CAP): name must start with a letter":            "",
		"something else entirely":                              "",
	} {
		if got := innerKey(k, msg); got != want {
			t.Errorf("innerKey(%q) = %q, want %q", msg, got, want)
		}
	}
}

// Every field drawn with a widget of its own, and every V block (a layout
// item with read_back), has a read-back; every describer is an
// assumption's.
func TestDescriberCoverage(t *testing.T) {
	keys := map[string]bool{}
	for _, f := range assumptionFields {
		keys[f.Key] = true
	}
	tables := map[string]bool{}
	for _, l := range layouts() {
		for _, g := range l.Sections {
			for _, b := range g.Blocks {
				if b.Table != nil {
					tables[b.Table.Key] = true
					if d, ok := describers[b.Table.Key]; !ok || d.Block == nil {
						t.Errorf("table block %s has no block describer", b.Table.Key)
					}
				}
			}
		}
	}
	// A page's read-back (a block's itemReadBack) and a sub-page row's
	// summary may be a block describer too (a sensitivity's own groups'
	// read-backs included, layout_sensitivity.go).
	for p, l := range layouts() {
		for _, g := range withSensitivity(l, p).Sections {
			for _, b := range g.Blocks {
				if b.Summary != "" {
					tables[b.Summary] = true
					if d, ok := describers[b.Summary]; !ok || d.Block == nil {
						t.Errorf("sub-page %s's summary %s has no block describer", b.Sub, b.Summary)
					}
				}
				for _, it := range b.Items {
					if it.Kind == itemReadBack {
						tables[it.Key] = true
					}
				}
				// A widget's own describers (the shock grid's headings).
				ls := pageLayout{Sections: []layoutSection{{Blocks: []layoutBlock{b}}}}
				ls.walk(func(it layoutItem, _ string) {
					for _, k := range widgetDescribers[it.Widget] {
						tables[k] = true
					}
				})
			}
		}
	}
	for k, d := range describers {
		if d.Block != nil && !tables[k] {
			t.Errorf("block describer %s: no table block, read-back or summary has its key", k)
		}
		if d.Block == nil && !keys[k] {
			t.Errorf("describer %s: not an assumption key", k)
		}
	}
	for product, l := range layouts() {
		check := func(it layoutItem) {
			// A rows widget (Rows) draws rows on the page, not a block.
			if ((it.Widget != "" && !it.Rows && it.Kind != itemView) || it.ReadBack) && !hasDescriber(it.Key) {
				t.Errorf("%s: %s is drawn as a block with a widget or read-back but has no describer", product, it.Key)
			}
		}
		for _, it := range l.Header {
			check(it)
		}
		l.walk(func(it layoutItem, _ string) { check(it) })
	}
}

// The schema flags every field drawn as a block of its own: the composite
// kinds and the list and block fields; a layout item with a widget is a
// block, but one whose widget draws rows (Rows); and the schema says which
// fields have a read-back.
func TestBlockFlag(t *testing.T) {
	seen := 0
	for _, f := range liabilitySchema().Fields {
		want := blockKinds[f.Kind] || len(f.Item) > 0
		if f.IsBlock != want {
			t.Errorf("%s (%s): block %v, want %v", f.Key, f.Kind, f.IsBlock, want)
		}
		if f.IsBlock {
			seen++
		}
		if f.Described != hasDescriber(f.Key) {
			t.Errorf("%s: described %v", f.Key, f.Described)
		}
	}
	if seen < 10 {
		t.Errorf("only %d block fields", seen)
	}
	widgets := 0
	for _, l := range layouts() {
		l.walk(func(it layoutItem, _ string) {
			if it.Widget != "" && !it.Rows && !it.Groups {
				widgets++
				if !it.Block {
					t.Errorf("%s: a widget item without the block flag", it.Key)
				}
			}
		})
	}
	if widgets == 0 {
		t.Error("no widget items found")
	}
}

// Every kind in mapKinds and every composite kind (blockKinds) has a widget
// registered in the browser (ui.js' register(kind, fn)), so no block field
// falls back to a raw text box unnoticed.
func TestBlockKindsHaveWidgets(t *testing.T) {
	registered := map[string]bool{}
	call := regexp.MustCompile(`(?m)(?:^|[^.\w])register\("([^"]+)"`)
	err := fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		src, _ := fs.ReadFile(webFS, p)
		for _, m := range call.FindAllStringSubmatch(string(src), -1) {
			registered[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	kinds := maps.Clone(mapKinds)
	maps.Copy(kinds, blockKinds)
	for _, k := range slices.Sorted(maps.Keys(kinds)) {
		if !registered[k] {
			t.Errorf("%s has no widget registered in the browser (register(%q, ...))", k, k)
		}
	}
}
