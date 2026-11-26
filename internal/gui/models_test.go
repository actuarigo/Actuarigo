package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTestFile writes a file under t's temporary folders, its folder made.
func writeTestFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// What a model folder is (P1): each case of findModel, and what is not one.
func TestFindModel(t *testing.T) {
	root := t.TempDir()
	packaged := filepath.Join(root, "packaged") // folder/config/projection.yaml
	writeTestFile(t, filepath.Join(packaged, "config", "projection.yaml"), "lines_of_business: []\n")
	writeTestFile(t, filepath.Join(packaged, "config", "run.yaml"), "projection: projection.yaml\n")
	flat := filepath.Join(root, "flat") // projection.yaml with lines_of_business
	writeTestFile(t, filepath.Join(flat, "projection.yaml"), "valuation_date: 2026-01-31\nlines_of_business: []\n")
	noLines := filepath.Join(root, "nolines") // a projection.yaml that is not a model's
	writeTestFile(t, filepath.Join(noLines, "projection.yaml"), "valuation_date: 2026-01-31\n")
	own := filepath.Join(root, "own", "e2e_projection.yaml") // a model file of its own name
	writeTestFile(t, own, "lines_of_business: []\n")
	emptyDir := filepath.Join(root, "empty")
	os.MkdirAll(emptyDir, 0o755)
	other := filepath.Join(root, "other", "notes.txt")
	writeTestFile(t, other, "hello\n")
	otherYAML := filepath.Join(root, "other", "assumptions.yaml")
	writeTestFile(t, otherYAML, "mortality: {}\n")

	cfg := filepath.Join(packaged, "config", "projection.yaml")
	for _, c := range []struct {
		name, path, want string
	}{
		{"a folder holding config/projection.yaml", packaged, cfg},
		{"the config folder itself", filepath.Join(packaged, "config"), cfg},
		{"a folder whose projection.yaml lists products", flat, filepath.Join(flat, "projection.yaml")},
		{"a run.yaml chosen", filepath.Join(packaged, "config", "run.yaml"), cfg},
		{"a projection.yaml chosen", filepath.Join(flat, "projection.yaml"), filepath.Join(flat, "projection.yaml")},
		{"a model file of its own name", own, own},
		{"a projection.yaml with no products, not in config/", noLines, ""},
		{"an empty folder", emptyDir, ""},
		{"a folder with no model", filepath.Join(root, "other"), ""},
		{"a file that is not a model", other, ""},
		{"a YAML file that is not a model", otherYAML, ""},
		{"nothing there", filepath.Join(root, "gone"), ""},
		{"no path", "", ""},
	} {
		got, ok := findModel(c.path)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q %v, want %q", c.name, got, ok, c.want)
		}
	}
}

// A model's name (P3): the folder holding config/, else the projection's.
func TestModelName(t *testing.T) {
	for _, c := range []struct{ proj, name, folder string }{
		{filepath.Join("/m", "Pricing 2026", "config", "projection.yaml"), "Pricing 2026", filepath.Join("/m", "Pricing 2026")},
		{filepath.Join("/m", "flat", "projection.yaml"), "flat", filepath.Join("/m", "flat")},
	} {
		if n, f := modelName(c.proj), modelFolder(c.proj); n != c.name || f != c.folder {
			t.Errorf("%s: %q in %q, want %q in %q", c.proj, n, f, c.name, c.folder)
		}
	}
}

// modelsServer is a server on model A (a packaged model with run.yaml),
// its preferences under a temporary folder, never the user's; it returns
// the folders of A and of B (a flat model with a projection of its own name).
func modelsServer(t *testing.T) (s *Server, a, b, cfg string) {
	t.Helper()
	root := t.TempDir()
	a, b = filepath.Join(root, "Alpha"), filepath.Join(root, "Beta")
	writeTestFile(t, filepath.Join(a, "config", "projection.yaml"), "created_with: 0.1.0\nlines_of_business: []\n")
	writeTestFile(t, filepath.Join(a, "config", "run.yaml"), "projection: projection.yaml\n")
	writeTestFile(t, filepath.Join(b, "projection.yaml"), "lines_of_business: []\n")
	writeTestFile(t, filepath.Join(b, "beta_run.yaml"), "projection: projection.yaml\n")
	cfg = t.TempDir()
	s, err := New(filepath.Join(a, "config", "run.yaml"), Options{ConfigDir: cfg, HomeDir: root})
	if err != nil {
		t.Fatal(err)
	}
	return s, a, b, cfg
}

