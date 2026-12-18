//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// currentProjection is the server's current projection (no page shows it).
func (e *env) currentProjection() string {
	e.t.Helper()
	var s string
	e.js(`fetch("/api/projections", { headers: { "X-Token": new URLSearchParams(location.search).get("t") || "" } }).then((r) => r.json()).then((l) => (l.projections.find((p) => p.current) || {}).name || "")`, &s)
	return s
}

// rowMenu opens a Home row's ⋯ menu with a click (as a person does: a
// click made by a key or by script is the keys' to handle).
func (e *env) rowMenu(name string) {
	e.t.Helper()
	sel := fmt.Sprintf(`[data-more=%q]`, name)
	open := `document.querySelector('` + sel + `').getAttribute("aria-expanded") === "true"`
	// Home draws its rows again after a change it hears of (a duplicate,
	// a rename): a click on the row drawn before is lost, so click again.
	for try := 0; try < 5; try++ {
		e.wait(`!!document.querySelector('` + sel + `')`)
		e.js(`document.querySelector('`+sel+`').scrollIntoView({ block: "center" })`, nil)
		x, y := e.center(sel)
		if err := chromedp.Run(e.ctx, chromedp.MouseClickXY(x, y)); err != nil {
			e.t.Fatal(err)
		}
		var ok bool
		e.js(`new Promise(r => { const t0 = Date.now(); const f = () => (`+open+`) ? r(true) : Date.now() - t0 > 1500 ? r(false) : setTimeout(f, 50); f(); })`, &ok)
		if ok {
			return
		}
	}
	e.wait(open)
}

// rowAct opens a Home row's ⋯ menu and chooses an item (data-act: open,
// duplicate, rename, remove).
func (e *env) rowAct(name, act string) {
	e.t.Helper()
	e.rowMenu(name)
	e.clickSel(fmt.Sprintf(`article[data-projection=%q] .hmenu [data-act=%q]`, name, act))
}

// rowActs are the items of a Home row's ⋯ menu.
func (e *env) rowActs(name string) []string {
	var acts []string
	e.js(fmt.Sprintf(`[...document.querySelectorAll('article[data-projection=%q] .hmenu [role=menuitem]')].map((a) => a.dataset.act)`, name), &acts)
	return acts
}

