package assets

import (
	"strings"
	"testing"
)

// A spread fit that fails on an extreme curve rate says which rate, at
// which term, rather than only naming the holding's market_value.
func TestSpreadFitNamesTheCurve(t *testing.T) {
	for _, tc := range []struct {
		name string
		rate float64
		want []string
	}{
		{"extreme rate", 5, []string{"market_value 990000", "500.0000% at 6 months", "500.0000% at"}},
		{"rate below -100%", -3, []string{"market_value 990000", "6-month spot rate at month 0 is -3", "cannot discount"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := Bond{ID: "B", Par: 1e6, BookValue: 980000, MarketValue: 990000, CouponRate: 0.05, Frequency: 2, Maturity: date("2031-01-31")}
			err := b.calibrate(date("2026-01-31"), flatCurve{r: tc.rate})
			if err == nil {
				t.Fatal("calibrated on an extreme curve")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not say %q", err, w)
				}
			}
		})
	}
	// A valid curve still calibrates.
	b := Bond{ID: "B", Par: 1e6, BookValue: 980000, MarketValue: 990000, CouponRate: 0.05, Frequency: 2, Maturity: date("2031-01-31")}
	if err := b.calibrate(date("2026-01-31"), flatCurve{r: 0.05}); err != nil {
		t.Fatal(err)
	}
}
