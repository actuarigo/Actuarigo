//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// clickSel clicks the element a selector finds.
func (e *env) clickSel(sel string) {
	e.t.Helper()
	if !e.act(`(() => { const b = document.querySelector(` + "`" + sel + "`" + `); if (!b) return false; b.click(); return true; })()`) {
		e.t.Fatalf("nothing at %s", sel)
	}
}

// dialogText waits for a dialog and gives its text.
func (e *env) dialogText() string {
	e.t.Helper()
	e.wait(`!!document.querySelector("dialog .dbody")`)
	var text string
	e.js(`document.querySelector("dialog").textContent`, &text)
	return text
}

// Removing a product from Products in this model: the dialog names the
// projection and the sensitivity it leaves and offers its own assumptions
// file, unticked; afterwards the model, the projection's lines and the
// sensitivity no longer have it, Home and Sensitivities show
// so, the file is kept, and the run succeeds.
func TestRemoveLineE2E(t *testing.T) {
	e := newEnv(t)
	out := filepath.Join(filepath.Dir(e.td), "out")
	run := filepath.Join(e.td, "e2e_run.yaml")
	files := map[string]string{
		"e2e_run.yaml":        "projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: " + out + "\nlines: [term, spia]\nsensitivities: sens_remove.yaml\n",
		"sens_remove.yaml":    "format_version: 2\n\nsensitivities:\n  - name: both\n    lines:\n      term: sens/term_both.yaml\n      spia: sens/spia_both.yaml\n",
		"sens/term_both.yaml": "format_version: 2\nextends: ../liability_assumptions_term.yaml\nbasis_name: term both\n",
		"sens/spia_both.yaml": "format_version: 2\nextends: ../liability_assumptions_spia.yaml\nbasis_name: spia both\n",
	}
	for rel, text := range files {
		os.WriteFile(filepath.Join(e.td, rel), []byte(text), 0o644)
	}
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("[data-remove='term']") && !document.querySelector("[data-remove='term']").disabled`)
	e.clickSel("[data-remove='term']")
	text := e.dialogText()
	for _, want := range []string{"e2e_run", "both", "Also delete files only this product uses", "liability_assumptions_term.yaml", "never deleted"} {
		if !strings.Contains(text, want) {
			t.Errorf("the dialog does not say %q: %s", want, text)
		}
	}
	e.screenshot("remove-line")
	e.click("dialog .dfoot", "Remove")
	e.wait(`!document.querySelector("dialog") && !document.querySelector(".pcard[data-line='term']") && !!document.querySelector(".pcard[data-line='spia']")`)

	if proj, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml")); strings.Contains(string(proj), "name: term") {
		t.Errorf("the model still has term:\n%s", proj)
	}
	if rf, err := runner.LoadRunFile(run); err != nil || !slices.Equal(rf.Lines, []string{"spia"}) {
		t.Errorf("run lines %v (%v)", rf.Lines, err)
	}
	if got, err := runner.LoadSensitivities(filepath.Join(e.td, "sens_remove.yaml")); err != nil || len(got) != 1 || !slices.Equal(got[0].LineOrder, []string{"spia"}) {
		t.Errorf("sensitivities %+v (%v)", got, err)
	}
	if _, err := os.Stat(filepath.Join(e.td, "liability_assumptions_term.yaml")); err != nil {
		t.Error("the assumptions file was deleted with the box unticked")
	}

	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='e2e_run'] [data-product]")`)
	e.js(`[...document.querySelectorAll("article[data-projection='e2e_run'] [data-product]")].map((a) => a.dataset.product).join(" ")`, &text)
	if text != "spia" {
		t.Errorf("Home's e2e_run row runs %q, want spia", text)
	}
	// The sensitivity's page (SN3b): spia's file still, term gone.
	e.open("/sensitivities/all")
	p := e.sensPage("both")
	var pages []string
	for _, r := range p.Pages {
		if r[2] != "" {
			pages = append(pages, r[0])
		}
	}
	if got := strings.Join(pages, " "); strings.Contains(got, "term") || !strings.Contains(got, "product:spia") {
		t.Errorf("the sensitivity's pages: %q", got)
	}
	e.runFromPage(out)
	e.noErrors("remove a line")
}

