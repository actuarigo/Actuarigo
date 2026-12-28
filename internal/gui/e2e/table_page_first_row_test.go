//go:build e2e

package e2e

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A value typed in a row added on a table page is saved. The first row added
// to a list that has none (a Varies by row left blank) is the list's first
// year: with a blank year the save would leave it out. A row added after
// others is the next year.
func TestTablePageKeepsAValueTyped(t *testing.T) {
	const year, cell = `[data-table-page-of] input[data-index-cell][data-row='%']`, `[data-table-page-of] input[data-row='%'][data-col='0']`
	at := func(sel, row string) string { return strings.Replace(sel, "%", row, 1) }
	const fia, item = "liability_assumptions_fia.yaml", "strategies/7"
	const female = "{sex: female, value: [1.1, 1.2]}"
	const row = `[data-strategy=SPEC_3Y] [data-row="credit_multiplier_by_policy_year"]`

	t.Run("a sensitivity's row on the product", func(t *testing.T) {
		e := newItemSrcEnv(t)
		path := e.sensFile("first", fia)
		writeTo(t, path, kb8Read(t, path)+"fixed_indexed_annuity:\n  strategies:\n    change_by_name:\n      - name: SPEC_3Y\n        method: specified\n        credit_multiplier_by_policy_year:\n          - "+female+"\n          - {sex: male, from_base: true}\n          - {from_base: true}\n")
		e.addSens("first", "fia", path)
		read := func() string { return kb8Read(t, path) }
		open := func() {
			t.Helper()
			e.coldOpen(sensRoute("first", "fia", item))
			e.wait(`!!document.querySelector(` + jsString(row+" [data-varied-toggle]") + `)`)
			if !e.has(row + ` [data-branch="male"]`) {
				e.clickSel(row + " [data-varied-toggle]")
			}
			e.wait(`!!document.querySelector(` + jsString(row+` [data-branch="male"]`) + `)`)
			e.sensPick(row+` [data-branch="male"]`, "more:By policy year")
			e.wait(`!!document.querySelector("[data-table-page-of] [data-row-add]")`)
		}
		open()
		e.clickSel("[data-table-page-of] [data-row-add]")
		e.wait(`!!document.querySelector("` + at(cell, "0") + `")`)
		var first string
		e.js(`document.querySelector("`+at(year, "0")+`").value`, &first)
		if first != "1" {
			t.Errorf("the first row added is policy year %q, want 1", first)
		}
		e.typeIn(at(cell, "0"), "1.3")
		e.saveNow("the rate typed")
		if got := read(); !strings.Contains(got, "{sex: male, value: [1.3]}") || !strings.Contains(got, female) {
			t.Errorf("the rate typed is not in the file:\n%s", got)
		}
		open()
		e.wait(`document.querySelector("` + at(cell, "0") + `")?.value === "1.3"`)
		e.noErrors("the first row")
	})
	t.Run("a product's blank list", func(t *testing.T) {
		e := newItemSrcEnv(t)
		text := e.readFile(fia)
		i := strings.Index(text, "    - name: SPEC_3Y")
		j := i + strings.Index(text[i:], "\n") + 1
		e.writeTable(fia, text[:j]+"      credit_multiplier_by_policy_year:\n        - "+female+"\n        - {sex: male, value: []}\n        - {value: [1]}\n"+text[j:])
		e.coldOpen("/product/fia/strategies/table:fixed_indexed_annuity.strategies[7].credit_multiplier_by_policy_year?for=male")
		e.wait(`!!document.querySelector("[data-table-page-of] [data-row-add]")`)
		e.clickSel("[data-table-page-of] [data-row-add]")
		e.wait(`!!document.querySelector("` + at(cell, "0") + `")`)
		e.typeIn(at(cell, "0"), "1.3")
		e.saveNow("the rate typed")
		if got := e.readFile(fia); !strings.Contains(got, "{sex: male, value: [1.3]}") {
			t.Errorf("the rate typed is not in the file:\n%s", got[i:i+500])
		}
		e.noErrors("the first row")
	})
	// A table that has rows: one added after them.
	last := func(t *testing.T, e *env, page, file string) {
		t.Helper()
		read := func() string { return kb8Read(t, file) }
		e.open(page)
		e.wait(`!!document.querySelector("[data-table-page-of] [data-row-add]")`)
		var n string
		e.js(`String(document.querySelectorAll("[data-table-page-of] [data-index-cell]").length)`, &n)
		e.clickSel("[data-table-page-of] [data-row-add]")
		e.wait(`!!document.querySelector("` + at(cell, n) + `")`)
		var before, added string
		e.js(`[...document.querySelectorAll("[data-table-page-of] [data-index-cell]")].at(-2).value`, &before)
		e.js(`document.querySelector("`+at(year, n)+`").value`, &added)
		if x, err := strconv.Atoi(before); err != nil || added != strconv.Itoa(x+1) {
			t.Errorf("the row added after %q is %q, want the next", before, added)
		}
		e.typeIn(at(cell, n), "0.0123")
		e.saveNow("the rate typed")
		if got := read(); !strings.Contains(got, "0.0123") {
			t.Errorf("the rate typed is not in %s:\n%s", file, got)
		}
		e.noErrors("a row added")
	}
	t.Run("a list, a row added", func(t *testing.T) {
		e := newEnv(t)
		last(t, e, lapsePage, filepath.Join(e.td, "liability_assumptions_term.yaml"))
	})
	t.Run("a table file, a row added", func(t *testing.T) {
		e := termLapseCSV(t)
		last(t, e, lapsePage, filepath.Join(e.td, "lapse.csv"))
	})
	t.Run("an asset class, a row added", func(t *testing.T) {
		e, model := newClassesEnv(t)
		e.open("/assets/classes")
		last(t, e, "/asset/Commercial%20mortgage%20loans/prepayments/table:prepayment.cpr", filepath.Join(model, "assets", "mortgage_assumptions.yaml"))
	})
}
