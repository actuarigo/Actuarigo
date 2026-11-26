package plan

import (
	"strings"
	"testing"
)

// The unvetted notice is a declared plan key, never found by searching the
// plan's text: a plan that never says "unvetted" still has it, and only a
// declared status: vetted hides it.
func TestPlanVettingNotice(t *testing.T) {
	const steps = "steps:\n  - {id: a, kind: snapshot, source: inforce}\n"
	for name, c := range map[string]struct {
		body     string
		unvetted bool
		note     string
	}{
		"absent":         {"regime: r\n" + steps, true, DefaultVettingNote},
		"unvetted":       {"regime: r\nvetting: {status: unvetted}\n" + steps, true, DefaultVettingNote},
		"own note":       {"regime: r\nvetting: {status: unvetted, note: \"A test basis.\"}\n" + steps, true, DefaultVettingNote + " A test basis."},
		"note, no state": {"regime: r\nvetting: {note: \"Not reviewed.\"}\n" + steps, true, DefaultVettingNote + " Not reviewed."},
		"vetted":         {"regime: r\nvetting: {status: vetted, note: ignored}\n" + steps, false, ""},
	} {
		p, err := LoadWith(writePlan(t, t.TempDir(), "# a plan that never names its status\n"+c.body), NewRegistry())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if unvetted, note := p.Notice(); unvetted != c.unvetted || note != c.note {
			t.Errorf("%s: notice %v %q, want %v %q", name, unvetted, note, c.unvetted, c.note)
		}
	}
	for name, body := range map[string]string{
		"bad status":  "regime: r\nvetting: {status: approved}\n" + steps,
		"unknown key": "regime: r\nvetting: {status: unvetted, by: reviewer}\n" + steps,
	} {
		if _, err := LoadWith(writePlan(t, t.TempDir(), body), NewRegistry()); err == nil || !strings.Contains(err.Error(), "vetting") && !strings.Contains(err.Error(), "by") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
