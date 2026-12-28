//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// ACT-383: what is typed is saved, or the save is refused naming the box;
// what is saved is what the run uses.

// act383Run is a line's aggregate cash flows, run from the model's files.
func (e *env) act383Run(line string) string {
	e.t.Helper()
	out := e.t.TempDir()
	if err := runner.Run(context.Background(), runner.Options{Projection: filepath.Join(e.td, "e2e_projection.yaml"), Lines: line, Nonforfeiture: "none", Financials: "none", Out: out, Workers: 2, Batch: 100}); err != nil {
		e.t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(out, line, "aggregate_cashflows.csv"))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(raw)
}

// act383Refused presses Save: it is refused, the page names text and box in
// words, and no file changes.
func (e *env) act383Refused(text, box string, files map[string]string) {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	b := e.banners()
	if saved || !strings.Contains(b, "“"+text+"” in "+box) {
		e.t.Errorf("%s in %s: saved %v, the page says %q", text, box, saved, b)
	}
	if d := act350Texts(files, moreFiles(e.td)); d != "" {
		e.t.Errorf("%s in %s: Save changed the files:\n%s", text, box, d)
	}
}

// The projection with a whole life product.
const act383WL = e2eProjection + "  - {name: wl, product: whole_life, inforce: modelpoints_wl.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_wl.yaml, reserve_method: pv_cash_flows}\n"

const act383Grid = "issue_age,policy_year,rate\n30,1,0.09\n30,2,0.08\n30,3,0.07\n50,1,0.06\n50,2,0.05\n50,3,0.04\n"

// A table page: text that is not a number in a column's heading, a row's
// index or a cell. Save left the column or the row out of the file, the
// numbers already there with it.
func TestTableTextThatIsNotANumber(t *testing.T) {
	for _, c := range []struct{ name, box, said, good, want string }{
		{"column heading", `input[data-col-index="2"]`, "Policy year, column 3", "4", "30,4,0.07"},
		{"row index", `input[data-index-cell][data-row="1"]`, "Issue age, row 2", "55", "55,2,0.05"},
		{"cell", `input[data-row="1"][data-col="1"]`, "Issue age 50, policy year 2", "0.055", "50,2,0.055"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := termLapseCSV(t)
			writeTo(t, filepath.Join(e.td, "lapse.csv"), act383Grid)
			e.open(lapsePage)
			box := "[data-table-page-of] " + c.box
			e.wait(`!!document.querySelector(` + jsString(box) + `)`)
			files := moreFiles(e.td)
			for _, text := range []string{"0x10", "1_000", "3x"} { // as the loader's parser, yamlx.ParseFinite
				e.act350Type(box, text)
				e.act383Refused(text, c.said, files)
			}
			// The grid not drawn, over the search's results: refused as well.
			e.railSearch("commission")
			e.act383Refused("3x", c.said, files)
			e.railSearch("")
			e.wait(`(document.querySelector(` + jsString(box) + `) || {}).value === "3x"`)
			e.act350Type(box, c.good)
			e.saveNow(c.good)
			if got := e.readFile("lapse.csv"); !strings.Contains(got, c.want+"\n") || strings.Count(got, "\n") < 7 {
				t.Errorf("corrected to %s, the file:\n%s", c.good, got)
			}
			after := e.readFile("lapse.csv")
			e.open("/liabilities/products")
			e.open(lapsePage)
			e.wait(`(document.querySelector(` + jsString(box) + `) || {}).value === "` + c.good + `"`)
			// Opened again and left blank, the cell's row, or the blank
			// heading's column, is left out and said, as before: Save goes on.
			e.act350Type(box, "")
			e.wait(`!!document.querySelector("[data-table-left-out]")`)
			e.saveNow("left blank")
			left := "issue_age,policy_year,rate\n30,1,0.09\n30,2,0.08\n30,3,0.07\n"
			if c.name == "column heading" {
				left = "issue_age,policy_year,rate\n30,1,0.09\n30,2,0.08\n50,1,0.06\n50,2,0.05\n"
			}
			if got := e.readFile("lapse.csv"); got != left {
				t.Errorf("left blank, the file:\n%s\nwant\n%s", got, left)
			}
			writeTo(t, filepath.Join(e.td, "lapse.csv"), after)
			// The run reads it as a file written by hand does.
			got := e.act383Run("term")
			hand := map[string]string{"column heading": strings.ReplaceAll(act383Grid, ",3,", ",4,"), "row index": strings.ReplaceAll(act383Grid, "50,", "55,"),
				"cell": strings.Replace(act383Grid, "50,2,0.05\n", "50,2,0.055\n", 1)}[c.name]
			writeTo(t, filepath.Join(e.td, "lapse.csv"), hand)
			if want := e.act383Run("term"); got != want {
				t.Error("the run of the saved table is not that of the same table written by hand")
			}
		})
	}
}

