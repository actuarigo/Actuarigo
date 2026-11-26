package assumptions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeChargebackBasis writes the valid basis with a chargebacks block
// inside its commissions block.
func writeChargebackBasis(t *testing.T, block string) string {
	t.Helper()
	table, err := filepath.Abs("../testdata/tables/2015_preneed_basic_male_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	y := strings.Replace(validYAML, "TABLE", table, 1)
	const anchor = "  trail_pct_of_premium_by_policy_year: [0.05, 0.02]\n"
	if !strings.Contains(y, anchor) {
		t.Fatal("validYAML has no trail commission line")
	}
	y = strings.Replace(y, anchor, anchor+block, 1)
	p := filepath.Join(t.TempDir(), "basis.yaml")
	if err := os.WriteFile(p, []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadChargebacks(t *testing.T) {
	b, err := LoadBasis(writeChargebackBasis(t, "")) // none
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ := b.For(Policy{IssueAge: 35}); b.Chargebacks != nil || pb.Chargebacks != nil {
		t.Fatal("a basis without the block has chargebacks")
	}

	// Default base, and every key varying by policy.
	b, err = LoadBasis(writeChargebackBasis(t, `  chargebacks:
    death_by_policy_year: [1.0, 0.5]
    lapse_by_policy_year: []
`))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	if c := pb.Chargebacks; c == nil || c.Base != ChargebackUpfront || !slices.Equal(c.Death, []float64{1, 0.5}) || len(c.Lapse) != 0 {
		t.Fatalf("defaults %+v", pb.Chargebacks)
	}
	b, err = LoadBasis(writeChargebackBasis(t, `  chargebacks:
    base:
      - {plan: A, value: all}
      - {value: upfront}
    death_by_policy_year: [1.0]
    lapse_by_policy_year:
      - {sex: F, value: [0.5]}
      - {value: [1.0, 0.25]}
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p     Policy
		base  ChargebackBase
		lapse []float64
	}{{Policy{PlanCode: "A", Sex: Female}, ChargebackAll, []float64{0.5}}, {Policy{PlanCode: "B", Sex: Male}, ChargebackUpfront, []float64{1, 0.25}}} {
		pb, err := b.For(c.p)
		if err != nil {
			t.Fatal(err)
		}
		if got := pb.Chargebacks; got.Base != c.base || !slices.Equal(got.Lapse, c.lapse) {
			t.Errorf("%v: %+v", c.p, got)
		}
	}
	if !b.Chargebacks.AnyLapse() {
		t.Error("AnyLapse is false with lapse rates")
	}

	// The rate after the last entry is 0, not the last repeated.
	for y, want := range map[int]float64{0: 0, 1: 1, 2: 0.25, 3: 0, 40: 0} {
		if got := (EndingVector{1, 0.25}).At(y); got != want {
			t.Errorf("EndingVector year %d = %v, want %v", y, got, want)
		}
	}
}

func TestChargebacksRejected(t *testing.T) {
	for _, c := range []struct{ block, want string }{
		{"  chargebacks:\n    death_by_policy_year: [1.5]\n    lapse_by_policy_year: []\n", "outside [0, 1]"},
		{"  chargebacks:\n    death_by_policy_year: []\n    lapse_by_policy_year: [-0.1]\n", "outside [0, 1]"},
		{"  chargebacks:\n    base: trail\n    death_by_policy_year: []\n    lapse_by_policy_year: []\n", "upfront or all"},
		{"  chargebacks:\n    death_by_policy_year: []\n    lapse_by_policy_year: []\n    partial_withdrawal_by_policy_year: []\n", "partial_withdrawal_by_policy_year"},
	} {
		_, err := LoadBasis(writeChargebackBasis(t, c.block))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: error %v, want %q", c.block, err, c.want)
		}
	}
}
