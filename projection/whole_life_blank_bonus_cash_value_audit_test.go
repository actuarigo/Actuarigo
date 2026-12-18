package projection

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestAuditWholeLifeBlankBonusCashValue(t *testing.T) {
	auditBlankBonusCashValue(t, ProductWholeLife, "liability_assumptions_wl.yaml")
}

func TestAuditPreneedBlankBonusCashValue(t *testing.T) {
	auditBlankBonusCashValue(t, ProductPreneed, "liability_assumptions.yaml")
}

func auditBlankBonusCashValue(t *testing.T, product, fixture string) {
	t.Helper()
	const spec = `dividends:
  method: reversionary_bonus
  bonus:
    kind: simple
    rate_by_policy_year: [0.02]
`
	for _, tc := range []struct {
		name, cashValue string
		want            float64
	}{
		{"zero-control", "    cash_value_rate: {table: bonus_zero.csv}\n", 0},
		{"positive-control", "    cash_value_rate: {table: bonus_positive.csv}\n", 10},
		{"omitted", "", 0},
		{"empty-string", "    cash_value_rate: {table: ''}\n", 0},
		{"whitespace", "    cash_value_rate: {table: '  '}\n", 0},
		{"null-table", "    cash_value_rate: {table: null}\n", 0},
		{"empty-cash-value-map", "    cash_value_rate: {}\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("projection with zero bonus cash value must not panic: %v", r)
				}
			}()
			basis := writeBasis(t, fixture, spec+tc.cashValue, map[string]string{
				"bonus_zero.csv":     "attained_age,rate\n50,0\n51,0\n",
				"bonus_positive.csv": "attained_age,rate\n50,0.5\n51,0.5\n",
			})
			basis.MortalityTable = assumptions.Flat(flatTable(t, 0))
			basis.MortalityScalar = assumptions.Flat(1.0)
			basis.Improvement = assumptions.Flat(assumptions.MortalityImprovement{})
			basis.LapseByPolicyYear = assumptions.Flat([]float64{0})
			engine, err := NewEngine(basis, Config{Product: product, HorizonMonths: 12})
			if err != nil {
				t.Fatal(err)
			}
			policy := ModelPoint{ID: "blank-bonus-cash-value", IssueAge: 50, Face: 1000, PolicyCount: 1,
				PremiumMode: Annual, PayYears: 20, ModalPremium: 100}
			result, err := engine.Project(policy)
			if err != nil {
				t.Fatal(err)
			}
			if result.Flows.Par == nil {
				t.Fatal("zero bonus cash value must not disable the attached bonus")
			}
			// At the first anniversary, 1,000 face × 0.02 attaches a 20 bonus.
			if got := result.Flows.Par.Dividends[11]; math.Abs(got-20) > 1e-9 {
				t.Errorf("first anniversary bonus = %g, want 20", got)
			}
			// The positive table pays half of the 20 attached bonus.
			if got := result.Flows.Par.PUACashValue[11]; got != tc.want {
				t.Errorf("bonus cash value = %g, want %g", got, tc.want)
			}
		})
	}
	t.Run("named-missing-file", func(t *testing.T) {
		base, err := filepath.Abs("../testdata/" + fixture)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "basis.yaml")
		const missing = "missing_bonus.csv"
		if err := os.WriteFile(file, []byte("extends: "+base+"\n"+spec+"    cash_value_rate: {table: "+missing+"}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := loadFixture(t, file); err == nil || !strings.Contains(err.Error(), missing) {
			t.Fatalf("a nonempty name for a missing table must still fail, got %v", err)
		}
	})
}
