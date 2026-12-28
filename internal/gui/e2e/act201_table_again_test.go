//go:build e2e

package e2e

import (
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// ACT-201: a table of model points, then Built from splits, then a table
// again. The same points take the first table's file as it is, with no
// question. Other points ask: Use this file brings the first table back;
// another name writes a second file. The first file's bytes never change.
//
// While Use this file is being saved the page takes no typing, so nothing
// typed can be reported saved and then dropped: it opens again on the kept
// points, and the next edit is saved to them.
func TestSalesTableAgain(t *testing.T) {
	e := newEnvWith(t, salesProjection)
	const (
		route = "/product/term/policies/new_sales/model_points"
		cells = "sales_term_nb_cells.csv"
		head  = `plan_code\tSex\tissue_age\tpremium_mode\tpay_years\tmodal_premium\tcoverage_years\tface\tShare %\n`
		first = `T10\tM\t40\tannual\t10\t300\t10\t100000\t60%\nT20\tF\t45\tannual\t20\t500\t20\t100000\t40%\n`
		other = `T10\tM\t41\tannual\t10\t310\t10\t100000\t100%\n`
	)
	shown := map[string]string{"A table": `!!document.querySelector("#mix-table")`, "Built from splits": `!!document.querySelector(".ns-split")`}
	choose := func(way string) {
		t.Helper()
		e.wait(`!!document.querySelector("[aria-label='Model points are']")`)
		e.setSeg("Model points are", way)
		e.js(`new Promise((r) => setTimeout(() => { const b = [...document.querySelectorAll("dialog .dfoot button")].find((x) => x.textContent === "Replace"); if (b) b.click(); r(true); }, 300))`, nil)
		e.wait(`!document.querySelector("dialog") && ` + shown[way])
	}
	paste := func(rows string) {
		t.Helper()
		choose("A table")
		e.clickSel("#paste")
		e.wait(`!!document.querySelector("dialog #paste-text")`)
		e.js(`(() => { document.querySelector("#paste-text").value = "`+head+rows+`"; return true; })()`, nil)
		e.click("dialog .dfoot", "Paste")
		e.wait(`!document.querySelector("dialog")`)
	}
	press := func() { e.js(`(() => { document.getElementById("btnSave").click(); return true; })()`, nil) }
	points := func() []string {
		t.Helper()
		e.coldOpen(route)
		e.wait(`!!document.querySelector("#mix-table input.cell")`)
		var out []string
		e.js(`[...document.querySelectorAll("#mix-table tr:not(.blank) input.cell[data-col='2']")].map((i) => i.value).filter(Boolean)`, &out)
		return out
	}
	splits := func() {
		t.Helper()
		e.coldOpen(route)
		choose("Built from splits")
		// One term at ages it can be sold at: the default splits cross every
		// plan and age the fixture holds, some past their cover.
		const age = ".ns-split[data-split='issue_age']"
		e.typeCell(age, 0, 0, "40-44")
		e.typeCell(age, 0, 1, "0.5")
		e.typeCell(age, 1, 0, "45-49")
		e.typeCell(age, 1, 1, "0.5")
		e.salesSave()
		e.coldOpen(route)
		e.wait(`!!document.querySelector(".ns-split")`)
		if plan := e.filesOf("sales_term_nb.yaml")["sales_term_nb.yaml"]; strings.Contains(plan, "cells:") {
			t.Fatalf("Built from splits still names the table:\n%s", plan)
		}
	}

	e.open("/product/term/policies/new_sales?start=1")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.typeCell("#ns-sales", 0, 0, "120")
	e.js(`(() => { location.hash = "#`+route+`"; return true; })()`, nil)
	paste(first)
	e.salesSave()
	kept := e.filesOf(cells)
	if kept[cells] == "" {
		t.Fatal("no cells file")
	}
	flows, _ := e.salesRun("term_nb")

	// The same points.
	splits()
	paste(first)
	e.salesSave()
	e.sameFiles("the same points", kept)
	if got := points(); !slices.Equal(got, []string{"40", "45"}) {
		t.Errorf("the same points reopen as %v", got)
	}
	if got, _ := e.salesRun("term_nb"); got != flows {
		t.Error("the same points do not run as they did")
	}

	// Other points: cancel, then the file kept.
	splits()
	plan := e.filesOf("sales_term_nb.yaml", cells)
	paste(other)
	press()
	text, name := e.keptDialog()
	if !strings.Contains(text, cells) || name != "sales_term_nb_cells_2" {
		t.Errorf("the question: %q, %q", text, name)
	}
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)
	e.sameFiles("canceled", plan)
	press()
	e.keptDialog()
	e.click("dialog .dfoot", "Use these files")
	e.wait(salesClean)
	e.sameFiles("the file kept", kept)
	if got := points(); !slices.Equal(got, []string{"40", "45"}) {
		t.Errorf("the kept points reopen as %v", got)
	}

	// The same choice, its save held while the user goes on typing.
	splits()
	paste(other)
	press()
	e.keptDialog()
	e.js(`(() => {
		const send = window.fetch;
		window.fetch = async function (...args) {
			if (String(args[0]).includes("/api/") && args[1]?.method === "POST" && JSON.parse(args[1].body || "{}").use_kept) {
				window.heldKept = true;
				await new Promise((r) => (window.letGo = r));
			}
			return send.apply(this, args);
		};
		return true;
	})()`, nil)
	e.click("dialog .dfoot", "Use these files")
	e.wait(`window.heldKept && !document.querySelector("dialog")`)
	const age = `#mix-table input.cell[data-row="0"][data-col="2"]`
	var xy []float64
	e.js(`(() => { const i = document.querySelector('`+age+`'); i.scrollIntoView({ block: "center" }); const b = i.getBoundingClientRect(); return [b.x + b.width / 2, b.y + b.height / 2]; })()`, &xy)
	if err := chromedp.Run(e.ctx, chromedp.MouseClickXY(xy[0], xy[1]), chromedp.KeyEvent("77")); err != nil {
		t.Fatal(err)
	}
	var typed string
	e.js(`document.querySelector('`+age+`').value`, &typed)
	if typed != "41" {
		t.Errorf("the page took %q while the kept file was being saved", typed)
	}
	e.js(`(() => { window.letGo(); return true; })()`, nil)
	e.wait(salesClean + ` && document.querySelector('` + age + `')?.value === "40"`)
	e.sameFiles("typing during the save", kept)
	e.typeCell("#mix-table", 0, 2, "42")
	e.salesSave()
	if got := points(); !slices.Equal(got, []string{"42", "45"}) {
		t.Errorf("an edit of the kept points reopens as %v", got)
	}
	e.typeCell("#mix-table", 0, 2, "40")
	e.salesSave()
	e.sameFiles("the edit put back", kept)

	// Other points in a file of another name, then edited there.
	splits()
	paste(other)
	press()
	e.keptDialog()
	e.click("dialog .dfoot", "Save under this name")
	e.wait(salesClean)
	e.sameFiles("another name", kept)
	if got := points(); !slices.Equal(got, []string{"41"}) {
		t.Errorf("the other points reopen as %v", got)
	}
	if got, _ := e.salesRun("term_nb"); got == flows {
		t.Error("the other points run as the first")
	}
	paste(first)
	e.salesSave()
	e.sameFiles("an edit of the second table", kept)
	if got := e.filesOf("sales_term_nb_cells_2.csv")["sales_term_nb_cells_2.csv"]; got != kept[cells] {
		t.Errorf("the second table:\n%s", got)
	}
	e.noErrors("a table of model points again")
}
