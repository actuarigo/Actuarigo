package runner

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// writeBonusProjection writes a projection YAML with the reversionary bonus
// test lines (testdata/bonus_*.yaml), the three with-profits lines
// reinsured, and extra lines after them.
func writeBonusProjection(t *testing.T, extra string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	line := func(name, product, inforce, assumptions, reinsurance string) string {
		s := "  - name: " + name + "\n    product: " + product + "\n    inforce: " + filepath.Join(td, inforce) +
			"\n    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_par.yaml") + "\n    assumptions: " + filepath.Join(td, assumptions) + "\n"
		if reinsurance != "" {
			s += "    reinsurance: " + filepath.Join(td, reinsurance) + "\n"
		}
		if assumptions == "bonus_wl.yaml" || assumptions == "bonus_wl_cash.yaml" { // elects reduced paid-up: the SNFL nonforfeiture basis
			s += "    nonforfeiture: " + filepath.Join(td, "nonforfeiture/preneed_us_snfl.yaml") + "\n"
		}
		return s
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		line("endowment_uk", "endowment", "modelpoints_bonus_endowment.csv", "bonus_endowment_uk.yaml", "reinsurance_bonus.yaml")+
		line("money_back", "endowment", "modelpoints_bonus_money_back.csv", "bonus_money_back.yaml", "reinsurance_bonus.yaml")+
		line("wl_bonus", "whole_life", "modelpoints_bonus_wl.csv", "bonus_wl.yaml", "reinsurance_bonus.yaml")+
		line("wl_bonus_cash", "whole_life", "modelpoints_bonus_wl_cash.csv", "bonus_wl_cash.yaml", "")+extra), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The with-profits test lines run with reserves, statements, reinsurance and
// a sensitivity on the bonus rate: their files name the columns for
// bonuses, the statements hold together, a bonus paid in cash is the only
// policyholder dividend, and the lower bonus rate pays less.
func TestRunBonusLines(t *testing.T) {
	out := t.TempDir()
	sens, _ := filepath.Abs("../../testdata/sensitivities_bonus.yaml")
	o := Options{Projection: writeBonusProjection(t, ""), Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Sensitivities: sens, Out: out, Detail: "WP25_M45_Y22", PolicySummary: true}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"aggregate_cashflows.csv", "endowment_uk/aggregate_cashflows.csv", "endowment_uk/WP25_M45_Y22_cashflows.csv"} {
		head := readCSV(t, filepath.Join(out, f))[0]
		for _, want := range []string{"bonus_declared", "bonus_attached", "attached_bonus_bom", "terminal_bonuses", "interim_bonuses"} {
			if !slices.Contains(head, want) {
				t.Errorf("%s: no column %s", f, want)
			}
		}
		if slices.Contains(head, "pua_face_bom") || slices.Contains(head, "dividends") {
			t.Errorf("%s: scale column names on a bonus line", f)
		}
	}
	sum := statementRows(t, filepath.Join(out, "aggregate_summary.csv"), "endowment_uk")
	if num(t, sum[0]["pv_bonuses_declared"]) <= 0 || num(t, sum[0]["pv_terminal_bonuses"]) <= 0 {
		t.Errorf("endowment_uk PVs: %v, %v", sum[0]["pv_bonuses_declared"], sum[0]["pv_terminal_bonuses"])
	}
	for line, want := range map[string]string{"wl_bonus": "attach", "wl_bonus_cash": "cash"} {
		pols := readCSV(t, filepath.Join(out, line, "policy_summary.csv"))
		if got := pols[1][colOf(t, pols[0], "bonus_option")]; got != want {
			t.Errorf("%s bonus_option %q, want %q", line, got, want)
		}
	}
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-6*math.Max(1, math.Abs(want)) {
			t.Errorf("%s: got %v, want %v", what, got, want)
		}
	}
	for _, line := range []string{"endowment_uk", "money_back", "wl_bonus", "wl_bonus_cash"} {
		dir := filepath.Join(out, line)
		is := statementRows(t, filepath.Join(dir, "income_statement_monthly.csv"), "ALL")
		bs := statementRows(t, filepath.Join(dir, "balance_sheet_monthly.csv"), "ALL")
		ag := statementRows(t, filepath.Join(dir, "aggregate_cashflows.csv"), "ALL")
		for m := 1; m < len(bs); m++ {
			near(line+" assets", num(t, bs[m]["assets"]), num(t, bs[m]["total_liabilities"])+num(t, bs[m]["capital_and_surplus"]))
			near(line+" surplus change", num(t, bs[m]["capital_and_surplus"])-num(t, bs[m-1]["capital_and_surplus"]), num(t, is[m-1]["pretax_income"]))
			// Attached bonuses are benefit increases, not dividends paid.
			near(line+" policyholder dividends", num(t, is[m-1]["policyholder_dividends"]), num(t, ag[m-1]["bonus_paid_in_cash"]))
			near(line+" accumulations", num(t, bs[m]["dividend_accumulations"]), 0)
		}
	}
	// The lower bonus rate: smaller benefits, so a lower reserve.
	rows := readCSV(t, filepath.Join(out, "sensitivity_summary.csv"))
	reserve := map[string]float64{}
	for _, r := range rows[1:] {
		if r[colOf(t, rows[0], "line")] == "endowment_uk" {
			reserve[r[0]] = num(t, r[colOf(t, rows[0], "opening_reserve")])
		}
	}
	if len(reserve) != 2 || reserve["bonus_rate_down"] >= reserve["base"] {
		t.Errorf("endowment_uk opening reserves by sensitivity: %v", reserve)
	}
}

// With a scale line in the run, the company files keep the scale's column
// names; each line's files are named for its own method.
func TestRunBonusAndScaleLines(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	extra := "  - name: endowment_par\n    product: endowment\n    inforce: " + filepath.Join(td, "modelpoints_endowment_par.csv") +
		"\n    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_par.yaml") + "\n    assumptions: " + filepath.Join(td, "endowment_par.yaml") + "\n"
	out := t.TempDir()
	o := Options{Projection: writeBonusProjection(t, extra), Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
		Financials: "none", Out: out}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for f, name := range map[string]string{"aggregate_cashflows.csv": "pua_face_bom", "endowment_par/aggregate_cashflows.csv": "pua_face_bom",
		"endowment_uk/aggregate_cashflows.csv": "attached_bonus_bom"} {
		if head := readCSV(t, filepath.Join(out, f))[0]; !slices.Contains(head, name) {
			t.Errorf("%s: no column %s", f, name)
		}
	}
}
