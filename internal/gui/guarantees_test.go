package gui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

)

// rule1 is a Varying value as the page holds it: one rule for every policy.
func rule1(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }

// A guarantee's read-back is read through the loader: its collapsed row's
// summary and its sentences, its tables relative to the document; a key of
// another kind is the loader's error, on its row.
func TestDescribeGuarantee(t *testing.T) {
	dir, _ := filepath.Abs("../../testdata")
	doc := filepath.Join(dir, "liability_assumptions_ulsg.yaml")
	key := sgListKey(ulPrefix)
	zero := 0
	shadow := map[string]any{"name": "sg_shadow", "kind": "shadow_account", "to_age": 121.0, "credited_rate_by_policy_year": rule1([]any{0.055}),
		"coi.table": rule1("ulsg_coi.csv"), "coi.scalar": rule1(1.0), "policy_fee_monthly": rule1(5.0), "premium_load_by_policy_year": rule1([]any{0.1, 0.05})}
	d, err := describeValue(describeRequest{Product: "ul", Key: key, Index: &zero, Value: shadow, Path: doc})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Errors) > 0 || d.Summary != "Shadow account · to age 121 · credited 5.5% · own charges and COI" {
		t.Errorf("the shadow account: %+v", d)
	}
	for _, w := range []string{"Passes while its shadow account is at least 0, to age 121.", "credited 5.5% every year;", "cost of insurance from ulsg_coi.csv",
		"a premium load of 10% in year 1, then 5%", "a policy fee of 5 per month", "Charges left blank are none, not the policy's.", "A missed premium can be caught up"} {
		if !strings.Contains(d.Text, w) {
			t.Errorf("the shadow account's read-back lacks %q: %s", w, d.Text)
		}
	}
	min := map[string]any{"name": "m85", "kind": "cumulative_premium", "to_age": 85.0, "minimum_premium_annual": rule1(1200.0), "catch_up": "not_allowed", "accrual": "annual", "interest_rate": 0.02}
	d, _ = describeValue(describeRequest{Product: "ul", Key: key, Index: &zero, Value: min, Path: doc})
	if d.Summary != "Minimum premiums · to age 85 · 1,200 per year · no catch-up" || !strings.Contains(d.Text, "1,200 per year, due at each policy anniversary; both sides accumulate at 2% per year") {
		t.Errorf("minimum premiums: %+v", d)
	}
	min["policy_fee_monthly"] = rule1(3.0)
	d, _ = describeValue(describeRequest{Product: "ul", Key: key, Index: &zero, Value: min, Path: doc})
	if d.Text != "" || !slices.ContainsFunc(d.Errors, func(e describeError) bool { return e.Key == "policy_fee_monthly" }) {
		t.Errorf("a shadow charge on minimum premiums: %+v", d)
	}
	spec := map[string]any{"name": "s", "kind": "specified_premium", "lifetime": true}
	d, _ = describeValue(describeRequest{Product: "ul", Key: key, Index: &zero, Value: spec, Path: doc})
	if d.Summary != "Specified premium · for life · each policy's specified premium" || !strings.Contains(d.Text, "from the in-force file.") {
		t.Errorf("specified premium: %+v", d)
	}
}

// The block's read-back reads the whole list and the keys it shares
// through the loader: the guarantees in a line each, the test's frequency,
// the charges at zero account value and the lapses while guaranteed.
func TestDescribeGuarantees(t *testing.T) {
	values := map[string]any{
		sgListKey(ulPrefix):                []any{map[string]any{"name": "s", "kind": "specified_premium", "lifetime": true, "specified_premium_annual": rule1(4200.0)}},
		ulPrefix + "test_frequency":        "annual",
		ulPrefix + "zero_av_charges":       "deficit",
		ulPrefix + "deficit_interest_rate": rule1(0.03),
		sgLapseScalarKey:                   rule1(0.8),
		sgLapseByYearKey:                   rule1([]any{0.01, 0.005}),
	}
	d, err := describeValue(describeRequest{Product: "ul", Key: sgBlockKey(ulPrefix), Value: values})
	if err != nil {
		t.Fatal(err)
	}
	want := "1 guarantee: s (Specified premium · for life · 4,200 per year). When the account value runs out, the policy stays in force while the guarantee is still running and passes its test. " +
		"They are tested at each policy anniversary, the result holding for the policy year. While the account value is zero, the charges build up as a deficit, growing at 3% per year, repaid from later premiums. " +
		"While a guarantee holds and the account value is above zero, policies lapse at 0.8 × the base lapse rate; at zero account value, at 1% in year 1, then 0.5% per year."
	if d.Text != want || len(d.Errors) > 0 {
		t.Errorf("the block:\n%s\nwant\n%s\n%v", d.Text, want, d.Errors)
	}
	values[ulPrefix+"zero_av_charges"] = "waive"
	if d, _ := describeValue(describeRequest{Product: "ul", Key: sgBlockKey(ulPrefix), Value: values}); d.Text != "" || len(d.Errors) == 0 {
		t.Errorf("a deficit rate with charges waived: %+v", d)
	}
}
