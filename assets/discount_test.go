package assets

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

func discountMatches(got, want float64) bool {
	return got == want || !math.IsInf(want, 0) && math.Abs(got-want) <= 1e-12*math.Abs(want)
}

func TestDiscountSeries(t *testing.T) {
	var d discountSeries
	for _, base := range []float64{0, .5, .99, 1, 1.0000001, 1.05, 1.5, 3, math.Inf(1), 1.05} {
		for _, term := range []int{1, 3, 6, 11, 12, 13, 240, 360, 1200} {
			got := d.factor(base, term)
			want := math.Pow(base, -float64(term)/12)
			if !discountMatches(got, want) {
				t.Fatalf("base %g term %d: got %g, want %g", base, term, got, want)
			}
		}
	}
}

// The same payments as a bullet, a principal schedule, an external
// path and an analytics stream. Change the curve row, spread and coupon
// interval with the same maturity, including after the last scenario row.
func TestDiscountPricing(t *testing.T) {
	ref := definedCurve([]int{3, 12}, []float64{.04, .04}, scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual})
	ref.sc.Rates = append(ref.sc.Rates, []float64{-.01, .05}, []float64{.08, .02})
	cv := pricingCurve(ref, false)
	for _, m := range []int{0, 1, 2, 9, 1} {
		for _, spread := range []float64{.01, -.005, -1.04, -2, .01} {
			for _, freq := range []int{2, 4, 2} {
				checkDiscountPricing(t, ref, cv, m, spread, freq)
			}
		}
	}
}

func checkDiscountPricing(t *testing.T, ref, cv Curve, m int, spread float64, freq int) {
	t.Helper()
	step := 12 / freq
	b := Bond{Frequency: freq}
	sch := &schedule{from: m, sched: make([]float64, 12)}
	sch.sched[11] = 1
	p := &Path{Principal: make([]float64, m+12), Interest: make([]float64, m+12)}
	p.Principal[m+11] = 1200
	x := ExternalAsset{flows: p, last: m + 12}
	f := Flows{Spread: spread, CF: make([]float64, 12)}
	want := 0.0
	for k := step; k <= 12; k += step {
		b.couponMonths = append(b.couponMonths, m+k)
		b.periodRates = append(b.periodRates, .06)
		p.Interest[m+k-1] = float64(6 * step)
		f.CF[k-1] = p.cash(m + k - 1)
		base := 1 + ref.Rate(m, k) + spread
		if base <= 0 {
			want = math.Inf(1)
		} else {
			want += f.CF[k-1] / math.Pow(base, float64(k)/12)
		}
	}
	check := func(path string, got float64) {
		t.Helper()
		if !discountMatches(got, want) {
			t.Fatalf("%s month %d spread %g frequency %d: got %g, want %g", path, m, spread, freq, got, want)
		}
	}
	for range 3 {
		check("bond", b.dirtyValue(m, spread, 1200, cv))
	}
	check("scheduled", b.dirtyValueSched(sch, m, spread, 1200, 0, cv))
	check("external", x.dirtyValue(m, spread, cv))
	if !math.IsInf(want, 1) {
		check("analytics", pv(m, cv, func(int) float64 { return 0 }, []Flows{f}))
	}
}

// A regular bond and one with a short final period share a maturity.
// Only the final payment can reuse the same factor.
func TestDiscountIrregularCoupons(t *testing.T) {
	ref := definedCurve([]int{1, 360}, []float64{.02, .08}, scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual})
	cv := pricingCurve(ref, false)
	b := Bond{Frequency: 2, couponMonths: []int{7, 13, 19}, periodRates: []float64{.04, .04, .04}}
	for range 3 {
		b.dirtyValue(1, .01, 1000, cv)
	}
	b.couponMonths = []int{10, 16, 19}
	for _, maturity := range []int{19, 361, 362, 1201} {
		b.couponMonths[2] = maturity
		for range 3 {
			got := b.dirtyValue(1, .01, 1000, cv)
			want := b.dirtyValue(1, .01, 1000, ref)
			if got != want {
				t.Fatalf("maturity %d: got %.17g, want %.17g", maturity, got, want)
			}
		}
	}
}

func TestTrialDiscountStorage(t *testing.T) {
	ref := definedCurve([]int{6, 12}, []float64{.02, .04}, scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual})
	cv := pricingCurve(ref, true).(*monthlyCurve)
	b := Bond{Frequency: 2, couponMonths: []int{7, 13}, periodRates: []float64{.04, .04}}
	want := b.dirtyValue(1, .01, 1000, ref)
	for range 3 {
		if got := b.dirtyValue(1, .01, 1000, cv); got != want {
			t.Fatalf("trial got %.17g, want %.17g", got, want)
		}
	}
	if cv.spots == nil || cv.discounts != nil {
		t.Fatal("trial should reuse spots without allocating a discount table")
	}
}

func TestInvalidDiscountRow(t *testing.T) {
	ref := definedCurve([]int{6, 12}, []float64{-.02, .04}, scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual})
	cv := pricingCurve(ref, false).(*monthlyCurve)
	// The last payment is valid but the six-month base is zero.
	for range 2 {
		if cv.coupons(1, 12, 6, -.98) != nil {
			t.Fatal("invalid grid returned factors")
		}
	}
	// A retry would reload the maturity spot.
	cv.spots[12] = monthlySpot{}
	if cv.coupons(1, 12, 6, -.98) != nil || cv.spots[12].month != 0 {
		t.Fatal("retried invalid grid")
	}
	// A different spread at the same maturity can be priced normally.
	cv.coupons(1, 12, 6, .01)
	if len(cv.coupons(1, 12, 6, .01)) != 2 {
		t.Fatal("invalid grid suppressed a valid spread")
	}
}
