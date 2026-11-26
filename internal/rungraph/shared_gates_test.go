package rungraph

import (
	"context"
	"sync/atomic"
	"testing"
)

// A node shared by readers under gates (Node.Gates: a line projection read
// by gated steps) is projected once while any reader's gates are open, is
// not needed when every reader's gate closes, and is not run when a gate
// cannot decide.

// sharedGraph is a projection "lcf" read by step a behind gate a/gate and
// by step b behind gate b/gate (each step's node depends on the
// projection and its gate, as a gated step's nodes do). It returns the
// graph and the projection's run count.
func sharedGraph(t *testing.T, a, b Output) (*Graph, *atomic.Int32) {
	t.Helper()
	g, _ := newGraph()
	runs := &atomic.Int32{}
	lcf := func(context.Context, Inputs) (Output, error) { runs.Add(1); return 1.0, nil }
	mustAdd(t, g, Node{ID: "a/gate", Run: value(a)})
	mustAdd(t, g, Node{ID: "b/gate", Run: value(b)})
	mustAdd(t, g, Node{ID: "lcf/a", Key: "k", Gates: [][]string{{"a/gate"}}, Run: lcf})
	if id := mustAdd(t, g, Node{ID: "lcf/b", Key: "k", Gates: [][]string{{"b/gate"}}, Run: lcf}); id != "lcf/a" {
		t.Fatalf("the second reader's projection is %s, not the shared node", id)
	}
	mustAdd(t, g, Node{ID: "a", Deps: []string{"lcf/a", "a/gate"}, Run: value(2.0)})
	mustAdd(t, g, Node{ID: "b", Deps: []string{"lcf/b", "b/gate"}, Run: value(3.0)})
	return g, runs
}

func TestSharedProjectionOneGateOpen(t *testing.T) {
	g, runs := sharedGraph(t, Gate{Open: true}, Gate{Open: false, Reason: "set_ok is true"})
	rep, err := g.Execute(context.Background(), Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, rep, "lcf/a"); n.State != Done || runs.Load() != 1 {
		t.Errorf("the projection: %+v, run %d times", n, runs.Load())
	}
	if n := state(t, rep, "a"); n.State != Done {
		t.Errorf("a: %+v", n)
	}
	if n := state(t, rep, "b"); n.State != NotNeeded {
		t.Errorf("b: %+v", n)
	}
}

func TestSharedProjectionEveryGateClosed(t *testing.T) {
	g, runs := sharedGraph(t, Gate{Open: false, Reason: "set_ok is true"}, Gate{Open: false, Reason: "set_ok_gross is true"})
	rep, err := g.Execute(context.Background(), Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, rep, "lcf/b"); n.State != NotNeeded || n.Error != "gate: set_ok is true" || runs.Load() != 0 {
		t.Errorf("the projection: %+v, run %d times", n, runs.Load())
	}
	if _, ok := rep.Output("lcf/a"); ok {
		t.Error("a projection not needed has an output")
	}
	for _, id := range []string{"a", "b"} {
		if n := state(t, rep, id); n.State != NotNeeded {
			t.Errorf("%s: %+v", id, n)
		}
	}
}

func TestSharedProjectionUndecided(t *testing.T) {
	g, runs := sharedGraph(t, Gate{Reason: "set_ok is not computed", Undecided: "not computed"}, Gate{Open: false, Reason: "set_ok_gross is true"})
	rep, err := g.Execute(context.Background(), Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, rep, "lcf/a"); n.State != Done || n.Error != "gate undecided: set_ok is not computed" || runs.Load() != 0 {
		t.Errorf("the projection: %+v, run %d times", n, runs.Load())
	}
	if out, _ := rep.Output("lcf/a"); out != "not computed" {
		t.Errorf("the projection's output %v, want the gate's undecided output", out)
	}
	if out, _ := rep.Output("a"); out != "not computed" {
		t.Errorf("a: %v", out)
	}
}

