package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// flatRule is a value the same for every policy, as the page holds it.
func lapseFlat(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }

// The section's read-back is built through the loader: the rates, the
// shock's share of a year's lapses in its first month, the scale and
// dynamic lapse in words; a rule list rule by rule; When a policy lapses
// when not the defaults; loader errors returned.
func TestDescribeLapse(t *testing.T) {
	flat := lapseFlat
	vals := map[string]any{lapseRatesKey: flat([]any{0.02, 0.02, 0.02, 0.02, 0.02, 0.02, 0.02, 0.08}), lapseSkewKey: flat([]any{0, 0, 0, 0, 0, 0, 0, 0.4}),
		lapseScalarKey: flat(1.0), lapseAdditiveKey: flat(0.0),
		lapseDynamicKey: flat(map[string]any{"market_rate": map[string]any{"tenor": "5y", "scalar": 1.0, "spread": 0.0}, "sensitivity": 10.0, "floor": 0.5, "cap": 3.0})}
	d := describeLapse(assumptionField{}, "fda", vals, lapseRatesKey)
	want := "Surrenders run at 2% per year in years 1–7, then 8% per year. 40% of year 8's surrenders fall in its first month. " +
		"Dynamic lapse is on: surrenders rise when market rates are higher than the credited rate (the market rate is the 5-year scenario rate), by a multiple kept between 0.5 and 3."
	if d.Text != want || len(d.Errors) != 0 {
		t.Errorf("fda:\n got %q %v\nwant %q", d.Text, d.Errors, want)
	}
	vals[lapseScalarKey] = flat(1.1)
	vals[lapseMonthlyKey] = "udd"
	delete(vals, lapseDynamicKey)
	d = describeLapse(assumptionField{}, "fda", vals, lapseRatesKey)
	if !strings.Contains(d.Text, "Every year's rate is multiplied by 1.1.") || !strings.HasSuffix(d.Text, "Dynamic lapse is off. Surrenders are spread evenly through the year (UDD).") {
		t.Errorf("a scale, UDD, no dynamic lapse: %q", d.Text)
	}
	// Whole life: lapses, no dynamic lapse; rules by plan; a premium month.
	rules := []any{map[string]any{"when": map[string]any{"plan": "A"}, "value": []any{0.05}}, map[string]any{"when": map[string]any{}, "value": []any{0.1, 0.04}}}
	d = describeLapse(assumptionField{}, "whole_life", map[string]any{lapseRatesKey: rules, lapseDueDateKey: "before_premium"}, lapseRatesKey)
	want = "For plan A: lapses run at 5% per year in every year. Every other policy: lapses run at 10% per year in year 1, then 4% per year. No shock lapse at an anniversary. " +
		"Lapses in a premium month come before its premium."
	if d.Text != want {
		t.Errorf("rules:\n got %q\nwant %q", d.Text, want)
	}
	// The share by plan.
	skew := []any{map[string]any{"when": map[string]any{"plan": "A"}, "value": []any{0, 0.4}}, map[string]any{"when": map[string]any{}, "value": []any{}}}
	d = describeLapse(assumptionField{}, "term", map[string]any{lapseRatesKey: flat([]any{0.1}), lapseSkewKey: skew}, lapseRatesKey)
	if !strings.Contains(d.Text, "For plan A, 40% of year 2's lapses fall in its first month. Every other policy, no shock lapse at an anniversary.") {
		t.Errorf("the share by plan: %q", d.Text)
	}
	// Blank or all 0: none (SPEC_E1b).
	for _, v := range []any{nil, flat([]any{}), flat([]any{0.0, 0.0})} {
		for _, p := range []string{"whole_life", "fda"} {
			d = describeLapse(assumptionField{}, p, map[string]any{lapseRatesKey: v}, lapseRatesKey)
			if !strings.HasPrefix(d.Text, "No policy lapses or surrenders.") || len(d.Errors) != 0 {
				t.Errorf("%s, rates %v: %q %v", p, v, d.Text, d.Errors)
			}
		}
	}
	d = describeLapse(assumptionField{}, "term", map[string]any{lapseRatesKey: flat([]any{1.5})}, lapseRatesKey)
	if d.Text != "" || len(d.Errors) == 0 {
		t.Errorf("a rate above 1: %q %v", d.Text, d.Errors)
	}
}

