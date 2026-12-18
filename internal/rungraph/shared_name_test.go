package rungraph

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
)

// movementsGraph is two movements' expanders that each add the opening read
// of unit u under their own prefix with one key, and a reader per
// movement. first says which expander finishes first: the other waits on
// it through a dependency the graph's hash would not see in a real close
// (here only the order matters).
func movementsGraph(t *testing.T, first string) (*Graph, map[string]Inputs) {
	t.Helper()
	g, _ := newGraph()
	seen := map[string]Inputs{}
	var mu sync.Mutex
	key := store.Hash("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	expander := func(prefix string) func(context.Context, Inputs) (Output, error) {
		return func(context.Context, Inputs) (Output, error) {
			id := prefix + "opening/unit=u"
			reader := prefix + "csm/unit=u"
			return Expansion{Output: prefix, Nodes: []Node{
				{ID: id, Key: key, Deps: []string{prefix + "market"}, Run: value(41.0)},
				{ID: reader, Deps: []string{id}, Run: func(_ context.Context, in Inputs) (Output, error) {
					mu.Lock()
					seen[reader] = in
					mu.Unlock()
					return in[id].(float64) + 1, nil
				}},
			}}, nil
		}
	}
	other := map[string]string{"aoc/b/new_business/": "aoc/b/expected/", "aoc/b/expected/": "aoc/b/new_business/"}
	for _, prefix := range []string{"aoc/b/expected/", "aoc/b/new_business/"} {
		var deps []string
		if prefix != first {
			deps = []string{other[prefix] + "expand"}
		}
		mustAdd(t, g, Node{ID: prefix + "market", Run: value(prefix)})
		mustAdd(t, g, Node{ID: prefix + "expand", Deps: deps, Run: expander(prefix)})
	}
	return g, seen
}

// A node two expansions add under one key keeps the same ID whichever
// expansion is added first, with that ID's own dependencies; the other
// ID is its alias, and each reader receives the node's output under the
// ID it named.
func TestSharedNodeNameIndependentOfOrder(t *testing.T) {
	const want, alias = "aoc/b/expected/opening/unit=u", "aoc/b/new_business/opening/unit=u"
	for _, first := range []string{"aoc/b/expected/", "aoc/b/new_business/"} {
		t.Run(first, func(t *testing.T) {
			g, seen := movementsGraph(t, first)
			rep, err := g.Execute(context.Background(), Budget{Workers: 4}, nil)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, n := range rep.Nodes {
				ids = append(ids, n.ID)
			}
			if !slices.Contains(ids, want) || slices.Contains(ids, alias) {
				t.Fatalf("report nodes %v: want %s kept and %s an alias", ids, want, alias)
			}
			if n := state(t, rep, alias); n.ID != want || !slices.Equal(n.Aliases, []string{alias}) || n.State != Done {
				t.Errorf("the alias names %+v", n)
			}
			if !slices.IsSortedFunc(rep.Nodes, func(a, b NodeReport) int { return strings.Compare(a.ID, b.ID) }) {
				t.Errorf("report not in ID order: %v", ids)
			}
			for _, reader := range []string{"aoc/b/expected/csm/unit=u", "aoc/b/new_business/csm/unit=u"} {
				if out, ok := rep.Output(reader); !ok || out != 42.0 {
					t.Errorf("%s: %v %v", reader, out, ok)
				}
				if deps := rep.Dependencies(reader); !slices.Equal(deps, []string{want}) {
					t.Errorf("%s's dependencies %v", reader, deps)
				}
			}
			if in := seen["aoc/b/new_business/csm/unit=u"]; in[alias] != 41.0 {
				t.Errorf("the second reader's inputs %v", in)
			}
			// The node is the one added under the kept ID: its own
			// dependencies, not the first-added candidate's.
			if deps := rep.Dependencies(want); !slices.Equal(deps, []string{"aoc/b/expected/market"}) {
				t.Errorf("the shared node's dependencies %v", deps)
			}
			if a := g.Aliases(); a[alias] != want || len(a) != 1 {
				t.Errorf("graph aliases %v", a)
			}
			if !slices.ContainsFunc(g.Nodes(), func(n Node) bool { return n.ID == want }) {
				t.Error("the graph does not hold the kept ID")
			}
		})
	}
}

// A node an Add outside an expansion added keeps its ID: such nodes are
// added in a fixed order, and a shorter ID an expansion adds later is its
// alias.
func TestAddedNodeKeepsItsID(t *testing.T) {
	g, _ := newGraph()
	key := store.Hash("fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210")
	mustAdd(t, g, Node{ID: "zz/long/opening", Key: key, Run: value(1.0)})
	mustAdd(t, g, Node{ID: "expand", Run: func(context.Context, Inputs) (Output, error) {
		return Expansion{Nodes: []Node{{ID: "a/opening", Key: key, Run: value(1.0)}}}, nil
	}})
	rep, err := g.Execute(context.Background(), Budget{Workers: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := state(t, rep, "a/opening"); n.ID != "zz/long/opening" {
		t.Errorf("the node is %s", n.ID)
	}
}

// The kept ID is the same over many runs on several workers, the
// expanders racing (no order between them).
func TestSharedNodeNameUnderRace(t *testing.T) {
	key := store.Hash("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	for k := range 50 {
		g, _ := newGraph()
		for _, prefix := range []string{"m/c/", "m/a/", "m/d/", "m/b/"} {
			mustAdd(t, g, Node{ID: prefix + "expand", Run: func(context.Context, Inputs) (Output, error) {
				return Expansion{Nodes: []Node{{ID: prefix + "opening", Key: key, Run: value(1.0)}}}, nil
			}})
		}
		rep, err := g.Execute(context.Background(), Budget{Workers: 4}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if n := state(t, rep, "m/d/opening"); n.ID != "m/a/opening" || fmt.Sprint(n.Aliases) != "[m/b/opening m/c/opening m/d/opening]" {
			t.Fatalf("run %d: %+v", k, n)
		}
	}
}
