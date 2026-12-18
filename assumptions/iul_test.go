package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadIUL(t *testing.T) {
	b, err := loadFixture(t, "../testdata/liability_assumptions_iul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	u := b.IndexedUniversalLife
	if u == nil || u.UL == nil || u.Indexed == nil || len(u.Indexed.Strategies) != 8 || u.Indexed.IndexLevels == nil || u.UL.InterestRates == nil ||
		u.Indexed.InterestRates != u.UL.InterestRates || !u.HasFixed() || u.ChargeSource != ChargeProRata || len(u.UL.SecondaryGuarantees) != 1 {
		t.Fatalf("iul block %+v", u)
	}
	if len(u.UL.Crediting.Values()) != 0 {
		t.Fatalf("an IUL has no UL crediting: %+v", u.UL.Crediting)
	}
	if got := u.DefaultPremiumAllocation; len(got) != 2 || got[0] != (StrategyShare{"SP500_CAP", 0.75}) || got[1] != (StrategyShare{"FIXED", 0.25}) {
		t.Fatalf("default allocation %+v, want basis order", got)
	}
	if l, n := b.IndexScenarios(); l == nil || n != 1 {
		t.Fatalf("IndexScenarios = %v, %d", l, n)
	}
	if r, n := b.InterestScenarios(); r == nil || n != 1 || !b.ReadsScenario() || b.ScenarioFile() == "" {
		t.Fatalf("InterestScenarios = %v, %d", r, n)
	}
	pb, err := b.For(Policy{Sex: Female, IssueAge: 45, UWClass: Preferred})
	if err != nil {
		t.Fatal(err)
	}
	p := pb.IndexedUniversalLife
	if p == nil || p.PolicyUL.COIScalar != 0.85 || p.PolicyUL.MaturityAge() != 121 || len(p.PolicyUL.SecondaryGuarantees) != 1 {
		t.Fatalf("policy UL half %+v", p)
	}
	ndx, ok := p.PolicyFIA.Strategy("NDX_CAP")
	if !ok || ndx.Cap[0] != 0.10 || ndx.Spread[0] != 0.005 {
		t.Fatalf("NDX_CAP %+v", ndx)
	}
	ff, err := loadFixture(t, "../testdata/iul_fixed_first.yaml")
	if err != nil || ff.IndexedUniversalLife.ChargeSource != ChargeFixedFirst {
		t.Fatalf("fixed_first: %v", err)
	}
}

// The keys of universal_life and fixed_indexed_annuity that IUL does not
// take are unknown keys; the hooks are errors saying so; the IUL's own keys
// are checked; errors name the IUL block.
func TestLoadIULRejected(t *testing.T) {
	raw, err := os.ReadFile("../testdata/liability_assumptions_iul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	base := string(raw)
	const block = "indexed_universal_life:\n"
	for name, c := range map[string]struct{ add, replace, with, want string }{
		"ul crediting":        {add: "  crediting: {guarantee_months: 12}\n", want: "indexed_universal_life.crediting is not a key of product iul"},
		"fia premium type":    {add: "  premium_type: flexible\n", want: `unknown field "premium_type"`},
		"fia surrender":       {add: "  surrender_charge_by_policy_year: [0.05]\n", want: `unknown field "surrender_charge_by_policy_year"`},
		"fia mva":             {add: "  market_value_adjustment: {period_months: 12}\n", want: `unknown field "market_value_adjustment"`},
		"fia free":            {add: "  free_withdrawal: 0.1\n", want: `unknown field "free_withdrawal"`},
		"fia free on full":    {add: "  free_withdrawal_on_full_surrender: false\n", want: `unknown field "free_withdrawal_on_full_surrender"`},
		"fia min cv":          {add: "  minimum_cash_value: {premium_pct: 0.875}\n", want: `unknown field "minimum_cash_value"`},
		"fia annuitization":   {add: "  annuitization_rate: 0.01\n", want: `unknown field "annuitization_rate"`},
		"cumulative minimum":  {add: "  minimum_cumulative_credit: {years: 5, rate: 0.01}\n", want: "indexed_universal_life.minimum_cumulative_credit: an alternate minimum credit over several years (a cumulative minimum guarantee) is not yet supported for product iul"},
		"loans":               {add: "  policy_loans: {}\n", want: "indexed_universal_life.policy_loans: policy loans"},
		"charge source":       {replace: "charge_source: pro_rata", with: "charge_source: fixed", want: `indexed_universal_life.charge_source "fixed" must be pro_rata or fixed_first`},
		"allocation sum":      {replace: "{FIXED: 0.25, SP500_CAP: 0.75}", with: "{FIXED: 0.25, SP500_CAP: 0.70}", want: "indexed_universal_life.default_premium_allocation sums to 0.95, not 1"},
		"allocation name":     {replace: "{FIXED: 0.25, SP500_CAP: 0.75}", with: "{FIXED: 0.25, GOLD: 0.75}", want: "indexed_universal_life.default_premium_allocation: GOLD is not in strategies"},
		"no strategies index": {want: "indexed_universal_life.strategies[0] (SP500_CAP).index: reads index SP500 from the index scenarios, so give projection.scenarios.index"},
	} {
		t.Run(name, func(t *testing.T) {
			text := base
			if c.add != "" {
				text = strings.Replace(text, block, block+c.add, 1)
			} else {
				if !strings.Contains(text, c.replace) {
					t.Fatalf("test basis has no %q", c.replace)
				}
				text = strings.Replace(text, c.replace, c.with, 1)
			}
			p := writeIULBasis(t, text)
			opts := fixtureOptions(t, p)
			if name == "no strategies index" { // the projection names no index file
				opts.IndexLevels = nil
			}
			_, err := LoadBasisWith(p, opts)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want mention of %q", err, c.want)
			}
			if strings.Contains(err.Error(), "universal_life.") && !strings.Contains(err.Error(), "indexed_universal_life.") {
				t.Errorf("error names the UL block: %v", err)
			}
		})
	}
}

// writeIULBasis writes text as a basis beside copies of the IUL test
// basis' files and returns its path.
func writeIULBasis(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{"ul_coi_select_ultimate.csv", "ul_sc_per_1000.csv", "ulsg_coi.csv", "interest_scenarios_3.yaml", "interest_scenarios_3.csv", "index_scenarios.yaml", "index_scenarios.csv"} {
		data, err := os.ReadFile(filepath.Join("../testdata", f))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, f), data, 0o644)
	}
	text = strings.ReplaceAll(text, "../tables/", mustAbs(t, "../tables"))
	p := filepath.Join(dir, "b.yaml")
	os.WriteFile(p, []byte(text), 0o644)
	return p
}

