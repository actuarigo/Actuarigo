//go:build audit

package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAudit04SPIADeferredCertain(t *testing.T) {
	mp := payoutMP(assumptions.Male, 100)
	mp.Annuity.Form = projection.AnnuityCertain
	mp.Annuity.CertainYears = 10
	mp.Annuity.Payment = 1000
	mp.Annuity.Frequency = projection.Monthly
	mp.Annuity.DeferralGiven = true
	mp.Annuity.DeferralMonths = 180
	band := sharedBand(t, "0.045", "udd")
	band.deferred = band.valuation
	pv, err := valuePayout(&mp, band)
	if err != nil {
		t.Fatal(err)
	}
	expected := 0.0
	for m := 180; m < 300; m++ {
		expected += 1000 * math.Pow(1.045, -float64(m)/12)
	}
	t.Logf("first=%d last=%d valued_months=%d actual=%.12f expected=%.12f omitted=%.12f", pv.sch.FirstMonth, pv.sch.LastMonth(), len(pv.v[stPrimary])-1, pv.at(stPrimary, 0), expected, expected-pv.at(stPrimary, 0))
	if math.Abs(pv.at(stPrimary, 0)-expected) > 1e-6 {
		t.Errorf("accepted guaranteed certain payments omitted")
	}
}

func TestAudit04SPIANegativeCOLAInstallment(t *testing.T) {
	mp := payoutMP(assumptions.Male, 100)
	mp.Annuity.Payment = 1000
	mp.ModalPremium = 50000
	mp.Annuity.Refund = projection.RefundInstallment
	mp.Annuity.COLARate = -0.01
	band := sharedBand(t, "0.045", "udd")
	band.deferred = band.valuation
	pv, err := valuePayout(&mp, band)
	if err != nil {
		t.Fatal(err)
	}
	// The guarantee returns 50000 after 69 annual declining payments; all
	// valuation lives have died before the last guarantee payment.
	expected := 0.0
	paid := 0.0
	for n := 0; n < 2000 && paid < 50000; n++ {
		m := 12 * (n + 1)
		amount := math.Min(1000*math.Pow(0.99, float64(n)), 50000-paid)
		paid += amount
		expected += amount * math.Pow(1.045, -float64(m)/12)
	}
	t.Logf("last_refund=%d valued_months=%d actual=%.12f expected=%.12f omitted=%.12f", pv.sch.LastRefundMonth(), len(pv.v[stPrimary])-1, pv.at(stPrimary, 0), expected, expected-pv.at(stPrimary, 0))
	if math.Abs(pv.at(stPrimary, 0)-expected) > 1e-6 {
		t.Errorf("installment guarantee truncated before refund exhausted")
	}
}
