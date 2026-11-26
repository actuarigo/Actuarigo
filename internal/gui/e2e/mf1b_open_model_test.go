//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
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

// The model menu names the open model and switches to another through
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
	e.wait(modelBtn("testdata") + ` && !!document.querySelector("[data-projection='e2e_run']")`)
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
	e.wait(`location.hash === "#/home" && ` + modelBtn("Beta") + ` && !!document.querySelector("[data-projection='beta']") && !document.querySelector("[data-projection='e2e_run']")`)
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
	e.wait(modelBtn("testdata") + ` && !!document.querySelector("[data-projection='e2e_run']")`)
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

// No model to open (the preferences naming a removed folder, no launch
// folder): Home is the start screen and nothing else, the model button
// "No model".
func TestStartScreen(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	dirs := userDirs{config: filepath.Join(dir, "prefs"), home: dir}
	prefs := filepath.Join(dirs.config, "Actuarigo", "gui.json")
	os.MkdirAll(filepath.Dir(prefs), 0o755)
	gone := betaModel(t, dir, "Gone", "gone")
	raw, _ := json.Marshal(map[string]string{"run_file": filepath.Join(gone, "config", "gone.yaml"), "model": filepath.Join(gone, "config", "projection.yaml")})
	os.WriteFile(prefs, raw, 0o644)
	os.RemoveAll(gone)
	launch := filepath.Join(dir, "launch") // no model here
	os.MkdirAll(launch, 0o755)

	e := startServer(t, bin, filepath.Join(dir, "nothing"), dirs, nil, func(s *gui.Server) { s.OpenAtStart("", []string{launch}) })
	e.open("/home")
	e.wait(`!!document.getElementById("home-start") && ` + modelBtn(""))
	var page struct {
		Cards, Buttons, Banners, Title, Btn string
	}
	e.js(`({Cards: String(document.querySelectorAll("#main .card").length),
		Buttons: [...document.querySelectorAll("#home-start button")].map((b) => b.textContent).join("|"),
		Banners: document.getElementById("banners").textContent,
		Title: document.querySelector("#home-start h2").textContent,
		Btn: document.querySelector("#modelbtn .mname").textContent})`, &page)
	if page.Cards != "1" || page.Buttons != "New model…|Open model folder…" || page.Banners != "" || page.Title != "Open a model" || page.Btn != "No model" {
		t.Errorf("the start screen: %+v", page)
	}
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if strings.Contains(text, "Projections ›") || strings.Contains(text, "no model") {
		t.Errorf("the start screen says %q", text)
	}
	e.noErrors("start screen")
}

// Restarted with B the last model opened and A the launch folder's: B
// opens (D4: the last model beats the launch folder, reversing SPEC_37a);
// A's Recent row opens it from the start screen's menu.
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

	e := startServer(t, bin, filepath.Join(alpha, "config"), dirs, nil, func(s *gui.Server) { s.OpenAtStart("", []string{alpha}) })
	e.open("/home")
	e.wait(modelBtn("Beta") + ` && !!document.querySelector("[data-projection='beta']")`)
	e.modelMenuPick("Alpha")
	e.wait(modelBtn("Alpha") + ` && !!document.querySelector("[data-projection='run']")`)
	e.noErrors("start on the last model")
}
