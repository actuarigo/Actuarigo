package assumptions

import (
	"os"
	"strings"
	"testing"
)

// A shadow account's credited rate and a fixed strategy's declared rate are
// one input (a list by policy year or a rate source): decoded alike, with
// the same checks and messages, on the file's values and each record's. A
// loan's charged rate and a dividend rate are another (a number or a rate
// source); only the dividend rates take a floor.
func TestRateInputs(t *testing.T) {
	raw, err := os.ReadFile("../testdata/liability_assumptions_iul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const (
		credited = "      credited_rate_by_policy_year: [0.045]\n"
		declared = "      declared_rate_by_policy_year: [0.040, 0.0375, 0.035]\n"
		sgKey    = "indexed_universal_life.secondary_guarantees[0] (nlg).credited_rate_by_policy_year"
		fixedKey = "indexed_universal_life.strategies[6] (FIXED).declared_rate_by_policy_year"
	)
	iul := func(t *testing.T, sg, fixed string) (*Basis, error) {
		t.Helper()
		text := string(raw)
		for _, s := range []string{credited, declared} {
			if !strings.Contains(text, s) {
				t.Fatalf("test basis has no %q", s)
			}
		}
		text = strings.Replace(text, credited, "      credited_rate_by_policy_year: "+sg+"\n", 1)
		text = strings.Replace(text, declared, "      declared_rate_by_policy_year: "+fixed+"\n", 1)
		return loadFixture(t, writeIULBasis(t, text))
	}
	for name, c := range map[string]struct{ value, sg, fixed string }{
		"empty":    {"[]", sgKey + ": give at least one rate", fixedKey + ": give at least one rate"},
		"below -1": {"[0.03, -1]", sgKey + "[1] = -1 must be greater than -1", fixedKey + "[1] = -1 must be greater than -1"},
		"shape":    {"abc", "give rates by policy year ([0.03]) or a rate source ({tenor: 5y, scalar: 1, spread: -0.01})", "give rates by policy year ([0.03]) or a rate source"},
		"tenor":    {"{tenor: 7y}", sgKey + ": tenor 7y is not in", fixedKey + ": tenor 7y is not in"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := iul(t, c.value, "[0.04]"); err == nil || !strings.Contains(err.Error(), c.sg) {
				t.Errorf("credited rate: err = %v, want %q", err, c.sg)
			}
			if _, err := iul(t, "[0.045]", c.value); err == nil || !strings.Contains(err.Error(), c.fixed) {
				t.Errorf("declared rate: err = %v, want %q", err, c.fixed)
			}
		})
	}

	// A record's value is checked as the file's are, for both.
	b, err := iul(t, "{tenor: {from_inforce: sg_tenor, default: 5y}}", "{tenor: 5y, scalar: {from_inforce: fixed_scalar, default: 1}}")
	if err == nil {
		t.Fatal("a tenor is not a number: from_inforce must not be read there")
	}
	b, err = iul(t, "{tenor: 5y, scalar: {from_inforce: sg_scalar, default: 1}}", "{tenor: 5y, scalar: {from_inforce: fixed_scalar, default: 1}}")
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Sex: Female, IssueAge: 45, UWClass: Preferred, Attrs: map[string]string{"sg_scalar": "1", "fixed_scalar": "1"}}
	if _, err := b.For(p); err != nil {
		t.Fatal(err)
	}
	for attr, want := range map[string]string{"sg_scalar": sgKey, "fixed_scalar": fixedKey} {
		p.Attrs = map[string]string{"sg_scalar": "1", "fixed_scalar": "1", attr: "-1"}
		if _, err := b.For(p); err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "scalar") {
			t.Errorf("%s = -1: err = %v, want mention of %s", attr, err, want)
		}
	}

	// A loan's charged rate takes no floor; a dividend rate does (its tests).
	if _, err := loadFixture(t, writeEndowmentBasis(t, "policy_loans:\n  charged_rate: {rate: 0.06, floor: 0}\n")); err == nil ||
		!strings.Contains(err.Error(), "policy_loans.charged_rate.floor: this rate takes no floor") {
		t.Errorf("loan floor: err = %v", err)
	}
	if _, err := loadFixture(t, writeEndowmentBasis(t, "policy_loans:\n  charged_rate: {rate: 0.06, spread: 0.01}\n")); err == nil ||
		!strings.Contains(err.Error(), "policy_loans.charged_rate: scalar and spread apply to a scenario tenor") {
		t.Errorf("loan source: err = %v", err)
	}
}
