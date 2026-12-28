//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// act421Log records the page's writes in window.__log, in the order they are
// answered; the answers of window.__hold's paths wait for window.__let().
func (e *env) act421Log(hold ...string) {
	e.t.Helper()
	e.js(`(() => { const f = window.fetch, hold = `+jsString(strings.Join(hold, " "))+`.split(" "); let waiting = [], open = false; window.__log = []; window.__held = 0;
		window.__let = () => { open = true; waiting.splice(0).forEach((r) => r()); return true; };
		window.fetch = async (...a) => { const path = String(a[0]).split("?")[0], post = a[1] && a[1].method && a[1].method !== "GET";
			if (post && hold.includes(path) && !open) { window.__held++; await new Promise((r) => waiting.push(r)); }
			const r = await f(...a);
			if (post && /^\/api\/(doc|table|tables)(\/|$)/.test(path)) window.__log.push(path);
			return r; };
		return true; })()`, nil)
}

func (e *env) act421Logged() (log []string) {
	e.t.Helper()
	e.js(`window.__log`, &log)
	return log
}

// act421CellAndPick is the term's lapse table with a cell typed, unsaved, and a
// table from outside the model on its way to the lapse scale.
func act421CellAndPick(t *testing.T) *env {
	e := termLapseCSV(t)
	picked := filepath.Join(filepath.Dir(e.td), "act421_scale.csv")
	writeTo(t, picked, "sex,value\nM,0.9\nF,0.8\n")
	e.open("/product/term/lapse")
	e.wait(`!!document.querySelector('` + act421Scale + ` .src')`)
	e.act421Log("/api/tables/pick")
	e.act355Pick(act421Scale, picked)
	e.wait(`window.__held > 0 && !document.querySelector("dialog[open]")`)
	e.js(`(location.hash = `+jsString("#"+lapsePage)+`, true)`, nil)
	e.wait(`!!document.querySelector("` + act348Cell + `")`)
	e.typeIn(act348Cell, "0.33")
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(act421Copying)
	return e
}

// A Save that waits for a pick has the document checked, and writes a table's
// cells, once the pick is in.
func TestTableIsCheckedAfterThePick(t *testing.T) {
	e := act421CellAndPick(t)
	if log := e.act421Logged(); len(log) > 0 {
		t.Errorf("before the pick is in: %q", log)
	}
	e.js(`window.__let()`, nil)
	e.act421Landed()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	log := e.act421Logged()
	pick, check, doc := slices.Index(log, "/api/tables/pick"), slices.Index(log, "/api/doc/preview"), slices.Index(log, "/api/doc")
	if pick != 0 || check < pick || doc < check {
		t.Errorf("the order: %q", log)
	}
	if s := e.readFile("lapse.csv"); !strings.Contains(s, "1,0.33") {
		t.Errorf("the cell is not saved:\n%s", s)
	}
	if s := e.readFile("liability_assumptions_term.yaml"); !strings.Contains(s, "act421_scale.csv") {
		t.Error("the pick is not saved")
	}
	e.noErrors("a table saved after a pick")
}

// The page discarded while that Save waits: no table is written, and nothing is
// asked of the server for it.
func TestDiscardWritesNoTable(t *testing.T) {
	e := act421CellAndPick(t)
	before, model := e.readFile("lapse.csv"), e.readFile("liability_assumptions_term.yaml")
	e.js(`(location.hash = "#/liabilities/products", true)`, nil)
	const gone = `location.hash === "#/liabilities/products" && !document.querySelector("dialog[open]")`
	for left := false; !left; { // (the table's question, then the page's)
		e.wait(`!!document.querySelector("dialog[open] .dfoot button") || ` + gone)
		if e.js(gone, &left); !left {
			e.js(`(() => { const d = document.querySelector("dialog[open]"), b = d && [...d.querySelectorAll(".dfoot button")].find((x) => /^(Leave|Discard)$/.test(x.textContent)); if (b) b.click(); return true; })()`, nil)
		}
	}
	e.wait(`location.hash === "#/liabilities/products" && !/^Opening/.test(document.getElementById("main").textContent)`)
	e.js(`window.__let()`, nil)
	e.quietPage()
	if log := e.act421Logged(); slices.ContainsFunc(log, func(p string) bool { return p != "/api/tables/pick" }) {
		t.Errorf("asked of the server: %q", log)
	}
	if e.readFile("lapse.csv") != before || e.readFile("liability_assumptions_term.yaml") != model {
		t.Error("the page discarded was written")
	}
}

