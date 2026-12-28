package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// blankInWords are the numbers whose blank is not one number, with a file
// that gives the block they are in, a value for the other rule and what a policy
// resolves to.
var blankInWords = map[string]struct {
	file  string
	value float64
	of    func(b *assumptions.PolicyBasis) any
}{
	"account_value.contract.minimum_cash_value.present_value_test.maturity_years": {"us_stat/d1_fda.yaml", 11, func(b *assumptions.PolicyBasis) any {
		return b.AccountValue.Terms.MinimumCashValue.PresentValueTest.MaturityYears
	}},
	"account_value.contract.minimum_cash_value.maturity_income.maturity_years": {"us_stat/d1_fda.yaml", 11, func(b *assumptions.PolicyBasis) any {
		return b.AccountValue.Terms.MinimumCashValue.MaturityIncome.MaturityYears
	}},
	"fixed_indexed_annuity.contract.minimum_cash_value.maturity_income.maturity_years": {"us_stat/ag35_fia.yaml", 11, func(b *assumptions.PolicyBasis) any {
		return b.FixedIndexedAnnuity.Terms.MinimumCashValue.MaturityIncome.MaturityYears
	}},
	"account_value.contract.minimum_cash_value.redetermination.every_years": {"us_stat/d1_fda.yaml", 5, func(b *assumptions.PolicyBasis) any {
		return b.AccountValue.Terms.MinimumCashValue.RedeterminedEvery
	}},
	"fixed_indexed_annuity.contract.minimum_cash_value.redetermination.every_years": {"us_stat/ag35_fia.yaml", 5, func(b *assumptions.PolicyBasis) any {
		return b.FixedIndexedAnnuity.Terms.MinimumCashValue.RedeterminedEvery
	}},
	"universal_life.charges.guaranteed.per_premium_charge": {"liability_assumptions_ul.yaml", 2, func(b *assumptions.PolicyBasis) any {
		return b.UniversalLife.Guaranteed.Set
	}},
	"universal_life.charges.guaranteed.policy_fee_monthly": {"liability_assumptions_ul.yaml", 5, func(b *assumptions.PolicyBasis) any {
		return b.UniversalLife.Guaranteed.Set
	}},
	"universal_life.charges.guaranteed.pct_of_av_annual": {"liability_assumptions_ul.yaml", 0.01, func(b *assumptions.PolicyBasis) any {
		return b.UniversalLife.Guaranteed.Set
	}},
	"indexed_universal_life.charges.guaranteed.per_premium_charge": {"liability_assumptions_iul.yaml", 2, func(b *assumptions.PolicyBasis) any {
		return b.IndexedUniversalLife.PolicyUL.Guaranteed.Set
	}},
	"indexed_universal_life.charges.guaranteed.policy_fee_monthly": {"liability_assumptions_iul.yaml", 5, func(b *assumptions.PolicyBasis) any {
		return b.IndexedUniversalLife.PolicyUL.Guaranteed.Set
	}},
	"indexed_universal_life.charges.guaranteed.pct_of_av_annual": {"liability_assumptions_iul.yaml", 0.01, func(b *assumptions.PolicyBasis) any {
		return b.IndexedUniversalLife.PolicyUL.Guaranteed.Set
	}},
	"interest_sensitive_whole_life.guaranteed_rate": {"liability_assumptions_iswl.yaml", 0.03, func(b *assumptions.PolicyBasis) any {
		return b.ISWL.GuaranteedRate
	}},
	"universal_life.premium_stop_age": {"liability_assumptions_ul.yaml", 65, func(b *assumptions.PolicyBasis) any {
		return b.UniversalLife.PremiumStopAge
	}},
	"indexed_universal_life.premium_stop_age": {"liability_assumptions_iul.yaml", 65, func(b *assumptions.PolicyBasis) any {
		return b.IndexedUniversalLife.PolicyUL.PremiumStopAge
	}},
	"eti_election": {"liability_assumptions_wl.yaml", 1, func(b *assumptions.PolicyBasis) any { return b.ETIElection }},
	"maturity_age": {"liability_assumptions_wl.yaml", 100, func(b *assumptions.PolicyBasis) any { return b.MaturityAge }},
	"universal_life.maturity_age": {"liability_assumptions_ul.yaml", 100, func(b *assumptions.PolicyBasis) any {
		return b.UniversalLife.MaturityAge()
	}},
	"indexed_universal_life.maturity_age": {"liability_assumptions_iul.yaml", 100, func(b *assumptions.PolicyBasis) any {
		return b.IndexedUniversalLife.PolicyUL.MaturityAge()
	}},
	"dividends.terminal_dividend_scalar": {"liability_assumptions_wl_par.yaml", 0.5, func(b *assumptions.PolicyBasis) any {
		return [2]any{b.Dividends.TerminalScalar, b.Dividends.TerminalScalarGiven()}
	}},
	// No default: its key left out is refused (standard loans need a rate).
	"policy_loans.credited_rate_on_collateral": {"ul_loans.yaml", 0.03, nil},
}

