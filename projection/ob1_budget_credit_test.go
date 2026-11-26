package projection

import (
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// OB1: a specified strategy crediting its option budget.

// budgetRates are four level scenarios of a one-year rate: 5%, 3%, 6% and
// 0.5%.
func budgetRates() *scenarios.InterestRates {
	return &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "1y", Months: 12}},
		Scenarios: []scenarios.Scenario{{Number: 1, Rates: [][]float64{{0.05}}}, {Number: 2, Rates: [][]float64{{0.03}}},
			{Number: 3, Rates: [][]float64{{0.06}}}, {Number: 4, Rates: [][]float64{{0.005}}}}, LayoutFile: "rates.yaml"}
}

// budgetStrategy reads a strategy from YAML through the loader's own
// strategy reader.
func budgetStrategy(t *testing.T, yaml string) assumptions.FIAStrategy {
	t.Helper()
	s, err := assumptions.ReadStrategy([]byte(yaml), "strategies[0]")
	if err != nil {
		t.Fatal(err)
	}
	return *s
}

const budgetOneYear = `name: BUDGET
method: specified
term_months: 12
renewal:
  budget: {rate: {tenor: 1y, spread: -0.0100}}
`

// budgetBasis is the FIA test basis (no deaths, lapses, withdrawals or
// fees) holding s alone, on scenario n of budgetRates.
func budgetBasis(t *testing.T, n int, s assumptions.FIAStrategy) *assumptions.Basis {
	t.Helper()
	b := fiaTestBasis(t, 0, 0, s)
	b.FixedIndexedAnnuity.InterestRates = budgetRates()
	b.FixedIndexedAnnuity.Scenario = n
	return b
}

// projectBudget projects one contract holding BUDGET with value 1000, dur
// months after issue, for months.
func projectBudget(t *testing.T, b *assumptions.Basis, dur, months int, current *float64) *FIAStrategyFlows {
	t.Helper()
	mp := fiaPoint("p", dur, []string{"BUDGET"}, []float64{1000})
	mp.PolicyCount = 1
	if current != nil {
		mp.FIA.CurrentRates = []*float64{current}
	}
	r := projectFIAPoint(t, b, mp, months)
	return &r.Flows.FIA.Strategies[0]
}

// Closed form: one contract at an anniversary, a 12-month term, the budget
// the scenario's one-year rate less 0.0100 on a level 0.0500: each term's
// budget is 0.0400, credited grown over the term at the one-year rate (OB2):
// 0.0400 × 1.05 = 0.0420, so the account value of 1000 is 1042 after one
// term, 1085.764 after two and 1131.366088 after three (1000 × 1.042^k); the
// option budget column is the budget, not the credit, × the account value
// at each term start (40, 41.68, 43.43056).
func TestBudgetCreditClosedForm(t *testing.T) {
	sf := projectBudget(t, budgetBasis(t, 1, budgetStrategy(t, budgetOneYear)), 12, 36, nil)
	for k, want := range []float64{1042, 1085.764, 1131.366088} {
		end := 12*(k+1) - 1
		if !near(sf.CreditedRate[end], 0.042, 1e-12) || !near(sf.AV[end], want, 1e-9) {
			t.Errorf("term %d: credited %v, account value %v; want 0.042, %v", k+1, sf.CreditedRate[end], sf.AV[end], want)
		}
		if budget := []float64{40, 41.68, 43.43056}[k]; !near(sf.OptionBudget[12*k], budget, 1e-9) {
			t.Errorf("term %d: option budget %v, want %v", k+1, sf.OptionBudget[12*k], budget)
		}
	}
	for m, x := range sf.OptionBudget {
		if m%12 != 0 && x != 0 {
			t.Errorf("month %d: option budget %v away from a term start", m, x)
		}
	}
	if sf.Renewal != nil {
		t.Error("a strategy crediting its budget solves nothing, so it has no solved terms")
	}
}

