//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// salesProjection is a small model for the new-sales steps: fda (whose
// in-force file holds policies issued in the 24 months before the
// valuation date) and term.
const salesProjection = `valuation_date: 2026-01-31
horizon_years: 30
time_step: monthly
scenarios: {interest: interest_scenarios.yaml, run: 1}
lines_of_business:
  - {name: fda, product: fda, inforce: modelpoints_fda.csv, inforce_layout: inforce/actuarigo_fda.yaml, assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows}
  - {name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml}
`

// setSeg picks a segmented control's option by its label.
func (e *env) setSeg(group, label string) {
	e.t.Helper()
	var ok bool
	e.js(`(() => { const g = document.querySelector("[role=radiogroup][aria-label='`+group+`']"); if (!g) return false;
		const l = [...g.querySelectorAll("label")].find((x) => x.textContent === "`+label+`"); if (!l) return false; l.click(); return true; })()`, &ok)
	if !ok {
		e.t.Fatalf("no %q in %s", label, group)
	}
}

// setIn sets the value of the input a selector finds inside the element
// another finds, as typing does.
func (e *env) setIn(within, sel, value string) {
	e.t.Helper()
	var ok bool
	e.js(`(() => { const w = document.querySelector(`+jsString(within)+`); const i = w && w.querySelector(`+jsString(sel)+`); if (!i) return false;
		i.value = `+jsString(value)+`; i.dispatchEvent(new Event("input", {bubbles: true})); i.dispatchEvent(new Event("change", {bubbles: true})); return true; })()`, &ok)
	if !ok {
		e.t.Fatalf("no %s in %s", sel, within)
	}
}

// salesFiles lists the files the steps write for a line.
func salesFiles(td, line string) []string {
	var out []string
	for _, f := range []string{"sales_" + line + ".yaml", "sales_" + line + "_cells.csv", "liability_assumptions_" + line + ".yaml"} {
		if _, err := os.Stat(filepath.Join(td, f)); err == nil {
			out = append(out, f)
		}
	}
	return out
}

// runBoth sets Projections › Settings to run fda's in-force and new sales
// and every other line, checks and runs.
func (e *env) runAll() {
	e.t.Helper()
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, _ := runner.LoadRunFile(run)
	rf.Lines, rf.Sensitivities = nil, ""
	if err := runner.SaveRunFile(run, rf); err != nil {
		e.t.Fatal(err)
	}
	e.open("/projection")
	e.checkRun()
	e.pressRun()
}

// typeCell types into an inline grid's cell (row r, column c) within the
// element sel finds, as typing does; typing in the blank last row adds one.
func (e *env) typeCell(sel string, r, c int, value string) {
	e.t.Helper()
	cell := fmt.Sprintf(`%s input.cell[data-row="%d"][data-col="%d"]`, sel, r, c)
	if sel == "#ns-sales" {
		// A new plan's Starts is blank (PJ1a: the page reads no projection's
		// months): type the month the page offered before, the month after
		// the fixtures' valuation date, as a person would.
		var blank bool
		e.js(`!!document.getElementById("ns-years")`, &blank)
		if blank {
			e.typeIn("#ns-sales [data-field='Starts'] input", "2026-02")
		}
	}
	e.wait(`!!document.querySelector(` + jsString(cell) + `)`)
	e.typeIn(cell, value)
	e.js(`(() => { const i = document.querySelector(`+jsString(cell)+`); i && i.dispatchEvent(new Event("blur")); return true; })()`, nil)
}

// salesSave presses the page's Save and waits for the save to finish.
func (e *env) salesSave() {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		var errs string
		e.js(`(document.querySelector("#ns-errors") || {}).textContent || document.getElementById("banners").textContent`, &errs)
		e.t.Fatalf("not saved: %s", errs)
	}
}

