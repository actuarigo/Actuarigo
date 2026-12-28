package compile

import (
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// The close's horizon line (EB2b §3.2): the share to one place, the date,
// the value with thousands separators, and what happens after the date,
// with lapse_at_horizon off and on.
func TestHorizonText(t *testing.T) {
	f := runner.HorizonFacts{Line: "fda", InForce: 32, Policies: 1000, Date: time.Date(2041, 1, 31, 0, 0, 0, 0, time.UTC), Value: 1250000.4, AccountValue: true}
	if got, want := HorizonText(f), "fda: 3.2% of policies are still in force at the horizon, 31 Jan 2041, with an account value of 1,250,000. What they would be paid after that date is not in this valuation."; got != want {
		t.Errorf("off:\n got %q\nwant %q", got, want)
	}
	f.Lapsed = true
	if got, want := HorizonText(f), "fda: 3.2% of policies are still in force at the horizon, 31 Jan 2041, with an account value of 1,250,000. They are paid their account value at that date."; got != want {
		t.Errorf("on:\n got %q\nwant %q", got, want)
	}
	f.AccountValue, f.Value = false, 999.5
	if got, want := HorizonText(f), "fda: 3.2% of policies are still in force at the horizon, 31 Jan 2041, with a cash value of 1,000. They are paid their cash value at that date."; got != want {
		t.Errorf("cash value:\n got %q\nwant %q", got, want)
	}
	f.Value, f.Lapsed = 0, false
	if got, want := HorizonText(f), "fda: 3.2% of policies are still in force at the horizon, 31 Jan 2041. What they would be paid after that date is not in this valuation."; got != want {
		t.Errorf("no value:\n got %q\nwant %q", got, want)
	}
}

// withoutHorizon are the information lines but those on business still in
// force at the horizon (EB2b §3), which every close on a long-lived line
// says: for a test about other lines.
func withoutHorizon(lines []string) []string {
	var out []string
	for _, l := range lines {
		if !strings.Contains(l, "of policies are still in force at the horizon") {
			out = append(out, l)
		}
	}
	return out
}

// An IFRS 17 product is projected in its cohorts: its horizon facts are
// the cohorts' added up for each projection (scenario), so the share is
// the product's, not the largest cohort's.
func TestHorizonSum(t *testing.T) {
	d := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	facts := []runner.HorizonFacts{
		{Line: "wl", Scenario: 0, InForce: 9, Policies: 10, Date: d, Value: 100, FinalYearOutflow: 1, TotalOutflow: 10},
		{Line: "wl", Scenario: 0, InForce: 1, Policies: 10, Date: d, Value: 50, FinalYearOutflow: 2, TotalOutflow: 20},
		{Line: "wl", Scenario: 1, InForce: 3, Policies: 4, Date: d},
	}
	got := horizonSum(facts, []string{"lcf/wl/scenario=0", "lcf/wl/scenario=0", "lcf/wl/scenario=1"})
	if len(got) != 2 {
		t.Fatalf("%d projections, want 2: %+v", len(got), got)
	}
	if s := got[0]; s.InForce != 10 || s.Policies != 20 || s.Value != 150 || s.FinalYearOutflow != 3 || s.TotalOutflow != 30 || s.Share() != 0.5 {
		t.Errorf("scenario 0 summed: %+v", s)
	}
	if s := got[1]; s.InForce != 3 || s.Policies != 4 || s.Scenario != 1 {
		t.Errorf("scenario 1: %+v", s)
	}
}

// TestCentsWord: thousands separators, and the cents only when there are any.
func TestCentsWord(t *testing.T) {
	for x, want := range map[float64]string{2000: "2,000", 72030.754: "72,030.75", 1999.999: "2,000", 0.01: "0.01", -0.001: "0", -1234.5: "-1,234.50"} {
		if got := centsWord(x); got != want {
			t.Errorf("%v: %q, want %q", x, got, want)
		}
	}
}
