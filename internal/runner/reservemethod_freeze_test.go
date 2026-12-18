package runner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// reserveFreeze is one line's reserve on one method, frozen (PJ1b) before
// the reserve method moved from reserve files onto the product (each
// line's reserve_method now): the line's total opening reserve, its
// reserve at the end of month 12 and the sum of its monthly reserve path,
// to a relative 1e-12 (FMA fusion off amd64). projection "" is
// cashValueProjection.
type reserveFreeze struct {
	name, projection, nonforfeiture, line string
	opening, month12, sum                 float64
}

// reserveFreezes are one fixture per method: pv_cash_flows (plain and
// anchored to the ledger), account_value, cash_value and us_stat.
var reserveFreezes = []reserveFreeze{
	{"pv_cash_flows", "../../testdata/golden/inputs/projection.yaml", goldenNF, "preneed", -265703.4412547674, -141725.43046373868, 1.1798286756309703e+07},
	{"pv_cash_flows anchored", "../../testdata/projection_ledger.yaml", "none", "preneed", 14360, 15610.723791458551, 7.812435806542655e+06},
	{"account_value", "../../testdata/golden/inputs/projection_av.yaml", "none", "ul", 2.9375e+06, 2.753762829058683e+06, 2.759595561494081e+08},
	{"cash_value", "", goldenNF, "preneed", 167216.1041894224, 234054.57097732142, 6.692875327981553e+07},
	{"us_stat", "../../testdata/us_stat/projection_us_stat.yaml", "none", "us_wl", 3.960446113191244e+06, 4.071733123362882e+06, 2.0283218537528253e+09},
}

const goldenNF = "../../testdata/golden/inputs/nonforfeiture/preneed_us_snfl.yaml"

// TestReserveMethodsFrozen: each method gives the reserve it gave when it
// was read from a reserve file. RESERVE_FREEZE_RECORD=1 prints the values.
func TestReserveMethodsFrozen(t *testing.T) {
	record := os.Getenv("RESERVE_FREEZE_RECORD") != ""
	for _, c := range reserveFreezes {
		t.Run(c.name, func(t *testing.T) {
			proj := c.projection
			if proj == "" {
				proj = cashValueProjection(t)
			}
			o := Options{Projection: proj, Nonforfeiture: c.nonforfeiture, Financials: "none", Workers: 1, Batch: 100}
			m, err := LoadModel(o)
			if err != nil {
				t.Fatal(err)
			}
			v, err := m.ProjectLine(context.Background(), LineRun{Line: c.line})
			if err != nil {
				t.Fatal(err)
			}
			a := v.Total()
			sum := 0.0
			for _, r := range a.Reserves {
				sum += r
			}
			got := [3]float64{a.OpeningReserve, a.Reserves[11], sum}
			if record {
				f := func(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }
				t.Logf("%s: opening %s, month12 %s, sum %s", c.name, f(got[0]), f(got[1]), f(got[2]))
				return
			}
			want := [3]float64{c.opening, c.month12, c.sum}
			for i := range got {
				if !near(got[i], want[i], 1e-12) {
					t.Errorf("reserve (opening, month 12, sum of the path) %v, frozen %v", got, want)
					break
				}
			}
		})
	}
}

// cashValueProjection is the golden main run's preneed line
// (testdata/golden/inputs/projection.yaml) on cash value reserves.
func cashValueProjection(t *testing.T) string {
	t.Helper()
	g, err := filepath.Abs("../../testdata/golden/inputs")
	if err != nil {
		t.Fatal(err)
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 15\ntime_step: monthly\ncash_flow_timing: 0.5\n" +
		"scenarios: {interest: " + g + "/interest_scenarios_3.yaml, index: " + g + "/index_scenarios.yaml, run: 1}\nlines_of_business:\n" +
		"  - {name: preneed, product: preneed, inforce: " + g + "/modelpoints_riders_preneed.csv, inforce_layout: " + g + "/inforce/actuarigo_riders.yaml, " +
		"assumptions: " + g + "/preneed.yaml, reinsurance: " + g + "/reinsurance_preneed.yaml, reserve_method: cash_value}\n"
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
