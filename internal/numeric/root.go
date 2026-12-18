// Package numeric holds the small numerical routines the solves and the
// aggregations share: a bracketed root finder with an explicit "did not
// settle" result (root.go) and the tail statistics (stats.go). Pure
// functions over float64; standard library only; no engine types, no
// goroutines. A tolerance is a numerical choice, so the package declares
// none: each caller names its own constants beside the call.
package numeric

import (
	"errors"
	"fmt"
	"math"
)

// Bracket is an interval [Lo, Hi] a root is sought in.
type Bracket struct{ Lo, Hi float64 }

// Tolerance says when FindRoot stops. There are no defaults.
//
//   - AbsF: stop when |f(x)| <= AbsF. When AbsF > 0 this is the only way to
//     settle: a bracket that narrows to AbsX without |f| <= AbsF (a step
//     function) ends "did not settle".
//   - AbsX: stop when the bracket is no wider than AbsX. With AbsF = 0 that
//     settles the solve; with AbsF > 0 it ends the search (settled only if
//     |f| <= AbsF at the end).
//   - MaxIter: the most evaluations of f after the two ends (must be > 0).
//
// At least one of AbsX and AbsF must be positive.
type Tolerance struct {
	AbsX, AbsF float64
	MaxIter    int
	// FromAbove accepts only nonnegative values. When adjacent scales
	// straddle a jump through zero, it accepts the nonnegative endpoint.
	FromAbove bool
}

// RootResult is what FindRoot found. When Settled is false, X is the best
// point seen (the smaller |f|) and Reason says why in a sentence.
type RootResult struct {
	X          float64
	Iterations int
	Settled    bool
	Reason     string
}

func wrapF(x float64, err error) error {
	return fmt.Errorf("numeric: f(%g): %w", x, err)
}

// FindRoot finds x in b with f(x) = 0: Illinois-modified regula falsi on a
// sign-changing bracket. It takes a bisection step instead of the secant
// step whenever the secant point leaves the open bracket, or the bracket has
// not halved over the last two steps, so it always converges like a
// bisection at worst. An error from f stops the solve and is returned
// wrapped (a projection that fails inside a solve is the projection's error,
// not a "did not settle"); a NaN or infinite f, or no sign change, is a
// result with Settled false and a Reason, not an error.
func FindRoot(f func(float64) (float64, error), b Bracket, tol Tolerance) (RootResult, error) {
	if tol.MaxIter <= 0 || !(tol.AbsX > 0 || tol.AbsF > 0) || tol.AbsX < 0 || tol.AbsF < 0 {
		return RootResult{}, errors.New("numeric: tolerance needs MaxIter > 0 and AbsX or AbsF > 0")
	}
	a, c := b.Lo, b.Hi
	if math.IsNaN(a) || math.IsNaN(c) || math.IsInf(a, 0) || math.IsInf(c, 0) {
		return RootResult{Reason: fmt.Sprintf("the bracket [%g, %g] is not finite", a, c)}, nil
	}
	if a > c {
		a, c = c, a
	}
	eval := func(x float64) (float64, string, error) {
		v, err := f(x)
		if err != nil {
			return 0, "", wrapF(x, err)
		}
		if math.IsNaN(v) {
			return 0, fmt.Sprintf("f returned NaN at %g", x), nil
		}
		if math.IsInf(v, 0) {
			return 0, fmt.Sprintf("f returned %g at %g", v, x), nil
		}
		return v, "", nil
	}
	fa, why, err := eval(a)
	if err != nil || why != "" {
		return RootResult{X: a, Reason: why}, err
	}
	fc, why, err := eval(c)
	if err != nil || why != "" {
		return RootResult{X: c, Reason: why}, err
	}
	best := func() float64 {
		if math.Abs(fa) <= math.Abs(fc) {
			return a
		}
		return c
	}
	if fa == 0 {
		return RootResult{X: a, Settled: true}, nil
	}
	if fc == 0 {
		return RootResult{X: c, Settled: true}, nil
	}
	if (fa < 0) == (fc < 0) {
		return RootResult{X: best(), Reason: fmt.Sprintf("f has the same sign at both ends of [%g, %g]: no root in the bracket", a, c)}, nil
	}
	// Invariant: f(a) and f(c) have opposite signs, a < c.
	side := 0 // which end the last secant step replaced: -1 a, +1 c
	w0, w1 := c-a, c-a
	for it := 1; it <= tol.MaxIter; it++ {
		width := c - a
		var x float64
		useBisect := width <= 0 || (it > 2 && width > w0/2)
		// A near-zero value on the forbidden side may mean the objective
		// jumps at the boundary. Avoid tiny secant steps along that side.
		if tol.FromAbove && min(fa, fc) >= -tol.AbsF && it > 2 && width > w1/2 {
			useBisect = true
		}
		if !useBisect {
			x = c - fc*(c-a)/(fc-fa)
			if !(x > a && x < c) {
				useBisect = true
			}
		}
		bisected := useBisect
		if useBisect {
			x = a + (c-a)/2
			if !(x > a && x < c) { // adjacent floats: nothing between
				if tol.FromAbove {
					if fa >= 0 {
						return RootResult{X: a, Iterations: it - 1, Settled: true}, nil
					}
					return RootResult{X: c, Iterations: it - 1, Settled: true}, nil
				}
				x = best()
				return finish(f, x, it-1, tol, fa, fc, a, c), nil
			}
		}
		fx, why, err := eval(x)
		if err != nil || why != "" {
			return RootResult{X: x, Iterations: it, Reason: why}, err
		}
		w0, w1 = w1, width
		if fx == 0 || (tol.AbsF > 0 && math.Abs(fx) <= tol.AbsF && (!tol.FromAbove || fx >= 0)) {
			return RootResult{X: x, Iterations: it, Settled: true}, nil
		}
		if (fx < 0) == (fa < 0) { // root in [x, c]
			a, fa = x, fx
			if side == -1 && !bisected {
				fc /= 2 // Illinois: the same end kept twice
			}
			side = -1
		} else { // root in [a, x]
			c, fc = x, fx
			if side == 1 && !bisected {
				fa /= 2
			}
			side = 1
		}
		if bisected {
			side = 0
		}
		if c-a <= tol.AbsX {
			return finish(f, best2(a, c, fa, fc), it, tol, fa, fc, a, c), nil
		}
	}
	return RootResult{X: best(), Iterations: tol.MaxIter, Reason: fmt.Sprintf("did not settle in %d iterations; last bracket [%g, %g]", tol.MaxIter, a, c)}, nil
}

