package assets

import (
	"math"
	"strings"
	"testing"
)

func TestCollarTerminalBorrowingRate(t *testing.T) {
	for _, tc := range []struct {
		name, cash string
		growth     float64
	}{
		{"positive", "cash: {rate: 0, borrowing_rate: 0.12}\n", math.Pow(1.12, 1./12)},
		{"zero", "cash: {rate: 0, borrowing_rate: 0}\n", 1},
		{"omitted", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := solveFixture(t, "B1,,fixed,1000,1000,1000,0,1,2026-02-28,,,,,,,\n", "", "strategy: none\n"+tc.cash)
			opts := setOpts(c, []float64{-90, 80})
			amount := 10.0
			col := &Collar{
				Amount: &amount, Observation: ObserveEnd, NoEarnedBase: NoEarnedBaseBorrowingRate,
				Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate},
				EarnedBaseShare: CollarEarnedBaseShareDefault,
			}
			got, err := SolveSet([]*Config{c}, opts, col)
			if err != nil {
				t.Fatal(err)
			}
			if tc.growth == 0 {
				if got.Settled || !strings.Contains(got.Reason, "month 2: the portfolio's earned-rate base 0") ||
					!strings.Contains(got.Reason, "A borrowing rate in the asset rules would let this month be discounted.") {
					t.Fatalf("missing borrowing rate: settled %v, reason %q", got.Settled, got.Reason)
				}
				col.NoEarnedBase = ""
				blank, err := SolveSet([]*Config{c}, opts, col)
				if err != nil || blank.Settled || blank.Reason != strings.Replace(got.Reason, ". A borrowing rate in the asset rules would let this month be discounted.", "", 1) {
					t.Fatalf("blank fallback: settled %v, reason %q, error %v", blank.Settled, blank.Reason, err)
				}
				return
			}
			// Month 2 starts with cash of -80. The configured rate is
			// charged on it, and the 80 inflow comes at the end of month 2.
			want := 90 - 80/tc.growth
			if !got.Settled || math.Abs(got.Reserve-want) > 1e-10 ||
				math.Abs(got.Result.BorrowingCost[1]-80*(tc.growth-1)) > 1e-10 {
				t.Fatalf("reserve %.12g, want %.12g, settled %v, reason %q", got.Reserve, want, got.Settled, got.Reason)
			}
		})
	}
}
