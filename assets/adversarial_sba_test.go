//go:build audit

package assets

import (
	"fmt"
	"github.com/actuarigo/actuarigo/scenarios"
	"math"
	"strings"
	"testing"
)

func TestAuditSBA02MinTrade(t *testing.T) {
	const m1 = "Z1,,fixed,500,500,500,0,1,2026-02-28,,,,,,,\n"
	c := solveFixture(t, m1, "", "strategy: {kind: invest_new_money, weights: {t5: 1}, shortfall: sell_pro_rata, min_trade: 1000}\ntransaction_costs_bps: 500\ncash: {rate: 0, borrowing_rate: 0}\n")
	liab := flowAt(2, map[int]float64{2: -1025})
	for _, opening := range []float64{1025, 1050.50} {
		r, err := Project(c.Scale(opening/500), Options{ValuationDate: c.ValuationDate, Months: 2, LiabilityCashFlow: liab, Unscaled: true, MarketValues: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("opening %.2f, month 2 cash %.5f", opening, r.Cash[1])
		if opening == 1025 && math.Abs(r.Cash[1]) > 1e-8 {
			t.Fatal("control has not exhausted assets")
		}
		if opening > 1025 && r.Cash[1] >= 0 {
			t.Fatal("control did not cross a discontinuity")
		}
	}
	r := runOffSolve(t, c, liab, 0)
	if r.Settled && r.StartMarketValue > 1025.02 {
		t.Errorf("reported settled at %.5f despite feasible 1025.00", r.StartMarketValue)
	}
}
func TestAuditSBA08EmptyDefaultTables(t *testing.T) {
	_, errs := loadDefaultCosts(&defaultsFile{}, "nominal_by_year", func(s string) string { return s })
	if len(errs) == 0 {
		t.Fatal("nominal_by_year accepts no expected loss or downgrade table")
	}
}

// A no-borrowing run-off with a negative opening balance pays it at the
// valuation date by the shortfall rule's sales (owner, 2026-12-08): no
// month carries borrowing interest, cash is funded from month 1, and the
// requirement includes the debt. The zero-coupon bond is worth 1,000 s;
// the debt, 100 s, is paid from it at once; the 900 s left pays 500 at
// month 12, so s = 5/9 and the starting assets (bond less debt) are 500.
func TestAuditSBA09NegativeOpeningCash(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: sell_pro_rata}\ncash: {borrowing_rate: 0.04}\n")
	r, err := Solve(SolveInput{Config: c, Options: Options{ValuationDate: c.ValuationDate, Months: 12, LiabilityCashFlow: flowAt(12, map[int]float64{12: -500}), OpeningCash: -100}, Target: RunOff{}})
	if err != nil || !r.Settled {
		t.Fatalf("solve: %v %s", err, r.Reason)
	}
	for m, cost := range r.Result.BorrowingCost {
		if cost != 0 {
			t.Errorf("no-borrowing run-off charges borrowing interest %.5f in month %d on opening cash %.5f", cost, m+1, r.Result.OpeningCash)
		}
	}
	if r.Result.Cash[0] < -runOffCashAllowance || r.Result.SalesProceeds[0] <= 0 {
		t.Errorf("opening debt not paid at the valuation date: month 1 cash %.5f, sales %.5f", r.Result.Cash[0], r.Result.SalesProceeds[0])
	}
	if math.Abs(r.StartMarketValue-500) > runOffTolerance {
		t.Errorf("starting assets %.5f, want 500 (the requirement includes the debt)", r.StartMarketValue)
	}
}
func TestAuditSBA13ScaleCap(t *testing.T) {
	c := solveFixture(t, strings.ReplaceAll(zero12, "1000", "1"), "", "strategy: none\n")
	r := runOffSolve(t, c, flowAt(12, map[int]float64{12: -2000000}), 0)
	if !r.Settled || math.Abs(r.StartMarketValue-2000000) > 0.02 {
		t.Errorf("feasible at 2000000: settled=%v, start=%f scale=%f, reason=%s", r.Settled, r.StartMarketValue, r.Scale, r.Reason)
	}
}
func TestAuditSBA16LotCutoff(t *testing.T) {
	strategy := "strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: sell_shortest}\ncash: {rate: 0, borrowing_rate: 0}\n"
	one := solveFixture(t, strings.ReplaceAll(zero12, "1000", "10000000000"), "", strategy)
	var split string
	for i, par := range []string{"3333333333", "3333333333", "3333333334"} {
		split += strings.Replace(strings.ReplaceAll(zero12, "1000", par), "Z1,", fmt.Sprintf("Z%d,", i+1), 1)
	}
	three := solveFixture(t, split, "", strategy)
	l := flowAt(12, map[int]float64{1: -5, 12: -9000000000})
	const want = 9000000005
	o := Options{ValuationDate: one.ValuationDate, Months: 12, LiabilityCashFlow: l, MarketValues: true, Unscaled: true}
	a, ea := Project(one.Scale(want/1e10), o)
	b, eb := Project(three.Scale(want/1e10), o)
	if ea != nil || eb != nil {
		t.Fatalf("controls: %v / %v", ea, eb)
	}
	if math.Abs(b.Cash[0]) > 0.01 || math.Abs(b.Cash[11]) > 0.01 {
		t.Fatalf("split oracle does not fund both months, cash %f, %f", b.Cash[0], b.Cash[11])
	}
	r := runOffSolve(t, one, l, 0)
	if !r.Settled || math.Abs(r.StartMarketValue-want) > 0.02 || a.Cash[0] < -.01 {
		t.Errorf("split pays both months at %d, one lot has month 1 cash %.5f and solver settled=%v, start=%.5f, reason=%s", want, a.Cash[0], r.Settled, r.StartMarketValue, r.Reason)
	}
}
func TestAuditSBA17OrderOfTiedScenarios(t *testing.T) {
	c := solveFixture(t, strings.ReplaceAll(strings.ReplaceAll(zero12, "1000", "100"), "2027-01-31", "2028-01-31"), "", "strategy: none\n")
	// Scenario n's path: rates 0 in year 1, then r. Distinct numbers, so the
	// owner's rule (lowest-numbered scenario drives a tie) can be checked.
	set := &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "1y", Months: 12}}, Scenarios: []scenarios.Scenario{
		{Number: 1, Rates: [][]float64{{0}, {-.05}}},
		{Number: 2, Rates: [][]float64{{0}, {.12}}},
	}}
	mk := func(n int) *Config {
		cp := *c
		cp.Scenario = n
		cp.InterestRates = set
		return &cp
	}
	a, b := mk(1), mk(2)
	l := flowAt(24, map[int]float64{24: -100})
	o := Options{ValuationDate: c.ValuationDate, Months: 24, LiabilityCashFlow: l}
	run := func(cfgs ...*Config) SetResult {
		opts := make([]Options, len(cfgs))
		for k := range opts {
			opts[k] = o
		}
		res, err := SolveSet(cfgs, opts, RunOffSet{})
		if err != nil || !res.Settled {
			t.Fatalf("invalid control: %+v %v", res.SolveResult, err)
		}
		if res.StartMarketValue != 100 {
			t.Fatalf("not an exact BEL tie at 100: %v", res.PerScenario)
		}
		return res
	}
	mark := func(r SetResult) float64 {
		return r.Result.MarketValue[11] + r.Result.AccruedInterest[11] + r.Result.Cash[11]
	}
	one, two := mark(run(a)), mark(run(b))
	if one == two {
		t.Fatalf("the two paths do not differ at year 1 (%.10f): the test cannot tell which drives", one)
	}
	ab, ba := run(a, b), run(b, a)
	if ab.PerScenario[0] != ab.PerScenario[1] {
		t.Fatalf("not an exact BEL tie: %v", ab.PerScenario)
	}
	for _, c := range []struct {
		name string
		r    SetResult
	}{{"listed 1, 2", ab}, {"listed 2, 1", ba}} {
		if got := mark(c.r); got != one {
			t.Errorf("%s: the risk margin driver at year 1 is %.10f, want scenario 1's %.10f (scenario 2's is %.10f): the lowest-numbered tied scenario must drive", c.name, got, one, two)
		}
	}
}

