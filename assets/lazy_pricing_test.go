package assets

import (
	"reflect"
	"testing"
)

// TestLazyPricingTrialMatches: a trial that wants no market value series
// prices its holdings only in the months its strategy sells (or values at
// market), and every other series is the one a projection priced every
// month gives: the same sales, cash, book values and income. Its market
// values agree in the months it prices and are 0 in the others.
func TestLazyPricingTrialMatches(t *testing.T) {
	for _, strategy := range []string{
		tradingStrategy,
		// The comment gives the fixture invest_new_money's template t5.
		"# templates as invest_new_money\nstrategy:\n  kind: target_mix\n  weights: {t5: 0.2, cash: 0.8}\n  targets: {all: 1}\n  buckets: [{name: all, term_band: [0, 100], templates: [t5]}]\n  rebalance_months: 6\n  tolerance: 0\n  shortfall: sell_pro_rata\n",
	} {
		c := solveFixture(t, tradingRows(12), "", strategy+earning)
		// Inflows each month, an outflow beyond the cash once a year.
		liab := make([]float64, 120)
		for m := range liab {
			liab[m] = 20
			if m%12 == 11 {
				liab[m] = -3000
			}
		}
		base := Options{ValuationDate: c.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, OpeningCash: 50}
		eager := base
		eager.MarketValues, eager.trial = true, true
		lazy := base
		lazy.trial = true
		e, err := Project(c, eager)
		if err != nil {
			t.Fatal(err)
		}
		l, err := Project(c, lazy)
		if err != nil {
			t.Fatal(err)
		}
		le, ll := reflect.ValueOf(*e), reflect.ValueOf(*l)
		for i := range le.NumField() {
			name := le.Type().Field(i).Name
			if name == "MarketValue" || !le.Type().Field(i).IsExported() {
				continue
			}
			if !reflect.DeepEqual(le.Field(i).Interface(), ll.Field(i).Interface()) {
				t.Errorf("%s: %s differs between a trial priced every month and one priced on demand", strategy, name)
			}
		}
		sold, priced := 0, 0
		for m := range e.MarketValue {
			if e.SalesProceeds[m] != 0 {
				sold++
			}
			if l.MarketValue[m] != 0 {
				priced++
				if l.MarketValue[m] != e.MarketValue[m] {
					t.Errorf("%s: month %d: market value %v priced on demand, %v priced every month", strategy, m+1, l.MarketValue[m], e.MarketValue[m])
				}
			}
		}
		if sold == 0 || priced == 0 || priced == len(e.MarketValue) {
			t.Errorf("%s: %d months with sales, %d priced of %d: the test does not reach the case", strategy, sold, priced, len(e.MarketValue))
		}
	}
}
