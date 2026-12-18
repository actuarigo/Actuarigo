package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A design as the page holds it (inner keys dotted) reads back through the
// loader: its collapsed line, its sentences, a withdrawal table's ages and
// years waited; a loader error goes to its inner key.
func TestDescribeIncomeRider(t *testing.T) {
	key := fdaContract + "glwb"
	zero := 0
	item := map[string]any{"name": "INC7", "roll_up.rate": 0.07, "roll_up.type": "simple", "roll_up.years": 10.0,
		"withdrawal_pct_by_age": []any{map[string]any{"age": 55.0, "value": 0.045}, map[string]any{"age": 65.0, "value": 0.05}},
		"utilization_by_age":    []any{map[string]any{"age": 65.0, "value": 1.0}}, "fee_pct": 0.0095, "fee_base": "account_value", "fee_years": 10.0,
		"benefit_base_bonus_pct": 0.1, "income_available.min_age": 60.0}
	d, err := describeValue(describeRequest{Product: "fda", Key: key, Index: &zero, Value: item})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Errors) > 0 || d.Summary != "4.5% at 55 · roll-up 7% simple for 10 years · step-ups · fee 0.95% of the account value" {
		t.Errorf("summary %q (%v)", d.Summary, d.Errors)
	}
	for _, w := range []string{"plus a bonus of 10% on premiums paid in the first 12 months", "rolls up by 7% per year, simple, for 10 years from issue, until the first withdrawal",
		"4.5% from 55, 5% from 65 of the base per year", "it can start from age 60", "The fee is 0.95% per year of the account value, taken monthly, for 10 policy years."} {
		if !strings.Contains(d.Text, w) {
			t.Errorf("read-back %q\nwants %q", d.Text, w)
		}
	}
	// A table: its ages and years waited.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wd.csv"), []byte("attained_age,years_waited,rate\n60,0,0.04\n60,1,0.045\n60,2,0.05\n61,0,0.041\n61,1,0.046\n61,2,0.051\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tab := map[string]any{"withdrawal_pct_table": "wd.csv", "utilization_by_age": []any{map[string]any{"age": 65.0, "value": 1.0}}}
	d, err = describeValue(describeRequest{Product: "fda", Key: key, Index: &zero, Value: tab, Path: filepath.Join(dir, "basis.yaml")})
	if err != nil || len(d.Errors) > 0 {
		t.Fatalf("%v %v", err, d.Errors)
	}
	if !strings.Contains(d.Text, "from wd.csv, by age at the first withdrawal and years waited (ages 60 to 61, 0 to 2 years waited)") ||
		d.Parts["withdrawal_pct_table"] != "Ages 60 to 61 at the first withdrawal × 0 to 2 years waited; held at the nearest age and years waited outside them." {
		t.Errorf("table: %q %v", d.Text, d.Parts)
	}
	// Both withdrawal keys: the loader's error, on the block.
	tab["withdrawal_pct_by_age"] = item["withdrawal_pct_by_age"]
	d, _ = describeValue(describeRequest{Product: "fda", Key: key, Index: &zero, Value: tab, Path: filepath.Join(dir, "basis.yaml")})
	if d.Text != "" || len(d.Errors) == 0 || !strings.Contains(d.Errors[0].Message, "give withdrawal_pct_by_age or withdrawal_pct_table, not both") {
		t.Errorf("both: %+v", d)
	}
}

// The GLWB field's value is one block or a list of designs: each reads
// from the file and back to the same YAML.
func TestIncomeRidersShape(t *testing.T) {
	f, ok := schemaField(fdaContract + "glwb")
	if !ok || f.Shape != kindItems {
		t.Fatalf("the glwb field: %+v", f.Shape)
	}
	one := map[string]any{"fee_pct": 0.01, "roll_up": map[string]any{"rate": 0.05, "years": 5.0}, "withdrawal_pct_by_age": []any{map[string]any{"age": 65.0, "value": 0.05}}}
	list := []any{map[string]any{"name": "A", "fee_pct": 0.01}, map[string]any{"name": "B", "fee_base": "account_value", "roll_up": map[string]any{"rate": 0.07, "years": 10.0}}}
	for _, raw := range []any{one, list} {
		page, err := normalize(f, raw)
		if err != nil {
			t.Fatal(err)
		}
		back, err := rawOf(f, page)
		if err != nil {
			t.Fatal(err)
		}
		if flow(back) != flow(raw) {
			t.Errorf("round trip:\n%s\n%s", flow(raw), flow(back))
		}
	}
	// Inner keys dotted; a number is a varied number (UI03: read per
	// policy), its one value a rule for every policy.
	page, _ := normalize(f, list)
	if l, ok := page.([]any); !ok || flow(l[1].(map[string]any)["roll_up.rate"]) != flow([]any{map[string]any{"when": map[string]any{}, "value": 0.07}}) {
		t.Errorf("a design's inner keys are dotted: %v", page)
	}
}

// glwb_rider's codes read as the line's designs: through the code table, a
// code is matched to a design or to none; another is not, and suggests the
// design its words name.
func TestRiderCodes(t *testing.T) {
	cf := &codedField{Codes: []codeRow{{Code: "G7", Policies: 3}, {Code: "NO", Policies: 2}, {Code: "inc5", Policies: 1}, {Code: "X", Policies: 4}}}
	choices := resolveRiderCodes(cf, map[string]string{"G7": "INC7", "NO": "none"}, []string{"INC5", "INC7"})
	if !slices.Equal(choices, []string{"INC5", "INC7", "none"}) {
		t.Errorf("choices %v", choices)
	}
	want := []codeRow{{Code: "G7", Policies: 3, Value: "INC7"}, {Code: "NO", Policies: 2, Value: "none"}, {Code: "inc5", Policies: 1, Unmatched: true, Suggest: "INC5"}, {Code: "X", Policies: 4, Unmatched: true}}
	if !slices.Equal(cf.Codes, want) || cf.Unmatched != 2 || cf.UnmatchedPolicies != 5 {
		t.Errorf("codes %+v, %d unmatched on %d", cf.Codes, cf.Unmatched, cf.UnmatchedPolicies)
	}
	// With no code table, a code is a design's exact name (the engine's
	// lookup, ContractTerms.GLWBDesign) or none in any case; a design named
	// in another case is unmatched and suggested.
	cf = &codedField{Codes: []codeRow{{Code: "INC5", Policies: 1}, {Code: "inc5", Policies: 1}, {Code: "NONE", Policies: 1}}}
	resolveRiderCodes(cf, nil, []string{"INC5"})
	want = []codeRow{{Code: "INC5", Policies: 1, Value: "INC5"}, {Code: "inc5", Policies: 1, Unmatched: true, Suggest: "INC5"}, {Code: "NONE", Policies: 1, Value: "none"}}
	if !slices.Equal(cf.Codes, want) || cf.Unmatched != 1 {
		t.Errorf("no table: %+v", cf.Codes)
	}
}
