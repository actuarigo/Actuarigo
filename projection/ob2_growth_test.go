package projection

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// OB2 Part 1: a strategy crediting its option budget credits the budget
// grown over the term at the interest rate scenario's rate for the term's
// length. Each test runs on both products, on the fixtures' bases
// (renewalBasis) with their interest rate scenarios replaced by the test's.

// ob2Products are the two products holding index strategies.
var ob2Products = []string{"fia", "iul"}

// ob2Rates writes an interest rate scenario file of the tenors (labels),
// each scenario's rates level in every month (levels[k][j]: scenario k+1,
// tenor j), and returns its layout's path. Three scenarios, as the
// fixtures' index scenarios have (the last given repeats).
func ob2Rates(t *testing.T, tenors []string, levels [][]float64) string {
	t.Helper()
	for len(levels) < 3 {
		levels = append(levels, levels[len(levels)-1])
	}
	dir := t.TempDir()
	var layout strings.Builder
	layout.WriteString("name: OB2 test rates\nfile:\n  path: rates.csv\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n")
	for _, x := range tenors {
		fmt.Fprintf(&layout, "  - {tenor: %s, column: %s}\n", x, x)
	}
	var csv strings.Builder
	csv.WriteString("scenario,time," + strings.Join(tenors, ",") + "\n")
	for k, row := range levels {
		fmt.Fprintf(&csv, "%d,0", k+1)
		for _, r := range row {
			fmt.Fprintf(&csv, ",%v", r)
		}
		csv.WriteString("\n")
	}
	os.WriteFile(filepath.Join(dir, "rates.csv"), []byte(csv.String()), 0o644)
	path := filepath.Join(dir, "rates.yaml")
	os.WriteFile(path, []byte(layout.String()), 0o644)
	return path
}

