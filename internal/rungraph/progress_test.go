package rungraph

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestTypedProgressActualTransitions(t *testing.T) {
	g, _ := newGraph()
	mustAdd(t, g, Node{ID: "gate", Run: value(Gate{Undecided: 7, Reason: "input unavailable"})})
	mustAdd(t, g, Node{ID: "dependent", Deps: []string{"gate"}, Run: value(8)})
	mustAdd(t, g, Node{ID: "failure", Run: func(context.Context, Inputs) (Output, error) { return nil, errors.New("actual failure") }})
	mustAdd(t, g, Node{ID: "skipped", Deps: []string{"failure"}, Run: value(9)})
	seen := map[string][]string{}
	rep, err := g.Execute(context.Background(), Budget{Workers: 1}, ObservingLogger{Observe: func(e ProgressEvent) { seen[e.ID] = append(seen[e.ID], e.State) }})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seen["gate"], []string{"waiting", "running", "done"}) {
		t.Fatal(seen)
	}
	if !reflect.DeepEqual(seen["dependent"], []string{"waiting", "not run"}) {
		t.Fatal(seen)
	}
	if !reflect.DeepEqual(seen["skipped"], []string{"waiting", "skipped"}) {
		t.Fatal(seen)
	}
	for _, event := range rep.Progress() {
		if event.ID == "dependent" && (event.State != "not run" || event.Reason == "") {
			t.Fatal(event)
		}
	}
}

func TestTypedMetadataOutputRoundTrip(t *testing.T) {
	dir := t.TempDir()
	binding := 4
	input := &NodeOutput{NotComputed: "actual unavailable", SolverReadback: &SolverReadback{Binding: &binding, Iterations: 7, Passes: 2, CoupledProjections: 1}, CostOfCapitalReadback: &CostOfCapitalReadback{Rate: .06, Capital: 100, RunoffYears: 2, ModifiedCapital: []float64{100, 50, 0}}}
	if err := WriteOutput(dir, "node", input); err != nil {
		t.Fatal(err)
	}
	output, err := ReadScalars(dir, "node")
	if err != nil {
		t.Fatal(err)
	}
	if output.NotComputed != input.NotComputed || !reflect.DeepEqual(output.SolverReadback, input.SolverReadback) || !reflect.DeepEqual(output.CostOfCapitalReadback, input.CostOfCapitalReadback) {
		t.Fatalf("lost evidence: %+v", output)
	}
}
