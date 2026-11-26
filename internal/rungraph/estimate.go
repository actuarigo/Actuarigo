package rungraph

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/store"
)

// NodeInfo is what the estimate needs to know about a node and the graph
// does not carry: the reporting tree that builds the graph knows it.
type NodeInfo struct {
	Kind        string // "lcf", "asset-solve", ...; the timings' kind
	Line        string // the line the node projects; "" = none
	Records     int    // work per scenario: policies, or asset records × iterations for a solve
	Scenarios   int    // scenarios it projects (0 = 1)
	Projects    bool   // a liability line projection (hit or miss in the store)
	SolveTarget bool   // an asset solve (a node with a solve target)
	Coupled     bool   // a coupled product's line (handoff 01 §1)
}

// EstimateHints are the estimate's inputs beyond the graph.
type EstimateHints struct {
	// Info describes a node by ID; nil, or a zero NodeInfo, is a node the
	// estimate does not count.
	Info func(id string) NodeInfo
	// Has says whether a key has a stored output (store.Store.Has: a stat).
	// nil falls back to the graph's Lookup, then to "no".
	Has func(store.Hash) bool
	// Iterations is the assumed iterations per solve (default 8).
	Iterations int
	// Blocks, Stresses and LadderRungs word the sentence ("4 blocks × (1 +
	// 6 stresses) solves"); with Blocks 0 it says "n solves".
	Blocks, Stresses, LadderRungs int
	// Timings are the measured rates (ReadTimings); nil = none yet.
	Timings *Timings
	// Budget is the budget the graph will run in, for the peak bytes.
	Budget Budget
	// Parallel is how many nodes the seconds are spread over (default 1).
	Parallel int
}

// Range is a low–high span.
type Range struct{ Low, High float64 }

// Estimate is what the graph will cost, before it runs.
type Estimate struct {
	LCFProjections   int // line projections that will run (store misses)
	LCFReused        int // line projections whose key is already stored
	Solves           int // asset solves
	SolveProjections int // Solves × scenarios × Iterations
	CoupledLines     []string
	Iterations       int   // assumed per solve
	Seconds          Range // from measured timings; see HasTiming
	HasTiming        bool  // false: counts only, "no timing yet"
	Bytes            int64 // peak, from the executor's admission rule

	hints EstimateHints
}

// Estimate counts what g will cost. It reads the store only through Has
// (a stat per key) and runs nothing.
func (g *Graph) Estimate(h EstimateHints) Estimate { return EstimateGraph(g, h) }

// EstimateGraph is Estimate(g, hints).
func EstimateGraph(g *Graph, h EstimateHints) Estimate {
	if h.Iterations <= 0 {
		h.Iterations = 8
	}
	if h.Parallel <= 0 {
		h.Parallel = 1
	}
	has := h.Has
	if has == nil {
		has = func(k store.Hash) bool {
			if g.Lookup == nil {
				return false
			}
			_, ok := g.Lookup(k)
			return ok
		}
	}
	e := Estimate{Iterations: h.Iterations, hints: h}
	// The nodes as the graph holds them now, under its lock; has and Info
	// are the caller's and run without it.
	g.mu.RLock()
	ids := make([]string, 0, len(g.nodes))
	for id := range g.nodes {
		ids = append(ids, id)
	}
	byID := make(map[string]*Node, len(ids))
	for _, id := range ids {
		byID[id] = g.nodes[id]
	}
	g.mu.RUnlock()
	slices.Sort(ids)
	var runBytes, maxNode int64
	var low, high float64
	timed, untimed := false, false
	coupled := map[string]bool{}
	for _, id := range ids {
		n := byID[id]
		var info NodeInfo
		if h.Info != nil {
			info = h.Info(id)
		}
		stored := n.Key != "" && has(n.Key)
		if info.Coupled && info.Line != "" {
			coupled[info.Line] = true
		}
		if stored {
			if info.Projects {
				e.LCFReused++
			}
			continue
		}
		if info.Projects {
			e.LCFProjections++
		}
		sc := max(info.Scenarios, 1)
		if info.SolveTarget {
			e.Solves++
			e.SolveProjections += sc * h.Iterations
		}
		runBytes += n.Bytes
		maxNode = max(maxNode, n.Bytes)
		if info.Projects || info.SolveTarget {
			units := float64(info.Records) * float64(sc)
			if lo, hi, ok := h.Timings.rate(info.Line, info.Kind); ok {
				low += lo * units
				high += hi * units
				timed = true
			} else {
				untimed = true
			}
		}
	}
	// The executor admits nodes while their bytes fit the budget, and runs
	// one over the budget alone: the peak is the bigger of the largest node
	// and what fits.
	b, err := h.Budget.withDefaults()
	if err != nil {
		b = Budget{Bytes: h.Budget.Bytes}
	}
	e.Bytes = max(maxNode, min(runBytes, b.Bytes))
	e.CoupledLines = slices.Sorted(maps.Keys(coupled))
	if timed && !untimed {
		e.HasTiming = true
		e.Seconds = Range{low / float64(h.Parallel), high / float64(h.Parallel)}
	}
	return e
}

// Sentence is the estimate in words: "4 blocks × (1 + 6 stresses) solves ×
// 9 scenarios × ~8 iterations ≈ 2,016 asset projections; 3 lines to project
// (2 coupled), 14 reused; about 6–9 minutes."
func (e Estimate) Sentence() string {
	var b strings.Builder
	h := e.hints
	switch {
	case e.Solves == 0:
		b.WriteString("no asset solves")
	default:
		sc := e.SolveProjections / (e.Solves * e.Iterations)
		if h.Blocks > 0 {
			fmt.Fprintf(&b, "%s × (1", plural(h.Blocks, "block"))
			if h.Stresses > 0 {
				fmt.Fprintf(&b, " + %s", plural(h.Stresses, "stress"))
			}
			if h.LadderRungs > 0 {
				fmt.Fprintf(&b, " + %s", plural(h.LadderRungs, "rung"))
			}
			b.WriteString(") solves")
		} else {
			b.WriteString(plural(e.Solves, "solve"))
		}
		fmt.Fprintf(&b, " × %s × ~%d iterations ≈ %s asset projections", plural(sc, "scenario"), e.Iterations, group(e.SolveProjections))
	}
	fmt.Fprintf(&b, "; %s to project", plural(e.LCFProjections, "line"))
	if len(e.CoupledLines) > 0 {
		fmt.Fprintf(&b, " (%d coupled)", len(e.CoupledLines))
	}
	fmt.Fprintf(&b, ", %d reused; ", e.LCFReused)
	if e.HasTiming {
		b.WriteString("about " + minutes(e.Seconds))
	} else {
		b.WriteString("no timing yet")
	}
	return b.String() + "."
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	if strings.HasSuffix(word, "s") {
		return fmt.Sprintf("%d %ses", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func group(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func minutes(r Range) string {
	if r.High < 60 {
		return fmt.Sprintf("%d–%d seconds", int(r.Low+0.5), int(r.High+0.5))
	}
	lo, hi := int(r.Low/60+0.5), int(r.High/60+0.5)
	if lo == hi {
		return plural(lo, "minute")
	}
	return fmt.Sprintf("%d–%d minutes", lo, hi)
}
