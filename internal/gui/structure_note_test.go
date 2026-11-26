package gui

import "testing"

// Structure's one note counts what stops a run, never lists it, and says
// nothing about a finding that does not stop one.
func TestStructureStopNote(t *testing.T) {
	f := func(level, text string) structureFinding { return structureFinding{level, text} }
	for _, c := range []struct {
		findings []structureFinding
		want     string
	}{
		{nil, ""},
		{[]structureFinding{f("warn", "block x has no lines"), f("ok", "each line is in one block")}, ""},
		{[]structureFinding{f("error", "holding B2 in a.csv (portfolio p) is in no segment: its segment value \"x\" matches no segment's where")}, "1 holding is in no segment, so a run stops."},
		{[]structureFinding{f("error", "line a is in no block: say its block in blocks.yaml"), f("error", "line b is in no block: say its block in blocks.yaml"), f("error", "holding h is in segments s and t: a holding is in exactly one segment"), f("error", "segment s is used by blocks a and b with different strategies")},
			"2 products are in no block, 1 holding is in more than one segment and 1 other assignment conflicts, so a run stops. Assign them below."},
	} {
		if got := structureStopNote(c.findings, false); got != c.want {
			t.Errorf("structureStopNote(%v)\n got %q\nwant %q", c.findings, got, c.want)
		}
	}
}
