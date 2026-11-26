package reserves

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// Grade-off changes experience survival, while conditional valuation
// mortality remains on the separately supplied statutory basis.
func TestSettlementGradeOffLeavesValuationMortality(t *testing.T) {
	basis := payoutBasisFile(t, "{fixed: 0.045}", "{fractional_ages: constant_force}")
	cfg := filepath.Join(filepath.Dir(basis), "reserves.yaml")
	if err := os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: basis.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rb, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	exp, err := assumptions.LoadBasis("../testdata/liability_assumptions_spia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mp := payoutMP(assumptions.Male, 80)
	mp.Annuity.RatedYears = 5
	project := func() projection.Result {
		e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductSPIA, HorizonMonths: 132, ValuationDate: mp.IssueDate})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(rb.ForProduct(projection.ProductSPIA).ForLineAssumptions(exp))
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	full := project()
	exp.MortalityRatedAgeGradeOff = assumptions.FlatRatedAgeGradeOff(&assumptions.RatedAgeGradeOff{StartAge: 80, EndAge: 90})
	graded := project()
	if graded.Summary.OpeningReserve != full.Summary.OpeningReserve {
		t.Fatal("experience grade-off changed opening statutory reserve")
	}
	if graded.Flows.QxAnnual[60] >= full.Flows.QxAnnual[60] {
		t.Fatal("experience mortality did not grade down")
	}
	for _, m := range []int{12, 60, 120} {
		// These are start-of-month survivor counts; the preceding
		// reserve is the same conditional valuation per surviving life.
		a := full.Flows.Reserves[m-1] / full.Flows.InForce[m]
		b := graded.Flows.Reserves[m-1] / graded.Flows.InForce[m]
		rel(t, "conditional statutory reserve", b, a, 1e-12)
	}
}
