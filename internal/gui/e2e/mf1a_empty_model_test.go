//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// mf1aModel writes a model folder (<dir>/model/config/projection.yaml,
// holding text) and starts a server on it, opened as a model (no run file
// named), its preferences in <dir>/prefs. It returns the env, dir and the
// config folder.
func mf1aModel(t *testing.T, text string) (*env, string, string) {
	t.Helper()
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "model", "config")
	os.MkdirAll(cfg, 0o755)
	if err := os.WriteFile(filepath.Join(cfg, "projection.yaml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return mf1aStart(t, bin, dir, cfg, true), dir, cfg
}

// mf1aStart starts a server on dir's model: opened as a model when open,
// else as a person starting the app again finds it (the preferences).
func mf1aStart(t *testing.T, bin, dir, cfg string, open bool) *env {
	t.Helper()
	return startServer(t, bin, cfg, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		if open {
			s.OpenModel(filepath.Join(cfg, "projection.yaml"))
		}
	})
}

// emptyModel is the canonical empty model's text (the fixture, written
// from gui's emptyModelFile): no date, no horizon, no products.
func emptyModel(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("../../..", "testdata", "gui", "empty_model", "config", "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// badText says what of NaN, undefined, the zero date or a place-holder
// projection name the page's text shows ("" for none).
const badText = `(() => { const t = document.body.innerText; return ["NaN", "undefined", "0001-01-01", "run.yaml"].filter((w) => t.includes(w)).join(", ") + ([...document.querySelectorAll("body *")].some((x) => !x.children.length && /^run(_\d+)?$/.test(x.textContent.trim())) || /(^|›)run(_\d+)?(›|$)/.test(document.getElementById("crumbs")?.textContent || "") ? " a projection named run" : ""); })()`

// clickSave presses the page's Save when it offers one (nothing to save:
// it does nothing).
const clickSave = `(() => { const b = document.getElementById("btnSave"); if (b && !b.disabled && b.offsetParent) b.click(); return true; })()`

// apiGet is a page expression: the API's answer at path, as JSON.
func apiGet(path string) string {
	return `fetch(` + jsString(path) + `, {headers: {"X-Token": new URLSearchParams(location.search).get("t")}}).then((r) => r.json())`
}

var runFileMark = regexp.MustCompile(`(?m)^projection:`)

// runFilesIn are the run files in the model's folder and its projections/
// folder.
func runFilesIn(cfg string) []string {
	var out []string
	for _, d := range []string{cfg, filepath.Join(cfg, "projections")} {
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

// The "run" never comes back (MF1a, D6): on a model with one projection,
// removed, none of the actions that once wrote a run file back does.
func TestMF1aRunNeverComesBack(t *testing.T) {
	e, dir, cfg := mf1aModel(t, emptyModel(t))
	check := func(step string) {
		t.Helper()
		e.quietPage()
		if got := runFilesIn(cfg); len(got) > 0 {
			t.Errorf("%s wrote a run file: %v", step, got)
			for _, p := range got {
				raw, _ := os.ReadFile(p)
				t.Logf("%s:\n%s", p, raw)
				os.Remove(p)
			}
		}
	}
	// One projection, added on Home; then removed.
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-projection")`)
	e.js(`document.getElementById("home-new-projection").click()`, nil)
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "p1")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/p1"`)
	if got := runFilesIn(cfg); len(got) != 1 {
		t.Fatalf("Add a projection: %v", got)
	}
	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='p1']")`)
	e.rowAct("p1", "remove")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog .dfoot", "Remove")
	e.wait(`document.querySelectorAll("article.hrow").length === 0`)
	check("removing the last projection")

	// A product, blank.
	e.newProduct("term", "t1")
	check("New product (blank)")

	// A product page saved.
	e.open("/product/t1?s=field-lapse.rates_by_policy_year")
	e.wait(`!!document.querySelector("[id='field-lapse.rates_by_policy_year']")`)
	e.pasteList("[id='field-lapse.rates_by_policy_year']", "0.02")
	var saved bool
	e.js(saveClick, &saved)
	check("saving a product page")

	// Sensitivities opened, and a new one made and saved.
	e.open("/sensitivities/all")
	check("opening Sensitivities")
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	e.typeIn("#sensName", "s1")
	e.click("#main", "Create")
	e.wait(`location.hash.startsWith("#/sensitivity/s1")`)
	check("New sensitivity")

	// Structure › Entities: an entity added and saved.
	e.open("/structure/entities")
	e.wait(`!!document.getElementById("add-entity")`)
	e.clickSel("#add-entity")
	e.wait(`!!document.querySelector("dialog input[aria-label='Name']")`)
	e.typeIn(`dialog input[aria-label='Name']`, "life")
	e.click("dialog .dfoot", "Add")
	e.wait(`!document.querySelector('#unsaved').classList.contains('hidden')`)
	e.act(`(()=>{document.querySelector('#btnSave').click();return true})()`)
	e.wait(quiet + ` && document.querySelector('#unsaved').classList.contains('hidden')`)
	check("saving Structure › Entities")

	// Structure › Mapping: opened (a blank product, with no in-force
	// file, has no row to move).
	e.open("/structure/mapping")
	check("opening Structure › Mapping")

	// New valuation, created.
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.js(`document.querySelectorAll(".toast").forEach((x) => x.remove())`, nil)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] #new-valuation-name') || !!document.querySelector(".toast")`)
	var toastText string
	e.js(`(document.querySelector(".toast") || {}).textContent || ""`, &toastText)
	if toastText != "" {
		t.Logf("New valuation refused: %s", toastText) // a model that does not load: nothing made
	} else {
		e.js(`(() => { const d = document.querySelector("#new-valuation-date"); if (d && !d.value) { d.value = "2026-01-31"; d.dispatchEvent(new Event("input")); d.dispatchEvent(new Event("change")); } return true; })()`, nil)
		e.click("dialog", "Create")
		e.wait(`!document.querySelector('dialog[open][aria-label="New valuation"]') || /valuation/.test(location.hash)`)
	}
	check("New valuation")

	// The projection page, with no projection: Home.
	e.open("/projection")
	e.wait(`location.hash === "#/home"`)
	check("opening the projection page")

	// Quit and start again: the preferences reopen the model.
	r := mf1aStart(t, needChrome(t), dir, cfg, false)
	r.open("/home")
	r.wait(`!!document.getElementById("home-new-projection")`)
	var rows int
	r.js(`document.querySelectorAll("article.hrow").length`, &rows)
	if rows != 0 {
		t.Errorf("after a restart, Home has %d projection rows", rows)
	}
	check("starting again")
}

// The empty model (the fixture: no date, no horizon, no products) opens on
// Home with "Add your first product" and Add a projection, no projection
// row and no "run" anywhere; every top-bar menu's pages draw with no page
// error and no NaN, undefined or zero date; Save on each with nothing
// changed leaves the model file byte for byte as it was; New valuation's
// dialog opens and cancels.
func TestMF1aEmptyModelPages(t *testing.T) {
	text := emptyModel(t)
	e, _, cfg := mf1aModel(t, text)
	model := filepath.Join(cfg, "projection.yaml")
	e.open("")
	e.wait(`location.hash === "#/home" && !!document.getElementById("home-first-product") && !!document.getElementById("home-new-projection")`)
	var got struct {
		Rows, NoProj int
		New, Bad     string
	}
	e.js(`({Rows: document.querySelectorAll("article.hrow, [data-projection]").length, NoProj: document.querySelectorAll("#home-no-projections").length,
		New: document.getElementById("home-new-projection").textContent.trim(), Bad: `+badText+`})`, &got)
	if got.Rows != 0 || got.NoProj != 0 || got.New != "Add a projection" || got.Bad != "" {
		t.Errorf("Home on the empty model: %+v", got)
	}
	e.noErrors("Home")

	var routes []string
	e.js(apiGet("/api/state")+`.then((st) => st.menus.filter((m) => !m.unlisted).flatMap((m) => m.items.map((i) => i.id)))`, &routes)
	if len(routes) < 5 {
		t.Fatalf("the menus' pages: %v", routes)
	}
	t.Logf("the menus' pages: %v", routes)
	for _, r := range routes {
		e.open("/" + r)
		var bad string
		e.js(badText, &bad)
		if bad != "" {
			t.Errorf("#/%s shows %s", r, bad)
		}
		e.noErrors("#/" + r)
		e.js(clickSave, nil)
		e.quietPage()
		if now, _ := os.ReadFile(model); string(now) != text {
			t.Fatalf("Save on #/%s changed the model:\n%s", r, now)
		}
		if got := runFilesIn(cfg); len(got) > 0 {
			t.Fatalf("#/%s wrote a run file: %v", r, got)
		}
	}

	// New valuation's dialog, opened and canceled.
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.js(`document.querySelectorAll(".toast").forEach((x) => x.remove())`, nil)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"]') || !!document.querySelector(".toast")`)
	var bad string
	e.js(badText, &bad)
	if bad != "" {
		t.Errorf("New valuation shows %s", bad)
	}
	e.js(`(() => { const b = [...document.querySelectorAll("dialog .dfoot button")].find((x) => x.textContent === "Cancel"); if (b) b.click(); return true; })()`, nil)
	e.noErrors("New valuation")
	if now, _ := os.ReadFile(model); string(now) != text {
		t.Fatalf("New valuation changed the model:\n%s", now)
	}
}

// A projection added to the empty model runs: it finishes, and its log
// says there is nothing to project. Its page shows the date and horizon
// blank with no error; a date set, saved, cleared and saved leaves the
// model file as it was.
func TestMF1aEmptyModelRun(t *testing.T) {
	text := emptyModel(t)
	e, dir, cfg := mf1aModel(t, text)
	model := filepath.Join(cfg, "projection.yaml")
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-projection")`)
	e.js(`document.getElementById("home-new-projection").click()`, nil)
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "p1")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/p1" && !!document.getElementById("proj-readback")`)
	e.projGo("dates")
	e.wait(`!!document.querySelector("#field-valuation_date input") && !!document.querySelector("#field-horizon_years input")`)
	var f struct {
		Date, Years, Bad, Errors string
	}
	e.js(`({Date: document.querySelector("#field-valuation_date input").value, Years: document.querySelector("#field-horizon_years input").value, Bad: `+badText+`,
		Errors: [...document.querySelectorAll(".banner.bad, .err, .field .error")].map((x) => x.textContent).join(" | ")})`, &f)
	if f.Date != "" || f.Years != "" || f.Bad != "" || f.Errors != "" {
		t.Errorf("the projection page on the empty model: %+v", f)
	}
	e.noErrors("the projection page")

	// Run: it finishes, and its log says why nothing was projected.
	e.projGo("summary")
	e.clickSel("#proj-run")
	e.wait(`!document.querySelector("[data-stop]") && /nothing to project/.test(document.getElementById("runpanel-log") ? document.getElementById("runpanel-log").textContent : "") || (() => { const b = document.getElementById("runpanel-toggle"); if (b && b.getAttribute("aria-expanded") !== "true") b.click(); return false; })()`)
	var st struct {
		Running bool   `json:"running"`
		Error   string `json:"error"`
	}
	e.js(apiGet("/api/run/status"), &st)
	if st.Running || st.Error != "" {
		t.Errorf("the run: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "model", "output", "p1", "run_manifest.yaml")); err != nil {
		t.Errorf("the run's output: %v", err)
	}
	e.noErrors("the run")
	if now, _ := os.ReadFile(model); string(now) != text {
		t.Fatalf("the run changed the model:\n%s", now)
	}

	// The date set and saved, then cleared and saved: the file as it was.
	e.projGo("dates")
	e.typeIn("#field-valuation_date input", "2026-01-31")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the date did not save")
	}
	e.projectionSection("p1", "dates")
	e.wait(`document.querySelector("#field-valuation_date input")?.value === "2026-01-31"`)
	e.typeIn("#field-valuation_date input", "")
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the cleared date did not save")
	}
	if now, _ := os.ReadFile(model); string(now) != text {
		t.Errorf("the model after a date set and cleared:\n%s", now)
	}
	// p1's own file stays (every projection has one), with no date left.
	if raw, _ := os.ReadFile(filepath.Join(cfg, "projections", "p1.projection.yaml")); strings.Contains(string(raw), "valuation_date") {
		t.Errorf("p1's own projection file keeps a date after it was cleared:\n%s", raw)
	}
	e.projectionSection("p1", "dates")
	e.wait(`document.querySelector("#field-valuation_date input")?.value === ""`)
	e.noErrors("the date cleared")
}
