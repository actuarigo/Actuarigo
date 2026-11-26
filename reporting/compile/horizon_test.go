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
