package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFIA(t *testing.T) {
	b, err := loadFixture(t, "../testdata/liability_assumptions_fia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f := b.FixedIndexedAnnuity
	if f == nil || len(f.Strategies) != 13 || f.IndexLevels == nil || f.InterestRates == nil || !f.HasFixed() || !f.ReadsIndexScenarios() {
		t.Fatalf("fia block %+v", f)
	}
	if l, n := b.IndexScenarios(); l == nil || n != 1 {
		t.Fatalf("IndexScenarios = %v, %d", l, n)
	}
	if r, n := b.InterestScenarios(); r == nil || n != 1 || !b.ReadsScenario() {
		t.Fatalf("InterestScenarios = %v, %d", r, n)
	}
	pb, err := b.For(Policy{Sex: Female, IssueAge: 60})
	if err != nil {
		t.Fatal(err)
	}
	p := pb.FixedIndexedAnnuity
	ndx, _ := p.Strategy("NDX_CAP")
	if ndx.Cap[0] != 0.095 || ndx.Spread[0] != 0.005 || ndx.Participation[0] != 1 || ndx.IndexName != "NDX" || ndx.IndexDividendYield != 0.02 || ndx.TermMonths != 12 {
		t.Fatalf("NDX_CAP %+v", ndx)
	}
	par, _ := p.Strategy("SP500_PAR")
	if par.Method != FIAParticipation || par.Participation[1] != 0.40 || par.Cap[0] != 0.15 || par.Spread[0] != 0 || par.IndexDividendYield != 0 {
		t.Fatalf("SP500_PAR %+v", par)
	}
	spread, _ := p.Strategy("SP500_SPREAD")
	if spread.Cap != nil || spread.Spread[1] != 0.025 {
		t.Fatalf("SP500_SPREAD: no cap, spread by year: %+v", spread)
	}
	static, _ := p.Strategy("STATIC_CAP")
	if static.IndexName != "" || len(static.IndexReturns) != 3 || static.IndexReturns[1] != -0.05 {
		t.Fatalf("STATIC_CAP %+v", static)
	}
	fixed, _ := p.Strategy("FIXED")
	mkt, _ := p.Strategy("FIXED_MKT")
	if fixed.TermMonths != 0 || fixed.Floor != 0.01 || len(fixed.DeclaredRate.ByPolicyYear) != 3 || mkt.DeclaredRate.Source == nil || mkt.DeclaredRate.Source.Tenor != "5y" {
		t.Fatalf("fixed %+v, market %+v", fixed, mkt)
	}
	if len(p.SurrenderCharge) != 7 || p.PartialWithdrawal[1] != 0.01 || p.Terms.AnnuitizationRate != 0.005 || p.Terms.MinimumCashValue.PremiumPct != 0.875 {
		t.Fatalf("contract terms %+v", p)
	}
}

// default_premium_allocation is read by strategy name, in basis strategy
// order; absent is none.
func TestLoadFIADefaultAllocation(t *testing.T) {
	raw, err := os.ReadFile("../testdata/liability_assumptions_fia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	tables, _ := filepath.Abs("../tables")
	text := strings.NewReplacer("../tables/", tables+"/", "interest_scenarios_3.yaml", filepath.Join(td, "interest_scenarios_3.yaml"),
		"index_scenarios.yaml", filepath.Join(td, "index_scenarios.yaml"),
		"  premium_type: single\n", "  premium_type: single\n  default_premium_allocation: {FIXED: 0.1, SP500_CAP: 0.9}\n").Replace(string(raw))
	path := filepath.Join(t.TempDir(), "fia.yaml")
	os.WriteFile(path, []byte(text), 0o644)
	b, err := loadFixture(t, path)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.FixedIndexedAnnuity.DefaultPremiumAllocation; len(got) != 2 || got[0] != (StrategyShare{"SP500_CAP", 0.9}) || got[1] != (StrategyShare{"FIXED", 0.1}) {
		t.Fatalf("default allocation %+v", got)
	}
	if b, err = loadFixture(t, "../testdata/liability_assumptions_fia.yaml"); err != nil || b.FixedIndexedAnnuity.DefaultPremiumAllocation != nil {
		t.Fatalf("absent: %v, %+v", err, b)
	}
}

// The flexible premium variant extends the single premium one, removing
// the MVA and adding dynamic lapse.
func TestLoadFIAExtends(t *testing.T) {
	b, err := loadFixture(t, "../testdata/fia_flex.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f := b.FixedIndexedAnnuity
	if f.PremiumType != FlexiblePremium || len(f.MVA.Values()) != 0 || len(b.DynamicLapse.Values()) != 1 || flatOf(f.PolicyFee) != 30 || flatOf(f.RiderFee) != 0.0025 || len(f.Strategies) != 13 {
		t.Fatalf("%+v", f)
	}
}

func TestLoadFIARejected(t *testing.T) {
	raw, err := os.ReadFile("../testdata/liability_assumptions_fia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	tables, _ := filepath.Abs("../tables")
	base := strings.NewReplacer("../tables/", tables+"/", "interest_scenarios_3.yaml", filepath.Join(td, "interest_scenarios_3.yaml"),
		"index_scenarios.yaml", filepath.Join(td, "index_scenarios.yaml")).Replace(string(raw))
	// replace swaps one part of the fixture.
	replace := func(old, new string) string {
		t.Helper()
		if !strings.Contains(base, old) {
			t.Fatalf("fixture has no %q", old)
		}
		return strings.Replace(base, old, new, 1)
	}
	const sp = "    - name: SP500_CAP                  # annual point-to-point with a cap\n      method: cap\n"
	const fixed = "    - name: FIXED                      # declared rate by policy year, credited monthly\n      method: fixed\n      declared_rate_by_policy_year: [0.030, 0.0275, 0.025]\n      floor: 0.01\n" +
		"    - name: FIXED_MKT                  # declared rate from the interest rate scenario\n      method: fixed\n      declared_rate_by_policy_year: {tenor: 5y, scalar: 1.0, spread: -0.02}\n"
	for _, c := range []struct{ text, want string }{
		{replace(sp, sp+"      trigger_rate_by_policy_year: [0.05]\n"), "trigger_rate_by_policy_year applies to method: trigger only; this one is method: cap"},
		{replace("      trigger_level: 0.0\n", "      trigger_level: 0.0\n      cap_by_policy_year: [0.1]\n"), "cap_by_policy_year applies to method: cap, participation or spread only; this one is method: trigger"},
		{replace("      term_months: 24\n", "      term_months: 18\n"), "term_months = 18 must be a multiple of 12"},
		{replace("      floor: 0.01\n", "      floor: 0.01\n      term_months: 12\n"), "term_months applies to method: cap, participation, spread, trigger, specified or monthly_sum only; this one is method: fixed"},
		{replace("      method: specified\n      term_months: 36\n", "      method: specified\n      term_months: 36\n      index: {scenario: SP500}\n"), "index applies to method: cap, participation, spread, trigger or monthly_sum only; this one is method: specified"},
		{replace("index: {scenario: NDX}\n      participation_by_policy_year", "index: {scenario: DAX}\n      participation_by_policy_year"), "index DAX is not in"},
		{replace("index: {scenario: SP500}\n      cap_by_policy_year: [0.08", "index: {monthly_average: SP500}\n      cap_by_policy_year: [0.08"), `unknown field "monthly_average"`},
		{replace("index: {scenario: SP500}\n      cap_by_policy_year: [0.08", "index: {name: SP500, measure: mean}\n      cap_by_policy_year: [0.08"), `index.measure "mean" must be point_to_point or monthly_average`},
		{replace("index: {scenario: SP500}\n      cap_by_policy_year: [0.08", "index: {name: SP500, scenario: SP500}\n      cap_by_policy_year: [0.08"), "give name, not both name and the deprecated scenario"},
		{replace("      index: {scenario: SP500}\n      trigger_rate_by_policy_year", "      index: {name: SP500, measure: monthly_average}\n      trigger_rate_by_policy_year"), "index.measure applies to method: cap, participation or spread only; this one is method: trigger"},
		{replace("{specified_by_policy_year: [0.07, -0.05, 0.10]}", "{specified_by_policy_year: [0.07], measure: monthly_average}"), "specified_by_policy_year is the term's return, so it takes no measure"},
		{replace("{specified_by_policy_year: [0.07, -0.05, 0.10]}", "{specified_by_policy_year: [0.07], dividend_yield: 0.02}"), "specified_by_policy_year is the term's return, so it takes no dividend_yield"},
		{replace("index: {scenario: SP500}\n      cap_by_policy_year: [0.08", "index: {fixed_growth: 0.06, name: SP500}\n      cap_by_policy_year: [0.08"), "(SP500_CAP): index: give fixed_growth or name, not both"},
		{replace("index: {scenario: SP500}\n      cap_by_policy_year: [0.08", "index: {fixed_growth: 0.06, scenario: SP500}\n      cap_by_policy_year: [0.08"), "(SP500_CAP): index: give fixed_growth or scenario, not both"},
		{replace("index: {scenario: SP500}\n      cap_by_policy_year: [0.08", "index: {fixed_growth: 0.06, specified_by_policy_year: [0.05]}\n      cap_by_policy_year: [0.08"), "(SP500_CAP): index: give fixed_growth or specified_by_policy_year, not both"},
		{replace("index: {scenario: SP500}\n      cap_by_policy_year: [0.08", "index: {fixed_growth: 0.06, dividend_yield: 0.02}\n      cap_by_policy_year: [0.08"), "(SP500_CAP): index: fixed_growth is already the growth credited on, so it takes no dividend_yield"},
		{replace("index: {scenario: SP500}\n      cap_by_policy_year: [0.08", "index: {fixed_growth: -1.5}\n      cap_by_policy_year: [0.08"), "(SP500_CAP): index.fixed_growth = -1.5 must be greater than -1"},
		{replace("index: {scenario: SP500}\n      cap_by_policy_year: [0.08", "index: {fixed_growth: 0.06, measure: mean}\n      cap_by_policy_year: [0.08"), `index.measure "mean" must be point_to_point or monthly_average`},
		{replace(sp, "    - name: SUM\n      method: monthly_sum\n      term_months: 12\n      index: {specified_by_policy_year: [0.30]}\n      monthly_cap_by_policy_year: [0.02]\n      option_budget_pct_by_policy_year: [0.03]\n"+sp),
			"(SUM): index: monthly_sum needs monthly index moves: give an index of the index scenarios or fixed_growth; specified_by_policy_year is a whole term's return"},
		{replace("{name: NDX, dividend_yield: 0.02}", "{name: NDX, dividend_yield: 1}"), "(NDX_CAP): index.dividend_yield = 1 must be below 1"},
		{replace("{name: NDX, dividend_yield: 0.02}", "{name: NDX, dividend_yield: -0.01}"), "(NDX_CAP): index.dividend_yield = -0.01 must not be negative"},
		{replace(sp, sp+"      monthly_cap_by_policy_year: [0.02]\n"), "monthly_cap_by_policy_year applies to method: monthly_sum only; this one is method: cap"},
		{replace(sp, "    - name: SUM\n      method: monthly_sum\n      term_months: 24\n      index: SP500\n      monthly_cap_by_policy_year: [0.02]\n      option_budget_pct_by_policy_year: [0.03]\n"+sp), "term_months = 24: monthly_sum takes a 12-month term only"},
		{replace(sp, "    - name: SUM\n      method: monthly_sum\n      term_months: 12\n      index: {name: SP500, measure: monthly_average}\n      monthly_cap_by_policy_year: [0.02]\n      option_budget_pct_by_policy_year: [0.03]\n"+sp), "index.measure applies to method: cap, participation or spread only; this one is method: monthly_sum"},
		{replace(sp, "    - name: SUM\n      method: monthly_sum\n      term_months: 12\n      index: SP500\n      monthly_cap_by_policy_year: [0.02]\n      spread: 0.01\n      option_budget_pct_by_policy_year: [0.03]\n"+sp), "spread applies to method: cap, participation or spread only; this one is method: monthly_sum"},
		{replace(sp, "    - name: SUM\n      method: monthly_sum\n      term_months: 12\n      index: SP500\n      monthly_cap_by_policy_year: [-0.02]\n      option_budget_pct_by_policy_year: [0.03]\n"+sp), "monthly_cap_by_policy_year[0] = -0.02 must not be negative"},
		{replace("name: SP500_PAR ", "name: SP500_CAP "), "strategies[1]: name SP500_CAP is used twice"},
		{replace("      participation_by_policy_year: [0.45, 0.40]\n", "      participation_by_policy_year: [0.45, 0.40]\n      spread: 0.01\n"),
			"(SP500_PAR): gives a participation rate other than 1 and a spread other than 0, so give spread_applies"},
		{replace("      trigger_level: 0.0\n", "      trigger_level: 0.0\n      spread_applies: before_participation\n"), "spread_applies applies to method: cap, participation or spread only; this one is method: trigger"},
		{replace("      spread: 0.005\n", "      spread: 0.005\n      spread_applies: first\n"), `spread_applies "first" must be before_participation or after_participation`},
		{replace("name: SP500_PAR ", "name: SP-500 "), "name \"SP-500\" must be letters, digits and _ only (it names output columns)"},
		{replace("method: spread\n", "method: buffer\n"), `method "buffer" must be cap, participation`},
		{replace("      participation: 1.0\n", "      participation: 1.0\n      participation_by_policy_year: [1.0]\n"), "give participation or participation_by_policy_year, not both"},
		{replace("cap_by_policy_year: [0.06]\n", "cap_by_policy_year: [0.06]\n      floor: 0.07\n"), "cap_by_policy_year[0] = 0.06 is below the floor 0.07"},
		{replace("option_budget_pct_by_policy_year: [0.035]", "option_budget_pct_by_policy_year: [1.5]"), "option_budget_pct_by_policy_year[0] = 1.5 is outside [0, 1]"},
		{replace("  rider_fee_pct_of_av: 0.0\n", "  rider_fee_pct_of_av: 0.0\n  glwb: {withdrawal_pct_by_age: [{age: 60, value: 0.05}], utilization_by_age: [{age: 60, value: 1}], lives: joint}\n"), "fixed_indexed_annuity.contract.glwb.lives: joint is not yet supported"},
		{replace("  rider_fee_pct_of_av: 0.0\n", "  rider_fee_pct_of_av: 0.0\n  crediting: {}\n"), `unknown field "crediting"`},
		{replace(fixed, "") + "\ndynamic_lapse: {market_rate: {rate: 0.04}, sensitivity: 10, floor: 0.5, cap: 3}\n", "has no strategy with method fixed: add one"},
		{replace("{tenor: 5y, scalar: 1.0, spread: -0.02}", "{tenor: 7y}"), "tenor 7y is not in"},
		{replace("  premium_type: single\n", "  premium_type: single\n  strategies_x: 1\n"), `unknown field "strategies_x"`},
		{replace(sp, sp+"      credit_multiplier_by_policy_year: [1.3, -0.1]\n"), "(SP500_CAP).credit_multiplier_by_policy_year[1] = -0.1 must not be negative"},
		// A floor of -0.3 × 5 would lose 150% of the account value in a term starting in year 3.
		{replace(sp, sp+"      floor: -0.3\n      credit_multiplier_by_policy_year: [1, 1, 5]\n"),
			"(SP500_CAP).credit_multiplier_by_policy_year[2] = 5 times the floor -0.3 is -1.5, a loss of the whole account value or more for a term starting in policy year 3"},
		{replace(fixed, "    - name: FIXED\n      method: fixed\n      declared_rate_by_policy_year: [0.03]\n      credit_multiplier_by_policy_year: [1.3]\n"+fixed[strings.Index(fixed, "    - name: FIXED_MKT"):]), "credit_multiplier_by_policy_year applies to method: cap, participation, spread, trigger, specified or monthly_sum only; this one is method: fixed"},
		{replace("  premium_type: single\n", "  premium_type: single\n  account_value_bonus_pct_by_policy_year: [0.0025]\n"), `unknown field "account_value_bonus_pct_by_policy_year"`},
		{replace("  premium_type: single\n", "  premium_type: single\n  default_premium_allocation: {FIXED: 0.25, SP500_CAP: 0.70}\n"), "fixed_indexed_annuity.default_premium_allocation sums to 0.95, not 1"},
		{replace("  premium_type: single\n", "  premium_type: single\n  default_premium_allocation: {FIXED: 0.25, GOLD: 0.75}\n"), "fixed_indexed_annuity.default_premium_allocation: GOLD is not in strategies"},
		{replace("  premium_type: single\n", "  premium_type: single\n  default_premium_allocation: {FIXED: -0.25, SP500_CAP: 1.25}\n"), "default_premium_allocation: FIXED = -0.25 must not be negative"},
	} {
		path := filepath.Join(t.TempDir(), "fia.yaml")
		os.WriteFile(path, []byte(c.text), 0o644)
		if _, err := loadFixture(t, path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("err %v\nwant mention of %q", err, c.want)
		}
	}
	// No index scenario file: a strategy reading an index says so.
	noIndex := filepath.Join(t.TempDir(), "fia.yaml")
	os.WriteFile(noIndex, []byte(base), 0o644)
	if _, err := LoadBasisWith(noIndex, scenarioOptions(t, "interest_scenarios_3.yaml", "")); err == nil ||
		!strings.Contains(err.Error(), "reads index SP500 from the index scenarios, so give projection.scenarios.index") {
		t.Errorf("no index file: %v", err)
	}
	// Interest and index files with different numbers of scenarios.
	if _, err := LoadBasisWith(noIndex, scenarioOptions(t, "interest_scenarios.yaml", "index_scenarios.yaml")); err == nil ||
		!strings.Contains(err.Error(), "have 1 scenarios and the index scenarios") {
		t.Errorf("mismatched scenario files: %v", err)
	}
	// A single premium FIA takes the premium block's load and bonus only:
	// a premium scale is an error naming the fix.
	path := filepath.Join(t.TempDir(), "fia.yaml")
	os.WriteFile(path, []byte(base+"\npremium: {scale_by_policy_year: [1, 0.5]}\n"), 0o644)
	if _, err := loadFixture(t, path); err == nil || !strings.Contains(err.Error(), "set fixed_indexed_annuity.premium_type: flexible") {
		t.Errorf("premium block: %v", err)
	}
	os.WriteFile(path, []byte(base+"\npremium: {front_end_load_by_policy_year: [0.02], bonus_by_policy_year: [0.08, 0]}\n"), 0o644)
	if _, err := loadFixture(t, path); err != nil {
		t.Errorf("load and bonus on a single premium FIA: %v", err)
	}
}

// The spread and participation methods take their own rate as one value
// for every policy year (spread: 0.02) or by policy year.
func TestLoadFIAScalarOwnRate(t *testing.T) {
	raw, err := os.ReadFile("../testdata/liability_assumptions_fia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	tables, _ := filepath.Abs("../tables")
	text := strings.NewReplacer("../tables/", tables+"/", "interest_scenarios_3.yaml", filepath.Join(td, "interest_scenarios_3.yaml"),
		"index_scenarios.yaml", filepath.Join(td, "index_scenarios.yaml"),
		"spread_by_policy_year: [0.02, 0.025]", "spread: 0.02",
		"participation_by_policy_year: [0.60]", "participation: 0.6").Replace(string(raw))
	path := filepath.Join(t.TempDir(), "fia.yaml")
	os.WriteFile(path, []byte(text), 0o644)
	b, err := loadFixture(t, path)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 60})
	if err != nil {
		t.Fatal(err)
	}
	spread, _ := pb.FixedIndexedAnnuity.Strategy("SP500_SPREAD")
	par, _ := pb.FixedIndexedAnnuity.Strategy("NDX_PAR_2Y")
	if len(spread.Spread) != 1 || spread.Spread[0] != 0.02 || len(par.Participation) != 1 || par.Participation[0] != 0.6 {
		t.Fatalf("spread %v, participation %v", spread.Spread, par.Participation)
	}
}

// A market value adjustment on an FIA is refused: index strategies have no
// single crediting rate to compare with the market rate. So is one at the
// format version 1 place, once moved.
func TestLoadFIAMVA(t *testing.T) {
	abs, _ := filepath.Abs("../testdata/liability_assumptions_fia.yaml")
	for name, block := range map[string]string{
		"contract":  "fixed_indexed_annuity:\n  contract:\n    market_value_adjustment: {period_months: 84, market_rate: {rate: 0.04}, reference_rate: 0.03}\n",
		"version 1": "fixed_indexed_annuity:\n  market_value_adjustment: {period_months: 84, market_rate: {rate: 0.04}, reference_rate: 0.03}\n",
	} {
		p := filepath.Join(t.TempDir(), "b.yaml")
		if err := os.WriteFile(p, []byte("extends: "+abs+"\n"+block), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := loadFixture(t, p)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := b.FixedIndexedAnnuity.MVA.Values()
		if len(got) != 1 || got[0] == nil || got[0].PeriodMonths != 84 || got[0].ReferenceRate == nil || *got[0].ReferenceRate != 0.03 {
			t.Fatalf("%s: MVA %+v", name, got)
		}
	}
}

// A blank market rate on an FIA's MVA, the block left out or given with
// nothing in it (as the page saves a blank rate), is no adjustment: not a
// market rate of 0, which would make a large MVA.
func TestFIAMVABlankMarketRate(t *testing.T) {
	abs, _ := filepath.Abs("../testdata/liability_assumptions_fia.yaml")
	for name, market := range map[string]string{
		"absent":    "",
		"empty":     ", market_rate: {}",
		"null rate": ", market_rate: {rate: null}",
	} {
		block := "fixed_indexed_annuity:\n  contract:\n    market_value_adjustment: {period_months: 84, reference_rate: 0.03" + market + "}\n"
		p := filepath.Join(t.TempDir(), "b.yaml")
		if err := os.WriteFile(p, []byte("extends: "+abs+"\n"+block), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := loadFixture(t, p)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := b.FixedIndexedAnnuity.MVA.Values(); len(got) != 1 || got[0] != nil {
			t.Fatalf("%s: MVA %+v, want no adjustment", name, got)
		}
	}
}

func TestFIAMVAWarningWithoutReferenceRate(t *testing.T) {
	base, _ := filepath.Abs("../testdata/liability_assumptions_fia.yaml")
	spec := `format_version: 2
extends: ` + base + `
fixed_indexed_annuity:
  strategies:
    - {name: TEST, method: specified, term_months: 12, credit_by_policy_year: [0.02]}
  contract:
    market_value_adjustment:
      - {sex: male, value: {period_months: 60, market_rate: {rate: 0.04}}}
      - {value: {period_months: 36, market_rate: {rate: 0.05}}}
`
	file := filepath.Join(t.TempDir(), "basis.yaml")
	if err := os.WriteFile(file, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(file)
	if err != nil {
		t.Fatal(err)
	}
	const warning = "The market value adjustment is zero"
	if n := countContaining(b.Warnings, warning); n != 1 {
		t.Fatalf("MVA warning appeared %d times in %v", n, b.Warnings)
	}
}

// A strategy may credit on a fixed index (index: {fixed_growth: g}, with a
// measure or not), on an FIA and on an IUL; a basis whose index strategies
// all do needs no index scenarios.
func TestLoadFixedGrowth(t *testing.T) {
	const strategies = "  strategies:\n" +
		"    - {name: P2P, method: cap, term_months: 12, index: {fixed_growth: 0.06}, cap_by_policy_year: [0.10], option_budget_pct_by_policy_year: [0.03]}\n" +
		"    - {name: AVG, method: participation, term_months: 12, index: {fixed_growth: 0.06, measure: monthly_average}, participation: 1, option_budget_pct_by_policy_year: [0.03]}\n" +
		"    - {name: SUM, method: monthly_sum, term_months: 12, index: {fixed_growth: 0.30}, monthly_cap_by_policy_year: [0.02], option_budget_pct_by_policy_year: [0.03]}\n" +
		"    - {name: FIXED, method: fixed, declared_rate_by_policy_year: [0.03]}\n"
	for _, c := range []struct{ product, base, block string }{
		{"fia", "../testdata/liability_assumptions_fia.yaml", "fixed_indexed_annuity"},
		{"iul", "../testdata/liability_assumptions_iul.yaml", "indexed_universal_life"},
	} {
		abs, err := filepath.Abs(c.base)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(t.TempDir(), c.product+".yaml")
		os.WriteFile(p, []byte("extends: "+abs+"\n"+c.block+":\n  index_scenarios: ~\n  default_premium_allocation: ~\n"+strategies), 0o644)
		b, err := LoadBasis(p)
		if err != nil {
			t.Fatalf("%s: %v", c.product, err)
		}
		if l, _ := b.IndexScenarios(); l != nil {
			t.Errorf("%s: reads index scenarios %s", c.product, l.LayoutFile)
		}
		f := b.FixedIndexedAnnuity
		if c.product == "iul" {
			f = b.IndexedUniversalLife.Indexed
		}
		if f.ReadsIndexScenarios() || f.IndexLevels != nil {
			t.Errorf("%s: reads the index scenarios", c.product)
		}
		want := []struct {
			growth  float64
			measure string
		}{{0.06, MeasurePointToPoint}, {0.06, MeasureMonthlyAverage}, {0.30, MeasurePointToPoint}}
		for k, w := range want {
			s := f.Strategies[k]
			if s.IndexFixedGrowth == nil || *s.IndexFixedGrowth != w.growth || s.IndexMeasure != w.measure || s.IndexName != "" || s.IndexSpecified() {
				t.Errorf("%s %s: growth %v, measure %q, index %q", c.product, s.Name, s.IndexFixedGrowth, s.IndexMeasure, s.IndexName)
			}
		}
		// One strategy naming an index needs the index scenarios, as before.
		os.WriteFile(p, []byte("extends: "+abs+"\n"+c.block+":\n  index_scenarios: ~\n  default_premium_allocation: ~\n"+strategies+
			"    - {name: NAMED, method: cap, term_months: 12, index: SP500, cap_by_policy_year: [0.10], option_budget_pct_by_policy_year: [0.03]}\n"), 0o644)
		if _, err := LoadBasis(p); err == nil || !strings.Contains(err.Error(), "reads index SP500 from the index scenarios") {
			t.Errorf("%s: a named index without index scenarios: %v", c.product, err)
		}
	}
}
