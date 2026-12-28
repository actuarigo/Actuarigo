package rungraph

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/store"
)

// Every node the graph runs runs exactly once, and a node served from the
// cache or pruned never does (ACT-382): whatever part of its dependencies
// came from the cache, static or added by an expansion, on one worker or
// several.
func TestEachNodeRunsOnce(t *testing.T) {
	for _, workers := range []int{1, 8} {
		for name, cached := range map[string][]string{
			"none cached":          nil,
			"dependencies cached":  {"a", "b"},
			"one dependency":       {"a"},
			"a cached chain":       {"a", "b", "both", "end"},
			"the grouping":         {"group"},
			"a late unit":          {"group", "x/unit=1"},
			"all but the expander": {"a", "b", "both", "end", "group", "x/unit=0", "x/unit=1"},
		} {
			t.Run(fmt.Sprintf("%s, %d workers", name, workers), func(t *testing.T) {
				var g Graph
				var mu sync.Mutex
				ran := map[string]int{}
				run := func(id string, out Output) func(context.Context, Inputs) (Output, error) {
					return func(_ context.Context, in Inputs) (Output, error) {
						mu.Lock()
						defer mu.Unlock()
						ran[id]++
						for d, v := range in {
							if v == nil {
								t.Errorf("%s read nothing from %s", id, d)
							}
						}
						return out, nil
					}
				}
				stored := map[store.Hash]bool{}
				for _, id := range cached {
					stored[store.Hash("key of "+id)] = true
				}
				g.Lookup = func(k store.Hash) (Output, bool) { return "stored", stored[k] }
				g.LateLookup = g.Lookup
				node := func(id string, out Output, deps ...string) Node {
					return Node{ID: id, Key: store.Hash("key of " + id), Deps: deps, Run: run(id, out)}
				}
				mustAdd(t, &g, node("a", "ran"))
				mustAdd(t, &g, node("b", "ran"))
				mustAdd(t, &g, node("both", "ran", "a", "b"))
				mustAdd(t, &g, node("end", "ran", "both"))
				mustAdd(t, &g, Node{ID: "reader", Deps: []string{"a", "b"}, Run: run("reader", "ran")})
				mustAdd(t, &g, node("group", "ran"))
				var x Expansion
				x.Output = "expanded"
				for u := range 3 {
					id := fmt.Sprintf("x/unit=%d", u)
					x.Nodes = append(x.Nodes, node(id, "ran", "group"),
						Node{ID: id + "/reader", Deps: []string{id}, Run: run(id+"/reader", "ran")})
				}
				x.Feed = map[string][]string{"total": {"x/unit=0", "x/unit=1", "x/unit=2"}}
				mustAdd(t, &g, Node{ID: "expander", Deps: []string{"group"}, Run: run("expander", x)})
				mustAdd(t, &g, Node{ID: "total", Deps: []string{"expander"}, Run: run("total", "ran")})
				r, err := g.Execute(context.Background(), Budget{Workers: workers}, nil)
				if err != nil {
					t.Fatal(err)
				}
				if len(r.Nodes) != 14 {
					t.Errorf("%d nodes, want 14", len(r.Nodes))
				}
				for _, n := range r.Nodes {
					want, out := 1, Output("ran")
					switch n.State {
					case Done:
					case Cached:
						want, out = 0, "stored"
					case Pruned:
						want = 0
					default:
						t.Errorf("%s: %s %s", n.ID, n.State, n.Error)
					}
					if ran[n.ID] != want {
						t.Errorf("%s (%s) ran %d times, want %d", n.ID, n.State, ran[n.ID], want)
					}
					if got, ok := r.Output(n.ID); ok && n.ID != "expander" && got != out {
						t.Errorf("%s (%s): output %v, want %v", n.ID, n.State, got, out)
					}
				}
			})
		}
	}
}

// A node of an expansion whose only dependency, of the same expansion, a
// gate already decided turns off is ready once.
func TestExpandedReaderOfGatedNodeRunsOnce(t *testing.T) {
	for _, workers := range []int{1, 8} {
		t.Run(fmt.Sprintf("%d workers", workers), func(t *testing.T) { expandedReaderOfGatedNode(t, workers) })
	}
}

