package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/goccy/go-yaml"
)

// Closed-form benchmarks for the post-level term (SPEC_30f): the
// deterioration comparator is the mortality of a life issued at the jump
// age, and the linear shock lapse starts from 0 at a jump ratio of 1.

// The comparator takes the mortality scalar of the jump age's band. On
// pltBasis (select 0.002, 0.004, ultimate 0.01) with scalar 1.0 to issue age
// 44 and 1.5 above, pltPolicy10 (issued at 40, jump at 50, ratio 7.5) has
// s = 0.03 × 6.5 = 0.195, k = s / (1 − s), base q 0.01 and comparator rates
// 0.002 × 1.5 = 0.003 and 0.004 × 1.5 = 0.006 in the first two post-level
// years: q = 0.01 + k × (0.01 − q_sel).
func TestPLTComparatorAtJumpAge(t *testing.T) {
	b := pltBasis(t, 1, 0.9)
	var by struct {
		Scalar assumptions.Varying[float64] `yaml:"scalar"`
	}
	if err := yaml.Unmarshal([]byte("scalar:\n  - {issue_age: [0, 44], value: 1.0}\n  - {value: 1.5}\n"), &by); err != nil {
		t.Fatal(err)
	}
	b.MortalityScalar = by.Scalar
	r, err := Project(pltPolicy10, b, Config{Product: ProductTerm, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	const s = 0.03 * 6.5
	k := s / (1 - s)
	if !near(r.Summary.PLTShockLapse, s, 1e-12) || !near(k, 0.242236, 1e-6) {
		t.Fatalf("shock %v, k %v", r.Summary.PLTShockLapse, k)
	}
	c := r.Flows
	if c.QxAnnual[119] != 0.01 {
		t.Fatalf("level term q %v, want the issue age's scalar 1.0 (0.01)", c.QxAnnual[119])
	}
	for _, w := range []struct {
		m             int
		q, factor, at float64
	}{{120, 0.0116957, 1.169565, 0.003}, {132, 0.0109689, 1.096894, 0.006}} {
		q := 0.01 + k*(0.01-w.at)
		if !near(q, w.q, 1e-7) || !near(c.QxAnnual[w.m], q, 1e-9) || !near(c.Deterioration[w.m], q/0.01, 1e-9) || !near(c.Deterioration[w.m], w.factor, 1e-6) {
			t.Errorf("month %d: q %v deterioration %v, want %v and %v", w.m, c.QxAnnual[w.m], c.Deterioration[w.m], q, q/0.01)
		}
	}
}

// The linear shock lapse is k × (jump ratio − 1), capped: none at a ratio of
// 1, a small one at an ordinary ART step (2.39 → 2.54 per 1,000), the cap at
// a large jump.
func TestPLTLinearShockFromOne(t *testing.T) {
	s := &assumptions.ShockLapse{PerJumpRatio: 0.10, Max: 0.60}
	for _, c := range []struct{ ratio, want float64 }{{1, 0}, {1.063, 0.0063}, {8, 0.60}} {
		if got := s.Rate(c.ratio); !near(got, c.want, 1e-12) {
			t.Errorf("Rate(%v) = %v, want %v", c.ratio, got, c.want)
		}
	}
}
