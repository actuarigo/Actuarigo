package gui

import (
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/period"
	"testing"
)

func TestReportingProgressUsesTypedEvents(t *testing.T) {
	view := &period.Inspection{Nodes: []rungraph.Node{{ID: "basis/value"}}, Aliases: map[string]string{}}
	got := period.BuildGraph(view, nil, nil, []rungraph.ProgressEvent{{ID: "basis/value", State: "running"}})
	nodes := got.Nodes
	if nodes[0].State != "running" {
		t.Fatal(got)
	}
	got = period.BuildGraph(view, nil, nil, []rungraph.ProgressEvent{{ID: "canonical", Aliases: []string{"basis/value"}, State: "cached"}})
	if got.Nodes[0].State != "cached" {
		t.Fatal(got)
	}
	got = period.BuildGraph(view, nil, nil, []rungraph.ProgressEvent{{ID: "basis/value", State: "not run", Reason: "The engine's retained explanation"}})
	node := got.Nodes[0]
	if node.SkippedReason != "The engine's retained explanation" || got.ProgressText != "running 1 of 1" {
		t.Fatal(got)
	}

}