// A policy's errors on the UL half's keys name the IUL block: every rule
// list of the half is renamed, including the load split at target, the
// per-premium charge and the account value bonus, and so are the checks
// run on a value read from the in-force file.
func TestIULPolicyErrorsNameIUL(t *testing.T) {
	raw, err := os.ReadFile("../testdata/liability_assumptions_iul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const load = "    premium_load_by_policy_year: [0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.04]\n"
	if !strings.Contains(string(raw), load) {
		t.Fatal("test basis has no premium load")
	}
	onlyA := func(key, value string) string {
		return "    " + key + ":\n      - {plan: A, value: " + value + "}\n"
	}
	text := strings.Replace(string(raw), load, onlyA("premium_load_up_to_target_by_policy_year", "[0.05]")+
		onlyA("premium_load_excess_by_policy_year", "[0.02]")+
		"    per_premium_charge:\n      - {plan: R, from_inforce: ppc}\n      - {plan: A, value: 1}\n", 1)
	text = strings.Replace(text, "  premium_stop_age: 95\n", "  premium_stop_age: 95\n"+strings.TrimPrefix(onlyA("account_value_bonus_pct_by_policy_year", "[0.01]"), "  "), 1)
	b, err := loadFixture(t, writeIULBasis(t, text))
	if err != nil {
		t.Fatal(err)
	}
	ul := b.IndexedUniversalLife.UL
	p := Policy{Sex: Female, IssueAge: 45, PlanCode: "B"}
	if _, err := ul.AVBonus.For(p); err == nil || !strings.Contains(err.Error(), "indexed_universal_life.account_value_bonus_pct_by_policy_year: no rule matches") {
		t.Errorf("account_value_bonus_pct_by_policy_year: err = %v", err)
	}
	// The load split at target's parts are renamed too; a policy their
	// rules give none runs at a load of 0 (a blank never stops a run).
	for key, v := range map[string]Varying[[]float64]{
		"charges.premium_load_up_to_target_by_policy_year": ul.PremiumLoadUpToTarget,
		"charges.premium_load_excess_by_policy_year":       ul.PremiumLoadExcess,
	} {
		if got, err := v.For(p); err != nil || len(got) != 0 || v.key() != "indexed_universal_life."+key {
			t.Errorf("%s (%s): %v, %v", key, v.key(), got, err)
		}
	}
	if _, err := ul.PerPremiumCharge.For(p); err == nil || !strings.Contains(err.Error(), "indexed_universal_life.charges.per_premium_charge: no rule matches") {
		t.Errorf("per_premium_charge: err = %v", err)
	}
	// The record's value fails the loader's check, which names the key.
	_, err = ul.PerPremiumCharge.For(Policy{PlanCode: "R", Attrs: map[string]string{"ppc": "-1"}})
	if err == nil || !strings.Contains(err.Error(), "indexed_universal_life.charges.per_premium_charge: in-force attribute ppc = \"-1\": indexed_universal_life.charges.per_premium_charge") ||
		strings.Contains(strings.ReplaceAll(err.Error(), "indexed_universal_life", ""), "universal_life") {
		t.Errorf("record re-check: err = %v", err)
	}
}

func mustAbs(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a + string(filepath.Separator)
}

// The premium block's bonus applies to an IUL (as to UL), its front-end load
// does not (the premium load is the block's own); dynamic lapse needs a
// fixed strategy.
func TestIULPremiumAndDynamicLapse(t *testing.T) {
	dir := t.TempDir()
	child := func(body string) string {
		p := filepath.Join(dir, "c.yaml")
		base, _ := filepath.Abs("../testdata/liability_assumptions_iul.yaml")
		os.WriteFile(p, []byte("extends: "+base+"\n"+body), 0o644)
		return p
	}
	if _, err := loadFixture(t, child("premium: {type: fixed_amount, bonus_by_policy_year: [0.02]}\n")); err != nil {
		t.Fatalf("premium bonus: %v", err)
	}
	if _, err := loadFixture(t, child("premium: {type: fixed_amount, front_end_load_by_policy_year: [0.02]}\n")); err == nil ||
		!strings.Contains(err.Error(), "indexed universal life takes its premium load from indexed_universal_life.charges.premium_load_by_policy_year") {
		t.Fatalf("front-end load: %v", err)
	}
	dyn := "dynamic_lapse: {market_rate: {tenor: 5y, scalar: 1.0, spread: 0.0}, sensitivity: 5, floor: 0.5, cap: 2.0}\n"
	if _, err := loadFixture(t, child(dyn)); err != nil {
		t.Fatalf("dynamic lapse: %v", err)
	}
	noFixed := dyn + "indexed_universal_life:\n  default_premium_allocation: ~\n  strategies:\n    - {name: CAP, method: specified, term_months: 12, credit_by_policy_year: [0.04]}\n"
	if _, err := loadFixture(t, child(noFixed)); err == nil || !strings.Contains(err.Error(), "indexed_universal_life has no strategy with method fixed") {
		t.Fatalf("dynamic lapse with no fixed strategy: %v", err)
	}
}

// FIA's loader builds the strategies, so its checks across the list apply:
// a block with none is missing them, and a name listed twice is an error;
// both name the IUL block.
func TestIULStrategiesThroughFIALoader(t *testing.T) {
	base, _ := filepath.Abs("../testdata/liability_assumptions_iul.yaml")
	dir := t.TempDir()
	for name, c := range map[string]struct{ body, want string }{
		"twice": {"indexed_universal_life:\n  default_premium_allocation: ~\n  strategies:\n" +
			"    - {name: FIXED, method: fixed, declared_rate_by_policy_year: [0.03]}\n" +
			"    - {name: FIXED, method: fixed, declared_rate_by_policy_year: [0.04]}\n",
			"indexed_universal_life.strategies[1]: name FIXED is used twice"},
	} {
		p := filepath.Join(dir, name+".yaml")
		os.WriteFile(p, []byte("extends: "+base+"\n"+c.body), 0o644)
		if _, err := LoadBasis(p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want mention of %q", name, err, c.want)
		}
	}
}

// TestShortStrategiesList: a file over the base whose strategies list
// leaves out strategies the default allocation uses says so directly
// (lists replace under extends; A7 item 9).
func TestShortStrategiesList(t *testing.T) {
	abs, err := filepath.Abs("../testdata/liability_assumptions_iul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "sens.yaml")
	body := "extends: " + abs + "\nindexed_universal_life:\n  strategies:\n    - name: SP500_PAR\n      method: participation\n      term_months: 12\n      index: SP500\n      participation_by_policy_year: [0.5]\n      cap_by_policy_year: [0.16]\n      option_budget_pct_by_policy_year: [0.04]\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = loadFixture(t, p)
	want := "indexed_universal_life.strategies: the strategies list in sens.yaml replaces the base list (lists replace under extends); it leaves out FIXED and SP500_CAP, which indexed_universal_life.default_premium_allocation uses"
	if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "is not in strategies") {
		t.Fatalf("error = %v, want %q", err, want)
	}
}
