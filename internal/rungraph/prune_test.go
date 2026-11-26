package rungraph

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
)

// A cached node's dependencies do not run unless a live node needs them
// (VB01_13a): the cached solve's uncached LCF dep (and that dep's own dep)
// is pruned; an LCF dep a live node also reads runs.
func TestCachedNodesDepsPruned(t *testing.T) {
	g, _ := newGraph()
	key := store.Hash(strings.Repeat("c", 64))
	g.Lookup = func(h store.Hash) (Output, bool) { return 7.0, h == key }
	var ran atomic.Int64
	count := func(v Output) func(context.Context, Inputs) (Output, error) {
		return func(context.Context, Inputs) (Output, error) { ran.Add(1); return v, nil }
	}
	mustAdd(t, g, Node{ID: "snapshot", Run: count(1.0)})
	mustAdd(t, g, Node{ID: "lcf_a", Deps: []string{"snapshot"}, Run: count(2.0)})
	mustAdd(t, g, Node{ID: "lcf_b", Run: count(3.0)})
	mustAdd(t, g, Node{ID: "solve", Key: key, Deps: []string{"lcf_a", "lcf_b"}, Run: func(context.Context, Inputs) (Output, error) {
		t.Error("cached solve ran")
		return nil, nil
	}})
	mustAdd(t, g, Node{ID: "pv", Deps: []string{"solve"}, Run: func(_ context.Context, in Inputs) (Output, error) { return in["solve"].(float64) + 1, nil }})
	mustAdd(t, g, Node{ID: "report_b", Deps: []string{"lcf_b"}, Run: func(_ context.Context, in Inputs) (Output, error) { return in["lcf_b"], nil }})
	var log strings.Builder
	r, err := g.Execute(context.Background(), Budget{}, printer{&log})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]State{"snapshot": Pruned, "lcf_a": Pruned, "lcf_b": Done, "solve": Cached, "pv": Done, "report_b": Done}
	for id, s := range want {
		if n := state(t, r, id); n.State != s {
			t.Errorf("%s: %s, want %s", id, n.State, s)
		}
	}
	if n := ran.Load(); n != 1 {
		t.Errorf("%d nodes ran, want lcf_b only", n)
	}
	if out, _ := r.Output("pv"); out != 8.0 {
		t.Errorf("pv = %v", out)
	}
	if _, ok := r.Output("lcf_a"); ok {
		t.Error("a pruned node has an output")
	}
	if !strings.Contains(log.String(), "pruned lcf_a") || state(t, r, "lcf_a").Error != prunedReason {
		t.Errorf("log:\n%s", log.String())
	}
}

// A pruned node an expansion links to at run time runs after all, with its
// pruned dependencies.
func TestPrunedNodeRevivedByExpansion(t *testing.T) {
	g, _ := newGraph()
	key := store.Hash(strings.Repeat("d", 64))
	g.Lookup = func(h store.Hash) (Output, bool) { return 1.0, h == key }
	mustAdd(t, g, Node{ID: "base", Run: value(10.0)})
	mustAdd(t, g, Node{ID: "lcf", Deps: []string{"base"}, Run: func(_ context.Context, in Inputs) (Output, error) { return in["base"].(float64) + 1, nil }})
	mustAdd(t, g, Node{ID: "cached", Key: key, Deps: []string{"lcf"}, Run: value(0.0)})
	var got Output
	mustAdd(t, g, Node{ID: "x/expand", Run: value(Expansion{Output: "x", Nodes: []Node{{ID: "x/unit=a", Deps: []string{"lcf"}, Run: func(_ context.Context, in Inputs) (Output, error) {
		got = in["lcf"]
		return got, nil
	}}}})})
	r, err := g.Execute(context.Background(), Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, s := range map[string]State{"base": Done, "lcf": Done, "cached": Cached, "x/unit=a": Done} {
		if n := state(t, r, id); n.State != s {
			t.Errorf("%s: %s (%s), want %s", id, n.State, n.Error, s)
		}
	}
	if got != 11.0 {
		t.Errorf("the unit read %v, want 11", got)
	}
}

// An expansion may feed a pruned node: it stays pruned (only cached nodes
// read it), and the expander does not fail.
func TestExpansionFeedsPrunedNode(t *testing.T) {
	g, _ := newGraph()
	key := store.Hash(strings.Repeat("e", 64))
	g.Lookup = func(h store.Hash) (Output, bool) { return 1.0, h == key }
	mustAdd(t, g, Node{ID: "total", Run: value(0.0)})
	mustAdd(t, g, Node{ID: "cached", Key: key, Deps: []string{"total"}, Run: value(0.0)})
	mustAdd(t, g, Node{ID: "x/expand", Run: value(Expansion{Output: "x", Nodes: []Node{{ID: "x/unit=a", Run: value(2.0)}},
		Feed: map[string][]string{"total": {"x/unit=a"}}})})
	r, err := g.Execute(context.Background(), Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, s := range map[string]State{"total": Pruned, "cached": Cached, "x/expand": Done} {
		if n := state(t, r, id); n.State != s {
			t.Errorf("%s: %s (%s), want %s", id, n.State, n.Error, s)
		}
	}
}

// A node with a dependency not in the graph, read only by cached nodes,
// fails as it would without the cache: pruning never hides it (QA round 1).
func TestMissingDepNotPruned(t *testing.T) {
	g, _ := newGraph()
	key := store.Hash(strings.Repeat("f", 64))
	g.Lookup = func(h store.Hash) (Output, bool) { return 1.0, h == key }
	mustAdd(t, g, Node{ID: "lcf", Deps: []string{"nowhere"}, Run: value(1.0)})
	mustAdd(t, g, Node{ID: "solve", Key: key, Deps: []string{"lcf"}, Run: value(0.0)})
	r, err := g.Execute(context.Background(), Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, r, "lcf"); n.State != Failed || !strings.Contains(n.Error, "nowhere, which is not in the graph") {
		t.Errorf("lcf: %s (%s), want failed", n.State, n.Error)
	}
}

// A Keep node runs under a cached reader, and so do its dependencies; a
// key deduplicated into a Keep node keeps it.
func TestKeepNodeNotPruned(t *testing.T) {
	g, _ := newGraph()
	key := store.Hash(strings.Repeat("9", 64))
	g.Lookup = func(h store.Hash) (Output, bool) { return 1.0, h == key }
	lcfKey := store.Hash(strings.Repeat("8", 64))
	mustAdd(t, g, Node{ID: "inforce", Run: value(1.0)})
	mustAdd(t, g, Node{ID: "lcf", Key: lcfKey, Deps: []string{"inforce"}, Run: value(2.0)})
	mustAdd(t, g, Node{ID: "lcf_alias", Key: lcfKey, Keep: true, Run: value(2.0)})
	mustAdd(t, g, Node{ID: "groups", Key: key, Deps: []string{"lcf"}, Run: value(0.0)})
	r, err := g.Execute(context.Background(), Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, s := range map[string]State{"inforce": Done, "lcf": Done, "groups": Cached} {
		if n := state(t, r, id); n.State != s {
			t.Errorf("%s: %s, want %s", id, n.State, s)
		}
	}
}
