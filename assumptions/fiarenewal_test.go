package assumptions

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// renewalFixture is the FIA fixture with its paths made absolute, and
// file, the fixture to start from.
func renewalFixture(t *testing.T, file string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("../testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	tables, _ := filepath.Abs("../tables")
	return strings.NewReplacer("../tables/", tables+"/", " interest_scenarios_3.yaml", " "+filepath.Join(td, "interest_scenarios_3.yaml"),
		" index_scenarios.yaml", " "+filepath.Join(td, "index_scenarios.yaml")).Replace(string(raw))
}

// loadWithStrategy loads text with strategy (YAML list items) added at the
// head of its strategy list.
func loadWithStrategy(t *testing.T, text, strategy string) (*Basis, error) {
	t.Helper()
	if !strings.Contains(text, "  strategies:\n") {
		t.Fatal("fixture has no strategies")
	}
	path := filepath.Join(t.TempDir(), "fia.yaml")
	os.WriteFile(path, []byte(strings.Replace(text, "  strategies:\n", "  strategies:\n"+strategy, 1)), 0o644)
	return loadFixture(t, path)
}

const renewalCap = `    - name: RENEW
      method: cap
      term_months: 12
      index: SP500
      cap_by_policy_year: [0.08]
      option_budget_pct_by_policy_year: [0.035]
      renewal:
        solve: cap
        guaranteed: 0.01
        budget: specified
        pricing: {volatility: 0.17, risk_free: {tenor: 5y}}
`

// A renewal loads with the strategy: solve one value, the other keys
// varying by policy; a budget other than specified needs no
// option_budget_pct_by_policy_year.
func TestLoadRenewal(t *testing.T) {
	text := renewalFixture(t, "liability_assumptions_fia.yaml")
	s := strings.NewReplacer("guaranteed: 0.01", "guaranteed: [{sex: female, value: 0.02}, {value: 0.01}]",
		"budget: specified", "budget: {earned_rate: {tenor: 5y, spread: 0.0125}, target_spread: 0.0225}\n        limit: 0.20",
		"      option_budget_pct_by_policy_year: [0.035]\n", "").Replace(renewalCap)
	b, err := loadWithStrategy(t, text, s)
	if err != nil {
		t.Fatal(err)
	}
	if !b.ReadsScenario() {
		t.Error("a renewal reading a tenor reads the interest rate scenario")
	}
	for _, c := range []struct {
		sex        Sex
		guaranteed float64
	}{{Female, 0.02}, {Male, 0.01}} {
		pb, err := b.For(Policy{Sex: c.sex, IssueAge: 60})
		if err != nil {
			t.Fatal(err)
		}
		r, _ := pb.FixedIndexedAnnuity.Strategy("RENEW")
		p := r.Renewal
		if p == nil || p.Solve != SolveCap || p.Guaranteed != c.guaranteed || p.Limit == nil || *p.Limit != 0.20 || p.Volatility != 0.17 || p.DividendYield != 0 ||
			p.RiskFree.Tenor != "5y" || p.Budget.Source != BudgetEarnedRate || p.Budget.Rate.Spread != 0.0125 || p.Budget.TargetSpread != 0.0225 {
			t.Errorf("%v: %+v", c.sex, p)
		}
		if other, _ := pb.FixedIndexedAnnuity.Strategy("SP500_CAP"); other.Renewal != nil {
			t.Error("a strategy without renewal has none")
		}
	}
}

// A fixed strategy's declared rate takes an earned rate less a target
// spread, as one rate source; a shadow account's credited rate does not.
func TestLoadEarnedDeclaredRate(t *testing.T) {
	text := renewalFixture(t, "liability_assumptions_fia.yaml")
	b, err := loadWithStrategy(t, text, "    - name: EARNED\n      method: fixed\n      declared_rate_by_policy_year: {earned_rate: {tenor: 5y, spread: 0.01}, target_spread: 0.02}\n")
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := b.For(Policy{Sex: Female, IssueAge: 60})
	s, _ := pb.FixedIndexedAnnuity.Strategy("EARNED")
	d := s.DeclaredRate
	if d.Source == nil || d.Source.Tenor != "5y" || d.Source.Scalar != 1 || d.Source.Spread != 0.01-0.02 {
		t.Fatalf("declared %+v", d.Source)
	}
	earned := scenarios.RateSource{Tenor: "5y", Scalar: 1, Spread: 0.01}
	if got := (EarnedRate{Rate: earned}).Source(); got != earned {
		t.Errorf("no target spread: %+v", got)
	}
	if got := (EarnedRate{Rate: scenarios.RateSource{Rate: 0.05, Scalar: 1}, TargetSpread: 0.02}).Source(); math.Abs(got.Rate-0.03) > 1e-15 || got.Tenor != "" {
		t.Errorf("a specified earned rate: %+v", got)
	}
}

// A guarantee and a limit that both vary are checked for each policy.
func TestRenewalSidesByPolicy(t *testing.T) {
	text := renewalFixture(t, "liability_assumptions_fia.yaml")
	s := strings.Replace(renewalCap, "guaranteed: 0.01", "guaranteed: [{sex: female, value: 0.10}, {value: 0.01}]\n        limit: [{issue_age: [0, 59], value: 0.05}, {value: 0.20}]", 1)
	b, err := loadWithStrategy(t, text, s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.For(Policy{Sex: Female, IssueAge: 60}); err != nil {
		t.Errorf("0.10 within 0.20: %v", err)
	}
	if _, err := b.For(Policy{Sex: Female, IssueAge: 50}); err == nil || !strings.Contains(err.Error(), "strategies (RENEW).renewal: guaranteed 0.1 is above limit 0.05") {
		t.Errorf("0.10 above 0.05: %v", err)
	}
}

func TestLoadRenewalRejected(t *testing.T) {
	text := renewalFixture(t, "liability_assumptions_fia.yaml")
	starter := renewalFixture(t, "starter_fia.yaml") // no interest rate scenarios
	r := func(pairs ...string) string { return strings.NewReplacer(pairs...).Replace(renewalCap) }
	for _, c := range []struct {
		text, strategy, want string
	}{
		{text, r("method: cap", "method: trigger", "      cap_by_policy_year: [0.08]\n", "      trigger_rate_by_policy_year: [0.05]\n"),
			"(RENEW).renewal applies to method: cap, participation, spread or specified only; this one is method: trigger"},
		{text, r("method: cap", "method: participation", "      cap_by_policy_year: [0.08]\n", "      participation: 0.5\n"),
			"(RENEW).renewal: solve cap needs the strategy's cap_by_policy_year"},
		{text, r("solve: cap", "solve: spread"), "(RENEW).renewal: solve spread needs the strategy's spread or spread_by_policy_year"},
		{text, r("solve: cap", "solve: floor"), `(RENEW).renewal.solve "floor" must be cap, participation or spread`},
		{text, r("guaranteed: 0.01", "guaranteed: 0.10\n        limit: 0.05"), "(RENEW).renewal: guaranteed 0.1 is above limit 0.05"},
		{text, r("solve: cap", "solve: spread", "      cap_by_policy_year: [0.08]\n", "      cap_by_policy_year: [0.08]\n      spread: 0.01\n", "guaranteed: 0.01", "guaranteed: 0.01\n        limit: 0.02"),
			"(RENEW).renewal: guaranteed 0.01 is below limit 0.02"},
		{text, r("guaranteed: 0.01", "guaranteed: [{sex: female, value: 0.10}, {value: 0.01}]\n        limit: 0.05"), "(RENEW).renewal: guaranteed 0.1 is above limit 0.05"},
		{text, r("      option_budget_pct_by_policy_year: [0.035]\n", ""), "(RENEW).renewal: budget: specified reads the strategy's option_budget_pct_by_policy_year: give it"},
		{text, r("budget: specified", "budget: {rate: {tenor: 5y}}"), "(RENEW): option_budget_pct_by_policy_year is not read: renewal.budget gives the budget"},
		{text, r("budget: specified", "budget: earned"), `budget "earned": give specified, {earned_rate: <rate source> or portfolio, target_spread: x} or {rate: <rate source>}`},
		{text, r("budget: specified", "budget: {rate: {tenor: 7y}}", "      option_budget_pct_by_policy_year: [0.035]\n", ""), "(RENEW).renewal.budget.rate: tenor 7y is not in"},
		{starter, r("index: SP500\n", "index: SP500\n"), "(RENEW).renewal.pricing.risk_free reads a tenor, so give projection.scenarios.interest"},
		{starter, r("risk_free: {tenor: 5y}", "risk_free: {rate: 0.04}", "budget: specified", "budget: {rate: {tenor: 1y}}", "      option_budget_pct_by_policy_year: [0.035]\n", ""),
			"(RENEW).renewal.budget.rate reads a tenor, so give projection.scenarios.interest"},
		{text, r("volatility: 0.17", "volatility: 0"), "(RENEW).renewal.pricing.volatility = 0 must be"},
		{text, r("volatility: 0.17", "volatility: 0.17, dividend_yield: -0.01"),
			"(RENEW).renewal.pricing.dividend_yield = -0.01 must not be negative (it prices the options only; index.dividend_yield is the other one"},
		{text, r("guaranteed: 0.01", "guaranteed: 0.01\n        limit: -0.01"), "(RENEW).renewal.limit -0.01 is below the floor 0: a cap's limit must be at least the floor"},
		{text, r("index: SP500\n", "index: {name: SP500, dividend_yield: -0.01}\n"), "index.dividend_yield = -0.01 must not be negative (it lowers a total-return index's projected return; renewal.pricing.dividend_yield"},
		{text, r("        solve: cap\n", "        solve: cap\n        extra: 1\n"), `unknown field "extra"`},
	} {
		_, err := loadWithStrategy(t, c.text, c.strategy)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
}
