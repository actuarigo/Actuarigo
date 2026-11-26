package numeric

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-12*math.Max(1, math.Abs(b)) }

func TestCTE(t *testing.T) {
	xs := make([]float64, 1000)
	for i := range xs {
		xs[i] = float64(1000 - i) // unsorted: descending
	}
	if got, err := CTE(xs, 0.7); err != nil || !near(got, 850.5) {
		t.Fatalf("CTE70 of 1..1000 = %v %v", got, err)
	}
	ten := []float64{5, 1, 9, 3, 7, 2, 10, 4, 8, 6}
	if got, err := CTE(ten, 0.7); err != nil || !near(got, 9) { // (10+9+8)/3
		t.Fatalf("CTE70 of 10 = %v %v", got, err)
	}
	seven := []float64{1, 2, 3, 4, 5, 6, 7}
	want := (7 + 6 + 0.1*5) / 2.1
	if got, err := CTE(seven, 0.7); err != nil || !near(got, want) {
		t.Fatalf("CTE70 of 7 = %v want %v (%v)", got, want, err)
	}
	if got, _ := CTE(seven, 0); !near(got, 4) {
		t.Fatalf("CTE0 = %v", got)
	}
	for _, bad := range []struct {
		xs []float64
		l  float64
	}{{nil, 0.7}, {seven, 1}, {seven, -0.1}, {[]float64{1, math.NaN()}, 0.5}, {[]float64{1, math.Inf(1)}, 0.5}} {
		if _, err := CTE(bad.xs, bad.l); err == nil {
			t.Errorf("CTE(%v, %v) accepted", bad.xs, bad.l)
		}
	}
	if xs[0] != 1000 {
		t.Fatal("CTE reordered its input")
	}
}

func TestTailMeanMax(t *testing.T) {
	xs := []float64{3, 9, 1, 9, 5}
	if got, err := TailAverage(xs, 2); err != nil || got != 9 {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := TailAverage(xs, 6); err == nil {
		t.Fatal("n > len accepted")
	}
	if Mean(xs) != 27.0/5 || !math.IsNaN(Mean(nil)) {
		t.Fatal("mean")
	}
	if v, i := Max(xs); v != 9 || i != 1 {
		t.Fatalf("max %v %d", v, i)
	}
	if _, i := Max(nil); i != -1 {
		t.Fatal("max of none")
	}
}

func TestCorrelationAggregate(t *testing.T) {
	c := []float64{3, 4}
	for rho, want := range map[float64]float64{0: 5, 1: 7, -1: 1} {
		got, err := CorrelationAggregate(c, [][]float64{{1, rho}, {rho, 1}})
		if err != nil || !near(got, want) {
			t.Errorf("rho %v: %v %v", rho, got, err)
		}
	}
	if got, err := CorrelationAggregate([]float64{3, 3}, [][]float64{{1, -1}, {-1, 1}}); err != nil || got != 0 {
		t.Errorf("exact cancel: %v %v", got, err)
	}
	for name, m := range map[string][][]float64{
		"non-symmetric": {{1, 0.2}, {0.3, 1}},
		"diagonal":      {{0.9, 0}, {0, 1}},
		"not square":    {{1, 0}, {0}},
		"wrong size":    {{1}},
		"nan":           {{1, math.NaN()}, {math.NaN(), 1}},
	} {
		if _, err := CorrelationAggregate(c, m); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	// charges 1,-3 at rho 1: (1-3)^2 = 4 fine; make the sum negative: rho 2 is not a correlation but the sum check must fire.
	if _, err := CorrelationAggregate([]float64{1, 1}, [][]float64{{1, -3}, {-3, 1}}); err == nil {
		t.Error("negative sum under the root accepted")
	}
}

func TestAllocateByDriver(t *testing.T) {
	got, err := AllocateByDriver(100, []float64{1, 3})
	if err != nil || got[0] != 25 || got[1] != 75 {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := AllocateByDriver(100, []float64{0, 0}); err == nil {
		t.Fatal("zero driver sum accepted")
	}
	if _, err := AllocateByDriver(100, []float64{-1, -2}); err == nil {
		t.Fatal("negative driver sum accepted")
	}
	if got, err := AllocateByDriver(0, []float64{0, 0}); err != nil || got[0] != 0 {
		t.Fatalf("%v %v", got, err)
	}
}
