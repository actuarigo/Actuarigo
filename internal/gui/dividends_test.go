package gui

import (
	"path/filepath"
	"strings"
	"testing"
)

// parValues are the participating whole life fixture's dividends values as
// the page holds them, and its path.
func parValues(t *testing.T) (map[string]any, string) {
	t.Helper()
	p, err := filepath.Abs(filepath.Join(testdataDir, "liability_assumptions_wl_par.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	d := apiGetDoc(t, &Server{}, docLiability, p, "whole_life")
	out := map[string]any{}
	for _, f := range dividendFields { // the scale's keys, as the block sends them
		if v := d.Values[f.Key]; v != nil && f.Method != "reversionary_bonus" && !f.Legacy {
			out[f.Key] = v
		}
	}
	return out, p
}

func describeDividendsOf(t *testing.T, values map[string]any, path string) described {
	t.Helper()
	d, err := describeValue(describeRequest{Product: "whole_life", Key: dividendsBlockKey, Value: values, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The Dividends block's read-back: the scale as declared, the options the
// in-force file holds, the dividends on additions, deaths and exits;
// a product option names it for every policy.
func TestDescribeDividends(t *testing.T) {
	values, path := parValues(t)
	values[dividendsInUseKey] = []any{"cash", "pua"}
	d := describeDividendsOf(t, values, path)
	for _, want := range []string{"Dividends follow div_scale_wl.csv", "from the end of year 2", "a multiple of the scale that varies by policy",
		"Policies buy paid-up additions or take cash, as the in-force file says; additions earn dividends on their own scale, div_scale_pua.csv.",
		"A death mid-year gets"} {
		if !strings.Contains(d.Text, want) {
			t.Errorf("read-back %q, want %q in it (errors %v)", d.Text, want, d.Errors)
		}
	}
	values["dividends.option"] = "cash"
	if d := describeDividendsOf(t, values, path); !strings.Contains(d.Text, "Every policy takes cash.") {
		t.Errorf("option cash: %q (errors %v)", d.Text, d.Errors)
	}
	values["dividends.option"] = "accumulate"
	if d := describeDividendsOf(t, values, path); !strings.Contains(d.Text, "Every policy leaves them to accumulate at 3.5% per year.") {
		t.Errorf("option accumulate: %q (errors %v)", d.Text, d.Errors)
	}
	values["dividends.option"] = "bonus"
	if d := describeDividendsOf(t, values, path); d.Text != "" || len(d.Errors) == 0 || d.Errors[0].Key != "dividends.option" {
		t.Errorf("a bad option: %q, errors %+v; want the loader's error on its row", d.Text, d.Errors)
	}
}

// Reversionary bonuses' read-back.
func TestDescribeDividendsBonus(t *testing.T) {
	_, path := parValues(t)
	values := map[string]any{
		"dividends.method":                                       "reversionary_bonus",
		"dividends.bonus.kind":                                   "simple",
		"dividends.bonus.rate_by_policy_year":                    pageRule([]any{0.02}),
		"dividends.bonus.cash_value_rate.table":                  pageRule("par/pua_cash_value_rate.csv"),
		"dividends.terminal_bonus.per_1000_of_sa_by_policy_year": pageRule([]any{0, 440}),
	}
	d := describeDividendsOf(t, values, path)
	for _, want := range []string{"Bonuses are simple: each year's rate times the sum assured, declared from the end of year 1, and attached to the policy.",
		"A terminal bonus of an amount per 1,000 of sum assured is paid on death and maturity, from policy year 1."} {
		if !strings.Contains(d.Text, want) {
			t.Errorf("read-back %q, want %q in it (errors %v)", d.Text, want, d.Errors)
		}
	}
}

// The in-force summary counts the policies holding paid-up additions, by
// their dividend option.
func TestSummaryPUAHeld(t *testing.T) {
	s := summarize((&Server{}).files(), filepath.Join(testdataDir, "modelpoints_wl_par.csv"), filepath.Join(testdataDir, "inforce", "actuarigo_par.yaml"), "")
	if s.Error != "" {
		t.Fatal(s.Error)
	}
	if s.PUAHeld["pua"] == 0 || s.PUAHeld["accumulate"] == 0 {
		t.Errorf("pua_held %v, want holders on pua and accumulate", s.PUAHeld)
	}
}
