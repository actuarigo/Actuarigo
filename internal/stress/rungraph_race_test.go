package stress

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
)

// PB item 3: a valuation crashed with "concurrent map iteration and map
// write" in Graph.Nodes. An expander node's Run compiles its units' nodes
// on the node's goroutine, and the compiler reads the graph there
// (Nodes, Aliases), while the executor's goroutine adds another
// expander's nodes to the same graph. Here one node reads the graph in a
// loop while others' expansions are added; under -race the old graph
// fails, and without -race it could crash the program outright.
func TestPB3GraphReadWhileExpanding(t *testing.T) {
	within(t, 10*time.Second, func() {
		var g rungraph.Graph
		const expanders = 8
		reading := make(chan struct{})
		stop := make(chan struct{})
		readerDone := make(chan struct{})
		if _, err := g.Add(rungraph.Node{ID: "reader", Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
			defer close(readerDone)
			close(reading)
			for {
				select {
				case <-stop:
					return "read", nil
				default:
				}
				for _, n := range g.Nodes() {
					_ = n.Key
				}
				_ = g.Aliases()
			}
		}}); err != nil {
			t.Fatal(err)
		}
		for k := 0; k < expanders; k++ {
			k := k
			if _, err := g.Add(rungraph.Node{ID: fmt.Sprintf("expander%d", k), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
				<-reading
				var x rungraph.Expansion
				x.Output = "expanded"
				for u := 0; u < 50; u++ {
					id := fmt.Sprintf("expander%d/unit=%d", k, u)
					x.Nodes = append(x.Nodes, rungraph.Node{ID: id, Key: store.Hash(fmt.Sprintf("key %d", u)), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
						return id, nil
					}})
				}
				return x, nil
			}}); err != nil {
				t.Fatal(err)
			}
		}
		// The last node waits on every expander, then lets the reader stop.
		deps := make([]string, 0, expanders)
		for k := 0; k < expanders; k++ {
			deps = append(deps, fmt.Sprintf("expander%d", k))
		}
		if _, err := g.Add(rungraph.Node{ID: "zz_stop", Deps: deps, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
			close(stop)
			<-readerDone
			return "stopped", nil
		}}); err != nil {
			t.Fatal(err)
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Nodes: expanders + 2, Workers: expanders + 2}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range rep.Nodes {
			if n.State != rungraph.Done {
				t.Errorf("%s: %s %s", n.ID, n.State, n.Error)
			}
		}
		// Units of different expanders share keys: aliases were added too.
		if len(g.Aliases()) == 0 {
			t.Error("no aliases: the expansions should share keys")
		}
	})
}