// New sales by period: a growth that is not a number was saved as none.
func TestSalesGrowthThatIsNotANumber(t *testing.T) {
	e := newEnvWith(t, salesProjection+"  - {name: fda_nb, new_sales_of: fda, new_business: nb_fda.yaml, assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows}\n")
	const route, box = "/product/fda/policies/new_sales", `#ns-sales [data-sheet="Sales by period"] input[data-row="1"][data-col="4"]`
	open := func() {
		e.open(route)
		e.wait(`!!document.querySelector(` + jsString(box) + `)`)
	}
	open()
	files := moreFiles(e.td)
	for _, text := range []string{"3%", "0.03x"} {
		e.act350Type(box, text)
		e.act383Refused(text, "Growth a year", files)
		if got := e.appFixValue(box); got != text {
			t.Errorf("%s: after Save the box holds %q", text, got)
		}
	}
	// Leaving the page asks (its own question); kept, the text is there.
	e.js(`location.hash = "#/product/fda/modeling"`, nil)
	e.wait(`!!document.querySelector("dialog[open]")`)
	e.click("dialog .dfoot", "Keep editing")
	e.wait(`!document.querySelector("dialog[open]") && location.hash.startsWith("#` + route + `")`)
	e.act383Refused("0.03x", "Growth a year", files)
	e.act350Type(box, "0.03")
	e.salesSave()
	if got := e.readFile("nb_fda.yaml"); !strings.Contains(got, "growth_per_year: 0.03") {
		t.Fatalf("the plan:\n%s", got)
	}
	e.open("/liabilities/products")
	open()
	if got := e.appFixValue(box); got != "0.03" {
		t.Errorf("reopened, the box holds %q", got)
	}
	got := e.act383Run("fda_nb")
	writeTo(t, filepath.Join(e.td, "nb_fda.yaml"), strings.Replace(files["nb_fda.yaml"], "growth_per_year: 0.05", "growth_per_year: 0.03", 1))
	if want := e.act383Run("fda_nb"); got != want {
		t.Error("the run of the saved plan is not that of the plan written by hand with 0.03")
	}
	writeTo(t, filepath.Join(e.td, "nb_fda.yaml"), files["nb_fda.yaml"])
	if e.act383Run("fda_nb") == got {
		t.Error("the run does not read the growth: 0.05 and 0.03 agree")
	}
}

// Mortality improvement's rate outside -1 to 1: the box said so and Save
// went on with the rate before it.
func TestImprovementRateOutOfRange(t *testing.T) {
	e := newEnvWith(t, act383WL)
	const route, box, file = "/product/wl/mortality", `#main [data-improvement] [data-part="rate"] input`, "liability_assumptions_wl.yaml"
	open := func() {
		e.open(route)
		e.wait(`!!document.querySelector(` + jsString(box) + `)`)
	}
	open()
	files := moreFiles(e.td)
	refused := func(text string) {
		t.Helper()
		var saved bool
		e.js(saveClick, &saved)
		if saved {
			t.Errorf("%s: Save was taken", text)
		}
		if d := act350Texts(files, moreFiles(e.td)); d != "" {
			t.Errorf("%s: Save changed the files:\n%s", text, d)
		}
	}
	for _, text := range []string{"1.5", "-1", "3%"} {
		e.act350Type(box, text)
		refused(text)
		if got := e.appFixValue(box); got != text {
			t.Errorf("%s: after Save the box holds %q", text, got)
		}
	}
	e.act350Type(box, "1.5")
	e.act350To("/product/wl/modeling")
	refused("1.5")
	e.wait(`location.hash === "#` + route + `" && document.querySelector(` + jsString(box) + `)?.value === "1.5"`)
	if b := e.banners(); !strings.Contains(b, "“1.5” in Improves by") || !strings.Contains(b, "must be between -1 and 1") {
		t.Errorf("from another section, the page says %q", b)
	}
	e.act350Type(box, "0.02")
	e.appFixSave()
	e.open("/liabilities/products")
	open()
	if got := e.appFixValue(box); got != "0.02" {
		t.Errorf("reopened, the box holds %q", got)
	}
	got := e.act383Run("wl")
	writeTo(t, filepath.Join(e.td, file), strings.Replace(files[file], "    rate: 0.01\n    type: generational", "    rate: 0.02\n    type: generational", 1))
	if want := e.act383Run("wl"); got != want {
		t.Error("the run of the saved rate is not that of 0.02 written by hand")
	}
	writeTo(t, filepath.Join(e.td, file), files[file])
	if e.act383Run("wl") == got {
		t.Error("the run does not read the rate: 0.01 and 0.02 agree")
	}
}

