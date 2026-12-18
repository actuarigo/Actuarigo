//go:build audit

package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The increased sum assured's cash value per policy at the month-end, held
// as a participating policy's PUAs are (parPolicy.cvAt: (12 − m)/12 ×
// rate(x) + m/12 × rate(x + 1), m months into the policy year), which
// iswl.go's header says it follows ("as a participating policy's PUAs").
// The excess is left in the fund (credited_to_fund) so no purchase moves
// the increased SA: it stays at the record's 10,000.
func TestAuditISWLIncreasedSACashValueInterpolated(t *testing.T) {
	b := iswlTestBasis(t, 0.001, 0, 0.02)
	b.ISWL.Increase = assumptions.ISWLCreditedToFund
	mp := iswlPoint(12, 5000) // policy year 2 starts at the valuation date, attained age 46
	mp.ISWL.IncreasedFace = 10000
	r := projectISWLTest(t, mp, b, 12)
	rate := iswlPUATable(0.009)
	for m := 0; m < 12; m++ {
		dur := mp.DurationMonths + m + 1 // policy months completed at the month-end
		x, k := mp.IssueAge+dur/12, dur%12
		r0, _ := rate.Rate(x)
		r1, _ := rate.Rate(x + 1)
		want := 10000 * (float64(12-k)/12*r0 + float64(k)/12*r1)
		got := r.Flows.Par.PUACashValue[m]
		t.Logf("month %d: increased SA cash value %.2f, interpolated %.2f", m+1, got, want)
		if math.Abs(got-want) > 0.005 {
			t.Errorf("month %d: increased SA cash value %v, want %v", m+1, got, want)
		}
	}
}
