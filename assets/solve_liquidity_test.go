package assets

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// The hold-only asset cannot provide cash before month 12. The $100
// opening cash per unit of scale must cover the $500 month-6 payment,
// to within one cent, so scale = (500 − 0.01)/100 = 4.9999 and
// opening assets are 4.9999 × (1,000 + 100) = $5,499.89. After the
// last payment, cash is 4.9999 × 1,100 − 700 = $4,799.89. That surplus
// does not let a loose tolerance miss more than one cent in month 6. The
// tolerance locates the funding: within it above $5,499.89, never below,
// with the terminal cash the funding less the $700 paid.
func TestAuditSBA12LiquidityThreshold(t *testing.T) {
	c := solveFixture(t, "X1,external,,1000,1000,1000,,,,,,,,0,,\n", "X1,12,1000,0\n",
		"strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: sell_pro_rata}\ncash: {rate: 0, borrowing_rate: 0}\n")
	liab := flowAt(12, map[int]float64{6: -500, 12: -200})
	var tight float64
	for i, tol := range []float64{0.001, 100} {
		out, err := Solve(SolveInput{Config: c, Options: Options{
			ValuationDate: c.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, OpeningCash: 100,
		}, Target: RunOff{Tolerance: tol}})
		if err != nil || !out.Settled {
			t.Fatalf("tolerance %v: did not settle: %v (%s)", tol, err, out.Reason)
		}
		for month, cash := range out.Result.Cash {
			if !runOffCashFunded(cash) {
				t.Errorf("tolerance %v: month %d cash = %.12g", tol, month+1, cash)
			}
		}
		if got := out.StartMarketValue; got < 5499.89-1e-7 || got > 5499.89+tol+1e-7 {
			t.Errorf("tolerance %v: funding = %.12g, want 5499.89 to %v above it", tol, got, tol)
		}
		if got := out.Result.Cash[11]; math.Abs(got-(out.StartMarketValue-700)) > 1e-7 {
			t.Errorf("tolerance %v: terminal cash = %.12g, want the funding less 700", tol, got)
		}
		if !strings.Contains(out.Reason, "month 6") {
			t.Errorf("tolerance %v: missing liquidity constraint: %q", tol, out.Reason)
		}
		if _, _, _, ok := RunOffTerminal(out); ok {
			t.Errorf("tolerance %v: certified terminal exhaustion despite surplus", tol)
		}
		if i == 0 {
			tight = out.StartMarketValue
		} else if tight-out.StartMarketValue > tol {
			t.Errorf("loose tolerance lowered funding by %g, more than %g", tight-out.StartMarketValue, tol)
		}
	}
}

// Four par-priced, zero-coupon holdings totaling $2,381 on a flat zero
// curve can meet 11 outflows totaling $383 by sales, then pay $659 at maturity.
// Required starting assets are 383 + 659 = $1,042. Recomputing proportional
// fractions per holding can undershoot those interim payments by roundoff.
func TestRunOffPartialSalesFundPayments(t *testing.T) {
	var holdings strings.Builder
	for i, par := range []int{891, 591, 166, 733} {
		fmt.Fprintf(&holdings, "Z%d,,fixed,%d,%d,%d,0,1,2027-01-31,,,,,,,\n", i+1, par, par, par)
	}
	c := solveFixture(t, holdings.String(), "",
		"strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: sell_pro_rata}\ncash: {rate: 0, borrowing_rate: 0}\n")
	liab := []float64{-17, -42, -30, -3, -22, -80, -11, -21, -1, -70, -86, -659}
	out := runOffSolve(t, c, liab, 0)
	if !out.Settled || math.Abs(out.StartMarketValue-1042) > runOffTolerance {
		t.Fatalf("want 1042, got %.12g (settled %t: %s)", out.StartMarketValue, out.Settled, out.Reason)
	}
	for month, cash := range out.Result.Cash {
		if !runOffCashFunded(cash) {
			t.Errorf("month %d cash = %.12g, want no more than a cent short", month+1, cash)
		}
	}
}

