//go:build audit

package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"math"
	"testing"
)

// Retain the identical term record and treaty while extending horizon by one month.
func TestAudit01TermRecaptureBoundary(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	mp := ModelPoint{ID: "term-recapture", IssueAge: 40, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 20, ModalPremium: 5,
		Traditional: TraditionalTerms{CoverageYears: 20}}
	var settlements []float64
	for _, h := range []int{12, 13} {
		c := coinsurance("coins", 0.5)
		c.RecaptureAfterPolicyYear = 1
		e := treatyEngine(t, b, ProductTerm, h, c)
		r := project(t, e, mp)
		f := r.Flows.Ceded[0]
		t.Logf("horizon=%d month12_credit=%.9f month12_recapture=%.9f", h, f.ReserveEOM[11], f.RecapturePayment[11])
		settlements = append(settlements, f.RecapturePayment[11])
	}
	if math.Abs(settlements[0]-settlements[1]) > 1e-9 {
		t.Errorf("term recapture payment in existing month depends on projection extending into next month")
	}
}