// A reader with no gate: the projection runs without waiting on the other
// reader's gate, whatever it says.
func TestSharedProjectionUngatedReader(t *testing.T) {
	g, _ := newGraph()
	release := make(chan struct{})
	var ranBeforeGate atomic.Bool
	mustAdd(t, g, Node{ID: "a/gate", Run: func(context.Context, Inputs) (Output, error) {
		<-release
		return Gate{Open: false, Reason: "set_ok is true"}, nil
	}})
	mustAdd(t, g, Node{ID: "lcf/a", Key: "k", Gates: [][]string{{"a/gate"}}, Run: func(context.Context, Inputs) (Output, error) {
		ranBeforeGate.Store(true)
		close(release)
		return 1.0, nil
	}})
	mustAdd(t, g, Node{ID: "lcf/c", Key: "k", Gates: [][]string{nil}, Run: value(nil)})
	mustAdd(t, g, Node{ID: "a", Deps: []string{"lcf/a", "a/gate"}, Run: value(2.0)})
	mustAdd(t, g, Node{ID: "c", Deps: []string{"lcf/c"}, Run: value(3.0)})
	rep, err := g.Execute(context.Background(), Budget{Workers: 2, Nodes: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, rep, "lcf/a"); n.State != Done || !ranBeforeGate.Load() {
		t.Errorf("the projection: %+v", n)
	}
	if n := state(t, rep, "c"); n.State != Done {
		t.Errorf("c: %+v", n)
	}
	if n := state(t, rep, "a"); n.State != NotNeeded {
		t.Errorf("a: %+v", n)
	}
}

// A reader whose gate reads the projection (the gate's own inputs read
// it): the projection cannot wait on that gate, so it runs as an ungated
// node, and the graph has no cycle.
func TestSharedProjectionGateReadsIt(t *testing.T) {
	g, _ := newGraph()
	mustAdd(t, g, Node{ID: "lcf/t", Key: "k", Gates: [][]string{{"t/gate"}}, Run: value(1.0)})
	mustAdd(t, g, Node{ID: "set_ok", Deps: []string{"lcf/t"}, Run: value(true)})
	mustAdd(t, g, Node{ID: "dr/gate", Deps: []string{"set_ok"}, Run: value(Gate{Open: false, Reason: "set_ok is true"})})
	mustAdd(t, g, Node{ID: "t/gate", Run: value(Gate{Open: true})})
	mustAdd(t, g, Node{ID: "lcf/dr", Key: "k", Gates: [][]string{{"dr/gate"}}, Run: value(1.0)})
	rep, err := g.Execute(context.Background(), Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, rep, "lcf/t"); n.State != Done {
		t.Errorf("the projection: %+v", n)
	}
	if n := state(t, rep, "set_ok"); n.State != Done {
		t.Errorf("set_ok: %+v", n)
	}
}

// A reader added at run time (an expansion's step under its own gate) to a
// projection a closed gate turned off: the projection waits on the new
// gate and runs when it opens; with the new gate closed too it stays not
// needed.
func TestSharedProjectionReaderAddedLater(t *testing.T) {
	for _, open := range []bool{true, false} {
		g, _ := newGraph()
		runs := &atomic.Int32{}
		lcf := func(context.Context, Inputs) (Output, error) { runs.Add(1); return 1.0, nil }
		mustAdd(t, g, Node{ID: "a/gate", Run: value(Gate{Open: false, Reason: "set_ok is true"})})
		mustAdd(t, g, Node{ID: "lcf/a", Key: "k", Gates: [][]string{{"a/gate"}}, Run: lcf})
		mustAdd(t, g, Node{ID: "a", Deps: []string{"lcf/a", "a/gate"}, Run: value(2.0)})
		// The expander waits on the first reader, so the projection has
		// been turned off before the new reader arrives.
		mustAdd(t, g, Node{ID: "expand", Deps: []string{"a"}, Run: func(context.Context, Inputs) (Output, error) {
			return Expansion{Output: "x", Nodes: []Node{
				{ID: "b/gate", Run: value(Gate{Open: open, Reason: "set_ok_gross is false"})},
				{ID: "lcf/b", Key: "k", Gates: [][]string{{"b/gate"}}, Run: lcf},
				{ID: "b", Deps: []string{"lcf/b", "b/gate"}, Run: value(3.0)},
			}}, nil
		}})
		rep, err := g.Execute(context.Background(), Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		want, runsWant := NotNeeded, int32(0)
		if open {
			want, runsWant = Done, 1
		}
		if n := state(t, rep, "lcf/a"); n.State != want || runs.Load() != runsWant {
			t.Errorf("open %v: the projection %+v, run %d times", open, n, runs.Load())
		}
		if n := state(t, rep, "b"); n.State != want {
			t.Errorf("open %v: b %+v", open, n)
		}
		if n := state(t, rep, "a"); n.State != NotNeeded {
			t.Errorf("open %v: a %+v", open, n)
		}
	}
}

// A node with no Gates keeps today's rule: a closed gate among its Deps
// turns it off, whatever another node of its key would have said.
func TestUnsharedGatesUnchanged(t *testing.T) {
	g, _ := newGraph()
	mustAdd(t, g, Node{ID: "gate", Run: value(Gate{Open: false, Reason: "no"})})
	mustAdd(t, g, Node{ID: "x", Key: "k", Deps: []string{"gate"}, Run: value(1.0)})
	mustAdd(t, g, Node{ID: "y", Key: "k", Gates: [][]string{nil}, Run: value(1.0)})
	rep, err := g.Execute(context.Background(), Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, rep, "x"); n.State != NotNeeded {
		t.Errorf("x: %+v", n)
	}
}
