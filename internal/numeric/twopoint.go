package numeric

import "math"

// TwoMomentPoints returns two points in [lo,hi] and the probability of the
// lower point, matching a bounded distribution's mean and variance. It is
// a quadrature rule, not an assertion about the underlying distribution.
func TwoMomentPoints(lo, hi, mean, variance float64) (a, b, weight float64) {
	if variance <= 0 || mean <= lo || mean >= hi {
		return mean, mean, 1
	}
	if !math.IsInf(hi, 1) {
		variance = min(variance, (mean-lo)*(hi-mean))
	}
	sd := math.Sqrt(variance)
	a, b = mean-sd, mean+sd
	if a < lo {
		a = lo
		b = mean + variance/(mean-lo)
	}
	if b > hi {
		b = hi
		a = mean - variance/(hi-mean)
	}
	if b <= a {
		return mean, mean, 1
	}
	return a, b, min(max((b-mean)/(b-a), 0), 1)
}
