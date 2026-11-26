package assumptions

import (
	"strings"
	"testing"
)

// earned_rate: portfolio loads as the asset pool's earned rate less the
// target spread, on a fixed strategy's declared rate and a renewal's
// budget (SPEC_C2a); the basis reports it reads the portfolio.
func TestLoadEarnedPortfolio(t *testing.T) {
	text := renewalFixture(t, "liability_assumptions_fia.yaml")
	s := strings.NewReplacer("budget: specified", "budget: {earned_rate: portfolio, target_spread: 0.0225}",
		"      option_budget_pct_by_policy_year: [0.035]\n", "").Replace(renewalCap) +
		"    - name: PORT_FIXED\n      method: fixed\n      declared_rate_by_policy_year: {earned_rate: portfolio, target_spread: 0.01}\n"
	b, err := loadWithStrategy(t, text, s)
	if err != nil {
		t.Fatal(err)
	}
	if !b.ReadsPortfolio() {
		t.Error("the basis reads the portfolio")
	}
	f := b.FixedIndexedAnnuity
	renew, fixed := f.Strategies[0], f.Strategies[1]
	if renew.Name != "RENEW" || fixed.Name != "PORT_FIXED" {
		t.Fatalf("strategies %s, %s", renew.Name, fixed.Name)
	}
	budget := renew.Renewal.Budget.Values()[0]
	if budget.Source != BudgetEarnedRate || !budget.Rate.Portfolio || budget.Rate.Scalar != 1 || budget.TargetSpread != 0.0225 {
		t.Errorf("budget: %+v", budget)
	}
	d := fixed.DeclaredRate.Values()[0]
	if d.Source == nil || !d.Source.Portfolio || d.Source.Scalar != 1 || d.Source.Spread != -0.01 || d.Source.ReadsScenario() {
		t.Errorf("declared rate: %+v", d.Source)
	}
	plain, err := loadWithStrategy(t, text, "")
	if err != nil {
		t.Fatal(err)
	}
	if plain.ReadsPortfolio() {
		t.Error("the fixture alone reads no portfolio")
	}
}

// portfolio is an earned rate only: refused as a rate, a risk-free rate
// and a shadow account's credited rate, and any other word is refused.
func TestLoadEarnedPortfolioRejected(t *testing.T) {
	text := renewalFixture(t, "liability_assumptions_fia.yaml")
	r := func(pairs ...string) string {
		return strings.NewReplacer(append(pairs, "      option_budget_pct_by_policy_year: [0.035]\n", "")...).Replace(renewalCap)
	}
	for _, c := range []struct{ strategy, want string }{
		{r("budget: specified", "budget: {rate: portfolio}"), "(RENEW).renewal.budget.rate: portfolio is an earned rate (earned_rate: portfolio)"},
		{r("budget: specified", "budget: {earned_rate: portfolio, target_spread: 0.02}", "risk_free: {tenor: 5y}", "risk_free: portfolio"),
			"(RENEW).renewal.pricing.risk_free: portfolio is an earned rate"},
		{r("budget: specified", "budget: {earned_rate: assets, target_spread: 0.02}"), `"assets": give a rate (0.04), a rate source`},
	} {
		_, err := loadWithStrategy(t, text, c.strategy)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
}
