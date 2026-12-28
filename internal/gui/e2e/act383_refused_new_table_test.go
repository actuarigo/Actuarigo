//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ACT-383: a new table whose save is refused left its file in the model's
// tables folder, read by nothing. The file is taken back, the page stays
// the new table's with its cells, and the next save writes both.
func TestRefusedNewTableLeavesNoFile(t *testing.T) {
	const (
		route = "/asset/Commercial%20mortgage%20loans/prepayments"
		key   = "/table:prepayment.cpr"
		cell  = "[data-table-page-of] input[data-row='0'][data-col='0']"
		csv   = "assets/tables/mortgage_assumptions_prepayment_cpr.csv"
	)
	e, model := newClassesEnv(t)
	e.open("/assets/classes")
	e.wait(`!!document.querySelector(".pcard[data-class]")`)
	e.open(route + key + "?new=1")
	e.wait(`!!document.querySelector("` + cell + `")`)
	files := moreFiles(model)
	for range 2 { // and the same refused again
		e.act350Type(cell, "1.5")
		var saved bool
		e.js(saveClick, &saved)
		e.wait(`document.body.textContent.includes("looks wrong")`)
		now := moreFiles(model)
		if d := act350Texts(files, now); saved || d != "" || len(now) != len(files) {
			t.Fatalf("saved %v, the files changed:\n%s", saved, d)
		}
		if b := e.banners(); strings.Contains(b, "Saved all the same") {
			t.Errorf("the page says %q", b)
		}
		e.wait(`location.hash.endsWith("?new=1") && document.querySelector("` + cell + `").value === "1.5" && !document.getElementById("unsaved").classList.contains("hidden")`)
	}
	e.act350Type(cell, "0.07")
	e.saveNow("corrected")
	now := moreFiles(model)
	if !strings.Contains(now[filepath.FromSlash(csv)], "\n0.07\n") || !strings.Contains(now[filepath.FromSlash("assets/mortgage_assumptions.yaml")], "tables/mortgage_assumptions_prepayment_cpr.csv") {
		t.Errorf("corrected, the files:\n%s", act350Texts(files, now))
	}
	e.open("/assets/classes")
	e.open(route + key)
	e.wait(`(document.querySelector("` + cell + `") || {}).value === "0.07"`)
}

// A table file the model already reads, a rate out of its range typed in
// it: the file was written over, "Saved, but the file does not load". It is
// put back, the page keeping the cell, for a class and for a product.
func TestRefusedTableIsPutBack(t *testing.T) {
	const cell = "[data-table-page-of] input[data-row='1'][data-col='0']"
	for _, c := range []struct {
		name, page, csv string
		env             func(t *testing.T) (*env, string)
	}{
		{"an asset class", "/asset/Commercial%20mortgage%20loans/prepayments/table:prepayment.cpr", "assets/cpr.csv", func(t *testing.T) (*env, string) {
			e, model := newClassesEnv(t)
			file := filepath.Join(model, "assets", "mortgage_assumptions.yaml")
			text := string(mustRead(t, file))
			if !strings.Contains(text, "cpr: [0, 0.02, 0.05]") {
				t.Fatal("the class's prepayments are not the ones this test reads")
			}
			writeTo(t, file, strings.Replace(text, "cpr: [0, 0.02, 0.05]", "cpr: {from_table: cpr.csv}", 1))
			writeTo(t, filepath.Join(model, "assets", "cpr.csv"), "loan_age,value\n0,0\n1,0.02\n2,0.05\n")
			return e, model
		}},
		{"a product", lapsePage, "lapse.csv", func(t *testing.T) (*env, string) {
			e := termLapseCSV(t)
			writeTo(t, filepath.Join(e.td, "lapse.csv"), "policy_year,rate\n1,0.09\n2,0.08\n3,0.07\n")
			return e, e.td
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, model := c.env(t)
			open := func() {
				e.open("/assets/classes")
				e.open("/liabilities/products")
				e.open(c.page)
				e.wait(`!!document.querySelector("` + cell + `")`)
			}
			open()
			files := moreFiles(model)
			for range 2 {
				e.act350Type(cell, "1.5")
				var saved bool
				e.js(saveClick, &saved)
				e.wait(`/Not saved/.test(document.body.textContent) && !document.getElementById("unsaved").classList.contains("hidden")`)
				if d := act350Texts(files, moreFiles(model)); saved || d != "" {
					t.Fatalf("saved %v, the files changed:\n%s", saved, d)
				}
				e.wait(`document.querySelector("` + cell + `").value === "1.5"`)
			}
			e.act350Type(cell, "0.06")
			e.saveNow("corrected")
			if got := string(mustRead(t, filepath.Join(model, filepath.FromSlash(c.csv)))); !strings.Contains(got, "0.06\n") || strings.Contains(got, "#") {
				t.Errorf("corrected, the table:\n%s", got)
			}
			open()
			e.wait(`document.querySelector("` + cell + `").value === "0.06"`)
		})
	}
}

