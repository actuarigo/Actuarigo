// Package rungraph executes a DAG of nodes, each a run or a computation with
// a content key (VB01_3f; handoff 01 §3). Two nodes with the same key are one
// node; independent nodes run in parallel inside a memory, worker and node
// budget; a failing node fails itself and its dependants, never the graph's
// other branches.
//
// The runner does not import this package: the reporting tree builds graphs
// whose node functions call the runner.
package rungraph

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Output is what a node's Run returns: its dependants receive it in their
// Inputs, and Report.Output gives it to the caller.
type Output any

// Inputs are a node's dependencies' outputs, by the IDs its Deps name (an
// alias of a deduplicated node gets that node's output).
type Inputs map[string]Output

// Node is one step of the graph: a run or a computation.
type Node struct {
	ID      string     // readable: "ebs/base/block=deal7/scenario=3"
	Key     store.Hash // content key; "" = never deduplicated
	Deps    []string   // node IDs; a node may name one added later
	Bytes   int64      // estimated peak memory while running
	Workers int        // engine workers it wants (0 = 1); pass to the runner's Options.Workers
	Run     func(ctx context.Context, in Inputs) (Output, error)
	// Keep says the node is never pruned (VB01_13a): its output is read
	// after the run (a run requirement's source: a line's rejected
	// records, a grouping's records with no unit), so it runs whenever it
	// is not cached itself, even when only cached nodes depend on it.
	Keep bool
	// Gates are the gate nodes that can turn the node off, one set per
	// step reading it (a line projection several steps share). The node
	// waits on them as on its Deps but reads none of them (they are not in
	// its Inputs), and it is not needed only when every set holds a closed
	// gate; when no set is open and one is undecided, it finishes as an
	// undecided gate's other dependants do (not run, the gate's Undecided
	// its output). An empty set is a reader no gate turns off: the node
	// then waits on no gate and runs. A node added again under its key adds
	// its sets (Add), and a set whose gate reads the node itself counts as
	// an empty set (the node is needed to decide it). nil: no gate turns
	// the node off but those among its Deps.
	Gates [][]string
}

// gated reports whether gates can turn n off: it has sets, none empty.
func (n *Node) gated() bool {
	return len(n.Gates) > 0 && !slices.ContainsFunc(n.Gates, func(s []string) bool { return len(s) == 0 })
}

