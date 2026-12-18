//go:build audit

package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"

	"math"
	"testing"
)

func TestAudit08IULFixedFirstTermCredit(t *testing.T) {
	b := iulFromUL(ulTestBasis(t, 0, 0), fixedStrategy("FIX", 0), specifiedStrategy("IDX", 12, .1))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	u := b.IndexedUniversalLife.UL
	u.COIScalar = assumptions.Flat(0.0)
	u.PremiumLoad = assumptions.Flat([]float64{})
	u.Per1000FaceMonthly = assumptions.Flat([]float64{})
	u.PolicyFeeMonthly = assumptions.Flat(100.0)
	b.IndexedUniversalLife.ChargeSource = assumptions.ChargeFixedFirst
	mp := ulPoint(11, 2000)
	mp.PolicyCount = 1
	mp.Face = 1000
	mp.ModalPremium = 0
	mp.FIA = FIATerms{Strategies: []string{"FIX", "IDX"}, Values: []float64{1000, 1000}}
	r := projectIUL(t, mp, b, 1)
	fixed, idx := r.Flows.FIA.Strategies[0].AV[0], r.Flows.FIA.Strategies[1].AV[0]
	t.Logf("term-end fixed_first: fixed=%.9f index=%.9f total=%.9f index_credit=%.9f policy_fee=%.9f; actual priority-before-credit would give fixed=900,index=1100,total=2000,credit=100", fixed, idx, r.Flows.AccountValue[0], r.Flows.FIA.IndexCredits[0], r.Flows.PolicyFees[0])
	if math.Abs(idx-1100) > 1e-9 {
		t.Errorf("end-month restoration misses credit on funds protected by fixed-first priority")
	}
}
