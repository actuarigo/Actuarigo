//go:build audit

package reserves

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAudit03EndowmentMoneyBackStatRefused(t *testing.T) {
	mp := projection.ModelPoint{ID: "moneyback", IssueAge: 45, IssueDate: date(t, "2000-01-01"), Face: 1000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 55, Traditional: projection.TraditionalTerms{CoverageYears: 20}}
	for _, method := range []string{"crvm", "vm20_npr"} {
		b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductEndowment, cso80, "0.045", method, "timing: terminal_interpolated"))
		if err != nil {
			t.Fatal(err)
		}
		pb, err := b.resolve(projection.ProductEndowment, &mp)
		if err != nil {
			t.Fatal(err)
		}
		for scenario, end := range map[string]*assumptions.PolicyEndowment{
			"survival schedule":        {MaturityPct: .4, SurvivalBenefits: []assumptions.SurvivalBenefit{{PolicyYear: 5, PctOfFace: .2}, {PolicyYear: 10, PctOfFace: .2}, {PolicyYear: 15, PctOfFace: .2}}},
			"reduced without schedule": {MaturityPct: .4, Reduced: true},
		} {
			_, _, err = lifeStream(&mp, pb, end)
			t.Logf("method=%s scenario=%s error=%v", method, scenario, err)
			if err == nil || !strings.Contains(err.Error(), "does not value an endowment's survival benefits") {
				t.Fatalf("expected explicit refusal for %s, got %v", scenario, err)
			}
		}
	}
}
