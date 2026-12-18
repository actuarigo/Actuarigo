//go:build audit

package assumptions

import (
	"strings"
	"testing"
)

// assump-tables-01: a rule naming plan, cohort or uw_class with an empty
// list is not "a key left out": it should be refused (or match nothing, as
// an empty attribute list does), not match every policy.
func TestAuditEmptyListRuleMatchesEveryone(t *testing.T) {
	for _, key := range []string{"plan", "cohort", "uw_class"} {
		body := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar:\n    - {"+key+": [], value: 2.0}\n    - {value: 1.0}\n", 1)
		b, err := LoadBasis(writeBasis(t, body))
		if err != nil {
			continue // refused: what we want
		}
		p := Policy{PlanCode: "ZZ", Cohort: "C9", UWClass: Standard}
		m, err := b.MortalityFor(p)
		if err != nil {
			t.Fatal(err)
		}
		t.Errorf("%s: [] loaded and matched plan ZZ / cohort C9 / class standard: scalar %v, want a load error (an empty attribute list matches no policy)", key, m.Scalar)
	}
}

// assump-tables-02: a fractional number at a whole-number key is truncated
// silently by the decoder: issue_age [30.5, 50] reads [30, 50], and
// improvement base_year 2017.5 reads 2017 (last_year 2040.5 is refused).
func TestAuditFractionalWholeNumberKeys(t *testing.T) {
	body := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar:\n    - {issue_age: [30.5, 50], value: 2.0}\n    - {value: 1.0}\n", 1)
	if b, err := LoadBasis(writeBasis(t, body)); err == nil {
		m, err := b.MortalityFor(Policy{IssueAge: 30})
		if err != nil {
			t.Fatal(err)
		}
		t.Errorf("issue_age [30.5, 50] loaded; issue age 30 gets scalar %v (want a load error: issue ages are whole numbers)", m.Scalar)
	}
	body = strings.Replace(validYAML, "base_year: 2000", "base_year: 2017.5", 1)
	if b, err := LoadBasis(writeBasis(t, body)); err == nil {
		m, _ := b.MortalityFor(Policy{})
		t.Errorf("base_year 2017.5 loaded as %d (want a load error, as last_year 2040.5 gets)", m.Improvement.BaseYear)
	}
}

// assump-tables-03: rows of one combination spelled two ways (M and male,
// "standard plus" and standard_plus) are one combination given twice; the
// loader keeps both, and the second is never read.
func TestAuditRateTableAliasDuplicates(t *testing.T) {
	for name, csv := range map[string]string{
		"sex":   "sex,policy_year,rate\nM,1,0.05\nmale,1,0.50\nF,1,0.02\n",
		"class": "uw_class,policy_year,rate\nstandard plus,1,0.05\nstandard_plus,1,0.50\n",
	} {
		v, err := tableFrom(t, csv, nil)
		if err != nil {
			continue // refused: what we want
		}
		got, _ := v.For(Policy{Sex: Male, UWClass: StandardPlus})
		t.Errorf("%s: policy year 1 given twice for one combination loaded (%d rules); the record reads %v, the second row is dead", name, len(v.rules), got)
	}
}

// assump-tables-04: a header with two rate columns loads, the last one
// silently winning.
func TestAuditRateTableTwoRateColumns(t *testing.T) {
	v, err := tableFrom(t, "plan_code,policy_year,rate,rate\nA,1,0.05,0.50\n", nil)
	if err == nil {
		got, _ := v.For(Policy{PlanCode: "A"})
		t.Errorf("two rate columns loaded; plan A reads %v (the last column)", got)
	}
}