// Another table picked while the page's save is on its way, and that save
// refused: the table written is put back, and the page keeps the pick.
func TestTablePickedWhileTheSaveIsRefused(t *testing.T) {
	e := termLapseCSV(t)
	if err := os.WriteFile(filepath.Join(e.td, "act421_b.csv"), []byte("policy_year,rate\n1,0.21\n2,0.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := e.readFile("lapse.csv")
	e.open(lapsePage)
	e.wait(`!!document.querySelector("` + act348Cell + `")`)
	e.act350Type(act348Cell, "1.5") // refused: a rate above 1
	e.act421Log("/api/doc")
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(`window.__held > 0`)
	e.clickSel("#main [data-table-file] [data-table-pick]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
	e.clickSel(".kbrowser [data-browser-browse]")
	e.pickPath(filepath.Join(e.td, "act421_b.csv"))
	e.wait(`document.querySelector("[data-table-name]")?.textContent === "act421_b.csv"`)
	e.js(`window.__let()`, nil)
	e.wait(`window.__log.includes("/api/table/take-back")`)
	e.act421Landed()
	if s := e.readFile("lapse.csv"); s != before {
		t.Errorf("the table refused was not put back:\n%s", s)
	}
	var name string
	e.js(`import("./shell.js").then(() => document.querySelector("[data-table-name]").textContent)`, &name)
	var ok bool
	e.js(saveClick, &ok)
	if s := e.readFile("liability_assumptions_term.yaml"); !ok || name != "act421_b.csv" || !strings.Contains(s, "act421_b.csv") {
		t.Errorf("the page shows %s; saved %v: %s; the file names it: %v", name, ok, e.banners(), strings.Contains(s, "act421_b.csv"))
	}
}

// The same on a new table's page, whose save makes the file it then names:
// another table picked meanwhile stays, on a page that shows it; the file just
// made, picked by name, goes with the save refused, and the page is the new
// table's again, its cells unsaved.
func TestTablePickedWhileANewTableIsRefused(t *testing.T) {
	const (
		route = "/asset/Commercial%20mortgage%20loans/prepayments"
		key   = "/table:prepayment.cpr"
		made  = "mortgage_assumptions_prepayment_cpr.csv"
	)
	for _, c := range []struct{ name, picked string }{{"another table", "act421_cpr.csv"}, {"the table just made", made}} {
		t.Run(c.name, func(t *testing.T) {
			e, model := newClassesEnv(t)
			assets := filepath.Join(model, "assets")
			writeTo(t, filepath.Join(assets, "tables", "act421_cpr.csv"), "loan_age,value\n0,0\n1,0.03\n")
			doc := func() string { return string(mustRead(t, filepath.Join(assets, "mortgage_assumptions.yaml"))) }
			e.open("/assets/classes")
			e.wait(`!!document.querySelector(".pcard[data-class]")`)
			e.open(route + key + "?new=1")
			e.wait(`!!document.querySelector("` + act348Cell + `")`)
			e.act350Type(act348Cell, "1.5") // refused: a rate above 1
			e.act421Log("/api/doc")
			e.js(`(document.getElementById("btnSave").click(), true)`, nil)
			e.wait(`window.__held > 0 && !location.hash.includes("new=1")`)
			e.clickSel("#main [data-table-file] [data-table-pick]")
			e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
			e.clickSel(".kbrowser [data-browser-browse]")
			e.pickPath(filepath.Join(assets, "tables", c.picked))
			e.wait(`document.querySelector("[data-table-name]")?.textContent === ` + jsString(c.picked) + ` && !document.querySelector("dialog[open]")`)
			e.js(`window.__let()`, nil)
			e.wait(`window.__log.includes("/api/table/take-back")`)
			e.act421Landed()
			if _, err := os.Stat(filepath.Join(assets, "tables", made)); err == nil {
				t.Error("the table refused is still there")
			}
			state := func() (s string) {
				e.js(`location.hash.split("?")[1] + " | " + document.querySelector("[data-table-name]")?.textContent + " | " + document.querySelector("`+act348Cell+`")?.value`, &s)
				return s
			}
			first := state()
			e.advanced(true) // draws the page again
			e.quietPage()
			e.advanced(false)
			e.quietPage()
			want := "undefined | act421_cpr.csv | 0"
			if c.picked == made {
				want = "new=1 | New table | 1.5"
			}
			if got := state(); got != want || first != want {
				t.Errorf("the page is %s, and drawn again %s; want %s", first, got, want)
			}
			if c.picked == made {
				e.act350Type(act348Cell, "0.07")
			}
			var ok bool
			e.js(saveClick, &ok)
			if got := doc(); !ok || !strings.Contains(got, "tables/"+c.picked) {
				t.Errorf("saved %v: %s; the file holds:\n%s", ok, e.banners(), got[strings.Index(got, "prepayment"):])
			}
			if _, err := os.Stat(filepath.Join(assets, "tables", c.picked)); err != nil {
				t.Errorf("the file names a table that is not there: %v", err)
			}
			e.noErrors("a table picked while a new one is refused")
		})
	}
}