// The credit follows the scenario: 0.0300 and 0.0600 give budgets of 0.0200
// and 0.0500, credited grown over the term (OB2) as 0.0200 × 1.03 = 0.0206
// and 0.0500 × 1.06 = 0.0530; 0.0050 gives a budget of −0.0050, floored at 0, and the credit is
// the strategy's floor, 0.0010 (or 0 with a floor of 0).
func TestBudgetCreditFollowsScenario(t *testing.T) {
	floored := budgetStrategy(t, budgetOneYear+"floor: 0.0010\n")
	for _, c := range []struct {
		n    int
		s    assumptions.FIAStrategy
		want float64
	}{{2, budgetStrategy(t, budgetOneYear), 0.0206}, {3, budgetStrategy(t, budgetOneYear), 0.053}, {4, budgetStrategy(t, budgetOneYear), 0}, {4, floored, 0.001}} {
		sf := projectBudget(t, budgetBasis(t, c.n, c.s), 12, 24, nil)
		if !near(sf.CreditedRate[11], c.want, 1e-12) || !near(sf.CreditedRate[23], c.want, 1e-12) {
			t.Errorf("scenario %d, floor %v: credited %v, %v; want %v", c.n, c.s.Floor, sf.CreditedRate[11], sf.CreditedRate[23], c.want)
		}
		if c.n == 4 && sf.OptionBudget[0] != 0 {
			t.Errorf("scenario 4: the budget is floored at 0, got %v", sf.OptionBudget[0])
		}
	}
}

// budget: specified reads option_budget_pct_by_policy_year by the policy
// year the term starts in: 0.03 for policy year 1, 0.025 after, each grown
// over the term at the scenario's one-year rate, 0.05 (OB2, a typed budget
// too): credits 0.0315 then 0.02625. A multiplier applies after, as to a
// specified credit: 2 × 0.0315 = 0.063.
func TestBudgetCreditSpecified(t *testing.T) {
	s := budgetStrategy(t, `name: BUDGET
method: specified
term_months: 12
option_budget_pct_by_policy_year: [0.03, 0.025]
renewal:
  budget: specified
`)
	sf := projectBudget(t, budgetBasis(t, 1, s), 0, 36, nil)
	for k, want := range []float64{0.0315, 0.02625, 0.02625} {
		if got := sf.CreditedRate[12*k+11]; !near(got, want, 1e-12) {
			t.Errorf("term starting in policy year %d: credited %v, want %v", k+1, got, want)
		}
	}
	// No schedule: its blank, a budget of 0, credits the floor.
	blank := budgetStrategy(t, "name: BUDGET\nmethod: specified\nterm_months: 12\nfloor: 0.001\nrenewal:\n  budget: specified\n")
	if sf := projectBudget(t, budgetBasis(t, 1, blank), 0, 12, nil); !near(sf.CreditedRate[11], 0.001, 1e-12) || sf.OptionBudget[0] != 0 {
		t.Errorf("no schedule: credited %v, budget %v; want the floor 0.001 and 0", sf.CreditedRate[11], sf.OptionBudget[0])
	}
	s.CreditMultiplier = assumptions.Flat([]float64{2})
	sf = projectBudget(t, budgetBasis(t, 1, s), 0, 12, nil)
	if !near(sf.CreditedRate[11], 0.063, 1e-12) {
		t.Errorf("multiplied: credited %v, want 0.063", sf.CreditedRate[11])
	}
}

// The term in progress at the projection start (six months into a term):
// the record's current rate when it gives one, else the budget read at the
// projection start (scenario 3: 0.05), grown at the one-year rate read
// there too (OB2): 0.05 × 1.06 = 0.053; the next term reads its own start.
// The option budget column stays the budget, 0.05.
func TestBudgetCreditTermInProgress(t *testing.T) {
	b := budgetBasis(t, 3, budgetStrategy(t, budgetOneYear))
	current := 0.07
	for _, c := range []struct {
		current *float64
		want    float64
	}{{nil, 0.053}, {&current, 0.07}} {
		sf := projectBudget(t, b, 18, 24, c.current)
		if !near(sf.CreditedRate[5], c.want, 1e-12) || !near(sf.CreditedRate[17], 0.053, 1e-12) {
			t.Errorf("current %v: credited %v then %v; want %v then 0.053", c.current, sf.CreditedRate[5], sf.CreditedRate[17], c.want)
		}
		if sf.OptionBudget[0] != 0 || !near(sf.OptionBudget[6], 0.05*sf.AV[5], 1e-9) {
			t.Errorf("current %v: option budget %v at the start, %v at the next term (want %v)", c.current, sf.OptionBudget[0], sf.OptionBudget[6], 0.05*sf.AV[5])
		}
	}
}

