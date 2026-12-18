package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The ISWL fixture loads, with its defaults and per-plan rules.
func TestLoadISWL(t *testing.T) {
	b, err := loadFixture(t, "../testdata/liability_assumptions_iswl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	w := b.ISWL
	if w == nil || w.Increase != ISWLPaidUpAdditions || w.Conversion != ISWLConvertAnnual || !flatIs(w.GuaranteedRate, 0.015) || !flatIs(w.DeathBenefitFundFactor, 1) || w.HasSurrenderPer1000 {
		t.Fatalf("block %+v", w)
	}
	if rates, n := b.InterestScenarios(); rates == nil || n != 1 || !b.ReadsScenario() || len(b.CreditingRules()) != 2 {
		t.Fatalf("scenarios %v %d, reads %v, rules %d", rates, n, b.ReadsScenario(), len(b.CreditingRules()))
	}
	low, err := w.For(Policy{Sex: Female, IssueAge: 45, PlanCode: "ISWL_LOWCV"})
	if err != nil {
		t.Fatal(err)
	}
	if low.SurrenderValueFactorWhilePaying != 0.7 || low.COIScalar != 0.9 || low.AccumulationRate.GuaranteeMonths != 12 || low.PUACashValueRate == nil ||
		low.PUACashValueRate == low.PUAPurchaseRate || len(low.SurrenderCharge) != 8 || low.SurrenderChargePer1000 != nil {
		t.Fatalf("low cash value plan %+v", low)
	}
	reset, _ := w.For(Policy{Sex: Male, IssueAge: 50, PlanCode: "ISWL5"})
	if reset.AccumulationRate.GuaranteeMonths != 60 || reset.SurrenderValueFactorWhilePaying != 1 || reset.COIScalar != 1 {
		t.Fatalf("reset plan %+v", reset)
	}

	// The variants extend it.
	c, err := loadFixture(t, "../testdata/iswl_credited_to_fund.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if c.ISWL.Increase != ISWLCreditedToFund || c.ISWL.Conversion != ISWLConvertMonthly || !flatIs(c.ISWL.DeathBenefitFundFactor, 1.05) {
		t.Fatalf("credited to fund %+v", c.ISWL)
	}
	p, err := loadFixture(t, "../testdata/iswl_per_1000.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pp, _ := p.ISWL.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "ISWL1"})
	if !p.ISWL.HasSurrenderPer1000 || pp.SurrenderChargePer1000 == nil || len(pp.SurrenderCharge) != 0 {
		t.Fatalf("per 1,000 %+v", pp)
	}
}

// What the interest_sensitive_whole_life block rejects, each with its key.
func TestLoadISWLRejects(t *testing.T) {
	src, err := os.ReadFile("../testdata/liability_assumptions_iswl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs("../testdata")
	base := strings.ReplaceAll(string(src), "../tables/", abs+"/../tables/")
	for _, k := range []string{"interest_scenarios_3.yaml", "ul_coi_select_ultimate.csv", "par/pua_purchase_rate.csv", "par/pua_cash_value_rate.csv"} {
		base = strings.ReplaceAll(base, " "+k, " "+abs+"/"+k)
	}
	for name, c := range map[string]struct{ old, new, want string }{
		"floor not the guaranteed rate": {"  guaranteed_rate: 0.015\n", "  guaranteed_rate: 0.02\n", "accumulation_rate.floor = 0.015 must equal guaranteed_rate 0.02"},
		"both surrender charges":        {"  surrender_value_factor_while_paying:", "  surrender_charge_per_1000: {table: x.csv}\n  surrender_value_factor_while_paying:", "not both"},
		"rpu on lapse":                  {"  death_benefit_fund_factor: 1.0\n", "  death_benefit_fund_factor: 1.0\n  rpu_on_lapse: true\n", "rpu_on_lapse: reduced paid-up on lapse is not yet supported"},
		"bad increase":                  {"  increase: paid_up_additions\n", "  increase: dividends\n", `increase "dividends" must be paid_up_additions or credited_to_fund`},
		"bad conversion":                {"  conversion: annual\n", "  conversion: daily\n", `conversion "daily" must be annual or monthly`},
		"floor factor below 1":          {"  death_benefit_fund_factor: 1.0\n", "  death_benefit_fund_factor: 0.9\n", "death_benefit_fund_factor = 0.9 must be at least 1"},
		"factor above 1":                {"    - {plan: ISWL_LOWCV, value: 0.70}\n", "    - {plan: ISWL_LOWCV, value: 1.70}\n", "surrender_value_factor_while_paying = 1.7 is outside [0, 1]"},
		"unknown key":                   {"  conversion: annual\n", "  conversion: annual\n  dividend_option: pua\n", "dividend_option"},
		"premium load":                  {"\nexpenses:", "\npremium: {front_end_load_by_policy_year: [0.02]}\nexpenses:", "interest-sensitive whole life takes its premium load from interest_sensitive_whole_life.premium_load_by_policy_year"},
		"premium bonus":                 {"\nexpenses:", "\npremium: {bonus_by_policy_year: [0.02]}\nexpenses:", "interest-sensitive whole life takes no premium bonus"},
		"premium on the fund":           {"\nexpenses:", "\npremium: {type: fixed_pct, pct_of: account_value, pct_by_policy_year: [0.01]}\nexpenses:", "its premium cannot be a share of its policy fund (interest_sensitive_whole_life)"},
		"tenor not in the file":         {"stub:    {rate: 0.025}", "stub:    {tenor: 30y}", "accumulation_rate.stub: tenor 30y is not in"},
		// The fixed account's checks (validateFixedAccount) at accumulation_rate.
		"ceiling below the floor": {"        floor: 0.015\n", "        floor: 0.015\n        ceiling: 0.01\n", "interest_sensitive_whole_life.accumulation_rate.ceiling = 0.01 must not be below the floor 0.015"},
		"no guarantee period":     {"        guarantee_months: 60\n", "        guarantee_months: 0\n", "interest_sensitive_whole_life.accumulation_rate.guarantee_months = 0 must be at least 1"},
	} {
		if !strings.Contains(base, c.old) {
			t.Fatalf("%s: the fixture has no %q", name, c.old)
		}
		p := filepath.Join(t.TempDir(), "b.yaml")
		if err := os.WriteFile(p, []byte(strings.Replace(base, c.old, c.new, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := loadFixture(t, p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want mention of %q", name, err, c.want)
		}
	}
	// The guaranteed rate and the floor factor vary by policy: each
	// policy's guaranteed rate must be its floor (For).
	byRule := strings.NewReplacer("  guaranteed_rate: 0.015\n", "  guaranteed_rate:\n    - {sex: male, value: 0.015}\n    - {value: 0.01}\n",
		"  death_benefit_fund_factor: 1.0\n", "  death_benefit_fund_factor:\n    - {sex: male, value: 1.1}\n    - {value: 1.0}\n").Replace(base)
	pr := filepath.Join(t.TempDir(), "b.yaml")
	os.WriteFile(pr, []byte(byRule), 0o644)
	b, err := loadFixture(t, pr)
	if err != nil {
		t.Fatalf("by rule: %v", err)
	}
	if m, err := b.ISWL.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "ISWL1"}); err != nil || m.GuaranteedRate != 0.015 || m.DeathBenefitFundFactor != 1.1 {
		t.Fatalf("male: %+v, %v", m, err)
	}
	if _, err := b.ISWL.For(Policy{Sex: Female, IssueAge: 40, PlanCode: "ISWL1"}); err == nil || !strings.Contains(err.Error(), "must equal guaranteed_rate 0.01") {
		t.Fatalf("female: %v, want the floor's error", err)
	}
	// With credited_to_fund the floor may differ, and no purchase table is needed.
	ok := strings.NewReplacer("  increase: paid_up_additions\n", "  increase: credited_to_fund\n", "  guaranteed_rate: 0.015\n", "  guaranteed_rate: 0.01\n",
		"  pua_purchase_rate: {table: "+abs+"/par/pua_purchase_rate.csv}\n", "").Replace(base)
	p := filepath.Join(t.TempDir(), "b.yaml")
	os.WriteFile(p, []byte(ok), 0o644)
	if b, err := loadFixture(t, p); err != nil || b.ISWL.Increase != ISWLCreditedToFund {
		t.Fatalf("credited to fund: %v", err)
	}
}

// The ISWL MVA fixture: the market value adjustment's period follows the
// accumulation rate's guarantee period unless a rule gives its own, and it
// renews by default; the credited-to-fund variant extends it.
func TestLoadISWLMVA(t *testing.T) {
	for _, file := range []string{"../testdata/iswl_mva.yaml", "../testdata/iswl_mva_credited.yaml"} {
		b, err := loadFixture(t, file)
		if err != nil {
			t.Fatal(err)
		}
		level, err := b.ISWL.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "ISWL1"})
		if err != nil {
			t.Fatal(err)
		}
		m := level.MVA
		if m == nil || m.PeriodMonths != 120 || !m.Renews || m.Market.Tenor != "10y" || *m.Floor != -0.20 || *m.Cap != 0.20 {
			t.Fatalf("%s: MVA %+v", file, m)
		}
		reset, _ := b.ISWL.For(Policy{Sex: Male, IssueAge: 50, PlanCode: "ISWL5"})
		if reset.MVA == nil || reset.MVA.PeriodMonths != 120 || !reset.MVA.Renews {
			t.Fatalf("%s: ISWL5's MVA %+v", file, reset.MVA)
		}
		// For fills the period in on a copy: the line's rule still follows the guarantee.
		if b.ISWL.MVA.Values()[1].PeriodMonths != 0 {
			t.Fatalf("%s: For changed the rule", file)
		}
	}
	// No block, no MVA.
	b, _ := loadFixture(t, "../testdata/liability_assumptions_iswl.yaml")
	if p, _ := b.ISWL.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "ISWL1"}); p.MVA != nil {
		t.Fatalf("MVA %+v with no block", p.MVA)
	}
}

