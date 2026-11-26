package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Closed form: a 30,000 UL account has 20,000 in its fixed account at 5%
// and 10,000 collateral at 4%. There are no premiums, charges or decrements.
// Under option B the benefit at exit timing tau is the 100,000 face plus
// both accounts grown from the monthiversary to tau. The contract's account
// value at month-end is the same for every exit timing.
func TestAUDIT2ULCollateralDeathBenefitAtExit(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	u := b.UniversalLife
	src := scenarios.RateSource{Rate: 0.05, Scalar: 1}
	u.Crediting = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 12, Stub: src, Issue: src, Renewal: src})
	u.COIScalar = assumptions.Flat(0.0)
	u.PremiumLoad = assumptions.Flat([]float64{})
	u.PolicyFeeMonthly = assumptions.Flat(0.0)
	u.Per1000FaceMonthly = assumptions.Flat([]float64{})
	mp := ulPoint(24, 30000)
	mp.ModalPremium = 0
	mp.Loans.Balance = 10000
	mp.UniversalLife.DBOption = DBIncreasing
	b = withLoans(b, []float64{0}, 0.9, 0.06, ptr(0.04))
	for _, tau := range []float64{0, 0.5, 1} {
		r, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: 1, CashFlowTiming: &tau})
		if err != nil {
			t.Fatal(err)
		}
		want := 100000 + 20000*math.Pow(1.05, tau/12) + 10000*math.Pow(1.04, tau/12)
		if got := r.Flows.DeathBenefit[0]; !near(got, want, 1e-8) {
			t.Errorf("tau %v: death benefit %.12f, want %.12f", tau, got, want)
		}
		end := 20000*math.Pow(1.05, 1.0/12) + 10000*math.Pow(1.04, 1.0/12)
		if got := r.Flows.AccountValue[0] / mp.PolicyCount; !near(got, end, 1e-8) {
			t.Errorf("tau %v: month-end account value %.12f, want %.12f", tau, got, end)
		}
	}
}