// Projections: Home's New projection "p2" with fda and spia becomes current
// and opens its page, which ticks only those two and Run projects only them into out/p2. Its
// own file starts with e2e_run's dates; its valuation date changed is its
// own (e2e_run keeps its own; the model's file is untouched). Opening another projection's page with
// unsaved changes asks to save. A line's reserves set on its product page are in
// the model, seen from both projections. All runs names the projection of
// each folder and Latest run follows the projection last opened. Remove
// keeps the output.
func TestProjections(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\nlines: [preneed, term]\n"), 0o644)
	modelBefore, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))

	// Home: the one there is.
	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='e2e_run'] [data-product='term']")`)
	var text string
	e.js(`document.querySelector("article[data-projection='e2e_run']").textContent`, &text)
	if !strings.Contains(text, "2026-01-31") || !strings.Contains(text, "preneed") || !strings.Contains(text, "term") {
		t.Errorf("the e2e_run row: %q", text)
	}

	// New projection p2: fda and spia.
	e.clickSel("#home-new-projection")
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "p2")
	e.js(`(() => { for (const b of document.querySelectorAll("dialog #new-lines input")) if (b.checked !== ["fda", "spia"].includes(b.getAttribute("aria-label"))) b.click(); return true; })()`, nil)
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/p2" && !!document.getElementById("proj-readback")`)
	e.projGo("liabilities")
	e.wait(`!!document.querySelector("input[aria-label='Include fda']")`)
	var crumbs string
	e.js(`document.getElementById("crumbs").textContent`, &crumbs)
	if !strings.HasPrefix(crumbs, "Home›p2") {
		t.Errorf("the crumbs show %q after creating p2", crumbs)
	}
	var ticked []string
	e.js(`[...document.querySelectorAll("#scope-lines input[aria-label^='Include ']")].filter((b) => b.checked).map((b) => b.getAttribute("aria-label").slice(8))`, &ticked)
	if strings.Join(ticked, " ") != "spia fda" {
		t.Errorf("the page ticks %v, want fda and spia", ticked)
	}
	p2 := filepath.Join(e.td, "projections", "p2.yaml")
	rf, err := runner.LoadRunFile(p2)
	if err != nil || rf.Projection != "p2.projection.yaml" || strings.Join(rf.Lines, ",") != "spia,fda" {
		t.Fatalf("p2's run file: %+v %v", rf, err)
	}
	// p2's own file starts with the dates of e2e_run, which it was made from.
	if raw, _ := os.ReadFile(filepath.Join(e.td, "projections", "p2.projection.yaml")); string(raw) != "extends: ../e2e_projection.yaml\nvaluation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n" {
		t.Errorf("p2's own file after New projection:\n%s", raw)
	}
	if after, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml")); string(after) != string(modelBefore) {
		t.Error("creating a projection changed the model")
	}

	// Run p2: only its lines, into out/p2.
	p2out := filepath.Join(out, "p2")
	e.runFromPage(p2out)
	var dirs []string
	des, _ := os.ReadDir(p2out)
	for _, de := range des {
		if de.IsDir() {
			dirs = append(dirs, de.Name())
		}
	}
	if strings.Join(dirs, " ") != "fda spia" { // sorted
		t.Errorf("p2's run wrote %v", dirs)
	}

	// p2's own valuation date: a plain field; "run" keeps its own.
	e.open("/projections/settings?s=dates")
	e.typeIn(`#field-valuation_date input`, "2026-06-30")
	var saved bool
	e.js(saveClick, &saved)
	own := filepath.Join(e.td, "projections", "p2.projection.yaml")
	if raw, err := os.ReadFile(own); err != nil || !regexp.MustCompile(`(?m)^valuation_date: "?2026-06-30"?$`).Match(raw) {
		t.Fatalf("p2's own projection file: %s %v", raw, err)
	}
	if after, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml")); string(after) != string(modelBefore) {
		t.Error("p2's valuation date changed the model")
	}
	e.open("/projections/settings?s=dates")
	e.wait(`!!document.querySelector("#dates-card #field-valuation_date input")`)
	var dates string
	e.js(`document.getElementById("dates-card").textContent`, &dates)
	if regexp.MustCompile(`(?i)inherit|only this projection|Use [^ ]+'s`).MatchString(dates) || strings.Contains(dates, "e2e_run") {
		t.Errorf("the Dates card names another projection: %q", dates)
	}
	e.open("/projection/e2e_run/dates")
	e.wait(`document.getElementById("crumbs").textContent.startsWith("Home›e2e_run") && !!document.querySelector("#field-valuation_date input")`)
	var date string
	e.js(`document.querySelector("#field-valuation_date input").value`, &date)
	if date != "2026-01-31" {
		t.Errorf("e2e_run's valuation date %q, want its own", date)
	}
	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='p2']")`)
	e.js(`document.querySelector("article[data-projection='p2']").textContent`, &text)
	if !strings.Contains(text, "Valued 2026-06-30") {
		t.Errorf("the p2 row: %q", text)
	}

	// Opening another projection with unsaved changes asks to save;
	// Cancel stays.
	e.open("/projections/settings?s=dates")
	e.wait(`!!document.querySelector("#main input[aria-label='Projection horizon']")`)
	e.typeIn(`#main input[aria-label='Projection horizon']`, "45")
	e.js(`location.hash = "#/projection/p2"`, nil)
	e.wait(`!!document.querySelector("dialog") && /Save changes to e2e_run\?/.test(document.querySelector("dialog").textContent)`)
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)
	e.js(`location.hash + " " + document.getElementById("crumbs").textContent`, &crumbs)
	if !strings.HasPrefix(crumbs, "#/projection") || !strings.Contains(crumbs, " Home›e2e_run") {
		t.Errorf("after Cancel: %q", crumbs)
	}
	e.noErrors("new projection")
}

