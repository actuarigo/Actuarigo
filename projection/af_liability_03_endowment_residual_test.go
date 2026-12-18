//go:build audit

package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"math"
	"testing"
)

func TestAudit03EndowmentResidualSurvivalLoan(t *testing.T) {
	run := func(repay bool) Result {
		b := basisWith(flatTable(t, 0))
		b.LapseByPolicyYear = assumptions.Flat([]float64{0})
		b.Endowment = endowmentBlock(1, []assumptions.SurvivalBenefit{{PolicyYear: 1, PctOfFace: .5}}, false, false)
		b.Riders = []*assumptions.Rider{ciRider(t, "1", true, false)}
		b = withLoans(b, []float64{0}, .9, 0, nil)
		b.PolicyLoans.RepayFromSurvival = repay
		e, err := NewEngine(b, Config{Product: ProductEndowment, HorizonMonths: 2})
		if err != nil {
			t.Fatal(err)
		}
		if err = e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{1}}}); err != nil {
			t.Fatal(err)
		}
		mp := ModelPoint{ID: "residual-loan", IssueAge: 40, Face: 1000, PolicyCount: 1, DurationMonths: 11, PremiumMode: Annual, PayYears: 2, ModalPremium: 100, Traditional: TraditionalTerms{CoverageYears: 2}}
		mp.Loans.Balance = 800
		r, err := e.Project(attach(mp, "CI", ptr(.5), nil))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	on, off := run(true), run(false)
	for _, r := range []Result{on, off} {
		checkLoanRollForward(t, r.Flows.Loans)
	}
	c, l := &on.Flows, on.Flows.Loans
	t.Logf("repay=true: CI claim=%.9f survival=%.9f netting=%.9f loanEOM=%.9f residualNext=%.9f", c.Riders.CIClaims[0], c.Endowment.SurvivalBenefits[0], l.Netting[0], l.BalanceEOM[0], c.Riders.ResidualInForce[1])
	t.Logf("repay=false: netting=%.9f loanEOM=%.9f", off.Flows.Loans.Netting[0], off.Flows.Loans.BalanceEOM[0])
	if math.Abs(l.Netting[0]-750) > 1e-9 || math.Abs(l.BalanceEOM[0]-50) > 1e-9 {
		t.Errorf("residual survival benefit should repay 250 from residual loan 300: want netting 750 and EOM loan 50")
	}
}
