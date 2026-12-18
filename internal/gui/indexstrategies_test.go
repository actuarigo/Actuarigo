package gui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// wordsFor reads a strategy (YAML flow mapping) and puts it in words.
func wordsFor(t *testing.T, yaml string) strategyWords {
	t.Helper()
	s, err := assumptions.ReadStrategy([]byte(yaml), "s")
	if err != nil {
		t.Fatalf("%s: %v", yaml, err)
	}
	return wordsOf(s)
}

// The strategy page's words for each kind (SPEC_C2b): the mockups' three
// strategies word for word, then one of every other kind and form.
func TestStrategyWords(t *testing.T) {
	const pricing = `pricing: {volatility: 0.17, risk_free: {tenor: 1y}}`
	cases := []struct {
		name, yaml            string
		sub, credit, readBack string
	}{
		{"mockup: cap solved", `{name: SP500_CAP, method: cap, term_months: 12, index: {fixed_growth: 0.06}, cap_by_policy_year: [0.09],
			renewal: {solve: cap, guaranteed: 0.01, budget: {earned_rate: {tenor: 5y, spread: 0.0125}, target_spread: 0.0225}, ` + pricing + `}}`,
			"Index at 6% a year · 1-year point to point",
			"100% of the return, capped at 9% · renewal: cap solved",
			"This term: 100% of the index growth over 1 year (6% a year, fixed), capped at 9%, never below 0%. At each renewal the cap is solved so the option cost equals the budget."},
		{"mockup: participation solved, cap held", `{name: SP500_PAR, method: participation, term_months: 12, index: {fixed_growth: 0.06}, participation: 0.45,
			cap_by_policy_year: [0.12], option_budget_pct_by_policy_year: [0.035], renewal: {solve: participation, guaranteed: 0.10, budget: specified, ` + pricing + `}}`,
			"Index at 6% a year · 1-year point to point",
			"45% of the return, capped at 12% · renewal: participation solved",
			"This term: 45% of the index growth over 1 year (6% a year, fixed), capped at 12%, never below 0%. At each renewal the participation rate is solved so the option cost equals the budget; the cap stays at 12%."},
		{"mockup: fixed account", `{name: FIXED, method: fixed, floor: 0.01, declared_rate_by_policy_year: {tenor: 5y, spread: -0.01}}`,
			"Fixed account",
			"Declared each policy year · renewal: 5-year scenario rate − 1%, at least 1%",
			"Credited monthly. The rate for the period in progress holds to its end; each renewal takes the 5-year scenario rate less 1%, never below 1% or above 20%."},
		{"fixed by policy year", `{name: F, method: fixed, declared_rate_by_policy_year: [0.03, 0.0275, 0.025]}`,
			"Fixed account", "Declared 3%, 2.75%, 2.5% by policy year",
			"Credited monthly. The rate for the period in progress holds to its end; each renewal takes the rate for its policy year (3%, 2.75%, 2.5%), never below 0% or above 20%."},
		{"fixed, one rate", `{name: F, method: fixed, declared_rate_by_policy_year: [0.03]}`,
			"Fixed account", "Declared 3% · renewal: 3%",
			"Credited monthly. The rate for the period in progress holds to its end; each renewal takes 3%, never below 0% or above 20%."},
		{"fixed, earned rate less a target spread", `{name: F, method: fixed, declared_rate_by_policy_year: {earned_rate: {tenor: 5y, spread: 0.0125}, target_spread: 0.0225}}`,
			"Fixed account", "Declared each policy year · renewal: 5-year scenario rate − 1%",
			"Credited monthly. The rate for the period in progress holds to its end; each renewal takes the 5-year scenario rate less 1%, never below 0% or above 20%."},
		{"fixed, a scaled tenor", `{name: F, method: fixed, declared_rate_by_policy_year: {tenor: 3m, scalar: 1.2, spread: 0.005}}`,
			"Fixed account", "Declared each policy year · renewal: 1.2 × the 3-month scenario rate + 0.5%",
			"Credited monthly. The rate for the period in progress holds to its end; each renewal takes 1.2 times the 3-month scenario rate plus 0.5%, never below 0% or above 20%."},
		{"fixed, by policy", `{name: F, method: fixed, declared_rate_by_policy_year: [{sex: female, value: [0.03]}, {value: [0.025]}]}`,
			"Fixed account", "Declared at a rate that varies by policy",
			"Credited monthly. The rate for the period in progress holds to its end; each renewal takes a rate that varies by policy, never below 0% or above 20%."},
		{"specified, crediting a scenario rate budget", `{name: B, method: specified, term_months: 12, renewal: {budget: {rate: {tenor: 1y, spread: -0.01}}}}`,
			"1-year specified credit", "Credit the option budget, 1-year scenario rate − 1% · renewal: the budget at each term's start",
			"This term: the option budget at the end of the 1-year term, the 1-year scenario rate less 1%, read at the term's start, grown over the term at the 1-year scenario rate (the term's length), whatever the index does; the budget is never below 0 and the credit never below 0%. At each renewal the credit is the budget read again at the term's start and grown at the 1-year scenario rate then (no growth without interest rate scenarios); nothing is solved or priced."},
		{"specified, crediting an earned rate budget", `{name: B, method: specified, term_months: 12, floor: 0.001, renewal: {budget: {earned_rate: {tenor: 5y, spread: 0.0125}, target_spread: 0.0225}}}`,
			"1-year specified credit", "Credit the option budget, 5-year scenario rate − 1%, at least 0.1% · renewal: the budget at each term's start",
			"This term: the option budget at the end of the 1-year term, the 5-year scenario rate less 1%, read at the term's start, grown over the term at the 1-year scenario rate (the term's length), whatever the index does; the budget is never below 0 and the credit never below 0.1%. At each renewal the credit is the budget read again at the term's start and grown at the 1-year scenario rate then (no growth without interest rate scenarios); nothing is solved or priced."},
		{"specified, crediting the pool's earned rate", `{name: B, method: specified, term_months: 12, renewal: {budget: {earned_rate: portfolio, target_spread: 0.02}}}`,
			"1-year specified credit", "Credit the option budget, the asset pool's earned rate less 2% · renewal: the budget at each term's start",
			"This term: the option budget at the end of the 1-year term, the asset pool's earned rate in the month before the term, less a 2% target spread, grown over the term at the 1-year scenario rate (the term's length), whatever the index does; the budget is never below 0 and the credit never below 0%. At each renewal the credit is the budget read again at the term's start and grown at the 1-year scenario rate then (no growth without interest rate scenarios); nothing is solved or priced."},
		{"specified, crediting its budget by policy year", `{name: B, method: specified, term_months: 12, option_budget_pct_by_policy_year: [0.03, 0.025], credit_multiplier_by_policy_year: [1.5], renewal: {budget: specified}}`,
			"1-year specified credit", "Credit the option budget, option budget 3%, 2.5% by policy year, times 1.5 · renewal: the budget at each term's start",
			"This term: the option budget at the end of the 1-year term, the option budget for the policy year the term starts in (3%, 2.5%), grown over the term at the 1-year scenario rate (the term's length), whatever the index does; the budget is never below 0 and the credit never below 0%, then multiplied by 1.5. At each renewal the credit is the budget read again at the term's start and grown at the 1-year scenario rate then (no growth without interest rate scenarios); nothing is solved or priced."},
		{"specified, crediting a blank budget", `{name: B, method: specified, term_months: 12, renewal: {budget: specified}}`,
			"1-year specified credit", "Credit the option budget, option budget 0% · renewal: the budget at each term's start",
			"This term: the option budget at the end of the 1-year term, an option budget of 0%, grown over the term at the 1-year scenario rate (the term's length), whatever the index does; the budget is never below 0 and the credit never below 0%. At each renewal the credit is the budget read again at the term's start and grown at the 1-year scenario rate then (no growth without interest rate scenarios); nothing is solved or priced."},
		{"specified, crediting its budget left blank", `{name: B, method: specified, renewal: {budget: {}}}`,
			"1-year specified credit", "Credit the option budget, 0% · renewal: the budget at each term's start",
			"This term: the option budget at the end of the 1-year term, a budget of 0%, grown over the term at the 1-year scenario rate (the term's length), whatever the index does; the budget is never below 0 and the credit never below 0%. At each renewal the credit is the budget read again at the term's start and grown at the 1-year scenario rate then (no growth without interest rate scenarios); nothing is solved or priced."},
		{"monthly average from the scenarios", `{name: A, method: cap, term_months: 12, index: {name: SP500, measure: monthly_average}, cap_by_policy_year: [0.06], option_budget_pct_by_policy_year: [0.025]}`,
			"SP500 · 1-year monthly average", "100% of the return, capped at 6% · renewal: held",
			"This term: 100% of the monthly average index growth over 1 year (SP500, from the index scenarios), capped at 6%, never below 0%. Renewals keep these rates."},
		{"a total-return index, a cap by policy", `{name: N, method: cap, term_months: 12, index: {name: NDX, dividend_yield: 0.02}, cap_by_policy_year: [{sex: female, value: [0.095]}, {value: [0.09]}], spread: 0.005, option_budget_pct_by_policy_year: [0.04]}`,
			"NDX less a 2% dividend yield · 1-year point to point", "100% of the return, less 0.5%, capped at a rate that varies by policy · renewal: held",
			"This term: 100% of the index growth over 1 year (NDX less a 2% dividend yield, from the index scenarios), less a 0.5% spread, capped at a rate that varies by policy, never below 0%. Renewals keep these rates."},
		{"a cap by policy year, two-year term", `{name: C, method: cap, term_months: 24, index: SP500, cap_by_policy_year: [0.08, 0.07, 0.06], option_budget_pct_by_policy_year: [0.03]}`,
			"SP500 · 2-year point to point", "100% of the return, capped at 8%, 7%, 6% by policy year · renewal: by policy year",
			"This term: 100% of the index growth over 2 years (SP500, from the index scenarios), capped at 8% in policy year 1, 7% in year 2, then 6%, never below 0%. At each renewal the rates are those for the policy year the term starts in."},
		{"spread before participation", `{name: P, method: participation, term_months: 12, index: SP500, participation_by_policy_year: [0.8], spread: 0.01, spread_applies: before_participation, option_budget_pct_by_policy_year: [0.03]}`,
			"SP500 · 1-year point to point", "80% of the return less 1% · renewal: held",
			"This term: 80% of the index growth over 1 year (SP500, from the index scenarios) after a 1% spread is taken off it, never below 0%. Renewals keep these rates."},
		{"spread solved, a multiplier and a floor", `{name: S, method: spread, term_months: 12, index: {fixed_growth: 0.07}, spread: 0.02, floor: -0.05, credit_multiplier_by_policy_year: [1.3],
			renewal: {solve: spread, guaranteed: 0.2, budget: {rate: {tenor: 5y, scalar: 1.0, spread: -0.015}}, ` + pricing + `}}`,
			"Index at 7% a year · 1-year point to point", "100% of the return, less 2%, at least −5%, times 1.3 · renewal: spread solved",
			"This term: 100% of the index growth over 1 year (7% a year, fixed), less a 2% spread, never below −5%, then multiplied by 1.3. At each renewal the spread is solved so the option cost equals the budget."},
		{"cap solved with participation and spread held", `{name: X, method: cap, term_months: 12, index: SP500, cap_by_policy_year: [0.1], participation_by_policy_year: [0.9, 0.85], spread: 0.01, spread_applies: after_participation,
			renewal: {solve: cap, guaranteed: 0.01, budget: specified, ` + pricing + `}, option_budget_pct_by_policy_year: [0.03]}`,
			"SP500 · 1-year point to point", "90%, 85% by policy year of the return, less 1%, capped at 10% · renewal: cap solved",
			"This term: 90% in policy year 1, then 85% of the index growth over 1 year (SP500, from the index scenarios), less a 1% spread, capped at 10%, never below 0%. At each renewal the cap is solved so the option cost equals the budget; the participation rate follows its schedule, 90% in policy year 1, then 85% and the spread stays at 1%."},
		{"specified index returns", `{name: ST, method: cap, term_months: 12, index: {specified_by_policy_year: [0.07, -0.05, 0.10]}, cap_by_policy_year: [0.06], option_budget_pct_by_policy_year: [0.03]}`,
			"Specified index returns · 1-year point to point", "100% of the return, capped at 6% · renewal: held",
			"This term: 100% of the index growth over 1 year (specified returns of 7% in policy year 1, −5% in year 2, then 10%), capped at 6%, never below 0%. Renewals keep these rates."},
		{"monthly sum", `{name: M, method: monthly_sum, term_months: 12, index: SP500, monthly_cap_by_policy_year: [0.025, 0.02], option_budget_pct_by_policy_year: [0.03]}`,
			"SP500 · 1-year monthly sum", "Monthly moves capped at 2.5%, 2% by policy year, added up · renewal: by policy year",
			"This term: the index's monthly moves over 1 year (SP500, from the index scenarios), each capped at 2.5% in policy year 1, then 2%, added up, never below 0%. At each renewal the rates are those for the policy year the term starts in."},
		{"monthly sum on a fixed index", `{name: M, method: monthly_sum, term_months: 12, index: {fixed_growth: 0.06}, monthly_cap_by_policy_year: [0.02], floor: 0.01, option_budget_pct_by_policy_year: [0.03]}`,
			"Index at 6% a year · 1-year monthly sum", "Monthly moves capped at 2%, added up, at least 1% · renewal: held",
			"This term: the index's monthly moves over 1 year (6% a year, fixed), each capped at 2%, added up, never below 1%. Renewals keep these rates."},
		{"trigger", `{name: T, method: trigger, term_months: 12, index: SP500, trigger_rate_by_policy_year: [0.055, 0.05], trigger_level: 0.0, option_budget_pct_by_policy_year: [0.03]}`,
			"SP500 · 1-year trigger", "5.5%, 5% by policy year when the index does not fall · renewal: by policy year",
			"This term: 5.5% in policy year 1, then 5% when the index growth over 1 year (SP500, from the index scenarios) is at least 0%, else 0%. At each renewal the rates are those for the policy year the term starts in."},
		{"trigger with a level and a multiplier", `{name: T, method: trigger, term_months: 12, index: {fixed_growth: 0.05}, trigger_rate_by_policy_year: [0.06], trigger_level: 0.02, credit_multiplier_by_policy_year: [1.1], option_budget_pct_by_policy_year: [0.03]}`,
			"Index at 5% a year · 1-year trigger", "6% when the index return is at least 2%, times 1.1 · renewal: held",
			"This term: 6% when the index growth over 1 year (5% a year, fixed) is at least 2%, else 0%, then multiplied by 1.1. Renewals keep these rates."},
		{"specified credit", `{name: SP, method: specified, term_months: 36, credit_by_policy_year: [0.12, 0.10], option_budget_pct_by_policy_year: [0.05]}`,
			"3-year specified credit", "Credit 12%, 10% by policy year · renewal: by policy year",
			"This term: 12% in policy year 1, then 10% at the end of the 3-year term, whatever the index does, never below 0%. At each renewal the rates are those for the policy year the term starts in."},
		{"specified credit, one rate, a multiplier", `{name: SP, method: specified, term_months: 12, credit_by_policy_year: [0.04], credit_multiplier_by_policy_year: [1.25]}`,
			"1-year specified credit", "Credit 4%, times 1.25 · renewal: held",
			"This term: 4% at the end of the 1-year term, whatever the index does, never below 0%, then multiplied by 1.25. Renewals keep these rates."},
	}
	for _, c := range cases {
		w := wordsFor(t, c.yaml)
		if w.Sub != c.sub {
			t.Errorf("%s: sub\n got %q\nwant %q", c.name, w.Sub, c.sub)
		}
		if w.Credit != c.credit {
			t.Errorf("%s: credit\n got %q\nwant %q", c.name, w.Credit, c.credit)
		}
		if w.ReadBack != c.readBack {
			t.Errorf("%s: read-back\n got %q\nwant %q", c.name, w.ReadBack, c.readBack)
		}
	}
}

