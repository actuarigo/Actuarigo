package assets

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/internal/numeric"
)

// gridCase is a synthetic run-off: starting assets a1 per unit of scale,
// funded from scale sStar on, and above it terminal assets growing g per
// unit of starting assets; below it the month that fails is failMonth.
func gridCase(sStar, a1, g float64, failMonth, last int, b numeric.Bracket, tol float64) (numeric.RootResult, error) {
	return runOffGrid(runOffGridIn{
		bracket: b, tol: tol, last: last,
		perScale: func() (float64, error) { return a1, nil },
		probe: func(s float64) (runOffProbe, error) {
			if s < sStar {
				return runOffProbe{value: (s - sStar) * a1, month: failMonth}, nil
			}
			return runOffProbe{funded: true, value: (s - sStar) * a1 * g, month: -1}, nil
		},
		fallback: func() (numeric.RootResult, error) { panic("no fallback") },
	})
}

// TestRunOffGrid: the answer is funded, within the tolerance of the
// required starting assets, the same from any bracket (it depends on which
// grid points are funded, not on the path), refined until the terminal
// assets are within the tolerance when the terminal binds, kept with its
// surplus when an earlier month binds, and found in fewer trials as the
// tolerance rises.
func TestRunOffGrid(t *testing.T) {
	const sStar, a1, g, last = 0.6436826981234, 2e8, 3.2, 179
	var trials []int
	for _, tol := range []float64{1, 1000, 1e6} {
		var x float64
		for i, b := range []numeric.Bracket{{Lo: 0, Hi: 2}, {Lo: 0.5, Hi: 1}, {Lo: 0.25, Hi: 17}} {
			r, err := gridCase(sStar, a1, g, last, last, b, tol)
			if err != nil || !r.Settled {
				t.Fatalf("tolerance %v bracket %v: %+v %v", tol, b, r, err)
			}
			if r.X < sStar || (r.X-sStar)*a1 > tol*(1+1e-9) || (r.X-sStar)*a1*g > tol*(1+1e-9) {
				t.Errorf("tolerance %v bracket %v: scale %.15g: starting assets %.6g and terminal %.6g above the required", tol, b, r.X, (r.X-sStar)*a1, (r.X-sStar)*a1*g)
			}
			if i == 0 {
				x = r.X
				trials = append(trials, r.Iterations)
			} else if r.X != x {
				t.Errorf("tolerance %v: bracket %v gives %.17g, [0, 2] gives %.17g", tol, b, r.X, x)
			}
		}
		// An earlier month binds: the grid point above stands, its terminal
		// surplus with it.
		r, err := gridCase(sStar, a1, g, 5, last, numeric.Bracket{Lo: 0, Hi: 2}, tol)
		if err != nil || !r.Settled || r.X < sStar || (r.X-sStar)*a1 > tol*(1+1e-9) {
			t.Errorf("tolerance %v, cash binding: %+v %v", tol, r, err)
		}
		if h := tol / a1; math.Abs(r.X/h-math.Round(r.X/h)) > 1e-6 {
			t.Errorf("tolerance %v, cash binding: %.17g is not on the grid", tol, r.X)
		}
	}
	if !(trials[0] >= trials[1] && trials[1] >= trials[2] && trials[0] > trials[2]) {
		t.Errorf("trials %v do not fall as the tolerance rises", trials)
	}
	t.Logf("trials at 1, 1,000, 1,000,000: %v", trials)
}