// The rest of TestProjections, on a projection made through the endpoint:
// its own date as a plain field, a line's own reserves on its product page, All
// runs' Projection column, Latest run following the projection last
// opened, Remove from Home's ⋯ menu.
func TestProjectionsRevertProductRemove(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\nlines: [preneed, term]\n"), 0o644)
	os.MkdirAll(filepath.Join(e.td, "projections"), 0o755)
	p2 := filepath.Join(e.td, "projections", "p2.yaml")
	own := filepath.Join(e.td, "projections", "p2.projection.yaml")
	os.WriteFile(p2, []byte("projection: p2.projection.yaml\nnonforfeiture: none\nfinancials: ../financials.yaml\nout: "+filepath.Join(out, "p2")+"\nlines: [term]\n"), 0o644)
	os.WriteFile(own, []byte("extends: ../e2e_projection.yaml\nvaluation_date: 2026-06-30\n"), 0o644)

	// p2's date is its own, a plain field: nothing to take from e2e_run.
	e.open("/projection/p2/dates")
	e.wait(`!!document.querySelector("#field-valuation_date input")`)
	var date string
	var revert bool
	e.js(`document.querySelector("#field-valuation_date input").value`, &date)
	e.js(`!!document.querySelector("#dates-card [data-revert]")`, &revert)
	if date != "2026-06-30" || revert {
		t.Errorf("p2's date shows %q, a revert control %v", date, revert)
	}
	if rf, _ := runner.LoadRunFile(p2); rf.Projection != "p2.projection.yaml" {
		t.Errorf("p2's projection: %q", rf.Projection)
	}

	// Term's own reserve method: a key of the model's line, edited as text
	// (SPEC_E2c: no Valuation and run on the product page, and the
	// own-basis note does not name it); neither projection has a reserves
	// row (PJ1b: the method is the product's).
	model := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(model)
	if !strings.Contains(string(raw), "assumptions: liability_assumptions_term.yaml, reserve_method: pv_cash_flows}") {
		t.Fatal("the term line with its reserve method not found in the model")
	}
	e.open("/product/term?s=field-line")
	e.wait(`!!document.querySelector("#policies-page .readback")`)
	var gone bool
	e.js(`!document.getElementById("section-Valuation-and-run") && !document.getElementById("field-line-reserves") && !document.getElementById("own-basis")`, &gone)
	if !gone {
		t.Error("the product page still has Valuation and run, or names the reserve method")
	}
	for _, name := range []string{"p2", "e2e_run"} {
		e.open("/home")
		e.open("/projection/" + name + "/statements")
		e.wait(`!!document.getElementById("statement-settings")`)
		var reserves bool
		e.js(`!!document.getElementById("field-reserves")`, &reserves)
		if reserves {
			t.Errorf("%s has a reserves row", name)
		}
	}

	// Runs of both; All runs names each one's projection; Latest run
	// follows the projection last opened.
	e.runFromPage(out)
	e.open("/projection/p2")
	e.wait(`document.getElementById("crumbs").textContent.startsWith("Home›p2")`)
	e.runFromPage(filepath.Join(out, "p2"))
	e.open("/outputs/runs")
	e.wait(`document.querySelectorAll("table.runs tbody tr").length >= 2`)
	var cols [][]string
	e.js(`[...document.querySelectorAll("table.runs tbody tr")].map((r) => [r.querySelector("td.projection").textContent, r.querySelector("td:nth-child(3) a").textContent])`, &cols)
	got := map[string]string{}
	for _, c := range cols {
		got[c[1]] = c[0]
	}
	if got["p2"] != "p2" || got["out"] != "e2e_run" {
		t.Errorf("All runs' Projection column: %v", cols)
	}
	var lines []string
	e.js(`[...document.querySelectorAll("table.runs tbody tr")].filter((r) => r.querySelector("td:nth-child(3) a").textContent === "out").map((r) => r.querySelector("td:nth-child(4)").textContent)`, &lines)
	if len(lines) != 1 || strings.Contains(lines[0], "p2") {
		t.Errorf("the out folder's lines: %v (p2's folder inside it is no line)", lines)
	}
	latest := func() (string, string) {
		var folder, main string
		e.js(`document.querySelector("#crumbs .file") ? document.querySelector("#crumbs .file").textContent : ""`, &folder)
		e.js(`document.getElementById("main").textContent`, &main)
		return folder, main
	}
	e.open("/outputs/latest")
	e.wait(`document.querySelector(".outgroup") !== null`)
	if folder, _ := latest(); folder != "p2" {
		t.Errorf("Latest run on p2 shows %q", folder)
	}
	e.open("/projection/e2e_run")
	e.wait(`document.getElementById("crumbs").textContent.startsWith("Home›e2e_run")`)
	e.open("/outputs/latest")
	e.wait(`document.querySelector(".outgroup") !== null`)
	if folder, main := latest(); folder != "out" || strings.Contains(main, "p2/") {
		t.Errorf("Latest run on e2e_run shows %q: %.300s", folder, main)
	}

	// Remove p2: its run file goes; the model and its output stay.
	e.open("/home")
	e.rowAct("p2", "remove")
	e.wait(`!!document.querySelector("dialog") && /Its output folder is kept/.test(document.querySelector("dialog").textContent)`)
	e.click("dialog .dfoot", "Remove")
	e.wait(`!document.querySelector("article[data-projection='p2']") && !!document.querySelector("article[data-projection='e2e_run']")`)
	if _, err := os.Stat(p2); !os.IsNotExist(err) {
		t.Errorf("p2's run file kept: %v", err)
	}
	for _, kept := range []string{filepath.Join(e.td, "e2e_projection.yaml"), filepath.Join(out, "p2", "aggregate_summary.csv")} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s removed: %v", kept, err)
		}
	}
	e.noErrors("projections")
}

