//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/chromedp/chromedp"
)

// MF1b: opening a model. The top bar's model menu, Open model folder… on
// the window's Open dialog (DW4's fake), the unsaved-changes guard, a
// folder with no model, Recent models, the start screen and start-up's
// order.

// betaModel writes a small model, "Beta", in dir/Beta/config: an empty
// model with one projection, beta. It returns the model folder.
func betaModel(t *testing.T, dir, name, run string) string {
	t.Helper()
	folder := filepath.Join(dir, name)
	cfg := filepath.Join(folder, "config")
	os.MkdirAll(cfg, 0o755)
	os.WriteFile(filepath.Join(cfg, "projection.yaml"), []byte("valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business: []\n"), 0o644)
	os.WriteFile(filepath.Join(cfg, run+".yaml"), []byte("projection: projection.yaml\nnonforfeiture: none\nfinancials: none\nout: "+filepath.Join(folder, "output")+"\n"), 0o644)
	return folder
}

// modelBtn is a condition: the top bar's model button names name.
func modelBtn(name string) string {
	return `!!document.getElementById("modelbtn") && document.getElementById("modelbtn").dataset.model === ` + jsq(name)
}

// modelMenu opens the top bar's model menu and waits for it.
func (e *env) modelMenu() {
	e.t.Helper()
	e.wait(`!!document.getElementById("modelbtn")`)
	e.js(`document.getElementById("modelbtn").click(), true`, nil)
	e.wait(`!!document.querySelector('.kmenu[data-menu="model"]')`)
}

// modelMenuPick picks the model menu's entry by its label.
func (e *env) modelMenuPick(label string) {
	e.t.Helper()
	e.modelMenu()
	if !e.act(`(() => { const b = [...document.querySelectorAll('.kmenu[data-menu="model"] button')].find((x) => x.querySelector(".kml").textContent === ` + jsq(label) + `); if (!b) return false; b.click(); return true; })()`) {
		e.t.Fatalf("no %q in the model menu", label)
	}
}

