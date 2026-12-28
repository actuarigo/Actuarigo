package assets

import (
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/scenarios"
)

func BenchmarkMonthlyPricing(b *testing.B) {
	for _, tc := range []struct {
		name         string
		count, years int
		floating     bool
	}{
		{"Sparse", 1, 10, false},
		{"Long", 1, 100, false},
		{"Fixed", 100, 30, false},
		{"Floating", 100, 30, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
			rates := parRates(1, 0)
			rates.Rates = scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual}
			c := &Config{ValuationDate: val, InterestRates: rates, Scenario: 1}
			bond := Bond{ID: "B", Par: 1000, BookValue: 1000, MarketValue: 1000, CouponRate: .05, Frequency: 2, Maturity: val.AddDate(tc.years, 0, 0), Floating: tc.floating, IndexMonths: 6}
			if err := bond.calibrate(val, configCurve(c)); err != nil {
				b.Fatal(err)
			}
			for range tc.count {
				c.Bonds = append(c.Bonds, bond)
			}
			o := Options{ValuationDate: val, Months: 120, MarketValues: true, Strategy: NoTrades{}}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := Project(c, o); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
