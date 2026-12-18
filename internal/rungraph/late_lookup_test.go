package rungraph

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
)

// A node an expansion adds under a key is looked up (LateLookup) when it is ready, its
// gate decided: one whose gate opens is served from the Lookup and does not
// run; one whose gate closes is not needed and never looked up.
func TestExpandedNodeLookedUpWhenReady(t *testing.T) {
	g, _ := newGraph()
	key := func(c string) store.Hash { return store.Hash(strings.Repeat(c, 64)) }
	var mu sync.Mutex
	looked := map[store.Hash]int{}
	g.LateLookup = func(k store.Hash) (Output, bool) {
		mu.Lock()
		defer mu.Unlock()
		looked[k]++
		return 7.0, true // every key stored
	}
	ran := map[string]bool{}
	var ranMu sync.Mutex
	mark := func(id string, v Output) func(context.Context, Inputs) (Output, error) {
		return func(context.Context, Inputs) (Output, error) {
			ranMu.Lock()
			ran[id] = true
			ranMu.Unlock()
			return v, nil
		}
	}
	mustAdd(t, g, Node{ID: "units", Run: value([]string{"open", "closed"})})
	mustAdd(t, g, Node{ID: "expand", Deps: []string{"units"}, Run: func(_ context.Context, in Inputs) (Output, error) {
		var x Expansion
		x.Output = "expanded"
		x.Feed = map[string][]string{}
		for k, u := range in["units"].([]string) {
			gate, solve := "solve/unit="+u+"/gate", "solve/unit="+u
			x.Nodes = append(x.Nodes,
				Node{ID: gate, Run: value(Gate{Open: u == "open", Reason: u})},
				Node{ID: solve, Key: key(string(rune('a' + k))), Deps: []string{gate}, Run: mark(solve, 1.0)})
			x.Feed["total"] = append(x.Feed["total"], solve)
		}
		return x, nil
	}})
	mustAdd(t, g, Node{ID: "total", Deps: []string{"expand"}, Run: value(0.0)})
	rep, err := g.Execute(context.Background(), Budget{Workers: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, rep, "solve/unit=open"); n.State != Cached || ran["solve/unit=open"] || looked[key("a")] != 1 {
		t.Errorf("open unit's solve: %+v, ran %v, looked up %d times", n, ran["solve/unit=open"], looked[key("a")])
	}
	if out, _ := rep.Output("solve/unit=open"); out != 7.0 {
		t.Errorf("open unit's solve output %v", out)
	}
	if n := state(t, rep, "solve/unit=closed"); n.State != NotNeeded || looked[key("b")] != 0 {
		t.Errorf("closed unit's solve: %+v, looked up %d times", n, looked[key("b")])
	}
}
