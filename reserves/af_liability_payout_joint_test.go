//go:build audit

package reserves

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditAFLiabilityReducedJointRefundReserve(t *testing.T) {
	band := sharedBand(t, "0.045", "udd")
	for _, refund := range []projection.RefundType{projection.RefundCash, projection.RefundInstallment} {
		mp := payoutMP(assumptions.Male, 65)
		mp.ModalPremium = 150000
		a := &mp.Annuity
		a.Joint, a.JointSex, a.JointIssueAge = true, assumptions.Female, 62
		a.SurvivorPct, a.ReduceOn, a.Refund = 0.5, projection.ReduceOnAnyDeath, refund
		if _, err := valuePayout(&mp, band); err != nil {
			if !strings.Contains(err.Error(), "survivor payment is reduced") {
				t.Fatalf("%v: unexpected error: %v", refund, err)
			}
			t.Errorf("%v: projected benefit cannot be valued on the statutory basis: %v", refund, err)
		}
	}
}
