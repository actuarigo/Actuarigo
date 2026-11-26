package aoc

import (
	"fmt"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// Cost is what a rung cost, read from the graph's report: its liability
// projections and asset solves whose key differs from the rung before's
// node of the same step (the rung re-projects or re-solves them), and its
// keyed nodes whose key is the rung before's (reused: the same node).
// opening ran nothing; the first rung after it is compared with the prior
// period's results (each node output's key). A rung's projection may still
// be served by the LCF store or shared with the base or another rung: the
// count is what the rung changes, not where the work ran.
type Cost struct {
	Rung        string
	Projections int
	Solves      int
	Reused      int
	// Omitted are the steps left out of the rung, valued at the period's
	// ends only (RungGraph.Omitted): the saving of not running them.
	Omitted []string
	// Lines are the lines it re-projects, sorted.
	Lines []string
	// CachedLines have the preceding rung's identical liability projection key.
	CachedLines []string
}

// keys are a rung's keyed nodes by their base ID (the ID with the rung's
// prefix taken off), from the report (an alias by its node's key).
func (r RungGraph) keys(rep *rungraph.Report) (map[string]store.Hash, error) {
	out := map[string]store.Hash{}
	if r.Rung.Name == Opening {
		return out, nil // read per node from the prior's results (openingKey)
	}
	mine := func(id string) (string, bool) {
		if r.Prefix == "" {
			return id, !strings.HasPrefix(id, "aoc/")
		}
		return strings.CutPrefix(id, r.Prefix)
	}
	for _, n := range rep.Nodes {
		if n.Key == "" {
			continue
		}
		for _, id := range append([]string{n.ID}, n.Aliases...) {
			if x, ok := mine(id); ok {
				out[x] = n.Key
			}
		}
	}
	return out, nil
}

// openingKey is the key of the prior's node id in its results, "" when it
// has none.
func (r RungGraph) openingKey(id string) store.Hash {
	o, err := rungraph.ReadScalars(r.Results, id)
	if err != nil {
		return ""
	}
	return o.Key
}

// Costs are the rungs' costs, in the ladder's order, each against the rung
// before it.
func Costs(rungs []RungGraph, rep *rungraph.Report) ([]Cost, error) {
	out := make([]Cost, len(rungs))
	var prev map[string]store.Hash
	prevOpening := false
	for i, r := range rungs {
		c := Cost{Rung: r.Rung.Name, Omitted: r.Omitted}
		ks, err := r.keys(rep)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.Rung.Name, err)
		}
		if r.Rung.Name != Opening && i > 0 {
			ids := make([]string, 0, len(ks))
			for id := range ks {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				was := prev[id]
				if prevOpening {
					was = rungs[i-1].openingKey(id)
				}
				if was == ks[id] {
					c.Reused++
					if line, ok := strings.CutPrefix(id, "lcf/"); ok {
						line, _, _ = strings.Cut(line, "/")
						c.CachedLines = append(c.CachedLines, line)
					}
					continue
				}
				if line, ok := strings.CutPrefix(id, "lcf/"); ok {
					c.Projections++
					line, _, _ = strings.Cut(line, "/")
					if n := len(c.Lines); n == 0 || c.Lines[n-1] != line {
						c.Lines = append(c.Lines, line)
					}
					continue
				}
				if out, ok := rep.Output(r.ID(id)); ok {
					if res, ok := out.(*compile.Result); ok && res.Solve != nil {
						c.Solves++
					}
				}
			}
			sort.Strings(c.Lines)
			sort.Strings(c.CachedLines)
			c.CachedLines = dedupSorted(c.CachedLines)
			c.Lines = dedupSorted(c.Lines)
		}
		out[i] = c
		prev, prevOpening = ks, r.Rung.Name == Opening
	}
	return out, nil
}

func dedupSorted(xs []string) []string {
	out := xs[:0]
	for i, x := range xs {
		if i == 0 || x != xs[i-1] {
			out = append(out, x)
		}
	}
	return out
}

// String is the cost in words: "expected: 12 line projections, 4 solves,
// 30 nodes reused".
func (c Cost) String() string {
	s := fmt.Sprintf("%s: %d line projections, %d solves, %d nodes reused", c.Rung, c.Projections, c.Solves, c.Reused)
	if len(c.Omitted) > 0 {
		s += fmt.Sprintf(", %d steps valued at the period's ends only not computed (%s)", len(c.Omitted), strings.Join(c.Omitted, ", "))
	}
	return s
}

// CostText is the costs on one line each, for run_log.txt.
func CostText(cs []Cost) string {
	var b strings.Builder
	b.WriteString("analysis of change, cost per rung:\n")
	for _, c := range cs {
		b.WriteString("  " + c.String() + "\n")
	}
	return b.String()
}
