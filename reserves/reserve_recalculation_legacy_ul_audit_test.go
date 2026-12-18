//go:build audit

package reserves

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditLegacyIULCombinedGuaranteesOptionB(t *testing.T) {
	rb, err := NewStatutory("../testdata/us_stat/fixture_iul_basis.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	sgPath := filepath.Join(t.TempDir(), "sg.yaml")
	const guarantees = `indexed_universal_life:
  secondary_guarantees:
    - {name: specified, kind: specified_premium, to_age: 84, specified_premium_annual: 2800, catch_up: not_allowed}
    - {name: cumulative, kind: cumulative_premium, to_age: 93, minimum_premium_annual: 3400, accrual: monthly, interest_rate: 0.02, catch_up: allowed}
`
	err = os.WriteFile(sgPath, []byte("format_version: 2\nextends: "+mustAbs(t, iulFixture)+"\n"+guarantees), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	exp, err := assumptions.LoadBasis(sgPath)
	if err != nil {
		t.Fatal(err)
	}
	basis := rb.ForProduct(projection.ProductIUL)
	mp := iulPoint(t, "2016-02-01", []string{"FIXED", "CAP1Y"}, []float64{10850, 20150})
	mp.UniversalLife.DBOption = projection.DBIncreasing
	// AG 38 §8E Step 2 is a reserve for the guaranteed benefits using
	// the minimum premiums. For this specified-amount-plus-fund contract,
	// a death with the opening fund unchanged pays 250,000 + 10,850 +
	// 20,150 = 281,000, not a fixed 250,000. This checks acceptance, not
	// an exact reserve: the refused valuation does not return a number.
	pb, err := exp.For(mp.Policy())
	if err != nil {
		t.Fatal(err)
	}
	if refusal := basis.RecordRefusal(&mp, func() (*assumptions.PolicyBasis, bool) { return &pb, true }); refusal != nil {
		t.Fatalf("AG 38 §8E should value the guaranteed specified amount plus fund: %v", refusal)
	}
}
