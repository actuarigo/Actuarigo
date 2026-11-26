package numeric

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

func checkFinite(xs []float64) error {
	for i, x := range xs {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return fmt.Errorf("numeric: value %d is %g, not a finite number", i, x)
		}
	}
	return nil
}

// Mean is the arithmetic mean; NaN for an empty slice (there is no mean).
func Mean(xs []float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

// Max is the largest value and the index of its first occurrence (the
// binding scenario); (NaN, -1) for an empty slice. A NaN in xs is never the
// maximum.
func Max(xs []float64) (value float64, index int) {
	value, index = math.NaN(), -1
	for i, x := range xs {
		if math.IsNaN(x) {
			continue
		}
		if index < 0 || x > value {
			value, index = x, i
		}
	}
	return value, index
}

// CTE is the conditional tail expectation at level: the mean of the worst
// (1−level) share of the values, worst meaning largest (the statistic is
// taken over reserves). level is in [0, 1). The share holds k = (1−level)·n
// values; when k is not an integer the boundary value is weighted by the
// fraction, so 7 values at 0.7 (k = 2.1) average the two largest plus 0.1 of
// the third, with the sum divided by 2.1. A k within 1e-9 of an integer is
// taken as that integer, so 10 values at 0.7 are exactly the 3 largest. The
// NAIC CTE70 over 1,000 scenarios is exactly the mean of the 300 largest.
// It errors for an empty slice, a NaN or infinite value, or a bad level.
func CTE(xs []float64, level float64) (float64, error) {
	if len(xs) == 0 {
		return 0, errors.New("numeric: CTE of no values")
	}
	if !(level >= 0 && level < 1) {
		return 0, fmt.Errorf("numeric: CTE level %g is not in [0, 1)", level)
	}
	if err := checkFinite(xs); err != nil {
		return 0, err
	}
	n := len(xs)
	k := (1 - level) * float64(n)
	if r := math.Round(k); math.Abs(k-r) < 1e-9 {
		k = r
	}
	if k <= 0 {
		k = 1e-300 // unreachable for n >= 1, level < 1 except underflow
	}
	s := append([]float64(nil), xs...)
	sort.Sort(sort.Reverse(sort.Float64Slice(s)))
	full := int(math.Floor(k))
	sum := 0.0
	for i := 0; i < full && i < n; i++ {
		sum += s[i]
	}
	if frac := k - float64(full); frac > 0 && full < n {
		sum += frac * s[full]
	}
	return sum / k, nil
}

// TailAverage is the mean of the n largest values. It errors unless
// 1 <= n <= len(xs), or for a NaN or infinite value.
func TailAverage(xs []float64, n int) (float64, error) {
	if n < 1 || n > len(xs) {
		return 0, fmt.Errorf("numeric: TailAverage of the %d largest of %d values", n, len(xs))
	}
	if err := checkFinite(xs); err != nil {
		return 0, err
	}
	s := append([]float64(nil), xs...)
	sort.Sort(sort.Reverse(sort.Float64Slice(s)))
	sum := 0.0
	for _, x := range s[:n] {
		sum += x
	}
	return sum / float64(n), nil
}

// CorrelationAggregate is sqrt(Σi Σj corr_ij · c_i · c_j), the square-root
// aggregation of charges under a correlation matrix. It refuses a matrix that
// is not len(charges) square, not symmetric to 1e-12, with a diagonal other
// than 1 (to 1e-12), or with a non-finite entry, and a sum under the root
// that is negative (an error naming the size and the value), never a silent
// zero. A sum below zero by no more than rounding (1e-12 of Σ|corr·c·c|) is
// zero.
func CorrelationAggregate(charges []float64, corr [][]float64) (float64, error) {
	n := len(charges)
	if n == 0 {
		return 0, errors.New("numeric: correlation aggregate of no charges")
	}
	if len(corr) != n {
		return 0, fmt.Errorf("numeric: correlation matrix has %d rows for %d charges", len(corr), n)
	}
	if err := checkFinite(charges); err != nil {
		return 0, err
	}
	for i, row := range corr {
		if len(row) != n {
			return 0, fmt.Errorf("numeric: correlation matrix is not square: row %d has %d entries, want %d", i, len(row), n)
		}
		if err := checkFinite(row); err != nil {
			return 0, fmt.Errorf("numeric: correlation matrix row %d: %w", i, err)
		}
	}
	for i := range n {
		if math.Abs(corr[i][i]-1) > 1e-12 {
			return 0, fmt.Errorf("numeric: correlation matrix diagonal [%d][%d] is %g, want 1", i, i, corr[i][i])
		}
		for j := i + 1; j < n; j++ {
			if math.Abs(corr[i][j]-corr[j][i]) > 1e-12 {
				return 0, fmt.Errorf("numeric: correlation matrix is not symmetric: [%d][%d] = %g, [%d][%d] = %g", i, j, corr[i][j], j, i, corr[j][i])
			}
		}
	}
	sum, scale := 0.0, 0.0
	for i := range n {
		for j := range n {
			t := corr[i][j] * charges[i] * charges[j]
			sum += t
			scale += math.Abs(t)
		}
	}
	if sum < 0 {
		if -sum > 1e-12*scale {
			return 0, fmt.Errorf("numeric: correlation aggregate of %d charges has %g under the root", n, sum)
		}
		sum = 0
	}
	return math.Sqrt(sum), nil
}

// AllocateByDriver splits total pro rata to drivers. A zero total gives
// zeros; a non-zero total with a driver sum that is zero or negative is
// refused, as is a non-finite input.
func AllocateByDriver(total float64, drivers []float64) ([]float64, error) {
	if math.IsNaN(total) || math.IsInf(total, 0) {
		return nil, fmt.Errorf("numeric: allocation total %g is not a finite number", total)
	}
	if err := checkFinite(drivers); err != nil {
		return nil, err
	}
	sum := 0.0
	for _, d := range drivers {
		sum += d
	}
	out := make([]float64, len(drivers))
	if total == 0 {
		return out, nil
	}
	if !(sum > 0) {
		return nil, fmt.Errorf("numeric: cannot allocate %g by drivers summing to %g", total, sum)
	}
	for i, d := range drivers {
		out[i] = total * d / sum
	}
	return out, nil
}
