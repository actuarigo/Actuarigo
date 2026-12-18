package gui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

func TestOutputAgeUsesTheMatchingRun(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	began, recorded := start.Add(400*time.Millisecond), start.Add(900*time.Millisecond)
	s := &Server{}
	s.prefs.OutputSpeeds = map[string]runSpeed{dir: {Began: &began, InputsWritten: &recorded}}
	if err := os.WriteFile(filepath.Join(dir, runInputsFile), []byte("role,file,size_bytes,modified,sha256\nprogram,actuarigo,,,\nstarted,2026-12-01T10:00:00Z,,,\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := []outFile{
		{Path: runInputsFile, Written: recorded},
		{Path: "aggregate_summary.csv", Written: start.Add(100 * time.Millisecond)},
		{Path: "sensitivity_summary.csv", Written: start.Add(200 * time.Millisecond)},
		{Path: "scenario_2/aggregate_summary.csv", Written: start.Add(500 * time.Millisecond)},
		{Path: "scenario_summary.csv", Written: start.Add(700 * time.Millisecond)},
	}
	s.markEarlierOutputs(dir, files)
	if files[0].Earlier || !files[1].Earlier || !files[2].Earlier || files[3].Earlier || files[4].Earlier {
		t.Errorf("files dated against the app's run: %+v", files)
	}
	// A later CLI run changes the input record, so it cannot inherit the
	// previous app run's fractional-second timestamp. The time still
	// distinguishes older files in earlier seconds and the summaries
	// still distinguish the latest run mode within this second.
	files[0].Written = recorded.Add(time.Second)
	files = append(files, outFile{Path: "old/report.csv", Written: start.Add(-time.Second)})
	s.markEarlierOutputs(dir, files)
	if !files[1].Earlier || files[2].Earlier || files[3].Earlier || !files[5].Earlier {
		t.Errorf("files dated against the CLI's run: %+v", files)
	}
	if err := os.WriteFile(filepath.Join(dir, runner.IncompleteFile), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	incomplete := []outFile{{Path: runInputsFile, Written: recorded}, {Path: "aggregate_summary.csv", Written: start.Add(-time.Hour)}}
	s.markEarlierOutputs(dir, incomplete)
	if incomplete[1].Earlier {
		t.Errorf("files dated against an incomplete run: %+v", incomplete)
	}
}
