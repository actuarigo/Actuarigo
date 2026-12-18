//go:build audit

package assumptions

import (
	"strings"
	"testing"
)

// Handoff (b): a fraction at an integer key is truncated without an error.
func TestAuditIssueAgeFraction(t *testing.T) {
	rules := "  scalar:\n    - {issue_age: [30.5, 40.9], value: 2.0}\n    - {value: 1.0}\n"
	body := strings.Replace(validYAML, "  scalar: 1.00\n", rules, 1)
	bs, err := LoadBasis(writeBasis(t, body))
	if err == nil {
		m, _ := bs.MortalityFor(Policy{IssueAge: 30})
		t.Errorf("issue_age: [30.5, 40.9] loaded with no error; age 30 takes scalar %v (the range read as [30, 40])", m.Scalar)
	}
	body = strings.Replace(validYAML, "base_year: 2000", "base_year: 2000.7", 1)
	if _, err := LoadBasis(writeBasis(t, body)); err == nil {
		t.Errorf("mortality.improvement.base_year: 2000.7 loaded with no error")
	}
}
