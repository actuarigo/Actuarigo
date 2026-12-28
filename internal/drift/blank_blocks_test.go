package drift

import (
	"fmt"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

const (
	improvement = "mortality.improvement."
	dynamic     = "lapse.dynamic."
	crediting   = "account_value.crediting."
	fdaMVA      = "account_value.contract.market_value_adjustment."
	fiaMVA      = "fixed_indexed_annuity.contract.market_value_adjustment."
	iswlMVA     = "interest_sensitive_whole_life.market_value_adjustment."
)

// blockCase is a run that shows a number inside a block; with are pairs of
// a key and its value.
func blockCase(run, line string, male float64, with ...string) operatorCase {
	c := operatorCase{run: run, line: line, male: male, block: true, with: map[string]string{}}
	for i := 0; i < len(with); i += 2 {
		c.with[with[i]] = with[i+1]
	}
	return c
}

func (c operatorCase) wholeNumber() operatorCase {
	c.whole = true
	return c
}

// flatImprovement is an improvement by a flat rate alone.
func flatImprovement(male float64, with ...string) operatorCase {
	return blockCase("alm", "fda", male, append([]string{improvement + "scale", "null", improvement + "base_year", "null", improvement + "rate", "0.05"}, with...)...)
}

func dynamicLapse(male float64, with ...string) operatorCase {
	return blockCase("alm", "fda", male, append([]string{dynamic + "market_rate.rate", "0.06", dynamic + "sensitivity", "10"}, with...)...)
}

func flexMVA(male float64, with ...string) operatorCase {
	return blockCase("av", "fda_flex", male, with...)
}

// risingRates is a rate by age, each above the one before.
func risingRates() string {
	var b strings.Builder
	for i := range 121 {
		fmt.Fprintf(&b, ", %v", 1+float64(i)/10)
	}
	return "[" + b.String()[2:] + "]"
}

// sameBlock are the blocks that are another's, read by the same code: each
// number's declaration must be the other's.
var sameBlock = map[string]string{
	"universal_life.crediting.":                        crediting,
	"indexed_universal_life.crediting.":                crediting,
	"interest_sensitive_whole_life.accumulation_rate.": crediting,
	crediting + "issue.":                               crediting + "stub.", // no golden record credits it
	fiaMVA:                                             fdaMVA,
	iswlMVA:                                            fdaMVA,
	"fixed_indexed_annuity.contract.minimum_cash_value.": "account_value.contract.minimum_cash_value.",
	"post_level_term.guaranteed_art_premium_per_1000.":   "post_level_term.art_premium_per_1000.",
}

// blankBlockCases are the numbers inside a block that varies by policy.
var blankBlockCases = map[string]operatorCase{
	improvement + "rate":      flatImprovement(0.05),
	improvement + "base_year": flatImprovement(2000).wholeNumber(),
	improvement + "last_year": flatImprovement(2020).wholeNumber(),
	improvement + "years":     flatImprovement(1).wholeNumber(),

	dynamic + "sensitivity":        dynamicLapse(20),
	dynamic + "floor":              dynamicLapse(1.5),
	dynamic + "cap":                dynamicLapse(0.5),
	dynamic + "market_rate.rate":   dynamicLapse(0.08),
	dynamic + "market_rate.scalar": dynamicLapse(2, dynamic+"market_rate.rate", "null", dynamic+"market_rate.tenor", "5y"),
	dynamic + "market_rate.spread": dynamicLapse(0.02, dynamic+"market_rate.rate", "null", dynamic+"market_rate.tenor", "5y"),

	crediting + "guarantee_months": blockCase("alm", "fda", 24).wholeNumber(),
	crediting + "floor":            blockCase("alm", "fda", 0.08),
	crediting + "ceiling":          blockCase("alm", "fda", 0.02),
	crediting + "stub.rate":        blockCase("alm", "fda", 0.08),
	crediting + "stub.scalar":      blockCase("alm", "fda", 2, crediting+"stub.rate", "null", crediting+"stub.tenor", "5y"),
	crediting + "stub.spread":      blockCase("alm", "fda", 0.02, crediting+"stub.rate", "null", crediting+"stub.tenor", "5y"),
	crediting + "renewal.rate":     blockCase("alm", "fda", 0.08, crediting+"renewal.tenor", "null", crediting+"renewal.scalar", "null", crediting+"renewal.spread", "null"),
	crediting + "renewal.scalar":   blockCase("alm", "fda", 2),
	crediting + "renewal.spread":   blockCase("alm", "fda", 0.02),

	fdaMVA + "floor":              flexMVA(0.05),
	fdaMVA + "cap":                flexMVA(-0.05),
	fdaMVA + "market_rate.rate":   flexMVA(0.2, fdaMVA+"market_rate.tenor", "null", fdaMVA+"market_rate.scalar", "null", fdaMVA+"market_rate.spread", "null"),
	fdaMVA + "market_rate.scalar": flexMVA(2),
	fdaMVA + "market_rate.spread": flexMVA(0.05),
	fiaMVA + "period_months":      blockCase("main", "fia", 60, fiaMVA+"market_rate.tenor", "5y", fiaMVA+"reference_rate", "0.02").wholeNumber(),
	fiaMVA + "reference_rate":     blockCase("main", "fia", 0.2, fiaMVA+"market_rate.tenor", "5y"),

	"post_level_term.art_modal_factors.annual":       blockCase("plt", "term_plt", 0.5),
	"post_level_term.art_modal_factors.monthly":      blockCase("plt", "term_plt", 0.1),
	"premium.modal_factors.annual":                   blockCase("rates", "term_rates", 0.5),
	"premium.modal_factors.quarterly":                blockCase("rates", "term_rates", 0.9),
	"premium.modal_factors.monthly":                  blockCase("rates", "term_rates", 0.2),
	"post_level_term.art_premium_per_1000.start_age": blockCase("plt", "term_plt", 10, "post_level_term.art_premium_per_1000.rates", risingRates()).wholeNumber(),
}

// blankBlockNotShown is why a declared number inside a block is in no case.
func blankBlockNotShown(d yamlx.NumericField) string {
	switch key := d.Key; {
	case d.List:
		return "a list: a rule gives it whole, with its block"
	case key == "discount_rate", strings.HasPrefix(key, "mortality.toward."), strings.Contains(key, ".rate.model805."):
		return "one value for every policy: rules are refused"
	case key == fdaMVA+"period_months", key == iswlMVA+"period_months":
		return "a typed one must be the guarantee period, so runs as the blank: TestOperatorOverNoneInBlock (assumptions); the FIA's is shown"
	case strings.HasPrefix(key, "death_benefit.face_growth."):
		return "a number of it given by rules is not applied (ACT-420): TestOperatorOverNoneInBlock (assumptions)"
	case strings.HasSuffix(key, "modal_factors.semiannual"), key == "post_level_term.art_modal_factors.quarterly":
		return "no record of the line pays so"
	}
	return ""
}

// A number inside a block given no value for a policy runs as the block
// without it, and Scale and Add reach it only where its blank stands for a
// number (TestBlankRuleRunsAsLeftOut, inside the blocks).
func TestBlankBlockNumberRunsAsLeftOut(t *testing.T) {
	t.Parallel()
	top := map[string]bool{}
	for _, n := range assumptions.VariedNumbers() {
		top[n.Key] = true
	}
	declared := map[string]yamlx.NumericField{}
	for _, n := range yamlx.NumericFields(assumptions.FileShape()) {
		if strings.Contains(n.Key, "[]") || top[n.Key] {
			continue
		}
		declared[n.Key] = n
	}
	for key, n := range declared {
		shared := false
		for own, other := range sameBlock {
			rest, ok := strings.CutPrefix(key, own)
			if o, has := declared[other+rest]; ok && has {
				shared = true
				if o.BlankDefault != n.BlankDefault {
					t.Errorf("%s declares the blank %+v, %s %+v", key, n.BlankDefault, o.Key, o.BlankDefault)
				}
			}
		}
		if _, ok := blankBlockCases[key]; !ok && !shared && blankBlockNotShown(n) == "" {
			t.Errorf("%s: no run for it: add one to blankBlockCases, or say why in blankBlockNotShown", key)
		}
	}
	for key, c := range blankBlockCases {
		n, ok := declared[key]
		if !ok {
			t.Errorf("%s is no declared number inside a block: take it off blankBlockCases", key)
			continue
		}
		// NeedsBase: an operator over a number its block leaves out is refused.
		d := assumptions.VariedNumber{Key: key, NeedsBase: true, BlankDefault: n.BlankDefault}
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			blankForms(t, c, d, "null", func(v variant, value string) map[string]string {
				keys := map[string]string{}
				for k, x := range c.with {
					keys[k] = x
				}
				keys[key] = value
				return keys
			})
		})
	}
}