// gateIDs are the gate nodes n waits on besides its Deps (its sets'
// gates, once each), none when it is not gated.
func (n *Node) gateIDs() []string {
	if !n.gated() {
		return nil
	}
	var out []string
	for _, set := range n.Gates {
		for _, id := range set {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// edges are every node n waits on: its Deps, then its gates.
func (n *Node) edges() []string {
	gates := n.gateIDs()
	if len(gates) == 0 {
		return n.Deps
	}
	out := slices.Clone(n.Deps)
	for _, id := range gates {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// addGates adds sets to n's, each once (an empty set makes the node
// ungated, and the sets after it are dropped), and reports whether they
// changed.
func (n *Node) addGates(sets [][]string) bool {
	changed := false
	for _, set := range sets {
		if len(set) == 0 {
			if n.gated() || len(n.Gates) == 0 {
				n.Gates, changed = [][]string{{}}, true
			}
			continue
		}
		if len(n.Gates) > 0 && !n.gated() {
			continue // a step no gate turns off reads it already
		}
		set = slices.Clone(set)
		slices.Sort(set)
		set = slices.Compact(set)
		if !slices.ContainsFunc(n.Gates, func(s []string) bool { return slices.Equal(s, set) }) {
			n.Gates, changed = append(n.Gates, set), true
		}
	}
	return changed
}

// Graph is a set of nodes with their dependencies, deduplicated by key.
// Its methods are safe for concurrent use: a node's Run may read the graph
// (Nodes, Aliases) or add to it while Execute adds an expansion's nodes
// (PB item 3). Execute itself is called once at a time.
type Graph struct {
	// Lookup, when set, says whether a key already has a stored output: a
	// node whose key it finds is cached and does not run.
	Lookup func(store.Hash) (Output, bool)
	// LateLookup, when set, is the Lookup of the nodes an expansion adds
	// under a key, asked when such a node is ready (its dependencies
	// finished, its gates decided): a node whose key it finds is cached
	// and does not run. Nil: an expanded node always runs.
	LateLookup func(store.Hash) (Output, bool)

	clock func() time.Time // a test's clock in place of time.Now; safe for concurrent use
	// mu guards the maps below and the fields of their nodes that change
	// after an Add (Deps, Gates, Keep). It is never held while code outside
	// the package runs (a Run, Lookup, a Logger).
	mu      sync.RWMutex
	nodes   map[string]*Node
	byKey   map[store.Hash]string
	aliases map[string]string // alias ID → the node's ID
	// regated are the nodes whose gates changed after they were added (a
	// reader of a shared node added later), for an execution under way.
	regated map[string]bool
	// expanded are the nodes Expand added under a key, by the ID each was
	// added with (a node or an alias), as added. Expansions are added as
	// their expanders finish, concurrently, so which of two expansions
	// that add one key comes first, and so which ID (and which of their
	// dependencies) the node keeps, varies from run to run; canonicalize
	// settles it once an execution is complete, before anything reads the
	// report.
	expanded map[string]Node
}

// Add adds a node and returns its ID. A node whose key is already in the
// graph is that node: Add records the new ID as an alias and returns the
// existing node's ID. A node whose dependencies make a cycle is an error
// naming the cycle, and the graph is left as it was.
func (g *Graph) Add(n Node) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.add(n)
}

// add is Add with g.mu held.
func (g *Graph) add(n Node) (string, error) {
	if g.nodes == nil {
		g.nodes = map[string]*Node{}
		g.byKey = map[store.Hash]string{}
		g.aliases = map[string]string{}
	}
	switch {
	case n.ID == "":
		return "", fmt.Errorf("a node has no ID")
	case n.Run == nil:
		return "", fmt.Errorf("node %s has no Run function", n.ID)
	case n.Bytes < 0:
		return "", fmt.Errorf("node %s: Bytes = %d must not be negative", n.ID, n.Bytes)
	case n.Workers < 0:
		return "", fmt.Errorf("node %s: Workers = %d must not be negative", n.ID, n.Workers)
	case n.Workers > yamlx.MaxWorkers:
		return "", yamlx.OverLimit("node "+n.ID+": Workers", n.Workers, yamlx.MaxWorkers, "a node uses at most as many workers as a run")
	}
	if n.Key != "" {
		if id, ok := g.byKey[n.Key]; ok {
			if n.ID == id {
				g.shareGates(id, n.Gates)
				return id, nil
			}
			if to, ok := g.aliases[n.ID]; ok {
				if to == id {
					g.shareGates(id, n.Gates)
					return id, nil
				}
				return "", fmt.Errorf("node %s is already in the graph as an alias of %s, with another key", n.ID, to)
			}
			if _, ok := g.nodes[n.ID]; ok {
				return "", fmt.Errorf("node %s is already in the graph, with another key", n.ID)
			}
			g.aliases[n.ID] = id
			if cycle := g.cycleThrough(id); cycle != nil {
				delete(g.aliases, n.ID)
				return "", fmt.Errorf("node %s is node %s (the same key), which makes a cycle: %s", n.ID, id, strings.Join(cycle, " → "))
			}
			g.nodes[id].Keep = g.nodes[id].Keep || n.Keep
			g.shareGates(id, n.Gates)
			return id, nil
		}
	}
	if _, ok := g.nodes[n.ID]; ok {
		return "", fmt.Errorf("node %s is already in the graph", n.ID)
	}
	if to, ok := g.aliases[n.ID]; ok {
		return "", fmt.Errorf("node %s is already in the graph as an alias of %s", n.ID, to)
	}
	n.Deps = slices.Clone(n.Deps)
	gates := n.Gates
	n.Gates = nil
	n.addGates(gates)
	g.nodes[n.ID] = &n
	if cycle := g.cycleOrUngate(n.ID); cycle != nil {
		delete(g.nodes, n.ID)
		return "", fmt.Errorf("node %s makes a cycle: %s", n.ID, strings.Join(cycle, " → "))
	}
	if n.Key != "" {
		g.byKey[n.Key] = n.ID
	}
	return n.ID, nil
}

// shareGates adds the gate sets of another reader of node id (a node
// added under its key) to the node's. Only a node with sets shares them
// (a line projection); a set whose gate reads the node ungates it
// (cycleOrUngate).
func (g *Graph) shareGates(id string, sets [][]string) {
	n := g.nodes[id]
	if n == nil || n.Gates == nil || sets == nil {
		return
	}
	if n.addGates(sets) {
		g.regate(id)
		g.cycleOrUngate(id)
	}
}

// regate records that node id's gates changed after it was added.
func (g *Graph) regate(id string) {
	if g.regated == nil {
		g.regated = map[string]bool{}
	}
	g.regated[id] = true
}

// cycleOrUngate is a cycle through start, or nil. A cycle through a gated
// node's gate (the gate reads the node, through its readers) ungates that
// node instead, since its gate cannot be decided without it, and the
// search starts again; a cycle through no such edge is returned.
func (g *Graph) cycleOrUngate(start string) []string {
	for {
		cycle := g.cycleThrough(start)
		if cycle == nil {
			return nil
		}
		ungated := false
		for k := 0; k+1 < len(cycle) && !ungated; k++ {
			n, next := g.nodes[cycle[k]], cycle[k+1]
			if n == nil || !n.gated() {
				continue
			}
			is := func(d string) bool { return g.resolve(d) == next }
			if !slices.ContainsFunc(n.Deps, is) && slices.ContainsFunc(n.gateIDs(), is) {
				n.addGates([][]string{{}})
				g.regate(n.ID)
				ungated = true
			}
		}
		if !ungated {
			return cycle
		}
	}
}

// resolved is resolve under the read lock, for the execution.
func (g *Graph) resolved(id string) string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.resolve(id)
}

// edgesOf are n's edges (a copy), under the read lock.
func (g *Graph) edgesOf(n *Node) []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return slices.Clone(n.edges())
}

// resolve is the node an ID names: itself, or the node it is an alias of.
// The caller holds g.mu.
func (g *Graph) resolve(id string) string {
	if to, ok := g.aliases[id]; ok {
		return to
	}
	return id
}

// cycleThrough is a cycle from the node start back to itself through the
// nodes' dependencies, as IDs ("a", "b", "a"), or nil. A cycle that an Add
// makes passes through the node it added (or the node an alias resolves
// to), so a search from that node finds it.
func (g *Graph) cycleThrough(start string) []string {
	visited := map[string]bool{}
	var path []string
	var walk func(id string) bool
	walk = func(id string) bool {
		n := g.nodes[id]
		if n == nil {
			return false // not added yet: no edges out of it
		}
		path = append(path, id)
		for _, d := range n.edges() {
			d = g.resolve(d)
			if d == start {
				path = append(path, d)
				return true
			}
			if !visited[d] {
				visited[d] = true
				if walk(d) {
					return true
				}
			}
		}
		path = path[:len(path)-1]
		return false
	}
	if walk(start) {
		return path
	}
	return nil
}

// Expand adds an expander's nodes to the graph (Add each, in order) and its
// Feed dependencies to the nodes it names, and returns the added nodes' IDs
// (an alias's node for a deduplicated one). Graph.Execute calls it when an
// expander node returns an Expansion; before Execute it is a batch of Adds.
// A refused node is an error, and the nodes added before it stay.
func (g *Graph) Expand(x Expansion) ([]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	ids := make([]string, 0, len(x.Nodes))
	for _, n := range x.Nodes {
		id, err := g.add(n)
		if err != nil {
			return ids, err
		}
		if _, seen := g.expanded[n.ID]; n.Key != "" && !seen {
			if g.expanded == nil {
				g.expanded = map[string]Node{}
			}
			g.expanded[n.ID] = Node{ID: n.ID, Deps: slices.Clone(n.Deps), Bytes: n.Bytes, Workers: n.Workers, Run: n.Run}
		}
		ids = append(ids, id)
	}
	feed := make([]string, 0, len(x.Feed))
	for id := range x.Feed {
		feed = append(feed, id)
	}
	slices.Sort(feed)
	for _, id := range feed {
		n := g.nodes[g.resolve(id)]
		if n == nil {
			return ids, fmt.Errorf("expansion feeds %s, which is not in the graph", id)
		}
		before := len(n.Deps)
		for _, d := range x.Feed[id] {
			if !slices.Contains(n.Deps, d) {
				n.Deps = append(n.Deps, d)
			}
		}
		if cycle := g.cycleOrUngate(n.ID); cycle != nil {
			n.Deps = n.Deps[:before]
			return ids, fmt.Errorf("expansion feeding %s makes a cycle: %s", n.ID, strings.Join(cycle, " → "))
		}
	}
	return ids, nil
}

// canonicalize gives each node that Expand added, and that has aliases
// Expand added, the first of those IDs in name order (nameBefore) as its
// ID, whatever order the expansions came in, and returns the renames (old
// ID → new). The node becomes the one added under that ID (its Deps,
// Run, Bytes and Workers; dependencies an expansion fed it stay), as if
// it had been added first, and the old ID becomes an alias. A node an Add
// outside an expansion added keeps its ID: those are added in a fixed
// order. The caller holds g.mu.
func (g *Graph) canonicalize() map[string]string {
	if len(g.expanded) == 0 {
		return nil
	}
	renames := map[string]string{}
	for alias, to := range g.aliases {
		if _, ok := g.expanded[alias]; !ok {
			continue
		}
		if _, ok := g.expanded[to]; !ok {
			continue
		}
		best, ok := renames[to]
		if !ok {
			best = to
		}
		if nameBefore(alias, best) {
			renames[to] = alias
		}
	}
	for old, id := range renames {
		n := g.nodes[old]
		was, won := g.expanded[old], g.expanded[id]
		delete(g.nodes, old)
		n.ID = id
		g.nodes[id] = n
		delete(g.aliases, id)
		for alias, to := range g.aliases {
			if to == old {
				g.aliases[alias] = id
			}
		}
		g.aliases[old] = id
		if n.Key != "" {
			g.byKey[n.Key] = id
		}
		if g.regated[old] {
			delete(g.regated, old)
			g.regated[id] = true
		}
		deps := slices.Clone(won.Deps)
		for _, d := range n.Deps {
			if !slices.Contains(was.Deps, d) && !slices.Contains(deps, d) {
				deps = append(deps, d) // fed by an expansion
			}
		}
		prior := n.Deps
		n.Deps = deps
		if g.cycleThrough(id) != nil {
			n.Deps = prior // the winner's own dependencies would make a cycle: keep these
			continue
		}
		n.Run, n.Bytes, n.Workers = won.Run, won.Bytes, won.Workers
	}
	return renames
}

// nameBefore orders the IDs of one node for canonicalize: the shorter
// first (a close's own node before a movement's, whose ID is the same
// under a prefix), then in byte order.
func nameBefore(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

// Nodes are the graph's nodes in ID order (copies: changing one changes
// nothing in the graph).
func (g *Graph) Nodes() []Node {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]Node, 0, len(g.nodes))
	for _, n := range g.nodes {
		c := *n
		c.Deps = slices.Clone(n.Deps)
		if n.Gates != nil {
			c.Gates = make([][]string, len(n.Gates))
			for i, set := range n.Gates {
				c.Gates[i] = slices.Clone(set)
			}
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Node) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// Aliases are the IDs deduplicated into another node, mapped to that node.
func (g *Graph) Aliases() map[string]string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make(map[string]string, len(g.aliases))
	for k, v := range g.aliases {
		out[k] = v
	}
	return out
}