// The upstream fixture declares the vendor receipt gross. Its otherwise
// identical blank and explicit gross cases should get the same BMA loss or
// the blank case should explicitly declare that the gross basis is unknown.
func TestAuditSBA15VendorGross(t *testing.T) {
	o, err := LoadOverlay("../regimes/ebs/overlays/sba.base.yaml")
	if err != nil {
		t.Fatal(err)
	}
	run := func(flag string) SolveResult {
		row := "X1,external,,1000,1000,1000,,,,,,BBB,0,," + flag + ",\n"
		c := solveFixture(t, row, "X1,12,1000,0\n", "strategy: none\nratings: {scheme: letters}\n")
		c, err = o.Apply(c)
		if err != nil {
			t.Fatal(err)
		}
		r := runOffSolve(t, c, flowAt(12, map[int]float64{12: -1000}), 0)
		if !r.Settled {
			t.Fatal(r.Reason)
		}
		return r
	}
	blank, gross := run(""), run("true")
	if math.Abs(gross.StartMarketValue-1000/(1-0.0028)) > 0.02 {
		t.Fatalf("gross control did not take prescribed costs: %.5f", gross.StartMarketValue)
	}
	if gross.StartMarketValue-blank.StartMarketValue > 0.02 {
		t.Errorf("blank apply_defaults with gross input requires %.5f, versus %.5f when flagged gross", blank.StartMarketValue, gross.StartMarketValue)
	}
}