// blankInWordsElsewhere are the others, with the tests that say what a blank
// rule of them runs at (assumptions: the grade-off takes both ages, and the
// post-level term fixture one sex).
var blankInWordsElsewhere = map[string]string{
	"mortality.rated_age_grade_off.start_age": "TestBlankGradeOffIsFullRating",
	"mortality.rated_age_grade_off.end_age":   "TestBlankGradeOffIsFullRating",
	"post_level_term.level_policy_fee_annual": "TestBlankPostLevelFees",
}

// ACT-351: a rule left blank is written as the number its key left out runs
// at, as the loader declares it, or blank (value: ~) where that is not one
// number. A rule list the page holds whole is written as it is.
func TestBlankRuleWritten(t *testing.T) {
	words := 0
	for _, f := range assumptionFields {
		if f.Kind != kindVNumber {
			continue
		}
		male := map[string]any{"sex": "male"}
		rules := []any{map[string]any{"when": male, "value": 0.5}, map[string]any{"when": map[string]any{}, "value": nil}}
		text, err := emitField(f, rules, "", "")
		raw := []any{map[string]any{"when": map[string]any{}, "raw": []any{
			map[string]any{"sex": "male", "from_inforce": "c"}, map[string]any{"value": nil}}}}
		rawText, rawErr := emitField(f, raw, "", "")
		if err != nil || rawErr != nil {
			t.Errorf("%s: %v, %v", f.Key, err, rawErr)
			continue
		}
		if !strings.Contains(rawText, "value: null") && !strings.Contains(rawText, "value: ~") {
			t.Errorf("%s: a list held whole is written %s", f.Key, rawText)
		}
		if strings.Contains(text, "{value: ~}") {
			words++
			if _, ok := blankInWords[f.Key]; !ok && blankInWordsElsewhere[f.Key] == "" {
				t.Errorf("%s: a blank rule is written blank; say in blankInWords what it runs at", f.Key)
			}
			continue
		}
		if b, ok := assumptions.NumericBlank(f.Key); ok {
			if x, number := b.Number(); number && !strings.Contains(text, fmt.Sprintf("{value: %s}", fmtNum(x))) {
				t.Errorf("%s: declared blank %s, written %s", f.Key, b.Value, text)
			}
		}
	}
	if words != len(blankInWords)+len(blankInWordsElsewhere) {
		t.Errorf("%d numbers written blank, want %d", words, len(blankInWords)+len(blankInWordsElsewhere))
	}
}

