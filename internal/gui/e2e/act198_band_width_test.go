//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ACT-198 (K35): New sales' Bands of reopens at the width of the issue age
// bands saved, whichever it was, twice; the saved rows are as before. Ages
// that are no 1, 5 or 10 year bands show none, so any width can be picked.
func TestNewSalesBandWidthReopens(t *testing.T) {
	e := newEnvWith(t, salesProjection)
	const age = ".ns-split[data-split='issue_age']"
	const width = "select[aria-label='Band width']"
	type bands struct{ Width, Ages string }
	read := func() bands {
		t.Helper()
		e.wait(`!!document.querySelector("` + width + `")`)
		var b bands
		e.js(`({ Width: document.querySelector("`+width+`").value, Ages: [...document.querySelectorAll("`+age+` input.cell[data-col='0']")].map((i) => i.value).filter(Boolean).join() })`, &b)
		return b
	}
	const page = "/product/term/policies/new_sales/model_points"
	reopen := func() bands {
		t.Helper()
		e.open("/liabilities/products")
		e.reload()
		e.open(page)
		return read()
	}
	plan := filepath.Join(e.td, "sales_term_nb.yaml")

	e.open("/product/term/policies/new_sales?start=1")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.typeCell("#ns-sales", 0, 0, "1000000")
	e.clickSel("[data-summary-row='Model points']")
	e.wait(`!!document.querySelector("` + age + `")`)
	e.typeCell(age, 0, 0, "40-44")
	e.typeCell(age, 0, 1, "0.5")
	e.typeCell(age, 1, 0, "45-49")
	e.typeCell(age, 1, 1, "0.5")
	e.salesSave()

	ones := "40,41,42,43,44,45,46,47,48,49"
	for _, c := range []struct{ width, ages, saved string }{
		{"10", "40-49", "issue_age: {40-49: 1}"},
		{"1", ones, "issue_age: {40: 0.1, 41: 0.1, 42: 0.1, 43: 0.1, 44: 0.1, 45: 0.1, 46: 0.1, 47: 0.1, 48: 0.1, 49: 0.1}"},
		{"5", "40-44,45-49", "issue_age: {40-44: 0.5, 45-49: 0.5}"},
		{"10", "40-49", "issue_age: {40-49: 1}"},
	} {
		reopen()
		e.typeIn(width, c.width)
		e.quietPage()
		e.salesSave()
		text := readText(t, plan)
		if !strings.Contains(text, c.saved) {
			t.Errorf("bands of %s saved as:\n%s", c.width, text)
		}
		for i := range 2 {
			if got := reopen(); got != (bands{c.width, c.ages}) {
				t.Errorf("bands of %s reopened (%d) as %+v", c.width, i+1, got)
			}
		}
		if readText(t, plan) != text {
			t.Errorf("bands of %s: reopening changed the plan", c.width)
		}
		// The saved plan runs.
		e.runLine(filepath.Join(e.td, "e2e_projection.yaml"), "term_nb", t.TempDir())
	}

	// A last band cut short is still the width's; uneven bands are none's.
	replaceIn(t, plan, "issue_age: {40-49: 1}", "issue_age: {40-49: 0.5, 50-54: 0.5}")
	if got := reopen(); got != (bands{"10", "40-49,50-54"}) {
		t.Errorf("a last band cut short: %+v", got)
	}
	replaceIn(t, plan, "issue_age: {40-49: 0.5, 50-54: 0.5}", "issue_age: {40-46: 0.5, 47-54: 0.5}")
	if got := reopen(); got != (bands{"", "40-46,47-54"}) {
		t.Errorf("uneven bands: %+v", got)
	}
	e.typeIn(width, "5")
	e.wait(`document.querySelectorAll("` + age + ` tr:not(.blank) input.cell[data-col='0']").length === 3`)
	if got := read(); got != (bands{"5", "40-44,45-49,50-54"}) {
		t.Errorf("5 picked on uneven bands: %+v", got)
	}
	e.noErrors("bands of")
}
