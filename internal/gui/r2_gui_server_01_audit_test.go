package gui

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// gui-server-01: an input edited while its run is going is recorded in
// run_inputs.csv as it is at the end of the run (size, time and SHA-256 of
// the new contents), so Home calls the run up to date although its numbers
// gui-server-01: an input edited while its run is going is recorded in
// run_inputs.csv as it is at the end of the run (size, time and SHA-256 of
// the new contents), so Home calls the run up to date although its numbers
// were computed from the old contents.
type r2AuditRunLog func([]byte) (int, error)

var _ io.Writer = r2AuditRunLog(nil)

func (f r2AuditRunLog) Write(p []byte) (int, error) { return f(p) }

func TestAuditFreshnessEditDuringRun(t *testing.T) {
	s, runFile, out := runServer(t)
	basis := filepath.Join(filepath.Dir(runFile), "basis.yaml")
	var edited bool
	var editErr error
	prev := runProjection
	runProjection = func(ctx context.Context, opt runner.Options) error {
		log := opt.Log
		opt.Log = r2AuditRunLog(func(p []byte) (int, error) {
			// The summary log follows projection and precedes run_inputs.csv.
			if !edited && strings.Contains(string(p), " lines, ") && strings.Contains(string(p), " policies") {
				edited = true
				var raw []byte
				raw, editErr = os.ReadFile(basis)
				if editErr == nil {
					editErr = os.WriteFile(basis, bytes.Replace(raw, []byte("[0.0]"), []byte("[0.5]"), 1), 0o644)
				}
			}
			return log.Write(p)
		})
		return prev(ctx, opt)
	}
	defer func() { runProjection = prev }()
	if rec := s.call("POST", "/api/run", map[string]any{"path": runFile}); rec.Code != http.StatusOK {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if st := waitRun(t, s); st.Error != "" {
		t.Fatal(st.Error)
	}
	if editErr != nil {
		t.Fatal(editErr)
	}
	if !edited {
		t.Fatal("the hook did not edit the basis during the run")
	}
	first, err := os.ReadFile(filepath.Join(out, "aggregate_summary.csv"))
	if err != nil {
		t.Fatal(err)
	}
	last, ok := readRunFolder(out)
	if !ok {
		t.Fatal("no run folder")
	}
	got := s.freshnessOf(disk, &last, filepath.Dir(runFile), s.version)
	// The same inputs run again give other numbers: the first run read the old basis.
	if rec := s.call("POST", "/api/run", map[string]any{"path": runFile}); rec.Code != http.StatusOK {
		t.Fatalf("rerun: %d %s", rec.Code, rec.Body)
	}
	if st := waitRun(t, s); st.Error != "" {
		t.Fatal(st.Error)
	}
	second, _ := os.ReadFile(filepath.Join(out, "aggregate_summary.csv"))
	t.Logf("first run's aggregate_summary equals the rerun on the saved inputs: %v", bytes.Equal(first, second))
	if got.State != freshOutOfDate {
		t.Errorf("basis.yaml edited during the run: freshness %q (want %q); results moved on rerun: %v", got.State, freshOutOfDate, !bytes.Equal(first, second))
	}
}
