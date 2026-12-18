//go:build audit

package reserves

import (
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// AG 33 Text ¶1 requires every guaranteed elective and non-elective benefit.
// The account is $100, with no mortality, interest, index credit, or fee.
// Both surrender values are $100 × (1 − 10%) = $90, but mandatory maturity
// at the end of the single year pays the entire $100. Its PV is $100.
func TestAuditReserveRecalculationFIAMaturityWithoutSurrenderCharge(t *testing.T) {
	p := simpleIndexedPolicy()
	p.iC, p.iA = 0, 0
	p.charges = []float64{.10, .10}
	p.maturityMonths = 12
	s := capStrategy()
	s.Cap = []float64{0}
	v, err := p.indexedValue(0, 100, 0, 90, s, projection.IndexTerms{Months: 12}, 0, nil, &ag35Pricing{})
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "undiscounted guaranteed maturity", v.reserve, 100, 1e-12)
}
