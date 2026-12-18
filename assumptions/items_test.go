package assumptions

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fiaWith is the FIA fixture basis with old replaced by new, written beside
// extra files (name → text) in a temporary folder.
func fiaWith(t *testing.T, old, new string, extra map[string]string) string {
	t.Helper()
	raw, err := os.ReadFile("../testdata/liability_assumptions_fia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	tables, _ := filepath.Abs("../tables")
	text := strings.NewReplacer("../tables/", tables+"/", "interest_scenarios_3.yaml", filepath.Join(td, "interest_scenarios_3.yaml"),
		"index_scenarios.yaml", filepath.Join(td, "index_scenarios.yaml")).Replace(string(raw))
	if !strings.Contains(text, old) {
		t.Fatalf("the fixture has no %q", old)
	}
	text = strings.Replace(text, old, new, 1)
	dir := t.TempDir()
	for name, body := range extra {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "fia.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// strategyOf is a strategy resolved for p.
func strategyOf(t *testing.T, b *Basis, p Policy, name string) *PolicyFIAStrategy {
	t.Helper()
	pb, err := b.For(p)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := pb.FixedIndexedAnnuity.Strategy(name)
	if !ok {
		t.Fatalf("no strategy %s", name)
	}
	return s
}

// A strategy's numbers given per policy (UI03 items): read from the
// in-force file, a table or rules, each resolves for a policy to the
// strategy the same number gives flat.
func TestStrategyNumbersPerPolicy(t *testing.T) {
	const old = "      term_months: 12\n      index: {name: NDX, dividend_yield: 0.02}"
	flat, err := loadFixture(t, fiaWith(t, old, "      term_months: 24\n      index: {name: NDX, dividend_yield: 0.03}", nil))
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Sex: Female, IssueAge: 60, PlanCode: "A", Attrs: map[string]string{"ndx_term": "24", "ndx_yield": "0.03"}}
	want := strategyOf(t, flat, p, "NDX_CAP")
	for name, c := range map[string]struct {
		text  string
		extra map[string]string
	}{
		"in-force": {"      term_months: {from_inforce: ndx_term, default: 12}\n      index: {name: NDX, dividend_yield: {from_inforce: ndx_yield}}", nil},
		"table":    {"      term_months: {from_table: terms.csv}\n      index: {name: NDX, dividend_yield: 0.03}", map[string]string{"terms.csv": "plan_code,value\nA,24\nB,12\n"}},
		"rules":    {"      term_months:\n        - {plan: A, value: 24}\n        - {value: 12}\n      index: {name: NDX, dividend_yield: [{sex: female, value: 0.03}, {value: 0}]}", nil},
	} {
		b, err := loadFixture(t, fiaWith(t, old, c.text, c.extra))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, base := range b.FixedIndexedAnnuity.Strategies {
			if (base.Name == "NDX_CAP") != (base.PerPolicy != nil) {
				t.Fatalf("%s: %s reads per policy: %v", name, base.Name, base.PerPolicy != nil)
			}
		}
		got := strategyOf(t, b, p, "NDX_CAP")
		if got.TermMonths != want.TermMonths || got.IndexDividendYield != want.IndexDividendYield || !reflect.DeepEqual(got.Cap, want.Cap) {
			t.Errorf("%s: term %d yield %v, want %d %v", name, got.TermMonths, got.IndexDividendYield, want.TermMonths, want.IndexDividendYield)
		}
		if name != "in-force" {
			continue
		}
		if names := b.Attributes(); !strings.Contains(strings.Join(names, ","), "ndx_term") {
			t.Errorf("the basis' attributes %v leave out ndx_term", names)
		}
		// A value the strategy's checks refuse is the policy's error.
		bad := Policy{Sex: Female, IssueAge: 60, Attrs: map[string]string{"ndx_term": "18", "ndx_yield": "0"}}
		if _, err := b.For(bad); err == nil || !strings.Contains(err.Error(), "multiple of 12") {
			t.Errorf("term 18: %v", err)
		}
	}
}

// The default premium allocation's shares per policy: from the in-force
// file and by rules, each as the same shares flat; shares not adding to 1
// are the policy's error.
func TestAllocationPerPolicy(t *testing.T) {
	const old = "  premium_type: single\n"
	flat, err := loadFixture(t, fiaWith(t, old, old+"  default_premium_allocation: {FIXED: 0.3, SP500_CAP: 0.7}\n", nil))
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Sex: Female, IssueAge: 60, Attrs: map[string]string{"fixed_share": "0.3"}}
	want, err := flat.For(p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadFixture(t, fiaWith(t, old, old+"  default_premium_allocation: {FIXED: {from_inforce: fixed_share}, SP500_CAP: [{sex: female, value: 0.7}, {value: 0.5}]}\n", nil))
	if err != nil {
		t.Fatal(err)
	}
	if b.FixedIndexedAnnuity.AllocationPerPolicy == nil {
		t.Fatal("no shares per policy")
	}
	got, err := b.For(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.FixedIndexedAnnuity.DefaultPremiumAllocation, want.FixedIndexedAnnuity.DefaultPremiumAllocation) {
		t.Errorf("shares %v, want %v", got.FixedIndexedAnnuity.DefaultPremiumAllocation, want.FixedIndexedAnnuity.DefaultPremiumAllocation)
	}
	if _, err := b.For(Policy{Sex: Male, IssueAge: 60, Attrs: map[string]string{"fixed_share": "0.3"}}); err == nil || !strings.Contains(err.Error(), "sums to 0.8") {
		t.Errorf("a male's shares sum to 0.8: %v", err)
	}
}

// A fixed strategy's numbers per policy: the floor and ceiling from the
// in-force file, the declared rate (one rate every year) from a column,
// the scenario rate's spread by rules: each as the same values flat.
func TestFixedStrategyNumbersPerPolicy(t *testing.T) {
	const old = "      declared_rate_by_policy_year: [0.030, 0.0275, 0.025]\n      floor: 0.01\n"
	const mkt = "      declared_rate_by_policy_year: {tenor: 5y, scalar: 1.0, spread: -0.02}\n"
	flat, err := loadFixture(t, fiaWith(t, old, "      declared_rate_by_policy_year: [0.04]\n      floor: 0.015\n      ceiling: 0.05\n", nil))
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Sex: Female, IssueAge: 60, PlanCode: "A", Attrs: map[string]string{"fl": "0.015", "ce": "0.05", "dr": "0.04"}}
	want := strategyOf(t, flat, p, "FIXED")
	b, err := loadFixture(t, fiaWith(t, old, "      declared_rate_by_policy_year: {from_inforce: dr, default: 0.03}\n      floor: {from_inforce: fl}\n      ceiling: {from_inforce: ce, default: 0.2}\n", nil))
	if err != nil {
		t.Fatal(err)
	}
	got := strategyOf(t, b, p, "FIXED")
	if got.Floor != want.Floor || *got.Ceiling != *want.Ceiling || !reflect.DeepEqual(got.DeclaredRate, want.DeclaredRate) {
		t.Errorf("floor %v ceiling %v declared %+v, want %v %v %+v", got.Floor, *got.Ceiling, got.DeclaredRate, want.Floor, *want.Ceiling, want.DeclaredRate)
	}
	// The scenario rate's spread varies by sex (a rule list on the leaf).
	b, err = loadFixture(t, fiaWith(t, mkt, "      declared_rate_by_policy_year: {tenor: 5y, scalar: 1.0, spread: [{sex: female, value: -0.01}, {value: -0.02}]}\n", nil))
	if err != nil {
		t.Fatal(err)
	}
	if s := strategyOf(t, b, p, "FIXED_MKT"); s.DeclaredRate.Source == nil || s.DeclaredRate.Source.Spread != -0.01 {
		t.Errorf("female spread %+v", s.DeclaredRate.Source)
	}
	if s := strategyOf(t, b, Policy{Sex: Male, IssueAge: 60}, "FIXED_MKT"); s.DeclaredRate.Source.Spread != -0.02 {
		t.Errorf("male spread %+v", s.DeclaredRate.Source)
	}
}
