package runner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// A sensitivity that switches post-level term off (post_level_term: ~) on
// a line whose in-force file gives plt_to_age runs: each policy ends with
// its level term, as one without the age does, and a policy already past
// its level term is no longer in force (walk finding 139).
func TestPostLevelTermOffSensitivity(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("plt_off.yaml", "format_version: 2\n\npost_level_term: ~\n")
	sens := write("sensitivities.yaml", "format_version: 2\n\nsensitivities:\n  - name: plt_off\n    all_lines: plt_off.yaml\n")
	proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 15\ntime_step: monthly\n"+
		"scenarios: {interest: "+filepath.Join(td, "interest_scenarios_3.yaml")+", run: 1}\nlines_of_business:\n"+
		"  - {name: term, product: term, reserve_method: pv_cash_flows, inforce: "+filepath.Join(td, "modelpoints_term_plt.csv")+
		", inforce_layout: "+filepath.Join(td, "inforce", "actuarigo_term_plt.yaml")+", assumptions: "+filepath.Join(td, "liability_assumptions_term_plt.yaml")+"}\n")
	o := Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Sensitivities: sens, Out: filepath.Join(dir, "out"), Detail: "PLT10_M35_A"}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(o.Out, "sensitivities", "plt_off", "term", "PLT10_M35_A_cashflows.csv"))
	month, prem, exp := column(t, rows, "month"), column(t, rows, "premiums"), column(t, rows, "expiries")
	expired := 0
	for _, r := range rows[1:] {
		m, _ := strconv.Atoi(r[month])
		p, _ := strconv.ParseFloat(r[prem], 64)
		e, _ := strconv.ParseFloat(r[exp], 64)
		if e > 0 {
			expired = m
		}
		if expired > 0 && m > expired && p != 0 {
			t.Fatalf("month %d: premiums %v after the level term ended (month %d)", m, p, expired)
		}
	}
	if expired != 25 {
		t.Errorf("the level term ended in month %d, want 25 (2028-02, ten years after issue)", expired)
	}
	sum := readCSV(t, filepath.Join(o.Out, "sensitivity_summary.csv"))
	recs := column(t, sum, "records")
	for _, r := range sum[1:] {
		if r[0] == "plt_off" && r[2] == "term" && r[recs] != "5" {
			t.Errorf("post-level term off: %s records, want 5 (the policy past its level term is no longer in force)", r[recs])
		}
	}
}
