package assumptions

import (
	"os"
	"path/filepath"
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

// A collateral rate given as a table runs a policy the table has no row
// for at 0 (the table's blank meaning; unchanged engine behavior, ACT-163):
// only the rate left out has no default. The field's blank declaration
// and the GUI say both.
func TestLoanCreditedTableNoRowRunsAtZero(t *testing.T) {
	p := writeEndowmentBasis(t, "policy_loans:\n  charged_rate: 0.06\n  credited_rate_on_collateral: {from_table: coll.csv}\n")
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "coll.csv"), []byte("sex,value\nM,0.031\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		sex  Sex
		want float64
	}{{Male, 0.031}, {Female, 0}} {
		pb, err := b.For(Policy{IssueAge: 35, Sex: c.sex})
		if err != nil || len(pb.PolicyLoans.Credited) != 1 || pb.PolicyLoans.Credited[0] != c.want {
			t.Errorf("%v: loans %+v (%v), want credited %v", c.sex, pb.PolicyLoans, err, c.want)
		}
	}
	if d, ok := NumericBlank("policy_loans.credited_rate_on_collateral"); !ok || !strings.Contains(d.Help, "no row for runs at 0") {
		t.Errorf("the declaration does not say a table's missing row runs at 0: %+v", d)
	}
}
