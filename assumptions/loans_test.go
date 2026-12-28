package assumptions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadPolicyLoans(t *testing.T) {
	// Defaults: cash value basis, overloan lapse, no collateral rate, no
	// new loans.
	b, err := LoadBasis(writeEndowmentBasis(t, "policy_loans:\n  charged_rate: 0.06\n"))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	l := pb.PolicyLoans
	if l == nil || len(l.Utilization) != 0 || l.ChargedRate.Rate != 0.06 || l.NoChargedRate ||
		l.Credited != nil || l.LoanBasis != LoanBasisCashValue || !l.OverloanLapse || l.Type != LoanStandard || l.ChargedByPolicyYear != nil {
		t.Fatalf("defaults %+v", l)
	}
	if b.ReadsScenario() {
		t.Error("a specified charged rate reads no scenario")
	}

	// Every key, the hooks at their only values, utilization all zeros
	// (varying by policy).
	b, err = LoadBasis(writeEndowmentBasis(t, `policy_loans:
  utilization_by_policy_year:
    - {plan: A, value: [0, 0]}
    - {value: [0]}
  charged_rate: {rate: 0.07}
  credited_rate_on_collateral: 0.05
  interest: Capitalized
  loan_basis: account_value
  overloan_lapse: "false"
  repayment: none
  automatic_premium_loan: false
  direct_recognition: none
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, plan := range []string{"A", "B"} {
		pb, err := b.For(Policy{IssueAge: 35, PlanCode: plan})
		if err != nil {
			t.Fatal(err)
		}
		l := pb.PolicyLoans
		if slices.ContainsFunc(l.Utilization, func(x float64) bool { return x != 0 }) || l.ChargedRate.Rate != 0.07 || !slices.Equal(l.Credited, []float64{0.05}) || l.LoanBasis != LoanBasisAccountValue || l.OverloanLapse {
			t.Errorf("%s: %+v", plan, l)
		}
	}

	// charged_rate left out: each record's loan_rate.
	b, err = LoadBasis(writeEndowmentBasis(t, "policy_loans:\n  overloan_lapse: true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !b.PolicyLoans.NoChargedRate || b.ReadsScenario() {
		t.Errorf("no charged rate: %+v", b.PolicyLoans)
	}
}

// Each rate by policy year, every value equal, is read as its one rate;
// an empty list is the key left out; participating loans.
func TestPolicyLoansByPolicyYear(t *testing.T) {
	b, err := LoadBasis(writeEndowmentBasis(t, `policy_loans:
  utilization_by_policy_year: [0]
  charged_rate_by_policy_year: [0.06, 0.06, 0.06]
  credited_rate_on_collateral_by_policy_year: [0.015]
`))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	l := pb.PolicyLoans
	if l.ChargedByPolicyYear != nil || l.ChargedRate.Rate != 0.06 || l.NoChargedRate || !slices.Equal(l.Credited, []float64{0.015}) || b.PolicyLoans.CreditedByPolicyYear != nil || b.ReadsScenario() {
		t.Fatalf("by policy year: %+v", l)
	}
	b, err = LoadBasis(writeEndowmentBasis(t, "policy_loans:\n  charged_rate: 0.06\n  charged_rate_by_policy_year: []\n  credited_rate_on_collateral_by_policy_year: []\n  type: Participating\n"))
	if err != nil {
		t.Fatal(err)
	}
	if l := b.PolicyLoans; l.ChargedByPolicyYear != nil || l.CreditedByPolicyYear != nil || l.HasCredited() || l.Type != LoanParticipating || l.ChargedRate.Values()[0].Rate != 0.06 {
		t.Fatalf("empty lists, participating: %+v", l)
	}
}

func TestPolicyLoansScenario(t *testing.T) {
	file := scenarioOptions(t, "interest_scenarios.yaml", "")
	b, err := LoadBasisWith(writeEndowmentBasis(t, "policy_loans:\n  utilization_by_policy_year: [0]\n  charged_rate: {tenor: 5y, spread: 0.02}\n"), file)
	if err != nil {
		t.Fatal(err)
	}
	if rates, n := b.InterestScenarios(); rates == nil || n != 1 || !b.ReadsScenario() {
		t.Errorf("the loan block's scenario file: %v %d, reads %v", rates, n, b.ReadsScenario())
	}
	for name, c := range map[string]struct{ block, want string }{
		"no file":  {"  charged_rate: {tenor: 5y}\n", "policy_loans.charged_rate reads tenor 5y, so give projection.scenarios.interest"},
		"no tenor": {"  charged_rate: {tenor: 7y}\n", "policy_loans.charged_rate: tenor 7y is not in"},
	} {
		opts := file // the projection's file, but where the case has none
		if name == "no file" {
			opts = LoadOptions{}
		}
		_, err := LoadBasisWith(writeEndowmentBasis(t, "policy_loans:\n"+c.block), opts)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

func TestPolicyLoansRejected(t *testing.T) {
	for name, c := range map[string]struct{ block, want string }{
		"new loans":             {"  utilization_by_policy_year: [0, 0.02]\n  charged_rate: 0.06\n", "policy_loans.utilization_by_policy_year: " + NoNewLoans},
		"new loans by plan":     {"  utilization_by_policy_year:\n    - {plan: A, value: [0]}\n    - {value: [0, 0, 0.03]}\n  charged_rate: 0.06\n", "policy_loans.utilization_by_policy_year: " + NoNewLoans},
		"new loans, a column":   {"  utilization_by_policy_year: {from_inforce: share}\n  charged_rate: 0.06\n", "policy_loans.utilization_by_policy_year: " + NoNewLoans},
		"new loans, default 0":  {"  utilization_by_policy_year: {from_inforce: share, default: [0]}\n  charged_rate: 0.06\n", "policy_loans.utilization_by_policy_year: " + NoNewLoans},
		"new loans, by a rule":  {"  utilization_by_policy_year:\n    - {plan: A, from_inforce: share}\n    - {value: [0]}\n  charged_rate: 0.06\n", "policy_loans.utilization_by_policy_year: " + NoNewLoans},
		"max":                   {"  max_loan_pct_of_available: 0.9\n  charged_rate: 0.06\n", "policy_loans.max_loan_pct_of_available: " + NoNewLoans},
		"charged rates differ":  {"  charged_rate_by_policy_year: [0.06, 0.06, 0.015]\n", "policy_loans.charged_rate_by_policy_year: loan rates are constant: give charged_rate"},
		"credited rates differ": {"  charged_rate: 0.06\n  credited_rate_on_collateral_by_policy_year: [0.04, 0.015]\n", "policy_loans.credited_rate_on_collateral_by_policy_year: loan rates are constant: give credited_rate_on_collateral"},
		"negative rate":         {"  charged_rate: -0.01\n", "policy_loans.charged_rate = -0.01 must not be negative"},
		"credited":              {"  charged_rate: 0.06\n  credited_rate_on_collateral: -1\n", "policy_loans.credited_rate_on_collateral = -1 must be greater than -1"},
		"basis":                 {"  charged_rate: 0.06\n  loan_basis: face\n", `policy_loans.loan_basis "face" must be cash_value or account_value`},
		"interest in cash":      {"  charged_rate: 0.06\n  interest: paid_in_cash\n", `policy_loans.interest "paid_in_cash" must be capitalized (loan interest paid in cash is not yet supported)`},
		"repayment":             {"  charged_rate: 0.06\n  repayment: scheduled\n", `policy_loans.repayment "scheduled" must be none (loan repayment is not yet supported)`},
		"apl":                   {"  charged_rate: 0.06\n  automatic_premium_loan: true\n", "policy_loans.automatic_premium_loan: automatic premium loans are not yet supported"},
		"direct recognition":    {"  charged_rate: 0.06\n  direct_recognition: dividends\n", `policy_loans.direct_recognition "dividends" must be none (direct recognition of loans in dividends is not yet supported)`},
		"both charged":          {"  charged_rate: 0.06\n  charged_rate_by_policy_year: [0.06]\n", "policy_loans: give charged_rate or charged_rate_by_policy_year, not both"},
		"both credited":         {"  charged_rate: 0.06\n  credited_rate_on_collateral: 0.04\n  credited_rate_on_collateral_by_policy_year: [0.04]\n", "policy_loans: give credited_rate_on_collateral or credited_rate_on_collateral_by_policy_year, not both"},
		"charged by year":       {"  charged_rate_by_policy_year: [-0.01, -0.01]\n", "policy_loans.charged_rate_by_policy_year = -0.01 must not be negative"},
		"credited by year":      {"  charged_rate: 0.06\n  credited_rate_on_collateral_by_policy_year: [-1]\n", "policy_loans.credited_rate_on_collateral_by_policy_year = -1 must be greater than -1"},
		"type":                  {"  charged_rate: 0.06\n  type: indexed\n", `policy_loans.type "indexed" must be standard or participating`},
		"participating":         {"  charged_rate: 0.06\n  type: participating\n  credited_rate_on_collateral: 0.04\n", "participating loans take no credited_rate_on_collateral: the loaned value stays in the strategies"},
		"participating by year": {"  charged_rate: 0.06\n  type: participating\n  credited_rate_on_collateral_by_policy_year: [0.04]\n", "participating loans take no credited_rate_on_collateral"},
		"collateral from":       {"  charged_rate: 0.06\n  collateral_from: index_first\n", `policy_loans.collateral_from "index_first" must be fixed_first or pro_rata`},
		"participating from":    {"  charged_rate: 0.06\n  type: participating\n  collateral_from: pro_rata\n", "participating loans take no collateral_from"},
		"unknown key":           {"  charged_rate: 0.06\n  loan_spread: 0.02\n", "loan_spread"},
	} {
		_, err := LoadBasis(writeEndowmentBasis(t, "policy_loans:\n"+c.block))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

// SPEC_30i: a pct_of_face cash value table that falls to 0 after a non-zero
// year (a money-back endowment's table taking the survival benefit off in
// full) overloans every policy with a loan that year: on a basis with policy
// loans it warns at load, once per table, naming the year. The endowment
// fixture's table (falling by less than the benefit) and ESP10's do not.
func TestLoanCashValueTableFallingToZeroWarns(t *testing.T) {
	loans, err := filepath.Abs("../testdata/endowment_loans.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const old = "cash_values:\n" +
		"  - {plan: ESP10, value: {pct_of_face: {by_policy_year: [0.78, 0.80, 0.82, 0.84, 0.86, 0.88, 0.90, 0.93, 0.96, 1.00], interpolate: true}}}\n" +
		"  - {plan: [MB20, MB20L], value: {pct_of_face: {by_policy_year: [0, 0.02, 0.05, 0.09, 0.13, 0.00, 0.04, 0.08, 0.12, 0.16, 0.00, 0.05, 0.10, 0.15, 0.20, 0.00, 0.10, 0.20, 0.30, 0.40], interpolate: true}}}\n" +
		"  - {value: {pct_of_face: {by_policy_year: [0, 0.03, 0.07, 0.12, 0.17, 0.22, 0.27, 0.32, 0.37, 0.42, 0.47, 0.52, 0.57, 0.62, 0.67, 0.72, 0.78, 0.84, 0.90, 0.96, 1.00], interpolate: true}}}\n"
	warnings := func(t *testing.T, body string) []string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "basis.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := LoadBasis(p)
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(b.Warnings, func(w string) bool { return !strings.Contains(w, "cash_values:") })
	}
	if w := warnings(t, "format_version: 2\nextends: "+loans+"\n"); len(w) != 0 {
		t.Errorf("the fixture's table warns: %q", w)
	}
	w := warnings(t, "format_version: 2\nextends: "+loans+"\n"+old)
	if len(w) != 1 || !strings.Contains(w[0], "falls to 0 at policy year 6 after year 5") || !strings.Contains(w[0], "overloan_lapse") {
		t.Errorf("the old table: warnings %q, want one naming year 6", w)
	}
	// Inside greatest_of, too.
	nested := strings.Replace(old, "value: {pct_of_face: {by_policy_year: [0, 0.02", "value: {greatest_of: [{pct_of_face: {by_policy_year: [0, 0.02", 1)
	nested = strings.Replace(nested, "0.30, 0.40], interpolate: true}}}", "0.30, 0.40], interpolate: true}}]}}", 1)
	if w := warnings(t, "format_version: 2\nextends: "+loans+"\n"+nested); len(w) != 1 {
		t.Errorf("the old table in greatest_of: warnings %q, want one", w)
	}
	// Without policy loans nothing overloans.
	plain, err := filepath.Abs("../testdata/liability_assumptions_endowment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if w := warnings(t, "format_version: 2\nextends: "+plain+"\n"+old); len(w) != 0 {
		t.Errorf("no policy loans: warnings %q", w)
	}
}

// Loans taken from the fixed strategies first need a fixed strategy: an IUL
// basis with none is an error naming the fix; with one, it loads.
func TestCollateralFromFixedFirstNeedsAFixedStrategy(t *testing.T) {
	idx := FIAStrategy{Name: "IDX", Method: FIASpecified, TermMonths: 12}
	b := &Basis{IndexedUniversalLife: &IndexedUniversalLife{UL: &UniversalLife{}, Indexed: &FixedIndexedAnnuity{Strategies: []FIAStrategy{idx}}},
		PolicyLoans: &PolicyLoans{CollateralFrom: ChargeFixedFirst}}
	const want = "policy_loans.collateral_from fixed_first takes the loans' collateral from the fixed strategy first, and indexed_universal_life.strategies has no strategy with method fixed"
	if err := b.validate(); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err %v, want mention of %q", err, want)
	}
	b.IndexedUniversalLife.Indexed.Strategies = append(b.IndexedUniversalLife.Indexed.Strategies, FIAStrategy{Name: "FIX", Method: FIAFixed})
	if err := b.validate(); err != nil && strings.Contains(err.Error(), "collateral_from") {
		t.Errorf("with a fixed strategy: %v", err)
	}
}
