package gui

// A valuation's run or Check in the run panel's compact line (12-01 N09):
// the step it is calculating in the page's words, never the graph's node
// key ("start ebs/lapse/stress=lapse_up/block=bm_myga"); the log keeps the
// detail.

import (
	"fmt"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// progressStep is a reporting job's step in words: the node started last
// that is still running, its step's label and members ("Liability
// projection · bm_fia · scenario 4"), and how many of the steps are done
// ("12 of 40 steps done"); "" before any step starts.
func progressStep(plans []*plan.Plan, events map[string]rungraph.ProgressEvent) string {
	var cur *rungraph.ProgressEvent
	done := 0
	for id := range events {
		ev := events[id]
		switch ev.State {
		case "waiting":
		case "running":
			if cur == nil || ev.Start.After(cur.Start) || ev.Start.Equal(cur.Start) && ev.ID > cur.ID {
				cur = &ev
			}
		default:
			done++
		}
	}
	count := fmt.Sprintf("%d of %d steps done", done, len(events))
	if cur == nil {
		if done == 0 {
			return ""
		}
		return count
	}
	return nodeWords(plans, cur.ID) + " · " + count
}

// nodeWords is a node of a valuation's graph in words: its step's label
// (the plan's; a liability projection's own), then each member it is for
// (period.MemberWords: "block bm_myga", "scenario 4") and the names
// between, never a setting's key.
func nodeWords(plans []*plan.Plan, id string) string {
	parts := strings.Split(id, "/")
	label := ""
	if st := period.Declaration(plans, id); st != nil {
		label = st.Label
	}
	rest := parts
	if len(parts) > 3 && parts[0] == "aoc" {
		rest = parts[3:]
	}
	if label == "" {
		if rest[0] == "lcf" {
			label = "Liability projection"
		} else {
			label = "Calculating"
		}
	}
	out := []string{label}
	for i, p := range rest {
		if i == 0 || i == 1 && rest[0] != "lcf" {
			continue // the basis and its step: the label says them
		}
		k, _, ok := strings.Cut(p, "=")
		switch {
		case ok && (k == "set" || k == "scope"):
			continue // a scenario set's key, a filter's hash: the step's own
		case ok && k == "overlay":
			out = append(out, "stressed") // a stress's run, named by its file's hash
			continue
		}
		if !ok && strings.ContainsAny(p, ".") {
			continue // a step's part: the label says it
		}
		out = append(out, period.MemberWords(p))
	}
	return strings.Join(out, " · ")
}
