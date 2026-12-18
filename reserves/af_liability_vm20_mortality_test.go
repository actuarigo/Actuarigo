//go:build audit

package reserves

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditAFLiabilityTermNPRMortalitySeparation(t *testing.T) {
	g := make([]float64, 21)
	for y := 1; y < len(g); y++ {
		g[y] = 700
	}
	mp := vm20Point(t, 35, 500000, g)
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, cso17, "0.045", methodVM20NPR, "timing: terminal_interpolated, deferred_premium_asset: false"))
	if err != nil {
		t.Fatal(err)
	}
	tab, err := assumptions.LoadSelectUltimateCSV(cso17)
	if err != nil {
		t.Fatal(err)
	}
	run := func(scalar float64) projection.Result {
		exp := &assumptions.Basis{MortalityTable: assumptions.Flat(tab),
			MortalityScalar: assumptions.Flat(scalar), LapseByPolicyYear: assumptions.Flat([]float64{0.06}), DiscountRate: 0.045}
		e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductTerm, HorizonMonths: 3, ValuationDate: date(t, "2030-12-31")})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(&USStat{basis: b, product: projection.ProductTerm})
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	standard, stressed := run(1), run(2)
	if standard.Summary.OpeningReserve <= 0 || standard.Flows.DeathBenefits[0] >= stressed.Flows.DeathBenefits[0] ||
		standard.Summary.OpeningReserve != stressed.Summary.OpeningReserve {
		t.Fatalf("expected change in experience death benefits only. Opening NPR %v vs %v, death outgo %v vs %v",
			standard.Summary.OpeningReserve, stressed.Summary.OpeningReserve, standard.Flows.DeathBenefits[0], stressed.Flows.DeathBenefits[0])
	}
	t.Logf("Opening NPR %v in both runs, death outgo %v vs %v; the experience scalar is not an NPR adjustment",
		standard.Summary.OpeningReserve, standard.Flows.DeathBenefits[0], stressed.Flows.DeathBenefits[0])
}
