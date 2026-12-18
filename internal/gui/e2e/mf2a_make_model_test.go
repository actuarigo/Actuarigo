//go:build e2e

package e2e

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

// MF2a: making models (New model…, Save model as…, Make a new model here)
// and the Save and New keys, the window's Open dialog faked as DW4's tests
// do (a server with a Picker is a page in the window).

// mf2aFiles lists dir's files, relative and sorted.
func mf2aFiles(dir string) []string {
	var out []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			r, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(r))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// mf2aStart starts a server on the model whose projection file is proj
// (opened as a model when open, else on the start screen, CL3, with the
// preferences in dir/prefs), in the window (its Open dialog native).
func mf2aStart(t *testing.T, dir, proj string, native *nativePicker, open bool) (*env, *gui.Server) {
	t.Helper()
	var srv *gui.Server
	e := startServer(t, needChrome(t), filepath.Dir(proj), userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		srv = s
		if open {
			s.OpenModel(proj)
		} else {
			s.OpenAtStart("", "", nil)
		}
		if native != nil {
			s.SetPicker(native)
		}
	})
	return e, srv
}

// fillModelDialog waits for New model's or Save model as's dialog, picks
// Where through Choose… (the window's dialog answering where) and types
// the name, then Create.
func (e *env) fillModelDialog(native *nativePicker, name, where string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("dialog #model-dialog")`)
	native.answer(where)
	e.clickSel("#model-where-choose")
	e.wait(`document.getElementById("model-where").value === ` + jsq(where))
	e.typeIn("#model-name", name)
	e.click("dialog .dfoot", "Create")
}

// New model… makes a model of one file and opens it on Home ("Add your
// first product", no projection, the menu naming it, the title too);
// started again, the start screen lists it first in Recent and its row
// opens it (CL3), its file byte for byte emptyModelFile (D2). A
// product added and saved: the model file holds that line and nothing else
// new, and still no run file (D6).
func TestNewModel(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "Start", "config")
	os.MkdirAll(cfg, 0o755)
	os.WriteFile(filepath.Join(cfg, "projection.yaml"), []byte(emptyModel(t)), 0o644)
	native := &nativePicker{}
	e, _ := mf2aStart(t, dir, filepath.Join(cfg, "projection.yaml"), native, true)
	where := filepath.Join(dir, "models")
	os.MkdirAll(where, 0o755)

	e.open("/home")
	e.wait(modelBtn("Start"))
	e.modelMenuPick("New model…")
	e.wait(`!!document.querySelector("dialog #model-dialog")`)
	var start struct{ Name, Where, Title string }
	e.js(`({Name: document.getElementById("model-name").value, Where: document.getElementById("model-where").value, Title: document.querySelector("dialog h2").textContent})`, &start)
	if start.Name != "" || start.Where != dir || start.Title != "New model" {
		t.Errorf("New model's dialog starts %+v, want no name, Where the model's folder's parent %s", start, dir)
	}
	e.fillModelDialog(native, "Fresh", where)
	e.wait(`location.hash === "#/home" && ` + modelBtn("Fresh") + ` && !!document.getElementById("home-first-product") && !document.querySelector("[data-projection]") && document.title === "Fresh — Actuarigo"`)
	fresh := filepath.Join(where, "Fresh")
	model := filepath.Join(fresh, "config", "projection.yaml")
	want := strings.Replace(emptyModel(t), `"fixture"`, `"e2e"`, 1)
	if got := strings.Join(mf2aFiles(fresh), "|"); got != "config/projection.yaml" {
		t.Errorf("the new model's folder holds %s", got)
	}
	if raw, _ := os.ReadFile(model); string(raw) != want {
		t.Errorf("the new model's file:\n%s\nwant\n%s", raw, want)
	}
	var st struct {
		Projection string `json:"projection"`
	}
	e.js(apiGet("/api/state"), &st)
	if st.Projection != model {
		t.Errorf("the open model is %s, want %s", st.Projection, model)
	}
	e.noErrors("New model")

	// Started again: the start screen, the new model first in Recent; its
	// row opens it, still with no projection.
	r, _ := mf2aStart(t, dir, filepath.Join(cfg, "projection.yaml"), nil, false)
	r.open("/home")
	r.wait(`!!document.getElementById("home-start") && document.querySelector('[data-col="recent"] [data-recent]').dataset.recent === "Fresh"`)
	r.clickSel(`[data-col="recent"] [data-recent="Fresh"]`)
	r.wait(modelBtn("Fresh") + ` && !!document.getElementById("home-first-product") && !document.querySelector("[data-projection]")`)
	if raw, _ := os.ReadFile(model); string(raw) != want {
		t.Errorf("after a restart the model's file:\n%s", raw)
	}

	// A product, blank, then the product page saved and the page reloaded.
	r.newProduct("term", "t1")
	r.open("/product/t1")
	r.wait(`!!document.getElementById("btnSave")`)
	r.js(clickSave, nil)
	r.open("/liabilities/products")
	r.wait(`document.getElementById("main").textContent.includes("t1")`)
	raw, _ := os.ReadFile(model)
	text := string(raw)
	if !strings.HasPrefix(text, "format_version: 2\ncreated_with: \"e2e\"\n") || !strings.Contains(text, "name: t1") ||
		strings.Contains(text, "valuation_date") || strings.Contains(text, "horizon_years") || strings.Contains(text, "scenarios") || strings.Contains(text, "lines_of_business: []") {
		t.Errorf("the model file after a product:\n%s", text)
	}
	if got := runFilesIn(filepath.Join(fresh, "config")); len(got) > 0 {
		t.Errorf("a run file was written: %v", got)
	}
	r.noErrors("the new model")
}

// Save model as… on a model with a projection, an output folder, a store
// and a link outside: the copy has no output folder and no store, the
// files not copied are listed once, the copy opens, and a run of it
// writes inside the copy only.
func TestSaveModelAs(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "Pricing")
	cfg := filepath.Join(src, "config")
	os.MkdirAll(filepath.Join(src, "output", "base", "old"), 0o755)
	os.WriteFile(filepath.Join(src, "output", "base", "old", "summary.csv"), []byte("a\n"), 0o644)
	os.MkdirAll(filepath.Join(cfg, "store"), 0o755)
	os.WriteFile(filepath.Join(cfg, "store", "blob"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(cfg, "projection.yaml"), []byte(emptyModel(t)), 0o644)
	os.WriteFile(filepath.Join(cfg, "base.yaml"), []byte("projection: projection.yaml\nnonforfeiture: none\nfinancials: none\nout: ../output/base\n"), 0o644)
	shared := filepath.Join(dir, "shared", "lapse.csv")
	os.MkdirAll(filepath.Dir(shared), 0o755)
	os.WriteFile(shared, []byte("year,rate\n"), 0o644)
	os.WriteFile(filepath.Join(cfg, "notes.yaml"), []byte("lapse_table: ../../shared/lapse.csv\n"), 0o644)
	native := &nativePicker{}
	var srv *gui.Server
	e := startServer(t, needChrome(t), cfg, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		srv = s
		s.OpenRunFile(filepath.Join(cfg, "base.yaml"))
		s.SetPicker(native)
	})
	where := filepath.Join(dir, "copies")
	os.MkdirAll(where, 0o755)

	e.open("/home")
	e.wait(modelBtn("Pricing") + ` && !!document.querySelector("[data-projection='base']")`)
	e.modelMenuPick("Save model as…")
	e.wait(`!!document.querySelector("dialog #model-dialog")`)
	var start struct{ Name, Where, Title string }
	e.js(`({Name: document.getElementById("model-name").value, Where: document.getElementById("model-where").value, Title: document.querySelector("dialog h2").textContent})`, &start)
	if start.Name != "Pricing copy" || start.Where != dir || start.Title != "Save model as" {
		t.Errorf("Save model as's dialog starts %+v", start)
	}
	e.fillModelDialog(native, "Pricing copy", where)
	e.wait(`!!document.getElementById("outside-files")`)
	var listed string
	e.js(`document.getElementById("outside-files").textContent`, &listed)
	if listed != "These files were not copied. The new model still reads them where they are:"+shared {
		t.Errorf("the files not copied: %q", listed)
	}
	e.click("dialog .dfoot", "OK")
	copyDir := filepath.Join(where, "Pricing copy")
	e.wait(`location.hash === "#/home" && ` + modelBtn("Pricing copy") + ` && !!document.querySelector("[data-projection='base']")`)
	if got, want := srv.RunFile(), filepath.Join(copyDir, "config", "base.yaml"); got != want {
		t.Errorf("open on %s, want the copy's %s", got, want)
	}
	if got := strings.Join(mf2aFiles(copyDir), "|"); got != "config/base.yaml|config/notes.yaml|config/projection.yaml" {
		t.Errorf("the copy holds %s", got)
	}
	if raw, _ := os.ReadFile(filepath.Join(copyDir, "config", "notes.yaml")); string(raw) != "lapse_table: "+shared+"\n" {
		t.Errorf("the copy's link outside: %s", raw)
	}

	// A run of the copy: its output in the copy, the original's untouched.
	e.open("/projection/base")
	e.wait(`!!document.getElementById("proj-run")`)
	e.clickSel("#proj-run")
	e.wait(`!document.querySelector("[data-stop]") && /nothing to project/.test(document.getElementById("runpanel-log") ? document.getElementById("runpanel-log").textContent : "") || (() => { const b = document.getElementById("runpanel-toggle"); if (b && b.getAttribute("aria-expanded") !== "true") b.click(); return false; })()`)
	// The log can show the sentence a moment before the run has written its
	// manifest: wait for the file rather than read it at once.
	manifest := filepath.Join(copyDir, "output", "base", "run_manifest.yaml")
	var statErr error
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if _, statErr = os.Stat(manifest); statErr == nil || time.Now().After(deadline) {
			break
		}
	}
	if statErr != nil {
		t.Errorf("the copy's run output: %v", statErr)
	}
	if got := strings.Join(mf2aFiles(filepath.Join(src, "output")), "|"); got != "base/old/summary.csv" {
		t.Errorf("the original's outputs: %s", got)
	}
	e.noErrors("Save model as")
}

// Save model as opens a usable copy even when the completed run wrote
// beside the configuration, and does not bring its run record along.
func TestSaveModelAsWithMixedOutput(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "Mixed", "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(cfg, "projection.yaml")
	run := filepath.Join(cfg, "run.yaml")
	for path, contents := range map[string]string{
		proj: emptyModel(t),
		run:  "projection: projection.yaml\nout: .\nnonforfeiture: none\nfinancials: none\n",
		filepath.Join(cfg, "scenario_summary.csv"): "year,rate\n1,0.05\n",
	} {
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	opt := rf.Options(run)
	opt.Log = io.Discard
	if err := runner.Run(context.Background(), opt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cfg, runner.ManifestFile)); err != nil {
		t.Fatal(err)
	}

	native := &nativePicker{}
	e, srv := mf2aStart(t, dir, proj, native, true)
	e.open("/home")
	e.wait(modelBtn("Mixed"))
	e.modelMenuPick("Save model as…")
	where := filepath.Join(dir, "copies")
	if err := os.MkdirAll(where, 0o755); err != nil {
		t.Fatal(err)
	}
	e.fillModelDialog(native, "Mixed copy", where)
	e.wait(modelBtn("Mixed copy") + ` && !!document.querySelector("[data-projection='run']")`)
	copyDir := filepath.Join(where, "Mixed copy")
	if got, want := srv.RunFile(), filepath.Join(copyDir, "config", "run.yaml"); got != want {
		t.Errorf("open on %s, want %s", got, want)
	}
	cfgCopy := filepath.Join(copyDir, "config")
	for _, name := range []string{"projection.yaml", "run.yaml", "scenario_summary.csv"} {
		if _, err := os.Stat(filepath.Join(cfgCopy, name)); err != nil {
			t.Errorf("copy is missing %s: %v", name, err)
		}
	}
	for _, name := range []string{runner.ManifestFile, "run_inputs.csv", "aggregate_cashflows.csv", "aggregate_summary.csv"} {
		if _, err := os.Stat(filepath.Join(cfgCopy, name)); !os.IsNotExist(err) {
			t.Errorf("run record %s should not be copied: %v", name, err)
		}
	}
	e.noErrors("Save model as with mixed output")
}

// Make a new model here, from a folder with no model: New model's dialog,
// Where that folder, Name blank.
func TestMakeNewModelHere(t *testing.T) {
	native := &nativePicker{}
	e := newEnvSetUp(t, e2eProjection, nil, func(s *gui.Server) { s.SetPicker(native) })
	empty := filepath.Join(filepath.Dir(e.td), "Empty")
	os.MkdirAll(empty, 0o755)
	e.open("/home")
	native.answer(empty)
	e.modelMenuPick("Open model folder…")
	e.wait(`!!document.getElementById("not-model")`)
	e.click("dialog .dfoot", "Make a new model here")
	e.wait(`!!document.querySelector("dialog #model-dialog")`)
	var got struct{ Name, Where string }
	e.js(`({Name: document.getElementById("model-name").value, Where: document.getElementById("model-where").value})`, &got)
	if got.Name != "" || got.Where != empty {
		t.Errorf("Make a new model here: %+v, want Where %s", got, empty)
	}
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)
	e.noErrors("Make a new model here")
}

// modKey presses key with the platform's command key (Cmd on a Mac
// runner, else Ctrl), as a person does.
func (e *env) modKey(key string) {
	e.t.Helper()
	mod := input.ModifierCtrl
	if runtime.GOOS == "darwin" {
		mod = input.ModifierMeta
	}
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent(key, chromedp.KeyModifiers(mod))); err != nil {
		e.t.Fatal(err)
	}
}

// countSaves starts counting the page's saves (POST /api/doc) in
// window.__saves.
const countSaves = `(() => { if (!window.__f) { window.__f = window.fetch; window.fetch = function (url, o) { if (String(url).split("?")[0] === "/api/doc" && o && o.method === "POST") window.__saves++; return window.__f.apply(this, arguments); }; } window.__saves = 0; return true; })()`

// The keys. On a product page with a change, the Save key saves it once and
// the page is no longer unsaved; with no change nothing is sent. In the
// window the New key opens New model's dialog. The Mac's File menu, faked:
// it runs Save only when the page left the key alone (WKWebView's real
// order: the page sees the key first and the menu gives way to a prevented
// press), and a menu that runs Save and then passes the key on (the order
// the spec's overview first assumed) still saves once.
func TestSaveAndNewKeys(t *testing.T) {
	native := &nativePicker{}
	e := newEnvSetUp(t, e2eProjection, nil, func(s *gui.Server) { s.SetPicker(native) })
	saves := func() int {
		var n int
		e.quietPage()
		e.js(`window.__saves`, &n)
		return n
	}
	change := func(v string) {
		e.open("/product/term?s=field-discount_rate")
		e.wait(`!!document.querySelector("#field-discount_rate input")`)
		e.js(countSaves, nil)
		e.typeIn(`#field-discount_rate input`, v)
		e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	}
	// A fake File menu: Save when the page did not prevent the key.
	e.js(`window.addEventListener("keydown", (ev) => { if ((ev.metaKey || ev.ctrlKey) && ev.key === "s" && !ev.defaultPrevented) import("/shell.js").then((m) => m.shell.menuAction("save")); }), true`, nil)

	change("0.031")
	e.modKey("s")
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if n := saves(); n != 1 {
		t.Errorf("the Save key saved %d times, want once", n)
	}

	// Nothing to save: nothing sent.
	e.js(countSaves, nil)
	e.modKey("s")
	if n := saves(); n != 0 {
		t.Errorf("the Save key with nothing to save sent %d saves", n)
	}

	// The menu's own Save (a click), then the key passed on: once.
	change("0.032")
	e.js(`import("/shell.js").then((m) => { m.shell.menuAction("save"); return true; })`, nil)
	e.modKey("s")
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if n := saves(); n != 1 {
		t.Errorf("menuAction then the key saved %d times, want once", n)
	}

	// The New key in the window: New model's dialog.
	e.open("/home")
	e.wait(modelBtn("testdata"))
	e.modKey("n")
	e.wait(`!!document.querySelector("dialog #model-dialog") && document.querySelector("dialog h2").textContent === "New model"`)
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)

	// Keyboard shortcuts lists both keys.
	e.open("/help/shortcuts")
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	for _, want := range []string{"Save the page", "New model…"} {
		if !strings.Contains(text, want) {
			t.Errorf("Keyboard shortcuts lacks %q", want)
		}
	}
	e.noErrors("the keys")
}

// In a browser tab (no window) the New key is left to the browser: no
// dialog, the press not prevented.
func TestNewKeyInBrowser(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.wait(modelBtn("testdata"))
	e.js(`window.addEventListener("keydown", (ev) => { if (ev.key === "n") window.__nPrevented = ev.defaultPrevented; }), true`, nil)
	e.modKey("n")
	e.quietPage()
	var got struct {
		Dialog    bool
		Prevented bool
	}
	e.js(`({Dialog: !!document.querySelector("dialog"), Prevented: window.__nPrevented === true})`, &got)
	if got.Dialog || got.Prevented {
		t.Errorf("the New key in a browser: %+v", got)
	}
	e.noErrors("the New key in a browser")
}