// ob2Basis is product's fixture basis on scenario n of the rates file at
// rates (ob2Rates; "" keeps the fixture's), with strategies added at the
// head of its list.
func ob2Basis(t *testing.T, product string, n int, rates, strategies string) *assumptions.Basis {
	t.Helper()
	fixture := map[string]string{"fia": "liability_assumptions_fia.yaml", "iul": "liability_assumptions_iul.yaml"}[product]
	raw, err := os.ReadFile(filepath.Join("../testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	tables, _ := filepath.Abs("../tables")
	r := []string{"../tables/", tables + "/", "  strategies:\n", "  strategies:\n" + strategies}
	for _, f := range []string{"interest_scenarios_3.yaml", "index_scenarios.yaml", "ul_coi_select_ultimate.csv", "ul_sc_per_1000.csv", "ulsg_coi.csv"} {
		r = append(r, " "+f, " "+filepath.Join(td, f))
	}
	path := filepath.Join(t.TempDir(), fixture)
	if err := os.WriteFile(path, []byte(strings.NewReplacer(r...).Replace(string(raw))), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fixtureOptions(t, path)
	if rates != "" { // the projection's file in place of the fixture's
		r, err := scenarios.LoadInterestRates(rates)
		if err != nil {
			t.Fatal(err)
		}
		opts.InterestRates = &r
	}
	b, err := assumptions.LoadBasisWith(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	onScenario(b, n)
	return b
}

// ob2NoRates takes the interest rate scenarios out of a loaded basis (the
// fixtures' fixed strategies read them, but the test's record holds none).
func ob2NoRates(b *assumptions.Basis) {
	if b.FixedIndexedAnnuity != nil {
		b.FixedIndexedAnnuity.InterestRates = nil
		return
	}
	b.IndexedUniversalLife.UL.InterestRates, b.IndexedUniversalLife.Indexed.InterestRates = nil, nil
}

// ob2Project projects renewalPoint (a new sale, or dur months after issue)
// of product on b for months and returns its first strategy's flows and
// the whole result.
func ob2Project(t *testing.T, product string, b *assumptions.Basis, mp ModelPoint, months int) (*FIAStrategyFlows, Result) {
	t.Helper()
	r, err := Project(mp, b, renewalConfig(map[string]string{"fia": ProductFIA, "iul": ProductIUL}[product], months))
	if err != nil {
		t.Fatalf("%s: %v", product, err)
	}
	return &r.Flows.FIA.Strategies[0], r
}

// The OB2 strategies: the one-year rate less 0.0100, and a typed budget
// of 0.0300 (term months given).
const (
	ob2RateBudget  = "    - name: RENEW\n      method: specified\n      term_months: 12\n      renewal:\n        budget: {rate: {tenor: 1y, spread: -0.0100}}\n"
	ob2TypedBudget = "    - name: RENEW\n      method: specified\n      term_months: %d\n      option_budget_pct_by_policy_year: [0.0300]\n      renewal:\n        budget: specified\n"
)

// Growth, closed form: a 12-month term, a level scenario with the one-year
// rate at 0.0400, the budget the one-year rate less 0.0100: budget 0.0300,
// credit 0.0300 × 1.04 = 0.0312 at each term end; the option budget column
// reports the budget, 0.0300 × the value at the term's start.
func TestBudgetGrowthClosedForm(t *testing.T) {
	rates := ob2Rates(t, []string{"1y", "5y"}, [][]float64{{0.04, 0.04}})
	for _, product := range ob2Products {
		sf, _ := ob2Project(t, product, ob2Basis(t, product, 1, rates, ob2RateBudget), renewalPoint(product, 0, nil), 24)
		for _, end := range []int{11, 23} {
			if !near(sf.CreditedRate[end], 0.0312, 1e-12) {
				t.Errorf("%s: month %d credited %v, want 0.0312", product, end, sf.CreditedRate[end])
			}
		}
		if base := sf.OptionBudget[12] / 0.03; !near(sf.AV[11], base, 1e-6*base) && product == "fia" {
			t.Errorf("%s: option budget %v at month 12 is not 0.0300 × the value then, %v", product, sf.OptionBudget[12], sf.AV[11])
		}
		if sf.OptionBudget[0] <= 0 || sf.OptionBudget[12] <= 0 {
			t.Errorf("%s: option budget %v, %v at the term starts", product, sf.OptionBudget[0], sf.OptionBudget[12])
		}
	}
}

// Growth follows the scenario: one-year rates of 0.0300 and 0.0600 give
// budgets of 0.0200 and 0.0500, credited 0.0200 × 1.03 = 0.0206 and
// 0.0500 × 1.06 = 0.0530.
func TestBudgetGrowthFollowsScenario(t *testing.T) {
	rates := ob2Rates(t, []string{"1y", "5y"}, [][]float64{{0.03, 0.03}, {0.06, 0.06}})
	for _, product := range ob2Products {
		for n, want := range map[int]float64{1: 0.0206, 2: 0.0530} {
			sf, _ := ob2Project(t, product, ob2Basis(t, product, n, rates, ob2RateBudget), renewalPoint(product, 0, nil), 12)
			if !near(sf.CreditedRate[11], want, 1e-12) {
				t.Errorf("%s scenario %d: credited %v, want %v", product, n, sf.CreditedRate[11], want)
			}
		}
	}
}

// Growth with a typed budget: budget: specified at 0.0300, the one-year
// rate 0.0400: credit 0.0312. The block now reads the interest rate
// scenarios (readsInterestScenario).
func TestBudgetGrowthTypedBudget(t *testing.T) {
	rates := ob2Rates(t, []string{"1y", "5y"}, [][]float64{{0.04, 0.04}})
	for _, product := range ob2Products {
		b := ob2Basis(t, product, 1, rates, fmt.Sprintf(ob2TypedBudget, 12))
		sf, _ := ob2Project(t, product, b, renewalPoint(product, 0, nil), 12)
		if !near(sf.CreditedRate[11], 0.0312, 1e-12) {
			t.Errorf("%s: credited %v, want 0.0312", product, sf.CreditedRate[11])
		}
		if !b.ReadsScenario() {
			t.Errorf("%s: a strategy crediting a typed budget reads the interest rate scenario", product)
		}
	}
}

// No column of the term's length: a 36-month term on a file with 1-year
// and 5-year columns at 0.0300 and 0.0500 grows at the rate between them,
// 0.0300 + 24/48 × 0.0200 = 0.0400: credit 0.0300 × 1.04^3 = 0.033745920.
func TestBudgetGrowthBetweenColumns(t *testing.T) {
	rates := ob2Rates(t, []string{"1y", "5y"}, [][]float64{{0.03, 0.05}})
	want := 0.03 * math.Pow(1.04, 3)
	for _, product := range ob2Products {
		sf, _ := ob2Project(t, product, ob2Basis(t, product, 1, rates, fmt.Sprintf(ob2TypedBudget, 36)), renewalPoint(product, 0, nil), 36)
		if !near(sf.CreditedRate[35], want, 1e-12) || !near(want, 0.03374592, 1e-12) {
			t.Errorf("%s: credited %v, want %v", product, sf.CreditedRate[35], want)
		}
	}
}

// Term outside the columns: a 12-month term on a file whose shortest
// column is 5 years (0.0500, then 0.0700 at 10 years) grows at the 5-year
// rate: 0.0300 × 1.05 = 0.0315.
func TestBudgetGrowthOutsideColumns(t *testing.T) {
	rates := ob2Rates(t, []string{"5y", "10y"}, [][]float64{{0.05, 0.07}})
	for _, product := range ob2Products {
		sf, _ := ob2Project(t, product, ob2Basis(t, product, 1, rates, fmt.Sprintf(ob2TypedBudget, 12)), renewalPoint(product, 0, nil), 12)
		if !near(sf.CreditedRate[11], 0.0315, 1e-12) {
			t.Errorf("%s: credited %v, want 0.0315", product, sf.CreditedRate[11])
		}
	}
}

// No interest rate scenarios: no growth, the credit is the budget, 0.0300,
// and the run completes.
func TestBudgetGrowthNoScenarios(t *testing.T) {
	for _, product := range ob2Products {
		b := ob2Basis(t, product, 1, "", fmt.Sprintf(ob2TypedBudget, 12))
		ob2NoRates(b)
		sf, _ := ob2Project(t, product, b, renewalPoint(product, 0, nil), 24)
		if !near(sf.CreditedRate[11], 0.03, 1e-15) || !near(sf.CreditedRate[23], 0.03, 1e-15) {
			t.Errorf("%s: credited %v, %v; want the budget 0.0300", product, sf.CreditedRate[11], sf.CreditedRate[23])
		}
	}
}

// The term in progress at the projection start (six months in): the growth
// rate read at the projection start (0.0400: credit 0.0312); a record's
// current rate, 0.0700, replaces the whole credit.
func TestBudgetGrowthTermInProgress(t *testing.T) {
	rates := ob2Rates(t, []string{"1y", "5y"}, [][]float64{{0.04, 0.04}})
	current := 0.07
	for _, product := range ob2Products {
		b := ob2Basis(t, product, 1, rates, ob2RateBudget)
		for _, c := range []struct {
			current *float64
			want    float64
		}{{nil, 0.0312}, {&current, 0.07}} {
			sf, _ := ob2Project(t, product, b, renewalPoint(product, 18, c.current), 24)
			if !near(sf.CreditedRate[5], c.want, 1e-12) || !near(sf.CreditedRate[17], 0.0312, 1e-12) {
				t.Errorf("%s current %v: credited %v then %v; want %v then 0.0312", product, c.current, sf.CreditedRate[5], sf.CreditedRate[17], c.want)
			}
		}
	}
}
