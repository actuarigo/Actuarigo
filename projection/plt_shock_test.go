package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The shock lapse arises from premium increases only (a jump ratio above
// 1), its table is read from an implicit point at ratio 1 with no shock,
// and the gross_annual jump ratio compares the premiums as paid.

// A jump ratio of 1 or below is no shock, and in the cohort method adds no
// reverters: ART rates falling after the first jump.
func TestShockOnlyOnIncreases(t *testing.T) {
	b := pltBasis(t, 1, 0.9)
	rates := make([]float64, 40) // ages 40-79: 15 per 1,000 at 50, then falling
	for i := range rates {
		rates[i] = math.Max(1, 25-float64(i))
	}
	b.PostLevelTerm.ARTPer1000 = assumptions.Flat(assumptions.ARTScale{StartAge: 40, Rates: rates})
	b.PostLevelTerm.JumpLapse = assumptions.EveryJump
	b.PostLevelTerm.Method = assumptions.CohortDeterioration
	c := projectTerm(t, pltPolicy10, b, 240).Flows
	if !near(c.JumpRatio[119], 7.5, 1e-12) || c.ShockLapses[119] <= 0 {
		t.Fatalf("first jump: ratio %v shock %v", c.JumpRatio[119], c.ShockLapses[119])
	}
	for py := 11; py < 20; py++ {
		m := py*12 - 1
		if r := c.JumpRatio[m]; !(r > 0 && r < 1) || c.ShockLapses[m] != 0 {
			t.Fatalf("policy year %d: ratio %v shock %v, want a fall and no shock", py, r, c.ShockLapses[m])
		}
	}
	// The cohort's multiples are the first jump's alone.
	first := pltBasis(t, 1, 0.9)
	first.PostLevelTerm.ARTPer1000 = b.PostLevelTerm.ARTPer1000
	first.PostLevelTerm.Method = assumptions.CohortDeterioration
	f := projectTerm(t, pltPolicy10, first, 240).Flows
	for m := 120; m < 240; m++ {
		if c.Deterioration[m] != f.Deterioration[m] {
			t.Fatalf("month %d: deterioration %v, want the first jump's %v", m, c.Deterioration[m], f.Deterioration[m])
		}
	}

	// A first ART premium below the level premium: no shock, no deterioration.
	low := pltPolicy10
	low.ModalPremium = 2000 // the first ART premium is 1,500: a ratio of 0.75
	r := projectTerm(t, low, pltBasis(t, 1, 0.9), 240)
	if !near(r.Summary.PLTJumpRatio, 0.75, 1e-12) || r.Summary.PLTShockLapse != 0 || r.Flows.ShockLapses[119] != 0 || r.Flows.Deterioration[120] != 1 {
		t.Fatalf("falling first jump: ratio %v shock %v deterioration %v", r.Summary.PLTJumpRatio, r.Summary.PLTShockLapse, r.Flows.Deterioration[120])
	}
	if s := (&assumptions.ShockLapse{PerJumpRatio: 0.2, Max: 0.9}).Rate(1); s != 0 {
		t.Errorf("linear form at ratio 1: %v, want 0", s)
	}
}

// The shock lapse table from an implicit point at ratio 1: a 13% first
// point at 1.5 gives 0.13 × (1.08 − 1) ÷ 0.5 = 2.08% at an ordinary 1.08
// step, not 13%.
func TestShockTableAnchoredAtOne(t *testing.T) {
	tbl := assumptions.JumpTable{{Ratio: 1.5, Rate: 0.13}, {Ratio: 2.5, Rate: 0.3}}
	ex := &assumptions.ShockLapse{Table: tbl, Mode: assumptions.EveryJump}
	for _, c := range []struct{ ratio, want float64 }{{0.9, 0}, {1, 0}, {1.08, 0.0208}, {1.25, 0.065}, {1.5, 0.13}, {2, 0.215}, {9, 0.3}} {
		if got := ex.At(c.ratio, false, 0.05); !near(got, c.want, 1e-15) {
			t.Errorf("excess at %v: %v, want %v", c.ratio, got, c.want)
		}
	}
	// total_year: the implicit point is the base lapse w, so the total at
	// 1.08 is 0.05 + (0.13 − 0.05) × 0.16 = 0.0628 and the shock on top of
	// w is 1 − (1 − 0.0628) ÷ 0.95.
	tot := &assumptions.ShockLapse{Table: tbl, Mode: assumptions.EveryJump, Basis: assumptions.ShockTotalYear}
	if got := tot.At(1.08, false, 0.05); !near(got, 1-(1-0.0628)/0.95, 1e-15) {
		t.Errorf("total_year at 1.08: %v", got)
	}
	if got := tot.At(1.5, true, 0.05); !near(got, 1-0.87/0.95, 1e-15) {
		t.Errorf("total_year at 1.5: %v", got)
	}
	// A first point at or below 1 is used as given.
	given := &assumptions.ShockLapse{Table: assumptions.JumpTable{{Ratio: 0.8, Rate: 0.1}, {Ratio: 1.8, Rate: 0.3}}}
	if got := given.At(1.3, true, 0.05); !near(got, 0.2, 1e-15) {
		t.Errorf("table from 0.8 at 1.3: %v, want 0.2", got)
	}

	// In the projection: every_jump, cohort, on the select table (0.002,
	// 0.004, then 0.01). The first jump (7.5) shocks 0.13 (flat above the
	// table); the jump into age 51, 16 ÷ 15, shocks
	// s2 = 0.13 × (1/15) ÷ 0.5 = 0.017333 (13% before the anchor). By hand,
	// the reverters relative to the persisters: r1 = 0.13 ÷ 0.87 at the
	// jump; over post-level year 1, q_p = 0.01 + r1 × 0.008 and
	// r1 ← r1 × 0.998 ÷ (1 − q_p); at its end the shock keeps 1 − s2, so
	// r1 ← r1 ÷ (1 − s2) and r2 = s2 ÷ (1 − s2); in year 2,
	// q_p = 0.01 + r1 × (0.01 − 0.004) + r2 × (0.01 − 0.002).
	b := pltBasis(t, 1, 0.9)
	b.PostLevelTerm.ShockLapsePerJumpRatio, b.PostLevelTerm.ShockLapseMax = assumptions.Varying[float64]{}, assumptions.Varying[float64]{}
	b.PostLevelTerm.ShockLapseByJumpRatio = assumptions.Flat(assumptions.JumpTable{{Ratio: 1.5, Rate: 0.13}})
	b.PostLevelTerm.JumpLapse = assumptions.EveryJump
	b.PostLevelTerm.Method = assumptions.CohortDeterioration
	c := projectTerm(t, pltPolicy10, b, 240).Flows
	s2 := 0.13 * (16.0/15 - 1) / 0.5
	left := c.InForce[131] - c.Deaths[131] - (c.Lapses[131] - c.ShockLapses[131])
	if !near(c.ShockLapses[131], s2*left, 1e-9) {
		t.Fatalf("shock at 16/15: %v, want %v of %v", c.ShockLapses[131], s2, left)
	}
	r1 := 0.13 / 0.87
	qp1 := 0.01 + r1*0.008
	r1 = r1 * 0.998 / (1 - qp1) / (1 - s2)
	r2 := s2 / (1 - s2)
	qp2 := 0.01 + r1*0.006 + r2*0.008
	if !near(c.Deterioration[120], qp1/0.01, 1e-12) || !near(c.Deterioration[132], qp2/0.01, 1e-12) {
		t.Fatalf("multiples %v and %v, want %v and %v by hand", c.Deterioration[120], c.Deterioration[132], qp1/0.01, qp2/0.01)
	}
}

// gross_annual compares the premiums as paid: the monthly ART payment
// (after the factor 0.0875, with the fee) × 12 against the level 12.75 × 12.
func TestGrossAnnualJumpOnPremiumsPaid(t *testing.T) {
	monthly := artPolicy
	monthly.PremiumMode, monthly.ModalPremium = Monthly, 12.75
	m := projectTerm(t, monthly, artBasis(t, 65, assumptions.GrossAnnual, assumptions.ModalFactors{Monthly: 0.0875}), 180)
	if p := premiumPerPolicy(&m.Flows, 120); !near(p, 66.85, 1e-9) {
		t.Fatalf("ART payment %v, want 66.85", p)
	}
	if !near(m.Summary.PLTJumpRatio, 66.85*12/(12.75*12), 1e-12) {
		t.Errorf("gross jump %v, want %v (66.85 × 12 ÷ 153), not 764 ÷ 153", m.Summary.PLTJumpRatio, 66.85/12.75)
	}
	// Later jumps: the factor cancels.
	if j := m.Flows.JumpRatio[131]; !near(j, 815.0/764, 1e-12) {
		t.Errorf("gross year-12 jump %v, want %v", j, 815.0/764)
	}
	// The annual mode with a factor of 1 is unchanged: 764 ÷ 140.
	a := projectTerm(t, artPolicy, artBasis(t, 65, assumptions.GrossAnnual, assumptions.ModalFactors{Annual: 1}), 180)
	if !near(a.Summary.PLTJumpRatio, 764.0/140, 1e-12) {
		t.Errorf("annual gross jump %v, want 764 ÷ 140", a.Summary.PLTJumpRatio)
	}
}
