package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// This is the IUL case of the shared blank-target split load regression.
// A blank or zero target leaves the entire premium above target.
func TestAuditIULBlankTargetWithSplitLoad(t *testing.T) {
	b := iulFromUL(ulTestBasis(t, 0, 0), fixedStrategy("FIX", 0))
	ul := b.IndexedUniversalLife.UL
	ul.PremiumLoad = assumptions.Flat([]float64(nil))
	ul.HasLoadSplit = true
	ul.PremiumLoadUpToTarget = assumptions.Flat([]float64{.05})
	ul.PremiumLoadExcess = assumptions.Flat([]float64{.10})
	mp := ulPoint(0, 5000)
	mp.ID = "iul"
	mp.FIA = FIATerms{Strategies: []string{"FIX"}, Values: []float64{5000}}
	for _, tc := range []struct {
		name         string
		target, want float64
	}{
		{"positive_target", 600, mp.PolicyCount * (600*.05 + 600*.10)},
		{"blank_target", 0, mp.PolicyCount * mp.ModalPremium * .10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			point := mp
			point.UniversalLife.TargetPremium = tc.target
			r, err := Project(point, b, Config{Product: ProductIUL, HorizonMonths: 1})
			if err != nil {
				t.Fatalf("target %v should project using the premium split: %v", tc.target, err)
			}
			if got := r.Flows.FrontEndLoads[0]; math.Abs(got-tc.want) > 1e-9 {
				t.Fatalf("premium load = %v, want %v", got, tc.want)
			}
		})
	}
}
