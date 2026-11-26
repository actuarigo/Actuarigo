package numeric

import (
	"math"
	"testing"
)

func TestTwoMomentPoints(t *testing.T) {
	for _, c := range []struct{ lo, hi, mean, variance float64 }{{0, 10, 2, 3}, {0, 10, 8, 3}, {0, 10, 5, 0}, {0, 1, .1, .08}, {0, math.Inf(1), 1, 100}} {
		a, b, w := TwoMomentPoints(c.lo, c.hi, c.mean, c.variance)
		if a < c.lo || b > c.hi || a > b || w < 0 || w > 1 {
			t.Fatalf("out of support: %v %v %v", a, b, w)
		}
		mean := w*a + (1-w)*b
		variance := w*(a-c.mean)*(a-c.mean) + (1-w)*(b-c.mean)*(b-c.mean)
		if math.Abs(mean-c.mean) > 1e-12 || math.Abs(variance-c.variance) > 1e-10 {
			t.Fatalf("moments %v/%v, want %v/%v", mean, variance, c.mean, c.variance)
		}
	}
}