// A blank rule of each number whose blank is not one number loads, and its
// policies resolve to what they do with the key left out; the collateral's
// rate, which has no default, is 0 as for a policy a table has no row for.
func TestBlankInWordsRunsAsLeftOut(t *testing.T) {
	for key, c := range blankInWords {
		f, _ := fieldByKey(key)
		load := func(value string) (*assumptions.PolicyBasis, error) {
			base, err := filepath.Abs("../../testdata/" + c.file)
			if err != nil {
				t.Fatal(err)
			}
			text := " " + value + "\n"
			parts := strings.Split(key, ".")
			for i := len(parts) - 1; i >= 0; i-- {
				if i == len(parts)-1 {
					text = strings.Repeat("  ", i) + parts[i] + ":" + text
				} else {
					text = strings.Repeat("  ", i) + parts[i] + ":\n" + text
				}
			}
			dir := t.TempDir()
			if i := strings.Index(key, ".minimum_cash_value."); i > 0 { // the options need a minimum
				with := filepath.Join(dir, "minimum.yaml")
				text := "format_version: 2\nextends: " + base + "\n" + strings.Replace(key[:i], ".contract", ":\n  contract:\n    minimum_cash_value: {premium_pct: 0.875}\n", 1)
				if err := os.WriteFile(with, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				base = with
			}
			p := filepath.Join(dir, "x.yaml")
			if err := os.WriteFile(p, []byte("format_version: 2\nextends: "+base+"\n"+text), 0o644); err != nil {
				t.Fatal(err)
			}
			b, err := loadFixture(t, p)
			if err != nil {
				return nil, err
			}
			pb, err := b.For(assumptions.Policy{Sex: assumptions.Female, IssueAge: 45})
			return &pb, err
		}
		rules, err := emitField(f, []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": c.value}, map[string]any{"when": map[string]any{}, "value": nil}}, "", strings.Repeat("  ", strings.Count(key, ".")))
		if err != nil {
			t.Errorf("%s: %v", key, err)
			continue
		}
		got, err := load(rules)
		if err != nil {
			t.Errorf("%s: a blank rule does not load: %v", key, err)
			continue
		}
		if c.of == nil {
			if r := got.PolicyLoans.Credited; len(r) != 1 || r[0] != 0 {
				t.Errorf("%s: a blank rule credits %v, want 0", key, r)
			}
			continue
		}
		left, err := load("~")
		if err != nil {
			t.Errorf("%s left out: %v", key, err)
			continue
		}
		if c.of(got) != c.of(left) {
			t.Errorf("%s: a blank rule runs at %v, left out at %v", key, c.of(got), c.of(left))
		}
	}
}

// A premium mode's blank is each policy's own mode: Any other on Default is
// written blank, in the rules the page holds whole too, and the file loads
// with no mode for those policies.
func TestBlankModeRuleLoads(t *testing.T) {
	f, _ := fieldByKey("premium.mode")
	base, err := filepath.Abs("../../testdata/liability_assumptions_term_rates.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for name, rules := range map[string][]any{
		"value": {map[string]any{"when": map[string]any{"sex": "male"}, "value": "monthly"}, map[string]any{"when": map[string]any{}, "value": nil}},
		"whole list": {map[string]any{"when": map[string]any{}, "raw": []any{
			map[string]any{"sex": "male", "value": "monthly"}, map[string]any{"value": nil}}}},
	} {
		text, err := emitField(f, rules, "", "")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		p := filepath.Join(t.TempDir(), "mode.yaml")
		if err := os.WriteFile(p, []byte("format_version: 2\nextends: "+base+"\npremium:\n  mode:"+text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := assumptions.LoadBasis(p)
		if err != nil {
			t.Errorf("%s: %q does not load: %v", name, text, err)
			continue
		}
		for sex, want := range map[assumptions.Sex]string{assumptions.Male: "monthly", assumptions.Female: ""} {
			if got, err := b.Premium.Mode.For(assumptions.Policy{Sex: sex}); err != nil || got != want {
				t.Errorf("%s: %v runs at %q, want %q: %v", name, sex, got, want, err)
			}
		}
	}
}
