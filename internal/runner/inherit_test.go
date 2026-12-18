package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The inheritance order (UI02_2c): a field a cell does not give comes from
// the parent's recent sales, then the parent's whole file, then (left out)
// its blank meaning.
func TestInheritOrder(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	fields := []string{"plan_code", "sex", "premium_mode", "db_option", "smoker", "face", "modal_premium", "issue_age"}
	tally := newInheritTally(fields, val)
	old := time.Date(2019, 5, 1, 0, 0, 0, 0, time.UTC)
	recent := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	//                   plan  sex  mode       db   smoker face      premium issue age
	tally.add(old, 100, []string{"A", "M", "annual", "A", "", "100000", "1000", "40"})
	tally.add(recent, 2, []string{"B", "", "monthly", "", "", "50000", "100", "30"})
	tally.add(recent, 1, []string{"B", "", "annual", "", "", "70000", "1200", "33"})
	got := tally.values()
	want := map[string]string{
		"plan_code":     "B",        // recent sales, though the whole file has more A
		"premium_mode":  "monthly",  // recent sales' most common
		"sex":           "M",        // blank in the recent sales: the whole file's
		"db_option":     "A",        // the same
		"face":          "56666.67", // recent sales' average by policies
		"modal_premium": "100",      // averaged over the recent policies paying monthly
		"issue_age":     "31",       // recent sales' average, rounded
	}
	for f, w := range want {
		if got[f] != w {
			t.Errorf("%s: got %q, want %q", f, got[f], w)
		}
	}
	if v, ok := got["smoker"]; ok {
		t.Errorf("smoker is blank everywhere, so it keeps its blank meaning; got %q", v)
	}
	// No recent sales: the whole file.
	tally = newInheritTally(fields, val)
	tally.add(old, 100, []string{"A", "M", "annual", "A", "", "100000", "1000", "40"})
	if got := tally.values(); got["plan_code"] != "A" || got["face"] != "100000" || got["modal_premium"] != "1000" {
		t.Errorf("with no recent sales: %v", got)
	}
}

// fillCells: an absent column takes the inherited value, a blank plan the
// parent's plan, a blank premium sells nothing; each said once.
func TestFillCells(t *testing.T) {
	c := cellFill{values: map[string]string{"plan_code": "B", "premium_mode": "monthly", "face": "50000", "modal_premium": "100"},
		fields: []string{"plan_code", "premium_mode", "face", "modal_premium"}, parent: "ul", premiums: true}
	out, notes, err := c.fillCells([]byte("plan_code,modal_premium,weight\n,300,0.5\nA,,0.5\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := "plan_code,modal_premium,weight,premium_mode,face\nB,300,0.5,monthly,50000\nA,,0,monthly,50000\n"
	if string(out) != want {
		t.Errorf("cells:\n%s\nwant:\n%s", out, want)
	}
	if strings.Join(notes, "; ") != "1 kind of policy with a blank scheduled premium sells nothing; 1 kind of policy with a blank plan code takes ul's most common plan, B" {
		t.Errorf("notes: %q", notes)
	}
	// A premium the basis sets (rate per 1000): a blank one is not a sale of nothing.
	c.premiums = false
	if _, notes, _ := c.fillCells([]byte("plan_code,modal_premium,weight\nA,,1\n")); len(notes) != 0 {
		t.Errorf("rated premium: %q", notes)
	}
}

// A linked FDA line's plan that gives only its sales: its one cell takes
// the parent's recent sales (one policy issued in 2025: SPDA7, F, 55, a
// single premium of 50,000), not the whole file's average premium.
func TestInheritedPlan(t *testing.T) {
	l, err := projection.LoadInforceLayout("../../testdata/inforce/actuarigo_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	inh := &Inherit{Parent: "fda", Inforce: "../../testdata/modelpoints_fda.csv", Layout: l, Valuation: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)}
	raw := []byte("issues: [{from: 2026-02, to: 2026-12, policies_per_month: 1000000}]\nsize: annual_premium\n")
	p, err := CheckPlanText("../../testdata/sales_fda_nb.yaml", raw, nil, l, projection.ProductFDA, fdaBasis(t), inh)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Cells) != 1 || p.Inherited != inh.Inforce {
		t.Fatalf("cells %d, inherited %q", len(p.Cells), p.Inherited)
	}
	mp := p.Cells[0].ModelPoint
	if mp.PlanCode != "SPDA7" || mp.Sex != assumptions.Female || mp.IssueAge != 55 || mp.PremiumMode != projection.Single || mp.PayYears != 1 || mp.ModalPremium != 50000 {
		t.Errorf("the cell: plan %s, sex %v, age %d, mode %s, pay years %d, premium %v", mp.PlanCode, mp.Sex, mp.IssueAge, mp.PremiumMode, mp.PayYears, mp.ModalPremium)
	}
	// No issues: no sales, and no error.
	if _, err := CheckPlanText("../../testdata/sales_fda_nb.yaml", []byte("size: policies\n"), nil, l, projection.ProductFDA, fdaBasis(t), inh); err != nil {
		t.Errorf("a plan with no sales: %v", err)
	}
}

// A real run's log says once, under the linked line, what its blank cells
// did: a blank scheduled premium sells nothing, a blank plan takes the
// parent's most common plan.
func TestInheritNotesInRunLog(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	plan := "issues: [{from: 2026-02, to: 2026-04, policies_per_month: 1000}]\nmix:\n  splits:\n    plan_code: {\"\": 0.5, SPDA5: 0.5}\n    modal_premium: {\"\": 0.5, 40000: 0.5}\n"
	if err := os.WriteFile(filepath.Join(dir, "sales_fda_nb.yaml"), []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - {name: fda, product: fda, inforce: " + td + "/modelpoints_fda.csv, inforce_layout: " + td + "/inforce/actuarigo_fda.yaml, assumptions: " + td + "/liability_assumptions_fda.yaml}\n" +
		"  - {name: fda_nb, new_sales_of: fda, new_business: sales_fda_nb.yaml}\n"
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	o := Options{Projection: withFixtureScenarios(t, p), Nonforfeiture: "none", Financials: "none", Out: filepath.Join(dir, "out"), Workers: 2, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"warning     2 kinds of policy with a blank scheduled premium sell nothing\n",
		"warning     2 kinds of policy with a blank plan code take fda's most common plan, SPDA7\n",
	} {
		if n := strings.Count(log.String(), want); n != 1 {
			t.Errorf("%q in the run log %d times, want once:\n%s", want, n, log.String())
		}
	}
}
