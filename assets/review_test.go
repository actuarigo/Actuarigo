package assets

import (
	"math"
	"strings"
	"testing"
)

// totalBefore is the total assets at the end of month k+1 before its
// trades: after them less the costs they paid (sales and purchases move
// assets between bonds and cash, except for gains, which are 0 at par).
func totalBefore(r *Result, k int) float64 {
	return r.TotalAssets(k) + r.TransactionCosts[k] - r.RealisedGains[k]
}

func TestCashMinimumPct(t *testing.T) {
	c := tradingFixture(t, "cash: {rate: 0.02, minimum: 1000, minimum_pct: 0.05}\n"+
		"strategy: {kind: invest_new_money, weights: {corp_a_10y: 0.7, corp_bbb_5y: 0.3}, shortfall: sell_pro_rata}\n")
	liab := make([]float64, 60)
	for k := range liab {
		liab[k] = 30000 - 2000*float64(k) // inflows, then outflows
	}
	r := runStrategy(t, c, 60, 1e6, liab)
	for k := 0; k < r.Len(); k++ {
		floor := max(1000, 0.05*totalBefore(r, k))
		if !near(r.Cash[k], floor, 1e-9) {
			t.Fatalf("month %d: cash %v, want the floor 5%% of %v = %v", k+1, r.Cash[k], totalBefore(r, k), floor)
		}
	}
	checkCash(t, r)
}

func TestCashMaximumPct(t *testing.T) {
	c := tradingFixture(t, "cash: {rate: 0.02, maximum_pct: 0.02}\ntransaction_costs_bps: 10\n"+
		"strategy: {kind: invest_new_money, weights: {corp_a_10y: 0.3, corp_bbb_5y: 0.2, cash: 0.5}, shortfall: sell_pro_rata}\n")
	liab := make([]float64, 60)
	for k := range liab {
		liab[k] = 50000
	}
	r := runStrategy(t, c, 60, 2e6, liab)
	capped := 0
	for k := 0; k < r.Len(); k++ {
		limit := 0.02 * totalBefore(r, k)
		if r.Cash[k] > limit*(1+1e-9) {
			t.Fatalf("month %d: cash %v above the cap %v", k+1, r.Cash[k], limit)
		}
		if near(r.Cash[k], limit, 1e-9) {
			capped++
		}
	}
	// Month 1: half of 2m would stay in cash; the cap invests all but 2%,
	// split 0.3 : 0.2 over the templates.
	var a, b float64
	for _, tr := range r.Trades {
		if tr.Month == 1 {
			if tr.Template == "corp_a_10y" {
				a += tr.Par
			} else {
				b += tr.Par
			}
		}
	}
	if capped == 0 || !near(a/b, 1.5, 1e-12) {
		t.Fatalf("capped %d months; month 1 bought %v and %v", capped, a, b)
	}
	checkCash(t, r)
}

// TestShortfallKeepsTheFloor: whatever min_trade, the shortfall rules end
// each month at the floor, unless every holding has been sold.
func TestShortfallKeepsTheFloor(t *testing.T) {
	liab := make([]float64, 48)
	for k := range liab {
		liab[k] = -40000 - 3000*float64(k%7)
	}
	for _, rule := range []string{ShortfallSellProRata, ShortfallSellShortest, ShortfallSellLongest} {
		for _, minTrade := range []string{"0", "100000", "400000", "5000000"} {
			c := tradingFixture(t, "cash: {rate: 0.02, minimum: 25000}\nstrategy: {kind: invest_new_money, weights: {corp_a_10y: 0.5, cash: 0.5}, shortfall: "+
				rule+", min_trade: "+minTrade+"}\n")
			r := runStrategy(t, c, 48, 25000, liab)
			for k := 0; k < r.Len(); k++ {
				if r.Cash[k] < 25000*(1-1e-9) && r.Par[k] > 0 {
					t.Fatalf("%s, min_trade %s, month %d: cash %v below the floor with %v of par left", rule, minTrade, k+1, r.Cash[k], r.Par[k])
				}
			}
			checkCash(t, r)
		}
	}
}

