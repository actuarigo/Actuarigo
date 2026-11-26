package assumptions

import (
	"strings"
	"testing"
)

// policy_loans.credited_rate_on_collateral varies by policy: by rule, or
// read from the in-force file, each record's value checked.
func TestLoanCreditedRateVaries(t *testing.T) {
	b, err := LoadBasis(writeEndowmentBasis(t, "policy_loans:\n  charged_rate: 0.06\n  credited_rate_on_collateral: [{plan: A, value: 0.04}, {from_inforce: coll_rate, default: 0.05}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p    Policy
		want float64
	}{{Policy{IssueAge: 35, PlanCode: "A"}, 0.04}, {Policy{IssueAge: 35, PlanCode: "B"}, 0.05}, {Policy{IssueAge: 35, PlanCode: "B", Attrs: map[string]string{"coll_rate": "0.03"}}, 0.03}} {
		pb, err := b.For(c.p)
		if err != nil || len(pb.PolicyLoans.Credited) != 1 || pb.PolicyLoans.Credited[0] != c.want {
			t.Errorf("%+v: loans %+v (%v), want credited %v", c.p, pb.PolicyLoans, err, c.want)
		}
	}
	if _, err := b.For(Policy{IssueAge: 35, PlanCode: "B", Attrs: map[string]string{"coll_rate": "-1"}}); err == nil || !strings.Contains(err.Error(), "policy_loans.credited_rate_on_collateral = -1 must be greater than -1") {
		t.Errorf("a record's -1: %v", err)
	}
}
