package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// Renaming a projection keeps its original settings when another run reads them.
func TestAuditRenameDeletesSharedOwnProjection(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("HOME", cfg)
	td, _ := filepath.Abs("../../testdata")
	mdir := t.TempDir()
	pdir := filepath.Join(mdir, "projections")
	os.MkdirAll(pdir, 0o755)
	files := map[string]string{
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n  - name: preneed\n    product: preneed\n" +
			"    inforce: " + filepath.Join(td, "modelpoints.csv") + "\n    inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_standard.yaml") + "\n    assumptions: " + filepath.Join(td, "liability_assumptions.yaml") + "\n",
		"projections/A.yaml":            "projection: A.projection.yaml\nout: ../output/A\n",
		"projections/B.yaml":            "projection: A.projection.yaml\nout: ../output/B\n",
		"projections/A.projection.yaml": "extends: ../projection.yaml\nhorizon_years: 10\n",
	}
	for rel, text := range files {
		if err := os.WriteFile(filepath.Join(mdir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := New(filepath.Join(pdir, "A.yaml"), Options{ConfigDir: cfg, HomeDir: cfg})
	if err != nil {
		t.Fatal(err)
	}
	s.prefs.RunFile = filepath.Join(pdir, "A.yaml")
	before := s.projections()
	if len(before.Projections) != 2 {
		t.Fatalf("want 2 projections, got %+v", before.Projections)
	}
	rec := s.call("POST", "/api/projections", map[string]any{"action": "rename", "run_file": filepath.Join(pdir, "A.yaml"), "name": "C"})
	if rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	for _, rel := range []string{"projections/A.projection.yaml", "projections/C.projection.yaml", "projections/B.yaml"} {
		want := files[rel]
		if rel == "projections/C.projection.yaml" {
			want = files["projections/A.projection.yaml"]
		}
		if got, err := os.ReadFile(filepath.Join(mdir, rel)); err != nil || string(got) != want {
			t.Errorf("after rename A to C, %s = %q, %v, want %q", rel, got, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(pdir, "A.yaml")); !os.IsNotExist(err) {
		t.Errorf("old run file still exists: %v", err)
	}
}
