package runner

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

// SPEC_30a Part 1: a lapse in a premium month is paid from the cash value
// just after the premium. WL20_M35_A (20-pay annual, issued 2015-04-01) on
// the SNFL minimum, τ 0.5, no RPU: month 3 is the anniversary, policy
// month 132. By hand from the audit: the cash value at the start of the
// month, 18,468.01, plus the adjusted premium, 1,906.35 (one instalment a
// year), is 20,374.37; blended with the month-end value, 20,415.20, at τ:
// 20,394.78 per cash lapse (19,441.61 before the premium).
func TestSurrenderAfterPremium(t *testing.T) {
	td, err := filepath.Abs("../../testdata/golden/inputs")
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
	basis := write("wl.yaml", "extends: "+td+"/liability_assumptions_wl.yaml\nrpu_election: 0\n")
	proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 1\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n"+
		"  - {name: wl, product: whole_life, inforce: "+td+"/modelpoints_wl.csv, inforce_layout: "+td+"/inforce/actuarigo_standard.yaml, assumptions: "+basis+"}\n")
	out := filepath.Join(dir, "out")
	if err := Run(context.Background(), Options{Projection: proj, Reserves: "none", Nonforfeiture: td + "/nonforfeiture/preneed_us_snfl.yaml",
		Financials: "none", PolicySummary: true, Detail: "WL20_M35_A", Workers: 1, Out: out}); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(out, "wl", "WL20_M35_A_cashflows.csv"))
	num := func(row int, col string) float64 {
		t.Helper()
		c := slices.Index(rows[0], col)
		if c < 0 {
			t.Fatalf("no column %s", col)
		}
		x, err := strconv.ParseFloat(rows[row][c], 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	ps := readCSV(t, filepath.Join(out, "wl", "policy_summary.csv"))
	r := slices.IndexFunc(ps, func(r []string) bool { return r[0] == "WL20_M35_A" })
	ap, err := strconv.ParseFloat(ps[r][slices.Index(ps[0], "adjusted_premium")], 64)
	if err != nil {
		t.Fatal(err)
	}
	// Month 3 (row 3): the start of the month is the end of month 2.
	// The files hold 10 decimals: the ratio is good to about 1e-5.
	start, end := num(2, "cash_value_per_policy_eom"), num(3, "cash_value_per_policy_eom")
	perLapse := num(3, "surrenders") / num(3, "lapses")
	if want := 0.5*(start+ap) + 0.5*end; math.Abs(perLapse-want) > 1e-4 {
		t.Errorf("month 3: %v per cash lapse, want (CV(start) + ap) / 2 + CV(end) / 2 = %v", perLapse, want)
	}
	if math.Abs(perLapse-20394.78) > 0.01 {
		t.Errorf("month 3: %.2f per cash lapse, want 20,394.78", perLapse)
	}
	// Month 2, no premium: the plain blend.
	if got, want := num(2, "surrenders")/num(2, "lapses"), 0.5*num(1, "cash_value_per_policy_eom")+0.5*start; math.Abs(got-want) > 1e-4 {
		t.Errorf("month 2: %v per cash lapse, want %v", got, want)
	}
}
