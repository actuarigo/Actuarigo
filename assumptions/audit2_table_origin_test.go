package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A stress only on expenses must keep a base table beside the base, through
// two extends, and agree with an explicit absolute reference to that table.
func TestAudit2InheritedFromTableOrigin(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"base", "middle", "stress"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	base := writeBasis(t, strings.Replace(validYAML, "lapse_by_policy_year: []", "lapse:\n  rates_by_policy_year: {from_table: rates.csv}", 1))
	body, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	base = filepath.Join(dir, "base", "base.yaml")
	if err = os.WriteFile(base, body, 0644); err != nil {
		t.Fatal(err)
	}
	table := filepath.Join(dir, "base", "rates.csv")
	if err = os.WriteFile(table, []byte("sex,policy_year,rate\nmale,1,0.07\nmale,2,0.04\nfemale,1,0.06\n"), 0644); err != nil {
		t.Fatal(err)
	}
	middle := filepath.Join(dir, "middle", "middle.yaml")
	if err = os.WriteFile(middle, []byte("extends: ../base/base.yaml\nexpenses:\n  pct_of_premium: 0.03\n"), 0644); err != nil {
		t.Fatal(err)
	}
	stress := filepath.Join(dir, "stress", "stress.yaml")
	if err = os.WriteFile(stress, []byte("extends: ../middle/middle.yaml\nexpenses:\n  per_policy_annual: {times: 1.1}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	equivalent := filepath.Join(dir, "stress", "equivalent.yaml")
	if err = os.WriteFile(equivalent, []byte("extends: ../middle/middle.yaml\nlapse:\n  rates_by_policy_year: {from_table: "+table+"}\nexpenses:\n  per_policy_annual: {times: 1.1}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	a, err := LoadBasis(stress)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(equivalent)
	if err != nil {
		t.Fatal(err)
	}
	for _, basis := range []*Basis{a, b} {
		p, err := basis.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "T10"})
		if err != nil {
			t.Fatal(err)
		}
		if p.ExpensePerPolicyPA != 11 || p.ExpensePctPremium != 0.03 || len(p.Lapse.ByPolicyYear) != 2 || p.Lapse.ByPolicyYear[0] != 0.07 || p.Lapse.ByPolicyYear[1] != 0.04 {
			t.Fatalf("stress basis: expenses %.6g, premium share %.6g, lapse %v", p.ExpensePerPolicyPA, p.ExpensePctPremium, p.Lapse.ByPolicyYear)
		}
		// Three contracts consume $2.75 in one month: 3 × $11 / 12.
		if got := 3 * p.ExpensePerPolicyPA / 12; got != 2.75 {
			t.Fatalf("raw monthly maintenance %.6g", got)
		}
	}
}
