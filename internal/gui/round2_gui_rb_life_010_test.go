//go:build audit

package gui

import (
	"strings"
	"testing"
)

// Handoff (a): premium.pct_of under a non-fixed_pct type is left out of the
// read-back's YAML and of the saved file.

// gui-rb-life-02: the dividend read-back rounds the scale multiple to two
// decimals; the loader and the engine use 0.875.
func TestAuditDividendScalarRounded(t *testing.T) {
	values, path := parValues(t)
	values["dividends.dividend_scale_scalar"] = pageRule(0.875)
	values["dividends.scale_scalar_by_calendar_year"] = map[string]any{"2027": 0.955}
	d := describeDividendsOf(t, values, path)
	t.Logf("read-back: %q errors %v", d.Text, d.Errors)
	if !strings.Contains(d.Text, "0.875 times") {
		t.Errorf("scale multiple 0.875 read back as %q", d.Text)
	}
	if strings.Contains(d.Text, "2027") && !strings.Contains(d.Text, "0.955") {
		t.Errorf("calendar-year multiple 0.955 not read back as given")
	}
}

// gui-rb-life-01: a rider premium with no premium_years is read back as
// "paid while the base pays premiums"; on a single premium base the engine
// charges it every year of the rider's cover (riderSchedule.own).
func TestAuditRiderPremiumSingleBase(t *testing.T) {
	item := map[string]any{"name": "ADB", "kind": "accidental_death",
		"claim_rate":       map[string]any{"table": "adb_q.csv"},
		"premium_per_1000": map[string]any{"table": "adb_prem.csv"}, "to_age": 70}
	i := 0
	d, err := describeValue(describeRequest{Product: "preneed", Key: "riders", Index: &i, Value: item})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Errors) > 0 { // the page's Varying form
		for _, k := range []string{"claim_rate", "premium_per_1000", "to_age"} {
			item[k] = pageRule(item[k])
		}
		d, _ = describeValue(describeRequest{Product: "preneed", Key: "riders", Index: &i, Value: item})
	}
	t.Logf("read-back: %q errors %v", d.Text, d.Errors)
	if len(d.Errors) > 0 || d.Text == "" {
		t.Fatalf("rider read-back unavailable: %+v", d.Errors)
	}
	if strings.Contains(d.Text, "paid while the base pays premiums") {
		t.Errorf("read-back says the rider premium stops with the base's; on a single premium preneed record the engine charges it annually to age 70: %q", d.Text)
	}
}