// A UL's lapse trigger and grace period in words, each only when not the
// default.
func TestLapseWhenWords(t *testing.T) {
	for _, c := range []struct {
		vals map[string]any
		want string
	}{
		{map[string]any{}, "A policy lapses as soon as its account value runs out."},
		{map[string]any{ulPrefix + "lapse_trigger": "net_cash_value", ulPrefix + "grace_period_months": 2.0}, "A policy lapses 2 months after its net cash value runs out."},
		{map[string]any{ulPrefix + "lapse_trigger": "net_cash_value", ulPrefix + "net_cash_value_trigger_from_policy_year": 11.0},
			"A policy lapses as soon as its net cash value runs out from policy year 11; before it, only when its account value does."},
		{map[string]any{ulPrefix + "grace_period_months": 1.0}, "A policy lapses 1 month after its account value runs out."},
	} {
		if got := lapseWhenWords(c.vals, "ul"); got != c.want {
			t.Errorf("%v:\n got %q\nwant %q", c.vals, got, c.want)
		}
	}
	if got := lapseWhenWords(map[string]any{ulPrefix + "grace_period_months": 2.0}, "iswl"); got != "" {
		t.Errorf("an ISWL has no lapse trigger: %q", got)
	}
}

// The shock grid's headings: each plan's surrender charge length, from a
// vector's last charge or a per-1,000 table's last year with a charge,
// only while the charge varies by the grid's field.
func TestLapseSCYears(t *testing.T) {
	sc := []any{map[string]any{"when": map[string]any{"plan": []any{"A"}}, "value": []any{0.07, 0.06, 0.05, 0, 0}},
		map[string]any{"when": map[string]any{}, "value": []any{0.08, 0.07, 0.06, 0.05, 0.04, 0.03, 0.02}}}
	d := lapseSCYears(describeRequest{Product: "fda", Value: map[string]any{"by": "plan", "values": []any{"A", "B"}, fdaContract + "surrender_charge_by_policy_year": sc}})
	if d.Parts["A"] != "3-year SC" || d.Parts["B"] != "7-year SC" {
		t.Errorf("fda: %v", d.Parts)
	}
	d = lapseSCYears(describeRequest{Product: "fda", Value: map[string]any{"by": "sex", "values": []any{"M"}, fdaContract + "surrender_charge_by_policy_year": sc}})
	if len(d.Parts) != 0 {
		t.Errorf("varied by another field: %v", d.Parts)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "sc10.csv"), []byte("issue_age,policy_year,rate\n35,1,9\n35,2,8\n35,3,7\n35,4,6\n35,5,5\n35,6,4\n35,7,3\n35,8,2\n35,9,1\n35,10,0.5\n35,11,0\n36,1,9\n36,2,8\n36,3,7\n36,4,6\n36,5,5\n36,6,4\n36,7,3\n36,8,2\n36,9,1\n36,10,0.5\n36,11,0\n"), 0o644)
	tables := []any{map[string]any{"when": map[string]any{"plan": "X"}, "value": "sc10.csv"}, map[string]any{"when": map[string]any{}, "value": "missing.csv"}}
	d = lapseSCYears(describeRequest{Product: "ul", Path: filepath.Join(dir, "liability.yaml"), Value: map[string]any{"by": "plan", "values": []any{"X", "Y"}, ulPrefix + "surrender_charge_per_1000.table": tables}})
	if d.Parts["X"] != "10-year SC" || d.Parts["Y"] != "" {
		t.Errorf("ul: %v", d.Parts)
	}
}

// The dynamic lapse row's small line is the formula in words.
func TestDynamicLapseSummary(t *testing.T) {
	v := lapseFlat(map[string]any{"market_rate": map[string]any{"tenor": "5y", "scalar": 1.0, "spread": 0.005}, "sensitivity": 10.0, "floor": 0.5, "cap": 3.0})
	d := dynamicLapseSummary(describeRequest{Product: "ul", Value: map[string]any{lapseDynamicKey: v}})
	if d.Text != "1 + 10 × (5-year rate + 0.5% − credited rate), kept between 0.5 and 3" || len(d.Errors) != 0 {
		t.Errorf("summary %q %v", d.Text, d.Errors)
	}
}