// A zero-rate $500,000,000 bond pays at month 2. Paying $0.25 in month
// 1 and $499,999,999.75 in month 2 thus requires precisely $500,000,000
// at issue: sell $0.25 first, then use the remaining par at maturity.
// The holding-relative cutoff ($0.50) is capped at half a cent in cash, so
// an ordinary projection sells it too (LIM-EBS-015).
func TestRunOffFundsSmallOrderedSale(t *testing.T) {
	c := solveFixture(t, "Z1,,fixed,500000000,500000000,500000000,0,1,2026-03-31,,,,,,,\n", "",
		"strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: sell_shortest}\ncash: {rate: 0, borrowing_rate: 0}\n")
	liab := []float64{-0.25, -499999999.75}
	unconstrained, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 2, LiabilityCashFlow: liab})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(unconstrained.SalesProceeds[0]-0.25) > 1e-12 || unconstrained.Cash[0] < -saleCutoff {
		t.Fatalf("ordinary projection skips the $0.25 sale: proceeds %v, cash %v", unconstrained.SalesProceeds[0], unconstrained.Cash[0])
	}
	out := runOffSolve(t, c, liab, 0)
	if !out.Settled || math.Abs(out.StartMarketValue-500000000) > runOffTolerance {
		t.Fatalf("want 500000000, got %.12g (settled %t: %s)", out.StartMarketValue, out.Settled, out.Reason)
	}
	if got := out.Result.SalesProceeds[0]; math.Abs(got-0.25) > 1e-12 || out.Result.Cash[0] < 0 {
		t.Fatalf("actual month-1 sale %.12g and cash %.12g, want proceeds 0.25 and funded cash", got, out.Result.Cash[0])
	}
}

// A $1 premium buys par of 1/1.001 after a 10-bp transaction charge.
// Exact spending is $1. On the engine's binary64 path the purchase spends
// $1.0000000000000002. That cannot disqualify every scale. Half of the
// $1,000 hold-only position pays the $500 maturity benefit at a proven
// funded scale. That establishes a bound, not an exact optimum.
func TestRunOffReinvestmentRoundoff(t *testing.T) {
	c := solveFixture(t, "X1,external,,1000,1000,1000,,,,,,,,0,,\n", "X1,12,1000,0\n",
		"strategy: {kind: invest_new_money, weights: {t5: 1}, shortfall: sell_pro_rata}\ncash: {rate: 0, borrowing_rate: 0}\ntransaction_costs_bps: 10\n")
	liab := flowAt(12, map[int]float64{1: 1, 12: -500})
	opts := Options{ValuationDate: c.ValuationDate, Months: 12, LiabilityCashFlow: liab}
	control, err := Project(c.Scale(0.5), opts)
	if err != nil {
		t.Fatal(err)
	}
	if control.Cash[0] >= 0 || !runOffCashFunded(control.Cash[0]) {
		t.Fatalf("expected sub-cent purchase roundoff, got %.17g", control.Cash[0])
	}
	out := runOffSolve(t, c, liab, 0)
	if !out.Settled || out.StartMarketValue > 500+runOffTolerance {
		t.Fatalf("expected funded starting amount no higher than the $500 control plus terminal tolerance, got %.12g (%s)", out.StartMarketValue, out.Reason)
	}
	if cashShortfall(out.Result, 11) >= 0 {
		t.Fatalf("unfunded months: %v", out.Result.Cash)
	}
}

// A hold-only bond pays only in month 2. It cannot fund a month-1
// payment of $0.02 at any scale, even with $1,000 terminal tolerance.
func TestRunOffRejectsMoreThanCentDespiteLooseTolerance(t *testing.T) {
	c := solveFixture(t, "X1,external,,1000,1000,1000,,,,,,,,0,,\n", "X1,2,1000,0\n",
		"strategy: none\ncash: {rate: 0, borrowing_rate: 0}\n")
	out, err := Solve(SolveInput{Config: c, Options: Options{
		ValuationDate: c.ValuationDate, Months: 2, LiabilityCashFlow: []float64{-0.02, -1000},
	}, Target: RunOff{Tolerance: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Settled || !strings.Contains(out.Reason, "month 1") {
		t.Fatalf("settled %v, reason %q, want an unfunded month 1", out.Settled, out.Reason)
	}
}
