package runner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// writeISWLProjection writes a projection YAML with the ISWL test line,
// holding the fund and the increased SA's cash value as the reserve.
func writeISWLProjection(t *testing.T) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "projection.yaml")
	os.WriteFile(filepath.Join(dir, "reserves_av.yaml"), []byte("method: account_value\n"), 0o644)
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: iswl\n    product: iswl\n    inforce: " + filepath.Join(td, "modelpoints_iswl.csv") +
		"\n    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_iswl.yaml") + "\n    assumptions: " + filepath.Join(td, "liability_assumptions_iswl.yaml") +
		"\n    reserves: reserves_av.yaml\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The ISWL line runs end to end with account value reserves and
// statements; its files have the ISWL and increased SA (par) columns, the
// aggregate adds up the policies', and the reserve is the fund plus the
// increased SA's cash value.
func TestRunISWLLine(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeISWLProjection(t), Reserves: "none", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: out, Detail: "all", PolicySummary: true}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	agg := readCSV(t, filepath.Join(out, "iswl", "aggregate_cashflows.csv"))
	num := func(s string) float64 { x, _ := strconv.ParseFloat(s, 64); return x }
	cols := map[string]int{}
	for _, c := range []string{"group", "month", "fund_eom", "guaranteed_fund_eom", "excess_interest", "increased_face_bom", "pua_face_bom", "pua_purchased",
		"account_value_eom", "reserve_eom"} {
		cols[c] = column(t, agg, c)
	}
	ids := []string{"ISWL_LEVEL_M40_NEW", "ISWL_LEVEL_F35", "ISWL_LOWCV_M45", "ISWL_SINGLE_F60", "ISWL_RESET_M50"}
	details := map[string][][]string{}
	for _, id := range ids {
		details[id] = readCSV(t, filepath.Join(out, "iswl", id+"_cashflows.csv"))
	}
	excess := 0.0
	for _, r := range agg[1:] {
		if r[cols["group"]] != "ALL" {
			continue
		}
		m, _ := strconv.Atoi(r[cols["month"]])
		for _, c := range []string{"fund_eom", "excess_interest", "increased_face_bom", "account_value_eom"} {
			sum := 0.0
			for _, id := range ids {
				d := details[id]
				sum += num(d[m][column(t, d, c)])
			}
			if got := num(r[cols[c]]); mathAbs(got-sum) > 1e-3*max(1, mathAbs(sum)) {
				t.Fatalf("month %d: %s %v, the policies' sum %v", m, c, got, sum)
			}
		}
		if num(r[cols["reserve_eom"]]) != num(r[cols["account_value_eom"]]) || num(r[cols["increased_face_bom"]]) != num(r[cols["pua_face_bom"]]) {
			t.Fatalf("month %d: reserve %v, account value %v", m, r[cols["reserve_eom"]], r[cols["account_value_eom"]])
		}
		excess += num(r[cols["excess_interest"]])
	}
	if excess <= 0 {
		t.Fatal("no excess interest")
	}
	// The opening reserve holds the opening increased SA's cash value.
	pol := readCSV(t, filepath.Join(out, "iswl", "policy_summary.csv"))
	for _, r := range pol[1:] {
		if r[0] == "ISWL_SINGLE_F60" && num(r[column(t, pol, "opening_reserve")]) <= 20*4600000 {
			t.Fatalf("opening reserve %v holds no increased SA", r[column(t, pol, "opening_reserve")])
		}
	}
	// The statements carry the reserve increase.
	is := readCSV(t, filepath.Join(out, "iswl", "income_statement_annual.csv"))
	if num(is[1][column(t, is, "increase_in_reserves")]) <= 0 || num(is[1][column(t, is, "premiums")]) <= 0 {
		t.Fatalf("first year's income statement %v", is[1])
	}
}

// The ISWL line reads the interest rate scenarios (its accumulation rate is
// tenor-linked), so its results move by scenario, and a sensitivity runs.
func TestRunISWLScenariosAndSensitivity(t *testing.T) {
	base := Options{Projection: writeISWLProjection(t), Reserves: "none", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Detail: "ISWL_LEVEL_F35", PolicySummary: true}
	multi := base
	multi.Out, multi.Scenarios = t.TempDir(), "all"
	if err := Run(context.Background(), multi); err != nil {
		t.Fatal(err)
	}
	var bought []float64
	for _, sc := range []string{"scenario_1", "scenario_2", "scenario_3"} {
		d := readCSV(t, filepath.Join(multi.Out, sc, "iswl", "ISWL_LEVEL_F35_cashflows.csv"))
		total := 0.0
		for _, r := range d[1:] {
			x, _ := strconv.ParseFloat(r[column(t, d, "pua_purchased")], 64)
			total += x
		}
		bought = append(bought, total)
	}
	// Level 5%, rising to 7%, falling to 3% (so the accumulation rate to its
	// 1.5% floor after the first year).
	if !(bought[1] > bought[0] && bought[0] > bought[2] && bought[2] > 0) {
		t.Fatalf("increased SA bought by scenario %v", bought)
	}
	d := readCSV(t, filepath.Join(multi.Out, "scenario_3", "iswl", "ISWL_LEVEL_F35_cashflows.csv"))
	for _, r := range d[18:] { // from the rate set at its anniversary in projection month 18 (July 2027) on
		if x, _ := strconv.ParseFloat(r[column(t, d, "excess_interest")], 64); x != 0 {
			t.Fatalf("month %s: excess %v at the floor", r[0], x)
		}
	}
	sens := base
	sens.Out, sens.Sensitivities = t.TempDir(), "../../testdata/sensitivities_iswl.yaml"
	if err := Run(context.Background(), sens); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(sens.Out, "sensitivity_summary.csv"))
	if len(rows) < 3 {
		t.Fatalf("sensitivity summary: %v", rows)
	}
}
