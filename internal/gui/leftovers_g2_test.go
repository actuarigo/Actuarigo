package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A premium that is a share of the face with no share given is said in the
// Premiums page's labels, never the premium type's value: in the
// read-back's words (no error under them) and in any engine message.
func TestPremiumShareBlankWords(t *testing.T) {
	d := describePremium(assumptionField{}, "whole_life", map[string]any{"premium.type": "fixed_pct", "premium.pct_of": "face"}, "premium.type")
	want := "Scheduled premium is blank: give the annual premium as a share of the face, by policy year."
	if d.Text != want || len(d.Errors) != 0 {
		t.Errorf("read-back %q, errors %v; want %q and none", d.Text, d.Errors, want)
	}
	_, err := assumptions.ReadPremium([]byte("type: fixed_pct\npct_of: face\n"))
	if got := uiErr(err); strings.Contains(got, "fixed_pct") || !strings.HasPrefix(got, "Scheduled premium is blank") {
		t.Errorf("the message in the page's words: %q", got)
	}
}

// An annuitization rate outside 0 to 1 is not said as a rate that runs.
func TestAnnuitizationOutOfRangeWords(t *testing.T) {
	d := describeAnnuitization(describeRequest{Product: "fda", Value: map[string]any{fdaContract + "annuitization_rate": 5.0}})
	if strings.Contains(d.Text, "500%") || strings.Contains(d.Text, "annuitize each year") {
		t.Errorf("read-back for a rate of 5: %q", d.Text)
	}
	d = describeAnnuitization(describeRequest{Product: "fda", Value: map[string]any{fdaContract + "annuitization_rate": 0.02}})
	if !strings.Contains(d.Text, "2% of contracts annuitize each year") {
		t.Errorf("read-back for a rate of 0.02: %q", d.Text)
	}
}
