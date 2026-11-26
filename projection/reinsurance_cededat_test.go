package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// CededAt, the illustration the GUI's Check a policy shows, is what a
// projection cedes: for treaty sets of every shape (an excess pool, a
// retention cap, a coinsurance band, a base coinsurance with a retained
// pool, a quota share with an excess layer, coinsurance with a retained
// YRT quota share, under either retention basis) and faces either side of
// every edge, each treaty's amount equals month 1 of a projection of a
// level term policy of that face (a YRT treaty's ceded NAR, a coinsurance
// treaty's share of the face), and the kept amount is the face less them.
func TestCededAtIsTheProjection(t *testing.T) {
	type set struct {
		name string
		ts   *reinsurance.Treaties
	}
	var sets []set
	for _, f := range []string{"reinsurance_layers_pool.yaml", "reinsurance_layers_cap.yaml", "reinsurance_layers_band.yaml", "reinsurance_layers_base_pool.yaml"} {
		ts, err := reinsurance.Load("../testdata/" + f)
		if err != nil {
			t.Fatal(err)
		}
		sets = append(sets, set{f, ts})
	}
	for _, basis := range []reinsurance.RetentionBasis{reinsurance.RetentionProportional, reinsurance.RetentionConstant} {
		low := yrt(t, "low", 5e5, reinsurance.NARDeathBenefit, 0)
		limit := 1.5e6
		low.LayerLimit, low.QuotaShare, low.QuotaShareSet = &limit, assumptions.Flat(0.6), true
		high := yrt(t, "high", 1.5e6, reinsurance.NARDeathBenefit, 0)
		high.QuotaShare, high.QuotaShareSet = assumptions.Flat(0.5), true
		for _, y := range []*reinsurance.Treaty{low, high} {
			y.RetentionBasis, y.RetentionBasisSet = basis, true
		}
		sets = append(sets, set{"layers " + string(basis), &reinsurance.Treaties{Treaties: []*reinsurance.Treaty{namedQuotaYRT(t, "quota", 0.3), low, high}}})
		xs := retainedYRT(yrt(t, "xs", 4e5, reinsurance.NARDeathBenefit, 0))
		xs.RetentionBasis, xs.RetentionBasisSet = basis, true
		sets = append(sets, set{"coinsurance and retained excess " + string(basis), &reinsurance.Treaties{Treaties: []*reinsurance.Treaty{coinsurance("coins", 0.4), xs}}})
	}
	sets = append(sets, set{"coinsurance and retained quota share", &reinsurance.Treaties{Treaties: []*reinsurance.Treaty{coinsurance("coins", 0.25), retainedYRT(namedQuotaYRT(t, "q", 0.5))}}})
	for _, s := range sets {
		for _, face := range []float64{2e5, 4e5, 5e5, 6e5, 8e5, 1e6, 1.2e6, 1.5e6, 2e6, 5e6, 1e7, 1.5e7} {
			e, err := NewEngine(wlBasis(t), Config{Product: ProductTerm, HorizonMonths: 12})
			if err != nil {
				t.Fatal(err)
			}
			e.SetReserveBasis(testReserves{})
			if err := e.SetTreaties(s.ts); err != nil {
				t.Fatalf("%s: %v", s.name, err)
			}
			r := project(t, e, termLayerPoint(face))
			cf := &r.Flows
			n := cf.InForce[0]
			ceded, kept := CededAt(s.ts, ProductTerm, face)
			left := face
			for k, tr := range s.ts.Treaties {
				want := cf.Ceded[k].Share[0] * face
				if tr.Form == reinsurance.YRT {
					want = cf.Ceded[k].NAR[0] / n
				}
				if !near(ceded[k], want, 1e-9*max(1, want)) {
					t.Errorf("%s at %v: %s cedes %v, the projection %v", s.name, face, tr.Name, ceded[k], want)
				}
				left -= want
			}
			if !near(kept, left, 1e-6) {
				t.Errorf("%s at %v: kept %v, the projection %v", s.name, face, kept, left)
			}
		}
	}
}
