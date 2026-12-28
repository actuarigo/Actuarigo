package compile

import (
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// One covered month in each of the first two years. Both count toward
// the total even though only year one is kept in the monthly path.
// There are no expected deaths from which to infer the share.
func TestIFRS17DatedCoinsuranceUnits(t *testing.T) {
	const n = 14
	a := projection.NewAggregate(n)
	a.DBInForce = &projection.DeathBenefitInForceAggregate{DeathBenefitInForce: make([]float64, n)}
	ta := projection.NewTreatyAggregate("coins", reinsurance.Coinsurance, n)
	a.ByTreaty = []*projection.TreatyAggregate{ta}
	cover := &projection.TreatyCoverage{DeathBenefit: make([]float64, n), AccountValue: make([]float64, n), Policies: make([]float64, n)}
	ta.DatedCoverage = cover
	for m := range n {
		a.InForce[m], a.DBInForce.DeathBenefitInForce[m] = 2, 2000
		if m == 11 || m == 12 {
			cover.Policies[m], cover.DeathBenefit[m], cover.AccountValue[m] = 1, 1000, 500
			ta.Premiums[m], ta.AnnuityPayments[m] = 10, 20
		}
	}
	d := func(m int, tau float64) float64 { return 1 - float64(m)/16 }
	for basis, units := range map[string]float64{"death_benefit": 1000, "policies": 1, "premium": 10, "annuity_payment": 20, "account_value": 500} {
		v, err := IFRS17HeldFCF(a, d, IFRS17Basis{CoverageUnits: basis}, noNonPerformance, ta.Name)
		if err != nil {
			t.Fatal(err)
		}
		y1, y2 := units*d(11, 0), units*d(12, 0)
		if v.CoverageUnits != y1+y2 || v.CUBands[0] != y1 || v.CUBands[1] != y2 {
			t.Errorf("%s: total %v, bands %v, want %v + %v", basis, v.CoverageUnits, v.CUBands, y1, y2)
		}
		if path := v.Paths[IFRS17CoverageUnitsFuture]; path[10] != 0 || path[11] != units {
			t.Errorf("%s: path %v, want only month 11 to have %v units", basis, path, units)
		}
	}
}
