package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// startModel writes a packaged-style model at dir/config (projection.yaml
// listing no products, run.yaml beside it) and returns its projection file.
func startModel(t *testing.T, dir string) string {
	t.Helper()
	writeTestFile(t, filepath.Join(dir, "config", "projection.yaml"), "lines_of_business: []\n")
	writeTestFile(t, filepath.Join(dir, "config", "run.yaml"), "projection: projection.yaml\n")
	return filepath.Join(dir, "config", "projection.yaml")
}

// startServer is a server whose preferences (under its own temporary
// folder) name last as the last model opened and recent as Recent models.
func startServer(t *testing.T, last string, recent []string) *Server {
	t.Helper()
	cfg := t.TempDir()
	prefs := filepath.Join(cfg, "Actuarigo", "gui.json")
	raw, _ := json.Marshal(map[string]any{"run_file": filepath.Join(filepath.Dir(last), "run.yaml"), "model": last, "recent": recent})
	writeTestFile(t, prefs, string(raw))
	s, err := New(filepath.Join(t.TempDir(), "config", "run.yaml"), Options{ConfigDir: cfg, HomeDir: cfg})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A start with a last model in the preferences and a model in the
// program's folder opens neither (CL3 item 0): the start screen, Start
// offering the program folder's model, Recent the last one.
func TestOpenAtStartOpensNothing(t *testing.T) {
	root := t.TempDir()
	last := startModel(t, filepath.Join(root, "Last"))
	prog := filepath.Join(root, "Program")
	launch := startModel(t, prog)
	s := startServer(t, last, []string{last, launch})
	s.OpenAtStart("", "", []string{prog})
	if got := s.openModelPath(); got != "" || s.RunFile() != "" {
		t.Fatalf("opened %q (run file %q), want none", got, s.RunFile())
	}
	st := s.startScreen()
	if len(st.Start) != 3 || st.Start[2].Label != "Open Program" || st.Start[2].Small != "In the folder Actuarigo is in" || st.Start[2].Action != "open-recent" || st.Start[2].Projection != launch || st.Start[2].Starter {
		t.Errorf("Start: %+v", st.Start)
	}
	// The program folder's model is not repeated in Recent.
	if len(st.Recent) != 1 || st.Recent[0].Name != "Last" || st.Recent[0].Folder != filepath.Join(root, "Last") || st.Recent[0].Gone || st.Empty != "" {
		t.Errorf("Recent: %+v, empty %q", st.Recent, st.Empty)
	}
	if st.Heading != "Open a model" || st.StartColumn != "Start" || st.RecentColumn != "Recent" || st.Note != "" {
		t.Errorf("the words: %+v", st)
	}
	if got := s.title(); got != "Actuarigo" {
		t.Errorf("the title with no model: %q", got)
	}
}

// The Start list's third row: "Open the starter" for the packaged starter
// (by its read-me's first line), "Open <name>" for
// any other model in the program's folder, none when there is no model.
func TestStartRow(t *testing.T) {
	root := t.TempDir()
	starter := filepath.Join(root, "Actuarigo 0.2.0")
	sp := startModel(t, starter)
	writeTestFile(t, filepath.Join(starter, "README.txt"), "Starter model\n\nTwo legal entities…\n")
	other := filepath.Join(root, "Pricing")
	startModel(t, other)
	writeTestFile(t, filepath.Join(other, "README.txt"), "My notes\n")
	empty := filepath.Join(root, "Empty")
	os.MkdirAll(filepath.Join(empty, "config"), 0o755)
	for _, c := range []struct {
		name  string
		dirs  []string
		label string
		small string
	}{
		{"the packaged starter", []string{empty, starter}, "Open the starter", "The example model that came with this download"},
		{"another model", []string{other}, "Open Pricing", "In the folder Actuarigo is in"},
		{"no model", []string{empty}, "", ""},
		{"no folders", nil, "", ""},
	} {
		s := startServer(t, filepath.Join(root, "none.yaml"), nil)
		s.OpenAtStart("", "", c.dirs)
		st := s.startScreen()
		if c.label == "" {
			if len(st.Start) != 2 {
				t.Errorf("%s: Start %+v, want New model… and Open model folder… only", c.name, st.Start)
			}
			continue
		}
		if len(st.Start) != 3 || st.Start[2].Label != c.label || st.Start[2].Small != c.small {
			t.Errorf("%s: Start %+v", c.name, st.Start)
		}
		if c.name == "the packaged starter" && (!st.Start[2].Starter || st.Start[2].Projection != sp) {
			t.Errorf("%s: %+v", c.name, st.Start[2])
		}
	}
}

// A recent model whose folder is gone stays listed, marked "Folder not
// found", after a restart too (the preferences keep it); with no recent
// models the list says so.
func TestStartRecentGone(t *testing.T) {
	root := t.TempDir()
	a := startModel(t, filepath.Join(root, "A"))
	gone := startModel(t, filepath.Join(root, "Gone"))
	os.RemoveAll(filepath.Join(root, "Gone"))
	s := startServer(t, a, []string{gone, a})
	s.OpenAtStart("", "", nil)
	st := s.startScreen()
	if len(st.Recent) != 2 || st.Recent[0].Name != "Gone" || !st.Recent[0].Gone || st.Recent[0].State != "Folder not found" || st.Recent[0].Remove != "Remove Gone from this list" || st.Recent[1].Gone || st.Recent[1].State != "" {
		t.Errorf("Recent: %+v", st.Recent)
	}
	// The model menu leaves the gone one out.
	for _, r := range s.recentRows() {
		if r.Name == "Gone" {
			t.Errorf("the model menu lists the gone model: %+v", s.recentRows())
		}
	}
	s.ForgetRecent(gone)
	s.ForgetRecent(a)
	if st := s.startScreen(); len(st.Recent) != 0 || st.Empty != "No recent models." {
		t.Errorf("no recent models: %+v, %q", st.Recent, st.Empty)
	}
}

// -model (CL3 item 2): a model folder opens (and is put at the top of
// Recent models, the title naming it); a folder with no model opens none
// and the start screen says so, the page's own sentence; -run wins beside
// it.
func TestOpenAtStartModelFlag(t *testing.T) {
	root := t.TempDir()
	a := startModel(t, filepath.Join(root, "Alpha"))
	s := startServer(t, filepath.Join(root, "none.yaml"), nil)
	s.OpenAtStart("", filepath.Join(root, "Alpha"), nil)
	if got := s.openModelPath(); got != a || s.RunFile() != filepath.Join(root, "Alpha", "config", "run.yaml") {
		t.Errorf("-model opened %q on %q", got, s.RunFile())
	}
	if len(s.prefs.Recent) != 1 || s.prefs.Recent[0] != a {
		t.Errorf("Recent: %v", s.prefs.Recent)
	}
	if got := s.title(); got != "Alpha — Actuarigo" {
		t.Errorf("the title: %q", got)
	}

	empty := filepath.Join(root, "Empty")
	os.MkdirAll(empty, 0o755)
	s = startServer(t, a, nil)
	s.OpenAtStart("", empty, nil)
	if got := s.openModelPath(); got != "" {
		t.Errorf("-model on a folder with no model opened %q", got)
	}
	if st := s.startScreen(); st.Note != "There is no Actuarigo model in "+empty+"." {
		t.Errorf("the note: %q", st.Note)
	}
	// Opening a model clears it.
	if r := s.call("POST", "/api/models/open", map[string]any{"path": filepath.Join(root, "Alpha")}); r.Code != 200 || s.startScreen().Note != "" {
		t.Errorf("after opening a model: %d, note %q", r.Code, s.startScreen().Note)
	}

	other := filepath.Join(root, "Other", "run.yaml")
	writeTestFile(t, other, "projection: projection.yaml\n")
	writeTestFile(t, filepath.Join(root, "Other", "projection.yaml"), "lines_of_business: []\n")
	s = startServer(t, a, nil)
	s.OpenAtStart(other, filepath.Join(root, "Alpha"), nil)
	if s.RunFile() != other {
		t.Errorf("-run beside -model: %q, want %s", s.RunFile(), other)
	}
}

// The window's and the page's title (CL3 item 1).
func TestWindowTitle(t *testing.T) {
	if got := WindowTitle(""); got != "Actuarigo" {
		t.Errorf("no model: %q", got)
	}
	if got := WindowTitle("Pricing 2026"); got != "Pricing 2026 — Actuarigo" {
		t.Errorf("a model: %q", got)
	}
}

// The Mac's Clear Menu (CL3 item 6): the stored list emptied, the open
// model's place too, the preferences saved, the File menu told; and Open
// Recent read again (RefreshRecent) drops a model whose folder was removed
// on the disk.
func TestClearRecent(t *testing.T) {
	root := t.TempDir()
	a := startModel(t, filepath.Join(root, "A"))
	b := startModel(t, filepath.Join(root, "B"))
	c := startModel(t, filepath.Join(root, "C"))
	s := startServer(t, a, []string{a, b, c})
	s.OpenAtStart("", filepath.Join(root, "A"), nil)
	var told [][]RecentModel
	s.OnRecent(func(rows []RecentModel) { told = append(told, rows) })
	if len(told) != 1 || len(told[0]) != 3 {
		t.Fatalf("told %+v", told)
	}
	os.RemoveAll(filepath.Join(root, "C"))
	s.RefreshRecent()
	if len(told) != 2 || len(told[1]) != 2 || told[1][1].Name != "B" {
		t.Errorf("after C was removed: %+v", told)
	}
	s.ClearRecent()
	var p prefs
	raw, _ := os.ReadFile(s.prefsPath())
	json.Unmarshal(raw, &p)
	if len(p.Recent) != 0 || len(s.prefs.Recent) != 0 {
		t.Errorf("the stored list after Clear Menu: %v", p.Recent)
	}
	if last := told[len(told)-1]; len(last) != 1 || !last[0].Current {
		t.Errorf("the File menu told %+v, want the open model only", last)
	}
	s.closeModel()
	if st := s.startScreen(); len(st.Recent) != 0 || st.Empty != "No recent models." {
		t.Errorf("the start screen after Clear Menu: %+v", st.Recent)
	}
}