// What the ISWL market value adjustment rejects, and what it takes.
func TestLoadISWLMVARejects(t *testing.T) {
	abs, _ := filepath.Abs("../testdata")
	const mva = "  market_value_adjustment: {market_rate: {tenor: 10y}, floor: -0.2, cap: 0.2}\n"
	load := func(t *testing.T, extra string) (*Basis, error) {
		p := filepath.Join(t.TempDir(), "b.yaml")
		text := "extends: " + abs + "/liability_assumptions_iswl.yaml\ninterest_sensitive_whole_life:\n" + extra
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadFixture(t, p)
	}
	for name, c := range map[string]struct{ extra, want string }{
		"other formula":     {"  market_value_adjustment: {market_rate: {tenor: 10y}, formula: japan_exempt}\n", `market_value_adjustment.formula "japan_exempt" must be default (`},
		"zero period":       {"  market_value_adjustment: {market_rate: {tenor: 10y}, period_months: 0}\n", "market_value_adjustment.period_months = 0 must be at least 1"},
		"floor above cap":   {"  market_value_adjustment: {market_rate: {tenor: 10y}, floor: 0.1, cap: 0.05}\n", "market_value_adjustment.floor = 0.1 is above the cap 0.05"},
		"floor at -1":       {"  market_value_adjustment: {market_rate: {tenor: 10y}, floor: -1}\n", "market_value_adjustment.floor = -1 must be greater than -1"},
		"tenor not in file": {"  market_value_adjustment: {market_rate: {tenor: 30y}}\n", "market_value_adjustment.market_rate: tenor 30y is not in"},
		"unknown key":       {"  market_value_adjustment: {market_rate: {tenor: 10y}, exempt_on_reference_date: true}\n", "exempt_on_reference_date"},
		"an FDA's formula":  {"  market_value_adjustment: {market_rate: {tenor: 10y}, formula: linear}\n", `market_value_adjustment.formula "linear" must be default (`},
		"an FDA's limit":    {"  market_value_adjustment: {market_rate: {tenor: 10y}, limit_to_surrender_charge: true}\n", "limit_to_surrender_charge"},
		"no guarantee period": {mva + "  accumulation_rate: {guarantee_months: 0, stub: {rate: 0.025}, issue: {rate: 0.025}, renewal: {rate: 0.025}, floor: 0.015}\n",
			"market_value_adjustment needs a rate guarantee period"},
		"not the guarantee period": {"  market_value_adjustment: {market_rate: {tenor: 10y}, period_months: 36}\n" +
			"  accumulation_rate: {guarantee_months: 12, stub: {rate: 0.025}, issue: {rate: 0.025}, renewal: {rate: 0.025}, floor: 0.015}\n",
			"interest_sensitive_whole_life.market_value_adjustment.period_months is 36 but interest_sensitive_whole_life.accumulation_rate.guarantee_months is 12"},
		"per 1,000 charge": {mva + "  surrender_charge_by_policy_year: null\n  surrender_charge_per_1000: {table: " + abs + "/ul_sc_per_1000.csv}\n",
			"market_value_adjustment with surrender_charge_per_1000 is not yet supported"},
	} {
		if _, err := load(t, c.extra); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want mention of %q", name, err, c.want)
		}
	}
	// formula default, renews false and the guarantee period given are taken.
	b, err := load(t, "  market_value_adjustment: {market_rate: {tenor: 10y}, formula: Default, renews: false, period_months: 12}\n"+
		"  accumulation_rate: {guarantee_months: 12, stub: {rate: 0.025}, issue: {rate: 0.025}, renewal: {rate: 0.025}, floor: 0.015}\n")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := b.ISWL.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "ISWL1"})
	if p.MVA == nil || p.MVA.Renews || p.MVA.PeriodMonths != 12 || p.MVA.Floor != nil {
		t.Fatalf("MVA %+v", p.MVA)
	}
	// A period given against a guarantee period by plan is checked per policy.
	b, err = load(t, "  market_value_adjustment: {market_rate: {tenor: 10y}, period_months: 12}\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ISWL.For(Policy{Sex: Male, IssueAge: 50, PlanCode: "ISWL5"}); err == nil || !strings.Contains(err.Error(), "period_months is 12 but interest_sensitive_whole_life.accumulation_rate.guarantee_months is 60") {
		t.Fatalf("ISWL5 with a 12-month MVA: %v", err)
	}
	// An MVA on a tenor reads the scenario, with fixed accumulation rates too.
	const fixed = "  accumulation_rate: {guarantee_months: 120, stub: {rate: 0.025}, issue: {rate: 0.025}, renewal: {rate: 0.025}, floor: 0.015}\n"
	if b, err := load(t, fixed); err != nil || b.ReadsScenario() {
		t.Fatalf("fixed rates, no MVA: err %v, reads the scenario %v", err, b != nil && b.ReadsScenario())
	}
	if b, err := load(t, fixed+mva); err != nil || !b.ReadsScenario() {
		t.Fatalf("fixed rates, MVA on a tenor: err %v, does not read the scenario", err)
	}
	// The guarantee period by plan: ISWL5's is 60 months in the base fixture.
	b, _ = load(t, mva)
	p, _ = b.ISWL.For(Policy{Sex: Male, IssueAge: 50, PlanCode: "ISWL5"})
	if p.MVA.PeriodMonths != 60 {
		t.Fatalf("ISWL5's MVA period %d, want its guarantee period 60", p.MVA.PeriodMonths)
	}
}

