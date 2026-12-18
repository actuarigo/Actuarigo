package numeric

import (
	"errors"
	"math"
	"testing"
)

func TestFirstBracketFindsLeftmostCrossing(t *testing.T) {
	// Rises through zero at 1 and falls back through it at 2; the ends of
	// [0, 10] are both negative, so no widening of [0, 10] brackets a root.
	f := func(x float64) (float64, error) { return 1 - math.Abs(x-1.5)*2, nil }
	b, err := FirstBracket(f, 0, 10, 4, 1e-12, 1e-12)
	if err != nil {
		t.Fatal(err)
	}
	r, err := FindRoot(f, b, Tolerance{AbsX: 1e-12, MaxIter: 200})
	if err != nil || !r.Settled || math.Abs(r.X-1) > 1e-9 {
		t.Fatalf("root %v (%+v, %v), want 1", r.X, r, err)
	}
}

func TestFirstBracketNoCrossing(t *testing.T) {
	f := func(x float64) (float64, error) { return -1 - x*x, nil }
	if _, err := FirstBracket(f, 0, 10, 8, 1e-9, 1e-9); err == nil {
		t.Fatal("no sign change, want an error")
	}
	boom := errors.New("boom")
	if _, err := FirstBracket(func(float64) (float64, error) { return 0, boom }, 0, 1, 2, 1e-9, 1e-9); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want f's", err)
	}
	if _, err := FirstBracket(f, 1, 0, 2, 1e-9, 1e-9); err == nil {
		t.Fatal("lo > hi, want an error")
	}
}
