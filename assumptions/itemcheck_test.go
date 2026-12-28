package assumptions

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Every value a file gives a list item's number (a rule's, a table's, a
// column's fallback, one value) is checked when the file loads, through the
// item's own build: out of range or a fraction where a whole number goes is
// a ValueError naming the input, the value and its place (ACT-425). What
// depends on the policy stays the record's.
func TestItemValuesCheckedAtLoad(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"years.csv": "sex,value\nmale,3\nfemale,2.5\n",
		"ok.csv":    "sex,value\nmale,0.01\nfemale,0.02\n",
		"from.csv":  "sex,value\nmale,3\nfemale,4\n",
		"ages.csv":  "plan_code,value\nA,60\nB,-5\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	item := func(s string) string {
		return "commissions:\n  items:\n    - {name: First, charged_on: premium, rate: 0.05, " + s + "}\n"
	}
	fixed := func(s string) string {
		return "fixed_indexed_annuity:\n  strategies:\n    - {name: FX, method: fixed, declared_rate_by_policy_year: [0.03], " + s + "}\n"
	}
	glwb := func(s string) string { return "account_value:\n  contract:\n    glwb: {" + s + "}\n" }
	for _, c := range []struct{ name, text, want string }{
		{"one value, a fraction", item("to_policy_year: 2.5"), "to_policy_year takes a whole number, not 2.5"},
		{"a rule's fraction", item("to_policy_year: [{sex: male, value: 3}, {value: 2.5}]"), "to_policy_year = 2.5 must be a whole number (rule 2)"},
		{"a table's fraction", item("to_policy_year: {from_table: years.csv}"), "to_policy_year = 2.5 must be a whole number (table years.csv, line 3)"},
		{"a fallback's fraction", item("to_policy_year: {from_inforce: years, default: 2.5}"), "to_policy_year: default 2.5 is not a whole number"},
		{"a rule out of range", item("from_policy_year: [{sex: male, value: 0}, {value: 1}]"), "from policy year 0 must be 1 or more (rule 1)"},
		{"in a block", glwb("fee_pct: [{sex: male, value: 0.01}, {value: 5}]"), "glwb.fee_pct = 5 is outside [0, 1] (rule 2)"},
		{"in a block's block", glwb("roll_up: {rate: [{sex: male, value: 1.5}, {value: 0.05}]}"), "roll_up.rate = 1.5 must be in [0, 1) (rule 1)"},
		{"a table out of range", glwb("income_available: {min_age: {from_table: ages.csv}}"), "min_age = -5 must not be negative (table ages.csv, line 3)"},
		{"beside another by policy", glwb("fee_pct: [{sex: male, value: 5}, {value: 0.01}], efficiency: {from_inforce: eff}"), "glwb.fee_pct = 5 is outside [0, 1] (rule 1)"},
		{"payments from a table", "endowment:\n  survival_benefits: {from_table: missing.csv}\n", "survival_benefits takes a list of payments"},
		{"in range", item("from_policy_year: 1, to_policy_year: [{sex: male, value: 3}, {}]"), ""},
		// How a value goes with another input is the record's, one of them
		// by policy or both.
		{"before the from year", item("from_policy_year: 3, to_policy_year: [{sex: male, value: 6}, {value: 2}]"), ""},
		{"after the to year", item("from_policy_year: {from_table: from.csv}, to_policy_year: 1"), ""},
		{"two that vary", item("from_policy_year: [{sex: male, value: 4}, {value: 1}], to_policy_year: [{sex: male, value: 6}, {value: 3}]"), ""},
		// Nor is a value judged against the default of an input the in-force
		// file gives for each policy.
		{"a floor, the ceiling from the in-force file", fixed("ceiling: {from_inforce: c}, floor: [{sex: male, value: 0.25}, {value: 0}]"), ""},
		{"a ceiling, the floor from the in-force file", fixed("floor: {from_inforce: f}, ceiling: [{sex: male, value: -0.5}, {value: 0.1}]"), ""},
		{"a floor never right", fixed("ceiling: {from_inforce: c}, floor: [{sex: male, value: -5}, {value: 0}]"), "(FX).floor = -5 must be greater than -1 (rule 1)"},
		// A rule's own table: named by the file's rule, the table and the
		// line; the policies it has no row for are no value of the file.
		{"a rule's table, in range", item("from_policy_year: [{plan: A, from_table: from.csv}, {value: 3}]"), ""},
		{"a rule's table, a fraction", item("to_policy_year: [{plan: C, value: 9}, {plan: D, from_table: years.csv}, {value: 4}]"), "to_policy_year = 2.5 must be a whole number (rule 2, table years.csv, line 3)"},
		{"a rule after a rule's table", glwb("fee_pct: [{plan: A, from_table: ok.csv}, {value: 7}]"), "glwb.fee_pct = 7 is outside [0, 1] (rule 2)"},
		{"two that vary, one never right", item("from_policy_year: [{sex: male, value: 4}, {value: 1}], to_policy_year: [{sex: male, value: 6}, {value: -3}]"), "to policy year -3 must be 1 or more (rule 2)"},
	} {
		path := filepath.Join(dir, "basis.yaml")
		if err := os.WriteFile(path, []byte("format_version: 2\n"+c.text), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadBasisWith(path, LoadOptions{Blocks: []string{"account_value", "fixed_indexed_annuity"}})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		case c.want != "" && strings.Contains(c.want, " = ") && len(yamlx.ValueErrors(err)) != 1:
			t.Errorf("%s: %d value errors in %v", c.name, len(yamlx.ValueErrors(err)), err)
		}
	}
}

