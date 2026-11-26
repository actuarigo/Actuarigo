package assumptions

import "testing"

func TestPolicyYearVectors(t *testing.T) {
	r := RepeatingVector{0.1, 0.2}
	e := EndingVector{0.1, 0.2}
	for _, c := range []struct {
		year     int
		rep, end float64
		emptyOr  float64
	}{
		{0, 0.1, 0, 7}, {1, 0.1, 0.1, 7}, {2, 0.2, 0.2, 7}, {3, 0.2, 0, 7}, {50, 0.2, 0, 7},
	} {
		if got := r.At(c.year); got != c.rep {
			t.Errorf("RepeatingVector.At(%d) = %v, want %v", c.year, got, c.rep)
		}
		if got := r.AtOr(c.year, 7); got != c.rep {
			t.Errorf("RepeatingVector.AtOr(%d) = %v, want %v", c.year, got, c.rep)
		}
		if got := e.At(c.year); got != c.end {
			t.Errorf("EndingVector.At(%d) = %v, want %v", c.year, got, c.end)
		}
		if got := (RepeatingVector{}).AtOr(c.year, 7); got != c.emptyOr {
			t.Errorf("empty AtOr = %v", got)
		}
		if (RepeatingVector{}).At(c.year) != 0 || (EndingVector{}).At(c.year) != 0 {
			t.Errorf("an empty vector is not 0 at %d", c.year)
		}
	}
}