// Every combination of the formula's parts on both formula kinds (point
// to point, monthly average): with and without a cap, a spread (after or
// before participation), a participation rate, a multiplier and a floor,
// none solved or each part that can be solved. The read-back names every
// part used and no other, and says what renewals do: the solved part, and
// each other part used held at its rate.
func TestStrategyWordsEveryPart(t *testing.T) {
	n := 0
	for _, avg := range []bool{false, true} {
		for mask := 0; mask < 32; mask++ {
			cap, spread, before, par, mult := mask&1 != 0, mask&2 != 0, mask&4 != 0, mask&8 != 0, mask&16 != 0
			if before && !spread {
				continue
			}
			for _, floor := range []float64{0, -0.02} {
				for _, solve := range []string{"", "cap", "participation", "spread"} {
					if solve == "cap" && !cap || solve == "spread" && !spread {
						continue
					}
					n++
					var b strings.Builder
					method := "participation"
					switch {
					case solve != "":
						method = solve
					case cap:
						method = "cap"
					case spread:
						method = "spread"
					}
					index := "SP500"
					if avg {
						index = "{name: SP500, measure: monthly_average}"
					}
					fmt.Fprintf(&b, "{name: X, method: %s, term_months: 12, index: %s, floor: %v", method, index, floor)
					if cap {
						b.WriteString(", cap_by_policy_year: [0.11]")
					}
					if par || method == "participation" {
						b.WriteString(", participation: 0.6")
					}
					if spread {
						b.WriteString(", spread: 0.015")
						if before {
							b.WriteString(", spread_applies: before_participation")
						} else {
							b.WriteString(", spread_applies: after_participation")
						}
					}
					if mult {
						b.WriteString(", credit_multiplier_by_policy_year: [1.2]")
					}
					if solve != "" {
						b.WriteString(", renewal: {solve: " + solve + ", guaranteed: 0.01, budget: {rate: {tenor: 5y}}, pricing: {volatility: 0.2, risk_free: {rate: 0.03}}}")
					} else {
						b.WriteString(", option_budget_pct_by_policy_year: [0.03]")
					}
					b.WriteString("}")
					w := wordsFor(t, b.String())
					rb, name := w.ReadBack, b.String()
					usesPar := par || method == "participation"
					want := map[string]bool{
						"capped at 11%":         cap,
						"1.5% spread":             spread,
						"is taken off it":          spread && before,
						"60% of":                   usesPar,
						"100% of":                  !usesPar,
						"multiplied by 1.2":        mult,
						"never below −2%":       floor != 0,
						"never below 0%":           floor == 0,
						"monthly average":          avg,
						"Renewals keep":            solve == "",
						"the cap stays":            cap && solve != "" && solve != "cap",
						"the spread stays":         spread && solve != "" && solve != "spread",
						"participation rate stays": usesPar && solve != "" && solve != "participation",
					}
					if solve != "" {
						want["the "+solvedWord[assumptions.FIASolve(solve)]+" is solved"] = true
					}
					for frag, on := range want {
						if strings.Contains(rb, frag) != on {
							t.Errorf("%s\n read-back %q: %q should be there: %v", name, rb, frag, on)
						}
					}
					if !strings.HasPrefix(rb, "This term: ") || !strings.HasSuffix(rb, ".") {
						t.Errorf("%s: read-back %q", name, rb)
					}
					if renew := strings.Contains(w.Credit, "renewal: "+solve+" solved"); renew != (solve != "") {
						t.Errorf("%s: credit %q", name, w.Credit)
					}
				}
			}
		}
	}
	if n < 100 {
		t.Errorf("only %d combinations", n)
	}
}

