package assumptions

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// A rule with no value gives its policies what the key left out does, and
// a list of only such rules loads as the key left out, in a file with no
// link. The other policies keep the value typed.
func TestValuelessRules(t *testing.T) {
	rates, err := scenarios.LoadInterestRates("../testdata/interest_scenarios_3.yaml")
	if err != nil {
		t.Fatal(err)
	}
	load := func(t *testing.T, file, text string) (*Basis, error) {
		t.Helper()
		base := absPath(t, "../testdata/"+file)
		p := filepath.Join(t.TempDir(), "rules.yaml")
		if err := os.WriteFile(p, []byte("extends: "+base+"\n"+text), 0o644); err != nil {
			t.Fatal(err)
		}
		return LoadBasisWith(p, LoadOptions{InterestRates: &rates})
	}
	male, female := Policy{Sex: Male, PlanCode: "X"}, Policy{Sex: Female, PlanCode: "X"}
	type part func(b *Basis, p Policy) (any, error)
	shock := func(b *Basis, p Policy) (any, error) {
		_, s, err := b.PostLevelTerm.For(p)
		return s, err
	}
	for _, c := range []struct {
		key, file, block, value string // block: the lines above the key's list
		of                      part
	}{
		{"cash_values", "liability_assumptions_term.yaml", "cash_values:", "{pct_of_face: {by_policy_year: [0.375]}}", func(b *Basis, p Policy) (any, error) { return b.CashValues.For(p) }},
		{"death_benefit", "liability_assumptions_endowment.yaml", "death_benefit:", "{face_by_policy_year: [1, 0.9]}", func(b *Basis, p Policy) (any, error) { return b.DeathBenefit.For(p) }},
		{"limited_death_benefit", "liability_assumptions.yaml", "limited_death_benefit:", "{periods: [{to_month: 12, face_share: 0.375}]}", func(b *Basis, p Policy) (any, error) { return b.LimitedDeathBenefit.For(p) }},
		{"accidental_death_share", "liability_assumptions.yaml", "limited_death_benefit: {periods: [{to_month: 12, face_share: 0.375}], accidental_deaths: full_face}\naccidental_death_share:", "[{to_age: 64, share: 0.375}, {share: 0.5}]", func(b *Basis, p Policy) (any, error) { return b.AccidentalDeathShare.For(p) }},
		{"shock_lapse_by_jump_ratio", "liability_assumptions_term_plt.yaml", "post_level_term:\n  shock_lapse_basis: ~\n  shock_lapse_by_jump_ratio:", "[[1.2, 0.375]]", shock},
		{"scalar_while_guaranteed", "liability_assumptions_ulsg.yaml", "lapse:\n  scalar_while_guaranteed:", "0.8", func(b *Basis, p Policy) (any, error) { return b.UniversalLife.LapseScalarWhileGuaranteed.For(p) }},
		// Blanks that are another setting, not a number.
		{"level_policy_fee_annual", "liability_assumptions_term_plt.yaml", "post_level_term:\n  level_policy_fee_annual:", "10", func(b *Basis, p Policy) (any, error) {
			plt, _, err := b.PostLevelTerm.For(p)
			return plt.LevelFee, err // the ART fee
		}},
		{"guaranteed_art_premium_per_1000", "liability_assumptions_term_plt.yaml", "post_level_term:\n  guaranteed_art_premium_per_1000:", "{start_age: 45, rates: [5, 6]}", func(b *Basis, p Policy) (any, error) {
			plt, _, err := b.PostLevelTerm.For(p)
			return []any{plt.HasGuaranteed, plt.GuaranteedART}, err // no guaranteed scale
		}},
		{"terminal_dividend_scalar", "liability_assumptions_wl_par.yaml", "dividends:\n  dividend_scale_scalar: 0.8\n  terminal_dividend_scalar:", "0.5", func(b *Basis, p Policy) (any, error) {
			d, err := b.Dividends.For(p)
			if err != nil {
				return nil, err
			}
			return []any{d.TerminalScalar, d.TerminalScalarGiven()}, nil // the dividend scale scalar
		}},
	} {
		t.Run(c.key, func(t *testing.T) {
			get := func(rules string, p Policy) any {
				t.Helper()
				b, err := load(t, c.file, c.block+" "+rules+"\n")
				if err != nil {
					t.Fatalf("%s: %v", rules, err)
				}
				v, err := c.of(b, p)
				if err != nil {
					t.Fatalf("%s: %v", rules, err)
				}
				return v
			}
			out, typed := get("~", male), get(c.value, female)
			if reflect.DeepEqual(out, typed) {
				t.Fatal("the value typed is the blank: nothing to tell apart")
			}
			mixed := "[{sex: female, value: " + c.value + "}, {sex: male}]"
			if got := get(mixed, male); !reflect.DeepEqual(got, out) {
				t.Errorf("male gets %+v, the key left out %+v", got, out)
			}
			if got := get(mixed, female); !reflect.DeepEqual(got, typed) {
				t.Errorf("female gets %+v, want %+v", got, typed)
			}
			for _, only := range []string{"[{}]", "[{sex: male}, {}]", "[{sex: male, value: ~}, {value: ~}]"} {
				if got := get(only, male); !reflect.DeepEqual(got, out) {
					t.Errorf("%s: male gets %+v, the key left out %+v", only, got, out)
				}
			}
		})
	}
	// Both grade-off ages with no value: the full rating.
	for ages, want := range map[string]*RatedAgeGradeOff{"start_age: [{sex: female, value: 70}, {}], end_age: [{sex: female, value: 90}, {}]": nil, "start_age: [{}], end_age: [{}]": nil,
		"start_age: [{sex: male, value: 70}, {}], end_age: [{sex: male, value: 90}, {}]": {StartAge: 70, EndAge: 90}} {
		b, err := load(t, "liability_assumptions_spia.yaml", "mortality:\n  rated_age_grade_off: {"+ages+"}\n")
		if err != nil {
			t.Fatal(err)
		}
		if got, err := b.MortalityRatedAgeGradeOff.For(male); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v (%v), want %+v", ages, got, err, want)
		}
	}
	// One age with no value for a policy is refused, as one left out of the
	// file is; a policy with both runs.
	for _, ages := range []string{"start_age: [{sex: female, value: 60}, {}], end_age: 80", "start_age: 60, end_age: [{sex: female, value: 80}, {}]"} {
		b, err := load(t, "liability_assumptions_spia.yaml", "mortality:\n  rated_age_grade_off: {"+ages+"}\n")
		if err != nil {
			t.Fatal(err)
		}
		if got, err := b.MortalityRatedAgeGradeOff.For(male); err == nil || !strings.Contains(err.Error(), "needs both start_age and end_age (one is blank for this policy)") {
			t.Errorf("%s: %+v (%v), want refused", ages, got, err)
		}
		if got, err := b.MortalityRatedAgeGradeOff.For(female); err != nil || !reflect.DeepEqual(got, &RatedAgeGradeOff{StartAge: 60, EndAge: 80}) {
			t.Errorf("%s: %+v (%v) for a policy with both", ages, got, err)
		}
	}
	// A list of only such rules counts as no cash values (a reserve method's
	// check, a product's blocks).
	b, err := load(t, "liability_assumptions_term.yaml", "cash_values: [{sex: male}, {}]\n")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(b.CashValues.Values()); n != 0 {
		t.Errorf("%d cash values, want none", n)
	}
	// An in-force column with no default, blank for a policy: the blank too
	// (it was an error).
	b, err = load(t, "liability_assumptions_ulsg.yaml", "lapse:\n  scalar_while_guaranteed: {from_inforce: held_adj}\n")
	if err != nil {
		t.Fatal(err)
	}
	for cell, want := range map[string]float64{"": 1, "0.7": 0.7} {
		if got, err := b.UniversalLife.LapseScalarWhileGuaranteed.For(Policy{Attrs: map[string]string{"held_adj": cell}}); err != nil || got != want {
			t.Errorf("column %q gives %v (%v), want %v", cell, got, err, want)
		}
	}
	if _, err := load(t, "liability_assumptions.yaml", "cash_values: [{sex: male, value: {}}]\n"); err == nil || !strings.Contains(err.Error(), "give one of") {
		t.Errorf("an empty block is not refused: %v", err)
	}
}
