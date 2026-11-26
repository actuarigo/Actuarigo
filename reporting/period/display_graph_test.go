package period

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
)

type inspectionLadder struct{ calls int }

func (l *inspectionLadder) Ladder(*LadderBase) (*LadderPlan, error) {
	l.calls++
	return &LadderPlan{}, nil
}

func TestInspectForDisplayNeverBuildsLadder(t *testing.T) {
	model, setup := fixture(t, testPlan)
	f := open(t, setup, model)
	spy := &inspectionLadder{}
	f.o.Ladder = spy
	p, err := f.New(model, "2026-01-31", "none")
	if err != nil {
		t.Fatal(err)
	}
	before, err := Hash(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	runs := runner.EngineRuns()
	for i := 0; i < 3; i++ {
		view, err := p.InspectForDisplay()
		if err != nil || len(view.Nodes) == 0 {
			t.Fatalf("display: %v %+v", err, view)
		}
		if _, err := p.PreviewRequirementEntries(); err != nil {
			t.Fatal(err)
		}
	}
	if spy.calls != 0 || runner.EngineRuns() != runs {
		t.Fatalf("display built ladder/projected: calls%d runs%d", spy.calls, runner.EngineRuns()-runs)
	}
	after, err := Hash(p.Dir)
	if err != nil || before != after {
		t.Fatalf("display changed immutable period: %s %s %v", before, after, err)
	}
	if _, err := p.Inspect(); err != nil {
		t.Fatal(err)
	}
	if spy.calls != 1 {
		t.Fatal("CLI Inspect ladder semantics changed")
	}
}

func TestDisplayGraphColdWarmSignVerify(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	defer runner.StoreAnyBuild(was)
	model, setup := fixture(t, testPlan)
	f := open(t, setup, model)
	p, err := f.New(model, "2026-01-31", "none")
	if err != nil {
		t.Fatal(err)
	}
	path := func() string { return filepath.Join(p.Dir, ResultsFolder, DisplayGraphFile) }
	if _, err := os.Stat(path()); !os.IsNotExist(err) {
		t.Fatalf("draft invented execution evidence: %v", err)
	}
	cold, err := p.Run(context.Background())
	if err != nil || len(cold.Open) != 0 || len(cold.Failed) != 0 {
		t.Fatalf("cold: %v %+v", err, cold)
	}
	before, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	graph, err := DecodeDisplayGraph(before)
	if err != nil || !graph.Complete || len(graph.Nodes) == 0 {
		t.Fatalf("graph: %v %+v", err, graph)
	}
	inputs, err := p.Inputs()
	if err != nil || graph.Snapshot != DisplaySnapshotKey(inputs) {
		t.Fatalf("snapshot identity: %v", err)
	}
	runs := runner.EngineRuns()
	warm, err := p.Run(context.Background())
	if err != nil || len(warm.Open) != 0 || len(warm.Failed) != 0 {
		t.Fatalf("warm: %v %+v", err, warm)
	}
	after, err := os.ReadFile(path())
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("graph differs cold/warm: %v\n%s\n%s", err, before, after)
	}
	if runner.EngineRuns() != runs {
		t.Fatalf("graph evidence caused reprojection: %d", runner.EngineRuns()-runs)
	}
	if err := p.Sign("synthetic graph tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Verify(context.Background(), p.Date); err != nil {
		t.Fatal(err)
	}
	signed, err := f.Get(p.Date)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(signed.Dir, ResultsFolder, DisplayGraphFile), append(before, []byte("# tampered graph\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Verify(context.Background(), p.Date); err == nil {
		t.Fatal("graph artifact omitted from signing/verification")
	}
}

func TestDisplayGraphDoesNotClaimScalarAvailability(t *testing.T) {
	model, setup := fixture(t, testPlan)
	f := open(t, setup, model)
	p, err := f.New(model, "2026-01-31", "none")
	if err != nil {
		t.Fatal(err)
	}
	result, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	inputs, _ := p.Inputs()
	// Runtime done/cache/pruned differences are normalized structurally. The
	// persisted graph never promises that a particular scalar was written.
	raw, _ := os.ReadFile(filepath.Join(p.Dir, ResultsFolder, DisplayGraphFile))
	graph, err := DecodeDisplayGraph(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range graph.Nodes {
		if node.State != "finished" {
			t.Fatalf("unexpected completed state %+v", node)
		}
	}
	if graph.Snapshot != DisplaySnapshotKey(inputs) || len(graph.Nodes) != len(result.Report.Nodes) {
		t.Fatal("lost executed graph")
	}
	for _, state := range []rungraph.State{rungraph.Cached, rungraph.Pruned} {
		for i := range result.Report.Nodes {
			result.Report.Nodes[i].State = state
		}
		meta := makeDisplayGraph(&rungraph.Graph{}, result.Report, inputs, nil, nil)
		for _, node := range meta.Nodes {
			if node.State != "finished" {
				t.Fatal("cache-specific state leaked into signed structural evidence")
			}
		}
	}
	if strings.Contains(string(raw), "seconds:") || strings.Contains(string(raw), "start:") {
		t.Fatal("volatile timings entered signed graph")
	}
}