// Any projection can be removed and renamed from its Home row's ⋯ menu,
// the one beside the model and the last one too. With none left Home says
// so and offers New projection, which starts from the defaults; the
// model's products stay.
func TestProjectionRemoveToNone(t *testing.T) {
	e := newEnv(t)
	other := filepath.Join(e.td, "e2e_run_b.yaml")
	raw, _ := os.ReadFile(filepath.Join(e.td, "e2e_run.yaml"))
	os.WriteFile(other, []byte(strings.Replace(string(raw), "/out\n", "/out_b\n", 1)), 0o644)
	e.open("/home")
	e.wait(`!!document.querySelector("[data-more='e2e_run_b']")`)
	if acts := strings.Join(e.rowActs("e2e_run"), " "); acts != "open duplicate rename remove" {
		t.Errorf("e2e_run's menu: %s", acts)
	}
	e.rowAct("e2e_run", "remove")
	e.wait(`!!document.querySelector("dialog") && /Its output folder is kept/.test(document.querySelector("dialog").textContent)`)
	e.click("dialog .dfoot", "Remove")
	e.wait(`!document.querySelector("article[data-projection='e2e_run']") && document.querySelectorAll("article.hrow").length === 1`)
	if _, err := os.Stat(filepath.Join(e.td, "e2e_run.yaml")); !os.IsNotExist(err) {
		t.Errorf("e2e_run's run file kept: %v", err)
	}

	// The last one: it says the products stay.
	e.rowAct("e2e_run_b", "remove")
	e.wait(`!!document.querySelector("dialog") && /the model and its products stay/.test(document.querySelector("dialog").textContent)`)
	e.click("dialog .dfoot", "Remove")
	e.wait(`document.querySelectorAll("article.hrow").length === 0 && !!document.getElementById("home-no-projections")`)
	if _, err := os.Stat(filepath.Join(e.td, "e2e_projection.yaml")); err != nil {
		t.Fatalf("the model went with the last projection: %v", err)
	}
	// The products still open.
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("main a[href^='#/product/']")`)
	// #/projection with none goes Home.
	e.open("/projection")
	e.wait(`location.hash === "#/home" && !!document.getElementById("home-no-projections")`)

	// New projection from nothing.
	e.js(`document.getElementById("home-new-projection").click()`, nil)
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "fresh")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/fresh"`)
	if _, err := os.Stat(filepath.Join(e.td, "projections", "fresh.yaml")); err != nil {
		t.Errorf("fresh's run file: %v", err)
	}
	e.noErrors("remove to none")
}

