package stress

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
)

// ACT-382: a node whose dependencies all came from the cache was put in the
// ready list twice and ran twice at the same time, and a cached node behind
// cached dependencies ran again. Each Run here writes its own counter with
// no lock: under -race two runs at once fail, and the counts say how often
// each node ran either way.
func TestACT382NodeRunsOnceOverCache(t *testing.T) {
	within(t, 10*time.Second, func() {
		const chains = 200
		var g rungraph.Graph
		g.Lookup = func(k store.Hash) (rungraph.Output, bool) { return "stored", k != "" }
		ran := make([]int, 2*chains)
		run := func(i int) func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
			return func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
				ran[i]++
				return "ran", nil
			}
		}
		for k := range chains {
			dep, cached := fmt.Sprintf("a%d", k), fmt.Sprintf("b%d", k)
			for _, n := range []rungraph.Node{
				{ID: dep, Key: store.Hash(dep), Run: run(2 * k)},
				{ID: cached, Key: store.Hash(cached), Deps: []string{dep}, Run: run(2 * k)},
				{ID: fmt.Sprintf("c%d", k), Deps: []string{dep}, Run: run(2*k + 1)},
			} {
				if _, err := g.Add(n); err != nil {
					t.Error(err)
					return
				}
			}
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 8}, nil)
		if err != nil {
			t.Error(err)
			return
		}
		for k := range chains {
			if ran[2*k] != 0 || ran[2*k+1] != 1 {
				t.Errorf("chain %d: the cached nodes ran %d times and their reader %d, want 0 and 1", k, ran[2*k], ran[2*k+1])
				return
			}
			if out, _ := rep.Output(fmt.Sprintf("b%d", k)); out != "stored" {
				t.Errorf("chain %d: the cached node's output is %v, want the stored one", k, out)
				return
			}
		}
	})
}