// Policies › New sales (UI01_6b) on an in-force line: Policies' New sales
// row is Off; its page is the master switch alone; switched on, three
// years of premium are typed into the grid; the mix is copied from 2025's
// issues (the copy dialog: Between, grouped by plan, sex and issue age in
// 5s); copying again asks to replace; Save writes the line fda_nb, its
// plan, cells and assumptions; Policies' row is On with the plan in words;
// set to run with fda, the run has fda_nb's output.
func TestNewSalesPolicies(t *testing.T) {
	e := newEnvWith(t, salesProjection)
	e.open("/product/fda/policies")
	e.wait(`!!document.querySelector("#policies-new-sales")`)
	var state string
	e.js(`document.querySelector("#policies-new-sales [data-state]").textContent`, &state)
	if state != "Off" {
		t.Errorf("Policies' New sales row says %q, want Off", state)
	}
	e.clickSel("#policies-new-sales")
	e.wait(`location.hash.endsWith("/policies/new_sales") && !!document.querySelector("#feature-new_sales")`)
	var frame struct {
		Crumb, Title, Back string
		Groups             int
	}
	e.js(`({ Crumb: document.getElementById("page-crumb").textContent, Title: document.getElementById("page-title").textContent,
		Back: (document.getElementById("page-back") || {}).textContent || "", Groups: document.querySelectorAll("#new-sales .kgroup").length })`, &frame)
	if frame.Crumb != "fda › Policies › New sales" || frame.Title != "New sales" || frame.Back != "‹ Back to Policies" || frame.Groups != 1 {
		t.Errorf("the page off: %+v", frame)
	}
	e.kitShot("UI01_6b_fda_new_sales_off")
	e.clickSel("#feature-new_sales input")
	e.wait(`!!document.querySelector("#ns-sales") && !!document.querySelector("#ns-mix")`)
	var heads []string
	e.js(`[...document.querySelectorAll("#new-sales .kgroup > .gh")].map((g) => g.textContent)`, &heads)
	if strings.Join(heads, ",") != "Sales,Mix,Read-back" {
		t.Errorf("the groups: %v", heads)
	}
	e.kitShot("UI01_6b_fda_new_sales_empty")
	e.setSeg("Amounts are in", "Premium")
	for i, v := range []string{"40000000", "50000000", "60000000"} {
		e.typeCell("#ns-sales", i, 0, v)
	}
	e.wait(`document.querySelectorAll("#ns-sales tr:not(.blank):not(.tail) td.k").length === 3`)
	var years []string
	e.js(`[...document.querySelectorAll("#ns-sales tr:not(.blank) td.k")].map((k) => k.textContent)`, &years)
	if strings.Join(years, ",") != "Feb–Dec 2026,2027,2028,2029 and up" {
		t.Errorf("the years: %v", years)
	}

	// The mix copied from 2025's issues.
	e.clickSel("#copy-mix")
	e.wait(`!!document.querySelector("dialog #ns-copy #copy-summary")`)
	e.setSeg("Use policies issued", "Between")
	e.typeIn("dialog [data-field='From'] input", "2025-01")
	e.typeIn("dialog [data-field='To'] input", "2025-12")
	e.wait(`/Jan 2025 – Dec 2025|issued (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) 2025/.test((document.querySelector("#copy-summary") || {}).textContent || "")`)
	e.js(`(() => { const s = document.querySelector("#copy-band"); s.value = "5"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`!!document.querySelector("#copy-heatmap")`)
	var groups []string
	e.js(`[...document.querySelectorAll("#copy-group input:checked")].map((i) => i.dataset.group)`, &groups)
	if strings.Join(groups, ",") != "plan_code,sex,issue_age" {
		t.Errorf("grouped by %v", groups)
	}
	e.kitShot("UI01_6b_fda_copy_dialog")
	e.click("dialog .dfoot", "Use this mix")
	e.wait(`!document.querySelector("dialog") && /copied from/.test(document.querySelector("[data-summary-row='Model points']").textContent)`)
	e.kitShot("UI01_6b_fda_new_sales")
	// Copying again asks to replace the copied model points.
	e.clickSel("#copy-mix")
	e.wait(`!!document.querySelector("dialog #ns-copy #copy-summary")`)
	e.click("dialog .dfoot", "Use this mix")
	e.wait(`[...document.querySelectorAll("dialog")].some((d) => /^Replace the .* model points copied from the in-force file\?/.test(d.getAttribute("aria-label") || ""))`)
	e.kitShot("UI01_6b_fda_replace")
	e.click("dialog .dfoot", "Replace")
	e.wait(`!document.querySelector("dialog")`)

	// The model points' page: the copied table, its Share column and total.
	e.clickSel("[data-summary-row='Model points']")
	e.wait(`location.hash.endsWith("/policies/new_sales/model_points") && !!document.querySelector("#mix-table")`)
	var total string
	e.js(`document.querySelector("#share-total").textContent`, &total)
	if total != "100%" {
		t.Errorf("the copied shares total %q", total)
	}
	e.kitShot("UI01_6b_fda_model_points")
	e.clickSel("#page-back")
	e.wait(`location.hash.endsWith("/policies/new_sales") && !!document.querySelector("#ns-sales")`)

	// The save checks the plan (POST /api/newsales/check): its preview is
	// the plan's own years, with no calendar month and no projection's
	// warning (PJ1a §5).
	e.js(`(() => { const f = window.fetch; window.__checks = []; window.fetch = async (...a) => { const r = await f(...a); if (String(a[0]).includes("/api/newsales/check")) r.clone().json().then((j) => window.__checks.push(j)); return r; }; return true; })()`, nil)
	e.salesSave()
	e.wait(`!!document.querySelector("#feature-new_sales") && !document.querySelector("#feature-new_sales input").disabled`)
	e.wait(`window.__checks.length > 0`)
	var labels []string
	e.js(`(window.__checks[window.__checks.length - 1].years || []).map((y) => y.label)`, &labels)
	calendar := regexp.MustCompile(`\b(Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)\b|\d{4}`)
	if strings.Join(labels, ",") != "Year 1,Year 2,Months 25–35" {
		t.Errorf("the preview's years: %v", labels)
	}
	for _, l := range labels {
		if calendar.MatchString(l) {
			t.Errorf("the preview labels a calendar month: %q", l)
		}
	}
	var main string
	e.js(`document.getElementById("main").textContent`, &main)
	if strings.Contains(main, "left out of that projection") {
		t.Errorf("the page warns of a projection's months: %q", main)
	}
	proj, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if !strings.Contains(string(proj), "name: fda_nb") || !strings.Contains(string(proj), "new_sales_of: fda") || !strings.Contains(string(proj), "new_business: sales_fda_nb.yaml") {
		t.Fatalf("the model:\n%s", proj)
	}
	if got := salesFiles(e.td, "fda_nb"); len(got) != 3 {
		t.Fatalf("files written: %v", got)
	}
	plan, _ := os.ReadFile(filepath.Join(e.td, "sales_fda_nb.yaml"))
	for _, want := range []string{"size: annual_premium", "policies_per_month", "policies_per_year: 50000000", "policies_per_year: 60000000", "cells: sales_fda_nb_cells.csv", "# Kinds of policy copied from"} {
		if !strings.Contains(string(plan), want) {
			t.Errorf("the plan has no %q:\n%s", want, plan)
		}
	}
	e.open("/product/fda/policies")
	e.wait(`!!document.querySelector("#policies-new-sales") && document.querySelector("#policies-new-sales [data-state]").textContent === "On" && !/Reading/.test(document.querySelector("#policies-new-sales small").textContent)`)
	var small string
	e.js(`document.querySelector("#policies-new-sales small").textContent`, &small)
	if !strings.Contains(small, "over 3 years") || !strings.Contains(small, "copied from") {
		t.Errorf("Policies' New sales row: %q", small)
	}
	e.open("/product/fda/policies/new_sales")
	e.wait(`!!document.querySelector("#ns-sales") && /model points? copied/.test(document.querySelector("#new-sales .readback").textContent)`)
	var words string
	var amounts []string
	e.js(`[...document.querySelectorAll("#ns-sales tr:not(.blank) input.cell")].map((i) => i.value)`, &amounts)
	if strings.Join(amounts, ",") != "40000000,50000000,60000000" {
		t.Errorf("the grid reopened: %v", amounts)
	}
	e.js(`document.querySelector("#new-sales .readback").textContent`, &words)
	if !strings.HasPrefix(words, "From Feb 2026 to Dec 2028, $150m of premium over 3 years, $60m of premium in 2028, spread evenly through each year across ") {
		t.Errorf("the read-back: %q", words)
	}

	// Run fda with its new sales: the run lists fda_nb.
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, _ := runner.LoadRunFile(run)
	if len(rf.Lines) != 0 && slices.Contains(rf.Lines, "fda_nb") {
		t.Errorf("the new line runs before it is asked to: %v", rf.Lines)
	}
	rf.Lines, rf.Sensitivities = []string{"fda", "fda_nb"}, ""
	if err := runner.SaveRunFile(run, rf); err != nil {
		t.Fatal(err)
	}
	e.open("/projection")
	e.checkRun()
	e.pressRun()
	if _, err := os.Stat(filepath.Join(filepath.Dir(e.td), "out", "fda_nb")); err != nil {
		t.Errorf("no output folder for fda_nb: %v", err)
	}
	e.noErrors("new sales on Policies")
}

// Switched off and saved, the line goes (remove.js's dialog), its files
// kept; leaving the page with unsaved new sales asks "Cancel these new
// sales?", and Keep editing stays.
func TestNewSalesSwitchAndLeave(t *testing.T) {
	proj := salesProjection + "  - {name: fda_nb, new_sales_of: fda, new_business: nb_fda.yaml}\n"
	e := newEnvWith(t, proj)
	e.open("/product/fda/policies/new_sales")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.clickSel("#feature-new_sales input")
	e.wait(`!document.querySelector("#ns-sales")`)
	var saved bool
	e.js(`(() => { document.getElementById("btnSave").click(); return true; })()`, nil)
	if text := e.dialogText(); !strings.Contains(text, "Remove fda_nb?") && !strings.Contains(text, "fda_nb is removed") {
		t.Errorf("the dialog: %q", text)
	}
	e.click("dialog .dfoot", "Remove")
	e.wait(`!document.querySelector("dialog") && document.getElementById("unsaved").classList.contains("hidden")`)
	b, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if strings.Contains(string(b), "fda_nb") {
		t.Errorf("fda_nb is still in the model:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(e.td, "nb_fda.yaml")); err != nil {
		t.Error("the plan was deleted")
	}

	// Unsaved new sales: leaving asks.
	before, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	e.open("/product/fda/policies/new_sales")
	e.wait(`!!document.querySelector("#feature-new_sales")`)
	e.clickSel("#feature-new_sales input")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.typeCell("#ns-sales", 0, 0, "1000")
	e.clickSel("#page-back")
	if text := e.dialogText(); !strings.Contains(text, "Cancel these new sales?") {
		t.Errorf("leaving asks %q", text)
	}
	e.click("dialog .dfoot", "Keep editing")
	e.wait(`!document.querySelector("dialog") && location.hash.endsWith("/policies/new_sales") && !!document.querySelector("#ns-sales")`)
	e.clickSel("#page-back")
	e.dialogText()
	e.click("dialog .dfoot", "Cancel new sales")
	e.wait(`!document.querySelector("dialog") && location.hash.endsWith("/policies") && !!document.querySelector("#policies-new-sales")`)
	e.js(saveClick, &saved)
	after, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if string(before) != string(after) {
		t.Errorf("Cancel new sales changed the model:\n%s", after)
	}
	if got := salesFiles(e.td, "fda_nb"); len(got) != 0 {
		t.Errorf("Cancel wrote %v", got)
	}
	e.noErrors("switch and leave")
}

// New sales only, built from splits: New product, In-force block No; the
// page alone: Face amount from 2027-01, Fill… 100m a year for 3 years; on
// Model points two splits (plan code and face), sex and issue age taken
// out; Every policy's fields; one exception; Save makes the line; run.
func TestNewSalesOnlyBuilt(t *testing.T) {
	e := newEnvWith(t, salesProjection)
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector(".pcard[data-line='term']")`)
	e.click("#stripActions", "New product…")
	e.wait(`!!document.querySelector("dialog #new-inforce")`)
	e.js(`(() => { const d = document.querySelector("dialog");
		const sel = (label) => [...d.querySelectorAll("select")].find((s) => s.getAttribute("aria-label") === label);
		const set = (s, v) => { s.value = v; s.dispatchEvent(new Event("change")); };
		set(sel("Product type"), "term");
		set(sel("In-force block"), "No, new sales only");
		set(sel("Assumptions"), "copy of…");
		const f = sel("From product"); if (f) set(f, "term");
		const n = d.querySelector("input[aria-label=Name]"); n.value = "term_2027"; n.dispatchEvent(new Event("input"));
		return true; })()`, nil)
	e.click("dialog .dfoot", "Next")
	e.wait(`!!document.querySelector("#ns-sales")`)
	var master bool
	e.js(`!!document.querySelector("#feature-new_sales")`, &master)
	if master {
		t.Error("a new-sales-only product has the master switch")
	}
	e.setSeg("Amounts are in", "Face amount")
	e.typeIn("#ns-sales [data-field='Starts'] input", "2027-01")
	e.clickSel("#fill-years")
	e.wait(`!!document.querySelector("dialog input[aria-label='Start at']")`)
	e.typeIn("dialog input[aria-label='Start at']", "100000000")
	e.typeIn("dialog input[aria-label='For']", "3")
	e.click("dialog .dfoot", "Fill")
	e.wait(`!document.querySelector("dialog") && document.querySelectorAll("#ns-sales tr:not(.blank):not(.tail) td.k").length === 3`)

	e.clickSel("[data-summary-row='Model points']")
	e.wait(`!!document.querySelector(".ns-split[data-split='plan_code']")`)
	for _, f := range []string{"sex", "issue_age"} {
		e.clickSel(".ns-split[data-split='" + f + "'] [data-remove-split]")
		e.wait(`!document.querySelector(".ns-split[data-split='` + f + `']")`)
	}
	pc := ".ns-split[data-split='plan_code']"
	e.typeCell(pc, 0, 0, "T10")
	e.typeCell(pc, 0, 1, "0.6")
	e.typeCell(pc, 1, 0, "T20")
	e.typeCell(pc, 1, 1, "0.4")
	// The face is a split of its own (the default mix splits no amount).
	e.js(`(() => { const s = document.querySelector("select[aria-label='Add a split']"); s.value = "face"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	fc := ".ns-split[data-split='face']"
	e.typeCell(fc, 0, 0, "100000")
	e.typeCell(fc, 0, 1, "0.5")
	e.typeCell(fc, 1, 0, "250000")
	e.typeCell(fc, 1, 1, "0.5")
	e.wait(`document.querySelector("#ns-readout").textContent.includes("2 plans × 2 face values = 4 model points")`)
	e.kitShot("UI01_6b_term_model_points_built")
	e.clickSel("#page-back")
	e.wait(`!!document.querySelector("a[data-sub='every_policy']")`)
	e.clickSel("a[data-sub='every_policy']")
	e.wait(`!!document.querySelector("#ns-every [data-every='sex']")`)
	for k, v := range map[string]string{"sex": "M", "issue_age": "40", "premium_mode": "annual", "pay_years": "10", "modal_premium": "300", "coverage_years": "10"} {
		e.setIn("#ns-every", "[data-every='"+k+"']", v)
	}
	e.kitShot("UI01_6b_term_every_policy")
	e.clickSel("#page-back")
	e.wait(`!!document.querySelector("a[data-sub='exceptions']")`)
	e.clickSel("a[data-sub='exceptions']")
	e.wait(`!!document.querySelector("#add-exception")`)
	e.clickSel("#add-exception")
	e.wait(`!!document.querySelector("[data-exception='0']")`)
	sel := func(label, v string) {
		e.js(`(() => { const s = document.querySelector("[data-exception='0'] select[aria-label='`+label+`']"); s.value = "`+v+`"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	}
	sel("Exception split", "plan_code")
	e.wait(`!!document.querySelector("[data-exception='0'] select[aria-label='Exception value'] option[value='T20']")`)
	sel("Exception value", "T20")
	sel("Kept split", "face")
	e.wait(`!!document.querySelector("[data-exception='0'] [data-keep='250000']")`)
	e.clickSel("[data-exception='0'] [data-keep='250000']")
	e.kitShot("UI01_6b_term_exceptions")
	e.clickSel("#page-back")
	e.wait(`/1 exception/.test(document.querySelector("a[data-sub='exceptions']").textContent)`)
	e.salesSave()
	e.wait(`location.hash.startsWith("#/product/term_2027")`)
	plan, _ := os.ReadFile(filepath.Join(e.td, "sales_term_2027.yaml"))
	if !strings.Contains(string(plan), "splits:") || !strings.Contains(string(plan), "only:") || !strings.Contains(string(plan), "size: face") {
		t.Errorf("the plan:\n%s", plan)
	}
	proj, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if !strings.Contains(string(proj), "name: term_2027") || strings.Contains(string(proj), "new_sales_of: term") {
		t.Errorf("the model:\n%s", proj)
	}
	e.open("/product/term_2027/policies/new_sales")
	e.wait(`!!document.querySelector("#ns-mix") && /3 model points/.test(document.querySelector("[data-summary-row='Model points']").textContent)`)
	e.runAll()
	if _, err := os.Stat(filepath.Join(filepath.Dir(e.td), "out", "term_2027")); err != nil {
		t.Errorf("no output folder for term_2027: %v", err)
	}
	e.noErrors("new sales only")
}

// Model points as a table: Paste from Excel matches the columns by name,
// the total shows 80%, Rescale makes it 100%, Save writes the cells.
func TestNewSalesTablePaste(t *testing.T) {
	e := newEnvWith(t, salesProjection)
	e.open("/product/fda/policies/new_sales?start=1")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.typeCell("#ns-sales", 0, 0, "1000")
	e.clickSel("[data-summary-row='Model points']")
	e.wait(`!!document.querySelector("[aria-label='Model points are']")`)
	e.setSeg("Model points are", "A table")
	e.wait(`!!document.querySelector("#mix-table")`)
	e.clickSel("#paste")
	e.wait(`!!document.querySelector("dialog #paste-text")`)
	e.js(`(() => { const t = document.querySelector("#paste-text"); t.value = "plan_code\tSex\tissue_age\tpremium_mode\tpay_years\tmodal_premium\tShare %\nSPDA7\tM\t60\tsingle\t1\t100000\t50%\nSPDA5\tF\t65\tsingle\t1\t50000\t30%\n"; return true; })()`, nil)
	e.click("dialog .dfoot", "Paste")
	e.wait(`document.querySelectorAll("#mix-table tr:not(.blank) input.cell[data-col='0']").length === 2`)
	var total string
	e.js(`document.querySelector("#share-total").textContent`, &total)
	if total != "80%" {
		t.Errorf("total %q", total)
	}
	e.clickSel("#rescale")
	e.wait(`document.querySelector("#share-total").textContent === "100%"`)
	e.salesSave()
	cells, _ := os.ReadFile(filepath.Join(e.td, "sales_fda_nb_cells.csv"))
	if !strings.HasPrefix(string(cells), "plan_code,sex,issue_age,premium_mode,pay_years,modal_premium,weight\nSPDA7,M,60,single,1,100000,0.625\n") {
		t.Errorf("cells:\n%s", cells)
	}
	e.noErrors("table")
}

// The differences page: ✕ removes an override; a row set back to the
// parent's value is not saved; "Show the full page" opens overrides mode.
// An own earned rate set on Settings is the page's investment income line.
func TestNewSalesDifferences(t *testing.T) {
	proj := salesProjection + "  - {name: fda_new_sales, new_sales_of: fda, new_business: nb_fda.yaml, assumptions: liability_assumptions_fda_new_sales.yaml}\n"
	e := newEnvWith(t, proj)
	own := filepath.Join(e.td, "liability_assumptions_fda_new_sales.yaml")
	os.WriteFile(own, []byte("extends: liability_assumptions_fda.yaml\nbasis_name: fda_new_sales\nexpenses:\n  premium_tax: 0.03\n"), 0o644)
	e.open("/product/fda_new_sales")
	e.wait(`!!document.querySelector("[id='diff-expenses.premium_tax']")`)
	e.screenshot("differences")
	// A row set back to fda's value: not saved.
	var base string
	e.js(`document.querySelector("[id='diff-expenses.premium_tax'] .dthem input").value || document.querySelector("[id='diff-expenses.premium_tax'] .dthem input").placeholder`, &base)
	e.setIn(`[id='diff-expenses.premium_tax'] .dme`, "input", base)
	var saved bool
	e.js(saveClick, &saved)
	text, _ := os.ReadFile(own)
	if !saved || strings.Contains(string(text), "premium_tax") {
		t.Errorf("a row at fda's value was saved (%v):\n%s", saved, text)
	}
	// ✕ removes an override.
	os.WriteFile(own, []byte("extends: liability_assumptions_fda.yaml\nbasis_name: fda_new_sales\nexpenses:\n  premium_tax: 0.03\n"), 0o644)
	e.open("/liabilities/products")
	e.open("/product/fda_new_sales")
	e.wait(`!!document.querySelector("[id='diff-expenses.premium_tax']")`)
	e.clickSel(`[id='diff-expenses.premium_tax'] > button`)
	e.wait(`!!document.querySelector("#no-diffs")`)
	e.js(saveClick, &saved)
	text, _ = os.ReadFile(own)
	if !saved || strings.Contains(string(text), "premium_tax") || !strings.Contains(string(text), "extends:") {
		t.Errorf("✕ then Save:\n%s", text)
	}
	// Show the full page: overrides mode.
	e.clickSel("#show-full")
	e.wait(`location.hash.endsWith("?full=1") && !!document.getElementById("page-title")`)
	e.js(`location.hash = "#/product/fda_new_sales/expenses?full=1"`, nil)
	e.wait(`!!document.querySelector("#main .kpage")`)
	var overrides bool
	e.js(`!!document.querySelector("#main [data-cost-list], #main .field") && !document.querySelector("#diffs")`, &overrides)
	if !overrides {
		t.Error("Show the full page did not open the full page")
	}

	// Own NIER on the projection page, then the product page says so.
	e.open("/projections/settings?s=assets")
	e.wait(`!!document.querySelector("#nier-by-line [data-line='fda_new_sales']")`)
	e.clickSel(`#nier-by-line [data-line='fda_new_sales'] [data-earns='own']`)
	e.typeIn(`[data-nier='fda_new_sales']`, "0.0525")
	e.js(saveClick, &saved)
	fin, _ := os.ReadFile(filepath.Join(e.td, "financials.yaml"))
	if !saved || !strings.Contains(string(fin), "nier_by_line") || !strings.Contains(string(fin), "fda_new_sales: 0.0525") {
		t.Errorf("the financials:\n%s", fin)
	}
	e.open("/product/fda_new_sales")
	e.wait(`!!document.querySelector("#nier-line") && document.querySelector("#nier-line").textContent.includes("own rate")`)
	var line string
	e.js(`document.querySelector("#nier-line").textContent`, &line)
	if !strings.Contains(line, "Earns its own rate (5.25%) in e2e_run") {
		t.Errorf("the investment income line: %q", line)
	}
	e.noErrors("differences")
}

// A new-sales-only line's Policies › New sales: a plan the year grid
// cannot show (nb_fda.yaml's first period is monthly) is the grid by
// period; Save writes the plan, keeping its cells file and their layout;
// Rescale on its model points' table and Save keep the cells file.
func TestNewSalesEditPlan(t *testing.T) {
	proj := salesProjection + "  - {name: spda, product: fda, new_business: nb_fda.yaml, assumptions: liability_assumptions_fda.yaml, inforce_layout: inforce/actuarigo_fda.yaml}\n"
	e := newEnvWith(t, proj)
	e.open("/product/spda/policies")
	e.wait(`!!document.querySelector("#policies-new-sales")`)
	e.clickSel("#policies-new-sales")
	e.wait(`!!document.querySelector("[data-sheet='Sales by period']")`)
	var rows int
	e.js(`document.querySelectorAll("[data-sheet='Sales by period'] tr:not(.blank) input.cell[data-col='0']").length`, &rows)
	if rows != 2 {
		t.Errorf("%d periods, want nb_fda.yaml's 2", rows)
	}
	e.kitShot("UI01_6b_spda_new_sales_periods")
	e.typeCell("[data-sheet='Sales by period']", 1, 2, "60000000")
	e.salesSave()
	plan, _ := os.ReadFile(filepath.Join(e.td, "nb_fda.yaml"))
	if !strings.Contains(string(plan), "policies_per_year: 60000000") || !strings.Contains(string(plan), "cells: nb_cells_fda.csv") {
		t.Errorf("the plan after Save:\n%s", plan)
	}
	e.open("/product/spda/policies/new_sales/model_points")
	e.wait(`!!document.querySelector("#mix-table")`)
	e.clickSel("#rescale")
	e.salesSave()
	plan, _ = os.ReadFile(filepath.Join(e.td, "nb_fda.yaml"))
	cells, _ := os.ReadFile(filepath.Join(e.td, "nb_cells_fda.csv"))
	if !strings.Contains(string(plan), "cells: nb_cells_fda.csv") || strings.Contains(string(plan), "cells_layout") || !strings.Contains(string(cells), "SPDA7") {
		t.Errorf("after Rescale:\n%s\n%s", plan, cells)
	}
	// The old route goes to the page.
	e.open("/newsales/edit/spda?step=mix")
	e.wait(`location.hash === "#/product/spda/policies/new_sales" && !!document.querySelector("#ns-sales")`)
	e.noErrors("edit the plan")
}

// UI02_2c: new sales added to the FDA and the UL with only a sales amount
// entered: Save saves (nothing on the page is required), the plan holds the
// sales and the mix's splits but no policy field, the run projects the new
// line, and its cells take the parent's (its recent sales') face, premium
// mode, paying years and death benefit option.
func TestNewSalesInherits(t *testing.T) {
	proj := salesProjection + "  - {name: ul, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul.yaml}\n"
	e := newEnvWith(t, proj)
	cases := []struct {
		line, layout, assumptions, product string
		mode                               projection.PremiumMode
		payYears                           int
		premium, face                      float64
		db                                 projection.DeathBenefitOption
		points                             string // the default mix: the parent's recent sales by plan, sex and age band
	}{
		// fda's two policies issued in the 24 months to its newest issue
		// (PJ1a: the page counts back from the newest issue date in the file,
		// not a valuation date); the run's cells, read at the valuation date,
		// take the one policy of the 24 months to it: a single premium of
		// 50,000.
		{"fda", "actuarigo_fda.yaml", "liability_assumptions_fda.yaml", projection.ProductFDA, projection.Single, 1, 50000, 0, "", "4 model points · by Plan code × Sex × Issue age"},
		// ul's two: 40 annual (paying 65 years, 2,400, option A, 250,000
		// face) and 30 monthly at 200,000: the annual mode, its premium,
		// the faces' average.
		{"ul", "actuarigo_ul.yaml", "liability_assumptions_ul.yaml", projection.ProductUL, projection.Annual, 65, 2400, 228571.43, projection.DBLevel, "4 model points · by Plan code × Sex × Issue age"},
	}
	for _, c := range cases {
		e.open("/product/" + c.line + "/policies/new_sales?start=1")
		e.wait(`!!document.querySelector("#ns-sales")`)
		e.typeCell("#ns-sales", 0, 0, "1000")
		var points string
		e.js(`document.querySelector("[data-summary-row='Model points']").textContent`, &points)
		if !strings.Contains(points, c.points) {
			t.Errorf("%s's default mix: %q, want the parent's recent sales, %q", c.line, points, c.points)
		}
		e.kitShot("UI02_2c_" + c.line + "_new_sales_amount_only")
		e.salesSave()
		e.wait(`!!document.querySelector("#feature-new_sales") && !document.querySelector("#feature-new_sales input").disabled`)
		e.kitShot("UI02_2c_" + c.line + "_new_sales_saved")
		e.clickSel("a[data-sub='every_policy']")
		e.wait(`!!document.querySelector("#ns-every")`)
		var every string
		e.js(`[...document.querySelectorAll("#ns-every .row")].map((r) => r.textContent + "=" + ((r.querySelector("input") || {}).placeholder || "")).join(";")`, &every)
		if c.line == "ul" && !strings.Contains(every, "From "+c.line) { // the FDA's needed fields are its splits'
			t.Errorf("%s's Every policy: a blank field does not say it comes from %s: %s", c.line, c.line, every)
		}
		e.kitShot("UI02_2c_" + c.line + "_every_policy")
		planPath := filepath.Join(e.td, "sales_"+c.line+"_nb.yaml")
		plan, err := os.ReadFile(planPath)
		if err != nil {
			t.Fatalf("%s: %v", c.line, err)
		}
		for _, no := range []string{"every_policy", "premium_mode", "pay_years", "db_option", "face", "modal_premium"} {
			if strings.Contains(string(plan), no) {
				t.Errorf("%s's plan gives %s:\n%s", c.line, no, plan)
			}
		}
		// The cells as the run reads them.
		l, err := projection.LoadInforceLayout(filepath.Join(e.td, "inforce", c.layout))
		if err != nil {
			t.Fatal(err)
		}
		b, err := loadBasis(filepath.Join(e.td, c.assumptions))
		if err != nil {
			t.Fatal(err)
		}
		inh := &runner.Inherit{Parent: c.line, Inforce: filepath.Join(e.td, "modelpoints_"+c.line+".csv"), Layout: l, Valuation: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)}
		p, err := runner.CheckPlanText(planPath, plan, nil, l, c.product, b, inh)
		if err != nil {
			t.Fatalf("%s: %v", c.line, err)
		}
		for _, cell := range p.Cells {
			mp := cell.ModelPoint
			if mp.PremiumMode != c.mode || mp.PayYears != c.payYears || mp.ModalPremium != c.premium || mp.Face != c.face || mp.UniversalLife.DBOption != c.db {
				t.Errorf("%s cell %d: mode %s, paying %d years, premium %v, face %v, option %q", c.line, cell.Row, mp.PremiumMode, mp.PayYears, mp.ModalPremium, mp.Face, mp.UniversalLife.DBOption)
				break
			}
		}
	}
	e.runAll()
	for _, c := range cases {
		if _, err := os.Stat(filepath.Join(filepath.Dir(e.td), "out", c.line+"_nb")); err != nil {
			t.Errorf("no output folder for %s_nb: %v", c.line, err)
		}
	}
	e.noErrors("new sales inherit")
}

// UI02_2c: a plan the run could not read is not saved, and says why in the
// page's words in a quiet note: a sex split adding up to 90%.
func TestNewSalesRefusalWords(t *testing.T) {
	e := newEnvWith(t, salesProjection)
	e.open("/product/fda/policies/new_sales?start=1")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.typeCell("#ns-sales", 0, 0, "1000")
	e.clickSel("[data-summary-row='Model points']")
	e.wait(`!!document.querySelector(".ns-split[data-split='sex']")`)
	e.typeCell(".ns-split[data-split='sex']", 0, 1, "0.9")
	var saved bool
	e.js(saveClick, &saved)
	e.wait(`!!document.querySelector("#ns-errors")`)
	var got struct {
		Text, Class string
	}
	e.js(`({ Text: document.querySelector("#ns-errors").textContent, Class: document.querySelector("#ns-errors").closest(".note").className })`, &got)
	if !strings.Contains(got.Text, "The sex split adds up to 90%, not 100%.") {
		t.Errorf("the refusal: %q", got.Text)
	}
	for _, key := range []string{"mix.", "splits", "0.9", ".yaml"} {
		if strings.Contains(got.Text, key) {
			t.Errorf("the refusal names %q: %q", key, got.Text)
		}
	}
	if strings.Contains(got.Class, "err") || !strings.Contains(got.Class, "warn") {
		t.Errorf("the refusal's note is %q, want the quiet warn note", got.Class)
	}
	if _, err := os.Stat(filepath.Join(e.td, "sales_fda_nb.yaml")); err == nil {
		t.Error("a plan the run could not read was written")
	}
	e.kitShot("UI02_2c_fda_refusal_words")
	e.noErrors("refusal words")
}
