//go:build audit

package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"math"
	"testing"
)

func auditOpenISWLLoanBasis(t *testing.T) *assumptions.Basis {
	b := iswlTestBasis(t, 0, 0, 0)
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	b.ISWL.AccumulationRate = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 12, Floor: 0})
	b.ISWL.GuaranteedRate = assumptions.Flat(0.0)
	b.ISWL.COIScalar = assumptions.Flat(0.0)
	b.ISWL.PolicyFeeMonthly = assumptions.Flat(0.0)
	b.ISWL.PctOfFundAnnual = assumptions.Flat(0.0)
	b.ISWL.PremiumLoad = assumptions.Flat([]float64{0})
	b.ISWL.SurrenderChargePer1000 = assumptions.Flat[*assumptions.SurrenderChargeTable](nil)
	b.ISWL.HasSurrenderPer1000 = false
	r := &assumptions.AgeRates{Name: "constant-half", StartAge: 0, Rates: make([]float64, 121)}
	for i := range r.Rates {
		r.Rates[i] = .5
	}
	b.ISWL.PUAPurchaseRate = assumptions.Flat(r)
	b.ISWL.PUACashValueRate = assumptions.Flat(r)
	return b
}

// This reproduces the archived AF-09 probe on the current audit tag.
func TestAuditOpenISWLParticipatingLoanRoll(t *testing.T) {
	b := participating(withLoans(auditOpenISWLLoanBasis(t), []float64{0}, .9, .5, ptr(0.0)))
	mp := iswlPoint(12, 100)
	mp.IssueDate = date(2025, 2, 1)
	mp.PolicyCount, mp.ModalPremium, mp.Face = 1, 0, 1000
	mp.ISWL.IncreasedFace = 1000
	mp.Loans.Balance = 90
	e, err := NewEngine(b, Config{Product: ProductISWL, HorizonMonths: 24, ValuationDate: date(2026, 1, 31)})
	if err != nil {
		t.Fatal(err)
	}
	roll, err := e.ForRoll(12)
	if err != nil {
		t.Fatal(err)
	}
	base, err := roll.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("base month13 inforce=%.9f loanBOM=%.9f fundBOM=%.9f cashValue=%.9f", base.Flows.InForce[12], base.Flows.Loans.BalanceBOM[12], base.Flows.AccountValueBOM[12]-500, base.Flows.CashValue[12])
	if math.Abs(base.Flows.Loans.BalanceBOM[12]-135) > 1e-8 || base.Flows.InForce[12] != 1 {
		t.Fatal("control state wrong")
	}
	records, err := e.RollRecord(&mp, &base, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("records=%d", len(records))
	}
	r := records[0]
	t.Logf("rolled duration=%d fund=%.9f loan=%.9f increased face=%.9f", r.DurationMonths, r.AccountValue.Value, r.Loans.Balance, r.ISWL.IncreasedFace)
	resumed, err := e.Rolled(12)
	if err != nil {
		t.Fatal(err)
	}
	_, err = resumed.Project(r)
	if err != nil {
		t.Errorf("valid continuing state ($135 loan below $600 combined cash value) cannot resume: %v", err)
	}
}
