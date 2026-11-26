package rungraph

import (
	"context"
	"testing"
)

// A closed gate marks its dependants not needed; a dependant of a
// not-needed node still runs, receiving a NotNeededOutput for it (VM-20:
// res = max(npr, dr, sr) with sr not needed when the SET passes).
func TestGateClosedNotNeeded(t *testing.T) {
	g, _ := newGraph()
	ran := map[string]bool{}
	mark := func(id string, v Output) func(context.Context, Inputs) (Output, error) {
		return func(context.Context, Inputs) (Output, error) { ran[id] = true; return v, nil }
	}
	mustAdd(t, g, Node{ID: "set_ok", Run: value(true)})
	mustAdd(t, g, Node{ID: "sr/gate", Deps: []string{"set_ok"}, Run: value(Gate{Open: false, Reason: "set_ok is true"})})
	mustAdd(t, g, Node{ID: "sr", Deps: []string{"sr/gate"}, Run: mark("sr", 1.0)})
	mustAdd(t, g, Node{ID: "dr/gate", Deps: []string{"set_ok"}, Run: value(Gate{Open: true})})
	mustAdd(t, g, Node{ID: "dr", Deps: []string{"dr/gate"}, Run: mark("dr", 2.0)})
	var seen Inputs
	mustAdd(t, g, Node{ID: "res", Deps: []string{"dr", "sr"}, Run: func(_ context.Context, in Inputs) (Output, error) { seen = in; return 3.0, nil }})
	rep, err := g.Execute(context.Background(), Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, rep, "sr"); n.State != NotNeeded || n.Error != "gate: set_ok is true" || ran["sr"] {
		t.Errorf("sr: %+v, ran %v", n, ran["sr"])
	}
	if n := state(t, rep, "dr"); n.State != Done || !ran["dr"] {
		t.Errorf("dr: %+v", n)
	}
	if n := state(t, rep, "res"); n.State != Done {
		t.Errorf("res: %+v", n)
	}
	if nn, ok := seen["sr"].(NotNeededOutput); !ok || nn.Reason == "" || seen["dr"] != 2.0 {
		t.Errorf("res's inputs %v", seen)
	}
	if _, ok := rep.Output("sr"); ok {
		t.Error("a not-needed node has an output")
	}
}

// An expander adds a node per unit when it runs and feeds the aggregate
// that waits on it; the report lists the added nodes in ID order.
func TestExpansion(t *testing.T) {
	g, _ := newGraph()
	mustAdd(t, g, Node{ID: "group", Run: value([]string{"a", "b"})})
	mustAdd(t, g, Node{ID: "npr/expand", Deps: []string{"group"}, Run: func(_ context.Context, in Inputs) (Output, error) {
		var x Expansion
		x.Output = "expanded"
		x.Feed = map[string][]string{}
		for _, u := range in["group"].([]string) {
			id := "npr/unit=" + u
			v := float64(len(u))
			x.Nodes = append(x.Nodes, Node{ID: id, Deps: []string{"group"}, Run: value(v)})
			x.Feed["total"] = append(x.Feed["total"], id)
		}
		return x, nil
	}})
	var got Inputs
	mustAdd(t, g, Node{ID: "total", Deps: []string{"npr/expand"}, Run: func(_ context.Context, in Inputs) (Output, error) { got = in; return len(in), nil }})
	rep, err := g.Execute(context.Background(), Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"npr/unit=a", "npr/unit=b", "total"} {
		if n := state(t, rep, id); n.State != Done {
			t.Errorf("%s: %+v", id, n)
		}
	}
	if got["npr/unit=a"] != 1.0 || got["npr/unit=b"] != 1.0 || got["npr/expand"] != "expanded" {
		t.Errorf("total's inputs %v", got)
	}
	for i := 1; i < len(rep.Nodes); i++ {
		if rep.Nodes[i-1].ID >= rep.Nodes[i].ID {
			t.Fatalf("report not in ID order: %s before %s", rep.Nodes[i-1].ID, rep.Nodes[i].ID)
		}
	}
	if len(g.Nodes()) != 5 {
		t.Errorf("%d nodes after expansion", len(g.Nodes()))
	}
}

// An expansion that feeds a node that has run fails the expander.
func TestExpansionFeedStarted(t *testing.T) {
	g, _ := newGraph()
	mustAdd(t, g, Node{ID: "done", Run: value(1)})
	mustAdd(t, g, Node{ID: "x", Deps: []string{"done"}, Run: value(Expansion{Nodes: []Node{{ID: "u", Run: value(2)}}, Feed: map[string][]string{"done": {"u"}}})})
	rep, err := g.Execute(context.Background(), Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, rep, "x"); n.State != Failed {
		t.Errorf("x: %+v", n)
	}
}

// An undecided gate (VB01_13b): its dependants do not run; each is done
// with the gate's Undecided output, which their readers read.
func TestGateUndecidedNotRun(t *testing.T) {
	g, _ := newGraph()
	ran := false
	mustAdd(t, g, Node{ID: "sr/gate", Run: value(Gate{Reason: "x is not computed", Undecided: "not computed"})})
	mustAdd(t, g, Node{ID: "sr", Deps: []string{"sr/gate"}, Run: func(context.Context, Inputs) (Output, error) { ran = true; return 1.0, nil }})
	var seen Inputs
	mustAdd(t, g, Node{ID: "res", Deps: []string{"sr"}, Run: func(_ context.Context, in Inputs) (Output, error) { seen = in; return 3.0, nil }})
	rep, err := g.Execute(context.Background(), Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, rep, "sr"); n.State != Done || ran {
		t.Errorf("sr: %+v, ran %v", n, ran)
	}
	if out, _ := rep.Output("sr"); out != "not computed" || seen["sr"] != "not computed" {
		t.Errorf("sr's output %v, res read %v", out, seen["sr"])
	}
	if len(rep.RunTimings(func(id string) NodeInfo { return NodeInfo{Projects: id == "sr"} })) != 0 {
		t.Error("a node not run has a timing")
	}
}
