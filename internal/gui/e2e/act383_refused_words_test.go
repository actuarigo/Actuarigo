//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// act383Page is what a save left on the page: its banners, its toasts, and
// whether the edit is still unsaved.
func (e *env) act383Page() (banners, toasts string, unsaved bool) {
	e.t.Helper()
	e.js(`document.getElementById("banners").textContent`, &banners)
	e.js(`[...document.querySelectorAll(".toast")].map((x) => x.textContent).join("|")`, &toasts)
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
	return
}

func act383Cell(row string) string {
	return "[data-table-page-of] input[data-row='" + row + "'][data-col]:not([data-index-cell])"
}

// act383NewTable types a new lapse table by plan, years first and second, and
// presses Save.
func (e *env) act383NewTable(first, second string) (saved bool) {
	e.t.Helper()
	year := func(r string) string { return "[data-table-page-of] input[data-index-cell][data-row='" + r + "']" }
	e.lapseNew()
	e.typeIn("select[data-shape-rows]", "policy_year")
	e.clickSel("[data-varies-add]")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-add] button[data-value=plan_code]")`)
	e.clickSel(".kmenu[data-menu=varies-add] button[data-value=plan_code]")
	e.wait(`!!document.querySelector("[data-values-switch]")`)
	e.act350Type(act383Cell("0"), "0.05")
	e.clickSel("[data-row-add]")
	e.act350Type(act383Cell("1"), "0.04")
	e.act350Type(year("0"), first)
	e.act350Type(year("1"), second)
	e.js(saveClick, &saved)
	return saved
}

// A rate out of its range in a table two products read, saved twice: said in
// the page's words, nothing said to be saved, the file byte for byte as it
// was and the cell still on the page, unsaved.
func TestRefusedSharedTableWords(t *testing.T) {
	const csv = "policy_year,rate\n1,0.09\n2,0.08\n3,0.07\n"
	e := termLapseCSV(t)
	writeTo(t, filepath.Join(e.td, "lapse.csv"), csv)
	ul := e.readFile("liability_assumptions_ul.yaml")
	i, j := strings.Index(ul, "\nlapse:\n"), strings.Index(ul, "\npaid_up_lapse:\n")
	if i < 0 || j < i {
		t.Fatal("the fixture's lapse rates moved")
	}
	writeTo(t, filepath.Join(e.td, "liability_assumptions_ul.yaml"), ul[:i]+"\nlapse:\n  rates_by_policy_year: {from_table: lapse.csv}"+ul[j:])
	e.open(lapsePage)
	e.wait(`!!document.querySelector("` + act383Cell("1") + `")`)
	files := moreFiles(e.td)
	for i := range 2 {
		e.act350Type(act383Cell("1"), "1.5")
		var saved bool
		e.js(saveClick, &saved)
		banners, toasts, unsaved := e.act383Page()
		if saved || !strings.Contains(banners, "Not saved:Lapse rates by policy year") || !strings.Contains(banners, "1.5") || strings.Contains(banners+toasts, "Saved") {
			t.Errorf("save %d: %v, the page says %q, %q", i+1, saved, banners, toasts)
		}
		for _, key := range []string{"rates_by_policy_year", "from_table", "lapse.", ".yaml"} {
			if strings.Contains(banners, key) {
				t.Errorf("save %d: the page says %q in %q", i+1, key, banners)
			}
		}
		if d := act350Texts(files, moreFiles(e.td)); d != "" || !unsaved || e.appFixValue(act383Cell("1")) != "1.5" {
			t.Errorf("save %d: unsaved %v, the cell %q, the files changed:\n%s", i+1, unsaved, e.appFixValue(act383Cell("1")), d)
		}
	}
}

// Year 0 in a new table of a product that named the file before it was there:
// refused, and the file is not there again. It was saved, and said to be.
func TestRefusedNewTableNamedAlready(t *testing.T) {
	const doc, table = "liability_assumptions_term.yaml", "tables/liability_assumptions_term_lapse_rates.csv"
	e := newEnv(t)
	raw := e.readFile(doc)
	i, j := strings.Index(raw, "  rates_by_policy_year:"), strings.Index(raw, "paid_up_lapse:")
	if i < 0 || j < i {
		t.Fatal("the fixture's lapse rates moved")
	}
	writeTo(t, filepath.Join(e.td, doc), raw[:i]+"  rates_by_policy_year: {from_table: "+table+"}\n"+raw[j:])
	files := moreFiles(e.td)
	saved := e.act383NewTable("0", "1")
	banners, toasts, unsaved := e.act383Page()
	now := moreFiles(e.td)
	if saved || !unsaved || !strings.Contains(banners, "Not saved:") || !strings.Contains(banners, "is not a policy year") || strings.Contains(banners+toasts, "Saved") {
		t.Errorf("saved %v, unsaved %v, the page says %q, %q", saved, unsaved, banners, toasts)
	}
	if d := act350Texts(files, now); d != "" || len(now) != len(files) {
		t.Errorf("%d files, were %d, changed:\n%s", len(now), len(files), d)
	}
}

// A table 0.3.0 gave a "units: rate" line its input does not take, so that
// its product no longer loads: an edit from its page is saved, the line kept,
// and the product's page goes on saying what is wrong with which file.
func TestTableWithGuessedUnits(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "ulsg_min_prem.csv")
	const head = "# actuarigo table: 1\n# units: rate\n"
	writeTo(t, file, head+string(mustRead(t, file)))
	e.open("/liabilities/tables")
	e.browserShow("model", file)
	e.wait(`document.querySelector(".kbrowser [data-browser-open]")?.disabled === false`)
	e.clickSel(".kbrowser [data-browser-open]")
	e.wait(`!!document.querySelector("` + act383Cell("0") + `")`)
	e.quietPage()
	e.act350Type(act383Cell("0"), "7.5")
	e.js(saveClick, new(bool))
	if _, _, unsaved := e.act383Page(); unsaved || !strings.HasPrefix(string(mustRead(t, file)), head+"issue_age,policy_year,rate\n0,1,7.5\n") {
		t.Errorf("unsaved %v, the file:\n%.200s", unsaved, mustRead(t, file))
	}
	e.open("/product/ulsg")
	const says = `ulsg_min_prem.csv: the table declares units "rate", but this input expects "per 1,000"`
	e.wait(`(document.getElementById("banners").textContent + document.getElementById("main").textContent).includes(` + jsString(says) + `)`)
}
