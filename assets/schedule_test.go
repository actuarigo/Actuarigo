package assets

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The coupon schedule built by appending and reversing is the one built by
// prepending, for every frequency and many maturities; a maturity more than
// MaxBondTermYears out is an error.
func TestCouponScheduleAndLongBonds(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	for _, freq := range []int{1, 2, 4, 12} {
		for days := 1; days < 40*366; days += 37 {
			b := &Bond{ID: "B", Par: 1000, BookValue: 1000, MarketValue: 1000, CouponRate: 0.05, Frequency: freq, Maturity: val.AddDate(0, 0, days)}
			b.calibrate(val, zeroCurve{})
			var want []int
			for k := 0; ; k++ {
				d := addMonths(b.Maturity, -k*b.step())
				if !d.After(val) {
					break
				}
				want = append([]int{monthOf(val, d)}, want...)
			}
			if !slices.Equal(b.couponMonths, want) {
				t.Fatalf("frequency %d, maturity %s: schedule %v, want %v", freq, b.Maturity.Format(yamlx.DateLayout), b.couponMonths, want)
			}
		}
	}
	b := &Bond{ID: "B", Par: 1000, BookValue: 1000, MarketValue: 1000, CouponRate: 0.05, Frequency: 12, Maturity: val.AddDate(101, 0, 0)}
	began := time.Now()
	err := b.calibrate(val, zeroCurve{})
	if err == nil || !strings.Contains(err.Error(), "maturity_date = 2127-01-31 is over the limit of 2126-01-31") {
		t.Errorf("a 101-year bond: error %v", err)
	}
	if d := time.Since(began); d > 100*time.Millisecond {
		t.Errorf("%s to refuse a 101-year bond", d)
	}
}
