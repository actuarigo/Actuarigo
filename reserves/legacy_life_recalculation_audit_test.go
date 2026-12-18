//go:build audit

package reserves

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditLegacyEndowmentTestCountsCombinedMaturityBenefits(t *testing.T) {
	// Model 820 §5.B / A-820 ¶12. A whole life contract, issued at 45,
	// pays 1,000 at the anniversary aged 47. The surrender schedule makes
	// 20 available at anniversary 1 and 100 at anniversary 2. Annual
	// premiums are 1,095 and 45, with no additional year-one benefits.
	// Only their maturity anniversary sum (1,100) exceeds the excess
	// first-year premium (1,050), so the test's ending year is 2.
	//
	// At 0% interest and no deaths before 47, the age-46 19-pay cap
	// is 1,000/2 = 500 because two payments precede certain death.
	// This caps the original 1,000 renewal premium and also caps the
	// alternative's 1,100 − 0.15 × 1,050 = 942.50. Year-one term cost
	// is zero. Original year-two net premium is 1,500 × 45/1,140,
	// giving an anniversary-one reserve of 940.789474. The alternative
	// credits both maturity amounts, giving 1,100 − 1,600 × 45/1,140
	// = 1,036.842105. Hold the greater reserve.
	table := filepath.Join(t.TempDir(), "mortality.csv")
	if err := os.WriteFile(table, []byte("attained_age,rate\n45,0\n46,0\n47,1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mp := wl45(2, 47)
	mp.ModalPremium, mp.PremiumByPolicyYear = 1095, []float64{1095, 45}
	cvs := make([]float64, 25)
	cvs[12], cvs[24] = 20, 100
	a := valueAdjusted(t, projection.ProductWholeLife, table, "0", "crvm",
		"timing: terminal_interpolated, endowment_test_1985: {issued_from: 1985-01-01, cap_then_reduce: false}",
		mp, nil, cvs)
	const expected = 1100.0 - 1600.0*45/1140
	if a.lv.ending != 2 || math.Abs(a.v[12]-expected) > 1e-6 {
		t.Fatalf("assumed ending year = %d and first-anniversary reserve = %.6f, want 2 and %.6f",
			a.lv.ending, a.v[12], expected)
	}
}
