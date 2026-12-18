package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// sgPageItem is a guarantee written in YAML as the page holds it (the
// item through the list field's normalize, as the document's load gives
// the page).
func sgPageItem(t *testing.T, y string) map[string]any {
	t.Helper()
	var node any
	if err := yaml.Unmarshal([]byte("["+y+"]"), &node); err != nil {
		t.Fatalf("%s: %v", y, err)
	}
	f, _ := schemaField(sgListKey(ulPrefix))
	nv, err := normalize(f, jsonRound(node))
	if err != nil {
		t.Fatalf("%s: %v", y, err)
	}
	return nv.([]any)[0].(map[string]any)
}

// sgInput is one input of a guarantee for the source grid: its kind's
// item without it (head, YAML), its key, a typed value and what the
// read-back says of it, and its forms read per policy: a column, a table
// (a file of the folder) and rules, each "" where the page does not offer
// it.
type sgInput struct {
	kind, head, key  string
	typed, typedSays string
	column           string
	table            string
	rules            string
	// with is another key the input needs beside it (interest bonus and
	// its year, the two loads split at target).
	with string
}

// The grid's sources, in order.
var sgSources = []string{"typed", "in-force column", "table", "rules"}

func sgInputs() []sgInput {
	const (
		shadow = "name: g, kind: shadow_account, lifetime: true, credited_rate_by_policy_year: [0.05]"
		cumul  = "name: g, kind: cumulative_premium, lifetime: true, minimum_premium_annual: 1000"
		spec   = "name: g, kind: specified_premium, lifetime: true, specified_premium_annual: 1200"
		num    = "{from_inforce: col_x}"
		tab    = "{from_table: t.csv}"
		vtab   = "{from_table: tv.csv}"
		rul    = "[{sex: male, value: 3}, {value: 4}]"
		vrul   = "[{sex: male, value: [0.03]}, {value: [0.04]}]"
	)
	return []sgInput{
		{"specified_premium", "name: g, kind: specified_premium, specified_premium_annual: 1200", "to_age", "92", "to age 92", num, tab, "[{sex: male, value: 90}, {value: 95}]", ""},
		{"specified_premium", "name: g, kind: specified_premium, specified_premium_annual: 1200", "to_policy_year", "25", "for 25 policy years", num, tab, "[{sex: male, value: 20}, {value: 30}]", ""},
		{"shadow_account", "name: g, kind: shadow_account, lifetime: true", "credited_rate_by_policy_year", "[0.055]", "5.5%", num, vtab, vrul, ""},
		{"shadow_account", shadow, "interest_bonus_from_year", "11", "from policy year 11", num, tab, rul, "interest_bonus: 0.005"},
		{"shadow_account", shadow, "interest_bonus", "0.005", "0.5%", num, tab, "[{sex: male, value: 0.005}, {value: 0.004}]", "interest_bonus_from_year: 11"},
		{"shadow_account", shadow, "premium_load_by_policy_year", "[0.1]", "10%", num, vtab, vrul, ""},
		{"shadow_account", shadow, "premium_load_up_to_target_by_policy_year", "[0.12]", "12%", num, vtab, vrul, "premium_load_excess_by_policy_year: [0.02]"},
		{"shadow_account", shadow, "premium_load_excess_by_policy_year", "[0.02]", "2%", num, vtab, vrul, "premium_load_up_to_target_by_policy_year: [0.12]"},
		{"shadow_account", shadow, "negative_balance_rate", "0.08", "8%", num, tab, "[{sex: male, value: 0.08}, {value: 0.07}]", ""},
		{"shadow_account", shadow, "per_1000_face_monthly_by_policy_year", "[0.05]", "0.05", num, vtab, vrul, ""},
		{"shadow_account", shadow, "policy_fee_monthly", "7.5", "7.5 per month", num, tab, rul, ""},
		{"shadow_account", shadow, "pct_of_av_annual", "0.001", "0.1%", num, "{from_table: ts.csv}", "[{sex: male, value: 0.001}, {value: 0.002}]", ""},
		{"shadow_account", shadow, "coi.table", "ulsg_coi.csv", "ulsg_coi.csv", "", "", "[{sex: male, value: ulsg_coi.csv}, {value: ulsg_coi_f.csv}]", ""},
		{"shadow_account", shadow, "coi.scalar", "1.2", "× 1.2", num, tab, rul, "coi.table: ulsg_coi.csv"},
		{"shadow_account", shadow, "coi.additive", "0.001", "+ 0.001", num, tab, rul, "coi.table: ulsg_coi.csv"},
		{"shadow_account", shadow, "coi_by_attained_age", "{start_age: 0, rates: [1, 2]}", "by attained age from age 0", "", "", "[{sex: male, value: {start_age: 0, rates: [1]}}, {value: {start_age: 0, rates: [2]}}]", ""},
		{"shadow_account", shadow, "opening_value", "1000", "1,000", num, tab, rul, ""},
		{"cumulative_premium", "name: g, kind: cumulative_premium, lifetime: true", "minimum_premium_annual", "1200", "1,200 per year", num, tab, rul, ""},
		{"cumulative_premium", cumul, "interest_rate", "0.02", "2%", num, tab, "[{sex: male, value: 0.02}, {value: 0.01}]", ""},
		{"cumulative_premium", cumul, "premiums_paid", "5000", "5,000", num, tab, rul, ""},
		{"cumulative_premium", cumul, "minimum_due", "4000", "4,000", num, tab, rul, ""},
		{"specified_premium", "name: g, kind: specified_premium, lifetime: true", "specified_premium_annual", "2400", "2,400 per year", num, tab, rul, ""},
		{"specified_premium", spec, "premiums_paid", "5000", "5,000", num, tab, rul, ""},
		{"specified_premium", spec, "minimum_due", "4000", "4,000", num, tab, rul, ""},
	}
}