// The strategy reads no index: the basis has no index scenarios and it
// runs; a cap strategy on a named index without them still fails.
func TestBudgetCreditNoIndex(t *testing.T) {
	b := budgetBasis(t, 1, budgetStrategy(t, budgetOneYear))
	if b.FixedIndexedAnnuity.IndexLevels != nil {
		t.Fatal("the test basis has index scenarios")
	}
	projectBudget(t, b, 12, 12, nil)
	cp := budgetStrategy(t, "name: BUDGET\nmethod: cap\nterm_months: 12\nindex: SP500\ncap_by_policy_year: [0.08]\noption_budget_pct_by_policy_year: [0.03]\n")
	mp := fiaPoint("p", 12, []string{"BUDGET"}, []float64{1000})
	if _, err := Project(mp, budgetBasis(t, 1, cp), Config{Product: ProductFIA, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "no index scenarios") {
		t.Errorf("a cap strategy on a named index with no index scenarios: %v", err)
	}
}

// Indexed universal life holds the same strategies through the same loader
// and crediting: on scenario 2 (5% to month 11, 7% after) a new sale's
// terms' budgets are 0.04, then 0.06, credited grown over the term (OB2):
// 0.04 × 1.05 = 0.042, then 0.06 × 1.07 = 0.0642, on an IUL as on an FIA.
func TestBudgetCreditIUL(t *testing.T) {
	strategy := "    - name: RENEW\n      method: specified\n      term_months: 12\n      renewal:\n        budget: {rate: {tenor: 5y, spread: -0.01}}\n"
	for _, product := range []string{"fia", "iul"} {
		b := renewalBasis(t, product, 2, strategy)
		r, err := Project(renewalPoint(product, 0, nil), b, renewalConfig(map[string]string{"fia": ProductFIA, "iul": ProductIUL}[product], 24))
		if err != nil {
			t.Fatalf("%s: %v", product, err)
		}
		sf := &r.Flows.FIA.Strategies[0]
		if !near(sf.CreditedRate[11], 0.042, 1e-12) || !near(sf.CreditedRate[23], 0.0642, 1e-12) {
			t.Errorf("%s: credited %v then %v, want 0.042 then 0.0642", product, sf.CreditedRate[11], sf.CreditedRate[23])
		}
	}
}

// A rolled record of a strategy crediting its budget carries the term in
// progress's credit as its current rate (0.04 × 1.05 = 0.042, read at the term's start on
// scenario 2), whether the term began in the projection or before it, and
// the rolled record credits what the base does from the roll on.
func TestBudgetCreditRolled(t *testing.T) {
	strategy := "    - name: RENEW\n      method: specified\n      term_months: 12\n      renewal:\n        budget: {rate: {tenor: 5y, spread: -0.01}}\n"
	b := renewalBasis(t, "fia", 2, strategy)
	const at = 3
	for _, dur := range []int{12, 18} {
		e, err := NewEngine(b, renewalConfig(ProductFIA, 30))
		if err != nil {
			t.Fatal(err)
		}
		roll, err := e.ForRoll(at)
		if err != nil {
			t.Fatal(err)
		}
		mp := renewalPoint("fia", dur, nil)
		mp.IssueDate = time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC).AddDate(0, -dur, 0)
		res, err := roll.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		records, err := e.RollRecord(&res.ModelPoint, &res, at)
		if err != nil {
			t.Fatal(err)
		}
		if len(records) == 0 || len(records[0].FIA.CurrentRates) == 0 {
			t.Fatalf("dur %d: rolled %d records, %+v", dur, len(records), records)
		}
		rate := records[0].FIA.CurrentRates[0]
		if rate == nil || !near(*rate, 0.042, 1e-12) {
			t.Fatalf("dur %d: rolled current rate %v, want 0.042", dur, *rate)
		}
		sub, err := e.Rolled(at)
		if err != nil {
			t.Fatal(err)
		}
		rolled, err := sub.Project(records[0])
		if err != nil {
			t.Fatal(err)
		}
		base, got := res.Flows.FIA.Strategies[0].CreditedRate, rolled.Flows.FIA.Strategies[0].CreditedRate
		for m := at; m < len(base); m++ {
			if !near(got[m-at], base[m], 1e-12) {
				t.Errorf("dur %d: month %d credited %v rolled, %v in the base", dur, m, got[m-at], base[m])
			}
		}
	}
}
