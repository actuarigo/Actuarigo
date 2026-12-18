package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// A valid zero-earning snapshot may allocate all its pre-carve-out balance
// to any one strategy. Full collateral must leave exactly zero in every
// strategy immediately after setup, before deductions can hide residuals.
func TestRepair09CollateralSetupZeroEarnings(t *testing.T) {
	e, err := NewEngine(ulTestBasis(t, 0, 0), Config{Product: ProductUL, HorizonMonths: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, collateral := range []float64{950, 953.1100527930889, 953.1100527930905, math.Nextafter(953.1100527930889, math.Inf(1)), 1000.0000000000001} {
		for _, first := range []string{"index", "fixed"} {
			mp := ulPoint(12, collateral)
			mp.Loans.Balance = collateral * .999
			mp.Loans.Collateral = &collateral
			values := map[string]float64{"index": 0, "fixed": 0}
			values[first] = collateral
			avb := AccountValueBasis{Accounts: []Account{{Name: "index", Kind: IndexedAccount}, {Name: "fixed", Kind: FixedAccount}}}
			terms := &assumptions.PolicyLoanTerms{Type: assumptions.LoanStandard, LoanBasis: assumptions.LoanBasisAccountValue, ChargedRate: scenarios.RateSource{Rate: .03, Scalar: 1}, Credited: []float64{.04}}
			if err := e.setAVLoans(&mp, terms, &avb, CashValueBasis{}, values, 0); err != nil {
				t.Fatal(err)
			}
			if values["index"] != 0 || values["fixed"] != 0 {
				t.Errorf("collateral %.17g in %s leaves earnings %.17g / %.17g", collateral, first, values["index"], values["fixed"])
			}
			if values[loanCollateral] != collateral {
				t.Errorf("collateral changed: %.17g want %.17g", values[loanCollateral], collateral)
			}
		}
	}
}
