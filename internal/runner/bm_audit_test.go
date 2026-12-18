//go:build audit

package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuditScenariosOfOneLineDoNotShareLock(t *testing.T) {
	m := graphModel(t)
	ctx := context.Background()
	x, y := LineRun{Line: "term", Scenario: 1}, LineRun{Line: "term", Scenario: 2}
	v, _, _, err := m.prepare(ctx, x, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ProjectLine(ctx, y); err != nil {
		t.Fatalf("control scenario must project successfully: %v", err)
	}
	// Hold scenario one's lock, then project scenario two using a fresh model so no results are reused.
	m = graphModel(t)
	v, _, _, err = m.prepare(ctx, x, false)
	if err != nil {
		t.Fatal(err)
	}
	unlock := m.lock(x.Line, v)
	done := make(chan error, 1)
	go func() { _, err := m.ProjectLine(ctx, y); done <- err }()
	select {
	case err := <-done:
		unlock()
		if err != nil {
			t.Fatalf("control scenario: %v", err)
		}
	case <-time.After(300 * time.Millisecond):
		unlock()
		if err := <-done; err != nil {
			t.Fatalf("after releasing the lock: %v", err)
		}
		t.Fatal("scenario 2 waits for scenario 1's line lock")
	}
}

func TestAuditRepeatedSolveReusesLoadedHoldings(t *testing.T) {
	dir := earnedModel(t, nil)
	sh, results := projectedLines(t, earnedOptions(dir, filepath.Join(t.TempDir(), "out")))
	block := sh.settings.Structure.Blocks[0]
	block.Strategy = "starter_fixed"
	first, err := solveBlockRunOff(sh, &block, 1, results)
	if err != nil || !first.Settled {
		t.Fatalf("control solve: %v (%s)", err, first.Reason)
	}
	path := filepath.Join(dir, "assets/holdings.csv")
	if err := os.Rename(path, path+".hidden"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(path+".hidden", path) })
	second, err := solveBlockRunOff(sh, &block, 1, results)
	if err != nil && strings.Contains(err.Error(), "holdings.csv") {
		t.Fatalf("same initialized model and block reopened the holdings CSV: %v", err)
	}
	if err != nil || !second.Settled {
		t.Fatalf("unrelated failure: %v, %s", err, second.Reason)
	}
	if first.Scale != second.Scale {
		t.Fatalf("same held inputs changed scale: %v to %v", first.Scale, second.Scale)
	}
}