// The page's values (rule lists, the renewal's dotted keys) read back as
// the file's: a strategy whose values do not load gives its errors and no
// read-back.
func TestDescribeItem(t *testing.T) {
	var item []assumptionField
	for _, f := range liabilitySchema().Fields {
		if f.Key == "indexed_universal_life.strategies" {
			item = f.Item
		}
	}
	if item == nil {
		t.Fatal("no IUL strategies field")
	}
	flat := func(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }
	w := describeItem(item, map[string]any{"name": "SP500_CAP", "method": "cap", "term_months": 12.0, "index": map[string]any{"fixed_growth": 0.06},
		"cap_by_policy_year": flat([]any{0.09}), "renewal.solve": "cap", "renewal.guaranteed": flat(0.01),
		"renewal.budget":             flat(map[string]any{"earned_rate": map[string]any{"tenor": "5y", "spread": 0.0125}, "target_spread": 0.0225}),
		"renewal.pricing.volatility": flat(0.17), "renewal.pricing.risk_free": map[string]any{"tenor": "1y"}}, "indexed_universal_life.strategies[0]")
	if len(w.Errors) > 0 || w.Credit != "100% of the return, capped at 9% · renewal: cap solved" {
		t.Errorf("%+v", w)
	}
	w = describeItem(item, map[string]any{"name": "SP500_CAP", "method": "cap", "term_months": 12.0, "index": "SP500",
		"cap_by_policy_year": flat([]any{0.09}), "renewal.solve": "cap"}, "indexed_universal_life.strategies[0]")
	// Its guaranteed rate, budget and pricing blank: 0 (UI02_2a), read back.
	if w.ReadBack == "" || len(w.Errors) != 0 {
		t.Errorf("a renewal with blanks: %+v", w)
	}
}
