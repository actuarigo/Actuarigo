package gui

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A named item's number given in one form, set on its page to a value of
// another kind and saved, then put back as it opened and saved, gives the
// file byte for byte as it was, through the save handler: a commission's
// rate (a number with a note, flow rules, block rules, rules with a note
// on the key's line, a column), its list by policy year (flow, block),
// and a secondary guarantee's To age (#538's item: a number with a note,
// flow rules), each through rules, a column and a number.
func TestItemRestoreAcrossKinds(t *testing.T) {
	rule := func(when map[string]any, v any) map[string]any { return map[string]any{"when": when, "value": v} }
	rules := []any{rule(map[string]any{"sex": "female"}, 0.07), rule(map[string]any{}, 0.05)}
	listRules := []any{rule(map[string]any{"sex": "female"}, []any{0.003}), rule(map[string]any{}, []any{0.002})}
	column := sgPageRead(map[string]any{"from_inforce": "face"})
	number := []any{rule(map[string]any{}, 0.05)}
	type mid struct {
		name string
		v    any
	}
	set := func(values map[string]any, list string, item int, key string, v any) map[string]any {
		var out map[string]any
		raw, _ := json.Marshal(values)
		json.Unmarshal(raw, &out)
		out[list].([]any)[item].(map[string]any)[key] = v
		return out
	}
	trip := func(t *testing.T, s *Server, path, product, list string, item int, key, name string, mids []mid, line string) {
		before, _ := os.ReadFile(path)
		d := apiGetDoc(t, s, docLiability, path, product)
		orig := reqFrom(d, product)
		orig.Line = line
		for _, m := range mids {
			req := reqFrom(d, product)
			req.Line = line
			req.Values = set(d.Values, list, item, key, m.v)
			if out := apiSaveDoc(t, s, req); out["saved"] != true {
				t.Errorf("%s through %s: %v", name, m.name, out)
				continue
			}
			mid, _ := os.ReadFile(path)
			if out := apiSaveDoc(t, s, orig); out["saved"] != true {
				t.Fatalf("%s through %s, put back: %v", name, m.name, out)
			}
			if after, _ := os.ReadFile(path); !bytes.Equal(after, before) {
				t.Errorf("%s through %s: put back is not the file as it was:\n%s\nin between:\n%s\nwas:\n%s", name, m.name, after, mid, before)
				os.WriteFile(path, before, 0o644)
			}
		}
	}
	const typed = "      rate: 0.06\n"
	for _, c := range []struct {
		name, text string
		mids       []mid
	}{
		{"a number with a note (R2)", "      rate: 0.06   # first year only\n", []mid{{"rules", rules}, {"a column", column}}},
		{"flow rules (R1)", "      rate: [{sex: female, value: 0.07}, {value: 0.04}]\n", []mid{{"a column", column}}},
		{"block rules", "      rate:\n        - {sex: female, value: 0.07}\n        - {value: 0.04}\n", []mid{{"a column", column}, {"a number", number}}},
		{"rules with a note on the key's line", "      rate:   # by sex\n        - {sex: female, value: 0.07}\n        - {value: 0.04}\n", []mid{{"a column", column}, {"a number", number}}},
		{"a column", "      rate: {from_inforce: face}\n", []mid{{"rules", rules}, {"a number", number}}},
		// A block keeps its own indentation, 4 in where the file's lists
		// are 2 in (the renewal rates are a flow list on their key's line).
		{"rules 4 in", "      rate:\n          - {sex: female, value: 0.07}\n          - {value: 0.04}\n", []mid{{"a column", column}, {"a table", sgPageRead(map[string]any{"from_table": "t.csv"})}}},
		{"a column 4 in", "      rate:\n          from_inforce: face\n", []mid{{"rules", rules}}},
	} {
		td := copyTree(t)
		p := filepath.Join(td, "liability_assumptions_fia.yaml")
		raw, _ := os.ReadFile(p)
		if !strings.Contains(string(raw), typed) {
			t.Fatal("the FIA commission is not as the test expects")
		}
		os.WriteFile(p, []byte(strings.Replace(string(raw), typed, c.text, 1)), 0o644)
		os.WriteFile(filepath.Join(td, "t.csv"), []byte("sex,value\nM,0.05\nF,0.07\n"), 0o644)
		trip(t, fixtureRun(t, p), p, "fia", "commissions.items", 0, "rate", "commission rate, "+c.name, c.mids, "")
	}
	// The rate as the item's first and last key, rules 4 in, through a column.
	const item = "    - name: First-year commission\n      charged_on: premium\n      rate: 0.06\n      to_policy_year: 1\n"
	rules4 := "      rate:\n          - {sex: female, value: 0.07}\n          - {value: 0.04}\n"
	for _, c := range []struct{ name, text string }{
		{"the first key", "    - rate:\n          - {sex: female, value: 0.07}\n          - {value: 0.04}\n      name: First-year commission\n      charged_on: premium\n      to_policy_year: 1\n"},
		{"the last key", "    - name: First-year commission\n      charged_on: premium\n      to_policy_year: 1\n" + rules4},
	} {
		td := copyTree(t)
		p := filepath.Join(td, "liability_assumptions_fia.yaml")
		raw, _ := os.ReadFile(p)
		if !strings.Contains(string(raw), item) {
			t.Fatal("the FIA commission is not as the test expects")
		}
		os.WriteFile(p, []byte(strings.Replace(string(raw), item, c.text, 1)), 0o644)
		trip(t, fixtureRun(t, p), p, "fia", "commissions.items", 0, "rate", "commission rate 4 in, "+c.name, []mid{{"a column", column}}, "")
	}
	const byYear = "      rate_by_policy_year: [0.0025]\n"
	for _, c := range []struct{ name, text string }{
		{"a flow list", "      rate_by_policy_year: [0.0025, 0.001]\n"},
		{"a block list (R3)", "      rate_by_policy_year:\n        - 0.0025\n        - 0.001\n"},
	} {
		td := copyTree(t)
		p := filepath.Join(td, "liability_assumptions_fia.yaml")
		raw, _ := os.ReadFile(p)
		os.WriteFile(p, []byte(strings.Replace(string(raw), byYear, c.text, 1)), 0o644)
		trip(t, fixtureRun(t, p), p, "fia", "commissions.items", 1, "rate_by_policy_year", "renewal rates by year, "+c.name, []mid{{"rules", listRules}}, "")
	}
	// A block list 4 in through a column.
	{
		td := copyTree(t)
		p := filepath.Join(td, "liability_assumptions_fia.yaml")
		raw, _ := os.ReadFile(p)
		os.WriteFile(p, []byte(strings.Replace(string(raw), byYear, "      rate_by_policy_year:\n          - 0.0025\n          - 0.001\n", 1)), 0o644)
		trip(t, fixtureRun(t, p), p, "fia", "commissions.items", 1, "rate_by_policy_year", "renewal rates by year, a block list 4 in", []mid{{"a column", column}}, "")
	}
	// The guarantee's To age (#538): the nlg guarantee is the list's second item.
	const nlg = "    - name: nlg\n      kind: shadow_account\n      to_age: 100\n"
	ends := []any{rule(map[string]any{"sex": "male"}, 92.0), rule(map[string]any{}, 90.0)}
	for _, c := range []struct {
		name, text string
		mids       []mid
	}{
		{"a number with a note (R2)", "    - name: nlg\n      kind: shadow_account\n      to_age: 100   # to 100\n", []mid{{"rules", ends}, {"a column", sgPageRead(map[string]any{"from_inforce": "sg_end"})}}},
		{"flow rules (R1)", "    - name: nlg\n      kind: shadow_account\n      to_age: [{sex: male, value: 92}, {value: 90}]\n", []mid{{"a column", sgPageRead(map[string]any{"from_inforce": "sg_end"})}}},
		{"rules 4 in", "    - name: nlg\n      kind: shadow_account\n      to_age:\n          - {sex: male, value: 92}\n          - {value: 90}\n", []mid{{"a column", sgPageRead(map[string]any{"from_inforce": "sg_end"})}, {"a table", sgPageRead(map[string]any{"from_table": "ends.csv"})}}},
	} {
		s, dir := sgEndModel(t, sgCells("92", 3))
		p := filepath.Join(dir, "product.yaml")
		raw, _ := os.ReadFile(p)
		if !strings.Contains(string(raw), nlg) {
			t.Fatal("the product's nlg guarantee is not as the test expects")
		}
		os.WriteFile(p, []byte(strings.Replace(string(raw), nlg, c.text, 1)), 0o644)
		d := apiGetDoc(t, s, docLiability, p, "ul")
		item := -1
		for i, it := range d.Values[sgListKey(ulPrefix)].([]any) {
			if it.(map[string]any)["name"] == "nlg" {
				item = i
			}
		}
		trip(t, s, p, "ul", sgListKey(ulPrefix), item, "to_age", "guarantee To age, "+c.name, c.mids, "ulsg")
	}
}
