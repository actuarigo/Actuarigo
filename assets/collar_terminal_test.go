package assets

import (
	"math"
	"testing"
)

func TestCollarTerminalAudit(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\ncash: {rate: 0, borrowing_rate: 0}\n")
	for _, tc := range []struct {
		name       string
		flows      []float64
		every, end float64
		everyMonth int
	}{
		{"deterministic reserve", []float64{-90, 80}, 90, 10, 1},
		{"exclusion baseline", []float64{-100, 90}, 100, 10, 1},
		{"exclusion shock", []float64{-100, 80}, 100, 20, 1},
		{"shortfall grows to the end", []float64{-15, -35}, 50, 50, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := CurveDiscount(flatSnapshotCurve("zero", 0), len(tc.flows))
			if err != nil {
				t.Fatal(err)
			}
			opts := setOpts(c, tc.flows)
			upper := 200.0
			col := &Collar{Low: .98, High: 1.02, UpperAtLeast: &upper, Statistic: Statistic{Kind: StatisticNone}, Discount: d}
			every, err := SolveSet([]*Config{c}, opts, col)
			if err != nil || !every.Settled || math.Abs(every.Reserve-tc.every) > 1e-10 || every.ScenarioReserves[0].Month != tc.everyMonth {
				t.Fatalf("every month: reserve %.12g, binding %+v, reason %q, error %v", every.Reserve, every.ScenarioReserves, every.Reason, err)
			}
			col.Observation = ObserveEnd
			end, err := SolveSet([]*Config{c}, opts, col)
			if err != nil || !end.Settled || math.Abs(end.Reserve-tc.end) > 1e-10 || end.ScenarioReserves[0].Month != len(tc.flows) {
				t.Fatalf("terminal: reserve %.12g, want %.12g, binding %+v, reason %q, error %v", end.Reserve, tc.end, end.ScenarioReserves, end.Reason, err)
			}
			_, high := col.bounds(end.Reserve)
			if end.StartMarketValue < .98*end.Reserve || end.StartMarketValue > upper || high != upper {
				t.Fatalf("collar with NPR %.2f: start %.12g, reserve %.12g", upper, end.StartMarketValue, end.Reserve)
			}
			col.UpperAtLeast = nil
			end, err = SolveSet([]*Config{c}, opts, col)
			if err != nil || !end.Settled || end.StartMarketValue < .98*end.Reserve || end.StartMarketValue > 1.02*end.Reserve {
				t.Fatalf("collar without NPR: start %.12g, reserve %.12g, reason %q, error %v", end.StartMarketValue, end.Reserve, end.Reason, err)
			}
		})
	}
}

// The bond matures in month 1 at par, with no gain or default. Cash
// alone earns interest. The first month's net earned rate is the cash
// yield weighted by its share of starting assets. After the maturity,
// everything earns the cash rate. Project takes both flows at month end.
func TestCollarTerminalCashFlowPV(t *testing.T) {
	c := solveFixture(t, "B1,,fixed,1000,1000,1000,0,1,2026-02-28,,,,,,,\n", "", "strategy: none\ncash: {rate: 0.12}\n")
	opts := setOpts(c, []float64{-30, -90})
	opts[0].OpeningCash = 500
	col := &Collar{Low: 0.98, High: 1.02, Observation: ObserveEnd, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault}
	got, err := SolveSet([]*Config{c}, opts, col)
	if err != nil || !got.Settled {
		t.Fatalf("terminal solve: %v, %s", err, got.Reason)
	}
	cashGrowth := math.Pow(1.12, 1.0/12)
	firstGrowth := 1 + (cashGrowth-1)/3
	want := 30/firstGrowth + 90/(firstGrowth*cashGrowth)
	// The telescoping sum and the two separately discounted flows have
	// different rounding, and the bond's book yield is solved numerically.
	if math.Abs(got.Reserve-want) > 1e-8 {
		t.Errorf("terminal reserve %.12g, direct cash-flow PV %.12g", got.Reserve, want)
	}
}
