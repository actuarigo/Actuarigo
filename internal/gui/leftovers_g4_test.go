package gui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

// The run's refusal of holdings that mature on or before the valuation
// date (12-09 #4, 12-10 #13): one message in the page's words, counted
// with a few ids, no key and no generated file name, linked to the
// holdings files; another reason its own message.
func TestHoldingsLoadWords(t *testing.T) {
	inner := errors.Join(
		errors.New("asset b6_0016 matures 2026-03-31, on or before the valuation date"),
		errors.New("asset b6_0017 matures 2026-02-28, on or before the valuation date"),
		errors.New("asset s1: window_end_date 2026-01-31 is on or before the valuation date (a structured holding's window must end after it)"),
		errors.New("asset b6_0020 matures 2026-03-31, on or before the valuation date"),
		errors.New("asset b6_0021 matures 2026-03-31, on or before the valuation date"),
	)
	err := fmt.Errorf("structure: the holdings do not load: %w", fmt.Errorf("%s: %w", "/m/config/.close_projection.yaml", inner))
	ms := uiMessages(err)
	if len(ms) != 1 {
		t.Fatalf("messages: %+v", ms)
	}
	m := ms[0]
	want := "5 holdings mature on or before the valuation date (b6_0016, b6_0017, s1 and 2 more)"
	if !strings.HasPrefix(m.Text, want) {
		t.Errorf("text: %q, want it to start %q", m.Text, want)
	}
	for _, bad := range []string{"structure:", "close_projection", "window_end_date", ".yaml"} {
		if strings.Contains(m.Text, bad) {
			t.Errorf("text holds %q: %q", bad, m.Text)
		}
	}
	if len(m.Refs) != 1 || m.Refs[0].Href != "#/assets/holdings" {
		t.Errorf("refs: %+v", m.Refs)
	}
	if got := uiErr(err); got != m.Text {
		t.Errorf("uiErr: %q", got)
	}
	// One holding, and another reason beside it.
	one := fmt.Errorf("structure: the holdings do not load: %w", fmt.Errorf("p.yaml: %w", errors.Join(
		errors.New("asset m2_0028 matures 2026-01-31, on or before the valuation date"),
		errors.New("asset m2_0029: something else"))))
	ms = uiMessages(one)
	if len(ms) != 2 || !strings.HasPrefix(ms[0].Text, "1 holding matures on or before the valuation date (m2_0028).") ||
		!strings.HasPrefix(ms[1].Text, "The holdings do not load: ") {
		t.Errorf("messages: %+v", ms)
	}
}

// A valuation's job in the run panel's compact line (12-01 N09): its step
// in words and the count done, never the node's key.
func TestProgressStepWords(t *testing.T) {
	t0 := time.Now()
	ev := map[string]rungraph.ProgressEvent{
		"lcf/bm_fia/scenario=4/set=market.shocks": {ID: "lcf/bm_fia/scenario=4/set=market.shocks", State: "running", Start: t0.Add(time.Second)},
		"ebs/lapse/stress=lapse_up/block=bm_myga": {ID: "ebs/lapse/stress=lapse_up/block=bm_myga", State: "running", Start: t0},
		"ebs/total": {ID: "ebs/total", State: "waiting"},
		"lcf/bm_fia/scenario=1/set=market.shocks": {ID: "lcf/bm_fia/scenario=1/set=market.shocks", State: "done"},
	}
	got := progressStep(nil, ev)
	if got != "Liability projection · bm_fia · scenario 4 · 1 of 4 steps done" {
		t.Errorf("step: %q", got)
	}
	if w := nodeWords(nil, "ebs/lapse/stress=lapse_up/block=bm_myga"); strings.Contains(w, "=") || strings.Contains(w, "ebs/") || !strings.Contains(w, "block bm_myga") {
		t.Errorf("node words: %q", w)
	}
	if w := nodeWords(nil, "lcf/bm_myga/scenario=1/overlay=c47e66a58b85/scope=0123456789ab"); w != "Liability projection · bm_myga · scenario 1 · stressed" {
		t.Errorf("a stressed run's words: %q", w)
	}
	if progressStep(nil, map[string]rungraph.ProgressEvent{"a/b": {ID: "a/b", State: "waiting"}}) != "" {
		t.Error("a step before any starts")
	}
}

// This run's final-year outflow written as the page writes amounts
// (12-09 #15).
func TestOutflowWords(t *testing.T) {
	in := "bm_myga: 98.0% of policies are still in force at the horizon, 31 Dec 2026, with an account value of 96,473,356. The final year accounts for 4500591.15 in net cash outflow (100.000% of the projected total). What they would be paid after that date is not in this valuation."
	got := outflowWords(in)
	if !strings.Contains(got, "accounts for 4,500,591 in net cash outflow (100.0% of the projected total)") {
		t.Errorf("got %q", got)
	}
}

// A table's Used by on a valuation opens the row naming it (12-01 B13).
func TestValuationUseHref(t *testing.T) {
	if got := valuationUseHref("bermuda_ebs", "ebs", "replace.spreads.table"); got != "#/valuation/bermuda_ebs/"+vsecReinvestment+"?field=rules%3Areplace.spreads.table" {
		t.Errorf("href: %q", got)
	}
	if got := valuationUseHref("bermuda_ebs", "ebs", "no.such.key"); got != "#/valuation/bermuda_ebs" {
		t.Errorf("href: %q", got)
	}
}

// An overlong model name is refused in words before anything is made
// (12-09 #10).
func TestModelNameTooLong(t *testing.T) {
	if why := modelNameProblem(strings.Repeat("m", 300)); why != "Too long: a name has at most 80 characters" {
		t.Errorf("why: %q", why)
	}
	if why := modelNameProblem(strings.Repeat("m", 80)); why != "" {
		t.Errorf("80 characters: %q", why)
	}
}

// A sensitivity's change is labeled as its page labels the input (12-01
// section 4): the Mortality page's Scale.
func TestSensitivityChangeLabel(t *testing.T) {
	f, ok := fieldByKey("mortality.scalar")
	if !ok {
		t.Fatal("no mortality.scalar")
	}
	if got := sensChangeLabel(f); got != "Scale" {
		t.Errorf("label: %q", got)
	}
	if got := sensChangeWords(changeRow{Key: "mortality.scalar", Label: "Scale", Section: "Mortality"}); got != "Mortality › Scale" {
		t.Errorf("summary words: %q", got)
	}
}

// A valuation's name on the pages (12-09 #33): its basis's label when
// named after it or reading as it, else as written, never re-cased.
func TestValuationLabelAsWritten(t *testing.T) {
	for _, c := range []struct{ name, regime, want string }{
		{"us_stat", "us_stat", "US statutory"},
		{"us_stat", "", "US statutory"},
		{"bermuda_ebs", "ebs", "Bermuda EBS"},
		{"Bermuda_EBS", "ebs", "Bermuda EBS"},
		{"reinsurer_a_ebs", "ebs", "reinsurer_a_ebs"},
		{"audit_ifrs", "ifrs17", "audit_ifrs"},
		{"us_stat", "ebs", "us_stat"},
	} {
		if got := valuationLabel(c.name, c.regime); got != c.want {
			t.Errorf("valuationLabel(%q, %q) = %q, want %q", c.name, c.regime, got, c.want)
		}
	}
}
