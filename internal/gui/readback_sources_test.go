package gui

// A read-back names where the run reads a value from: an in-force column
// or a table (ACT-270 to ACT-273). Each case is a product file as saved,
// read as the page reopens it, its words from the read-back service.

import (
	"path/filepath"
	"strings"
	"testing"
)

// sourceWords are the words for the value at key in the product file text:
// the field's own, with a block's values by key, or its item's at index
// (-1 for a field that is not a list).
func sourceWords(t *testing.T, product, text, key string, index int) described {
	t.Helper()
	raw, err := parseGeneric(liabilitySchema().Fields, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	values := jsonRoundMap(raw)
	req := describeRequest{Product: product, Key: key, Value: values, Path: filepath.Join(t.TempDir(), "product.yaml")}
	if index >= 0 {
		list, _ := values[key].([]any)
		if index >= len(list) {
			t.Fatalf("%s has %d items", key, len(list))
		}
		req.Index, req.Value = &index, list[index]
	}
	d, err := describeValue(req)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// sourceCase is a file's key given from a column or a table, and what its
// read-back says and no longer says.
type sourceCase struct {
	name, product, text, key string
	index                    int
	want, not                []string
}

func checkSources(t *testing.T, cases []sourceCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := sourceWords(t, c.product, c.text, c.key, c.index)
			if len(d.Errors) > 0 {
				t.Fatalf("errors %+v", d.Errors)
			}
			for _, w := range c.want {
				if !strings.Contains(d.Text+"\n"+d.Summary, w) {
					t.Errorf("no %q in %q, summary %q", w, d.Text, d.Summary)
				}
			}
			for _, w := range c.not {
				if strings.Contains(d.Text+"\n"+d.Summary, w) {
					t.Errorf("%q in %q, summary %q", w, d.Text, d.Summary)
				}
			}
		})
	}
}

// ACT-270 (K26): improvement, lapse and surrender rates.
func TestReadBackDecrementSources(t *testing.T) {
	mort := func(improve string) string {
		return "mortality:\n  table: 0.01\n  scalar: 1\n  improvement: {" + improve + "}\n"
	}
	none := []string{"no policy lapses or surrenders", "No policy lapses or surrenders"}
	checkSources(t, []sourceCase{
		{"improvement column", "preneed", mort("rate: {from_inforce: imp}, base_year: 2000"), "mortality", -1,
			[]string{"improving by a yearly rate read per policy from the in-force column imp, from 2000"}, nil},
		{"improvement column with a default", "preneed", mort("rate: {from_inforce: imp, default: 0.01}, base_year: {from_inforce: imp_year}"), "mortality", -1,
			[]string{"from the in-force column imp (a blank cell: 1%), from a base year read per policy from the in-force column imp_year"}, nil},
		{"improvement table", "preneed", mort("rate: {from_table: imp.csv}, base_year: 2000, years: 20"), "mortality", -1,
			[]string{"improving by a yearly rate read per policy from the table imp.csv, from 2000 for 20 years"}, nil},
		{"improvement typed", "preneed", mort("rate: 0.015, base_year: 2000"), "mortality", -1,
			[]string{"improving 1.5% per year from 2000"}, nil},
		{"mortality scale table", "preneed", "mortality:\n  table: 0.01\n  scalar: {from_table: scale.csv}\n", "mortality", -1,
			[]string{"scaled by a number read per policy from the table scale.csv"}, []string{"in-force file"}},
		{"lapse column", "preneed", "lapse:\n  rates_by_policy_year: {from_inforce: lapse_rate}\n", lapseRatesKey, -1,
			[]string{"Lapses run at yearly rates read per policy from the in-force column lapse_rate"}, none},
		{"lapse table", "preneed", "lapse:\n  rates_by_policy_year: {from_table: lapse.csv}\n  scalar: {from_inforce: lapse_scale}\n", lapseRatesKey, -1,
			[]string{"Lapses run at yearly rates read per policy from the table lapse.csv", "multiplied by a scale read per policy from the in-force column lapse_scale"}, none},
		{"surrender column", "fia", "lapse:\n  rates_by_policy_year: {from_inforce: surr}\n  skew_by_policy_year: {from_table: skew.csv}\n", lapseRatesKey, -1,
			[]string{"Surrenders run at yearly rates read per policy from the in-force column surr", "in its first month is read per policy from the table skew.csv"}, none},
		{"no lapses", "preneed", "lapse:\n  rates_by_policy_year: [0]\n", lapseRatesKey, -1, none[1:], nil},
	})
}

