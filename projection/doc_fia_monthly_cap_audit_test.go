package projection

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The fixed indexed annuity guide and the input's blank declaration both
// give a missing monthly cap a zero rate. Compare omission with an explicit
// zero and a binding positive cap on the same rising index.
func TestAuditDocsFIABlankMonthlyCap(t *testing.T) {
	// The last month rises by 1.06^(1/12) - 1, about 0.00487.
	// The prior months contribute zero here, so the last month's cap is the term credit.
	const growth = 0.06
	for _, tc := range []struct {
		name, capLine string
		want          float64
	}{
		{"explicit_zero", "      monthly_cap_by_policy_year: [0]\n", 0},
		{"explicit_positive", "      monthly_cap_by_policy_year: [0.002]\n", 0.002},
		{"omitted", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const basis = "format_version: 2\nfixed_indexed_annuity:\n  strategies:\n    - name: SUM\n      method: monthly_sum\n      term_months: 12\n      index: {fixed_growth: 0.06}\n"
			path := filepath.Join(t.TempDir(), "basis.yaml")
			if err := os.WriteFile(path, []byte(basis+tc.capLine), 0o600); err != nil {
				t.Fatal(err)
			}
			b, err := assumptions.LoadBasis(path)
			if err != nil {
				t.Fatal(err)
			}
			mp := fiaPoint("monthly_cap", 11, []string{"SUM"}, []float64{1000})
			r, err := Project(mp, b, Config{Product: ProductFIA, HorizonMonths: 1})
			if err != nil {
				t.Fatalf("monthly cap %s: expected credit %.3f at index growth %.2f, got refusal %v", tc.name, tc.want, growth, err)
			}
			if got := r.Flows.FIA.Strategies[0].CreditedRate[0]; math.Abs(got-tc.want) > 1e-10 {
				t.Fatalf("monthly cap %s: credited rate %g, want %g", tc.name, got, tc.want)
			}
		})
	}
}
