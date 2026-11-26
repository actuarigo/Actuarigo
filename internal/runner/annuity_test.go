package runner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// A payout annuity line with every option (joint lives, statuses, advance,
// deferral, COLA, refunds, temporary) runs end to end: pv_cash_flows
// reserves, statements and a sensitivity, with the annuity columns in its
// outputs.
func TestSPIALineEndToEnd(t *testing.T) {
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
	proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: spia, product: spia, inforce: "+td+"/modelpoints_spia.csv, inforce_layout: "+td+"/inforce/actuarigo_spia.yaml, assumptions: "+
		td+"/liability_assumptions_spia.yaml}\n")
	sens := write("sensitivities.yaml", "sensitivities:\n  - name: mort_down_10\n    lines:\n      spia: "+td+"/sens/spia_mort_down_10.yaml\n")
	o := Options{Projection: proj, Reserves: td + "/reserves/reserves.yaml", Nonforfeiture: "none", Financials: td + "/financials.yaml",
		PolicySummary: true, Sensitivities: sens, Detail: "SPJ50_M70_F68_Q", Out: filepath.Join(dir, "out")}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	col := func(rows [][]string, name string) int {
		for i, h := range rows[0] {
			if h == name {
				return i
			}
		}
		t.Fatalf("no column %s", name)
		return -1
	}
	num := func(s string) float64 {
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	ps := readCSV(t, filepath.Join(o.Out, "spia", "policy_summary.csv"))
	if len(ps) != 27 {
		t.Fatalf("%d policy summary rows", len(ps)-1)
	}
	reserve, joint, pvDB := col(ps, "opening_reserve"), col(ps, "joint"), col(ps, "pv_annuity_death_benefits")
	for _, r := range ps[1:] {
		if num(r[reserve]) <= 0 {
			t.Errorf("%s: opening reserve %s", r[0], r[reserve])
		}
		switch r[0] {
		case "SPJ50_M70_F68_Q":
			if r[joint] != "Y" {
				t.Errorf("%s: joint %s", r[0], r[joint])
			}
		case "SPCR_F70_M", "SPDIA_M55_M":
			if num(r[pvDB]) <= 0 {
				t.Errorf("%s: PV of annuity death benefits %s", r[0], r[pvDB])
			}
		}
	}
	agg := readCSV(t, filepath.Join(o.Out, "aggregate_cashflows.csv"))
	both, db, adb := col(agg, "both_alive_bom"), col(agg, "death_benefits"), col(agg, "annuity_death_benefits")
	if r := agg[1]; num(r[both]) <= 0 || num(r[adb]) <= 0 || num(r[adb]) != num(r[db]) {
		t.Fatalf("first month: both alive %s, annuity death benefits %s of %s", r[both], r[adb], r[db])
	}
	if _, err := os.Stat(filepath.Join(o.Out, "spia", "SPJ50_M70_F68_Q_cashflows.csv")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(o.Out, "balance_sheet_monthly.csv")); err != nil {
		t.Fatal(err)
	}
	// Lighter mortality costs more: the sensitivity's PV net outgo is above
	// the base's.
	sum := readCSV(t, filepath.Join(o.Out, "sensitivity_summary.csv"))
	net, line := col(sum, "pv_outgo_less_premiums"), col(sum, "line")
	pv := map[string]float64{}
	for _, r := range sum[1:] {
		if r[line] == "spia" {
			pv[r[0]] = num(r[net])
		}
	}
	if len(pv) != 2 || !(pv["mort_down_10"] > pv["base"]) {
		t.Fatalf("PV net outgo by sensitivity %v", pv)
	}
}
