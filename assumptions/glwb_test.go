package assumptions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The FIA rider loads as written, its withdrawal table varying by sex.
func TestLoadGLWBFIA(t *testing.T) {
	b, err := loadFixture(t, "../testdata/fia_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	g := b.FixedIndexedAnnuity.GLWB
	if g == nil {
		t.Fatal("no glwb")
	}
	want := GLWBRollUp{Rate: 0.07, Type: RollUpSimple, Years: 10, From: RollUpFromIssue, UntilFirstWithdrawal: true}
	if g.RollUp != want || g.Ratchet != RatchetAnnual || !g.RatchetAfterWithdrawals || g.Efficiency != 1 || g.ExcessTreatment != ExcessProRata ||
		g.FeePct != 0.0095 || g.ByPolicyYear || len(g.LapseFactor) != 3 || g.LapseFactor[2] != (Step{At: 2, Value: 0.2}) {
		t.Fatalf("glwb %+v", g)
	}
	for _, c := range []struct {
		sex  Sex
		at65 float64
	}{{Female, 0.050}, {Male, 0.055}} {
		pb, err := b.For(Policy{Sex: c.sex, IssueAge: 60})
		if err != nil {
			t.Fatal(err)
		}
		p := pb.FixedIndexedAnnuity.GLWB
		if p == nil || StepAt(p.WithdrawalPct, 65) != c.at65 || StepAt(p.UtilizationByAge, 67) != 0.50 {
			t.Fatalf("%v: %+v", c.sex, p)
		}
	}
	// The base has no rider.
	base, err := loadFixture(t, "../testdata/liability_assumptions_fia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := base.For(Policy{Sex: Female, IssueAge: 60})
	if err != nil || base.FixedIndexedAnnuity.GLWB != nil || pb.FixedIndexedAnnuity.GLWB != nil {
		t.Fatalf("base: %v %+v", err, base.FixedIndexedAnnuity.GLWB)
	}
}

// The benefit-base features of income FIAs: fia_glwb_income.yaml over
// fia_glwb.yaml, and their defaults.
func TestLoadGLWBIncome(t *testing.T) {
	b, err := loadFixture(t, "../testdata/fia_glwb_income.yaml")
	if err != nil {
		t.Fatal(err)
	}
	g := b.FixedIndexedAnnuity.GLWB
	want := GLWBRollUp{Rate: 0.02, Type: RollUpCreditedInterest, Multiplier: 1.5, Years: 10, From: RollUpFromIssue, UntilFirstWithdrawal: true}
	if g.RollUp != want || g.BaseBonus != 0.35 || g.BaseBonusMonths != 18 || g.IncomeIncrease != IncomeIncreaseCredited || g.IncomeAfterYears != 5 ||
		g.IncomeMinAge != 60 || !g.FeeAnnual || g.CreditedMultiplier() != 1.5 {
		t.Fatalf("glwb %+v", g)
	}
	b, err = loadFixture(t, "../testdata/fia_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	g = b.FixedIndexedAnnuity.GLWB
	if g.BaseBonus != 0 || g.BaseBonusMonths != 12 || g.IncomeIncrease != IncomeIncreaseNone || g.IncomeAfterYears != 0 || g.IncomeMinAge != 0 ||
		g.FeeAnnual || g.CreditedMultiplier() != 1 {
		t.Fatalf("defaults %+v", g)
	}
}

// The FDA rider takes the same keys under account_value; utilization by
// policy year.
func TestLoadGLWBFDA(t *testing.T) {
	b, err := loadFixture(t, "../testdata/fda_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 65, PlanCode: "SPDA7"})
	if err != nil {
		t.Fatal(err)
	}
	g := pb.AccountValue.GLWB
	if g == nil || g.RollUp.Type != RollUpCompound || g.RollUp.From != RollUpFromValuation || g.RollUp.UntilFirstWithdrawal || g.RatchetAfterWithdrawals ||
		!g.ByPolicyYear || len(g.UtilizationByPolicyYear) != 10 || g.Efficiency != 0.9 || g.ExcessTreatment != ExcessDollarForDollar || g.LapseFactor != nil {
		t.Fatalf("glwb %+v", g)
	}
}

// Step tables: the value at the last point at or below, the first below
// the table.
func TestStepAt(t *testing.T) {
	s := []Step{{60, 0.1}, {65, 0.5}, {70, 0.8}}
	for x, want := range map[float64]float64{50: 0.1, 60: 0.1, 64: 0.1, 65: 0.5, 69.5: 0.5, 70: 0.8, 99: 0.8} {
		if got := StepAt(s, x); got != want {
			t.Errorf("StepAt(%v) = %v, want %v", x, got, want)
		}
	}
	if StepAt(nil, 1) != 0 {
		t.Error("empty table")
	}
}

func TestLoadGLWBRejected(t *testing.T) {
	raw, err := os.ReadFile("../testdata/fia_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	base := strings.Replace(string(raw), "extends: liability_assumptions_fia.yaml", "extends: "+filepath.Join(td, "liability_assumptions_fia.yaml"), 1)
	replace := func(old, new string) string {
		if !strings.Contains(base, old) {
			t.Fatalf("fixture has no %q", old)
		}
		return strings.Replace(base, old, new, 1)
	}
	const key = "fixed_indexed_annuity.contract.glwb"
	for _, c := range []struct{ text, want string }{
		{replace("      lives: single\n", "      lives: joint\n"), key + ".lives: joint is not yet supported"},
		{replace("type: simple", "type: linear"), key + `.roll_up.type "linear" must be compound, simple or credited_interest_multiple`},
		{replace("from: issue", "from: purchase"), `roll_up.from "purchase" must be issue or valuation`},
		{replace("ratchet: annual", "ratchet: quarterly"), `ratchet "quarterly" must be annual or none`},
		{replace("excess_treatment: pro_rata", "excess_treatment: proportional"), `excess_treatment "proportional" must be pro_rata or dollar_for_dollar`},
		{replace("{age: 70, value: 0.80}", "{age: 70, value: 0.40}"), key + ".utilization_by_age[2].value = 0.4 is below the value before it (0.5): utilization is cumulative"},
		{replace("{age: 70, value: 0.80}", "{age: 64, value: 0.80}"), key + ".utilization_by_age[2].age = 64 must be above the age before it (65)"},
		{replace("{age: 75, value: 0.95}", "{age: 75, value: 1.95}"), "utilization_by_age[3].value = 1.95 is outside [0, 1]"},
		{replace("      utilization_by_age:", "      utilization_by_policy_year: [0.1]\n      utilization_by_age:"), "give utilization_by_age or utilization_by_policy_year, not both"},
		{replace("efficiency: 1.0", "efficiency: 1.2"), key + ".efficiency = 1.2 is outside [0, 1]"},
		{replace("fee_pct: 0.0095", "fee_pct: -0.01"), key + ".fee_pct = -0.01 is outside [0, 1]"},
		{replace("{moneyness: 1.5, value: 0.5}", "{moneyness: 0.5, value: 0.5}"), "lapse_factor_by_moneyness[1].moneyness = 0.5 must be above the moneyness before it (1)"},
		{replace("      efficiency: 1.0\n", "      efficiency: 1.0\n      step_up: annual\n"), `unknown field "step_up"`},
		{replace("type: simple", "type: simple, multiplier: 1.5"), key + ".roll_up.multiplier is for type credited_interest_multiple"},
		{replace("type: simple", "type: credited_interest_multiple, multiplier: -1"), key + ".roll_up.multiplier = -1 must not be negative"},
		{replace("      lives: single\n", "      lives: single\n      benefit_base_bonus_pct: -0.1\n"), key + ".benefit_base_bonus_pct = -0.1 must not be negative"},
		{replace("      lives: single\n", "      lives: single\n      benefit_base_bonus_months: 0\n"), key + ".benefit_base_bonus_months = 0 must be at least 1"},
		{replace("      lives: single\n", "      lives: single\n      income_increase: cola\n"), key + `.income_increase "cola" must be none or credited_interest`},
		{replace("until_first_withdrawal: true", "until_first_withdrawal: false") + "      income_increase: credited_interest\n",
			"income_increase credited_interest raises the income of contracts withdrawing, and roll_up.until_first_withdrawal: false rolls it up too"},
		{replace("      lives: single\n", "      lives: single\n      income_available: {after_policy_years: -1}\n"), key + ".income_available.after_policy_years = -1 must not be negative"},
		{replace("      lives: single\n", "      lives: single\n      income_available: {min_age: 60, max_age: 80}\n"), `unknown field "max_age"`},
		{replace("      lives: single\n", "      lives: single\n      fee_timing: quarterly\n"), key + `.fee_timing "quarterly" must be monthly or annual`},
	} {
		path := filepath.Join(t.TempDir(), "fia.yaml")
		os.WriteFile(path, []byte(c.text), 0o644)
		if _, err := LoadBasis(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("err %v\nwant mention of %q", err, c.want)
		}
	}
}

// A policy no withdrawal rule matches is an error, naming the key.
func TestGLWBVaryingNoRule(t *testing.T) {
	raw, err := os.ReadFile("../testdata/fia_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	text := strings.Replace(string(raw), "extends: liability_assumptions_fia.yaml", "extends: "+filepath.Join(td, "liability_assumptions_fia.yaml"), 1)
	text = strings.Replace(text, "      - {value: [{age: 55, value: 0.045}", "      - {sex: male, value: [{age: 55, value: 0.045}", 1)
	path := filepath.Join(t.TempDir(), "fia.yaml")
	os.WriteFile(path, []byte(text), 0o644)
	b, err := loadFixture(t, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.For(Policy{Sex: Female, IssueAge: 60, UWClass: "x"}); err != nil {
		t.Fatalf("female: %v", err)
	}
	b2 := *b.FixedIndexedAnnuity.GLWB
	b2.WithdrawalPct.rules = b2.WithdrawalPct.rules[1:]
	if _, err := b2.For(Policy{Sex: Female, IssueAge: 60}); err == nil || !strings.Contains(err.Error(), "fixed_indexed_annuity.contract.glwb.withdrawal_pct_by_age") {
		t.Fatalf("err %v", err)
	}
	if !slices.Equal(b.FixedIndexedAnnuity.GLWB.WithdrawalPct.Attributes(), []string{"sex"}) {
		t.Fatal("attributes")
	}
}
