package projection

import (
	"math"
	"testing"
)

// An aggregate's PV of its net cash flow at a discount (PVNetAt, on its
// MonthFlows) is the sum of its policies' PVNet at the same discount, the
// lapse at the horizon included, for every product: the one list of
// columns and timings PVNet values serves a policy and an aggregate.
func TestPVNetAtSumsPVNet(t *testing.T) {
	const months = 60
	for _, ln := range nbLines {
		t.Run(ln.name, func(t *testing.T) {
			b, mps := nbLoad(t, ln.basis, ln.layout, ln.data, ln.product)
			b.LapseAtHorizon = true
			e := nbEngine(t, b, ln.product, nbValuation, months)
			agg := NewAggregate(months)
			want := 0.0
			var disc *CashFlows
			for _, mp := range mps {
				r, err := e.Project(mp)
				if err != nil {
					t.Fatal(err)
				}
				f := &r.Flows
				for m := range months {
					want += f.PVNet(m)
				}
				agg.AddPolicy(f, r.Summary)
				if disc == nil {
					disc = f
				}
			}
			if !agg.Timed || agg.MixedTiming || agg.Timing != disc.Timing {
				t.Fatalf("aggregate timing %+v (timed %v, mixed %v), the policies' %+v", agg.Timing, agg.Timed, agg.MixedTiming, disc.Timing)
			}
			// Every policy of the line has the same discount columns.
			got, err := agg.PVNetAt(func(m int, tau float64) float64 { return disc.discountAt(tau)[m] })
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
				t.Errorf("PVNetAt %.10f, the policies' PVNet %.10f", got, want)
			}
		})
	}
}

// Policies paid at different timings make an aggregate no one Timing
// values: PVNetAt says so, and a merge carries it.
func TestMixedTiming(t *testing.T) {
	a, b := NewAggregate(1), NewAggregate(1)
	a.addTiming(uniformTiming(0.5), false)
	b.addTiming(uniformTiming(1), false)
	a.Merge(b)
	if !a.MixedTiming {
		t.Fatal("a merge of two timings is not mixed")
	}
	if _, err := a.PVNetAt(func(int, float64) float64 { return 1 }); err == nil {
		t.Fatal("PVNetAt valued a mixed aggregate")
	}
	c := NewAggregate(1)
	c.Merge(a)
	if !c.MixedTiming {
		t.Fatal("a merge of a mixed aggregate is not mixed")
	}
}
