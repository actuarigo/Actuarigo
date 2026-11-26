package gui

// Structure › Check's one note (decided): only when a finding
// would stop a run, one quiet sentence saying what, in plain words, with
// the items counted, never listed. A finding that does not stop a run is
// not shown.

import (
	"fmt"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// structureStops are the run-stopping findings the note counts by kind,
// matched on the check's own sentences, in the note's order.
var structureStops = []struct {
	match       func(string) bool
	one, many   string // "1 holding is in no segment", "%d holdings are in no segment"
	assignBelow bool   // the page assigns it (Not yet assigned)
}{
	{func(t string) bool { return strings.HasPrefix(t, "line ") && strings.Contains(t, " is in no block") }, "1 product is in no block", "%d products are in no block", true},
	{func(t string) bool { return strings.HasPrefix(t, "line ") && strings.Contains(t, " is in blocks ") }, "1 product is in more than one block", "%d products are in more than one block", true},
	{func(t string) bool {
		return strings.HasPrefix(t, "holding ") && strings.Contains(t, " is in no segment")
	}, "1 holding is in no segment", "%d holdings are in no segment", false},
	{func(t string) bool {
		return strings.HasPrefix(t, "holding ") && strings.Contains(t, " is in segments ")
	}, "1 holding is in more than one segment", "%d holdings are in more than one segment", false},
	{func(t string) bool {
		return strings.HasPrefix(t, "segments of portfolio ") && strings.Contains(t, " hold a market value")
	}, "1 portfolio's segments do not add up to it", "%d portfolios' segments do not add up to them", false},
}

// structureStopNote is the sentence, "" when nothing stops a run; notLoaded
// says the model's structure files do not load as they are.
func structureStopNote(findings []structureFinding, notLoaded bool) string {
	counts := make([]int, len(structureStops))
	other, below := 0, false
	for _, f := range findings {
		if f.Level != runner.FindingError {
			continue
		}
		matched := false
		for i, k := range structureStops {
			if k.match(f.Text) {
				counts[i]++
				matched = true
				break
			}
		}
		if !matched {
			other++
		}
	}
	var parts []string
	for i, k := range structureStops {
		switch {
		case counts[i] == 1:
			parts = append(parts, k.one)
		case counts[i] > 1:
			parts = append(parts, fmt.Sprintf(k.many, counts[i]))
		}
		below = below || counts[i] > 0 && k.assignBelow
	}
	switch {
	case other == 1:
		parts = append(parts, "1 other assignment conflicts")
	case other > 1:
		parts = append(parts, fmt.Sprintf("%d other assignments conflict", other))
	}
	if len(parts) == 0 {
		// The load's own error repeats the check's; alone, it is a file the
		// structure cannot be read from.
		if notLoaded {
			return "The structure files cannot be read as they are, so a run stops."
		}
		return ""
	}
	text := parts[0]
	if len(parts) > 1 {
		text = strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
	}
	text += ", so a run stops."
	if below {
		text += " Assign them below."
	}
	return text
}
