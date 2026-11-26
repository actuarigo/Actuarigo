package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

type reportingLiveLadder struct {
	started [2]chan struct{}
	release [2]chan struct{}
}

// The two controlled tail nodes start only after the real valuation has
// finished. GETs can then be checked while the actual period graph is still
// running, without an unrelated projection racing the observation counter.
func (l *reportingLiveLadder) Ladder(base *period.LadderBase) (*period.LadderPlan, error) {
	deps := []string{}
	for _, node := range base.Graph.Nodes() {
		deps = append(deps, node.ID)
	}
	for i, id := range []string{"ebs/live_first", "ebs/live_second"} {
		_, err := base.Graph.Add(rungraph.Node{ID: id, Deps: deps, Run: func(ctx context.Context, _ rungraph.Inputs) (rungraph.Output, error) {
			close(l.started[i])
			select {
			case <-l.release[i]:
				return &compile.Result{}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}})
		if err != nil {
			return nil, err
		}
		deps = []string{id}
	}
	return &period.LadderPlan{}, nil
}

func TestReportingGraphStreamsActualNodeStates(t *testing.T) {
	s, model := reportingServer(t)
	// Observe actual executor states using the generic signable PV control;
	// actual nonpositive EBS requirements are covered independently.
	reportingGenericPVControl(t, s)
	market := filepath.Join(filepath.Dir(model), "reporting/market.yaml")
	newTestPeriod(t, s, "2026-01-31", "none", map[string][]string{"market": {market}})
	_, setup, err := s.reportingFolder("", nil)
	if err != nil {
		t.Fatal(err)
	}
	live := &reportingLiveLadder{}
	var releaseOnce [2]sync.Once
	for i := range live.started {
		live.started[i], live.release[i] = make(chan struct{}), make(chan struct{})
	}
	options := session.Options(s.version, &s.run, nil)
	options.Ladder = live
	options.Progress = func(event rungraph.ProgressEvent) {
		s.run.mu.Lock()
		defer s.run.mu.Unlock()
		if s.run.reportingProgress == nil {
			s.run.reportingProgress = map[string]rungraph.ProgressEvent{}
		}
		s.run.reportingProgress[event.ID] = event
	}
	folder, err := period.Open(setup, model, options)
	if err != nil {
		t.Fatal(err)
	}
	p, err := folder.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if !s.run.claim(cancel, nil) {
		t.Fatal("claim reporting job")
	}
	s.run.mu.Lock()
	s.run.kind, s.run.name, s.run.out = "period", "Period "+p.Date, p.Dir
	s.run.log.Reset()
	s.run.mu.Unlock()
	finished := make(chan struct{})
	var runErr error
	go func() {
		s.reportingJobInBackground(ctx, cancel, func(ctx context.Context) error {
			result, err := p.Run(ctx)
			if err == nil && (len(result.Open) != 0 || len(result.Failed) != 0) {
				err = fmt.Errorf("unexpected requirements: %v; failures: %v", result.Open, result.Failed)
			}
			runErr = err
			return err
		})
		close(finished)
	}()
	t.Cleanup(func() {
		cancel()
		for i := range live.release {
			releaseOnce[i].Do(func() { close(live.release[i]) })
		}
		select {
		case <-finished:
		case <-time.After(10 * time.Second):
			t.Error("reporting graph did not stop")
		}
	})
	waitStarted := func(i int) {
		t.Helper()
		select {
		case <-live.started[i]:
		case <-finished:
			t.Fatalf("job finished before controlled node %d: %v", i, runErr)
		case <-time.After(20 * time.Second):
			t.Fatalf("controlled node %d did not start", i)
		}
	}
	read := func(first, second string) string {
		t.Helper()
		if !s.run.isRunning() {
			t.Fatal("whole period must still be running")
		}
		before := runner.EngineRuns()
		graph := reportingOK(t, s, "GET", "/api/reporting/periods/2026-01-31/graph", nil)
		if delta := runner.EngineRuns() - before; delta != 0 {
			t.Fatalf("live graph GET projected %d lines", delta)
		}
		states := map[string]string{}
		for _, value := range graph["nodes"].([]any) {
			node := value.(map[string]any)
			states[node["id"].(string)] = node["state"].(string)
		}
		if states["ebs/live_first"] != first || states["ebs/live_second"] != second {
			t.Fatalf("live states first=%q second=%q; want %q/%q", states["ebs/live_first"], states["ebs/live_second"], first, second)
		}
		return graph["progress_text"].(string)
	}
	waitStarted(0)
	before := read("running", "waiting")
	releaseOnce[0].Do(func() { close(live.release[0]) })
	waitStarted(1)
	after := read("done", "running")
	if before == after {
		t.Fatal("completed-node count did not advance before the whole job finished")
	}
	releaseOnce[1].Do(func() { close(live.release[1]) })
	select {
	case <-finished:
	case <-time.After(20 * time.Second):
		t.Fatal("period did not finish")
	}
	if runErr != nil {
		t.Fatal(runErr)
	}
	stored, err := os.ReadFile(filepath.Join(p.Dir, period.RunLogFile))
	if err != nil || !strings.Contains(string(stored), "live_first") || strings.Contains(string(stored), "start ebs/live_first") {
		t.Fatalf("stored run log must remain the final report tree, not streamed events: %v\n%s", err, stored)
	}
}