// sgSourceSays is what the read-back must say of an input read per policy
// from a source: the column's name, the table's file, or rules.
func sgSourceSays(source string) string {
	switch source {
	case "in-force column":
		return "col_x"
	case "table":
		return "tv.csv|ts.csv|t.csv"
	}
	return "by rules"
}

// sgItemYAML is the input's guarantee with the input given as value.
func sgItemYAML(in sgInput, value string) string {
	y := in.head
	if in.with != "" {
		y += ", " + in.with
	}
	if k, sub, nested := strings.Cut(in.key, "."); nested { // coi.table, coi.scalar
		with := ""
		if strings.HasPrefix(in.with, k+".") { // the block's other key beside it
			_, w, _ := strings.Cut(in.with, ".")
			with = ", " + w
			y = in.head
		}
		return fmt.Sprintf("{%s, %s: {%s: %s%s}}", y, k, sub, value, with)
	}
	return fmt.Sprintf("{%s, %s: %s}", y, in.key, value)
}

// TestGuaranteeReadBackSources walks every input of the three kinds of
// guarantee and each source the page offers (a typed value, an in-force
// column, a table, Varies by… rules): the guarantee's read-back, its text
// and its collapsed summary together, states the figure typed or names
// where each policy's figure comes from; never a number the run does not
// use (finding 111: a table's specified premium read back as 0). The grid
// is in the report (GUARANTEE_GRID=1 logs it).
func TestGuaranteeReadBackSources(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"t.csv":          "sex,value\nM,3\nF,4\n",
		"ts.csv":         "sex,value\nM,0.003\nF,0.004\n",
		"tv.csv":         "sex,policy_year,rate\nM,1,0.03\nF,1,0.04\n",
		"ulsg_coi.csv":   "issue_age,policy_year,rate\n0,1,3.3\n",
		"ulsg_coi_f.csv": "issue_age,policy_year,rate\n0,1,2.2\n",
	} {
		os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644)
	}
	path := filepath.Join(dir, "product.yaml")
	zero := 0
	var grid []string
	for _, in := range sgInputs() {
		forms := map[string]string{"typed": in.typed, "in-force column": in.column, "table": in.table, "rules": in.rules}
		row := []string{in.kind, in.key}
		for _, src := range sgSources {
			form := forms[src]
			if form == "" {
				row = append(row, "not offered")
				continue
			}
			y := sgItemYAML(in, form)
			d, err := describeValue(describeRequest{Key: sgListKey(ulPrefix), Index: &zero, Value: sgPageItem(t, y), Path: path})
			if err != nil || len(d.Errors) > 0 {
				t.Errorf("%s from %s (%s): %v %v", in.key, src, y, err, d.Errors)
				row = append(row, "error")
				continue
			}
			says := d.Text + " | " + d.Summary
			want := in.typedSays
			if src != "typed" {
				want = sgSourceSays(src)
			}
			found := ""
			for _, w := range strings.Split(want, "|") {
				if strings.Contains(says, w) {
					found = w
				}
			}
			if found == "" {
				t.Errorf("%s from %s: the read-back says neither the figure nor the source (%q):\n%s", in.key, src, want, says)
			}
			row = append(row, sgGridCell(in, src, d.Text, found))
		}
		grid = append(grid, strings.Join(row, " | "))
	}
	if os.Getenv("GUARANTEE_GRID") != "" {
		t.Logf("\n%s", strings.Join(grid, "\n"))
	}
}

// sgGridCell is the sentence of text naming what was found, for the grid.
func sgGridCell(_ sgInput, _ string, text, found string) string {
	for _, s := range strings.SplitAfter(text, ". ") {
		if strings.Contains(s, found) {
			return strings.TrimSpace(s)
		}
	}
	return "(summary) " + found
}