func TestAuditISWLBlankGuaranteedRateUsesFlatFloor(t *testing.T) {
	p := filepath.Join(t.TempDir(), "basis.yaml")
	const basis = `format_version: 2
interest_sensitive_whole_life:
  accumulation_rate:
    guarantee_months: 12
    stub: {rate: 0.034}
    renewal: {rate: 0.034}
    floor: 0.02
`
	if err := os.WriteFile(p, []byte(basis), 0o600); err != nil {
		t.Fatal(err)
	}
	// ISWL overview §2.2: "A blank guaranteed fund rate is the
	// guaranteed minimum accumulation rate when every policy has the same
	// minimum." One flat floor of 0.02 therefore means a 0.02 guaranteed
	// rate, an exact match accepted by validation with default annual PUA.
	b, err := loadFixture(t, p)
	if err != nil {
		t.Fatalf("blank guaranteed_rate should resolve to 0.02 and load: %v", err)
	}
	if !flatIs(b.ISWL.GuaranteedRate, 0.02) {
		t.Fatalf("expected the 0.02 flat floor for the guaranteed rate, got %v", b.ISWL.GuaranteedRate.Values())
	}
}

func TestLoadISWLGuaranteedRateFallback(t *testing.T) {
	for _, tc := range []struct {
		name  string
		floor string
		extra string
		want  [2]float64
	}{
		{"common floor across rules", "0.02", "", [2]float64{0.02, 0.02}},
		{"different floors", "0.01", "  increase: credited_to_fund\n", [2]float64{0, 0}},
		{"explicit zero", "0.02", "  increase: credited_to_fund\n  guaranteed_rate: 0\n", [2]float64{0, 0}},
		{"explicit rates by rule", "0.01", "  guaranteed_rate:\n    - {sex: male, value: 0.02}\n    - {value: 0.01}\n", [2]float64{0.02, 0.01}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The declared rates differ by rule, even when the floors agree.
			const basis = `format_version: 2
interest_sensitive_whole_life:
  accumulation_rate:
    - sex: male
      value: {guarantee_months: 12, stub: {rate: 0.034}, renewal: {rate: 0.034}, floor: 0.02}
    - value: {guarantee_months: 12, stub: {rate: 0.04}, renewal: {rate: 0.04}, floor: FLOOR}
`
			p := filepath.Join(t.TempDir(), "basis.yaml")
			if err := os.WriteFile(p, []byte(strings.Replace(basis, "FLOOR", tc.floor, 1)+tc.extra), 0o600); err != nil {
				t.Fatal(err)
			}
			b, err := loadFixture(t, p)
			if err != nil {
				t.Fatal(err)
			}
			for i, sex := range []Sex{Male, Female} {
				w, err := b.ISWL.For(Policy{Sex: sex})
				if err != nil {
					t.Fatal(err)
				}
				if w.GuaranteedRate != tc.want[i] {
					t.Errorf("sex %v: guaranteed rate = %v, want %v", sex, w.GuaranteedRate, tc.want[i])
				}
			}
		})
	}
}

