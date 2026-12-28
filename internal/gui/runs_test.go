package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// /api/runs lists the model's configured and remembered run folders,
// newest first, with their lines, scenario numbers and
// sensitivity names; a folder without a summary is no run, and a remembered
// folder that is gone is dropped from the preferences.
func TestRuns(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("HOME", root)
	write := func(rel string, at time.Time) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x\n"), 0o644)
		os.Chtimes(p, at, at)
	}
	now := time.Now().Truncate(time.Second)
	write("outs/a/aggregate_summary.csv", now.Add(-3*time.Hour))
	write("outs/a/preneed/aggregate_summary.csv", now)
	write("outs/a/term/aggregate_summary.csv", now)
	write("outs/a/assets/s_main/asset_cashflows.csv", now) // the portfolios' files: not a product
	write("outs/b/scenario_summary.csv", now.Add(-time.Hour))
	write("outs/b/scenario_10/aggregate_summary.csv", now)
	write("outs/b/scenario_2/preneed/aggregate_summary.csv", now)
	write("outs/b/preneed/aggregate_summary.csv", now)
	write("elsewhere/c/aggregate_summary.csv", now.Add(-2*time.Hour))
	write("elsewhere/c/sensitivity_summary.csv", now.Add(-30*time.Minute))
	write("elsewhere/c/sensitivities/mort_up/aggregate_summary.csv", now)
	write("outs/notes/readme.txt", now)
	write("model/run.yaml", now)
	os.WriteFile(filepath.Join(root, "model/run.yaml"), []byte("projection: projection.yaml\nout: ../outs/a\n"), 0o644)

	gone := filepath.Join(root, "gone")
	c := filepath.Join(root, "elsewhere/c")
	run := filepath.Join(root, "model/run.yaml")
	writeTestFile(t, filepath.Join(root, "model/projection.yaml"), "lines_of_business: []\n")
	writeTestFile(t, filepath.Join(root, "model/second.yaml"), "projection: projection.yaml\nout: ../outs/b\n")
	s := &Server{prefs: prefs{RunFile: run, Outputs: []string{gone, c}, OutputRuns: map[string]string{c: run}}}
	rec := httptest.NewRecorder()
	handle(s.runs)(rec, httptest.NewRequest("GET", "/api/runs", nil))
	var got struct {
		Latest string      `json:"latest"`
		Runs   []runFolder `json:"runs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	a, b := filepath.Join(root, "outs/a"), filepath.Join(root, "outs/b")
	if got.Latest != a {
		t.Errorf("latest %q, want %q", got.Latest, a)
	}
	var dirs []string
	for _, r := range got.Runs {
		dirs = append(dirs, r.Dir)
	}
	if want := []string{c, b, a}; !reflect.DeepEqual(dirs, want) {
		t.Fatalf("runs %v, want %v", dirs, want)
	}
	if r := got.Runs[1]; !reflect.DeepEqual(r.Lines, []string{"preneed"}) || !reflect.DeepEqual(r.Scenarios, []int{2, 10}) || r.ScenarioCount != 2 || len(r.Sensitivities) != 0 {
		t.Errorf("b: %+v", r)
	}
	if r := got.Runs[0]; !reflect.DeepEqual(r.Sensitivities, []string{"mort_up"}) || len(r.Lines) != 0 || !r.Written.Equal(now.Add(-30*time.Minute)) {
		t.Errorf("c: %+v", r)
	}
	if r := got.Runs[2]; !reflect.DeepEqual(r.Lines, []string{"preneed", "term"}) || len(r.Scenarios) != 0 || r.ScenarioCount != 1 || !r.Written.Equal(now.Add(-3*time.Hour)) {
		t.Errorf("a: %+v", r)
	}
	if !reflect.DeepEqual(s.prefs.Outputs, []string{c}) {
		t.Errorf("remembered %v, want the gone folder dropped", s.prefs.Outputs)
	}
}

// A run's output folder goes first in the remembered list, once, and the
// list keeps at most maxOutputs.
func TestRememberOutput(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("HOME", root)
	s := &Server{}
	for i := 0; i < maxOutputs+5; i++ {
		s.rememberOutput(filepath.Join(root, "out", string(rune('a'+i%26)), time.Duration(i).String()), "")
	}
	s.rememberOutput(s.prefs.Outputs[3], "")
	if len(s.prefs.Outputs) != maxOutputs {
		t.Errorf("%d remembered, want %d", len(s.prefs.Outputs), maxOutputs)
	}
	first := s.prefs.Outputs[0]
	for _, d := range s.prefs.Outputs[1:] {
		if d == first {
			t.Errorf("%s twice", d)
		}
	}
	if loaded := s.loadPrefs(); !reflect.DeepEqual(loaded.Outputs, s.prefs.Outputs) {
		t.Errorf("saved %v, loaded %v", s.prefs.Outputs, loaded.Outputs)
	}
}