// A choice on Value in a sensitivity whose base leaves it blank: its
// options to pick from, not a box to type in.
func TestSensitivityChoiceWithNoBase(t *testing.T) {
	e := newEnv(t)
	e.sn4Create(`{name: "act383", lines: ["ul"]}`)
	const field = `[id="field-premium.mode"] .num`
	e.open(sensRoute("act383", "ul", "premiums"))
	e.wait(`!!document.querySelector(` + jsString(field) + `)`)
	e.sensPick(field, "value")
	var options string
	e.js(`[...(document.querySelector(`+jsString(field+" select")+`)?.options ?? [])].map((o) => o.value).join(" ")`, &options)
	if !strings.Contains(options, "annual") || !strings.Contains(options, "monthly") {
		t.Fatalf("on Value, the choices are %q", options)
	}
	before := e.readFile("sens/ul_act383.yaml")
	e.js(`(() => { const s = document.querySelector(`+jsString(field+" select")+`); s.value = "monthly"; s.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`, nil)
	e.appFixSave()
	got := e.readFile("sens/ul_act383.yaml")
	if !strings.Contains(got, "mode: monthly") || bytes.Equal([]byte(before), []byte(got)) {
		t.Errorf("the saved sensitivity:\n%s", got)
	}
	e.open("/liabilities/products")
	e.open(sensRoute("act383", "ul", "premiums"))
	e.wait(`document.querySelector(` + jsString(field+" select") + `)?.value === "monthly"`)
	// Value picked and nothing chosen: on Base again.
	e.sensPick(field, "base")
	if e.dialogText() != "" {
		e.click("dialog .dfoot", "Use the base")
	}
	e.wait(`document.querySelector(` + jsString(field) + `)?.dataset.source === "base"`)
	e.sensPick(field, "value")
	e.js(`(() => { const s = document.querySelector(`+jsString(field+" select")+`); s.focus(); s.blur(); return true; })()`, nil)
	e.wait(`document.querySelector(` + jsString(field) + `)?.dataset.source === "base"`)
}

// A tenor heading or row says so.
func TestTableTextThatIsNotATenor(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", ebsRunFile, ownTableFixture)
	csv := filepath.Join(e.td, "reporting", "ebs", "reporting", "ebs", "curves", "2026-01-31", "risk_free.csv")
	before := string(mustRead(t, csv))
	openOwnTable(e)
	e.act350Type(`[data-table-page-of] input[data-index-cell][data-row="1"]`, "7q")
	var saved bool
	e.js(saveClick, &saved)
	if b := e.banners(); saved || !strings.Contains(b, "“7q” in Tenor, row 2 is not a tenor") {
		t.Errorf("saved %v, the page says %q", saved, b)
	}
	if got := string(mustRead(t, csv)); got != before {
		t.Errorf("the table was written:\n%s", got)
	}
}

// act383Sales is a model whose fda line has a sales plan (its issues and
// what follows them) over the fixture's cells, its New sales page open.
func act383Sales(t *testing.T, issues string) (*env, func()) {
	t.Helper()
	e := newEnvWith(t, salesProjection+"  - {name: fda_nb, new_sales_of: fda, new_business: plan.yaml, assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows}\n")
	writeTo(t, filepath.Join(e.td, "plan.yaml"), "cells: nb_cells_fda.csv\nissues:\n"+issues+"size: annual_premium\n")
	open := func() {
		e.open("/liabilities/products")
		e.open("/product/fda/policies/new_sales")
		e.wait(`!!document.querySelector("#ns-sales [data-sheet]")`)
	}
	open()
	return e, open
}

const act383Years = "  - {from: 2027-01, to: 2027-12, policies_per_year: 100}\n  - {from: 2028-01, to: 2028-12, policies_per_year: 200}\n  - {from: 2029-01, to: 2029-12, policies_per_year: 300}\n"

