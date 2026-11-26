package assets

import (
	"strings"
	"testing"
)

func TestBorrowingLimit(t *testing.T) {
	const strat = "cash: {rate: 0.02, borrowing_limit_pct: 0.05}\nstrategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow, beyond_limit: %s}\n"
	liab := make([]float64, 12)
	liab[2] = -100000 // within 5% of about 2.5m: borrowed
	liab[5] = -400000 // beyond: the excess sold
	for _, rule := range []string{ShortfallSellProRata, ShortfallSellShortest, ShortfallSellLossesFirst} {
		c := tradingFixture(t, strings.Replace(strat, "%s", rule, 1))
		r := runStrategy(t, c, 12, 0, liab)
		for _, tr := range r.Trades {
			if tr.Kind == KindSell && tr.Month != 6 {
				t.Fatalf("%s: a sale in month %d", rule, tr.Month)
			}
		}
		if r.Cash[2] >= 0 || r.SalesProceeds[2] != 0 {
			t.Fatalf("%s: month 3 cash %v, sales %v: want borrowing only", rule, r.Cash[2], r.SalesProceeds[2])
		}
		// Month 6 ends at the limit: −5% of total assets before its trades.
		limit := 0.05 * totalBefore(r, 5)
		if r.SalesProceeds[5] == 0 || !near(r.Cash[5], -limit, 1e-9) {
			t.Fatalf("%s: month 6 cash %v, want −%v (sales %v)", rule, r.Cash[5], limit, r.SalesProceeds[5])
		}
		checkCash(t, r)
	}
	for extra, want := range map[string]string{
		"cash: {rate: 0.02, borrowing_limit_pct: 0.05}\nstrategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow}\n":                                     `"strategy.beyond_limit"`,
		"cash: {rate: 0.02, borrowing_limit_pct: 0.05}\nstrategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: sell_pro_rata, beyond_limit: sell_pro_rata}\n": "use shortfall: borrow",
		"cash: {rate: 0.02}\nstrategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow, beyond_limit: sell_pro_rata}\n":                                   "give cash.borrowing_limit_pct",
		"cash: {rate: 0.02, borrowing_limit_pct: 0.05}\nstrategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow, beyond_limit: borrow}\n":               `beyond_limit "borrow" must be sell_pro_rata`,
	} {
		if _, err := loadTrading(extra); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", extra, err, want)
		}
	}
	// Borrowing beyond a limit sells: no haircut.
	if _, err := loadTradingRaw("defaults: {rate: 0.002, method: haircut}\n" + strings.Replace(strat, "%s", "sell_pro_rata", 1)); err == nil || !strings.Contains(err.Error(), "haircut keeps") {
		t.Errorf("haircut with a borrowing limit: %v", err)
	}
}

// salesSpy records each live holding's gain per unit of par as the sale
// round of month at sees it.
type salesSpy struct {
	Strategy
	at    int
	gains map[string]float64
}

func (x *salesSpy) Sales(m int, s *State, c *Context) []Sale {
	if m == x.at {
		for i := range s.Holdings {
			if h := &s.Holdings[i]; s.Sellable(i) {
				x.gains[h.Bond.ID] = (h.MarketValue - h.BookValue) / h.Par
			}
		}
	}
	return x.Strategy.Sales(m, s, c)
}

func TestSellLossesAndGainsFirst(t *testing.T) {
	liab := make([]float64, 6)
	liab[2] = -300000 // less than any one holding: one sale
	for _, rule := range []string{ShortfallSellLossesFirst, ShortfallSellGainsFirst} {
		c := cashOnly(t, rule, "cash: {rate: 0.02, minimum: 1000}\n")
		spy := &salesSpy{Strategy: c.NewStrategy(), at: 3, gains: map[string]float64{}}
		r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 6, OpeningCash: 1000, LiabilityCashFlow: liab, Strategy: spy})
		if err != nil {
			t.Fatal(err)
		}
		var sold []Trade
		for _, tr := range r.Trades {
			if tr.Month == 3 && tr.Kind == KindSell {
				sold = append(sold, tr)
			}
		}
		if len(sold) != 1 || !near(r.Cash[2], 1000, 1e-9) {
			t.Fatalf("%s: sold %+v, cash %v", rule, sold, r.Cash[2])
		}
		want, best := "", 0.0
		for id, g := range spy.gains {
			if want == "" || (rule == ShortfallSellLossesFirst && g < best) || (rule == ShortfallSellGainsFirst && g > best) {
				want, best = id, g
			}
		}
		if sold[0].Holding != want {
			t.Fatalf("%s: sold %s, want %s (gains per par %v)", rule, sold[0].Holding, want, spy.gains)
		}
		checkCash(t, r)
	}
}
