//go:build audit

package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/reinsurance"
)

func TestAuditAFReinsuranceReserveNARSeparateStates(t *testing.T) {
	// One base policy with 1,000 death benefit and 100 reserve, and
	// 20 more reserve for a different, non-ceded insured state in its cell.
	f := CashFlows{DeathBenefitBOM: []float64{1000}, InForce: []float64{1}}
	const base, separate = 100., 20.
	actual := fullNAR(&f, 0, reinsurance.NARLessReserve, base+separate, 0, false)
	if actual != 1000-base {
		t.Fatalf("cedable base-policy NAR = %g after non-ceded reserve was included, want %g", actual, 1000-base)
	}
}
