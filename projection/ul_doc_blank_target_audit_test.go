package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A split load with no target treats all premium as above target, just as the
// same UL record does for the premium commission split.
func TestAuditULBlankTargetWithSplitLoad(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	b.UniversalLife.PremiumLoad = assumptions.Flat([]float64(nil))
	b.UniversalLife.HasLoadSplit = true
	b.UniversalLife.PremiumLoadUpToTarget = assumptions.Flat([]float64{.05})
	b.UniversalLife.PremiumLoadExcess = assumptions.Flat([]float64{.10})
	mp := ulPoint(0, 5000)
	mp.UniversalLife.TargetPremium = 0
	r, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: 1})
	if err != nil {
		t.Fatalf("blank target should use the above-target rate, not refuse the record: %v", err)
	}
	if got, want := r.Flows.FrontEndLoads[0], mp.PolicyCount*mp.ModalPremium*.10; got != want {
		t.Fatalf("premium load = %v, want %v", got, want)
	}
}