// A rate out of its range on the table page of a list in the file: the save
// was refused and nothing said so, its note at a field of another page.
func TestRefusedListTableSaysWhy(t *testing.T) {
	const page, cell = "/product/term/lapse/table:lapse.rates_by_policy_year", "[data-table-page-of] input[data-row='1'][data-col='0']"
	e := newEnv(t)
	e.open(page)
	e.wait(`!!document.querySelector("` + cell + `")`)
	files := moreFiles(e.td)
	e.act350Type(cell, "1.5")
	var saved bool
	e.js(saveClick, &saved)
	if b := e.banners(); saved || !strings.Contains(b, "Not saved:") || !strings.Contains(b, "1.5") {
		t.Errorf("saved %v, the page says %q", saved, b)
	}
	if d := act350Texts(files, moreFiles(e.td)); d != "" {
		t.Errorf("the files changed:\n%s", d)
	}
	e.act350Type(cell, "0.07")
	e.saveNow("corrected")
	if b := e.banners(); strings.Contains(b, "Not saved") {
		t.Errorf("saved, the page still says %q", b)
	}
}

// Two edits refused at once: a loan collateral rate cleared, which is
// refused before the product's file is written, and a rate of 1.5 in the
// table read from a file. The table was left on disk.
func TestRefusedTableWithAnEarlierRefusal(t *testing.T) {
	const cell = "[data-table-page-of] input[data-row='1'][data-col='0']"
	e := newEnv(t)
	basis := e.readFile("liability_assumptions_ul.yaml")
	i, j := strings.Index(basis, "\nlapse:\n"), strings.Index(basis, "\npaid_up_lapse:\n")
	if i < 0 || j < i {
		t.Fatal("the fixture's lapse rates moved")
	}
	writeTo(t, filepath.Join(e.td, "liability_assumptions_ul.yaml"), basis[:i]+"\nlapse:\n  rates_by_policy_year: {from_table: lapse.csv}"+basis[j:]+act163Loans)
	writeTo(t, filepath.Join(e.td, "lapse.csv"), "policy_year,rate\n1,0.09\n2,0.08\n3,0.07\n")
	coll := act163Coll + " .num input"
	e.open("/product/ul/loans")
	e.wait(`!!document.querySelector(` + jsString(coll) + `)`)
	files := moreFiles(e.td)
	e.act350Type(coll, "")
	e.toSection("lapse/table:lapse.rates_by_policy_year")
	e.wait(`!!document.querySelector("` + cell + `")`)
	e.act350Type(cell, "1.5")
	var saved bool
	e.js(saveClick, &saved)
	if d := act350Texts(files, moreFiles(e.td)); saved || d != "" {
		t.Fatalf("saved %v, the files changed:\n%s", saved, d)
	}
	if b := e.banners(); !strings.Contains(b, "Not saved") || strings.Contains(b, "Saved all the same") {
		t.Errorf("the page says %q", b)
	}
	e.wait(`document.querySelector("` + cell + `").value === "1.5"`)
	// The rate put right, the table is saved with the loans still refused,
	// and said to be.
	e.act350Type(cell, "0.06")
	e.js(saveClick, &saved)
	if b := e.banners(); saved || !strings.Contains(b, "Saved all the same:the table lapse.csv") {
		t.Errorf("a good table: saved %v, the page says %q", saved, b)
	}
	e.toSection("loans")
	e.wait(`!!document.querySelector(` + jsString(coll) + `)`)
	e.typeIn(coll, "0.03")
	e.saveNow("corrected")
	if got := e.readFile("lapse.csv"); got != "policy_year,rate\n1,0.09\n2,0.06\n3,0.07\n" {
		t.Errorf("corrected, the table:\n%s", got)
	}
}

