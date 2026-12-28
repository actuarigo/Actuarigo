package assets

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

// zeroMonthConfig is a portfolio of one bond that buys new money and sells
// for a shortfall, first trading at first, with the cash keys given.
func zeroMonthConfig(t *testing.T, first, cash string) *Config {
	t.Helper()
	return solveFixture(t, "Z1,,fixed,10000000,10000000,10000000,0,1,2030-01-31,,,,,,,\n", "",
		"strategy: {kind: invest_new_money, weights: {t5: 1}, shortfall: sell_pro_rata, first_trade: "+first+"}\ncash: {rate: 0.02"+cash+"}\n")
}

var zeroMonthCases = []struct {
	name, first, cash string
	opening           float64
}{
	{"opening cash", FirstTradeValuation, "", 2e6},
	{"cash floor, no opening cash", FirstTradeValuation, ", minimum_pct: 0.01", 0},
	{"cash floor and opening cash", FirstTradeValuation, ", minimum_pct: 0.01", 2e6},
	{"nothing to trade", FirstTradeValuation, "", 0},
	// The default first trade also trades at the valuation date when the
	// opening cash is negative and a run-off may not borrow.
	{"negative opening cash, valuation", FirstTradeValuation, "", -1e6},
	{"negative opening cash, month 1", FirstTradeMonth1, "", -1e6},
}

// A projection of no months reads the opening position: it makes no trade
// at the valuation date (whose totals are month 1's, which it does not
// have), and its opening values are those of the same portfolio projected.
func TestZeroMonthProjectionDoesNotTrade(t *testing.T) {
	for _, tc := range zeroMonthCases {
		for _, runOff := range []bool{false, true} {
			c := zeroMonthConfig(t, tc.first, tc.cash)
			o := Options{ValuationDate: c.ValuationDate, OpeningCash: tc.opening, SnapshotMonths: []int{0}, runOff: runOff}
			r, err := Project(c, o)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if len(r.Trades) != 0 || r.Len() != 0 {
				t.Errorf("%s: %d trades, %d months", tc.name, len(r.Trades), r.Len())
			}
			if h := r.Snapshots[0].Holdings; len(h) != 1 || h[0].Par != 1e7 {
				t.Errorf("%s: the holdings read are not the opening ones: %+v", tc.name, h)
			}
			o.Months, o.SnapshotMonths = 12, nil
			full, err := Project(c, o)
			if err != nil {
				t.Fatalf("%s, 12 months: %v", tc.name, err)
			}
			if got, want := startValue(r), startValue(full); got != want || got != 1e7+tc.opening {
				t.Errorf("%s: starting assets read %v, the projection's %v", tc.name, got, want)
			}
		}
	}
}

// The two solves that read the starting assets from a projection of no
// months: a run-off told a tolerance above a cent (its grid's assets per
// scale) and a collar from a stated amount.
func TestZeroMonthReadInSolves(t *testing.T) {
	cd, err := CurveDiscount(flatSnapshotCurve("flat2", 0.02), 24)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range zeroMonthCases {
		c := zeroMonthConfig(t, tc.first, tc.cash)
		liab := flowAt(24, map[int]float64{12: -2_000_000, 24: -3_123_456.78})
		opts := setOpts(c, liab)
		opts[0].OpeningCash = tc.opening
		res, err := SolveSet([]*Config{c}, opts, RunOffSet{Tolerance: 1000})
		if err != nil {
			t.Fatalf("%s, run-off: %v", tc.name, err)
		}
		if !res.Settled {
			t.Fatalf("%s, run-off not settled: %s", tc.name, res.Reason)
		}
		if want := res.Scale * (1e7 + tc.opening); math.Abs(res.StartMarketValue-want) > 1e-6*want {
			t.Errorf("%s, run-off: starting assets %v, want the scale's %v", tc.name, res.StartMarketValue, want)
		}
		if least, _ := (RunOff{}).Value(res.Result, liab); least < -runOffTolerance || least > 1000 {
			t.Errorf("%s, run-off: least monthly value %v, want within [0, 1000]", tc.name, least)
		}

		amount := 6e6
		res, err = SolveSet([]*Config{c}, opts, &Collar{Statistic: Statistic{Kind: StatisticNone}, Discount: cd, Amount: &amount})
		if err != nil {
			t.Fatalf("%s, stated amount: %v", tc.name, err)
		}
		if want := amount / (1e7 + tc.opening); !res.Settled || math.Abs(res.Scale-want) > 1e-12 || math.Abs(res.StartValue-amount) > 1e-6 {
			t.Errorf("%s, stated amount: settled %v (%s), scale %v (want %v), starting assets %v", tc.name, res.Settled, res.Reason, res.Scale, want, res.StartValue)
		}
	}
}

// ValuationHoldings is the valuation date's holdings, whatever the
// strategy's first trade and its borrowing limit.
func TestValuationHoldingsFirstTrade(t *testing.T) {
	list := func(first string) []HoldingRow {
		c := tradingFixture(t, strings.Replace("cash: {rate: 0.02, borrowing_rate: 0.05, borrowing_limit_pct: 0.1}\n"+
			"strategy: {kind: invest_new_money, weights: {corp_a_10y: 1}, shortfall: borrow, beyond_limit: sell_pro_rata, first_trade: %s}\n", "%s", first, 1))
		rows, err := ValuationHoldings(c)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if a, b := list(FirstTradeMonth1), list(FirstTradeValuation); len(a) == 0 || !reflect.DeepEqual(a, b) {
		t.Errorf("%d holdings at the default first trade, %d at the valuation date's", len(a), len(b))
	}
}