const act383Periods = "  - {from: 2026-02, to: 2026-12, policies_per_month: 5000000}\n  - {from: 2027-01, to: 2028-12, policies_per_year: 50000000, growth_per_year: 0.05}\n"

// act383Text types text in the grid's text view, over what it holds.
func (e *env) act383Text(grid, text string) {
	e.t.Helper()
	e.js(`(() => { const g = document.querySelector(`+jsString(grid)+`); if (!g.querySelector("textarea")) g.querySelector("[data-sheet-text]").click(); const a = g.querySelector("textarea"); a.focus(); a.value = `+jsq(text)+`; a.dispatchEvent(new Event("input", { bubbles: true })); a.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`, nil)
}

// act383Said presses Save: refused, words on the page, no file changed.
func (e *env) act383Said(words string, files map[string]string) {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	var page string
	e.js(`document.getElementById("banners").textContent + " " + document.getElementById("main").textContent`, &page)
	if saved || !strings.Contains(page, words) {
		e.t.Errorf("saved %v, and the page does not say %q (%s)", saved, words, e.banners())
	}
	if d := act350Texts(files, moreFiles(e.td)); d != "" {
		e.t.Errorf("the refused Save changed the files:\n%s", d)
	}
}

// The grid's text view: text that is not a number was read as a blank, and
// saved as 0 sales; a blank between two commas moved the years after it.
func TestSalesByYearAsText(t *testing.T) {
	e, open := act383Sales(t, act383Years)
	const grid = `#ns-sales [data-sheet="Sales by year"]`
	files := moreFiles(e.td)
	e.act383Text(grid, "100, 12o, 300")
	e.act383Said("row 2 — you typed 12o", files)
	e.js(`document.querySelector(`+jsString(grid+" [data-sheet-text]")+`).click()`, nil)
	e.act383Refused("12o", "Single premium sold", files)
	e.act383Text(grid, "100, 120, 300")
	e.salesSave()
	open()
	for i, want := range []string{"100", "120", "300"} {
		if got := e.appFixValue(grid + ` input[data-row="` + itoa(i) + `"]`); got != want {
			t.Errorf("reopened, year %d holds %q, want %s", i+1, got, want)
		}
	}
	if got := e.readFile("plan.yaml"); strings.Count(got, "policies_per_year") != 3 || !strings.Contains(got, "policies_per_year: 120") {
		t.Errorf("the plan:\n%s", got)
	}
	// A blank still saves: no sales that year, the years after it in place.
	e.act383Text(grid, "100, , 300")
	e.salesSave()
	// (Each row stays on its one line, as the file has it.)
	if got, want := e.readFile("plan.yaml"), strings.Replace(act383Years, "policies_per_year: 200", "policies_per_year: 0", 1); !strings.Contains(got, want) {
		t.Errorf("the second year blank, the plan:\n%s", got)
	}
	if held := jsonText(t, savedKey(t, filepath.Join(e.td, "plan.yaml"), "issues")); held != `[{"from":"2027-01","policies_per_year":100,"to":"2027-12"},{"from":"2028-01","policies_per_year":0,"to":"2028-12"},{"from":"2029-01","policies_per_year":300,"to":"2029-12"}]` {
		t.Errorf("the second year blank, the plan holds %s", held)
	}
	open()
	for i, want := range []string{"100", "0", "300"} {
		if got := e.appFixValue(grid + ` input[data-row="` + itoa(i) + `"]`); got != want {
			t.Errorf("the second year blank, reopened, year %d holds %q, want %q", i+1, got, want)
		}
	}
}

