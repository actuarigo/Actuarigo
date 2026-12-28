//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// blankTerm is newEnv with the term product's lapse rates by policy year
// holding a blank in year 2.
func blankTerm(t *testing.T) *env {
	e := newEnv(t)
	const file = "liability_assumptions_term.yaml"
	raw := e.readFile(file)
	i, j := strings.Index(raw, "  rates_by_policy_year:"), strings.Index(raw, "paid_up_lapse:")
	if i < 0 || j < i {
		t.Fatal("the fixture's lapse rates moved")
	}
	writeTo(t, filepath.Join(e.td, file), raw[:i]+"  rates_by_policy_year: [0.1, ~, 0.05]\n  additive: 0\n"+raw[j:])
	return e
}

// saysBlank counts what the page says of a blank: the table page's note that its
// file does not load, and the banners.
func (e *env) saysBlank() (note, banner int) {
	e.t.Helper()
	var text string
	e.js(`[...document.querySelectorAll("[data-table-loads]")].filter((n) => n.getClientRects().length).map((n) => n.textContent).join(" ")`, &text)
	return strings.Count(text, "is blank"), strings.Count(e.banners(), "is blank")
}

// A list with a blank in it stops no save of another input: the edit is
// written, the list left as it is, and the page says once what the run will
// stop on.
func TestBlankInListLeavesOtherSaves(t *testing.T) {
	e := blankTerm(t)
	e.open("/product/term/lapse")
	box := `[data-key="lapse.additive"] input[type=text]`
	e.wait(`!!document.querySelector(` + jsString(box) + `)`)
	e.typeIn(box, "0.001")
	e.js(saveClick, new(bool))
	got := e.readFile("liability_assumptions_term.yaml")
	for _, want := range []string{"rates_by_policy_year: [0.1, ~, 0.05]", "additive: 0.001"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in the file:\n%s", want, got)
		}
	}
	var field string
	e.js(`document.getElementById("main").textContent`, &field)
	if b := e.banners(); b != "" || !strings.Contains(field, "number 2 in the list is blank: give a number (0 for none)") {
		t.Errorf("above the page: %q; on it: %s", b, field)
	}
}

// The table page never writes a blank year the value of the year before: it
// asks for the number, or for the row to go.
func TestBlankYearIsNotFilledOnTheTablePage(t *testing.T) {
	e := blankTerm(t)
	before := e.readFile("liability_assumptions_term.yaml")
	e.open(lapsePage)
	cell := func(row string) string { return `[data-table-page-of] input[data-row="` + row + `"][data-col="0"]` }
	e.wait(`!!document.querySelector(` + jsString(cell("2")) + `)`)
	if note, banner := e.saysBlank(); note != 1 || banner != 0 {
		t.Errorf("opened, the blank is said %d times in the note and %d in the banners", note, banner)
	}
	e.typeIn(cell("2"), "0.07")
	var saved bool
	e.js(saveClick, &saved)
	if note, banner := e.saysBlank(); note != 1 || banner != 1 {
		t.Errorf("refused, the blank is said %d times in the note and %d in the banners", note, banner)
	}
	if b := e.banners(); saved || !strings.Contains(b, "Policy year 2 is blank. Type its value or remove the row, then save again.") {
		t.Errorf("saved %v, the page says %q", saved, b)
	}
	if e.readFile("liability_assumptions_term.yaml") != before {
		t.Error("the file changed")
	}
	e.typeIn(cell("1"), "0.08")
	e.saveNow("the blank filled")
	if note, banner := e.saysBlank(); note+banner != 0 {
		t.Errorf("filled, the page still says blank: %d, %d", note, banner)
	}
	if got := e.readFile("liability_assumptions_term.yaml"); !strings.Contains(got, "rates_by_policy_year: [0.1, 0.08, 0.07]") {
		t.Errorf("the saved file:\n%s", got)
	}
}

// New sales opens on a plan with a blank month, shows it, and saves it filled.
func TestBlankMonthIsFilledOnNewSales(t *testing.T) {
	e := newEnvWith(t, salesProjection+"  - {name: fda_nb, new_sales_of: fda, new_business: plan.yaml, assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows}\n")
	writeTo(t, filepath.Join(e.td, "plan.yaml"), "cells: nb_cells_fda.csv\nissues:\n  - {from: 2026-02, to: 2026-12, policies_per_month: 5000000}\n  - {from: 2027-01, to: 2028-12, policies_per_year: 50000000}\nsize: annual_premium\nseasonality: [0.1, ~, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.05, 0.05, 0.05, 0.05]\n")
	e.open("/product/fda/policies/new_sales")
	month := `#ns-season input[data-row="1"]`
	e.wait(`!!document.querySelector(` + jsString(month) + `)`)
	if got := e.appFixValue(month); got != "" {
		t.Errorf("the blank month is shown as %q", got)
	}
	e.act350Type(month, "0.1")
	e.salesSave()
	if got := e.readFile("plan.yaml"); !strings.Contains(got, "seasonality: [0.1, 0.1, 0.1,") {
		t.Errorf("the plan:\n%s", got)
	}
}

