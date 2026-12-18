//go:build audit

package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

func TestAuditModelCopyDoesNotResurrectRemovedRun(t *testing.T) {
	s, root, _ := makeServer(t, nil)
	post := func(path string, body map[string]any) {
		t.Helper()
		r := s.call("POST", path, body)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, r.Code, r.Body)
		}
	}
	post("/api/models/new", map[string]any{"name": "Fresh", "where": root})
	original := filepath.Join(root, "Fresh")
	post("/api/models/open", map[string]any{"path": original})
	create := map[string]any{"action": "create", "name": "QuarterEnd"}
	post("/api/projections", create)
	row := rowOf(t, getProjectionsOf(t, s), "QuarterEnd")
	post("/api/run", map[string]any{"path": row.RunFile})
	deadline := time.Now().Add(15 * time.Second)
	running, _ := s.Pending()
	for running && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		running, _ = s.Pending()
	}
	if running {
		t.Fatal("projection did not finish")
	}
	if _, err := os.Stat(filepath.Join(row.Out, runner.ManifestFile)); err != nil {
		t.Fatal(err)
	}
	post("/api/projections", map[string]any{"action": "remove", "run_file": row.RunFile})
	if rows := getProjectionsOf(t, s).Projections; len(rows) != 0 {
		t.Fatalf("removed projection still listed: %+v", rows)
	}
	post("/api/models/copy", map[string]any{"name": "Copy", "where": root})
	copied := filepath.Join(root, "Copy")
	post("/api/models/open", map[string]any{"path": copied})
	post("/api/projections", create)
	recreated := rowOf(t, getProjectionsOf(t, s), "QuarterEnd")
	// CL_walk step 15 says that Save model as copies no run history.
	// The user never ran this projection in Copy, so it must have no last run.
	if recreated.LastRun != nil {
		t.Fatalf("new projection in copied model already has a last run at %s, but it was never run in the copy", recreated.Out)
	}
}