func TestNoCashFloorDoesNotSellToBuildIt(t *testing.T) {
	c := tradingFixture(t, "cash: {rate: 0.02, minimum: 50000, minimum_pct: 0.01}\n"+
		"strategy: {kind: invest_new_money, weights: {corp_a_10y: 1}, shortfall: sell_pro_rata}\n")
	with, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 24})
	if err != nil {
		t.Fatal(err)
	}
	without, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 24, NoCashFloor: true})
	if err != nil {
		t.Fatal(err)
	}
	// With the floor, month 1 sells to build it (50,000, less the month's
	// coupon); without, nothing then. (Later months may sell slivers to pay
	// investment expenses in months without a coupon: cash cannot go below 0.)
	if with.SalesProceeds[0] < 20000 || without.SalesProceeds[0] != 0 {
		t.Fatalf("month 1 sales: %v with the floor, %v without", with.SalesProceeds[0], without.SalesProceeds[0])
	}
	for k := range without.Cash {
		if without.Cash[k] < -1e-6 || without.SalesProceeds[k] > 5000 {
			t.Fatalf("month %d without the floor: cash %v, sales %v", k+1, without.Cash[k], without.SalesProceeds[k])
		}
	}
}

func TestBucketBandIncludesItsUpperEnd(t *testing.T) {
	b := []Bucket{{Name: "short", TermLo: 0, TermHi: 5}, {Name: "long", TermLo: 5, TermHi: math.Inf(1)}}
	for years, want := range map[float64]int{1.0 / 12: 0, 5: 0, 5.0001: 1, 30: 1} {
		if got := firstBucket(b, "A", years); got != want {
			t.Errorf("%v years: bucket %d, want %d", years, got, want)
		}
	}
}

func TestReviewLoadErrors(t *testing.T) {
	mix := strings.Replace(mixYAML, "%s", "0.02", 1)
	for _, tc := range []struct{ extra, want string }{
		{"cash: {rate: 0.02, minimum_pct: 0.05, maximum_pct: 0.02}\n", "below cash.minimum_pct"},
		{"cash: {rate: 0.02, maximum_pct: 2}\n", "cash.maximum_pct = 2 is outside [0, 1]"},
		{"cash: {rate: 0.02, minimum_pct: -0.1}\n", "cash.minimum_pct = -0.1 is outside [0, 1]"},
		{"cash: {rate: 0.02, maximum_pct: 0.05}\nstrategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow}\n", "give some template a weight"},
		{"cash: {minimum: 10}\nstrategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow}\n", "give cash.borrowing_rate"},
		// A 5-year template in a bucket ending below 5 years lands in the next.
		{"cash: {rate: 0.02}\n" + strings.Replace(strings.Replace(mix, "[0, 5]", "[0, 4]", 1), "[5, 100]", "[4, 100]", 1), "lands in bucket long"},
		{"cash: {rate: 0.02}\n" + strings.Replace(mix, "[0, 5]", "[0, 4]", 1), "lands in no bucket"}, // (4, 5] is in neither
		{"cash: {rate: 0.02}\n" + strings.Replace(mix, "term_band: [0, 5]", "ratings: [A], term_band: [0, 5]", 1), "rating BBB"},
	} {
		_, err := loadTrading(tc.extra)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want %q", tc.extra, err, tc.want)
		}
	}
	// The shipped convention loads: [0, 5] takes a 5-year template.
	if _, err := loadTrading("cash: {rate: 0.02}\n" + mix); err != nil {
		t.Fatal(err)
	}
}

func TestDollarDurations(t *testing.T) {
	cv := flatCurve{0.04, []int{12, 60, 120}}
	a := Analyse(0, cv, cv.tenors, 1e-5, zero(60, 100))
	if !near(a.DollarDuration, a.PV*5/1.04, 1e-7) || !near(a.DollarKRD[1], a.DollarDuration, 1e-9) {
		t.Fatalf("dollar duration %v, want %v; KRDs %v", a.DollarDuration, a.PV*5/1.04, a.DollarKRD)
	}
	// Defined for a negative PV, where the duration is not.
	n := Analyse(0, cv, cv.tenors, 1e-5, zero(60, -100))
	if n.Defined() || !near(n.DollarDuration, -a.DollarDuration, 1e-12) {
		t.Fatalf("negative stream: %+v", n)
	}
	gap := ALM{Assets: a, Liabilities: Analyse(0, cv, cv.tenors, 1e-5, zero(120, 50))}
	if want := a.DollarDuration - gap.Liabilities.DollarDuration; gap.DollarDurationGap() != want {
		t.Fatalf("dollar gap %v, want %v", gap.DollarDurationGap(), want)
	}
}
