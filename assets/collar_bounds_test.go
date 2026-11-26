package assets

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

// The collar's two ends (US3a §1.2, VM-20 7.D.3): about a positive reserve
// R the collar is [(1 − w)R, (1 + w)R], exactly as the width test was;
// about a negative one the ends swap, [(1 + w)R, (1 − w)R], so the test is
// |A − R| ≤ w|R| (98% of a positive reserve, 102% of a negative one at the
// lower end).
func TestCollarBoundsBothSigns(t *testing.T) {
	c := &Collar{Width: 0.02}
	lo, hi := c.bounds(-100)
	if lo != -102 || hi != -98 {
		t.Errorf("bounds about -100: %v, %v; want -102, -98", lo, hi)
	}
	for _, tc := range []struct {
		a, r float64
		in   bool
	}{
		{99, 100, true}, {97.9, 100, false}, {102.1, 100, false},
		{-99, -100, true}, {-101.5, -100, true}, {-97.9, -100, false}, {-102.1, -100, false},
	} {
		if got := c.within(tc.a, tc.r); got != tc.in {
			t.Errorf("within(%v, %v) = %v, want %v", tc.a, tc.r, got, tc.in)
		}
	}
	// The root finder's value about a negative reserve: 0 inside, A less
	// the nearer end outside (hand-computed: below -102 and above -98).
	val := func(a, r float64) float64 {
		lo, hi := c.bounds(r)
		switch {
		case a < lo:
			return a - lo
		case a > hi:
			return a - hi
		}
		return 0
	}
	if v := val(-105, -100); v != -3 {
		t.Errorf("value at A -105 about -100: %v, want -3", v)
	}
	if v := val(-90, -100); math.Abs(v-8) > 1e-12 {
		t.Errorf("value at A -90 about -100: %v, want 8", v)
	}
}

// For a reserve of 0 or more the bounds and the test are the width form's
// to the bit: (1 − w) × R, (1 + w) × R and |A − R| ≤ w × R.
func TestCollarBoundsPositiveUnchanged(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	for range 100000 {
		w := 0.001 + 0.2*rng.Float64()
		r := 1e6 * rng.Float64()
		a := r * (0.9 + 0.2*rng.Float64())
		c := &Collar{Width: w}
		lo, hi := c.bounds(r)
		if lo != (1-w)*r || hi != (1+w)*r {
			t.Fatalf("w %v r %v: bounds %v, %v", w, r, lo, hi)
		}
		if c.within(a, r) != (math.Abs(a-r) <= w*r) {
			t.Fatalf("w %v r %v a %v: within differs from the width test", w, r, a)
		}
	}
}

// The ends given as factors: checked, keyed, and bounding the answer.
func TestCollarLowHigh(t *testing.T) {
	c := &Collar{Low: 0.98, High: 1.03}
	lo, hi := c.bounds(200)
	if lo != 0.98*200 || hi != 1.03*200 {
		t.Errorf("bounds %v, %v", lo, hi)
	}
	lo, hi = c.bounds(-200)
	if lo != 1.03*-200 || hi != 0.98*-200 {
		t.Errorf("negative bounds %v, %v", lo, hi)
	}
	if !c.within(205, 200) || c.within(207, 200) {
		t.Error("within the factors")
	}
	if !strings.Contains(c.Key(), "low 0.98 high 1.03") {
		t.Errorf("key %q", c.Key())
	}
	if (&Collar{Width: 0.02}).Key() != "collar width 0.02 statistic  discount  value book" {
		t.Errorf("width key %q", (&Collar{Width: 0.02}).Key())
	}
	bad := &Collar{Low: 1.02, High: 0.98, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault}
	if err := bad.prepare([]*Config{{}}, []Options{{}}); err == nil || !strings.Contains(err.Error(), "low 1.02 and high 0.98") {
		t.Errorf("swapped factors: %v", err)
	}
}
