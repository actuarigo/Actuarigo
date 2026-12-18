package numeric

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func pure(g func(float64) float64) func(float64) (float64, error) {
	return func(x float64) (float64, error) { return g(x), nil }
}

func TestFindRootSqrt2(t *testing.T) {
	r, err := FindRoot(pure(func(x float64) float64 { return x*x - 2 }), Bracket{1, 2}, Tolerance{AbsX: 1e-14, AbsF: 1e-13, MaxIter: 60})
	if err != nil || !r.Settled || math.Abs(r.X-math.Sqrt2) > 1e-12 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestFindRootDecreasingLinear(t *testing.T) {
	r, err := FindRoot(pure(func(x float64) float64 { return 3 - 2*x }), Bracket{0, 10}, Tolerance{AbsX: 1e-12, MaxIter: 60})
	if err != nil || !r.Settled || math.Abs(r.X-1.5) > 1e-12 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestFindRootStepDoesNotSettle(t *testing.T) {
	step := pure(func(x float64) float64 {
		if x < 1.3 {
			return -1
		}
		return 1
	})
	r, err := FindRoot(step, Bracket{0, 2}, Tolerance{AbsX: 1e-9, AbsF: 1e-9, MaxIter: 100})
	if err != nil || r.Settled || !strings.Contains(r.Reason, "[") {
		t.Fatalf("%+v %v", r, err)
	}
	r, _ = FindRoot(step, Bracket{0, 2}, Tolerance{AbsF: 1e-9, MaxIter: 5})
	if r.Settled || !strings.Contains(r.Reason, "did not settle in 5 iterations; last bracket [") {
		t.Fatalf("%+v", r)
	}
}

func TestFindRootNoSignChange(t *testing.T) {
	r, err := FindRoot(pure(func(x float64) float64 { return x*x + 1 }), Bracket{0.5, 2}, Tolerance{AbsX: 1e-9, MaxIter: 10})
	if err != nil || r.Settled || !strings.Contains(r.Reason, "same sign at both ends of [0.5, 2]: no root in the bracket") {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestFindRootEndRoot(t *testing.T) {
	r, _ := FindRoot(pure(func(x float64) float64 { return x - 1 }), Bracket{1, 2}, Tolerance{AbsX: 1e-9, MaxIter: 10})
	if !r.Settled || r.X != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestFindRootNaN(t *testing.T) {
	g := pure(func(x float64) float64 {
		if x > 1.1 && x < 1.9 {
			return math.NaN()
		}
		return x - 1.5
	})
	r, err := FindRoot(g, Bracket{1, 2}, Tolerance{AbsX: 1e-9, MaxIter: 20})
	if err != nil || r.Settled || !strings.Contains(r.Reason, "NaN at 1.5") {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestFindRootFError(t *testing.T) {
	boom := errors.New("boom")
	n := 0
	g := func(x float64) (float64, error) {
		if n++; n > 3 {
			return 0, boom
		}
		return x*x - 2, nil
	}
	_, err := FindRoot(g, Bracket{1, 2}, Tolerance{AbsX: 1e-12, MaxIter: 50})
	if !errors.Is(err, boom) {
		t.Fatalf("%v", err)
	}
}

func TestFindRootHardFunctions(t *testing.T) {
	for name, tc := range map[string]struct {
		f    func(float64) float64
		b    Bracket
		root float64
	}{
		"cubic-flat": {func(x float64) float64 { return math.Pow(x-0.3, 3) }, Bracket{-5, 7}, 0.3},
		"exp":        {func(x float64) float64 { return math.Exp(10*x) - 5 }, Bracket{-3, 3}, math.Log(5) / 10},
		"reversed":   {func(x float64) float64 { return 2 - x }, Bracket{9, 0}, 2},
	} {
		r, err := FindRoot(pure(tc.f), tc.b, Tolerance{AbsX: 1e-12, MaxIter: 200})
		if err != nil || !r.Settled || math.Abs(r.X-tc.root) > 1e-6 {
			t.Errorf("%s: %+v %v", name, r, err)
		}
	}
}

func TestFindRootBadTolerance(t *testing.T) {
	if _, err := FindRoot(pure(func(x float64) float64 { return x }), Bracket{-1, 1}, Tolerance{}); err == nil {
		t.Fatal("zero tolerance accepted")
	}
}

func TestExpandBracket(t *testing.T) {
	f := pure(func(x float64) float64 { return x - 7.3 })
	b, err := ExpandBracket(f, Bracket{1, 1}, 2, 20)
	if err != nil || !(b.Lo < 7.3 && b.Hi > 7.3) {
		t.Fatalf("%+v %v", b, err)
	}
	if _, err := ExpandBracket(f, Bracket{1, 1}, 2, 2); err == nil {
		t.Fatal("expected failure with too few widenings")
	}
	if _, err := ExpandBracket(f, Bracket{1, 1}, 1, 5); err == nil {
		t.Fatal("grow 1 accepted")
	}
	if _, err := ExpandBracket(pure(func(x float64) float64 { return 1 }), Bracket{0, 1}, 2, 5); err == nil {
		t.Fatal("no root found but no error")
	}
	if _, err := ExpandBracket(pure(func(x float64) float64 { return math.NaN() }), Bracket{0, 1}, 2, 5); err == nil {
		t.Fatal("NaN accepted")
	}
	r, err := FindRoot(f, b, Tolerance{AbsX: 1e-12, MaxIter: 100})
	if err != nil || math.Abs(r.X-7.3) > 1e-9 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestBisect(t *testing.T) {
	x, ok := Bisect(func(x float64) float64 { return 1 - x }, 0.5, 0, 1, 200, 1e-15)
	if !ok || math.Abs(x-0.5) > 1e-12 {
		t.Fatalf("%v %v", x, ok)
	}
	if _, ok := Bisect(func(x float64) float64 { return 1 - x }, 5, 0, 1, 200, 1e-15); ok {
		t.Fatal("no solution reported solved")
	}
}

func TestRootFromAbove(t *testing.T) {
	// The lower side is already inside the residual tolerance, but never
	// feasible. At the boundary, the positive residual jumps above it.
	const boundary = 0.9
	f := pure(func(x float64) float64 {
		if x < boundary {
			return -0.001
		}
		return 5
	})
	r, err := FindRoot(f, Bracket{0, 2}, Tolerance{AbsF: 0.01, MaxIter: 128, FromAbove: true})
	if err != nil || !r.Settled || r.X != boundary {
		t.Fatalf("want the first feasible scale %.17g, got %+v (%v)", boundary, r, err)
	}
}
