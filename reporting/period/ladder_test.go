package period

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// A solve's read-back is in its node's notes (VB01_11b), so a signed
// prior's results carry the binding scenario the next period's opening row
// shows (aoc's bindingNote reads "binding scenario k").
func TestWriteResultsKeepsSolveReadBack(t *testing.T) {
	const readBack = "Solve: on · 7 iterations · binding scenario 4 · coupled lines re-projected 0 times"
	g := &rungraph.Graph{}
	if _, err := g.Add(rungraph.Node{ID: "x/bel_sba/block=b1", Key: store.Hash(strings.Repeat("a", 64)), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return &compile.Result{
			Scalars: []runner.Scalar{{Name: "bel_sba", Level: runner.LevelBlock, Owner: "b1", Value: 1000}},
			Solve:   &runner.SolveOutcome{Scenarios: []int{4}, ReadBack: readBack},
		}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := writeResults(dir, rep, "test"); err != nil {
		t.Fatal(err)
	}
	o, err := rungraph.ReadScalars(dir, "x/bel_sba/block=b1")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(o.Notes, readBack) {
		t.Errorf("notes %q, want the read-back %q", o.Notes, readBack)
	}
}