// ACT-271 (K41): what the loans' collateral earns.
func TestReadBackCollateralSources(t *testing.T) {
	loans := func(rate string) string {
		return "policy_loans:\n  charged_rate: 0.05\n  credited_rate_on_collateral: " + rate + "\n"
	}
	var cases []sourceCase
	for _, p := range []string{"ul", "iul"} {
		cases = append(cases,
			sourceCase{p + " table", p, loans("{from_table: coll.csv}"), loanChargedKey, -1, []string{"The collateral earns a rate read per policy from the table coll.csv."}, nil},
			sourceCase{p + " column", p, loans("{from_inforce: coll, default: 0.02}"), loanChargedKey, -1, []string{"The collateral earns a rate read per policy from the in-force column coll (a blank cell: 2% per year)."}, nil},
			sourceCase{p + " typed", p, loans("0.04"), loanChargedKey, -1, []string{"The collateral earns 4% per year."}, nil})
	}
	checkSources(t, cases)
}

// ACT-272 (K48): who takes income on a lifetime income rider.
func TestReadBackIncomeSources(t *testing.T) {
	rider := func(keys string) string {
		return "fixed_indexed_annuity:\n  contract:\n    glwb:\n      - {name: A, " + keys + "}\n"
	}
	const pct, key = "withdrawal_pct_by_age: [{age: 60, value: 0.05}], ", fiaContract + "glwb"
	not := []string{"No policyholders take income", "(none)"}
	checkSources(t, []sourceCase{
		{"by age, table", "fia", rider(pct + "utilization_by_age: {from_table: use_age.csv}"), key, 0,
			[]string{"Policyholders take income: a share read per policy from the table use_age.csv"}, not},
		{"by age, column", "fia", rider(pct + "utilization_by_age: {from_inforce: use}"), key, 0,
			[]string{"Policyholders take income: a share read per policy from the in-force column use"}, not},
		{"by year, table", "fia", rider(pct + "utilization_by_policy_year: {from_table: use_year.csv}"), key, 0,
			[]string{"Policyholders take income: a share read per policy from the table use_year.csv"}, not},
		{"by year, column", "fia", rider(pct + "utilization_by_policy_year: {from_inforce: use}"), key, 0,
			[]string{"Policyholders take income: a share read per policy from the in-force column use"}, not},
		{"withdrawals, table", "fia", rider("withdrawal_pct_by_age: {from_table: pct.csv}"), key, 0,
			[]string{"Income is a share of the base read per policy from the table pct.csv", "withdrawals from table pct.csv", "No policyholders take income"}, nil},
	})
}

// ACT-273 (K50): an index strategy's rates by policy year.
func TestReadBackStrategySources(t *testing.T) {
	rows := []struct{ method, key, words, summary string }{
		{"specified", "credit_by_policy_year", "This term: a rate %s at the end", ""},
		{"participation", "option_budget_pct_by_policy_year", "The option budget is %s.", ""},
		{"participation", "participation_by_policy_year", "times a rate %s, never below", "the return times a rate from table rates.csv"},
		{"spread", "spread_by_policy_year", "less a spread %s, never below", "less a rate from table rates.csv"},
		{"trigger", "trigger_rate_by_policy_year", "This term: a rate %s when", ""},
		{"cap", "cap_by_policy_year", "capped at a rate %s, never below", "capped at a rate from table rates.csv"},
		{"monthly_sum", "monthly_cap_by_policy_year", "each capped at a rate %s, added up", ""},
		{"cap", "credit_multiplier_by_policy_year", "then multiplied by a rate %s", ""},
		{"fixed", "declared_rate_by_policy_year", "each renewal takes a rate %s, never below", "Declared at a rate from table rates.csv"},
	}
	var cases []sourceCase
	for _, r := range rows {
		text := func(src string) string {
			return "fixed_indexed_annuity:\n  strategies:\n    - {name: S, method: " + r.method + ", " + r.key + ": " + src + "}\n"
		}
		before, _, _ := strings.Cut(r.words, "%s")
		table := []string{strings.Replace(r.words, "%s", "read per policy from the table rates.csv", 1), r.summary}
		cases = append(cases,
			sourceCase{r.key + " table", "fia", text("{from_table: rates.csv}"), fiaKeys + ".strategies", 0, table, nil},
			sourceCase{r.key + " column", "fia", text("{from_inforce: rate_col}"), fiaKeys + ".strategies", 0, []string{before + "read per policy from the in-force column rate_col"}, nil})
	}
	// A plain participation or spread's table gives each policy one rate for
	// every year; one by policy year is read again at each renewal.
	for _, method := range []string{"participation", "spread"} {
		text := func(key string) string {
			return "fixed_indexed_annuity:\n  strategies:\n    - {name: S, method: " + method + ", " + key + ": {from_table: rates.csv}}\n"
		}
		const by, short = "At each renewal the rates are those for the policy year", "renewal: by policy year"
		cases = append(cases,
			sourceCase{method + " table, one rate", "fia", text(method), fiaKeys + ".strategies", 0,
				[]string{"read per policy from the table rates.csv", "Renewals keep these rates.", "renewal: held"}, []string{by, short}},
			sourceCase{method + " table, by year", "fia", text(method + "_by_policy_year"), fiaKeys + ".strategies", 0, []string{by, short}, nil})
	}
	checkSources(t, cases)
}

