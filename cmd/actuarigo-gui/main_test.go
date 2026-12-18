package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// What the app starts on (CL3 items 0 and 2, replacing MF's D4 and P6):
// -run when given; else -model, the model in that folder; else no model
// (the start screen), whatever the preferences name as the last model
// and whatever model sits in a launch folder. A -model folder with no model
// opens none either. The preferences' run file is not rewritten at start.
func TestStartRunFile(t *testing.T) {
	root := t.TempDir()
	model := func(dir string, run bool) string {
		cfg := filepath.Join(root, dir, "config")
		os.MkdirAll(cfg, 0o755)
		os.WriteFile(filepath.Join(cfg, "projection.yaml"), []byte("lines_of_business: []\n"), 0o644)
		if run {
			os.WriteFile(filepath.Join(cfg, "run.yaml"), []byte("projection: projection.yaml\n"), 0o644)
		}
		return filepath.Join(cfg, "run.yaml")
	}
	modelA, modelB := model("a", true), model("b", true)
	modelC := filepath.Join(root, "c", "run.yaml")
	os.MkdirAll(filepath.Dir(modelC), 0o755)
	os.WriteFile(modelC, []byte("projection: projection.yaml\n"), 0o644)
	os.WriteFile(filepath.Join(root, "c", "projection.yaml"), []byte("lines_of_business: []\n"), 0o644)
	noRun := filepath.Join(root, "norun") // a config folder, no model
	os.MkdirAll(filepath.Join(noRun, "config"), 0o755)
	b := filepath.Join(root, "b")

	for _, c := range []struct {
		name, saved, runFlag, modelFlag string
		dirs                            []string
		want                            string
	}{
		{"-run beats -model, the last opened and the launch folder", modelA, modelC, b, []string{b}, modelC},
		{"-model opens the model in that folder", modelA, "", b, nil, modelB},
		{"-model on a folder with no model: none", modelA, "", noRun, []string{b}, ""},
		{"the last opened and a launch folder's model: neither", modelA, "", "", []string{b}, ""},
		{"nothing: none", "", "", "", []string{noRun}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := t.TempDir()
			prefs := filepath.Join(cfg, "Actuarigo", "gui.json")
			os.MkdirAll(filepath.Dir(prefs), 0o755)
			raw, _ := json.Marshal(map[string]string{"run_file": c.saved})
			os.WriteFile(prefs, raw, 0o644)

			srv, err := gui.New(defaultRunFile(c.dirs), gui.Options{ConfigDir: cfg, HomeDir: cfg})
			if err != nil {
				t.Fatal(err)
			}
			srv.OpenAtStart(c.runFlag, c.modelFlag, c.dirs)
			if got := srv.RunFile(); got != c.want {
				t.Errorf("opens %q, want %q", got, c.want)
			}
			var p struct {
				RunFile string `json:"run_file"`
			}
			raw, _ = os.ReadFile(prefs)
			json.Unmarshal(raw, &p)
			want := c.saved
			if c.modelFlag != "" && c.runFlag == "" && c.want != "" {
				want = c.want // -model opened a model, as Open model folder does
			}
			if p.RunFile != want {
				t.Errorf("preferences name %q, want %q", p.RunFile, want)
			}
		})
	}
}

// The folders the app looks in: the working directory, the executable's
// folder and, for the program inside a Mac app, the folder holding the app.
func TestLaunchDirsFrom(t *testing.T) {
	app := filepath.Join("/", "Users", "a", "beta", "Actuarigo.app", "Contents", "MacOS", "actuarigo-gui")
	for _, c := range []struct {
		name, wd, exe string
		want          []string
	}{
		{"Windows or a plain program", "/w", "/x/actuarigo.exe", []string{"/w", "/x"}},
		{"the Mac app", "/", app, []string{"/", filepath.Dir(app), filepath.Join("/", "Users", "a", "beta")}},
		{"translocated", "/", "/private/var/folders/x/T/AppTranslocation/U/d/Actuarigo.app/Contents/MacOS/actuarigo-gui",
			[]string{"/", "/private/var/folders/x/T/AppTranslocation/U/d/Actuarigo.app/Contents/MacOS", "/private/var/folders/x/T/AppTranslocation/U/d"}},
		{"MacOS and Contents but no .app", "/w", "/x/Contents/MacOS/p", []string{"/w", "/x/Contents/MacOS"}},
		{"unknown executable", "/w", "", []string{"/w"}},
		{"nothing known", "", "", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := launchDirsFrom(filepath.FromSlash(c.wd), filepath.FromSlash(c.exe))
			var want []string
			for _, w := range c.want {
				want = append(want, filepath.FromSlash(w))
			}
			if !slices.Equal(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// The Mac app (DW2b, MF1b, CL3): config/ beside Actuarigo.app is found
// (Finder starts the app in /) and offered on the start screen, not
// opened; with no config/ anywhere (an app the system runs from a
// temporary copy) the start screen has no row for it. No model opens
// either way.
func TestStartRunFileMacApp(t *testing.T) {
	root := t.TempDir()
	beside := filepath.Join(root, "beside")       // config/ beside the app
	alone := filepath.Join(root, "translocation") // the app alone
	p := filepath.Join(beside, "config", "run.yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("projection: projection.yaml\n"), 0o644)
	os.WriteFile(filepath.Join(filepath.Dir(p), "projection.yaml"), []byte("lines_of_business: []\n"), 0o644)
	exe := func(dir string) string {
		p := filepath.Join(dir, "Actuarigo.app", "Contents", "MacOS", "actuarigo-gui")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o755)
		return p
	}
	wd := t.TempDir() // Finder starts an app in /; a folder with no config/ here
	for _, c := range []struct {
		name, exe, row string
	}{
		{"config/ beside the app", exe(beside), "Open beside"},
		{"none anywhere", exe(alone), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := t.TempDir()
			dirs := launchDirsFrom(wd, c.exe)
			srv, err := gui.New(defaultRunFile(dirs), gui.Options{ConfigDir: cfg, HomeDir: cfg})
			if err != nil {
				t.Fatal(err)
			}
			srv.OpenAtStart("", "", dirs)
			if got := srv.RunFile(); got != "" {
				t.Errorf("opens %s, want none", got)
			}
			var start struct {
				Start []struct{ Label string } `json:"start"`
			}
			getJSON(t, srv, "/api/models/start", &start)
			var third string
			if len(start.Start) > 2 {
				third = start.Start[2].Label
			}
			if third != c.row {
				t.Errorf("the start screen's third Start row %q, want %q", third, c.row)
			}
		})
	}
}

// getJSON reads the server's answer to GET path into v.
func getJSON(t *testing.T, srv *gui.Server, path string, v any) {
	t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("X-Token", srv.Token())
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
}
