package scenarios

// Curve arithmetic shared by the scenario generators and the curve builder:
// a curve as discount factors by month, the forward curve implied at a
// month, and a curve of discount factors quoted back in a curve file's own
// terms (spot or par, at its compounding).

import "math"

// Discounts are the discount factors D(m), m = 0 to through months, from
// annual effective spots by month term (AnnualSpots): D(m) = (1 + s(m))^(−m/12),
// and beyond the last spot at the last one-month forward (flat forward).
// The slice is at least as long as the spots.
func Discounts(spots []float64, through int) []float64 {
	last := len(spots) - 1
	d := make([]float64, max(through, last)+1)
	d[0] = 1
	for m := 1; m <= last; m++ {
		d[m] = math.Pow(1+spots[m], -float64(m)/12)
	}
	if last >= 1 {
		step := d[last] / d[last-1] // one month's discount at the last forward
		for m := last + 1; m < len(d); m++ {
			d[m] = d[m-1] * step
		}
	}
	return d
}

// ForwardCurve is the curve at month t implied by the discount factors D:
// the discount factor for m months from t, D(t+m)/D(t).
func ForwardCurve(d []float64, t int) func(m int) float64 {
	return func(m int) float64 { return d[t+m] / d[t] }
}

// Quote is the rate a curve file quotes for term months, from discount
// factors at terms from the curve's start (disc(0) = 1), in the starting
// curve's definition:
//
//	spot:  the annual effective spot (disc(τ))^(−12/τ) − 1, at the compounding:
//	       semiannual 2((1 + s)^(1/2) − 1), continuous ln(1 + s)
//	par:   for τ under 6 months, the semiannual coupon c with
//	       (1 + c/2)² − 1 = the spot (the conversion's rule below 6 months);
//	       for τ a multiple of 6 months, c = 2(1 − D(τ)) / Σ_{i=1}^{τ/6} D(6i);
//	       between multiples, linear in the term between the two; then at the
//	       compounding: annual (1 + c/2)² − 1, semiannual c, continuous 2 ln(1 + c/2)
//
// so a par curve converted (AnnualSpots) and quoted back gives the
// same rates at tenors under 6 months and at multiples of 6 months.
func Quote(def RateDefinition, term int, disc func(int) float64) float64 {
	spot := func(t int) float64 { return math.Pow(disc(t), -12/float64(t)) - 1 }
	if def.Type != RatePar {
		s := spot(term)
		switch def.Compounding {
		case CompoundSemiannual:
			return 2 * (math.Sqrt(1+s) - 1)
		case CompoundContinuous:
			return math.Log1p(s)
		}
		return s
	}
	coupon := func(t int) float64 { // t a multiple of 6
		sum := 0.0
		for i := 6; i <= t; i += 6 {
			sum += disc(i)
		}
		return 2 * (1 - disc(t)) / sum
	}
	var c float64
	switch {
	case term < 6:
		c = 2 * (math.Sqrt(1+spot(term)) - 1)
	case term%6 == 0:
		c = coupon(term)
	default:
		lo := term / 6 * 6
		w := float64(term-lo) / 6
		c = (1-w)*coupon(lo) + w*coupon(lo+6)
	}
	switch def.Compounding {
	case CompoundSemiannual:
		return c
	case CompoundContinuous:
		return 2 * math.Log1p(c/2)
	}
	return (1+c/2)*(1+c/2) - 1
}

// RollForward is the curve at month `months` implied today: the forward
// curve D(months+m)/D(months) read back as annual effective spots by term m,
// index 0 to len(spots)−1 (index 0 repeats term 1). Beyond the last spot the
// curve holds its last one-month forward (Discounts). The AoC's expected
// rung reads it.
func RollForward(spots []float64, months int) []float64 {
	n := len(spots) - 1
	d := Discounts(spots, n+months)
	f := ForwardCurve(d, months)
	out := make([]float64, n+1)
	for m := 1; m <= n; m++ {
		out[m] = math.Pow(f(m), -12/float64(m)) - 1
	}
	out[0] = out[1]
	return out
}
