package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A line whose strategies solve their renewals (fia_renewal.yaml), on the
// rising-rate scenario 2 (5% to month 11, 7% from month 12), writes each
// solved strategy's solved_rate_ and option_cost_ columns after the FIA's
// others, and the cap solved on an earned-rate budget rises with the rates.
func TestRunFIARenewal(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	proj := filepath.Join(dir, "projection.yaml")
	body := "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n  - name: fia\n    product: fia\n    inforce: " + filepath.Join(td, "modelpoints_fia.csv") +
		"\n    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_fia.yaml") + "\n    assumptions: " + filepath.Join(td, "fia_renewal.yaml") + "\n"
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	o := Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "none", Out: out, Scenarios: "2", Detail: "NINE_M65"}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	agg := readCSV(t, filepath.Join(out, "scenario_2", "fia", "aggregate_cashflows.csv"))
	head := withoutItems(agg[0]) // the expense and commission items' columns come last
	solved := []string{"SP500_AVG", "SP500_CAP", "SP500_PAR", "SP500_SPREAD"}
	for i, s := range solved {
		if colOf(t, head, "solved_rate_"+s) != len(head)-2*(len(solved)-i) || colOf(t, head, "option_cost_"+s) != len(head)-2*(len(solved)-i)+1 {
			t.Fatalf("the solved strategies' columns should end the file: %v", head)
		}
	}
	if all := strings.Join(head, ","); strings.Contains(all, "solved_rate_SP500_TRIGGER") || strings.Contains(all, "solved_rate_FIXED") {
		t.Fatalf("only strategies with a renewal have the columns: %v", head)
	}
	// SP500_CAP's cap, solved on the 5y rate less 1% at the 3m rate:
	// every term starting in months 1 to 12 is solved at 5%, from month 13
	// at 7% (a month is a row; month 1 is time 0).
	earlyMax, lateMin, cost := 0.0, 1.0, 0.0
	for _, r := range agg[1:] {
		m, x := fnum(t, r[1]), fnum(t, r[colOf(t, head, "solved_rate_SP500_CAP")])
		cost += fnum(t, r[colOf(t, head, "option_cost_SP500_CAP")])
		switch {
		case x == 0:
		case m <= 12:
			earlyMax = max(earlyMax, x)
		case m <= 24:
			lateMin = min(lateMin, x)
		}
	}
	if !(earlyMax > 0 && lateMin > earlyMax) || cost <= 0 {
		t.Errorf("SP500_CAP: caps up to %v at 5%%, from %v at 7%%; option cost %v", earlyMax, lateMin, cost)
	}
	detail := readCSV(t, filepath.Join(out, "scenario_2", "fia", "NINE_M65_cashflows.csv"))
	for _, c := range []string{"solved_rate_SP500_CAP", "option_cost_SP500_PAR"} {
		colOf(t, detail[0], c)
	}
}