func TestLoadISWLGuaranteedRateWithPolicyLeaves(t *testing.T) {
	for _, tc := range []struct {
		name, floor, renewal string
		wantFloor            [2]float64
		wantGuaranteed       float64
	}{
		{"floor from in-force", "{from_inforce: floor, default: 0.02}", "0.034", [2]float64{0.02, 0.015}, 0},
		{"floor from table", "{from_table: floors.csv}", "0.034", [2]float64{0.02, 0.015}, 0},
		{"renewal from in-force", "0.02", "{from_inforce: renewal, default: 0.034}", [2]float64{0.02, 0.02}, 0.02},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const basis = `format_version: 2
interest_sensitive_whole_life:
  increase: credited_to_fund
  accumulation_rate:
    guarantee_months: 12
    stub: {rate: 0.034}
    renewal: {rate: RENEWAL}
    floor: FLOOR
`
			dir := t.TempDir()
			p := filepath.Join(dir, "basis.yaml")
			yaml := strings.NewReplacer("FLOOR", tc.floor, "RENEWAL", tc.renewal).Replace(basis)
			if err := os.WriteFile(p, []byte(yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "floors.csv"), []byte("plan_code,value\nA,0.02\nB,0.015\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			b, err := loadFixture(t, p)
			if err != nil {
				t.Fatal(err)
			}
			for i, policy := range []Policy{
				{PlanCode: "A"},
				{PlanCode: "B", Attrs: map[string]string{"floor": "0.015", "renewal": "0.038"}},
			} {
				w, err := b.ISWL.For(policy)
				if err != nil {
					t.Fatal(err)
				}
				if w.AccumulationRate.Floor != tc.wantFloor[i] || w.GuaranteedRate != tc.wantGuaranteed {
					t.Errorf("plan %s: floor and guarantee = %v, %v, want %v, %v",
						policy.PlanCode, w.AccumulationRate.Floor, w.GuaranteedRate, tc.wantFloor[i], tc.wantGuaranteed)
				}
			}
		})
	}
}