// The model menu names the open model (and the title does, CL3 item 1,
// through each switch) and switches to another through
// Open model folder… (the window's dialog); unsaved changes are asked
// about first and Cancel (keep editing) stays; a folder with no model says
// so and changes nothing; the model left is in Recent models, opens again
// from there, and × takes one off the list only.
func TestModelMenuOpen(t *testing.T) {
	native := &nativePicker{}
	var srv *gui.Server
	e := newEnvSetUp(t, e2eProjection, nil, func(s *gui.Server) { srv = s; s.SetPicker(native) })
	root := filepath.Dir(e.td)
	beta := betaModel(t, root, "Beta", "beta")
	runA := filepath.Join(e.td, "e2e_run.yaml")

	e.open("/home")
	e.wait(modelBtn("testdata") + ` && !!document.querySelector("[data-projection='e2e_run']") && document.title === "testdata — Actuarigo"`)
	e.modelMenu()
	var entries []string
	e.js(`[...document.querySelectorAll('.kmenu[data-menu="model"] button .kml')].map((x) => x.textContent)`, &entries)
	if strings.Join(entries, "|") != "New model…|Open model folder…|Save model as…|Show in folder" {
		t.Errorf("the model menu: %q", entries)
	}
	e.js(`document.dispatchEvent(new KeyboardEvent("keydown", {key: "Escape", bubbles: true})), document.body.click(), true`, nil)

	// Unsaved changes: asked first; Cancel stays, the model still open.
	e.open("/product/term?s=field-discount_rate")
	e.typeIn(`#field-discount_rate input`, "0.031")
	native.answer(beta)
	e.modelMenuPick("Open model folder…")
	e.wait(`!!document.querySelector("dialog") && /Save changes/.test(document.querySelector("dialog").textContent)`)
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)
	if srv.RunFile() != runA {
		t.Errorf("Cancel switched to %s", srv.RunFile())
	}
	e.wait(`location.hash.startsWith("#/product/term") && ` + modelBtn("testdata"))
	if got := native.got(); len(got) != 1 || got[0][0] != "Open model folder" || got[0][1] != "dir" || got[0][2] != filepath.Dir(e.td) {
		t.Errorf("the Open dialog was asked %q, want Open model folder, a folder, at the model folder's parent %s", got, filepath.Dir(e.td))
	}

	// A folder with no model: said once, nothing changed.
	empty := filepath.Join(root, "Empty")
	os.MkdirAll(empty, 0o755)
	native.answer(empty)
	e.modelMenuPick("Open model folder…")
	e.wait(`!!document.getElementById("not-model")`)
	var words, buttons string
	e.js(`document.getElementById("not-model").textContent`, &words)
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].map((b) => b.textContent).join("|")`, &buttons)
	if words != "There is no Actuarigo model in "+empty+"." || buttons != "Cancel|Make a new model here|Choose another folder" {
		t.Errorf("not a model: %q, buttons %q", words, buttons)
	}
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)
	if srv.RunFile() != runA {
		t.Errorf("a folder with no model switched to %s", srv.RunFile())
	}

	// Discard this time: B opens, Home shows its rows.
	native.answer(beta)
	e.modelMenuPick("Open model folder…")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog .dfoot", "Discard")
	e.wait(`location.hash === "#/home" && ` + modelBtn("Beta") + ` && !!document.querySelector("[data-projection='beta']") && !document.querySelector("[data-projection='e2e_run']") && document.title === "Beta — Actuarigo"`)
	if want := filepath.Join(beta, "config", "beta.yaml"); srv.RunFile() != want {
		t.Errorf("B opens on %s, want %s", srv.RunFile(), want)
	}
	var title string
	e.js(`document.getElementById("modelbtn").title`, &title)
	if title != beta {
		t.Errorf("the model button's tooltip %q, want its folder %s", title, beta)
	}

	// A is in Recent models; it opens again from there.
	e.modelMenu()
	e.js(`[...document.querySelectorAll('.kmenu[data-menu="model"] button .kml')].map((x) => x.textContent)`, &entries)
	if strings.Join(entries, "|") != "New model…|Open model folder…|testdata|Save model as…|Show in folder" {
		t.Errorf("the model menu on B: %q", entries)
	}
	e.js(`document.body.click(), true`, nil)
	e.modelMenuPick("testdata")
	e.wait(modelBtn("testdata") + ` && !!document.querySelector("[data-projection='e2e_run']") && document.title === "testdata — Actuarigo"`)
	if srv.RunFile() != runA {
		t.Errorf("back to A: open on %s", srv.RunFile())
	}

	// × takes B off the list only.
	e.modelMenu()
	e.js(`document.querySelector('.kmenu[data-menu="model"] .kmx').click(), true`, nil)
	e.wait(`!document.querySelector('.kmenu[data-menu="model"]')`)
	e.modelMenu()
	e.js(`[...document.querySelectorAll('.kmenu[data-menu="model"] button .kml')].map((x) => x.textContent)`, &entries)
	if strings.Join(entries, "|") != "New model…|Open model folder…|Save model as…|Show in folder" {
		t.Errorf("after ×: %q", entries)
	}
	if _, err := os.Stat(filepath.Join(beta, "config", "projection.yaml")); err != nil {
		t.Errorf("× touched the folder: %v", err)
	}
	if srv.RunFile() != runA {
		t.Errorf("× switched to %s", srv.RunFile())
	}
	e.noErrors("model menu")
}

// startScreenOf is the start screen as drawn: its heading, its Start rows'
// labels and small lines, its Recent rows (name, folder, state), the
// top bar's visible parts and the page's title.
type startScreenOf struct {
	Heading, Title, Btn, Banners string
	Start, Recent                []string
	Menus, Home, Search, Strip   bool
}

func (e *env) startScreenNow() startScreenOf {
	e.t.Helper()
	var st startScreenOf
	e.js(`(() => { const shown = (id) => { const el = document.getElementById(id); return !!el && getComputedStyle(el).display !== "none"; };
		const rows = (col) => [...document.querySelectorAll('#home-start [data-col="' + col + '"] .row')].map((r) => [...r.querySelectorAll(".lbl > span, .lbl > small, .startctl .val")].map((x) => x.textContent).join(" / "));
		return {Heading: document.querySelector("#home-start h1").textContent, Title: document.title,
			Btn: document.querySelector("#modelbtn .mname").textContent, Banners: document.getElementById("banners").textContent,
			Start: rows("start"), Recent: rows("recent"),
			Menus: shown("menubar"), Home: shown("homelink"), Search: shown("searchbtn"), Strip: shown("strip")}; })()`, &st)
	return st
}

// The app starts on the start screen (CL3 item 0), whatever the
// preferences name as the last model: Start's two rows (no model in the
// launch folder), Recent the models newest first with their folders, a
// removed one grayed "Folder not found"; no menus, Home link, search or
// strip in the top bar; the title "Actuarigo". The × takes a model off the
// list, and it stays off after a reload; a click on a recent row opens it,
// the menus appear and the title names it.
func TestStartScreen(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	dirs := userDirs{config: filepath.Join(dir, "prefs"), home: dir}
	prefs := filepath.Join(dirs.config, "Actuarigo", "gui.json")
	os.MkdirAll(filepath.Dir(prefs), 0o755)
	alpha := betaModel(t, dir, "Alpha", "run")
	beta := betaModel(t, dir, "Beta", "beta")
	gone := betaModel(t, dir, "Gone", "gone")
	proj := func(m string) string { return filepath.Join(m, "config", "projection.yaml") }
	raw, _ := json.Marshal(map[string]any{"run_file": filepath.Join(beta, "config", "beta.yaml"), "model": proj(beta),
		"recent": []string{proj(beta), proj(gone), proj(alpha)}})
	os.WriteFile(prefs, raw, 0o644)
	os.RemoveAll(gone)
	launch := filepath.Join(dir, "launch") // no model here
	os.MkdirAll(launch, 0o755)

	e := startServer(t, bin, filepath.Join(dir, "nothing"), dirs, nil, func(s *gui.Server) { s.OpenAtStart("", "", []string{launch}) })
	e.open("/home")
	e.wait(`!!document.getElementById("home-start") && ` + modelBtn(""))
	st := e.startScreenNow()
	want := startScreenOf{Heading: "Open a model", Title: "Actuarigo", Btn: "No model",
		Start:  []string{"New model… / A blank model in a new folder", "Open model folder… / Choose a folder on this computer"},
		Recent: []string{"Beta / " + beta, "Gone / " + gone + " / Folder not found", "Alpha / " + alpha}}
	if st.Heading != want.Heading || st.Title != want.Title || st.Btn != want.Btn || st.Banners != "" || strings.Join(st.Start, "|") != strings.Join(want.Start, "|") ||
		strings.Join(st.Recent, "|") != strings.Join(want.Recent, "|") || st.Menus || st.Home || st.Search || st.Strip {
		t.Errorf("the start screen:\n%+v\nwant\n%+v (no menus, Home link, search or strip)", st, want)
	}
	// Another page with no model open lands on the start screen.
	e.open("/liabilities/products")
	e.wait(`location.hash === "#/home" && !!document.getElementById("home-start")`)

	// The gone row opens nothing; its × takes it off, and after a reload.
	e.clickSel(`[data-recent="Gone"]`)
	e.clickSel(`[data-recent="Gone"] .kmx`)
	e.wait(`!document.querySelector('[data-recent="Gone"]') && !!document.querySelector('[data-recent="Alpha"]')`)
	e.reload()
	e.wait(`!!document.querySelector('[data-recent="Alpha"]')`)
	if st := e.startScreenNow(); strings.Join(st.Recent, "|") != "Beta / "+beta+"|Alpha / "+alpha {
		t.Errorf("after × and a reload: %q", st.Recent)
	}
	if _, err := os.Stat(beta); err != nil {
		t.Errorf("× touched a folder: %v", err)
	}

	// A recent row opens its model: the menus appear, the title names it.
	e.clickSel(`[data-recent="Alpha"]`)
	e.wait(modelBtn("Alpha") + ` && !!document.querySelector("[data-projection='run']") && document.title === "Alpha — Actuarigo"`)
	st = e.startScreenNowOpen()
	if !st.Menus || !st.Home || !st.Search || !st.Strip {
		t.Errorf("with a model open the top bar shows %+v", st)
	}
	// The model removed on the disk: the next page lands on the start
	// screen.
	os.RemoveAll(alpha)
	e.open("/liabilities/products")
	e.wait(`location.hash === "#/home" && !!document.getElementById("home-start") && document.title === "Actuarigo"`)
	e.noErrors("start screen")
}

// reload reloads the page and waits for it to settle.
func (e *env) reload() {
	e.t.Helper()
	if err := chromedp.Run(e.ctx, chromedp.Reload(), chromedp.WaitReady("#main"), e.settle()); err != nil {
		e.t.Fatalf("reload: %v", err)
	}
}

// startScreenNowOpen is the top bar's visible parts with a model open.
func (e *env) startScreenNowOpen() startScreenOf {
	e.t.Helper()
	var st startScreenOf
	e.js(`(() => { const shown = (id) => { const el = document.getElementById(id); return !!el && getComputedStyle(el).display !== "none"; };
		return {Title: document.title, Menus: shown("menubar"), Home: shown("homelink"), Search: shown("searchbtn"), Strip: shown("strip")}; })()`, &st)
	return st
}

// Restarted with B the last model opened and A in the launch folder:
// neither opens (CL3 item 0, replacing MF's D4). The start screen offers A
// as "Open Alpha" ("In the folder Actuarigo is in") and lists B in Recent,
// A not repeated there; A's row opens it.
func TestStartLastModel(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	alpha := betaModel(t, dir, "Alpha", "run")
	beta := betaModel(t, dir, "Beta", "beta")
	dirs := userDirs{config: filepath.Join(dir, "prefs"), home: dir}
	prefs := filepath.Join(dirs.config, "Actuarigo", "gui.json")
	os.MkdirAll(filepath.Dir(prefs), 0o755)
	raw, _ := json.Marshal(map[string]any{"run_file": filepath.Join(beta, "config", "beta.yaml"), "model": filepath.Join(beta, "config", "projection.yaml"),
		"recent": []string{filepath.Join(beta, "config", "projection.yaml"), filepath.Join(alpha, "config", "projection.yaml")}})
	os.WriteFile(prefs, raw, 0o644)

	e := startServer(t, bin, filepath.Join(alpha, "config"), dirs, nil, func(s *gui.Server) { s.OpenAtStart("", "", []string{alpha}) })
	e.open("/home")
	e.wait(`!!document.getElementById("home-start") && ` + modelBtn(""))
	st := e.startScreenNow()
	if len(st.Start) != 3 || st.Start[2] != "Open Alpha / In the folder Actuarigo is in" || strings.Join(st.Recent, "|") != "Beta / "+beta {
		t.Errorf("the start screen: Start %q, Recent %q", st.Start, st.Recent)
	}
	e.clickSel(`[data-col="start"] [data-start="open-recent"]`)
	e.wait(modelBtn("Alpha") + ` && !!document.querySelector("[data-projection='run']")`)
	e.noErrors("start with a last model")
}