// A cell typed while the table is being written stops the save before the
// product is sent: the rate of 1.5 already written is put back, and the page
// keeps what was typed last.
func TestTablePutBackWhenTheSaveStops(t *testing.T) {
	const cell = "[data-table-page-of] input[data-row='1'][data-col='0']"
	e := termLapseCSV(t)
	writeTo(t, filepath.Join(e.td, "lapse.csv"), "policy_year,rate\n1,0.09\n2,0.08\n3,0.07\n")
	e.open(lapsePage)
	e.wait(`!!document.querySelector("` + cell + `")`)
	files := moreFiles(e.td)
	e.act350Type(cell, "1.5")
	e.js(`(() => { const f = window.fetch; window.act383Calls = [];
		window.fetch = async (...a) => { const r = await f(...a); window.act383Calls.push(a[0]);
			if (a[0] === "/api/table/write") { window.fetch = async (...b) => { window.act383Calls.push(b[0]); return f(...b); }; const c = document.querySelector("`+cell+`"); c.value = "0.06"; c.dispatchEvent(new Event("input", { bubbles: true })); }
			return r; };
		document.getElementById("btnSave").click(); return true; })()`, nil)
	e.wait(`window.act383Calls.includes("/api/table/take-back")`)
	waitFor(t, func() bool { return act350Texts(files, moreFiles(e.td)) == "" })
	e.wait(`document.querySelector("` + cell + `").value === "0.06" && !document.getElementById("unsaved").classList.contains("hidden")`)
	if b := e.banners(); strings.Contains(b, "Saved all the same") {
		t.Errorf("the page says %q", b)
	}
	e.saveNow("the cell typed last")
	if got := e.readFile("lapse.csv"); got != "policy_year,rate\n1,0.09\n2,0.06\n3,0.07\n" {
		t.Errorf("the table:\n%s", got)
	}
}

// A new table of a product, a policy year its loader refuses in it: the page
// said "Saved", the product named the file, and it did not load.
func TestRefusedNewProductTable(t *testing.T) {
	const doc = "liability_assumptions_term.yaml"
	year := func(row string) string { return "[data-table-page-of] input[data-index-cell][data-row='" + row + "']" }
	rate := func(row string) string { return "[data-table-page-of] input[data-row='" + row + "'][data-col='0']" }
	e := newEnv(t)
	e.lapseNew()
	e.typeIn("select[data-shape-rows]", "policy_year")
	e.clickSel("[data-varies-add]")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-add] button[data-value=plan_code]")`)
	e.clickSel(".kmenu[data-menu=varies-add] button[data-value=plan_code]")
	e.wait(`!!document.querySelector("[data-values-switch]")`)
	e.act350Type(rate("0"), "0.05")
	e.clickSel("[data-row-add]")
	e.act350Type(rate("1"), "0.04")
	files := moreFiles(e.td)
	for _, c := range []struct{ first, second, said string }{
		{"0", "1", "is not a policy year"},
		{"1", "3", "policy_year 2 is missing"},
	} {
		e.act350Type(year("0"), c.first)
		e.act350Type(year("1"), c.second)
		var saved bool
		e.js(saveClick, &saved)
		now := moreFiles(e.td)
		if d := act350Texts(files, now); saved || d != "" || len(now) != len(files) || !strings.Contains(e.banners(), c.said) {
			t.Fatalf("years %s and %s: saved %v, the page says %q, the files changed:\n%s", c.first, c.second, saved, e.banners(), d)
		}
		e.wait(`location.hash.endsWith("?new=1") && document.querySelector("` + year("1") + `").value === "` + c.second + `" && !document.getElementById("unsaved").classList.contains("hidden")`)
	}
	e.act350Type(year("1"), "2")
	e.saveNow("corrected")
	if _, err := loadBasis(filepath.Join(e.td, doc)); err != nil || !strings.Contains(e.readFile(doc), "from_table: tables/liability_assumptions_term_lapse_rates.csv") {
		t.Errorf("corrected: %v, the file:\n%s", err, e.readFile(doc))
	}
}
