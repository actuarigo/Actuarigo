package rungraph

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/store"
)

// estimateGraph: 3 lines to project (2 coupled) and 4 solves, 9 scenarios.
func estimateGraph(t *testing.T) (*Graph, func(string) NodeInfo) {
	g, _ := newGraph()
	info := map[string]NodeInfo{}
	add := func(id, key string, in NodeInfo, deps ...string) {
		mustAdd(t, g, Node{ID: id, Key: store.Hash(key), Deps: deps, Bytes: 100, Run: value(id)})
		info[id] = in
	}
	for i, line := range []string{"a", "b", "c"} {
		add("lcf/"+line, "k"+line, NodeInfo{Kind: "lcf", Line: line, Records: 100, Scenarios: 9, Projects: true, Coupled: i < 2})
	}
	for _, b := range []string{"1", "2", "3", "4"} {
		add("ebs/base/block="+b, "s"+b, NodeInfo{Kind: "solve", Line: "assets", Records: 50 * 8, Scenarios: 9, SolveTarget: true}, "lcf/a", "lcf/b", "lcf/c")
	}
	return g, func(id string) NodeInfo { return info[id] }
}

func TestEstimateCounts(t *testing.T) {
	g, info := estimateGraph(t)
	e := g.Estimate(EstimateHints{Info: info, Blocks: 4, Stresses: 6})
	if e.LCFProjections != 3 || e.LCFReused != 0 || e.Solves != 4 || e.SolveProjections != 4*9*8 {
		t.Fatalf("counts: %+v", e)
	}
	if strings.Join(e.CoupledLines, ",") != "a,b" || e.Iterations != 8 || e.Bytes != 700 {
		t.Fatalf("coupled/iterations/bytes: %+v", e)
	}
	want := "4 blocks × (1 + 6 stresses) solves × 9 scenarios × ~8 iterations ≈ 288 asset projections; 3 lines to project (2 coupled), 0 reused; no timing yet."
	if got := e.Sentence(); got != want {
		t.Fatalf("sentence\n got %q\nwant %q", got, want)
	}
	// Warm store: the three line keys are stored.
	warm := map[store.Hash]bool{"ka": true, "kb": true, "kc": true}
	e = g.Estimate(EstimateHints{Info: info, Has: func(k store.Hash) bool { return warm[k] }})
	if e.LCFProjections != 0 || e.LCFReused != 3 || e.Solves != 4 {
		t.Fatalf("warm: %+v", e)
	}
	if !strings.Contains(e.Sentence(), "0 lines to project (2 coupled), 3 reused") {
		t.Fatal(e.Sentence())
	}
}

func TestEstimateUsesLookupWhenNoHas(t *testing.T) {
	g, info := estimateGraph(t)
	g.Lookup = func(k store.Hash) (Output, bool) { return nil, k == "ka" }
	if e := g.Estimate(EstimateHints{Info: info}); e.LCFReused != 1 {
		t.Fatalf("%+v", e)
	}
}

func TestTimingsRoundTripAndSeconds(t *testing.T) {
	dir := t.TempDir()
	if tm, err := ReadTimings(dir); err != nil || len(tm.Rows) != 0 {
		t.Fatal(tm, err)
	}
	g, info := estimateGraph(t)
	// A run in which each lcf node took 9 s (100 records × 9 scenarios).
	c := &tickClock{}
	g.clock = func() time.Time { return time.Unix(0, 0).Add(time.Duration(c.n.Add(1)) * 9 * time.Second / 2) }
	rep, err := g.Execute(context.Background(), Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := UpdateTimings(dir, rep, info); err != nil {
		t.Fatal(err)
	}
	tm, err := ReadTimings(dir)
	if err != nil || len(tm.Rows) != 4 {
		t.Fatalf("%+v %v", tm, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != TimingsFile {
		t.Fatalf("left over files: %v", entries)
	}
	e := g.Estimate(EstimateHints{Info: info, Timings: tm})
	if !e.HasTiming || e.Seconds.Low <= 0 || e.Seconds.Low > e.Seconds.High {
		t.Fatalf("%+v", e)
	}
	// The same graph at the same size costs what the run measured.
	var total float64
	for _, r := range tm.Rows {
		total += r.Seconds
	}
	if d := e.Seconds.High - total; d > 1e-9 || d < -1e-9 {
		t.Fatalf("estimate %v vs measured %v", e.Seconds, total)
	}
	if !strings.Contains(e.Sentence(), "about ") {
		t.Fatal(e.Sentence())
	}
	// Only the last keepRuns runs of a (line, kind) stay.
	for i := 0; i < 8; i++ {
		tm.Add([]Timing{{Line: "a", Kind: "lcf", Records: 1, Scenarios: 1, Seconds: float64(i)}})
	}
	n := 0
	for _, r := range tm.Rows {
		if r.Line == "a" && r.Kind == "lcf" {
			n++
		}
	}
	if n != keepRuns {
		t.Fatalf("kept %d rows", n)
	}
	if err := tm.Write(dir); err != nil {
		t.Fatal(err)
	}
}

func TestTimingsMalformed(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, TimingsFile), []byte("line,kind,records,scenarios,seconds\na,lcf,x,1,2\n"), 0o644)
	if _, err := ReadTimings(dir); err == nil {
		t.Fatal("want an error")
	}
}

func TestTreeAndText(t *testing.T) {
	g, _ := newGraph()
	c := &tickClock{}
	g.clock = func() time.Time { return time.Unix(0, 0).Add(time.Duration(c.n.Add(1)) * time.Second) }
	mustAdd(t, g, Node{ID: "ebs/base/block=deal7/scenario=1", Run: value(1)})
	mustAdd(t, g, Node{ID: "ebs/base/block=deal7/scenario=2", Run: func(context.Context, Inputs) (Output, error) { return nil, errors.New("boom") }})
	mustAdd(t, g, Node{ID: "ebs/base/total", Deps: []string{"ebs/base/block=deal7/scenario=2"}, Run: value(3)})
	mustAdd(t, g, Node{ID: "ebs/up/total", Key: "k", Run: value(4)})
	g.Lookup = func(k store.Hash) (Output, bool) { return 0, k == "k" }
	rep, err := g.Execute(context.Background(), Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tree := rep.Tree()
	if len(tree) != 1 || tree[0].Name != "ebs" || len(tree[0].Children) != 2 {
		t.Fatalf("%+v", tree)
	}
	if c := tree[0].Counts; c[Done] != 1 || c[Failed] != 1 || c[Skipped] != 1 || c[Cached] != 1 {
		t.Fatalf("counts %v", c)
	}
	var buf bytes.Buffer
	if err := rep.Text(&buf); err != nil {
		t.Fatal(err)
	}
	want := `ebs 1 done, 1 cached, 1 failed, 1 skipped        2s
  base 1 done, 1 failed, 1 skipped               2s
    deal7 1 done, 1 failed                       2s
      scenario 1 done                            1s
      scenario 2 failed                          1s
    total skipped                                0s
  up 1 cached                                    0s
    total cached                                 0s
`
	if buf.String() != want {
		t.Fatalf("text\n%s\nwant\n%s", buf.String(), want)
	}
}