func best2(a, c, fa, fc float64) float64 {
	if math.Abs(fa) <= math.Abs(fc) {
		return a
	}
	return c
}

// finish ends a search whose bracket is as narrow as AbsX allows. The
// Illinois halving distorts the stored f values, so f is evaluated once
// more at the point returned when AbsF is in force.
func finish(f func(float64) (float64, error), x float64, it int, tol Tolerance, fa, fc, a, c float64) RootResult {
	if tol.AbsF == 0 {
		return RootResult{X: x, Iterations: it, Settled: true}
	}
	if v, err := f(x); err == nil && !math.IsNaN(v) && math.Abs(v) <= tol.AbsF && (!tol.FromAbove || v >= 0) {
		return RootResult{X: x, Iterations: it, Settled: true}
	}
	return RootResult{X: x, Iterations: it, Reason: fmt.Sprintf("did not settle: the bracket narrowed to [%g, %g] but |f| stayed above %g (a jump, not a root)", a, c, tol.AbsF)}
}

// Bisect finds x in [lo, hi] with f(x) = target for f decreasing, by plain
// bisection: at most steps halvings, stopping when the bracket is narrower
// than width, and returning the final bracket's midpoint. It fails (ok
// false) when the bracket holds no solution, or f is NaN at either end or at
// any midpoint. It is the loop assets/bond.go calibration has always used,
// kept as it was so calibrated numbers do not move.
func Bisect(f func(float64) float64, target, lo, hi float64, steps int, width float64) (float64, bool) {
	flo, fhi := f(lo), f(hi)
	if math.IsNaN(flo) || math.IsNaN(fhi) || math.IsNaN(target) || flo < target || fhi > target {
		return 0, false
	}
	for range steps {
		mid := (lo + hi) / 2
		fm := f(mid)
		if math.IsNaN(fm) {
			return 0, false
		}
		if fm > target {
			lo = mid
		} else {
			hi = mid
		}
		if hi-lo < width {
			break
		}
	}
	return (lo + hi) / 2, true
}