// decodeBody reads a JSON answer into v.
func decodeBody(t *testing.T, body []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(body, v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
}

// POST /api/models/open: a model opens (its run.yaml, else its first
// projection), saved to the preferences under Options.ConfigDir and put at
// the top of Recent models, the model left below it; a folder with no model
// changes nothing; a held job refuses it, nothing changed.
func TestOpenModelAPI(t *testing.T) {
	s, a, b, cfg := modelsServer(t)
	prefsFile := filepath.Join(cfg, "Actuarigo", "gui.json")

	r := s.call("POST", "/api/models/open", map[string]any{"path": b})
	var resp openModelResp
	decodeBody(t, r.Body.Bytes(), &resp)
	if r.Code != http.StatusOK || !resp.Opened || resp.Model == nil || resp.Model.Name != "Beta" {
		t.Fatalf("opening B: %d %s", r.Code, r.Body)
	}
	if got, want := s.RunFile(), filepath.Join(b, "beta_run.yaml"); got != want {
		t.Errorf("B opens on %s, want its projection %s", got, want)
	}
	var p prefs
	raw, err := os.ReadFile(prefsFile)
	if err != nil {
		t.Fatalf("the preferences were not written under Options.ConfigDir: %v", err)
	}
	decodeBody(t, raw, &p)
	aProj, bProj := filepath.Join(a, "config", "projection.yaml"), filepath.Join(b, "projection.yaml")
	if p.RunFile != s.RunFile() || len(p.Recent) != 2 || p.Recent[0] != bProj || p.Recent[1] != aProj {
		t.Errorf("the preferences: run %s, recent %v", p.RunFile, p.Recent)
	}

	// Not a model: nothing changes.
	empty := filepath.Join(filepath.Dir(a), "empty")
	os.MkdirAll(empty, 0o755)
	r = s.call("POST", "/api/models/open", map[string]any{"path": empty})
	resp = openModelResp{}
	decodeBody(t, r.Body.Bytes(), &resp)
	if !resp.NotModel || resp.Folder != empty || resp.Opened || s.RunFile() != filepath.Join(b, "beta_run.yaml") {
		t.Errorf("not a model: %s, open on %s", r.Body, s.RunFile())
	}

	// Dry: says which, opens nothing.
	r = s.call("POST", "/api/models/open", map[string]any{"path": a, "dry": true})
	resp = openModelResp{}
	decodeBody(t, r.Body.Bytes(), &resp)
	if resp.Opened || resp.Model == nil || resp.Model.Name != "Alpha" || s.RunFile() != filepath.Join(b, "beta_run.yaml") {
		t.Errorf("dry: %s, open on %s", r.Body, s.RunFile())
	}

	// A run holds the slot: refused in plain words, nothing changed.
	_, cancel := context.WithCancel(context.Background())
	if !s.run.claim(cancel, func() { s.run.kind, s.run.name = "run", "base" }) {
		t.Fatal("could not claim the slot")
	}
	r = s.call("POST", "/api/models/open", map[string]any{"path": a})
	if r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), "A run is going. Stop it or wait for it to finish, then open the model.") || s.RunFile() != filepath.Join(b, "beta_run.yaml") {
		t.Errorf("while a run is going: %d %s, open on %s", r.Code, r.Body, s.RunFile())
	}
	s.run.unclaim()

	// A's own run.yaml opens; created_with is read.
	r = s.call("POST", "/api/models/open", map[string]any{"path": filepath.Join(a, "config")})
	resp = openModelResp{}
	decodeBody(t, r.Body.Bytes(), &resp)
	if s.RunFile() != filepath.Join(a, "config", "run.yaml") || resp.Model == nil || resp.Model.CreatedWith != "0.1.0" || resp.Model.Folder != a {
		t.Errorf("A: %s, open on %s", r.Body, s.RunFile())
	}
}

