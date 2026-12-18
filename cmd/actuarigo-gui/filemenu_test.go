package main

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// menuRows are File menu rows as the tests read them: its label (with a
// leading "-" for a separator), key, enabled state and, for Open Recent,
// its rows.
func menuRows(entries []menuEntry) []string {
	var rows []string
	for _, e := range entries {
		switch {
		case e.separator:
			rows = append(rows, "-")
		case e.isSub:
			rows = append(rows, e.label+" ▸ ["+strings.Join(menuRows(e.sub), ", ")+"]")
		default:
			r := e.label
			if e.key != "" {
				r += " " + e.key
			}
			if e.disabled {
				r += " (disabled)"
			}
			rows = append(rows, r)
		}
	}
	return rows
}

// find is the entry labeled label, in entries or Open Recent's.
func find(t *testing.T, entries []menuEntry, label string) menuEntry {
	t.Helper()
	for _, e := range entries {
		if e.label == label && !e.isSub {
			return e
		}
		for _, s := range e.sub {
			if s.label == label {
				return s
			}
		}
	}
	t.Fatalf("no %q in the File menu", label)
	return menuEntry{}
}

var (
	alpha = gui.RecentModel{Name: "Alpha", Projection: "/m/Alpha/config/projection.yaml", Current: true}
	beta  = gui.RecentModel{Name: "Beta", Projection: "/m/Beta/projection.yaml"}
	gamma = gui.RecentModel{Name: "Gamma", Projection: "/m/Gamma/config/projection.yaml"}
)

// The File menu's items in order with their keys; Save Model As… and Show
// in Finder disabled with no model open, Save always enabled; Open Recent
// lists the models other than the open one, Clear Menu at the foot,
// disabled with none.
func TestFileMenuItems(t *testing.T) {
	tl := newTestLauncher(false)
	got := strings.Join(menuRows(tl.fileMenu([]gui.RecentModel{alpha, beta, gamma})), " | ")
	want := "New Model… Cmd+N | Open Model Folder… Cmd+O | Open Recent ▸ [Beta, Gamma, -, Clear Menu] | - | Save Cmd+S | Save Model As… Cmd+Shift+S | - | Show in Finder"
	if got != want {
		t.Errorf("with a model open:\n got %s\nwant %s", got, want)
	}
	notOpen := beta
	notOpen.Current = false
	got = strings.Join(menuRows(tl.fileMenu([]gui.RecentModel{notOpen})), " | ")
	want = "New Model… Cmd+N | Open Model Folder… Cmd+O | Open Recent ▸ [Beta, -, Clear Menu] | - | Save Cmd+S | Save Model As… Cmd+Shift+S (disabled) | - | Show in Finder (disabled)"
	if got != want {
		t.Errorf("with no model open:\n got %s\nwant %s", got, want)
	}
	got = strings.Join(menuRows(tl.fileMenu(nil)), " | ")
	if !strings.Contains(got, "Open Recent ▸ [Clear Menu (disabled)]") {
		t.Errorf("with no recent models: %s", got)
	}
}

// Each item calls the page's shell.menuAction with its name (and a recent
// model's projection file); Clear Menu empties the stored list (CL3 item
// 6) and tells the page, which draws the start screen again.
func TestFileMenuActions(t *testing.T) {
	tl := newTestLauncher(false)
	menu := tl.fileMenu([]gui.RecentModel{alpha, beta, gamma})
	for _, c := range []struct{ label, name, arg string }{
		{"New Model…", "new-model", ""},
		{"Open Model Folder…", "open-model", ""},
		{"Beta", "open-recent", beta.Projection},
		{"Gamma", "open-recent", gamma.Projection},
		{"Save", "save", ""},
		{"Save Model As…", "save-model-as", ""},
		{"Show in Finder", "show-model", ""},
	} {
		tl.win.scripts = nil
		find(t, menu, c.label).run()
		if want := menuActionJS(c.name, c.arg); len(tl.win.scripts) != 1 || tl.win.scripts[0] != want {
			t.Errorf("%s ran %q, want %q", c.label, tl.win.scripts, want)
		}
	}
	tl.win.scripts = nil
	find(t, menu, "Clear Menu").run()
	if tl.srv.cleared != 1 || len(tl.srv.forgot) != 0 || len(tl.win.scripts) != 1 || tl.win.scripts[0] != menuActionJS("recent-changed", "") {
		t.Errorf("Clear Menu: cleared %d times, forgot %v, ran %q", tl.srv.cleared, tl.srv.forgot, tl.win.scripts)
	}
}

// The program becoming the active app reads Recent models again (CL3
// item 6), so a folder removed on the disk meanwhile leaves Open Recent.
func TestActivatedRefreshesRecent(t *testing.T) {
	tl := newTestLauncher(false)
	tl.activated()
	if tl.srv.refreshed != 1 {
		t.Errorf("refreshed %d times, want 1", tl.srv.refreshed)
	}
}

// The script calls shell.js's own shell.menuAction, the name and the
// argument as JavaScript strings (null for none).
func TestMenuActionJS(t *testing.T) {
	if got, want := menuActionJS("save", ""), `import("/shell.js").then((m) => m.shell.menuAction && m.shell.menuAction("save", null))`; !strings.HasPrefix(got, want) {
		t.Errorf("save: %s", got)
	}
	if got := menuActionJS("open-recent", "/a \"b\"/c\u2028d"); !strings.Contains(got, `m.shell.menuAction("open-recent", "/a \"b\"/c`+`\u2028d")`) {
		t.Errorf("open-recent: %s", got)
	}
}

// In the window the File menu is drawn from Recent models at once, and
// drawn again each time the server says the list changed.
func TestFileMenuRebuilt(t *testing.T) {
	tl := newTestLauncher(false)
	tl.srv.recent = []gui.RecentModel{alpha}
	tl.win.run_ = func(l *launcher) error {
		if len(tl.win.menus) != 1 {
			t.Fatalf("drawn %d times before the window ran, want 1", len(tl.win.menus))
		}
		tl.srv.onRecent([]gui.RecentModel{alpha, beta})
		return nil
	}
	if code := tl.start(); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if len(tl.win.menus) != 2 {
		t.Fatalf("drawn %d times, want 2", len(tl.win.menus))
	}
	if got := menuRows(tl.win.menus[1])[2]; got != "Open Recent ▸ [Beta, -, Clear Menu]" {
		t.Errorf("after the change: %s", got)
	}
	if got := menuRows(tl.win.menus[0])[2]; got != "Open Recent ▸ [Clear Menu (disabled)]" {
		t.Errorf("at first: %s", got)
	}

	// No window (the browser): no menu.
	tl = newTestLauncher(false)
	tl.launcher.win = nil
	tl.start()
	if tl.srv.onRecent != nil {
		t.Error("the browser build listens for Recent models")
	}
}
