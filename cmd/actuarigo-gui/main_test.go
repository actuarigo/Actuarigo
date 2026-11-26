package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// The model the app starts on (MF1b, P6), each case beating the ones
// below it: -run; the last model opened, when it still exists; a launch
// folder's model (config/run.yaml, then config/projection.yaml alone),
// saved as the current one; none: the default path, no model (Home's start
// screen). The last model beating the launch folder reverses SPEC_37a.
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
	held := model("held", false) // a model with no projection: its run file a place-holder
	heldModel := filepath.Join(filepath.Dir(held), "projection.yaml")
	onlyModel := model("only", false) // a launch folder with a model and no run.yaml
	broken := filepath.Join(root, "broken", "config", "run.yaml") // its projection file gone
	os.MkdirAll(filepath.Dir(broken), 0o755)
	os.WriteFile(broken, []byte("projection: projection.yaml\n"), 0o644)
	empty := filepath.Join(root, "empty") // no config folder
	noRun := filepath.Join(root, "norun") // a config folder, no model
	os.MkdirAll(empty, 0o755)
	os.MkdirAll(filepath.Join(noRun, "config"), 0o755)
	gone := filepath.Join(root, "gone", "config", "run.yaml")
	b := filepath.Join(root, "b")

	for _, c := range []struct {
		name, saved, savedModel, runFlag string
		dirs                             []string
		want                             string
		saves                            bool // the preferences now name want
	}{
		{"-run beats the last opened and the launch folder", modelA, "", modelC, []string{b}, modelC, false},
		{"the last opened beats the launch folder", modelA, "", "", []string{b}, modelA, false},
		{"the last opened with no projection beats the launch folder", held, heldModel, "", []string{b}, held, false},
		{"the last opened is gone: the launch folder", gone, "", "", []string{b}, modelB, true},
		{"the last opened's model is gone: the launch folder", broken, "", "", []string{b}, modelB, true},
		{"the executable's folder when the working directory has none", "", "", "", []string{empty, b}, modelB, true},
		{"a launch folder's model with no run.yaml", "", "", "", []string{filepath.Join(root, "only")}, onlyModel, false},
		{"nothing: the default path, no model", gone, "", "", []string{noRun, empty}, filepath.Join(noRun, "config", "run.yaml"), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := t.TempDir()
			prefs := filepath.Join(cfg, "Actuarigo", "gui.json")
			os.MkdirAll(filepath.Dir(prefs), 0o755)
			raw, _ := json.Marshal(map[string]string{"run_file": c.saved, "model": c.savedModel})
			os.WriteFile(prefs, raw, 0o644)

			srv, err := gui.New(defaultRunFile(c.dirs), gui.Options{ConfigDir: cfg, HomeDir: cfg})
			if err != nil {
				t.Fatal(err)
			}
			srv.OpenAtStart(c.runFlag, c.dirs)
			if got := srv.RunFile(); got != c.want {
				t.Errorf("opens %s, want %s", got, c.want)
			}
			var p struct {
				RunFile string `json:"run_file"`
			}
			raw, _ = os.ReadFile(prefs)
			json.Unmarshal(raw, &p)
			if c.want == onlyModel {
				if p.RunFile != onlyModel {
					t.Errorf("preferences name %s, want %s", p.RunFile, onlyModel)
				}
			} else if want := map[bool]string{true: c.want, false: c.saved}[c.saves]; p.RunFile != want {
				t.Errorf("preferences name %s, want %s", p.RunFile, want)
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

// The Mac app (DW2b, MF1b): the last model opened opens first; with none,
// config/ beside Actuarigo.app opens on a double click (the working
// directory is /); with no config/ anywhere (an app the system runs from a
// temporary copy) and no last model, the default path, which does not
// exist: Home's start screen (never an error).
func TestStartRunFileMacApp(t *testing.T) {
	root := t.TempDir()
	beside := filepath.Join(root, "beside")       // config/ beside the app
	alone := filepath.Join(root, "translocation") // the app alone
	last := filepath.Join(root, "last", "config", "run.yaml")
	for _, p := range []string{filepath.Join(beside, "config", "run.yaml"), last} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("projection: projection.yaml\n"), 0o644)
		os.WriteFile(filepath.Join(filepath.Dir(p), "projection.yaml"), []byte("lines_of_business: []\n"), 0o644)
	}
	exe := func(dir string) string {
		p := filepath.Join(dir, "Actuarigo.app", "Contents", "MacOS", "actuarigo-gui")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o755)
		return p
	}
	wd := t.TempDir() // Finder starts an app in /; a folder with no config/ here
	for _, c := range []struct {
		name, saved, exe, want string
	}{
		{"the last model beats config/ beside the app", last, exe(beside), last},
		{"config/ beside the app, no last model", "", exe(beside), filepath.Join(beside, "config", "run.yaml")},
		{"none anywhere, a last model", last, exe(alone), last},
		{"none anywhere, no last model", "", exe(alone), filepath.Join(alone, "config", "run.yaml")},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := t.TempDir()
			prefs := filepath.Join(cfg, "Actuarigo", "gui.json")
			if c.saved != "" {
				os.MkdirAll(filepath.Dir(prefs), 0o755)
				raw, _ := json.Marshal(map[string]string{"run_file": c.saved})
				os.WriteFile(prefs, raw, 0o644)
			}
			dirs := launchDirsFrom(wd, c.exe)
			srv, err := gui.New(defaultRunFile(dirs), gui.Options{ConfigDir: cfg, HomeDir: cfg})
			if err != nil {
				t.Fatal(err)
			}
			srv.OpenAtStart("", dirs)
			if got := srv.RunFile(); got != c.want {
				t.Errorf("opens %s, want %s", got, c.want)
			}
		})
	}
}