// ExpandBracket widens start geometrically about its center until f changes
// sign (or is zero) at the ends, for a caller that only knows a starting
// guess. The width is multiplied by grow (> 1) each time, up to max times; a
// zero-width start grows from max(|center|, 1). It errors when f errors, f
// is not finite at an end, or no sign change appears.
func ExpandBracket(f func(float64) (float64, error), start Bracket, grow float64, max int) (Bracket, error) {
	if !(grow > 1) || max <= 0 || math.IsInf(grow, 0) {
		return Bracket{}, errors.New("numeric: ExpandBracket needs grow > 1 and max > 0")
	}
	lo, hi := start.Lo, start.Hi
	if lo > hi {
		lo, hi = hi, lo
	}
	if math.IsNaN(lo) || math.IsInf(lo, 0) || math.IsNaN(hi) || math.IsInf(hi, 0) {
		return Bracket{}, fmt.Errorf("numeric: the starting bracket [%g, %g] is not finite", lo, hi)
	}
	ends := func(lo, hi float64) (bool, error) {
		fl, err := f(lo)
		if err != nil {
			return false, wrapF(lo, err)
		}
		fh, err := f(hi)
		if err != nil {
			return false, wrapF(hi, err)
		}
		for _, p := range [2][2]float64{{lo, fl}, {hi, fh}} {
			if math.IsNaN(p[1]) || math.IsInf(p[1], 0) {
				return false, fmt.Errorf("numeric: f returned %g at %g while widening the bracket", p[1], p[0])
			}
		}
		return fl == 0 || fh == 0 || (fl < 0) != (fh < 0), nil
	}
	if ok, err := ends(lo, hi); err != nil || ok {
		return Bracket{lo, hi}, err
	}
	center := lo + (hi-lo)/2
	w := hi - lo
	if w <= 0 {
		w = math.Max(math.Abs(center), 1)
	}
	for range max {
		w *= grow
		lo, hi = center-w/2, center+w/2
		if math.IsInf(lo, 0) || math.IsInf(hi, 0) {
			break
		}
		if ok, err := ends(lo, hi); err != nil || ok {
			return Bracket{lo, hi}, err
		}
	}
	return Bracket{}, fmt.Errorf("numeric: no sign change found widening [%g, %g] %d times by %g", start.Lo, start.Hi, max, grow)
}

// FirstBracket finds the leftmost sign change of f on [lo, hi], for a
// caller whose f is piecewise linear (or near enough) and may cross zero
// more than once, so that ExpandBracket's ends need not straddle the root
// wanted. It splits [lo, hi] into pieces equal parts and takes them in
// order from lo; a part on which f is not linear (f at its midpoint off the
// chord by more than lin × max(1, |f| at its ends)) is halved, left half
// first, until it is no wider than minWidth. The first part, linear or that
// narrow, whose ends change sign (or where f is zero) is returned, for
// FindRoot. It errors when f errors or is not finite, or no sign change is
// found.
func FirstBracket(f func(float64) (float64, error), lo, hi float64, pieces int, minWidth, lin float64) (Bracket, error) {
	if !(hi > lo) || pieces <= 0 || !(minWidth > 0) || !(lin >= 0) || math.IsInf(lo, 0) || math.IsInf(hi, 0) {
		return Bracket{}, errors.New("numeric: FirstBracket needs lo < hi, both finite, pieces > 0, minWidth > 0 and lin >= 0")
	}
	eval := func(x float64) (float64, error) {
		y, err := f(x)
		if err != nil {
			return 0, wrapF(x, err)
		}
		if math.IsNaN(y) || math.IsInf(y, 0) {
			return 0, fmt.Errorf("numeric: f returned %g at %g while scanning for a sign change", y, x)
		}
		return y, nil
	}
	var search func(a, fa, b, fb float64) (Bracket, bool, error)
	search = func(a, fa, b, fb float64) (Bracket, bool, error) {
		if fa == 0 {
			return Bracket{a, a}, true, nil
		}
		m := a + (b-a)/2
		if b-a > minWidth && m > a && m < b {
			fm, err := eval(m)
			if err != nil {
				return Bracket{}, false, err
			}
			chord := fa + (fb-fa)/2
			if math.Abs(fm-chord) > lin*math.Max(1, math.Max(math.Abs(fa), math.Abs(fb))) {
				if br, ok, err := search(a, fa, m, fm); err != nil || ok {
					return br, ok, err
				}
				return search(m, fm, b, fb)
			}
		}
		if fb == 0 || (fa < 0) != (fb < 0) {
			return Bracket{a, b}, true, nil
		}
		return Bracket{}, false, nil
	}
	a := lo
	fa, err := eval(a)
	if err != nil {
		return Bracket{}, err
	}
	for k := 1; k <= pieces; k++ {
		b := lo + (hi-lo)*float64(k)/float64(pieces)
		fb, err := eval(b)
		if err != nil {
			return Bracket{}, err
		}
		br, ok, err := search(a, fa, b, fb)
		if err != nil || ok {
			return br, err
		}
		a, fa = b, fb
	}
	return Bracket{}, fmt.Errorf("numeric: no sign change of f on [%g, %g]", lo, hi)
}
