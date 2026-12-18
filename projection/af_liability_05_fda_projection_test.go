//go:build audit

package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"math"
	"testing"
)

func TestAuditFDAMinimumReconstruction(t *testing.T) {
	b := fdaTestBasis(t, 0, 0, 0, nil, assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.03})
	mp := fdaPoint(0, 0)
	mp.PolicyCount = 1
	r, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	actualHistory := r.Flows.MinimumCashValueEOM()[23]
	inforce := fdaPoint(24, 1000)
	inforce.PolicyCount = 1
	rr, err := Project(inforce, b, Config{Product: ProductFDA, HorizonMonths: 1})
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, _ := rr.Flows.MinimumCashValueOpening()
	expected := 875 * math.Pow(1.03, 23.5/12)
	t.Logf("actual_history=%.12f independent=%.12f reconstructed=%.12f excess=%.12f", actualHistory, expected, rebuilt, rebuilt-actualHistory)
	if math.Abs(actualHistory-expected) > 1e-7 {
		t.Fatal("history oracle mismatch")
	}
	if math.Abs(rebuilt-actualHistory) > 1e-7 {
		t.Errorf("same contractual history acquires different guaranteed minimum on reconstruction")
	}
}
func TestAuditFDAPartialWithdrawalCharge(t *testing.T) {
	b := fdaTestBasis(t, 0, 0, 0, []float64{.1, .1, .1}, assumptions.AVMinimumCashValue{})
	b.AccountValue.FreeWithdrawal = assumptions.Flat(.01)
	b.AccountValue.PartialWithdrawal = assumptions.Flat([]float64{1})
	mp := fdaPoint(12, 1000)
	mp.PolicyCount = 1
	r, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("partial_withdrawal=%.12f full_surrender_charge=%.12f opening_cv=%.12f", r.Flows.PartialWithdrawals[0], r.Flows.SurrenderCharges[0], r.Summary.OpeningCashValue)
}