// Recent models (P5): newest first, at most ten, the open model first; a
// removed folder is dropped when read; remove from list leaves the folder.
func TestRecentModels(t *testing.T) {
	s, a, b, _ := modelsServer(t)
	root := filepath.Dir(a)
	var many []string
	for i := range 12 {
		dir := filepath.Join(root, fmt.Sprintf("m%02d", i))
		writeTestFile(t, filepath.Join(dir, "config", "projection.yaml"), "lines_of_business: []\n")
		many = append(many, dir)
	}
	open := func(dir string) {
		t.Helper()
		if r := s.call("POST", "/api/models/open", map[string]any{"path": dir}); r.Code != http.StatusOK {
			t.Fatalf("opening %s: %d %s", dir, r.Code, r.Body)
		}
	}
	list := func() []recentModel {
		t.Helper()
		var rows []recentModel
		decodeBody(t, s.call("GET", "/api/models/recent", nil).Body.Bytes(), &rows)
		return rows
	}
	open(b)
	for _, d := range many {
		open(d)
	}
	rows := list()
	if len(rows) != maxRecent || rows[0].Name != "m11" || !rows[0].Current || rows[1].Name != "m10" || rows[9].Name != "m02" {
		t.Fatalf("recent: %+v", rows)
	}
	for _, r := range rows[1:] {
		if r.Current {
			t.Errorf("%s marked current", r.Name)
		}
	}

	// A removed folder is dropped when read.
	os.RemoveAll(many[10])
	if rows = list(); len(rows) != maxRecent-1 || rows[1].Name != "m09" {
		t.Errorf("after m10 was removed: %+v", rows)
	}

	// Remove from list: off the list, the folder still there.
	gone := rows[2]
	var after []recentModel
	decodeBody(t, s.call("POST", "/api/models/recent", map[string]any{"remove": gone.Projection}).Body.Bytes(), &after)
	for _, r := range after {
		if r.Projection == gone.Projection {
			t.Errorf("%s still listed", gone.Name)
		}
	}
	if _, err := os.Stat(gone.Projection); err != nil {
		t.Errorf("remove from list touched the folder: %v", err)
	}
}

// OnRecent (MF2b, the Mac's File › Open Recent): told the list at once,
// again when a model is opened or taken off the list (ForgetRecent, the
// same as the menu's ×), never twice the same list; the open model first
// and marked, as the model menu lists them.
func TestOnRecent(t *testing.T) {
	s, a, b, _ := modelsServer(t)
	aProj, bProj := filepath.Join(a, "config", "projection.yaml"), filepath.Join(b, "projection.yaml")
	var told [][]RecentModel
	s.OnRecent(func(rows []RecentModel) { told = append(told, rows) })
	if len(told) != 1 || len(told[0]) != 1 || told[0][0] != (RecentModel{Name: "Alpha", Projection: aProj, Current: true}) {
		t.Fatalf("at once: %+v", told)
	}
	if r := s.call("POST", "/api/models/open", map[string]any{"path": b}); r.Code != http.StatusOK {
		t.Fatalf("opening B: %d %s", r.Code, r.Body)
	}
	want := []RecentModel{{Name: "Beta", Projection: bProj, Current: true}, {Name: "Alpha", Projection: aProj}}
	if len(told) != 2 || fmt.Sprint(told[1]) != fmt.Sprint(want) {
		t.Fatalf("after opening B: %+v, want %+v", told, want)
	}
	// A save that changes neither the list nor the open model tells nothing.
	s.savePrefs()
	if len(told) != 2 {
		t.Errorf("an unchanged list was told again: %+v", told[2:])
	}
	s.ForgetRecent(aProj)
	if len(told) != 3 || fmt.Sprint(told[2]) != fmt.Sprint(want[:1]) {
		t.Errorf("after forgetting A: %+v", told)
	}
	var rows []recentModel
	decodeBody(t, s.call("GET", "/api/models/recent", nil).Body.Bytes(), &rows)
	if len(rows) != 1 || rows[0].Projection != bProj {
		t.Errorf("the model menu lists %+v after ForgetRecent", rows)
	}
}