// Removing a generator config deletes it and keeps what it reads; File
// formats disables Remove on a format lines use, with why, and removes an
// unused one.
func TestRemoveGeneratorAndFormat(t *testing.T) {
	e := newEnv(t)
	dir := e.genConfigs()
	e.open("/economics/generators")
	e.wait(`!!document.querySelector("[data-remove='ny7_shape.config.yaml']")`)
	e.clickSel("[data-remove='ny7_shape.config.yaml']")
	if text := e.dialogText(); !strings.Contains(text, "Remove ny7_shape.config? Scenario files it generated are kept.") {
		t.Errorf("the dialog: %q", text)
	}
	e.click("dialog .dfoot", "Remove")
	e.wait(`!document.querySelector("dialog") && !document.querySelector("[data-remove='ny7_shape.config.yaml']")`)
	if _, err := os.Stat(filepath.Join(dir, "ny7_shape.config.yaml")); err == nil {
		t.Error("the config is still there")
	}
	if _, err := os.Stat(filepath.Join(dir, "ny7_shape.yaml")); err != nil {
		t.Error("its definition file was deleted")
	}
	e.noErrors("remove a generator")

	e.open("/liabilities/formats")
	used, free := filepath.Join(e.td, "inforce", "actuarigo_standard.yaml"), filepath.Join(e.td, "inforce", "actuarigo_par.yaml")
	e.wait(`!!document.querySelector("[data-remove='` + used + `']")`)
	// A used format's Remove is not grayed out: it says which lines use
	// it, each a link, and the format stays.
	var disabled bool
	e.js(`document.querySelector("[data-remove='`+used+`']").disabled`, &disabled)
	e.clickSel("[data-remove='" + used + "']")
	if text := e.dialogText(); disabled || !strings.Contains(text, "Used by: preneed (product), term (product)") || !strings.Contains(text, "Give them another format first.") {
		t.Errorf("Remove on a used format: disabled %v, dialog %q", disabled, text)
	}
	var link string
	e.js(`document.querySelector("dialog .usedby a").getAttribute("href")`, &link)
	if link != "#/product/preneed" {
		t.Errorf("the first user links to %q", link)
	}
	e.js(`document.querySelector("dialog .dfoot button").click()`, nil)
	e.wait(`!document.querySelector("dialog")`)
	e.clickSel("[data-remove='" + free + "']")
	e.dialogText()
	e.click("dialog .dfoot", "Remove")
	e.wait(`!document.querySelector("dialog") && !!document.querySelector(".card.fmtcard") && !document.querySelector("[data-remove='` + free + `']")`)
	if _, err := os.Stat(free); err == nil {
		t.Error("the unused format is still there")
	}
	if _, err := os.Stat(used); err != nil {
		t.Error("the used format was deleted")
	}
	e.noErrors("remove a format")
}