// ACT-345: a single number of a strategy read per policy names its source,
// never the blank's value ("never below 0%"); typed or left out, it reads as
// before.
func TestReadBackStrategyNumberSources(t *testing.T) {
	rows := []struct{ method, rest, key, words, summary, not string }{
		{"cap", "cap_by_policy_year: [0.05]", "floor", "never below a floor %s", "at least a floor", "never below 0%"},
		{"monthly_sum", "monthly_cap_by_policy_year: [0.02]", "floor", "never below a floor %s", "at least a floor", "never below 0%"},
		{"specified", "credit_by_policy_year: [0.03]", "floor", "never below a floor %s", "at least a floor", "never below 0%"},
		{"trigger", "trigger_rate_by_policy_year: [0.05]", "floor", ", else a floor %s", "at least a floor", "else 0%"},
		{"trigger", "trigger_rate_by_policy_year: [0.05]", "trigger_level", "is at least a level %s", "at least a level", "at least 0%"},
		{"fixed", "declared_rate_by_policy_year: [0.03]", "floor", "never below a floor %s", "at least a floor", "never below 0%"},
		{"fixed", "declared_rate_by_policy_year: [0.03]", "ceiling", "or above a ceiling %s", "at most a ceiling", "above 20%"},
		{"cap", "cap_by_policy_year: [0.05]", "index.fixed_growth", "(fixed, at a yearly growth rate %s)", "", "0% a year"},
		{"cap", "cap_by_policy_year: [0.05]", "index.dividend_yield", "SP500 less a dividend yield %s, from the index scenarios", "", "(SP500, from"},
	}
	var cases []sourceCase
	for _, r := range rows {
		text := func(src string) string {
			item := r.key + ": " + src
			if k, ok := strings.CutPrefix(r.key, "index."); ok {
				item = "index: {" + map[string]string{"dividend_yield": "name: SP500, "}[k] + k + ": " + src + "}"
			}
			return "fixed_indexed_annuity:\n  strategies:\n    - {name: S, method: " + r.method + ", " + r.rest + ", " + item + "}\n"
		}
		for _, s := range []struct{ name, src, long, short string }{
			{"table", "{from_table: nums.csv}", "read per policy from the table nums.csv", " from table nums.csv"},
			{"column", "{from_inforce: num_col}", "read per policy from the in-force column num_col", " from column num_col"},
			{"column with a default", "{from_inforce: num_col, default: 0.02}", "read per policy from the in-force column num_col (a blank cell: 2%)", " from column num_col"},
			{"rules", "[{sex: male, value: 0.01}, {value: 0.02}]", "set per policy by rules on sex", " by rules on sex"},
		} {
			if r.key == "index.fixed_growth" && !strings.Contains(s.src, "default") {
				continue // the loader takes it only with a default for a blank cell
			}
			want := []string{strings.Replace(r.words, "%s", s.long, 1)}
			if r.summary != "" {
				want = append(want, r.summary+s.short)
			}
			cases = append(cases, sourceCase{r.method + " " + r.key + " " + s.name, "fia", text(s.src), fiaKeys + ".strategies", 0, want, []string{r.not}})
		}
	}
	cases = append(cases, sourceCase{"typed floor", "fia", "fixed_indexed_annuity:\n  strategies:\n    - {name: S, method: cap, cap_by_policy_year: [0.05], floor: 0.01}\n", fiaKeys + ".strategies", 0,
		[]string{"never below 1%", ", at least 1%"}, []string{"a floor"}},
		sourceCase{"blank floor", "fia", "fixed_indexed_annuity:\n  strategies:\n    - {name: S, method: cap, cap_by_policy_year: [0.05]}\n", fiaKeys + ".strategies", 0,
			[]string{"never below 0%"}, []string{"a floor", "at least"}})
	checkSources(t, cases)
}
