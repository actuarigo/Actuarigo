package runner

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

func fdaBasis(t *testing.T) *assumptions.Basis {
	t.Helper()
	b, err := loadFixture(t, "../../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// specMix is the spec's example mix, on the FDA fixture.
const specMix = `issues: [{from: 2026-02, to: 2026-12, policies_per_month: 10}]
mix:
  every_policy:
    premium_mode: single
    pay_years: 1
  splits:
    plan_code: {SPDA7: 0.70, SPDA5: 0.30}
    sex: {M: 0.55, F: 0.45}
    issue_age: {45-49: 0.06, 50-54: 0.10, 55-59: 0.17, 60-64: 0.24, 65-69: 0.21, 70-74: 0.13, 75-79: 0.06, 80-84: 0.03}
    modal_premium: {25000: 0.20, 50000: 0.35, 100000: 0.30, 250000: 0.15}
  only:
    - when: {plan_code: SPDA5}
      issue_age: [60-64, 65-69, 70-74, 75-79, 80-84]
`

// The spec's example: 2 × 2 × 8 × 4 = 128 cells, 104 after the exception;
// SPDA5's cells keep their 30% and SPDA7's are unchanged; a band issues at
// its middle age rounded down; rows are positions in the crossing order.
func TestMixExceptionKeepsShare(t *testing.T) {
	p, err := LoadPlan(writePlan(t, specMix, "unused\n"), nil, projection.ProductFDA, fdaBasis(t))
	if err != nil {
		t.Fatal(err)
	}
	if !p.Mix || !p.Layout.Standard() || len(p.Cells) != 104 {
		t.Fatalf("mix %v, %d cells", p.Mix, len(p.Cells))
	}
	share := map[string]float64{}
	ages := map[int]bool{}
	for _, c := range p.Cells {
		share[c.ModelPoint.PlanCode] += c.Weight
		ages[c.ModelPoint.IssueAge] = true
		if c.ModelPoint.PlanCode == "SPDA7" {
			// unchanged: the product of its shares
			if c.ModelPoint.PremiumMode != projection.Single || c.ModelPoint.PayYears != 1 {
				t.Fatalf("every_policy not applied: %+v", c.ModelPoint)
			}
		}
	}
	if math.Abs(share["SPDA5"]-0.30) > 1e-12 || math.Abs(share["SPDA7"]-0.70) > 1e-12 {
		t.Errorf("shares %v, want SPDA5 0.30 and SPDA7 0.70", share)
	}
	for _, a := range []int{47, 52, 57, 62, 67, 72, 77, 82} {
		if !ages[a] {
			t.Errorf("no cell issued at %d (ages %v)", a, ages)
		}
	}
	// The first cell is SPDA7, M, 45-49, 25000: 0.7 × 0.55 × 0.06 × 0.2.
	c := p.Cells[0]
	if c.Row != 1 || c.ModelPoint.IssueAge != 47 || c.ModelPoint.ModalPremium != 25000 || math.Abs(c.Weight-0.7*0.55*0.06*0.2) > 1e-15 {
		t.Errorf("first cell %+v", c)
	}
	// SPDA5 starts at position 65 (64 SPDA7 cells), and its first ages
	// (45-49 … 55-59, three bands of four sizes) are removed: its first
	// cell kept is position 65 + 12.
	for _, c := range p.Cells {
		if c.ModelPoint.PlanCode == "SPDA5" {
			want := 0.3 * 0.55 * 0.24 * 0.2 * 0.3 / (0.3 * (1 - 0.06 - 0.10 - 0.17))
			if c.Row != 77 || c.ModelPoint.IssueAge != 62 || math.Abs(c.Weight-want) > 1e-15 {
				t.Errorf("first SPDA5 cell: row %d, age %d, weight %v (want 77, 62, %v)", c.Row, c.ModelPoint.IssueAge, c.Weight, want)
			}
			break
		}
	}
}

// A mix loads strictly: each error names its key.
func TestMixLoadErrors(t *testing.T) {
	issues := "issues: [{from: 2026-02, to: 2026-12, policies_per_month: 10}]\n"
	every := "  every_policy: {premium_mode: single, pay_years: 1, modal_premium: 50000}\n"
	big := "  splits:\n"
	for _, f := range []string{"plan_code", "cohort", "uw_class"} {
		var vals []string
		for i := range 30 {
			vals = append(vals, fmt.Sprintf("v%d: %v", i, 1.0/30))
		}
		big += "    " + f + ": {" + strings.Join(vals, ", ") + "}\n"
	}
	cases := map[string]string{
		"cells and mix: give one of them":                          issues + "cells: nb_cells.csv\nmix:\n" + every,
		"cells_layout is not used with mix":                        issues + "cells_layout: builtin:standard\nmix:\n" + every,
		"mix.splits.sex: the shares add up to 0.9, not 1":          issues + "mix:\n" + every + "  splits:\n    sex: {M: 0.5, F: 0.4}\n",
		"mix.splits.sex.F: share -0.5 must not be negative":        issues + "mix:\n" + every + "  splits:\n    sex: {M: 1.5, F: -0.5}\n",
		"mix.splits.color: color is not an in-force field":         issues + "mix:\n" + every + "  splits:\n    color: {red: 1}\n",
		"mix.splits.issue_age: 62-66 overlaps 60-64":               issues + "mix:\n" + every + "  splits:\n    issue_age: {60-64: 0.5, 62-66: 0.5}\n",
		"mix.splits.issue_age: 63 overlaps 60-64":                  issues + "mix:\n" + every + "  splits:\n    issue_age: {60-64: 0.5, 63: 0.5}\n",
		`mix.splits.issue_age: "old" is not an age or a band`:      issues + "mix:\n" + every + "  splits:\n    issue_age: {old: 1}\n",
		"mix.splits.modal_premium: modal_premium is set twice":     issues + "mix:\n" + every + "  splits:\n    modal_premium: {1000: 1}\n",
		"mix.every_policy.weight: weight cannot be set":            issues + "mix:\n  every_policy: {weight: 1}\n",
		"mix.every_policy.issue_date: issue_date cannot be set":    issues + "mix:\n  every_policy: {issue_date: 2026-01-01}\n",
		"mix.splits.account_value: account_value cannot be set":    issues + "mix:\n" + every + "  splits:\n    account_value: {1: 1}\n",
		"is over the limit of 10000":                               issues + "mix:\n" + every + big,
		"mix.only[0]: it removes every policy where sex F":         issues + "mix:\n" + every + "  splits:\n    sex: {M: 0.5, F: 0.5}\n    plan_code: {SPDA7: 0.5, SPDA5: 0.5}\n  only:\n    - when: {sex: F}\n      plan_code: []\n",
		"mix.only[0].when.smoker: smoker is not one of the splits": issues + "mix:\n" + every + "  splits:\n    sex: {M: 0.5, F: 0.5}\n  only:\n    - when: {smoker: Y}\n      sex: [M]\n",
		"mix.only[0].sex: X is not one of the split's values":      issues + "mix:\n" + every + "  splits:\n    sex: {M: 0.5, F: 0.5}\n    plan_code: {SPDA7: 1}\n  only:\n    - when: {plan_code: SPDA7}\n      sex: [X]\n",
		// The crossed cells are checked as a cells file's rows, numbered
		// by their position in the crossing order.
		"mix cell 2": issues + "mix:\n" + every + "  splits:\n    plan_code: {SPDA7: 1}\n    issue_age: {60: 1}\n    sex: {M: 0.5, Q: 0.5}\n",
	}
	b := fdaBasis(t)
	for want, plan := range cases {
		if _, err := LoadPlan(writePlan(t, plan, "unused\n"), nil, projection.ProductFDA, b); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v", want, err)
		}
	}
	// No cells, no mix: one cell at its blank meanings (UI02_2c); with no
	// parent, a blank sex is male (decided 2026-11-05). A sex
	// given and wrong (Q) is still refused ("mix cell 2" above).
	if p, err := LoadPlan(writePlan(t, issues, "unused\n"), nil, projection.ProductFDA, b); err != nil || len(p.Cells) != 1 || p.Cells[0].ModelPoint.Sex != assumptions.Male {
		t.Errorf("a plan with no cells and no mix: %v", err)
	}
	if yamlx.MaxPlanCells != 10_000 {
		t.Errorf("MaxPlanCells = %d", yamlx.MaxPlanCells)
	}
}

// A mix and the cells file in builtin:standard that lists its crossed cells
// with its weights (the cells an exception removes at weight 0, so that the
// rows are the same) run to byte-identical outputs.
func TestMixEqualsCells(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	const issues = "issues:\n  - {from: 2026-02, to: 2026-12, policies_per_month: 5000000}\n  - {from: 2027-01, to: 2028-12, policies_per_year: 50000000, growth_per_year: 0.05}\nsize: annual_premium\n"
	mix := issues + `mix:
  every_policy: {premium_mode: single, pay_years: 1}
  splits:
    plan_code: {SPDA7: 0.7, SPDA5: 0.3}
    sex: {M: 0.55, F: 0.45}
    issue_age: {55-59: 0.3, 60-64: 0.4, 70: 0.3}
    modal_premium: {50000: 0.6, 100000: 0.4}
  only:
    - when: {plan_code: SPDA5}
      issue_age: [60-64, 70]
`
	mixPath := filepath.Join(dir, "mix", "plan.yaml")
	os.MkdirAll(filepath.Dir(mixPath), 0o755)
	os.WriteFile(mixPath, []byte(mix), 0o644)
	p, err := LoadPlan(mixPath, nil, projection.ProductFDA, fdaBasis(t))
	if err != nil {
		t.Fatal(err)
	}
	// The cells file: every crossed cell, the removed ones at weight 0.
	weight := map[int]float64{}
	for _, c := range p.Cells {
		weight[c.Row] = c.Weight
	}
	var rows strings.Builder
	rows.WriteString("premium_mode,pay_years,plan_code,sex,issue_age,modal_premium,weight\n")
	pos := 0
	for _, plan := range []string{"SPDA7", "SPDA5"} {
		for _, sex := range []string{"M", "F"} {
			for _, age := range []int{57, 62, 70} {
				for _, prem := range []string{"50000", "100000"} {
					pos++
					fmt.Fprintf(&rows, "single,1,%s,%s,%d,%s,%s\n", plan, sex, age, prem, strconv.FormatFloat(weight[pos], 'g', -1, 64))
				}
			}
		}
	}
	if len(p.Cells) != 20 || weight[13] != 0 || weight[15] == 0 {
		t.Fatalf("%d cells; weights %v", len(p.Cells), weight)
	}
	cellsPath := filepath.Join(dir, "cells", "plan.yaml")
	os.MkdirAll(filepath.Dir(cellsPath), 0o755)
	os.WriteFile(filepath.Join(dir, "cells", "cells.csv"), []byte(rows.String()), 0o644)
	os.WriteFile(cellsPath, []byte(issues+"cells: cells.csv\ncells_layout: builtin:standard\n"), 0o644)
	line := func(plan string) string {
		return "  - name: spda\n    product: fda\n    assumptions: " + td + "/liability_assumptions_fda.yaml\n    new_business: " + plan + "\n"
	}
	a, _ := runQuiet(t, writeSalesProjection(t, filepath.Join(dir, "mix"), "projection.yaml", line(mixPath)), "")
	b, _ := runQuiet(t, writeSalesProjection(t, filepath.Join(dir, "cells"), "projection.yaml", line(cellsPath)), "")
	sameOutputs(t, a, b, func(rel string) bool { return strings.HasSuffix(rel, "load_report.csv") },
		filepath.Join(dir, "mix", "projection.yaml"), filepath.Join(dir, "cells", "projection.yaml"))
}

// Plan months before the projection's first month are left out with a
// warning (a plan from Nov 2026 in a projection starting Jan 2027 runs
// from Jan 2027), its growth still counted from the period's from.
func TestPlanMonthsBeforeStart(t *testing.T) {
	l, b := nbPreneed(t)
	p, err := LoadPlan(writePlan(t, "cells: nb_cells.csv\nissues: [{from: 2026-11, to: 2027-12, policies_per_year: 1200, growth_per_year: 0.1}]\n", ""), l, projection.ProductPreneed, b)
	if err != nil {
		t.Fatal(err)
	}
	p.Line = "preneed_new_sales"
	starts := make([]time.Time, 24)
	for m := range starts {
		starts[m] = time.Date(2027, 1+time.Month(m), 1, 0, 0, 0, 0, time.UTC)
	}
	issues, warns, err := p.schedule(starts)
	if err != nil {
		t.Fatal(err)
	}
	want := "preneed_new_sales: the sales plan's months Nov 2026 – Dec 2026 are before the projection's first month, Jan 2027; they are left out"
	if len(warns) != 1 || warns[0] != want {
		t.Errorf("warnings %q", warns)
	}
	if len(issues) != 12 || issues[0].month != 0 {
		t.Fatalf("%d issue months, first %v", len(issues), issues)
	}
	// Jan–Oct 2027 are the period's first year; Nov 2027 its second.
	if math.Abs(issues[0].total-100) > 1e-9 || math.Abs(issues[10].total-110) > 1e-9 {
		t.Errorf("totals %v, %v; want 100, 110", issues[0].total, issues[10].total)
	}
}

// The fixture nb_fda_mix.yaml is the spec's example and loads.
func TestMixFixture(t *testing.T) {
	p, err := LoadPlan("../../testdata/nb_fda_mix.yaml", nil, projection.ProductFDA, fdaBasis(t))
	if err != nil || len(p.Cells) != 104 || p.CellsText() != "mix of 104" {
		t.Fatalf("%v", err)
	}
}

func TestPlanMixPaddedNumbersStayDecimalAndCodesKeepSpelling(t *testing.T) {
	const plan = `issues: [{from: 2026-02, to: 2026-12, policies_per_month: 10}]
mix:
  every_policy: {issue_age: 060, modal_premium: 010, sex: M, pay_years: 1, premium_mode: single}
  splits:
    plan_code: {010: 0.50, 1e3: 0.50}
    uw_class: {08: 0.25, 8: 0.75}
  only:
    - when: {plan_code: 010}
      uw_class: [08]
`
	path := writePlan(t, plan, "unused\n")
	child := filepath.Join(filepath.Dir(path), "child.yaml")
	if err := os.WriteFile(child, []byte("extends: "+filepath.Base(path)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{path, child} {
		parts, err := ReadPlanParts(path)
		if err != nil {
			t.Fatal(err)
		}
		every, splits, only := parts.Mix.EveryPolicy, parts.Mix.Splits, parts.Mix.Only
		if every[0] != [2]string{"issue_age", "60"} || every[1] != [2]string{"modal_premium", "10"} ||
			strings.Join(splits[0].Values, ",") != "010,1e3" || strings.Join(splits[1].Values, ",") != "08,8" ||
			only[0].When[0] != [2]string{"plan_code", "010"} || strings.Join(only[0].Keep, ",") != "08" {
			t.Errorf("%s: got %+v", filepath.Base(path), *parts.Mix)
		}
	}
}
