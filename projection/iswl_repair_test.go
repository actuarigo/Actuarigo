package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"testing"
)

// Zero table COI isolates the annual additive; charges use the $95,000 NAR.
func TestISWLCOIAnnualAdditiveUnits(t *testing.T) {
	for _, rate := range []float64{0.0005, 0.5} {
		b := iswlTestBasis(t, 0, 0, 0.02)
		b.ISWL.COIScalar = assumptions.Flat(0.0)
		b.ISWL.COIAdditive = assumptions.Flat(rate)
		b.ISWL.PolicyFeeMonthly = assumptions.Flat(0.0)
		b.ISWL.PctOfFundAnnual = assumptions.Flat(0.0)
		mp := iswlPoint(1, 5000)
		mp.PolicyCount, mp.ModalPremium = 1, 0
		r := projectISWLTest(t, mp, b, 1)
		want := 95000 * rate / 12
		if got := r.Flows.COICharges[0]; !near(got, want, 1e-8+1e-10*want) {
			t.Errorf("annual additive %v: monthly COI %v, want %v", rate, got, want)
		}
	}
}
