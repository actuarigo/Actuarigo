package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// act351Model is a term model of two policies in a folder of its own: M1
// (male, 0.5 in the LapseAdj column, in the table) and F1 (female, a blank
// cell, no row in the table).
func act351Model(t *testing.T) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, text := range map[string]string{
		"inforce.csv": "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,MortTable,Channel,MortAdj,LapseAdj\n" +
			"M1,T10,M,40,2026-01-31,100000,0.00,1,annual,10,300.00,N,,,N,,10,,standard,nonsmoker,test,A,bank,,0.5\n" +
			"F1,T10,F,40,2026-01-31,100000,0.00,1,annual,10,300.00,N,,,N,,10,,standard,nonsmoker,test,A,bank,,\n",
		"adj.csv": "sex,value\nM,0.5\n",
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
			"  - {name: term, product: term, inforce: inforce.csv, inforce_layout: " + td + "/inforce_attributes_layout.yaml, assumptions: line.yaml, reserve_method: pv_cash_flows}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// act351Run runs the model with key at base ("" left out) and over written
// over it: in a file that extends it (child), a sensitivity's override
// (sensitivity) or an all-lines file (all_lines); over "" runs the base
// alone. It gives each policy's monthly results, less the assumptions'
// names.
func act351Run(t *testing.T, key, base, over, how string) (map[string]string, error) {
	t.Helper()
	dir := act351Model(t)
	block, leaf, _ := strings.Cut(key, ".")
	td, _ := filepath.Abs("../../testdata")
	text := "format_version: 2\nbasis_name: b\ndiscount_rate: 0.05\nlapse:\n  rates_by_policy_year: [0.10]\nmortality:\n  table: " + filepath.Dir(td) + "/tables/USA_Mortality/2015_preneed_basic_alb.csv\n"
	if base != "" {
		text = strings.Replace(text, block+":\n", block+":\n  "+leaf+": "+base+"\n", 1)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	change := block + ":\n  " + leaf + ": " + over + "\n"
	o := Options{Projection: filepath.Join(dir, "projection.yaml"), Out: filepath.Join(dir, "out"), Detail: "all", Financials: "none", Nonforfeiture: "none"}
	from := filepath.Join(o.Out, "term")
	switch {
	case over == "":
		write("line.yaml", text)
	case how == "child":
		write("base.yaml", text)
		write("line.yaml", "extends: base.yaml\n"+change)
	default:
		write("line.yaml", text)
		entry := "all_lines: over.yaml"
		if how == "sensitivity" {
			entry, change = "lines: {term: over.yaml}", "extends: line.yaml\n"+change
		}
		write("over.yaml", change)
		write("sensitivities.yaml", "sensitivities:\n  - name: s\n    "+entry+"\n")
		o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
		from = filepath.Join(o.Out, "sensitivities", "s", "term")
	}
	if err := Run(context.Background(), o); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, id := range []string{"M1", "F1"} {
		out[id] = mustReadFile(t, filepath.Join(from, id+"_cashflows.csv"))
	}
	return out, nil
}

var act351Keys = []struct {
	key   string
	blank float64 // what the key's blank stands for
}{{"lapse.scalar", 1}, {"mortality.scalar", 1}, {"lapse.additive", 0}}

// ACT-351, 1: a list of operators written in a file is refused, naming the
// key and what to write instead, whichever file it is in. Before, in a file
// over a base it replaced the base's value: 0.5 ran at 1 × 2 + 0.1.
func TestACT351OperatorListRefused(t *testing.T) {
	for _, k := range act351Keys {
		for _, how := range []string{"child", "sensitivity", "all_lines"} {
			for _, base := range []string{"0.5", "", "{from_inforce: lapse_adj}"} {
				for _, list := range []string{"[{times: 2}, {plus: 0.1}]", "[{times: 2}]"} {
					_, err := act351Run(t, k.key, base, list, how)
					want := k.key + ": one operator per key (times or plus), not a list of them; chain files to combine"
					if err == nil || !strings.Contains(err.Error(), want) {
						t.Errorf("%s: %s over %q (%s): %v, want %q", k.key, list, base, how, err, want)
					}
				}
			}
		}
	}
}

// ACT-351, 3 (and 2; owner, 2026-12-23): × or + over a value some policies
// leave blank reaches the blank ones too, at the number the key's blank
// stands for, whether the blank is a rule's value, a read's default, a cell
// or a record with no table row. Each run is that of the numbers typed. (A
// blank that stands for no number is left alone:
// internal/drift/blank_rules_test.go.)
func TestACT351OperatorOverBlank(t *testing.T) {
	for _, k := range act351Keys {
		for op, f := range map[string]func(x float64) float64{
			"{times: 1.25}": func(x float64) float64 { return x * 1.25 },
			"{plus: 0.1}":   func(x float64) float64 { return x + 0.1 },
		} {
			for _, c := range []struct {
				base  string
				x     float64
				blank string // the policies at the blank meaning
			}{
				{"[{sex: male, value: ~}, {value: 0.5}]", 0.5, "male"},
				{"[{sex: male}, {value: 0.5}]", 0.5, "male"},
				{"[{sex: male, value: 0.5}, {value: ~}]", 0.5, "female"},
				{"{from_inforce: lapse_adj, default: ~}", 0.5, "female"},
				{"{from_inforce: lapse_adj}", 0.5, "female"},
				{"{from_table: adj.csv}", 0.5, "female"},
				{"[{sex: male, from_table: adj.csv}, {sex: female, from_table: adj.csv}]", 0.5, "female"},
			} {
				got, err := act351Run(t, k.key, c.base, op, "child")
				if err != nil {
					t.Errorf("%s: %s over %s: %v", k.key, op, c.base, err)
					continue
				}
				want, err := act351Run(t, k.key, fmt.Sprintf("[{sex: %s, value: %v}, {value: %v}]", c.blank, f(k.blank), f(c.x)), "", "")
				if err != nil {
					t.Fatal(err)
				}
				for id := range want {
					if got[id] != want[id] {
						t.Errorf("%s: %s over %s: %s runs otherwise than with %s at %v, the rest at %v", k.key, op, c.base, id, c.blank, f(k.blank), f(c.x))
					}
				}
			}
		}
	}
}

// ACT-351, 4: a file with no rule for some policies stops the run, naming
// the policy, the key and what the policy is. (The page writes a rule for
// them: TestACT351AnyOtherDefault in internal/gui/e2e.)
func TestACT351NoRuleStops(t *testing.T) {
	for _, over := range []string{"", "{times: 1.25}"} {
		_, err := act351Run(t, "lapse.scalar", "[{sex: male, value: 0.8}]", over, "child")
		if err == nil || !strings.Contains(err.Error(), `F1: lapse.scalar: no rule matches sex F, issue age 40, plan "T10"`) {
			t.Errorf("over %q: %v", over, err)
		}
	}
}

// An operator given as a rule's value ({times: 1.25} for the men) is not a
// form a file takes: it is refused, naming the key, whichever file it is in
// and whatever the base gives. It never runs as a number.
func TestACT351OperatorInRuleRefused(t *testing.T) {
	for _, k := range act351Keys {
		for _, how := range []string{"child", "sensitivity", "all_lines"} {
			for _, base := range []string{"0.5", "", "[{sex: male, value: 0.5}, {value: 0.6}]"} {
				_, err := act351Run(t, k.key, base, "[{sex: male, value: {times: 1.25}}, {value: 0.7}]", how)
				if want := k.key + ".value takes a number, not a block of keys"; err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%s over %q (%s): %v, want %q", k.key, base, how, err, want)
				}
			}
		}
	}
}

// Any other on Default is saved as a number where the default is one, and ×
// scales it; a rule left blank in a file is scaled alike, as is the key left
// out (owner, 2026-12-23).
func TestACT351DefaultRowAndBlankUnderScale(t *testing.T) {
	run := func(base, over string) map[string]string {
		t.Helper()
		got, err := act351Run(t, "lapse.scalar", base, over, "child")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	const x = "{times: 2}"
	for _, c := range []struct{ base, same string }{
		{"[{sex: male, value: 0.8}, {value: 1}]", "[{sex: male, value: 1.6}, {value: 2}]"},
		{"[{sex: male, value: 0.8}, {value: ~}]", "[{sex: male, value: 1.6}, {value: 2}]"},
		{"[{sex: male, value: ~}, {value: ~}]", "2"},
		{"", "2"},
	} {
		got, want := run(c.base, x), run(c.same, "")
		for id := range want {
			if got[id] != want[id] {
				t.Errorf("%s over %q: %s runs otherwise than at %s", x, c.base, id, c.same)
			}
		}
	}
}
