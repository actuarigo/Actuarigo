package assets

import (
	"math"
	"strings"
	"testing"
)

// OT1a, P1 (VM-20 7.D.3): with UpperAtLeast given the collar's upper end is
// the largest of its own, that amount and 0; the lower end is unchanged.
// Hand values about R = 100 and R = −100 with the 98% / 102% collar.
func TestCollarUpperAtLeastBounds(t *testing.T) {
	p := func(x float64) *float64 { return &x }
	for _, tc := range []struct {
		r      float64
		upper  *float64
		lo, hi float64
	}{
		{100, nil, 98, 102},
		{100, p(150), 98, 150},  // the amount above 102% of R
		{100, p(50), 98, 102},   // the amount below it: 102% of R
		{100, p(-50), 98, 102},  // a negative amount
		{-100, nil, -102, -98},  // about a negative R the ends swap
		{-100, p(-50), -102, 0}, // the largest of −98, −50 and 0
		{-100, p(30), -102, 30},
		{0, p(-5), 0, 0},
	} {
		for _, c := range []*Collar{{Low: 0.98, High: 1.02, UpperAtLeast: tc.upper}, {Width: 0.02, UpperAtLeast: tc.upper}} {
			lo, hi := c.bounds(tc.r)
			if math.Abs(lo-tc.lo) > 1e-12 || math.Abs(hi-tc.hi) > 1e-12 {
				t.Errorf("r %v upper %v: bounds %v, %v; want %v, %v", tc.r, tc.upper, lo, hi, tc.lo, tc.hi)
			}
			for _, a := range []float64{tc.lo - 1, tc.lo, (tc.lo + tc.hi) / 2, tc.hi, tc.hi + 1} {
				if got, want := c.within(a, tc.r), a >= lo && a <= hi; got != want {
					t.Errorf("r %v upper %v: within(%v) = %v, want %v", tc.r, tc.upper, a, got, want)
				}
			}
		}
	}
	nan := math.NaN()
	c := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault, UpperAtLeast: &nan}
	if err := c.prepare([]*Config{{}}, []Options{{}}); err == nil || !strings.Contains(err.Error(), "not a finite number") {
		t.Errorf("a NaN amount: %v", err)
	}
}

// OT1a test 4: the bond of 1,000 at month 12, cash at 0%, a flat 0% curve
// and block a's flows of TestCollarAcrossTwoBlocks: V(t) = A − d(t) with
// the greatest d 100, so R = 100 whatever A. The search starts from the
// portfolio as held, A = 1,000.
//
//   - No amount: the collar is [98, 102], and the answer is inside it.
//   - The amount 1,500, above 102% of R: the collar is [98, 1,500], the
//     portfolio as held is inside it, and the solve ends on its first
//     projection with A = 1,000 and R = 100.
//   - The amount 400: the collar is [98, 400]; the answer is inside it and
//     the reserve is still 100.
//   - The amount 50, below 102% of R: the collar and the answer are the
//     blank's, to the last digit, with as many projections.
func TestCollarUpperAtLeast(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\ncash: {rate: 0, borrowing_rate: 0}\n")
	zero, err := CurveDiscount(flatSnapshotCurve("zero", 0), 12)
	if err != nil {
		t.Fatal(err)
	}
	liab := flowAt(12, map[int]float64{2: -100, 3: 10, 5: 90})
	solve := func(upper *float64) SetResult {
		col := &Collar{Low: 0.98, High: 1.02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero, UpperAtLeast: upper}
		res, err := SolveSet([]*Config{c}, setOpts(c, liab), col)
		if err != nil || !res.Settled {
			t.Fatalf("upper %v: %v %s", upper, err, res.Reason)
		}
		if math.Abs(res.Reserve-100) > 1e-9 {
			t.Errorf("upper %v: reserve %v, want 100", upper, res.Reserve)
		}
		return res
	}
	blank := solve(nil)
	if a := blank.StartValue; a < 98-1e-9 || a > 102+1e-9 {
		t.Errorf("blank: starting assets %v not within [98, 102]", a)
	}
	above := 1500.0
	held := solve(&above)
	if math.Abs(held.StartValue-1000) > 1e-9 || held.Iterations >= blank.Iterations {
		t.Errorf("amount 1500: starting assets %v after %d projections (blank %d); want the portfolio as held, 1000, on the first", held.StartValue, held.Iterations, blank.Iterations)
	}
	mid := 400.0
	if a := solve(&mid).StartValue; a < 98-1e-9 || a > 400+1e-9 || a <= 102 {
		t.Errorf("amount 400: starting assets %v; want within [98, 400] and above the blank collar's 102", a)
	}
	below := 50.0
	same := solve(&below)
	if same.StartValue != blank.StartValue || same.Reserve != blank.Reserve || same.Scale != blank.Scale || same.Iterations != blank.Iterations {
		t.Errorf("amount 50: A %v R %v scale %v after %d; the blank's are %v, %v, %v after %d", same.StartValue, same.Reserve, same.Scale, same.Iterations, blank.StartValue, blank.Reserve, blank.Scale, blank.Iterations)
	}
}
