package compile

import (
	"math"
	"math/rand/v2"
	"testing"
)

// TestPathMeanExact: the mean over n identical paths is the one path's
// value exactly, bit for bit, for every value and n (a sum of x ÷ n is not:
// at n = 3 about a fifth of values move by one unit in the last place);
// one path gives x + 0 (so −0 reads 0, as a sum starting from 0 did); a
// path's amounts, paths and recoveries average the same way, and distinct
// paths give their mean.
func TestPathMeanExact(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	sumMoved := 0
	for i := range 2000 {
		x := (rng.Float64() - 0.3) * math.Pow(10, float64(rng.IntN(12)))
		for _, n := range []int{1, 2, 3, 5, 7, 9, 16} {
			if got := pathMean(n, func(int) float64 { return x }); math.Float64bits(got) != math.Float64bits(x) {
				t.Fatalf("value %d: the mean of %d paths of %v is %v", i, n, x, got)
			}
		}
		sum := 0.0
		for range 3 {
			sum += x / 3
		}
		if sum != x {
			sumMoved++
		}
	}
	if sumMoved == 0 {
		t.Errorf("a sum of x ÷ 3 gave x every time: the case shows nothing")
	}
	if got := pathMean(1, func(int) float64 { return math.Copysign(0, -1) }); math.Signbit(got) {
		t.Errorf("one path of −0: %v, want 0", got)
	}
	if got := pathMean(4, func(k int) float64 { return []float64{1, 2, 3, 6}[k] }); got != 3 {
		t.Errorf("the mean of 1, 2, 3 and 6 is %v, want 3", got)
	}
	// Whole values: identical paths give the one path's values; a path
	// with a shorter monthly path or no recovery reads 0 there.
	one := IFRS17Values{Premiums: 1234.5678901, Claims: 0.1 + 0.2, Expenses: 1e7 / 3, Loans: -2.0 / 3,
		CUBands:   [7]float64{1.0 / 7, 2.0 / 7},
		Paths:     map[string][]float64{IFRS17Claims: {0.1, 0.7, 1.0 / 3}},
		Recovered: map[string]map[string]float64{"term": {"coins": 10.0 / 3}},
		HasHedge:  true,
	}
	for _, n := range []int{1, 3, 9} {
		xs := make([]IFRS17Values, n)
		for k := range xs {
			xs[k] = one
		}
		got := meanValues(xs)
		if got.Premiums != one.Premiums || got.Claims != one.Claims || got.Expenses != one.Expenses || got.Loans != one.Loans ||
			got.CUBands != one.CUBands || got.Recovered["term"]["coins"] != one.Recovered["term"]["coins"] || !got.HasHedge {
			t.Errorf("%d identical paths: %+v, want %+v", n, got, one)
		}
		for i, x := range one.Paths[IFRS17Claims] {
			if got.Paths[IFRS17Claims][i] != x {
				t.Errorf("%d identical paths: month %d of the claims path %v, want %v", n, i, got.Paths[IFRS17Claims][i], x)
			}
		}
	}
	other := IFRS17Values{Premiums: 2, Paths: map[string][]float64{IFRS17Claims: {1}}}
	got := meanValues([]IFRS17Values{{Premiums: 4, Paths: map[string][]float64{IFRS17Claims: {3, 4}}, Recovered: map[string]map[string]float64{"term": {"coins": 6}}}, other})
	if got.Premiums != 3 || got.Paths[IFRS17Claims][0] != 2 || got.Paths[IFRS17Claims][1] != 2 || got.Recovered["term"]["coins"] != 3 {
		t.Errorf("two distinct paths: %+v, want premiums 3, claims path [2 2], recovered 3", got)
	}
}
