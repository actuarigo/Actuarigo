package assumptions

import (
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func TestSettingsOf(t *testing.T) {
	for key, want := range map[string]string{
		"account_value.crediting":                                "guarantee_months stub issue renewal floor ceiling hold_stub",
		"account_value.crediting.renewal":                        "rate tenor scalar spread earned_rate",
		"interest_sensitive_whole_life.accumulation_rate":        "guarantee_months stub issue renewal floor ceiling hold_stub",
		"fixed_indexed_annuity.contract.market_value_adjustment": "period_months renews market_rate floor cap formula limit_to_surrender_charge reference_rate",
		"interest_sensitive_whole_life.market_value_adjustment":  "period_months renews market_rate floor cap formula",
		"lapse.dynamic":                        "market_rate sensitivity floor cap",
		"mortality.improvement":                "rate scale type base_year last_year years",
		"post_level_term.art_premium_per_1000": "start_age rates",
		"premium.modal_factors":                "annual semiannual quarterly monthly",
		"policy_loans.charged_rate":            "rate tenor scalar spread",
		"limited_death_benefit":                "face accidental_deaths periods",
		"cash_values":                          "nonforfeiture_minimum pct_of_face greatest_of least_of",
		"mortality.table":                      "",
		"no.such":                              "",
	} {
		if got := strings.Join(SettingsOf(key), " "); got != want {
			t.Errorf("%s: %s, want %s", key, got, want)
		}
	}
	// Every alternative is a setting of some block.
	all := SettingsOf("account_value.crediting")
	for _, k := range []string{"account_value.crediting.renewal", "mortality.improvement", "cash_values", "death_benefit"} {
		all = append(all, SettingsOf(k)...)
	}
	for _, g := range alternatives {
		for _, k := range g {
			if !slices.Contains(all, k) {
				t.Errorf("%s is no block's setting", k)
			}
		}
	}
}

func TestPartsLeft(t *testing.T) {
	for _, c := range []struct{ key, text, want string }{
		{"account_value.crediting", "{floor: 0.01}", "guarantee_months stub issue renewal ceiling"},
		{"account_value.crediting", "{guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.04}, renewal: {rate: 0.04}, floor: 0, ceiling: 1}", ""},
		{"account_value.crediting", "{guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.04}, hold_stub: true, renewal: ~, floor: 0, ceiling: 1}", ""},
		{"policy_loans.charged_rate", "{rate: 0.05}", ""}, // it takes no floor
		{"dividends.accumulation_rate", "{rate: 0.05}", "floor"},
		{"dividends.accumulation_rate", "{spread: 0.05, floor: 0}", "rate"},
		{"dividends.accumulation_rate", "{tenor: 5y, floor: 0}", "scalar spread"},
		{"dividends.accumulation_rate", "{tenor: 5y, floor: 0, scalar: ~, spread: ~, rate: ~}", ""},
		{"mortality.improvement", "{scale: a.csv, type: static}", "base_year last_year"},
		{"mortality.improvement", "{scale: a.csv, type: static, base_year: 2015, years: 20}", ""},
		{"cash_values", "{pct_of_face: {by_policy_year: [0]}}", ""},
		{"limited_death_benefit", "{periods: []}", "face accidental_deaths"},
	} {
		n, err := yamlx.ParseText([]byte("x: "+c.text+"\n"), "x.yaml")
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(PartsLeft(c.key, n.Get("x")), " "); got != c.want {
			t.Errorf("%s %s: %s left, want %s", c.key, c.text, got, c.want)
		}
	}
	for _, c := range []struct{ key, text, want string }{
		{"account_value.crediting", "{floor: 0.01}", "guarantee_months stub renewal"},
		{"account_value.crediting", "{guarantee_months: 12, stub: {rate: 0.04}, renewal: {rate: 0.04}, floor: 0}", ""},
		{"account_value.crediting", "{guarantee_months: 12, stub: {rate: 0.04}, renewal: {tenor: 5y}, floor: 0}", "ceiling"},
		{"account_value.crediting", "{guarantee_months: 12, stub: {rate: 0.04}, hold_stub: true, floor: 0}", ""},
		{"mortality.improvement", "{scale: a.csv, type: static, base_year: 2015}", ""},
		{"mortality.improvement", "{base_year: 2015}", "rate"},
		{"account_value.contract.market_value_adjustment", "{floor: 0}", "renews market_rate cap"},
		{"interest_sensitive_whole_life.market_value_adjustment", "{market_rate: {tenor: 5y}, renews: true, floor: 0, cap: 1}", ""},
		{"fixed_indexed_annuity.contract.market_value_adjustment", "{market_rate: {tenor: 5y}, renews: true, floor: 0, cap: 1}", "period_months reference_rate"},
		{"limited_death_benefit", "{periods: []}", ""},
	} {
		n, err := yamlx.ParseText([]byte("x: "+c.text+"\n"), "x.yaml")
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(RulesLeft(c.key, n.Get("x")), " "); got != c.want {
			t.Errorf("%s %s over rules: %s left, want %s", c.key, c.text, got, c.want)
		}
	}
}

func TestStandsAlone(t *testing.T) {
	const plt = "post_level_term: {shock_lapse_max: 0.9}\n"
	for _, c := range []struct {
		key, text, base string
		want            bool
	}{
		{"lapse.dynamic", "{sensitivity: 40}", "", false},
		{"lapse.dynamic", "{market_rate: {tenor: 5y}, sensitivity: 40, floor: 0.5, cap: 3}", "", true},
		{"interest_sensitive_whole_life.market_value_adjustment", "{floor: -0.05}", "", false},
		{"account_value.contract.market_value_adjustment", "{market_rate: {tenor: 5y}}", "", false},
		{"fixed_indexed_annuity.contract.market_value_adjustment", "{cap: 0.1}", "", false},
		{"post_level_term.art_premium_per_1000", "{start_age: 41}", plt, false},
		{"post_level_term.art_premium_per_1000", "{start_age: 41, rates: [1]}", "", true},
		{"post_level_term.art_modal_factors", "{monthly: 0.09}", "", false},
		{"post_level_term.art_modal_factors", "{monthly: 0.09}", plt, true},
		{"premium.modal_factors", "{monthly: 0.09}", "", true},
		{"mortality.improvement", "{base_year: 2016}", "", false},
		{"mortality.improvement", "{rate: 0.01}", "", true},
		{"account_value.crediting", "{floor: 0.01}", "", true},
		{"expenses", "{items: []}", "", true},
		{"mortality.rated_age_grade_off", "{end_age: 90}", "", true},
		{"dividends", "{accumulation_rate: 0.03}", "", false},
		{"dividends", "{scale: a.csv, accumulation_rate: 0.03}", "", true},
		{"dividends", "{option: cash}", "", true},
		{"dividends.accumulation_rate", "{floor: 0.01}", "", true},
	} {
		n, err := yamlx.ParseText([]byte("x: "+c.text+"\n"), "x.yaml")
		if err != nil {
			t.Fatal(err)
		}
		base, err := yamlx.ParseText([]byte("discount_rate: 0.03\n"+c.base), "b.yaml")
		if err != nil {
			t.Fatal(err)
		}
		doc := &yamlx.Node{Kind: yamlx.MapNode}
		at := doc
		names := strings.Split(c.key, ".")
		for _, k := range names[:len(names)-1] {
			next := &yamlx.Node{Kind: yamlx.MapNode}
			at.Keys, at.Values = []string{k}, []*yamlx.Node{next}
			at = next
		}
		at.Keys, at.Values = []string{names[len(names)-1]}, []*yamlx.Node{n.Get("x")}
		if got := StandsAlone(c.key, n.Get("x"), doc, base); got != c.want {
			t.Errorf("%s %s over %q: %v, want %v", c.key, c.text, c.base, got, c.want)
		}
	}
}

// Mode factors typed beside an ART scale, the whole post-level term, stand
// over a product that has none.
func TestStandsAloneInItsGroup(t *testing.T) {
	for text, want := range map[string]bool{
		"{art_premium_per_1000: {start_age: 41, rates: [1]}, art_modal_factors: {monthly: 0.09}}":                       true,
		"{art_premium_per_1000: [{sex: male, value: {start_age: 41, rates: [1]}}], art_modal_factors: {monthly: 0.09}}": true,
		"{art_premium_per_1000: {start_age: 41}, art_modal_factors: {monthly: 0.09}}":                                   false,
	} {
		doc, err := yamlx.ParseText([]byte("post_level_term: "+text+"\n"), "x.yaml")
		if err != nil {
			t.Fatal(err)
		}
		const key = "post_level_term.art_modal_factors"
		if got := StandsAlone(key, doc.At(key), doc, &yamlx.Node{Kind: yamlx.MapNode}); got != want {
			t.Errorf("%s: %v, want %v", text, got, want)
		}
	}
}
