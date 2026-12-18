//go:build starter

package gui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// The shipped starter (examples/starter/model/, SM4) opens and runs: the
// app started from the model folder (the package, whose folder is the
// model) offers it on the start screen as the starter, its row opens it, Home reads it
// with no error, and each of its projections passes the app's Check and
// runs, every in-force record read and none rejected. Full size, so about
// half a minute on two CPUs: behind the build tag `starter`, run once by
// tools/pre_merge.sh (go test -tags starter -run TestStarterExamplesRun
// ./internal/gui). The valuations are not run here (minutes at full size;
// tools/starter/run_review.sh times them). It reads examples/, which a user
// is meant to edit, and compares no numbers. It runs on a copy, the model
// at its shipped depth with the repo's tables beside it, because opening a
// model writes the app's result store into it (config/store/), which must
// not be left in examples/ (TestTB4EveryOtherYAMLLoads walks that folder).
func TestStarterExamplesRun(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "examples", "starter", "model")
	for src, dst := range map[string]string{"../../examples/starter/model": folder, "../../tables": filepath.Join(dir, "tables")} {
		if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
			t.Fatal(err)
		}
	}
	cfg := t.TempDir()
	s, err := New(filepath.Join(folder, "config", "run.yaml"), Options{ConfigDir: cfg, HomeDir: cfg})
	if err != nil {
		t.Fatal(err)
	}
	// The app opens on the start screen (CL3), its Start list offering the
	// starter; opening it is the row's click (POST /api/models/open).
	s.OpenAtStart("", "", []string{folder})
	model := filepath.Join(folder, "config", "projection.yaml")
	if st := s.startScreen(); len(st.Start) != 3 || !st.Start[2].Starter || st.Start[2].Projection != model || st.Start[2].Label != "Open the starter" {
		t.Fatalf("the start screen's Start list: %+v", st.Start)
	}
	if r := s.call("POST", "/api/models/open", map[string]any{"path": model}); r.Code != 200 {
		t.Fatalf("opening the starter: %d %s", r.Code, r.Body)
	}
	if got := s.openModelPath(); got != model {
		t.Fatalf("opened %q, not the starter's %s", got, model)
	}
	home := s.home()
	if home.NoModel || home.Model != "model" || home.Error != "" {
		t.Fatalf("Home: model %q, no model %v, error %q", home.Model, home.NoModel, home.Error)
	}
	for _, v := range home.Valuations {
		if v.Error != "" || v.FileError {
			t.Errorf("valuation %s: %q (a file it names cannot be read: %v)", v.Name, v.Error, v.FileError)
		}
	}
	rows := s.projections().Projections
	if len(rows) == 0 {
		t.Fatal("the starter has no projection to run")
	}
	if !rows[0].Current {
		t.Errorf("the starter opened on no projection of its own (current run file %s)", s.prefs.RunFile)
	}
	products := map[string]int{}
	for _, hp := range home.Projections {
		products[hp.RunFile] = len(hp.Products)
	}
	for _, p := range rows {
		t.Run(p.Name, func(t *testing.T) {
			rf, err := runner.LoadRunFile(p.RunFile)
			if err != nil {
				t.Fatal(err)
			}
			if err := missingInforce(p.RunFile, rf); err != nil {
				t.Fatalf("Check: %v", err)
			}
			o := rf.Options(p.RunFile)
			if err := runner.Check(o); err != nil {
				t.Fatalf("Check: %v", err)
			}
			var log strings.Builder
			o.Out, o.Log = t.TempDir(), &log
			if err := runner.Run(context.Background(), o); err != nil {
				t.Fatalf("%v\n%s", err, log.String())
			}
			reports, _ := filepath.Glob(filepath.Join(o.Out, "*", "load_report.csv"))
			if n := products[p.RunFile]; len(reports) != n || n == 0 {
				t.Errorf("%d lines' load reports for the %d products Home lists", len(reports), n)
			}
			for _, r := range reports {
				raw, _ := os.ReadFile(r)
				line := filepath.Base(filepath.Dir(r))
				if !strings.Contains(string(raw), "records,rejected,0\n") {
					t.Errorf("%s rejected records:\n%s", line, raw)
				}
				if b, err := os.ReadFile(filepath.Join(o.Out, line, "rejected_records.csv")); err == nil && len(b) > 0 {
					t.Errorf("%s: rejected_records.csv is not empty", line)
				}
			}
		})
	}
}
