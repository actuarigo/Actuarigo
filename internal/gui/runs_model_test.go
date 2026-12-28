package gui

import (
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Two models use identically named projections, one preferences file and
// neighboring output folders. Only one model has a second projection and
// a remembered output that is no longer configured.
func TestRunsFollowModel(t *testing.T) {
	root := t.TempDir()
	path := func(rel string) string { return filepath.Join(root, rel) }
	for _, name := range []string{"a", "b"} {
		writeTestFile(t, path(name+"/projection.yaml"), "lines_of_business: []\n")
		writeTestFile(t, path(name+"/run.yaml"), "projection: projection.yaml\nout: ../out/"+name+"\n")
	}
	writeTestFile(t, path("a/projections/stress.yaml"), "projection: ../projection.yaml\nout: ../../stress\n")
	s := &Server{configDir: path("prefs")}
	a, b := path("a/run.yaml"), path("b/run.yaml")
	s.prefs.RunFile = a
	s.rememberOutput(path("old"), a)
	s.rememberOutput(path("out/a"), a)
	s.prefs.RunFile = b
	s.rememberOutput(path("out/b"), b)
	s.rememberOutput(path("unattributed"), "")
	at := time.Unix(1700000000, 0)
	dirs := []string{"old", "stress", "out/a", "out/b", "out/neighbor", "unattributed"}
	for i, d := range dirs {
		f := path(d + "/aggregate_summary.csv")
		writeTestFile(t, f, d)
		ts := at.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(f, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want ...string) {
		t.Helper()
		res, err := s.runs(httptest.NewRequest("GET", "/api/runs", nil))
		if err != nil {
			t.Fatal(err)
		}
		got := res.(map[string]any)
		var listed []string
		for _, rf := range got["runs"].([]runFolder) {
			listed = append(listed, rf.Dir)
			opened, err := s.outputs(httptest.NewRequest("GET", "/api/outputs?dir="+url.QueryEscape(rf.Dir), nil))
			if err != nil {
				t.Fatal(err)
			}
			files := opened.(map[string]any)["files"].([]outFile)
			if opened.(map[string]any)["dir"] != rf.Dir || len(files) != 1 || files[0].Path != "aggregate_summary.csv" {
				t.Fatalf("opening %s: %v", rf.Dir, opened)
			}
		}
		if !slices.Equal(listed, want) || got["latest"] != want[0] {
			t.Fatalf("got %v, latest %v; want %v, latest %s", listed, got["latest"], want, want[0])
		}
	}
	check(path("out/b"))
	s.prefs.RunFile = a
	s.savePrefs()
	check(path("out/a"), path("stress"), path("old"))
	s = &Server{configDir: path("prefs")}
	s.prefs = s.loadPrefs()
	check(path("out/a"), path("stress"), path("old"))
	s.prefs.RunFile = b
	check(path("out/b"))
	for _, d := range dirs {
		if raw, err := os.ReadFile(path(d + "/aggregate_summary.csv")); err != nil || string(raw) != d {
			t.Errorf("output %s changed: %q, %v", d, raw, err)
		}
	}
}