// Home's ⋯ menu: its button is labeled for its row; it opens on a click
// and closes on a click outside; Enter opens it on its first item, ↑ ↓
// move (wrapping), Esc closes it back to its button. Duplicate adds a row
// (a run file in projections/), which Rename renames; Open opens the
// projection's page.
func TestHomeRowMenu(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	var label string
	e.wait(`!!document.querySelector("[data-more='e2e_run']")`)
	e.js(`document.querySelector("[data-more='e2e_run']").getAttribute("aria-label")`, &label)
	if label != "More for e2e_run" {
		t.Errorf("the ⋯ button's label: %q", label)
	}
	e.rowMenu("e2e_run")
	var desc string
	e.js(`document.querySelector("article[data-projection='e2e_run'] .hmenu [data-act='open']").textContent`, &desc)
	if desc != "OpenProducts, dates, assets, scenarios" {
		t.Errorf("Open reads %q", desc)
	}
	e.screenshot("home_row_menu")
	mx, my := e.center("#home-summary")
	chromedp.Run(e.ctx, chromedp.MouseClickXY(mx, my))
	e.wait(`document.querySelector("article[data-projection='e2e_run'] .hmenu").classList.contains("hidden") && document.querySelector("[data-more='e2e_run']").getAttribute("aria-expanded") === "false"`)

	// The keys.
	act := func() string {
		var s string
		e.js(`document.activeElement.dataset.act || document.activeElement.dataset.more || document.activeElement.tagName`, &s)
		return s
	}
	e.js(`document.querySelector("[data-more='e2e_run']").focus()`, nil)
	e.key(kb.Enter)
	if a := act(); a != "open" {
		t.Errorf("Enter on ⋯ focuses %q", a)
	}
	e.key(kb.ArrowDown)
	if a := act(); a != "duplicate" {
		t.Errorf("↓ reaches %q", a)
	}
	e.key(kb.ArrowUp)
	e.key(kb.ArrowUp)
	if a := act(); a != "remove" {
		t.Errorf("↑ ↑ from Duplicate reaches %q, want Remove (wrapping)", a)
	}
	e.key(kb.Escape)
	if a := act(); a != "e2e_run" {
		t.Errorf("Esc returns focus to %q", a)
	}
	var hidden bool
	e.js(`document.querySelector("article[data-projection='e2e_run'] .hmenu").classList.contains("hidden")`, &hidden)
	if !hidden {
		t.Error("Esc left the menu open")
	}

	// Duplicate: a new row, a run file in projections/.
	e.rowAct("e2e_run", "duplicate")
	e.wait(`!!document.querySelector("dialog input[aria-label='Name']")`)
	e.typeIn(`dialog input[aria-label='Name']`, "dup")
	e.click("dialog .dfoot", "Duplicate")
	e.wait(`!!document.querySelector("article[data-projection='dup']") && !document.querySelector("dialog")`)
	if _, err := os.Stat(filepath.Join(e.td, "projections", "dup.yaml")); err != nil {
		t.Fatalf("Duplicate wrote no run file: %v", err)
	}
	if acts := strings.Join(e.rowActs("dup"), " "); acts != "open duplicate rename remove" {
		t.Errorf("dup's menu: %s", acts)
	}

	// Rename it.
	e.rowAct("dup", "rename")
	e.wait(`!!document.querySelector("dialog input[aria-label='Name']")`)
	e.typeIn(`dialog input[aria-label='Name']`, "dup2")
	e.click("dialog .dfoot", "Rename")
	e.wait(`!!document.querySelector("article[data-projection='dup2']") && !document.querySelector("article[data-projection='dup']")`)
	if _, err := os.Stat(filepath.Join(e.td, "projections", "dup2.yaml")); err != nil {
		t.Errorf("Rename: %v", err)
	}

	// Open: the projection's page, now current.
	e.rowAct("dup2", "open")
	e.wait(`location.hash === "#/projection/dup2" && document.getElementById("crumbs").textContent.startsWith("Home›dup2")`)
	if c := e.currentProjection(); c != "dup2" {
		t.Errorf("after Open the current projection is %q", c)
	}
	e.noErrors("row menu")
}

// Base and run are ordinary names: the projection beside the model is
// renamed to Base (it shows under it), a new projection is called run, the
// one called Base is removed, and a model with none says "Add a projection".
func TestProjectionBaseIsOrdinary(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='e2e_run']")`)
	e.rowAct("e2e_run", "rename")
	e.wait(`!!document.querySelector("dialog input[aria-label='Name']")`)
	e.typeIn(`dialog input[aria-label='Name']`, "Base")
	e.click("dialog .dfoot", "Rename")
	e.wait(`!!document.querySelector("article[data-projection='Base']") && !document.querySelector("article[data-projection='e2e_run']")`)
	if _, err := os.Stat(filepath.Join(e.td, "Base.yaml")); err != nil {
		t.Errorf("Rename to Base: %v", err)
	}
	e.wait(`document.getElementById("home-new-projection").textContent.trim() === "+ New projection"`)
	e.js(`document.getElementById("home-new-projection").click()`, nil)
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "run")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/run"`)
	if _, err := os.Stat(filepath.Join(e.td, "projections", "run.yaml")); err != nil {
		t.Errorf("run's run file: %v", err)
	}
	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='Base']") && !!document.querySelector("article[data-projection='run']")`)
	e.rowAct("Base", "remove")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog .dfoot", "Remove")
	e.wait(`!document.querySelector("article[data-projection='Base']") && !!document.querySelector("article[data-projection='run']")`)
	e.rowAct("run", "remove")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog .dfoot", "Remove")
	// A model with none loads: Home says so and offers Add a projection.
	e.wait(`document.querySelectorAll("article.hrow").length === 0 && !!document.getElementById("home-no-projections") && document.getElementById("home-new-projection").textContent.trim() === "Add a projection"`)
	e.noErrors("base is ordinary")
}
