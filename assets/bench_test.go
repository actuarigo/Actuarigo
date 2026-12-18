package assets

import "testing"

func BenchmarkTradingProjection(b *testing.B) {
	c, err := fixturePool("trading", "asset_inforce_rated", "assets_trading")
	if err != nil {
		b.Fatal(err)
	}
	liab := make([]float64, 600)
	for k := range liab {
		liab[k] = 20000 - 50*float64(k)
	}
	for range b.N {
		if _, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 600, LiabilityCashFlow: liab, OpeningCash: 2e6, MarketValues: true}); err != nil {
			b.Fatal(err)
		}
	}
}
