package assumptions

import (
	"strings"
	"testing"
)

// crediting.issue may be left out: the first period then takes the renewal
// rate's source. With neither (a held stub rate) the block loads, marked
// NoIssue, for the projection to refuse a policy issued in it.
func TestCreditingIssueOptional(t *testing.T) {
	for _, tc := range []struct {
		name, crediting string
		issue           float64
		tenor           string
		noIssue         bool
	}{
		{"renewal rate", "{guarantee_months: 12, stub: {rate: 0.04}, renewal: {rate: 0.035}, floor: 0.01}", 0.035, "", false},
		{"given", "{guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.05}, renewal: {rate: 0.035}, floor: 0.01}", 0.05, "", false},
		{"held, no renewal", "{guarantee_months: 12, stub: {rate: 0.04}, hold_stub: true, floor: 0.01}", 0, "", true},
	} {
		av := "account_value:\n  crediting: " + tc.crediting + "\n  surrender_charge_by_policy_year: [0.07]\n"
		b, err := LoadBasis(writeBasis(t, validYAML+av))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		p, err := b.For(Policy{Sex: Male, IssueAge: 60})
		if err != nil {
			t.Fatal(err)
		}
		c := p.AccountValue.Crediting
		if c.Issue.Rate != tc.issue || c.Issue.Tenor != tc.tenor || c.NoIssue != tc.noIssue {
			t.Errorf("%s: issue %+v, no issue %v; want rate %v, no issue %v", tc.name, c.Issue, c.NoIssue, tc.issue, tc.noIssue)
		}
	}
	// A renewal read from the scenarios is the issue rate's source too.
	av := "account_value:\n  crediting: {guarantee_months: 12, stub: {rate: 0.04}, renewal: {tenor: 5y, spread: -0.01}, floor: 0.01}\n  surrender_charge_by_policy_year: [0.07]\n"
	_, err := LoadBasis(writeBasis(t, validYAML+av))
	if err == nil || !strings.Contains(err.Error(), "tenor") {
		t.Errorf("a renewal tenor without scenarios: %v", err)
	}
}
