package rungraph

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/store"
)

// tickClock is a test clock: each reading is the next tick, so a node's
// start and end bound the readings taken while it ran.
type tickClock struct{ n atomic.Int64 }

func (c *tickClock) now() time.Time { return time.Unix(0, c.n.Add(1)) }

func newGraph() (*Graph, *tickClock) {
	c := &tickClock{}
	return &Graph{clock: c.now}, c
}

func value(v Output) func(context.Context, Inputs) (Output, error) {
	return func(context.Context, Inputs) (Output, error) { return v, nil }
}

func mustAdd(t *testing.T, g *Graph, n Node) string {
	t.Helper()
	id, err := g.Add(n)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func state(t *testing.T, r *Report, id string) NodeReport {
	t.Helper()
	n, ok := r.Node(id)
	if !ok {
		t.Fatalf("no node %s in the report", id)
	}
	return n
}

// Two plans' worth of nodes share the base LCF's key: it runs once, and both
// plans' steps get its output.
func TestDedupSharedKeyRunsOnce(t *testing.T) {
	g, _ := newGraph()
	var runs atomic.Int32
	base := func(context.Context, Inputs) (Output, error) { runs.Add(1); return 7.0, nil }
	key := store.Hash(strings.Repeat("a", 64))
	for _, plan := range []string{"ebs", "stat"} {
		id := mustAdd(t, g, Node{ID: plan + "/base", Key: key, Run: base})
		if id != "ebs/base" {
			t.Errorf("%s/base: Add returned %s, want ebs/base", plan, id)
		}
		mustAdd(t, g, Node{ID: plan + "/reserve", Deps: []string{plan + "/base"}, Run: func(_ context.Context, in Inputs) (Output, error) {
			return in[plan+"/base"].(float64) * 2, nil
		}})
	}
	r, err := g.Execute(context.Background(), Budget{Workers: 4}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if runs.Load() != 1 {
		t.Errorf("the shared node ran %d times, want 1", runs.Load())
	}
	if len(r.Nodes) != 3 {
		t.Errorf("%d nodes in the report, want 3", len(r.Nodes))
	}
	if a := state(t, r, "ebs/base").Aliases; len(a) != 1 || a[0] != "stat/base" {
		t.Errorf("aliases %v, want [stat/base]", a)
	}
	for _, id := range []string{"ebs/reserve", "stat/reserve", "stat/base"} {
		if out, ok := r.Output(id); !ok {
			t.Errorf("%s: no output", id)
		} else if id != "stat/base" && out != 14.0 {
			t.Errorf("%s = %v, want 14", id, out)
		}
	}
}

// Four independent nodes at 40% of the byte budget: at most two run at once.
// A node at 150% runs alone.
func TestBudgetBoundsParallelism(t *testing.T) {
	g, _ := newGraph()
	const budget = 1000
	var running, peak atomic.Int32
	var mu sync.Mutex
	work := func(context.Context, Inputs) (Output, error) {
		n := running.Add(1)
		mu.Lock()
		peak.Store(max(peak.Load(), n))
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		running.Add(-1)
		return nil, nil
	}
	for i := range 4 {
		mustAdd(t, g, Node{ID: fmt.Sprintf("n%d", i), Bytes: 400, Run: work})
	}
	mustAdd(t, g, Node{ID: "big", Bytes: 1500, Run: work})
	r, err := g.Execute(context.Background(), Budget{Bytes: budget, Workers: 8}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p := peak.Load(); p > 2 {
		t.Errorf("peak %d nodes running at once, want at most 2", p)
	}
	// The overlap, from the test clock's readings: at each node's start,
	// at most two 40% nodes are running, and none beside the big one.
	for _, a := range r.Nodes {
		if a.State != Done {
			t.Fatalf("%s: %s %s", a.ID, a.State, a.Error)
		}
		var at []string
		for _, b := range r.Nodes {
			if !b.Start.After(a.Start) && a.Start.Before(b.End) {
				at = append(at, b.ID)
			}
		}
		if len(at) > 2 || len(at) > 1 && (a.ID == "big" || slices.Contains(at, "big")) {
			t.Errorf("running when %s started: %v", a.ID, at)
		}
	}
	if !state(t, r, "big").Alone || state(t, r, "n0").Alone {
		t.Errorf("only the big node should be marked alone")
	}
}

// A→B, C: A fails, B is skipped with the sentence, C is done.
func TestFailureIsolation(t *testing.T) {
	g, _ := newGraph()
	mustAdd(t, g, Node{ID: "B", Deps: []string{"A"}, Run: value(1)})
	mustAdd(t, g, Node{ID: "A", Run: func(context.Context, Inputs) (Output, error) { return nil, errors.New("no table") }})
	mustAdd(t, g, Node{ID: "C", Run: value(2)})
	mustAdd(t, g, Node{ID: "D", Deps: []string{"B"}, Run: value(3)})
	var log strings.Builder
	r, err := g.Execute(context.Background(), Budget{}, printer{&log})
	if err != nil {
		t.Fatal(err)
	}
	if a := state(t, r, "A"); a.State != Failed || a.Error != "no table" {
		t.Errorf("A: %s %q", a.State, a.Error)
	}
	if b := state(t, r, "B"); b.State != Skipped || b.Error != "waits on A, which failed" {
		t.Errorf("B: %s %q", b.State, b.Error)
	}
	if d := state(t, r, "D"); d.State != Skipped || d.Error != "waits on B, which was skipped" {
		t.Errorf("D: %s %q", d.State, d.Error)
	}
	if c := state(t, r, "C"); c.State != Done {
		t.Errorf("C: %s %q", c.State, c.Error)
	}
	if !strings.Contains(log.String(), "failed A: no table") {
		t.Errorf("log:\n%s", log.String())
	}
}

type printer struct{ b *strings.Builder }

func (p printer) Printf(format string, args ...any) { fmt.Fprintf(p.b, format+"\n", args...) }

func TestPanicFailsNode(t *testing.T) {
	g, _ := newGraph()
	mustAdd(t, g, Node{ID: "P", Run: func(context.Context, Inputs) (Output, error) { panic("index out of range [3]") }})
	mustAdd(t, g, Node{ID: "Q", Run: value(1)})
	r, err := g.Execute(context.Background(), Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p := state(t, r, "P"); p.State != Failed || !strings.Contains(p.Error, "index out of range [3]") {
		t.Errorf("P: %s %q", p.State, p.Error)
	}
	if q := state(t, r, "Q"); q.State != Done {
		t.Errorf("Q: %s", q.State)
	}
}

// Cancelling stops ready nodes from starting and reaches the running one.
func TestCancellation(t *testing.T) {
	g, _ := newGraph()
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	var sawCancel atomic.Bool
	mustAdd(t, g, Node{ID: "a", Run: func(ctx context.Context, _ Inputs) (Output, error) {
		close(started)
		<-ctx.Done()
		sawCancel.Store(true)
		return nil, ctx.Err()
	}})
	var ran atomic.Int32
	for i := range 3 {
		mustAdd(t, g, Node{ID: fmt.Sprintf("b%d", i), Run: func(context.Context, Inputs) (Output, error) { ran.Add(1); return nil, nil }})
	}
	mustAdd(t, g, Node{ID: "c", Deps: []string{"a"}, Run: value(1)})
	go func() { <-started; cancel() }()
	r, err := g.Execute(ctx, Budget{Nodes: 1, Workers: 4}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if !sawCancel.Load() {
		t.Error("the running node never saw the cancellation")
	}
	if ran.Load() != 0 {
		t.Errorf("%d ready nodes started after the cancellation", ran.Load())
	}
	if a := state(t, r, "a"); a.State != Failed {
		t.Errorf("a: %s", a.State)
	}
	for _, id := range []string{"b0", "b1", "b2", "c"} {
		if n := state(t, r, id); n.State != Skipped {
			t.Errorf("%s: %s %q", id, n.State, n.Error)
		}
	}
}

func TestCachedNodeDoesNotRun(t *testing.T) {
	g, _ := newGraph()
	key := store.Hash(strings.Repeat("b", 64))
	g.Lookup = func(h store.Hash) (Output, bool) { return 5.0, h == key }
	mustAdd(t, g, Node{ID: "lcf", Key: key, Run: func(context.Context, Inputs) (Output, error) { t.Error("cached node ran"); return nil, nil }})
	mustAdd(t, g, Node{ID: "res", Deps: []string{"lcf"}, Run: func(_ context.Context, in Inputs) (Output, error) { return in["lcf"].(float64) + 1, nil }})
	r, err := g.Execute(context.Background(), Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s := state(t, r, "lcf").State; s != Cached {
		t.Errorf("lcf: %s", s)
	}
	if out, _ := r.Output("res"); out != 6.0 {
		t.Errorf("res = %v, want 6", out)
	}
}

func TestCycleIsAnError(t *testing.T) {
	g, _ := newGraph()
	mustAdd(t, g, Node{ID: "a", Deps: []string{"c"}, Run: value(1)})
	mustAdd(t, g, Node{ID: "b", Deps: []string{"a"}, Run: value(1)})
	_, err := g.Add(Node{ID: "c", Deps: []string{"b"}, Run: value(1)})
	if err == nil || !strings.Contains(err.Error(), "c → b → a → c") {
		t.Fatalf("err = %v, want the cycle c → b → a → c", err)
	}
	// The graph is left as it was: a waits on c, which is not in it.
	r, err := g.Execute(context.Background(), Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a := state(t, r, "a"); a.State != Failed || a.Error != "waits on c, which is not in the graph" {
		t.Errorf("a: %s %q", a.State, a.Error)
	}
	// A cycle through an alias: x's key is a's, and a waits on c, now x.
	g2, _ := newGraph()
	k := store.Hash(strings.Repeat("c", 64))
	mustAdd(t, g2, Node{ID: "a", Key: k, Deps: []string{"y"}, Run: value(1)})
	mustAdd(t, g2, Node{ID: "y", Deps: []string{"x"}, Run: value(1)})
	if _, err := g2.Add(Node{ID: "x", Key: k, Run: value(1)}); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Errorf("err = %v, want a cycle", err)
	}
	if _, err := g2.Add(Node{ID: "self", Deps: []string{"self"}, Run: value(1)}); err == nil {
		t.Error("a node waiting on itself was added")
	}
}

func TestAddChecks(t *testing.T) {
	g, _ := newGraph()
	mustAdd(t, g, Node{ID: "a", Run: value(1)})
	for _, n := range []Node{
		{ID: "a", Run: value(1)},
		{ID: "", Run: value(1)},
		{ID: "b"},
		{ID: "c", Bytes: -1, Run: value(1)},
		{ID: "d", Workers: 1000, Run: value(1)},
	} {
		if _, err := g.Add(n); err == nil {
			t.Errorf("Add(%+v) = nil error", n)
		}
	}
	if _, err := g.Execute(context.Background(), Budget{Workers: 1000}, nil); err == nil {
		t.Error("a budget over MaxWorkers ran")
	}
}

// Ready nodes start in ID order, whatever order they were added in.
func TestStartOrderByID(t *testing.T) {
	g, _ := newGraph()
	for _, id := range []string{"c", "a", "b"} {
		mustAdd(t, g, Node{ID: id, Run: value(id)})
	}
	var log strings.Builder
	if _, err := g.Execute(context.Background(), Budget{Workers: 1}, printer{&log}); err != nil {
		t.Fatal(err)
	}
	var starts []string
	for _, l := range strings.Split(log.String(), "\n") {
		if s, ok := strings.CutPrefix(l, "start "); ok {
			starts = append(starts, s)
		}
	}
	if strings.Join(starts, ",") != "a,b,c" {
		t.Errorf("start order %v, want a,b,c", starts)
	}
}
