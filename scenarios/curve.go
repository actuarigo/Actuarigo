package scenarios

// Rate conversion: one month's curve as a file quotes it (RateDefinition)
// to annual effective spot rates by term in months. The asset curve
// (assets/curve.go) reads every scenario through it, and the scenario
// generators (scenarios/generate) build their curves on it, so a generated
// curve and the asset curve see the same rates.

import (
	"fmt"
	"math"
	"sort"
)

// Interpolate is a curve's quoted rate at a term in months: linear in the
// term between tenors and flat outside them. quoted[k] is the rate at
// tenors[k].
func Interpolate(tenors []Tenor, quoted []float64, term int) float64 {
	n := len(tenors)
	if term <= tenors[0].Months {
		return quoted[0]
	}
	if term >= tenors[n-1].Months {
		return quoted[n-1]
	}
	k := 1
	for tenors[k].Months < term {
		k++
	}
	lo, hi := tenors[k-1].Months, tenors[k].Months
	w := float64(term-lo) / float64(hi-lo)
	return (1-w)*quoted[k-1] + w*quoted[k]
}

// Compounded is an annual effective rate from a rate at a compounding.
func Compounded(compounding string, r float64) float64 {
	switch compounding {
	case CompoundSemiannual:
		return (1+r/2)*(1+r/2) - 1
	case CompoundContinuous:
		return math.Exp(r) - 1
	}
	return r
}

// SemiannualCoupon is a par yield at a compounding as a semiannual coupon
// rate.
func SemiannualCoupon(compounding string, p float64) float64 {
	switch compounding {
	case CompoundSemiannual:
		return p
	case CompoundContinuous:
		return 2 * (math.Exp(p/2) - 1)
	}
	return 2 * (math.Sqrt(1+p) - 1)
}

// AnnualSpots are one month's annual effective spot rates by term in
// months (index term, from 0), from the curve's quoted rates at tenors in
// def:
//
//	spot, annual:      as given
//	spot, semiannual:  (1 + r/2)² − 1
//	spot, continuous:  e^r − 1
//	par:               the par yield p (linear in the term between tenors,
//	                   flat outside) as a semiannual coupon rate c: annual
//	                   2((1 + p)^(1/2) − 1), semiannual p, continuous
//	                   2(e^(p/2) − 1); bootstrapped every 6 months,
//	                   D_k = (1 − c_k/2 Σ_{i<k} D_i) / (1 + c_k/2),
//	                   spot(6k) = D_k^(−12/(6k)) − 1; linear in the term
//	                   between those, (1 + c/2)² − 1 below 6 months and flat
//	                   after the last tenor
//
// so a par bond with semiannual coupons at a 6-month term is priced at par.
// Spot rates are interpolated in the term as quoted, then converted. The
// slice runs to the longest tenor (for par, rounded up to 6 months); term 0
// is term 1's rate, and a term past the end is the last. A par curve that
// implies a discount factor D_k ≤ 0 (par yields too high at the long end
// for the shorter ones) has no spot rate, and is an error.
func AnnualSpots(tenors []Tenor, quoted []float64, def RateDefinition) ([]float64, error) {
	quote := Interpolate
	if def.stepTenors {
		quote = func(tenors []Tenor, quoted []float64, term int) float64 {
			i := sort.Search(len(tenors), func(i int) bool { return tenors[i].Months > term })
			return quoted[max(0, i-1)]
		}
	}
	last := tenors[len(tenors)-1].Months
	if def.Type != RatePar {
		spots := make([]float64, last+1)
		for t := 1; t <= last; t++ {
			spots[t] = Compounded(def.Compounding, quote(tenors, quoted, t))
		}
		spots[0] = spots[1]
		return spots, nil
	}
	nodes := max((last+5)/6, 1)
	spots := make([]float64, 6*nodes+1)
	node := make([]float64, nodes+1) // spot at 6k months
	sum := 0.0
	for k := 1; k <= nodes; k++ {
		cp := SemiannualCoupon(def.Compounding, quote(tenors, quoted, 6*k))
		d := (1 - cp/2*sum) / (1 + cp/2)
		if !(d > 0) {
			return nil, fmt.Errorf("the par curve implies a discount factor ≤ 0 at month %d; check the curve's long end", 6*k)
		}
		sum += d
		node[k] = math.Pow(d, -12/float64(6*k)) - 1
	}
	for t := 1; t < 6; t++ {
		cp := SemiannualCoupon(def.Compounding, quote(tenors, quoted, t))
		spots[t] = (1+cp/2)*(1+cp/2) - 1
	}
	for k := 1; k <= nodes; k++ {
		spots[6*k] = node[k]
		if k > 1 {
			for t := 6*(k-1) + 1; t < 6*k; t++ {
				w := float64(t-6*(k-1)) / 6
				spots[t] = (1-w)*node[k-1] + w*node[k]
			}
		}
	}
	spots[0] = spots[1]
	return spots, nil
}
