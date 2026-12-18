package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Closed-form check: the exact plan match supplies the scalar 2; the
// other two plan codes use the catch-all scalar 1. The explicit rule
// must match the spelling 010, not the numbers 8 (octal) or 10 (decimal).
func TestAuditLeadingZeroPlanCode(t *testing.T) {
	rules := "  scalar:\n    - {plan: 010, value: 2.0}\n    - {value: 1.0}\n"
	body := strings.Replace(validYAML, "  scalar: 1.00\n", rules, 1)
	p := writeBasis(t, body)
	child := filepath.Join(filepath.Dir(p), "child.yaml")
	os.WriteFile(child, []byte("extends: basis.yaml\nbasis_name: c\n"), 0o644)
	for _, path := range []string{p, child} {
		bs, err := LoadBasis(path)
		if err != nil {
			t.Fatal(err)
		}
		for plan, want := range map[string]float64{"010": 2, "10": 1, "8": 1} {
			m, err := bs.MortalityFor(Policy{IssueAge: 40, PlanCode: plan})
			if err != nil {
				t.Fatal(err)
			}
			if m.Scalar != want {
				t.Errorf("%s: plan %s takes mortality scalar %v, want %v", filepath.Base(path), plan, m.Scalar, want)
			}
		}
	}
}

func TestCodeDefaultMatchesSpelling(t *testing.T) {
	v := decodeVarying[float64](t, `{from_inforce: mort_segment, codes: {010: 2, 10: 1, 8: 4, 2026-01-31: 3}, default: 010}`)
	for code, want := range map[string]float64{"010": 2, "10": 1, "8": 4, "2026-01-31": 3, "other": 2} {
		got, err := v.For(Policy{Attrs: map[string]string{"mort_segment": code}})
		if err != nil || got != want {
			t.Errorf("code %q gives %v, %v, want %v", code, got, err, want)
		}
	}
}