// The eight inputs that took 2.5 and ran as 2, with no message (ACT-425),
// refuse it, as one value and by a rule.
func TestFractionNeverCutDown(t *testing.T) {
	dir := t.TempDir()
	item := func(v string) string {
		return "commissions:\n  items:\n    - {name: First, charged_on: premium, rate: 0.05, " + v + "}\n"
	}
	inputs := map[string]func(string) string{
		"from_policy_year": func(v string) string { return item("from_policy_year: " + v) },
		"to_policy_year":   func(v string) string { return item("to_policy_year: " + v) },
	}
	for _, block := range []string{"account_value", "fixed_indexed_annuity"} {
		for k, wrap := range map[string]string{"fee_years": "fee_years: V", "years": "roll_up: {rate: 0.05, years: V}", "after_policy_years": "income_available: {after_policy_years: V}"} {
			inputs[block+" "+k] = func(v string) string {
				return block + ":\n  contract:\n    glwb: {" + strings.Replace(wrap, "V", v, 1) + "}\n"
			}
		}
	}
	if len(inputs) != 8 {
		t.Fatal(len(inputs))
	}
	for name, text := range inputs {
		for v, ok := range map[string]bool{"2": true, "2.5": false, "[{sex: male, value: 2}, {value: 3}]": true, "[{sex: male, value: 2}, {value: 2.5}]": false} {
			path := filepath.Join(dir, "basis.yaml")
			if err := os.WriteFile(path, []byte("format_version: 2\n"+text(v)), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := LoadBasisWith(path, LoadOptions{Blocks: []string{"account_value", "fixed_indexed_annuity"}})
			if ok != (err == nil) || err != nil && !(strings.Contains(err.Error(), "whole number") && strings.Contains(err.Error(), name[strings.LastIndex(name, " ")+1:])) {
				t.Errorf("%s = %s: %v", name, v, err)
			}
		}
	}
}

// The load check's cost does not grow with a table's values but for the list
// of them: a build for each took 11 KB a value, 1 GB for a table of 100,000
// (ACT-425).
func TestItemCheckCostOfALargeTable(t *testing.T) {
	basis := func(rows int, last string) (*Basis, error) {
		dir := t.TempDir()
		var b strings.Builder
		b.WriteString("attr,value\n")
		for i := range rows - 1 {
			fmt.Fprintf(&b, "k%d,%v\n", i, 0.01+float64(i)*1e-7)
		}
		b.WriteString("last," + last + "\n")
		path := filepath.Join(dir, "basis.yaml")
		text := "format_version: 2\nfixed_indexed_annuity:\n  strategies:\n    - {name: S, method: fixed, declared_rate_by_policy_year: [0.03], floor: {from_table: big.csv}}\n"
		for file, body := range map[string]string{path: text, filepath.Join(dir, "big.csv"): b.String()} {
			if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return LoadBasisWith(path, LoadOptions{Blocks: []string{"fixed_indexed_annuity"}})
	}
	cost := func(rows int) (allocs, bytes float64) {
		b, err := basis(rows, "0")
		if err != nil {
			t.Fatal(err)
		}
		defer debug.SetGCPercent(debug.SetGCPercent(-1))
		var from, to runtime.MemStats
		runtime.ReadMemStats(&from)
		allocs = testing.AllocsPerRun(10, func() {
			if err := CheckItems(b); err != nil {
				t.Fatal(err)
			}
		})
		runtime.ReadMemStats(&to)
		return allocs, float64(to.TotalAlloc-from.TotalAlloc) / 11 // AllocsPerRun runs it once more, first
	}
	const rows = 10000
	small, smallBytes := cost(10)
	large, largeBytes := cost(rows)
	each := (largeBytes - smallBytes) / rows
	t.Logf("10 values: %.0f allocations, %.0f bytes; %d values: %.0f allocations, %.1f more bytes a value", small, smallBytes, rows, large, each)
	if large > small+2 || each > 20 {
		t.Errorf("%d values: %.0f allocations (10 values: %.0f), %.1f bytes a value, want at most two more and 20", rows, large, small, each)
	}
	if _, err := basis(rows, "-5"); err == nil || !strings.Contains(err.Error(), "floor = -5 must be greater than -1 (table big.csv, line 10001)") {
		t.Errorf("a bad value among %d: %v", rows, err)
	}
}

// Every value a file gives that is out of range is named, from both ends
// and in the file's order; a term is checked in whole years though the
// smallest and the largest are.
func TestItemValuesRefusedFromBothEnds(t *testing.T) {
	load := func(leaf, rules string) error {
		path := filepath.Join(t.TempDir(), "basis.yaml")
		text := "format_version: 2\nfixed_indexed_annuity:\n  strategies:\n    - {name: S, method: cap, index: {fixed_growth: 0.05}, cap_by_policy_year: [0.05], option_budget_pct_by_policy_year: [0.03], term_months: 12}\n  contract:\n    glwb: {fee_pct: 0.01}\n"
		text = strings.Replace(text, leaf, rules, 1)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadBasisWith(path, LoadOptions{Blocks: []string{"fixed_indexed_annuity"}})
		return err
	}
	for _, c := range []struct {
		leaf, rules string
		want        []string
	}{
		{"fee_pct: 0.01", "fee_pct: [{plan: A, value: 7}, {plan: B, value: 0.5}, {plan: C, value: -2}, {plan: D, value: 5}, {value: 0.1}]", []string{"= 7 is outside [0, 1] (rule 1)", "= -2 is outside [0, 1] (rule 3)", "= 5 is outside [0, 1] (rule 4)"}},
		{"term_months: 12", "term_months: [{plan: A, value: 12}, {plan: B, value: 30}, {plan: C, value: 7}, {value: 36}]", []string{"term_months = 30 must be a multiple of 12 (12 for an annual term) (rule 2)", "term_months = 7 must be a multiple of 12 (12 for an annual term) (rule 3)"}},
	} {
		err := load(c.leaf, c.rules)
		if err == nil || len(yamlx.ValueErrors(err)) != len(c.want) {
			t.Errorf("%s: %v, want %d refused", c.rules, err, len(c.want))
			continue
		}
		at := 0
		for _, w := range c.want {
			i := strings.Index(err.Error()[at:], w)
			if i < 0 {
				t.Errorf("%s: %v, want %q after the ones before", c.rules, err, w)
				break
			}
			at += i
		}
	}
}

// A fraction met as a policy is read is said with the rule or the table that
// gives it, and an improvement's number out of range is a check of the value
// (a save giving it is refused).
func TestFractionNamesItsRule(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "years.csv"), []byte("sex,value\nmale,2012\nfemale,2012.5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	load := func(improvement string) (*Basis, error) {
		path := filepath.Join(dir, "basis.yaml")
		if err := os.WriteFile(path, []byte("format_version: 2\nmortality:\n  improvement: "+improvement+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return LoadBasisWith(path, LoadOptions{})
	}
	for give, want := range map[string]string{
		"[{sex: male, value: 2012}, {value: 2012.5}]":         "base_year: the value 2012.5 is not a whole number (rule 2)",
		"[{sex: male, value: 2012}, {from_table: years.csv}]": "base_year: the value 2012.5 is not a whole number (rule 2, table years.csv, line 3)",
		"{from_table: years.csv}":                             "base_year: the table's value 2012.5 is not a whole number",
	} {
		b, err := load("{rate: 0.01, base_year: " + give + "}")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.Improvement.For(Policy{Sex: Female}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", give, err, want)
		}
	}
	for _, x := range []string{"rate: 5", "rate: -1", "rate: 0.01, base_year: 1000", "rate: 0.01, last_year: 2030.5", "rate: 0.01, last_year: 9999", "rate: 0.01, years: 0", "rate: 0.01, years: 2.5"} {
		if _, err := load("{" + x + "}"); len(yamlx.ValueErrors(err)) != 1 {
			t.Errorf("%s: %v, want one check of the value", x, err)
		}
	}
}
