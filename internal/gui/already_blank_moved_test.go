package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An edit above a list with a blank in it moves the list's line: the blank was
// there before, so the save is written; in a product's own file and in one
// based on another. A blank the save adds beside it is refused.
func TestBlankInListMovedDown(t *testing.T) {
	for _, child := range []bool{false, true} {
		for _, c := range []struct {
			name, key string
			v         any
			saved     bool
		}{
			{"above", "mortality.scalar", everyone(0.5), true},
			{"above, longer", "mortality.scalar", []any{map[string]any{"when": map[string]any{"smoker": "smoker"}, "value": 0.9}, map[string]any{"when": map[string]any{"sex": "male"}, "value": 0.5}, map[string]any{"when": map[string]any{"sex": "female"}, "value": 0.6}, map[string]any{"when": map[string]any{}, "value": 0.7}}, true},
			{"entry inserted before the blank", "lapse.rates_by_policy_year", []any{map[string]any{"when": map[string]any{}, "value": []any{0.1, 0.09, nil, 0.05}}}, false},
		} {
			path := fieldCopy(t, "liability_assumptions_term.yaml")
			raw, err := os.ReadFile("../../testdata/gui_emitted/liability_assumptions_term.yaml")
			if err != nil {
				t.Fatal(err)
			}
			const list = "  rates_by_policy_year: [0.1, ~, 0.05]\n"
			i, j := bytes.Index(raw, []byte("  rates_by_policy_year:")), bytes.Index(raw, []byte("  # Multiplies every lapse rate"))
			if child {
				path = filepath.Join(filepath.Dir(path), "child.yaml")
				writeFile(t, path, "format_version: 3\nextends: liability_assumptions_term.yaml\nmortality:\n  scalar:\n    - {issue_age: [0, 39], value: 0.12}\n    - {value: 0.2}\nlapse:\n"+list)
			} else {
				writeFile(t, path, string(raw[:i])+list+string(raw[j:]))
			}
			s := fixtureRun(t, path)
			d := apiGetDoc(t, s, docLiability, path, "term")
			req := reqFrom(d, "term")
			req.Values[c.key] = c.v
			line := func() int {
				b, _ := os.ReadFile(path)
				return bytes.Count(b[:max(0, bytes.Index(b, []byte("~, 0.05")))], []byte("\n"))
			}
			was := line()
			r := apiSaveDoc(t, s, req)
			after, _ := os.ReadFile(path)
			if r["saved"] != c.saved || c.saved && (was == line() || !strings.Contains(string(after), strings.TrimSpace(list))) {
				t.Errorf("child %v, %s: %v (line %d, then %d)\n%s", child, c.name, r, was, line(), after)
			}
		}
	}
}

// A sensitivity's own copy of a list of named items, and its changes to one by
// name, stay as they are written while a blank elsewhere in its file waits to be
// filled, and an item changed beside the blank is saved.
func TestBlankInListLeavesNamedItems(t *testing.T) {
	const blank = "lapse:\n  rates_by_policy_year: [0.1, ~, 0.05]\n"
	for _, c := range []struct{ name, items string }{
		{"a whole copy", "commissions:\n  items:\n    - {name: First-year commission, charged_on: premium, rate: 0.5, to_policy_year: 1} # mine\n    - {name: Renewal commission, charged_on: premium, rate_by_policy_year: [0.03], from_policy_year: 2}\n"},
		{"changes by name", "commissions:\n  items:\n    change_by_name:\n      - {name: First-year commission, rate: 0.5} # mine\n"},
	} {
		m := newListModel(t, listFollows[0])
		head := "format_version: 2\nextends: ../" + m.file + "\nbasis_name: act461\n"
		writeTestFile(t, m.child, head+c.items+blank)
		req := reqFrom(apiGetDoc(t, m.s, docLiability, m.child, m.product), m.product)
		if req.Values[m.key] == nil {
			t.Fatalf("%s: the page shows no items", c.name)
		}
		req.Values["lapse.additive"] = everyone(0.001)
		req.Overrides = append(req.Overrides, "lapse.additive")
		r := apiSaveDoc(t, m.s, req)
		if got := string(readFile(t, m.child)); r["saved"] != true || !strings.Contains(got, c.items) || !strings.Contains(got, "[0.1, ~, 0.05]") || !strings.Contains(got, "additive: 0.001") {
			t.Errorf("%s: another input: %v\n%s", c.name, r, got)
		}
		req = reqFrom(apiGetDoc(t, m.s, docLiability, m.child, m.product), m.product)
		setItem(t, req.Values[m.key], itemEdit{"First-year commission", "rate", anyRule(0.4)})
		r = apiSaveDoc(t, m.s, req)
		if got := string(readFile(t, m.child)); r["saved"] != true || !strings.Contains(got, "0.4") || strings.Contains(got, "rate: 0.5") || !strings.Contains(got, "[0.1, ~, 0.05]") {
			t.Errorf("%s: an item: %v\n%s", c.name, r, got)
		}
	}
}
