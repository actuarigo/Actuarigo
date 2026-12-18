//go:build audit

package assets

import "testing"

// Seeds the sale loop with a positive residual like the original arm64
// partial-sale residual, to exercise the stop rule on any architecture.
func TestAuditShortfallIgnoresPositiveRoundingResidual(t *testing.T) {
	h := Holding{Bond: &Bond{couponMonths: []int{60}}, Par: 100000, BookValue: 100000, MarketValue: 100000}
	for _, rule := range []string{ShortfallSellShortest, ShortfallSellLongest, ShortfallSellLossesFirst, ShortfallSellGainsFirst} {
		c := shortfallSales{s: &State{Holdings: []Holding{h}}, full: []float64{100000}, short: 1.18e-11,
			rest: func(int) float64 { return 1 }, sold: make(map[int]bool)}
		c.cover(rule, []int{0})
		if len(c.out) != 0 {
			t.Errorf("%s: positive rounding residual yielded an extra sale: %+v", rule, c.out)
		}
	}
}