func expandedReaderOfGatedNode(t *testing.T, workers int) {
	var g Graph
	mustAdd(t, &g, Node{ID: "gate", Run: value(Gate{Reason: "closed"})})
	var mu sync.Mutex
	ran := 0
	mustAdd(t, &g, Node{ID: "gate2", Deps: []string{"start"}, Run: value(Expansion{Output: "x", Nodes: []Node{
		{ID: "u/a", Gates: [][]string{{"gate"}}, Run: value("a")},
		{ID: "u/b", Deps: []string{"u/a"}, Run: func(context.Context, Inputs) (Output, error) {
			mu.Lock()
			defer mu.Unlock()
			ran++
			return "b", nil
		}},
	}})})
	mustAdd(t, &g, Node{ID: "start", Deps: []string{"gate0"}, Run: value("s")})
	mustAdd(t, &g, Node{ID: "gate0", Run: value("s")})
	var log strings.Builder
	r, err := g.Execute(context.Background(), Budget{Workers: workers}, printer{&log})
	if err != nil {
		t.Fatal(err)
	}
	if s := state(t, r, "u/a").State; s != NotNeeded {
		t.Errorf("u/a: %s, want %s", s, NotNeeded)
	}
	if ran != 1 {
		t.Errorf("u/b ran %d times, want 1\n%s", ran, log.String())
	}
}

// A reader of a failed dependency does not run and is reported, whatever
// its other dependencies' state: cached, or done.
func TestReaderOfFailedNodeDoesNotRun(t *testing.T) {
	for _, workers := range []int{1, 8} {
		t.Run(fmt.Sprintf("%d workers", workers), func(t *testing.T) {
			var g Graph
			g.Lookup = func(k store.Hash) (Output, bool) { return "stored", k == "cached" }
			mustAdd(t, &g, Node{ID: "cached", Key: "cached", Run: value("ran")})
			mustAdd(t, &g, Node{ID: "plain", Run: value("ran")})
			mustAdd(t, &g, Node{ID: "fails", Deps: []string{"cached"}, Run: func(context.Context, Inputs) (Output, error) {
				return nil, errors.New("no rate")
			}})
			never := func(id string) func(context.Context, Inputs) (Output, error) {
				return func(context.Context, Inputs) (Output, error) {
					t.Errorf("%s ran", id)
					return nil, nil
				}
			}
			mustAdd(t, &g, Node{ID: "reader", Deps: []string{"cached", "fails", "plain"}, Run: never("reader")})
			mustAdd(t, &g, Node{ID: "beyond", Deps: []string{"reader"}, Run: never("beyond")})
			r, err := g.Execute(context.Background(), Budget{Workers: workers}, nil)
			if err != nil {
				t.Fatal(err)
			}
			for id, want := range map[string]struct {
				state State
				why   string
			}{
				"fails":  {Failed, "no rate"},
				"reader": {Skipped, "waits on fails, which failed"},
				"beyond": {Skipped, "waits on reader, which was skipped"},
			} {
				if n := state(t, r, id); n.State != want.state || n.Error != want.why {
					t.Errorf("%s: %s %q, want %s %q", id, n.State, n.Error, want.state, want.why)
				}
			}
		})
	}
}

// addReady lists a node once, and never one that has started.
func TestAddReadyOncePerNode(t *testing.T) {
	var g Graph
	mustAdd(t, &g, Node{ID: "a", Run: value("a")})
	mustAdd(t, &g, Node{ID: "b", Run: value("b")})
	b, err := Budget{}.withDefaults()
	if err != nil {
		t.Fatal(err)
	}
	e := g.prepare(b, nil)
	e.addReady(1)
	e.addReady(0)
	if !slices.Equal(e.ready, []int{0, 1}) {
		t.Errorf("ready %v, want each node once", e.ready)
	}
	e.ready = []int{1}
	e.rep.Nodes[0].Start = time.Now()
	e.addReady(0)
	if !slices.Equal(e.ready, []int{1}) {
		t.Errorf("ready %v: a started node is listed again", e.ready)
	}
}
