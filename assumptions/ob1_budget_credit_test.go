package assumptions

import (
	"strings"
	"testing"
)

// budgetCredit is a specified strategy crediting its option budget (OB1).
const budgetCredit = `    - name: BUDGET
      method: specified
      term_months: 12
      renewal:
        budget: {rate: {tenor: 5y, spread: -0.01}}
`

// A specified strategy takes renewal with budget alone: the strategy then
// credits its option budget, solving nothing, in each of the budget's
// forms; a blank budget is a budget of 0, and so is budget: specified with
// no option_budget_pct_by_policy_year (its blank: nothing is required).
func TestLoadBudgetCredit(t *testing.T) {
	text := renewalFixture(t, "liability_assumptions_fia.yaml")
	r := func(pairs ...string) string { return strings.NewReplacer(pairs...).Replace(budgetCredit) }
	for _, c := range []struct {
		name, strategy string
		source         BudgetSource
		readsScenario  bool
	}{
		{"rate", budgetCredit, BudgetRate, true},
		{"earned rate", r("budget: {rate: {tenor: 5y, spread: -0.01}}", "budget: {earned_rate: {tenor: 5y}, target_spread: 0.02}"), BudgetEarnedRate, true},
		{"specified", r("      renewal:\n", "      option_budget_pct_by_policy_year: [0.03, 0.025]\n      renewal:\n", "{rate: {tenor: 5y, spread: -0.01}}", "specified"), BudgetSpecified, false},
		{"specified, schedule blank", r("{rate: {tenor: 5y, spread: -0.01}}", "specified"), BudgetSpecified, false},
		{"blank", r("        budget: {rate: {tenor: 5y, spread: -0.01}}\n", "        budget:\n"), BudgetRate, false},
		{"empty renewal", r("      renewal:\n        budget: {rate: {tenor: 5y, spread: -0.01}}\n", "      renewal: {}\n"), BudgetRate, false},
	} {
		b, err := loadWithStrategy(t, text, c.strategy)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		fs := b.FixedIndexedAnnuity.Strategies[0]
		if !fs.CreditsBudget() || fs.Renewal.Solve != "" {
			t.Errorf("%s: credits the budget %v, solve %q", c.name, fs.CreditsBudget(), fs.Renewal.Solve)
		}
		if got := fs.Renewal.readsInterestScenario(); got != c.readsScenario {
			t.Errorf("%s: reads the interest scenario %v, want %v", c.name, got, c.readsScenario)
		}
		pb, err := b.For(Policy{Sex: Male, IssueAge: 60})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		s, _ := pb.FixedIndexedAnnuity.Strategy("BUDGET")
		if s.Renewal == nil || s.Renewal.Budget.Source != c.source {
			t.Errorf("%s: %+v", c.name, s.Renewal)
		}
		if c.name == "rate" && (s.Renewal.Budget.Rate.Tenor != "5y" || s.Renewal.Budget.Rate.Spread != -0.01) {
			t.Errorf("rate: %+v", s.Renewal.Budget.Rate)
		}
		if c.name == "blank" && (s.Renewal.Budget.Rate.ReadsScenario() || s.Renewal.Budget.Rate.Rate != 0) {
			t.Errorf("blank: a budget of 0, got %+v", s.Renewal.Budget.Rate)
		}
	}
	// Without renewal, a specified strategy is as before: it credits
	// credit_by_policy_year.
	b, err := loadWithStrategy(t, text, r("      renewal:\n        budget: {rate: {tenor: 5y, spread: -0.01}}\n", "      credit_by_policy_year: [0.03]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if s := b.FixedIndexedAnnuity.Strategies[0]; s.CreditsBudget() || s.Renewal != nil {
		t.Errorf("a specified strategy without renewal credits its credit: %+v", s.Renewal)
	}
}

// The errors of a specified strategy's renewal: every key but budget, the
// credit with it, and the budget's own rules as they are for a renewal.
func TestLoadBudgetCreditRejected(t *testing.T) {
	text := renewalFixture(t, "liability_assumptions_fia.yaml")
	starter := renewalFixture(t, "starter_fia.yaml") // no interest rate scenarios
	r := func(pairs ...string) string { return strings.NewReplacer(pairs...).Replace(budgetCredit) }
	for _, c := range []struct {
		text, strategy, want string
	}{
		{text, r("      renewal:\n", "      renewal:\n        solve: cap\n"), "(BUDGET).renewal: solve is not read: a specified strategy solves nothing"},
		{text, r("      renewal:\n", "      renewal:\n        guaranteed: 0.01\n"), "(BUDGET).renewal: guaranteed is not read: a specified strategy solves nothing"},
		{text, r("      renewal:\n", "      renewal:\n        limit: 0.2\n"), "(BUDGET).renewal: limit is not read: a specified strategy solves nothing"},
		{text, r("      renewal:\n", "      renewal:\n        pricing: {volatility: 0.17}\n"), "(BUDGET).renewal: pricing is not read: a specified strategy solves nothing"},
		{text, r("      renewal:\n", "      credit_by_policy_year: [0.03]\n      renewal:\n"),
			"(BUDGET): credit_by_policy_year is not read: renewal.budget gives the credit (the credit is the option budget"},
		{text, r("      renewal:\n", "      option_budget_pct_by_policy_year: [0.03]\n      renewal:\n"),
			"(BUDGET): option_budget_pct_by_policy_year is not read: renewal.budget gives the budget"},
		{text, r("tenor: 5y", "tenor: 7y"), "(BUDGET).renewal.budget.rate: tenor 7y is not in"},
		{starter, budgetCredit, "(BUDGET).renewal.budget.rate reads a tenor, so give projection.scenarios.interest"},
		{text, r("      renewal:\n", "      renewal:\n        extra: 1\n"), `unknown field "extra"`},
	} {
		_, err := loadWithStrategy(t, c.text, c.strategy)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
}