// The same by period, where the text view also blanked From, To and Per;
// text typed or pasted in a cell; a growth left blank.
func TestSalesByPeriodAsTextAndPasted(t *testing.T) {
	e, open := act383Sales(t, act383Periods)
	const grid = `#ns-sales [data-sheet="Sales by period"]`
	cell := func(row, col int) string {
		return grid + ` input[data-row="` + itoa(row) + `"][data-col="` + itoa(col) + `"]`
	}
	files := moreFiles(e.td)
	e.act350Type(cell(1, 2), "5x")
	e.act383Refused("5x", "Amount", files)
	e.js(`document.querySelector(`+jsString(grid+" [data-sheet-text]")+`).click()`, nil)
	for range 2 { // and it stays refused: nothing is dropped
		e.act383Said("in Amount, row 2 — you typed 5x", files)
	}
	e.act383Text(grid, "2026-02\t2026-12\t5000000\tmonth\t0\n2027-01\t2028-12\t50000000\tyear\t0.03\n")
	e.salesSave()
	if got := e.readFile("plan.yaml"); !strings.Contains(got, "from: 2027-01") || !strings.Contains(got, "growth_per_year: 0.03") || !strings.Contains(got, "policies_per_month: 5000000") {
		t.Errorf("saved from the text view, the plan:\n%s", got)
	}
	open()
	if got := e.appFixValue(cell(1, 4)); got != "0.03" {
		t.Errorf("reopened, the growth is %q", got)
	}
	// Pasted cells: no key was typed in them.
	files = moreFiles(e.td)
	e.js(`(() => { const i = document.querySelector(`+jsString(cell(1, 2))+`), d = new DataTransfer(); d.setData("text", "100\tyear\t3%"); i.focus(); i.dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true })); return true; })()`, nil)
	e.act383Refused("3%", "Growth a year", files)
	// Another page of the sales, the grid not drawn: refused in words too.
	e.act350To("/product/fda/policies/new_sales/model_points")
	e.act383Said("“3%” in Growth a year, row 2 of sales by period, is not a number", files)
	e.act350To("/product/fda/policies/new_sales")
	if got := e.appFixValue(cell(1, 4)); got != "3%" {
		t.Errorf("back on the grid, the growth is %q", got)
	}
	e.act350Type(cell(1, 4), "")
	e.salesSave()
	if got := e.readFile("plan.yaml"); strings.Contains(got, "growth_per_year") || !strings.Contains(got, "policies_per_year: 100") {
		t.Errorf("the growth left blank, the plan:\n%s", got)
	}
}

// Each month's share, and the mix's shares.
func TestSalesSharesThatAreNotNumbers(t *testing.T) {
	e, open := act383Sales(t, act383Periods+"seasonality: [0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.05, 0.05, 0.05, 0.05]\n")
	const month, share = `#ns-season input[data-row="1"]`, `#mix-table input[data-row="1"][aria-label^="Share"]`
	files := moreFiles(e.td)
	e.act350Type(month, "10%")
	e.act383Refused("10%", "Share of the year", files)
	e.act350Type(month, "0.12")
	e.act350Type(`#ns-season input[data-row="2"]`, "0.08")
	e.salesSave()
	open()
	if got := e.appFixValue(month); got != "0.12" {
		t.Errorf("reopened, February's share is %q", got)
	}
	e.act350To("/product/fda/policies/new_sales/model_points")
	e.wait(`!!document.querySelector(` + jsString(share) + `)`)
	files = moreFiles(e.td)
	e.act350Type(share, "0.3x")
	e.act383Refused("0.3x", "Share", files)
	e.act350To("/product/fda/policies/new_sales")
	e.act383Said("“0.3x” in Share, row 2 of model points, is not a number", files)
	e.act350To("/product/fda/policies/new_sales/model_points")
	e.wait(`!!document.querySelector(` + jsString(share) + `)`)
	if got := e.appFixValue(share); got != "0.3x" {
		t.Errorf("back on the mix, the share is %q", got)
	}
	e.act350Type(share, "0.25")
	e.act350Type(strings.Replace(share, `"1"`, `"2"`, 1), "0.25")
	e.salesSave()
	open()
	e.act350To("/product/fda/policies/new_sales/model_points")
	e.wait(`!!document.querySelector(` + jsString(share) + `)`)
	if got := e.appFixValue(share); got != "0.25" {
		t.Errorf("reopened, the share is %q", got)
	}
	if got := e.readFile("nb_cells_fda.csv"); strings.Count(got, "0.25\n") != 2 {
		t.Errorf("the cells:\n%s", got)
	}
}

// An improvement rate left blank saves, as a rate of 0.
func TestImprovementRateBlank(t *testing.T) {
	e := newEnvWith(t, act383WL)
	const box, file = `#main [data-improvement] [data-part="rate"] input`, "liability_assumptions_wl.yaml"
	e.open("/product/wl/mortality")
	e.act350Type(box, "")
	e.appFixSave()
	got := e.act383Run("wl")
	writeTo(t, filepath.Join(e.td, file), strings.Replace(e.readFile(file), "    rate: 0\n    type: generational", "    type: generational", 1))
	if strings.Contains(e.readFile(file), "    rate: 0\n    type") {
		t.Fatal("the rate is still in the file")
	}
	if want := e.act383Run("wl"); got != want {
		t.Error("a blank rate, saved as 0, does not run as the rate left out")
	}
}
