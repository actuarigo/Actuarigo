package assets

import (
	"math"
	"reflect"
	"testing"
)

// toleranceFixture is one zero-coupon bond of par 10,000,000 maturing at
// month 12, cash at 2% a year, no defaults or expenses, and liability
// outflows of 2,000,000 at month 12 and 3,123,456.78 at month 24. On the
// zero curve the bond is priced at par, so the starting assets are 10m × s.
// At month 12 the portfolio holds 10m s − 2m in cash; at month 24 that times
// 1.02 less 3,123,456.78. The month-24 value binds: it is 0 at starting
// assets of 2,000,000 + 3,123,456.78 / 1.02, and the least monthly value at
// starting assets A is (A − that) × 1.02.
func toleranceFixture(t *testing.T) (*Config, []float64, float64) {
	t.Helper()
	c := solveFixture(t, "Z1,,fixed,10000000,10000000,10000000,0,1,2027-01-31,,,,,,,\n", "", "strategy: none\ncash: {rate: 0.02}\n")
	return c, flowAt(24, map[int]float64{12: -2_000_000, 24: -3_123_456.78}), 2_000_000 + 3_123_456.78/1.02
}

func toleranceSolve(t *testing.T, c *Config, liab []float64, target Target) SolveResult {
	t.Helper()
	res, err := Solve(SolveInput{Config: c, Options: Options{ValuationDate: c.ValuationDate, Months: len(liab), LiabilityCashFlow: liab}, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled {
		t.Fatalf("not settled: %s", res.Reason)
	}
	return res
}

// TestRunOffTolerance (PF3 test 1): a run-off solve told 1,000 settles with
// the least monthly value within 1,000 of 0, in fewer trials than at half a
// cent, and its starting assets within 1,000 of the half-a-cent answer and
// of the closed form.
func TestRunOffTolerance(t *testing.T) {
	c, liab, want := toleranceFixture(t)
	cent := toleranceSolve(t, c, liab, RunOff{})
	wide := toleranceSolve(t, c, liab, RunOff{Tolerance: 1000})
	if math.Abs(cent.StartMarketValue-want) > runOffTolerance {
		t.Fatalf("half a cent: starting assets %.6f, closed form %.6f", cent.StartMarketValue, want)
	}
	least, _ := RunOff{}.Value(wide.Result, liab)
	if math.Abs(least) > 1000 {
		t.Errorf("told 1,000: least monthly value %.6f", least)
	}
	if want := (wide.StartMarketValue - want) * 1.02; math.Abs(least-want) > 1e-6 {
		t.Errorf("told 1,000: least monthly value %.6f, closed form %.6f", least, want)
	}
	if d := math.Abs(wide.StartMarketValue - cent.StartMarketValue); d > 1000 {
		t.Errorf("told 1,000: starting assets %.6f, %.6f from the half-a-cent answer", wide.StartMarketValue, d)
	}
	if !(wide.Iterations < cent.Iterations) {
		t.Errorf("told 1,000: %d trials, half a cent %d", wide.Iterations, cent.Iterations)
	}
	if cent.Tolerance != runOffTolerance || wide.Tolerance != 1000 {
		t.Errorf("tolerances reported %v and %v", cent.Tolerance, wide.Tolerance)
	}
}

// TestRunOffToleranceUntold (PF3 test 2): a solve told nothing is today's,
// half a cent, exactly: the same trials to the same answer, every series to
// the bit, for the run-off, the run-off set and sufficiency.
func TestRunOffToleranceUntold(t *testing.T) {
	c, liab, _ := toleranceFixture(t)
	untold := toleranceSolve(t, c, liab, RunOff{})
	told := toleranceSolve(t, c, liab, RunOff{Tolerance: runOffTolerance})
	if !reflect.DeepEqual(untold, told) {
		t.Fatalf("told nothing differs from half a cent: %+v, %+v", untold, told)
	}
	opts := setOpts(c, liab, liab)
	for _, pair := range [][2]SetTarget{
		{RunOffSet{}, RunOffSet{Tolerance: runOffTolerance}},
		{Sufficiency{Held: 1, Statistic: Statistic{Kind: StatisticMax}}, Sufficiency{Held: 1, Statistic: Statistic{Kind: StatisticMax}, Tolerance: runOffTolerance}},
	} {
		a, err := SolveSet(repeatConfig(c, 2), opts, pair[0])
		if err != nil {
			t.Fatal(err)
		}
		b, err := SolveSet(repeatConfig(c, 2), opts, pair[1])
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) || a.Tolerance != runOffTolerance {
			t.Errorf("%s: told nothing differs from half a cent", pair[0].Name())
		}
	}
	if SolveKey(RunOffSet{}, nil) != "solve run_off statistic max\nasset_overlay none\n" {
		t.Errorf("an untold run-off's key moved: %q", SolveKey(RunOffSet{}, nil))
	}
	if SolveKey(RunOffSet{Tolerance: 1000}, nil) == SolveKey(RunOffSet{}, nil) {
		t.Error("a told tolerance is not in the solve's key")
	}
}

// TestRunOffTerminalTolerance (PF3 test 3): a solve settled at 1,000 with a
// terminal residual of 600 is certified and reports 1,000. A cash shortfall
// over one cent or a surplus of 1,500 is not certified.
func TestRunOffTerminalTolerance(t *testing.T) {
	out := func(residual float64) SolveResult {
		return SolveResult{Settled: true, Tolerance: 1000, Result: &Result{Par: []float64{1, 0, 0}, MarketValue: []float64{1, 0, 0}, AccruedInterest: []float64{0, 0, 0}, Cash: []float64{0, residual, 0}, LiabilityCashFlow: []float64{0, -1, 0}}}
	}
	for _, r := range []float64{-0.01, 0, 600} {
		m, raw, tol, ok := RunOffTerminal(out(r))
		if !ok || m != 2 || raw != r || tol != 1000 {
			t.Errorf("residual %v at 1,000: %d %v %v %v", r, m, raw, tol, ok)
		}
	}
	for _, r := range []float64{1500, -0.011, -600, -1500} {
		if _, _, _, ok := RunOffTerminal(out(r)); ok {
			t.Errorf("residual %v at 1,000: certified", r)
		}
	}
}
