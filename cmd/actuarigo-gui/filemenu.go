package main

import (
	"encoding/json"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// The Mac's File menu (MF2b), between the application menu and Edit
// (macMenu, window_desktop.go): New Model…, Open Model Folder…, Open Recent
// (the recent models by name, Clear Menu at the foot), Save, Save Model
// As…, Show in Finder. Each item but Clear Menu runs the page's own action,
// shell.js's shell.menuAction(name, arg) (MF2a), so the unsaved-changes
// guard, the job check and the dialogs are the page's, never repeated here.
// The menu is described here, untagged, so the tests read it with the
// window faked; the Wails code only draws it. Windows and the browser have
// no menu bar (DW P6): their window ignores it.
//
// The keys (MF2b step 0, tried in the Mac's window): a key press reaches
// the page first; the menu's key equivalent acts only when the page lets
// the press go by (no preventDefault). So the page's handler (MF2a,
// shell.js's shortcuts), which prevents each press it acts on, has the
// menu give way, and each press acts once.

// The page's actions the menu calls (MF2a's shell.menuAction names).
const (
	actionNew        = "new-model"
	actionOpen       = "open-model"
	actionOpenRecent = "open-recent" // arg: the model's projection file
	actionSave       = "save"
	actionSaveAs     = "save-model-as"
	actionShow       = "show-model"
	// actionRecentChanged tells the page Recent models changed outside it
	// (Clear Menu): it draws the model button and the start screen again.
	actionRecentChanged = "recent-changed"
)

// menuEntry is one row of a menu as the window draws it: a separator, a
// submenu (isSub, its rows sub), or an item with its label, key (an
// accelerator as Wails writes it) and what a click does (run).
type menuEntry struct {
	separator bool
	label     string
	key       string
	disabled  bool
	isSub     bool
	sub       []menuEntry
	run       func()
}

// fileMenu is the File menu for Recent models rows (gui.OnRecent): the
// open model is the row marked Current; Open Recent lists the others, as
// the model menu does. Save Model As… and Show in Finder are disabled with
// no model open; Save is always enabled (with nothing to save the page
// does nothing). Clear Menu empties the stored list (gui.ClearRecent, CL3
// item 6), the open model's place in it too, and tells the page, which
// draws the start screen and the model button again.
func (l *launcher) fileMenu(rows []gui.RecentModel) []menuEntry {
	open := false
	var recent []menuEntry
	var others []string
	for _, r := range rows {
		if r.Current {
			open = true
			continue
		}
		recent = append(recent, menuEntry{label: r.Name, run: l.action(actionOpenRecent, r.Projection)})
		others = append(others, r.Projection)
	}
	if len(recent) > 0 {
		recent = append(recent, menuEntry{separator: true})
	}
	recent = append(recent, menuEntry{label: "Clear Menu", disabled: len(others) == 0, run: func() {
		l.srv.ClearRecent()
		l.win.pageScript(menuActionJS(actionRecentChanged, ""))
	}})
	return []menuEntry{
		{label: "New Model…", key: "Cmd+N", run: l.action(actionNew, "")},
		{label: "Open Model Folder…", key: "Cmd+O", run: l.action(actionOpen, "")},
		{label: "Open Recent", isSub: true, sub: recent},
		{separator: true},
		{label: "Save", key: "Cmd+S", run: l.action(actionSave, "")},
		{label: "Save Model As…", key: "Cmd+Shift+S", disabled: !open, run: l.action(actionSaveAs, "")},
		{separator: true},
		{label: "Show in Finder", disabled: !open, run: l.action(actionShow, "")},
	}
}

// action is a click that runs the page's action name with arg ("" none).
func (l *launcher) action(name, arg string) func() {
	return func() { l.win.pageScript(menuActionJS(name, arg)) }
}

// menuActionJS is the script the window runs in the page for a menu item:
// shell.js's shell.menuAction(name, arg), arg null when "". The page loads
// shell.js as a module, which puts nothing on window; a dynamic import of
// the same address is the same module instance, so the script reaches the
// page's own shell. A page without the action (before MF2a) does nothing.
func menuActionJS(name, arg string) string {
	n, _ := json.Marshal(name)
	a := []byte("null")
	if arg != "" {
		a, _ = json.Marshal(arg)
	}
	return `import("/shell.js").then((m) => m.shell.menuAction && m.shell.menuAction(` + string(n) + `, ` + string(a) + `)).catch((e) => console.error("menu:", e));`
}