// An asset class's list by loan year: another input saves with the list left as
// it is, and the blank is filled on the page.
func TestBlankLoanYearOnTheAssetClass(t *testing.T) {
	file := filepath.Join("assets_scheduled", "class_assumptions.yaml")
	const cpr = `[id="field-prepayment.cpr"] input[aria-label$="loan year 2"]`
	open := func() *env {
		e := newCoverageEnv(t)
		e.act422Sub(file, "value: [0, 0.02, 0.05]", "value: [0, ~, 0.05]")
		e.open("/doc/asset_class/" + enc(filepath.Join(e.td, file)))
		e.wait(`!!document.querySelector(` + jsString(cpr) + `)`)
		return e
	}
	e := open()
	if got := e.appFixValue(cpr); got != "" {
		t.Errorf("the blank is shown as %q", got)
	}
	e.act383Put(`[id="field-investment_expense"] input[type=text]`, 0, "0.002")
	e.js(saveClick, new(bool))
	if got := e.readFile(file); !strings.Contains(got, "investment_expense: 0.002\n") || !strings.Contains(got, "value: [0, ~, 0.05]") {
		t.Errorf("another input saved:\n%s", got)
	}
	if b := e.banners(); strings.Count(b, "number 2 in the list is blank") != 1 || strings.Contains(b, "Not saved") {
		t.Errorf("the page says %q", b)
	}
	e = open()
	e.act383Put(cpr, 0, "0.03")
	e.saveNow("the blank filled")
	if got := e.readFile(file); !strings.Contains(got, "value: [0, 0.03, 0.05]") {
		t.Errorf("filled:\n%s", got)
	}
}

// A projection's rule for the records kept, one end of its range blank: shown
// as blank, and Save waits for it.
func TestBlankInAKeepRange(t *testing.T) {
	e := newEnvWith(t, e2eProjection+strings.Replace(keepLine, "assumptions:", "keep_records: [{field: account_value, between: [1, ~]}], assumptions:", 1))
	e.open("/product/spda_a/policies/filter")
	e.wait(`document.getElementById("main").textContent.includes("between 1 and (blank)")`)
	e.clickSel("#keep-rows")
	e.keepDialog()
	const save = "document.querySelector(\"dialog.keeprows [data-keep-save]\").disabled"
	var waits bool
	e.js(save, &waits)
	if !waits {
		t.Error("Save is on while the range has a blank end")
	}
	e.typeIn(`dialog.keeprows [data-keep-high="0"]`, "900000000")
	e.wait("!" + save)
	e.clickSel("dialog.keeprows [data-keep-save]")
	e.wait(`!document.querySelector("dialog.keeprows")`)
	e.wait(`document.getElementById("main").textContent.includes("between 1 and 900000000")`)
}

// A year emptied inside the list is asked for; the last one emptied goes with
// its row.
func TestYearEmptiedOnTheTablePage(t *testing.T) {
	e := blankTerm(t)
	const file = "liability_assumptions_term.yaml"
	writeTo(t, filepath.Join(e.td, file), strings.Replace(e.readFile(file), "[0.1, ~, 0.05]", "[0.1, 0.08, 0.05]", 1))
	e.open(lapsePage)
	cell := func(row string) string { return `[data-table-page-of] input[data-row="` + row + `"][data-col="0"]` }
	e.wait(`!!document.querySelector(` + jsString(cell("2")) + `)`)
	e.typeIn(cell("1"), "")
	var saved bool
	e.js(saveClick, &saved)
	if b := e.banners(); saved || !strings.Contains(b, "Policy year 2 is blank. Type its value or remove the row, then save again.") || !strings.Contains(e.readFile(file), "[0.1, 0.08, 0.05]") {
		t.Errorf("saved %v, the page says %q", saved, b)
	}
	if note, banner := e.saysBlank(); note != 0 || banner != 1 {
		t.Errorf("a year emptied is said %d times in the note and %d in the banners", note, banner)
	}
	e.typeIn(cell("1"), "0.07")
	e.typeIn(cell("2"), "")
	e.saveNow("the last year emptied")
	if got := e.readFile(file); !strings.Contains(got, "rates_by_policy_year: [0.1, 0.07]") {
		t.Errorf("the saved file:\n%s", got)
	}
	// The last row's year and value, both emptied, go too.
	writeTo(t, filepath.Join(e.td, file), strings.Replace(e.readFile(file), "[0.1, 0.07]", "[0.1, 0.08, 0.05]", 1))
	e.open("/home")
	e.open(lapsePage)
	e.wait(`!!document.querySelector(` + jsString(cell("2")) + `)`)
	e.typeIn(cell("2"), "")
	e.typeIn(`[data-table-page-of] input[data-index-cell][data-row="2"]`, "")
	e.saveNow("the last row emptied")
	if got := e.readFile(file); !strings.Contains(got, "rates_by_policy_year: [0.1, 0.08]") {
		t.Errorf("the last row emptied, the saved file:\n%s", got)
	}
}

// An edit above the list moves its line, over a file's own mortality scale.
func TestBlankInListMovedOnThePage(t *testing.T) {
	e := newEnv(t)
	const file = "liability_assumptions_term.yaml"
	raw, err := os.ReadFile("../../../testdata/gui_emitted/" + file)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "  additive: 0\n", "", 1) // the mortality's: the page writes it as a new line
	i, j := strings.Index(text, "  rates_by_policy_year:"), strings.Index(text, "  # Multiplies every lapse rate")
	text = text[:i] + "  rates_by_policy_year: [0.1, ~, 0.05]\n" + text[j:]
	writeTo(t, filepath.Join(e.td, file), text)
	e.open("/product/term/mortality")
	box := `[data-key="mortality.additive"] input[type=text]`
	e.wait(`!!document.querySelector(` + jsString(box) + `)`)
	e.typeIn(box, "0.001")
	e.js(saveClick, new(bool))
	got := e.readFile(file)
	line := func(s string) int { return strings.Count(s[:strings.Index(s, "[0.1, ~, 0.05]")], "\n") }
	if !strings.Contains(got, "additive: 0.001") || !strings.Contains(got, "[0.1, ~, 0.05]") || line(got) == line(text) || strings.Contains(e.banners(), "Not saved") {
		t.Errorf("the page says %q; the file:\n%s", e.banners(), got)
	}
}
