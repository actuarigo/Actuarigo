package gui

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

var updateEmptyModel = flag.Bool("update-empty-model", false, "rewrite testdata/gui/empty_model from emptyModelFile")

// emptyModelFixture is the canonical empty model's fixture, written from
// emptyModelFile (never by hand), and the version it was written with.
const (
	emptyModelFixture = "../../testdata/gui/empty_model/config/projection.yaml"
	emptyModelVersion = "fixture"
)

// The fixture is emptyModelFile's text: regenerate it with
// go test ./internal/gui -run TestEmptyModelFixture -update-empty-model.
func TestEmptyModelFixture(t *testing.T) {
	want := emptyModelFile(emptyModelVersion)
	if *updateEmptyModel {
		os.MkdirAll(filepath.Dir(emptyModelFixture), 0o755)
		if err := os.WriteFile(emptyModelFixture, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(emptyModelFixture)
	if err != nil || string(got) != want {
		t.Fatalf("%s drifted from emptyModelFile (%v): run with -update-empty-model\ngot:\n%s\nwant:\n%s", emptyModelFixture, err, got, want)
	}
	// One file, and no run file beside it (D6).
	des, _ := os.ReadDir(filepath.Dir(emptyModelFixture))
	if len(des) != 1 {
		t.Errorf("the fixture's config folder holds %d entries, want the model alone", len(des))
	}
	for _, key := range []string{"valuation_date", "horizon_years", "time_step", "scenarios"} {
		if strings.Contains(want, key) {
			t.Errorf("the empty model writes %s", key)
		}
	}
}

// emptyModelServer is a server on a copy of the empty model, opened as a
// model (no projection), its preferences and home in the test's folder.
func emptyModelServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	cfg := filepath.Join(root, "model", "config")
	os.MkdirAll(cfg, 0o755)
	if err := os.WriteFile(filepath.Join(cfg, "projection.yaml"), []byte(emptyModelFile(emptyModelVersion)), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{configDir: filepath.Join(root, "prefs"), homeDir: root}
	s.OpenModel(filepath.Join(cfg, "projection.yaml"))
	return s, cfg
}

// The empty model loads, checks clean and opens on Home with no
// projection row and no error.
func TestEmptyModelOpens(t *testing.T) {
	if err := checkDoc(nil, docProjection, emptyModelFixture); err != nil {
		t.Fatalf("checkDoc on the empty model: %v", err)
	}
	s, cfg := emptyModelServer(t)
	if m := s.modelPath(); m != filepath.Join(cfg, "projection.yaml") {
		t.Fatalf("model %q", m)
	}
	h := s.home()
	if h.Error != "" || len(h.Projections) != 0 {
		t.Errorf("Home on the empty model: error %q, %d projections", h.Error, len(h.Projections))
	}
	raw, _ := json.Marshal(h)
	if bytes.Contains(raw, []byte(`"run"`)) || bytes.Contains(raw, []byte("run.yaml")) {
		t.Errorf("Home names the place-holder: %s", raw)
	}
	if got := runFilesUnder(t, cfg); len(got) > 0 {
		t.Errorf("opening wrote run files: %v", got)
	}
}

// mayWriteRunFile lets a run file that exists be rewritten and refuses
// one that does not, unless creating.
func TestMayWriteRunFile(t *testing.T) {
	dir := t.TempDir()
	s := &Server{configDir: dir, homeDir: dir}
	have := filepath.Join(dir, "have.yaml")
	os.WriteFile(have, []byte("projection: p.yaml\n"), 0o644)
	gone := filepath.Join(dir, "gone.yaml")
	if err := s.mayWriteRunFile(have, false); err != nil {
		t.Errorf("an existing run file: %v", err)
	}
	if err := s.mayWriteRunFile(gone, false); !errors.Is(err, errNoRunFile) {
		t.Errorf("a missing run file, not creating: %v", err)
	}
	if err := s.mayWriteRunFile(gone, true); err != nil {
		t.Errorf("a missing run file, creating: %v", err)
	}
	if err := s.writeRunFile(gone, runner.DefaultRunFile()); !errors.Is(err, errNoRunFile) {
		t.Errorf("writeRunFile on a missing file: %v", err)
	}
	if _, err := os.Stat(gone); err == nil {
		t.Error("writeRunFile wrote a missing run file")
	}
}

// runFilesUnder are the run files in a model folder and its projections/.
func runFilesUnder(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, d := range []string{dir, filepath.Join(dir, projectionsDir)} {
		des, _ := os.ReadDir(d)
		for _, de := range des {
			p := filepath.Join(d, de.Name())
			if raw, err := os.ReadFile(p); err == nil && !de.IsDir() && strings.HasSuffix(p, ".yaml") && runFileMark.Match(raw) {
				out = append(out, p)
			}
		}
	}
	return out
}

// After the last projection is removed, none of the writers of a run file
// writes one back (MF1a, D6): the Assets starter (which wrote the
// place-holder, step 0), a run document saved through /api/doc/save, a
// change through changeDoc, the sensitivities file pointed at, a product
// removed, a structure rename and a sensitivity renamed.
func TestNoRunFileAfterLastRemoved(t *testing.T) {
	s, model := starterModel(t, "2027-03-31", "", map[string]string{"sensitivities.yaml": "format_version: 2\n\nsensitivities:\n  - {name: s1, lines: {}}\n"})
	root := filepath.Dir(model)
	s.configDir, s.homeDir = filepath.Join(root, "prefs"), root
	if err := s.changeProjections(projectionsReq{Action: "remove", RunFile: filepath.Join(model, "run.yaml")}); err != nil {
		t.Fatal(err)
	}
	place := s.prefs.RunFile
	if s.files().Exists(place) || s.modelPath() != filepath.Join(model, "projection.yaml") {
		t.Fatalf("after the last projection: current %q, model %q", place, s.modelPath())
	}
	none := func(step string) {
		t.Helper()
		if got := runFilesUnder(t, model); len(got) > 0 {
			t.Errorf("%s wrote a run file: %v", step, got)
			for _, p := range got {
				os.Remove(p)
			}
		}
	}

	if ok, errs := postStarter(t, s); !ok {
		t.Logf("the starter: %v", errs)
	}
	none("the Assets starter")

	r := s.save(docReq{Kind: docRun, Path: place, Values: map[string]any{"projection": "projection.yaml", "out": "../output"}})
	if r["saved"] != false || len(r["errors"].([]string)) == 0 {
		t.Errorf("saving the place-holder: %v", r)
	}
	none("a run document saved")

	if err := s.changeDoc(docRun, place, func(v map[string]any) { v["lines"] = []any{"x"} }); err != nil {
		t.Errorf("changeDoc on the place-holder: %v", err)
	}
	none("changeDoc")

	if err := s.pointRunFile(filepath.Join(model, "sensitivities.yaml")); err != nil {
		t.Errorf("pointRunFile: %v", err)
	}
	none("the sensitivities file pointed at")

	rec := httptest.NewRecorder()
	handle(s.remove)(rec, httptest.NewRequest("POST", "/api/remove", strings.NewReader(`{"kind":"line","name":"x"}`)))
	none("a product removed")

	if _, _, err := s.structureEditFiles([]entityEdit{{Kind: "entity", Name: "company", To: "life"}}, nil); err != nil {
		t.Errorf("structureEditFiles: %v", err)
	}
	none("a structure rename")

	rec = httptest.NewRecorder()
	body, _ := json.Marshal(map[string]any{"path": filepath.Join(model, "sensitivities.yaml"), "from": "s1", "to": "s2"})
	handle(s.sensitivityRename)(rec, httptest.NewRequest("POST", "/api/sensitivities/rename", bytes.NewReader(body)))
	none("a sensitivity renamed")

	// Starting again on the preferences: the model, still no projection.
	s2 := &Server{configDir: s.configDir, homeDir: root}
	s2.prefs = s2.loadPrefs()
	if p := s2.projections(); p.Model != filepath.Join(model, "projection.yaml") || len(p.Projections) != 0 {
		t.Errorf("starting again: model %q, %d projections", p.Model, len(p.Projections))
	}
	none("starting again")
}

// On the empty model (no valuation date of its own),
// New valuation with its first valuation date blank asks for one in
// words, never the zero date; Results' line with no close says no date.
func TestEmptyModelNoZeroDate(t *testing.T) {
	s, _ := emptyModelServer(t)
	if _, err := s.createValuation(s.modelPath(), valuationsReq{Name: "v"}); err == nil || err.Error() != newValuationNoDate {
		t.Fatalf("New valuation, no date: %v", err)
	}
	if got := resultsSubtitle(zeroDate, homeValuation{State: valNotRun}); got != "not run" {
		t.Errorf("Results' line with no date: %q", got)
	}
	if got := resultsSubtitle("2026-01-31", homeValuation{State: valNotRun}); got != "Valuation date 2026-01-31 · not run" {
		t.Errorf("Results' line with a date: %q", got)
	}
	if shownDate(zeroDate) != "" || zeroDate != "0001-01-01" {
		t.Errorf("the zero date %q shown as %q", zeroDate, shownDate(zeroDate))
	}
}
