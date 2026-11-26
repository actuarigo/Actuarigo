package period

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
)

// A node the run pruned (only cached nodes read it, VB01_13a) is written
// with its key and a note, no values; Verify's re-run with no store computes
// it, and withoutPruned (Verify's filter) takes that as reproduced. A pruned file whose key the
// re-run does not give is still a difference.
func TestPrunedNodeResultsVerify(t *testing.T) {
	build := func(cached bool, lcfKey store.Hash) *rungraph.Report {
		t.Helper()
		g := &rungraph.Graph{}
		solveKey := store.Hash(strings.Repeat("a", 64))
		if cached {
			g.Lookup = func(h store.Hash) (rungraph.Output, bool) { return 1.0, h == solveKey }
		}
		run := func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return 1.0, nil }
		for _, n := range []rungraph.Node{
			{ID: "lcf/wl/scenario=0", Key: lcfKey, Run: run},
			{ID: "ebs/solve", Key: solveKey, Deps: []string{"lcf/wl/scenario=0"}, Run: run},
			{ID: "ebs/total", Deps: []string{"ebs/solve"}, Run: run},
		} {
			if _, err := g.Add(n); err != nil {
				t.Fatal(err)
			}
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	lcfKey := store.Hash(strings.Repeat("b", 64))
	stored := build(true, lcfKey)
	if n, _ := stored.Node("lcf/wl/scenario=0"); n.State != rungraph.Pruned {
		t.Fatalf("the cached solve's LCF dep: %s", n.State)
	}
	period, rerun := filepath.Join(t.TempDir(), "period"), filepath.Join(t.TempDir(), "rerun")
	if err := writeResults(period, stored, "test"); err != nil {
		t.Fatal(err)
	}
	o, err := rungraph.ReadScalars(period, "lcf/wl/scenario=0")
	if err != nil || o.Key != lcfKey || len(o.Notes) != 1 || !strings.HasPrefix(o.Notes[0], prunedNote) {
		t.Fatalf("the pruned node's results: %+v %v", o, err)
	}
	full := build(false, lcfKey)
	if err := writeResults(rerun, full, "test"); err != nil {
		t.Fatal(err)
	}
	differ, _, err := sameFiles(period, rerun)
	if err != nil {
		t.Fatal(err)
	}
	left := withoutPruned(slices.Clone(differ), period, full)
	if len(differ) == 0 || len(left) != 0 {
		t.Errorf("differ %v, left after the pruned nodes %v", differ, left)
	}
	// Another key on the re-run: the pruned file does not reproduce.
	other := build(false, store.Hash(strings.Repeat("c", 64)))
	if p := prunedNodes(period, other); len(p) != 0 {
		t.Errorf("a pruned file taken as reproduced under another key: %v", p)
	}
}

// End to end (QA round 1): a period re-run whose inforce snapshot is no
// longer in the node cache, while the grouping reading it is, prunes the
// snapshot; the period signs and Verify (a re-run with no store, which
// computes the snapshot) reproduces it. Without withoutPruned, Verify
// reports the pruned node's file as differing.
func TestVerifyPeriodWithPrunedNode(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, filter := range []bool{true, false} {
		m, f, _ := chain(t)
		p := newPeriod(t, f, m, "2026-01-31", "")
		first := run(t, p)
		n, ok := first.Report.Node("t/inforce")
		if !ok || n.Key == "" || n.State != rungraph.Done {
			t.Fatalf("the first run's inforce: %+v", n)
		}
		entries := nodeEntries(f.StoreDir, string(n.Key))
		if len(entries) != 1 {
			t.Fatalf("the snapshot's node cache entries: %v", entries)
		}
		if err := os.Remove(entries[0]); err != nil {
			t.Fatalf("the snapshot's node cache entry: %v", err)
		}
		second := run(t, p)
		if n, _ := second.Report.Node("t/inforce"); n.State != rungraph.Pruned {
			t.Fatalf("inforce on the re-run: %s", n.State)
		}
		if n, _ := second.Report.Node("t/cats"); n.State != rungraph.Cached {
			t.Fatalf("cats on the re-run: %s", n.State)
		}
		sign(t, f, "2026-01-31")
		if !filter {
			verifyPruned = func(d []string, _ string, _ *rungraph.Report) []string { return d }
		}
		ver, err := f.Verify(context.Background(), "2026-01-31")
		verifyPruned = withoutPruned
		switch {
		case filter && (err != nil || len(ver.Differ) != 0):
			t.Errorf("verify with the pruned node: %+v %v", ver, err)
		case !filter && (err == nil || len(ver.Differ) == 0 || !strings.Contains(strings.Join(ver.Differ, " "), "t/inforce")):
			t.Errorf("verify ignoring withoutPruned reproduced the period: %+v %v", ver, err)
		}
	}
}
