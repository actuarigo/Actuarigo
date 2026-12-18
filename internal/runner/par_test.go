package runner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// writeParProjection writes a projection YAML with the participating whole
// life test line next to the non-par whole life line. With scenarios set,
// the par basis accumulates dividends at a tenor of interest_scenarios_3.
func writeParProjection(t *testing.T, scenarios bool) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	src, err := os.ReadFile(filepath.Join(td, "liability_assumptions_wl_par.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	basis := strings.NewReplacer("../tables/", filepath.Join(td, "../tables")+"/", "table: par/", "table: "+td+"/par/").Replace(string(src))
	if scenarios {
		basis = strings.Replace(basis, "  accumulation_rate: 0.035\n",
			"  accumulation_rate: {tenor: 5y, scalar: 1, spread: -0.01}\n", 1)
	}
	block := "" // the projection's scenario file, which the accumulation rate's tenor reads
	if scenarios {
		block = "scenarios: {interest: " + td + "/interest_scenarios_3.yaml}\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "basis.yaml"), []byte(basis), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(`valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
`+block+`lines_of_business:
  - name: wl_par
    product: whole_life
    inforce: `+filepath.Join(td, "modelpoints_wl_par.csv")+`
    inforce_layout: `+filepath.Join(td, "inforce/actuarigo_par.yaml")+`
    assumptions: basis.yaml
  - name: whole_life
    product: whole_life
    inforce: `+filepath.Join(td, "modelpoints_wl.csv")+`
    inforce_layout: `+filepath.Join(td, "inforce/actuarigo_standard.yaml")+`
    assumptions: `+filepath.Join(td, "liability_assumptions_wl.yaml")+`
`), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A par line writes the dividend columns, which add up across the files; a
// non-par line writes them as zeros; the company totals carry the par
// line's.
func TestRunParLine(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, writeParProjection(t, false))),
		Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "none",
		Out: out, Detail: "PAR_ACC_F45_OPEN", PolicySummary: true}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	col := func(rows [][]string, name string) int {
		for i, h := range rows[0] {
			if h == name {
				return i
			}
		}
		t.Fatalf("no column %s in %v", name, rows[0])
		return 0
	}
	num := func(s string) float64 {
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	sum := func(rows [][]string, name, group string) float64 {
		total, c := 0.0, col(rows, name)
		for _, r := range rows[1:] {
			if r[0] == group {
				total += num(r[c])
			}
		}
		return total
	}
	par := readCSV(t, filepath.Join(out, "wl_par", "aggregate_cashflows.csv"))
	nonpar := readCSV(t, filepath.Join(out, "whole_life", "aggregate_cashflows.csv"))
	company := readCSV(t, filepath.Join(out, "aggregate_cashflows.csv"))
	for _, name := range []string{"dividends", "dividends_cash", "dividends_to_pua", "dividends_to_accumulation", "premium_reductions",
		"pua_face_bom", "pua_purchased", "pua_death_benefits", "pua_surrenders", "accumulations_eom", "accumulation_payouts", "terminal_dividends", "post_mortem_dividends"} {
		if sum(par, name, "ALL") <= 0 && name != "post_mortem_dividends" { // none by default
			t.Errorf("par line: %s is all zero", name)
		}
		if sum(nonpar, name, "ALL") != 0 {
			t.Errorf("non-par line: %s is not zero", name)
		}
		if got, want := sum(company, name, "wl_par"), sum(par, name, "ALL"); got != want {
			t.Errorf("company file: %s for wl_par %v, line file %v", name, got, want)
		}
	}
	// The net cash flow is net of cash dividends.
	for _, r := range par[1:3] {
		net := num(r[col(par, "premiums")]) - num(r[col(par, "death_benefits")]) - num(r[col(par, "expenses")]) -
			num(r[col(par, "commissions")]) - num(r[col(par, "surrenders")]) - num(r[col(par, "dividends_cash")])
		if d := net - num(r[col(par, "net_cash_flow")]); d*d > 1e-10 {
			t.Errorf("month %s: net cash flow %s, want %v", r[1], r[col(par, "net_cash_flow")], net)
		}
	}
	// PV of dividends paid: the policies' add up to the line's.
	pols := readCSV(t, filepath.Join(out, "wl_par", "policy_summary.csv"))
	agg := readCSV(t, filepath.Join(out, "wl_par", "aggregate_summary.csv"))
	total := 0.0
	options := map[string]bool{}
	for _, r := range pols[1:] {
		total += num(r[col(pols, "pv_dividends_paid")])
		options[r[col(pols, "dividend_option")]] = true
	}
	if lineTotal := num(agg[len(agg)-1][col(agg, "pv_dividends_paid")]); total <= 0 || (total-lineTotal)*(total-lineTotal) > 1e-6 {
		t.Errorf("pv_dividends_paid: policies %v, line %v", total, lineTotal)
	}
	// The option used: a blank one is pua.
	for _, o := range []string{"cash", "pua", "premium_reduction", "accumulate"} {
		if !options[o] {
			t.Errorf("policy_summary.csv has no dividend_option %q", o)
		}
	}
	if options[""] || len(options) != 4 {
		t.Errorf("policy_summary.csv dividend options %v: a blank option should be written as pua", options)
	}
	for _, r := range readCSV(t, filepath.Join(out, "whole_life", "policy_summary.csv"))[1:] {
		if r[col(pols, "dividend_option")] != "" {
			t.Fatalf("non-par policy %s has dividend_option %q", r[0], r[col(pols, "dividend_option")])
		}
	}
	detail := readCSV(t, filepath.Join(out, "wl_par", "PAR_ACC_F45_OPEN_cashflows.csv"))
	if v := num(detail[1][col(detail, "pua_face_bom")]); v != 100000 {
		t.Errorf("opening PUA face %v, want 40 policies × 2,500", v)
	}
	if _, err := os.Stat(filepath.Join(out, "whole_life", "WL20_M35_A_cashflows.csv")); err == nil {
		t.Error("detail asked for one policy only")
	}
}

// A par line accumulating dividends at a scenario tenor runs once per
// scenario, and gives a different result in each.
func TestRunParScenarios(t *testing.T) {
	o := Options{Projection: withFixtureScenarios(t, writeParProjection(t, true)), Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml",
		Financials: "none", Out: t.TempDir(), Scenarios: "all"}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(o.Out, "scenario_summary.csv"))
	pvs := map[string]bool{}
	for _, r := range rows[1:] {
		if r[1] == "wl_par" {
			pvs[strings.Join(r[2:], ",")] = true
		}
	}
	if len(pvs) != 3 {
		t.Fatalf("the three scenarios should give three different results for the par line: %v", rows)
	}
}
