package runner

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeRun writes a projection file of one line with a treaty file beside
// it, and runs it with reserves (and every scenario, given scenarios),
// returning the output folder.
func writeRun(t *testing.T, product, inforce, layout, assumptions, scenarios, treaties string) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	re := filepath.Join(dir, "re.yaml")
	proj := filepath.Join(dir, "projection.yaml")
	body := "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\n" + scenarios + "lines_of_business:\n" +
		"  - {name: x, product: " + product + ", inforce: " + td + "/" + inforce + ", inforce_layout: " + td + "/inforce/" + layout +
		", assumptions: " + td + "/" + assumptions + ", reinsurance: " + re + "}\n"
	for p, b := range map[string]string{re: treaties, proj: body} {
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(dir, "out")
	o := Options{Projection: proj, Reserves: td + "/reserves/reserves.yaml", Nonforfeiture: td + "/nonforfeiture/preneed_us_snfl.yaml",
		Financials: "none", Out: out, Workers: 1}
	if scenarios != "" {
		o.Scenarios = "all"
	}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return out
}

// A modco rate on a tenor loads on a line no block of which reads interest
// rate scenarios (SPIA), when the projection names them: the line reads
// them, one run per scenario, and the modco adjustment moves with each.
func TestModcoTenorOnSPIA(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	out := writeRun(t, "spia", "modelpoints_spia.csv", "actuarigo_spia.yaml", "liability_assumptions_spia.yaml",
		"scenarios: {interest: "+td+"/interest_scenarios_3.yaml}\n",
		"treaties:\n  - {name: m, form: modco, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: [], modco_rate: {tenor: 10y}}\n")
	sums := map[string]float64{}
	for _, sc := range []string{"1", "2", "3"} {
		tb := readTable(t, filepath.Join(out, "scenario_"+sc, "x", "reinsurance_cashflows.csv"))
		for _, r := range tb.rows {
			if r[tb.head["group"]] == "ALL" {
				sums[sc] += math.Abs(tb.num(t, r, "modco_adjustment"))
			}
		}
	}
	if sums["1"] == 0 || sums["1"] == sums["2"] || sums["2"] == sums["3"] {
		t.Errorf("modco adjustments by scenario: %v", sums)
	}
}

// aggregate_cashflows.csv carries the settlements (a coinsurance recapture
// payment; an initial premium and ceding commission at the effective date),
// so that net_cash_flow_after_reinsurance foots from that file alone: the
// net cash flow, less the ceded and YRT premiums and the initial premium,
// plus the allowances, recoveries, modco adjustment, recapture payment and
// ceding commission.
func TestAggregateFootsWithSettlements(t *testing.T) {
	out := writeRun(t, "preneed", "modelpoints.csv", "actuarigo_standard.yaml", "liability_assumptions.yaml", "",
		"treaties:\n  - {name: c, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: [0.3, 0.05], recapture_after_policy_year: 8, "+
			"effective: 2027-06-30, initial_ceding_commission: 5}\n")
	tb := readTable(t, filepath.Join(out, "x", "aggregate_cashflows.csv"))
	for _, c := range []string{"recapture_payment", "initial_premium", "ceding_commission"} {
		if _, ok := tb.head[c]; !ok {
			t.Fatalf("aggregate_cashflows.csv has no %s", c)
		}
	}
	settled := map[string]bool{}
	for _, r := range tb.rows {
		n := func(c string) float64 { return tb.num(t, r, c) }
		effect := -n("ceded_premiums") + n("allowances") + n("ceded_death_benefits") + n("ceded_surrenders") + n("ceded_annuity_payments") +
			n("ceded_annuitizations") - n("yrt_premiums") + n("modco_adjustment") + n("recapture_payment") + n("ceding_commission") - n("initial_premium")
		if got, want := n("net_cash_flow_after_reinsurance"), n("net_cash_flow")+effect; math.Abs(got-want) > 1e-5 {
			t.Fatalf("%s month %s: net cash flow after reinsurance %v, foots to %v", r[tb.head["group"]], r[tb.head["month"]], got, want)
		}
		for _, c := range []string{"recapture_payment", "initial_premium", "ceding_commission"} {
			settled[c] = settled[c] || n(c) != 0
		}
	}
	if len(settled) != 3 || !settled["recapture_payment"] || !settled["initial_premium"] || !settled["ceding_commission"] {
		t.Errorf("settlements seen: %v", settled)
	}
	// Without settlements the columns are not written.
	out = writeRun(t, "preneed", "modelpoints.csv", "actuarigo_standard.yaml", "liability_assumptions.yaml", "",
		"treaties:\n  - {name: c, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: []}\n")
	head := readCSV(t, filepath.Join(out, "x", "aggregate_cashflows.csv"))[0]
	if s := strings.Join(head, ","); strings.Contains(s, "recapture_payment") || strings.Contains(s, "initial_premium") {
		t.Errorf("settlement columns with no settlement: %s", s)
	}
}