// Settings shows the statement settings in the Financials card; saving a
// changed unit changes only that line of the financials file. The
// financials page is the investment income alone.
func TestSettingsStatementUnits(t *testing.T) {
	e := newEnv(t)
	fin := filepath.Join(e.td, "financials.yaml")
	before, _ := os.ReadFile(fin)
	e.open("/projections/settings?s=statements")
	e.wait(`!!document.querySelector("#field-statement_units select")`)
	var labels string
	e.js(`[...document.querySelectorAll("#statement-settings .lbl")].map((l) => l.firstChild.textContent).join("|")`, &labels)
	for _, want := range []string{"Company name", "Statement units", "Policy loans in the statements", "Initial surplus"} {
		if !strings.Contains(labels, want) {
			t.Errorf("Settings lacks %q: %s", want, labels)
		}
	}
	// The tax rows' units in full words, on one wide tab; the value's box
	// fits the tax reserve's blank in full; Initial surplus' tab the kit's.
	var units string
	e.js(`(() => { const w = (k) => { const u = document.querySelector("[id='field-" + k + "'] .num .unit"); return u.textContent + "=" + u.getBoundingClientRect().width; };
		const i = document.querySelector("[id='field-tax.tax_reserve_factor'] input"), c = document.createElement("canvas").getContext("2d");
		c.font = "400 12px " + getComputedStyle(document.body).fontFamily;
		const room = i.clientWidth - parseFloat(getComputedStyle(i).paddingLeft) - parseFloat(getComputedStyle(i).paddingRight);
		return [w("tax.rate"), w("tax.tax_reserve_factor"), w("initial_surplus"), i.placeholder, c.measureText(i.placeholder).width <= room].join("|"); })()`, &units)
	if units != "of taxable income=120|share of the reserve=120|$=88|Blank: the reserve itself|true" {
		t.Errorf("the statements' units and blank: %s", units)
	}
	var ok bool
	e.js(`(() => { const s = document.querySelector("#field-statement_units select"); s.value = "millions"; s.dispatchEvent(new Event("change")); return true; })()`, &ok)
	e.js(saveClick, &ok)
	if !ok {
		t.Fatal("not saved")
	}
	after, _ := os.ReadFile(fin)
	if want := strings.TrimRight(string(before), "\n") + "\nstatement_units: millions\n"; string(after) != want {
		t.Errorf("financials.yaml after:\n%s\nwant\n%s", after, want)
	}

	// The investment income is on the projection page too (its Assets
	// section), from the same file.
	e.projGo("assets")
	e.wait(`!!document.getElementById("field-nier") && !!document.querySelector('input:checked + [data-income="nier"]')`)
	e.noErrors("statement settings")
}

// From a model on a fixed rate, Start from the starter portfolio copies it
// beside the model and opens its page on its holdings; the financials earn
// its income, and a run on it succeeds.
func TestStartStarterPortfolio(t *testing.T) {
	// A preneed line, which names no curve of its own: the model then
	// names the starter's (TestStartPortfolio has the refusal when a line
	// does).
	e := newEnvWith(t, "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nlines_of_business:\n  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml, reserve_method: pv_cash_flows}\n")
	os.RemoveAll(filepath.Join(e.td, "assets")) // the fixtures' asset files
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(filepath.Join(e.td, "e2e_run.yaml"), []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\n"), 0o644)
	e.open("/assets/portfolios")
	e.wait(`!!document.getElementById("start-starter")`)
	e.clickSel("#start-starter")
	e.dialogText()
	e.click("dialog .dfoot", "Start")
	e.wait(`location.hash === "#/portfolio/starter" && !!document.querySelector('#portfolio-classes [data-item="Bonds"]')`)
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if !strings.Contains(text, "Bonds") || !strings.Contains(text, "12 records") {
		t.Errorf("the portfolio's page: %.500s", text)
	}
	e.screenshot("starter-portfolio")
	if fin, _ := os.ReadFile(filepath.Join(e.td, "financials.yaml")); !strings.Contains(string(fin), "investment_income: asset_portfolio") {
		t.Errorf("financials.yaml:\n%s", fin)
	}
	e.runFromPage(out)
	e.noErrors("starter portfolio")
}

// A removal refused because a projection uses the thing names the
// projection as a link to its page (#/projection/<name>).
func TestRemoveNamesProjectionPage(t *testing.T) {
	e := starterModel(t)
	e.open("/assets/strategies")
	e.wait(`!!document.querySelector("[data-remove='starter_fixed']")`)
	e.clickSel("[data-remove='starter_fixed']")
	if text := e.dialogText(); !strings.Contains(text, "Used by: e2e_run (projection)") {
		t.Errorf("Remove starter_fixed: %q", text)
	}
	var href string
	e.js(`document.querySelector("dialog [data-user='e2e_run']").getAttribute("href")`, &href)
	if href != "#/projection/e2e_run" {
		t.Errorf("the projection links to %q", href)
	}
	e.noErrors("remove names a projection")
}
