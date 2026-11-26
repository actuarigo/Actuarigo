package assets

import "math"

// RunOffTerminal certifies only an observed terminal residual of a settled
// run-off solve. Callers must establish that the actual target was RunOff.
// It returns the last liability cash-flow month, its raw dirty asset value,
// and the tolerance the solve settled to (SolveResult.Tolerance; half a cent,
// runOffTolerance, when the result carries none, PF3). It neither changes
// that value nor proves that assets are zero after that month or beyond the
// observed projection.
func RunOffTerminal(out SolveResult) (month int, value, tolerance float64, ok bool) {
	r := out.Result
	if !out.Settled || r == nil {
		return
	}
	tol := runOffTol(out.Tolerance)
	n := len(r.LiabilityCashFlow)
	if n == 0 || len(r.Par) != n || len(r.Cash) != n || len(r.MarketValue) != n || len(r.AccruedInterest) != n {
		return
	}
	for i, cf := range r.LiabilityCashFlow {
		for _, v := range [...]float64{cf, r.Par[i], r.Cash[i], r.MarketValue[i], r.AccruedInterest[i]} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return
			}
		}
	}
	last := lastFlow(r.LiabilityCashFlow)
	if last < 0 {
		return
	}
	least, _, err := runOffLeast(r, r.LiabilityCashFlow)
	if err != nil || least < -tol {
		return
	}
	raw := r.MarketValue[last] + r.AccruedInterest[last] + r.Cash[last]
	if math.IsNaN(raw) || math.IsInf(raw, 0) || math.Abs(raw) > tol {
		return
	}
	return last + 1, raw, tol, true
}
