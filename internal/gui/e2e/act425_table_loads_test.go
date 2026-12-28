//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ACT-425: a table file holding a number its input cannot take keeps the
// product from loading. Its page said nothing on opening, and plain "Saved"
// over it once another cell was saved. It says so in one quiet note, on
// opening and after a save, until the number is right; a bad number typed
// here is still refused.
func TestTablePageSaysItsFileDoesNotLoad(t *testing.T) {
	const cell = "[data-table-page-of] input[data-row='%'][data-col='0']"
	at := func(row string) string { return strings.Replace(cell, "%", row, 1) }
	e := termLapseCSV(t)
	note := func() string {
		var s string
		e.js(`[...document.querySelectorAll("[data-table-loads]")].filter((x) => x.getClientRects().length).map((x) => x.textContent).join(" | ")`, &s)
		return s
	}
	open := func() {
		e.open("/liabilities/products")
		e.open(lapsePage)
		e.wait(`!!document.querySelector(` + jsString(at("0")) + `)`)
	}
	open()
	if n := note(); n != "" {
		t.Errorf("a table that loads: %q", n)
	}
	writeTo(t, filepath.Join(e.td, "lapse.csv"), "policy_year,rate\n1,0.1\n2,5\n3,0.05\n")
	open()
	opened := note()
	t.Logf("on opening: %s", opened)
	if !strings.HasPrefix(opened, "The file does not load: ") || !strings.Contains(opened, "[1] = 5 is outside [0, 1]") {
		t.Errorf("on opening: %q", opened)
	}
	e.act350Type(at("0"), "0.2")
	var loads bool // the file is written, and still does not load
	if e.js(saveClick, &loads); loads {
		t.Error("the product loads with 5 in its table")
	}
	e.tableLoadsOnce("after a save", "Saved, but the table could not be checked, because the product does not load:Lapse rates by policy year[1] = 5 is outside [0, 1]")
	if got := e.readFile("lapse.csv"); !strings.Contains(got, "1,0.2\n2,5\n") {
		t.Errorf("the file:\n%s", got)
	}
	var red int
	e.js(`document.querySelectorAll("[data-file-error], .banner.bad").length`, &red)
	if red != 0 {
		t.Errorf("%d red notes", red)
	}
	e.act350Type(at("1"), "0.08")
	e.saveNow("the bad number put right")
	if n := note() + e.banners(); n != "" {
		t.Errorf("put right and saved: %q", n)
	}
	open()
	if n := note(); n != "" {
		t.Errorf("put right: %q", n)
	}
	e.noErrors("table page")
}

// The same on a table page of its own (openTablePage: a strategy's spreads).
func TestOwnTablePageSaysItsFileDoesNotLoad(t *testing.T) {
	e, model := newStarterEnv(t, "alm")
	file := filepath.Join(model, "assets", "spreads.csv")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	last := len(lines) - 1
	for ; lines[last] == ""; last-- {
	}
	good := lines[last]
	lines[last] = good[:strings.LastIndex(good, ",")] + ",-2"
	bad := strings.Join(lines, "\n")
	const page, note = "/strategy/starter_fixed/table:spreads.table", `(document.querySelector("[data-table-loads]:not([hidden])") || {}).textContent || ""`
	open := func() string {
		e.open("/strategy/starter_fixed")
		e.open(page)
		e.wait(`!!document.querySelector(".ktablepage input[data-row='0'][data-col='0']")`)
		var s string
		e.js(note, &s)
		return s
	}
	if n := open(); n != "" {
		t.Errorf("a table that loads: %q", n)
	}
	writeTo(t, file, bad)
	opened := open()
	t.Logf("on opening: %s", opened)
	if !strings.HasPrefix(opened, "The file does not load: ") || !strings.Contains(opened, "spread -2 looks wrong") || strings.Contains(opened, "corp_a_10y") {
		t.Errorf("on opening: %q", opened)
	}
	e.act350Type(".ktablepage input[data-row='0'][data-col='0']", "0.0123")
	var loads bool
	if e.js(saveClick, &loads); loads {
		t.Error("the strategy loads with -2 in its table")
	}
	e.tableLoadsOnce("after a save", "Saved, but the table could not be checked, because the file does not load:New money spread table spreads.csv, years_to_maturity 30: new money spread table spreads.csv: spread -2 looks wrong")
	if got, _ := os.ReadFile(file); !strings.Contains(string(got), "0.0123") {
		t.Errorf("the cell is not in the file:\n%s", got)
	}
	e.noErrors("table page")
}

// tableLoadsOnce checks that the page says one message, with want in it: the
// note's or a banner's.
func (e *env) tableLoadsOnce(what, want string) {
	e.t.Helper()
	var got []string
	e.js(`[...document.querySelectorAll("[data-table-loads], #banners .banner")].filter((x) => x.getClientRects().length).map((x) => x.textContent)`, &got)
	if len(got) != 1 || !strings.Contains(got[0], want) {
		e.t.Errorf("%s: %q, want one message with %q", what, got, want)
	}
}

// One message only: where the page says the file's errors itself (an asset
// class's banner) the note keeps quiet; where a save could not check the
// table, that is said, with what is wrong in the table as its reason.
func TestTableLoadsSaidOnce(t *testing.T) {
	const cell = "[data-table-page-of] input[data-row='0'][data-col='0']"
	t.Run("an asset class", func(t *testing.T) {
		e, model := newClassesEnv(t)
		file := filepath.Join(model, "assets", "mortgage_assumptions.yaml")
		text, _ := os.ReadFile(file)
		cut := strings.Replace(string(text), "cpr: [0, 0.02, 0.05]", "cpr: {from_table: cpr.csv}", 1)
		if cut == string(text) {
			t.Fatal("the fixture's prepayments moved")
		}
		writeTo(t, file, cut)
		writeTo(t, filepath.Join(model, "assets", "cpr.csv"), "loan_age,value\n0,0\n1,1.5\n2,0.05\n")
		e.open("/assets/classes")
		e.open("/asset/Commercial%20mortgage%20loans/prepayments/table:prepayment.cpr")
		e.wait(`!!document.querySelector("` + cell + `")`)
		e.tableLoadsOnce("on opening", "1.5")
		e.act350Type(cell, "0.01")
		e.js(saveClick, nil)
		e.tableLoadsOnce("after a save", "1.5")
	})
	t.Run("not checked", func(t *testing.T) {
		e := termLapseCSV(t)
		writeTo(t, filepath.Join(e.td, "lapse.csv"), "policy_year,rate\n1,0.1\n2,5\n3,0.05\n")
		open := func() {
			e.open("/product/term/lapse")
			e.open(lapsePage)
			e.wait(`!!document.querySelector("` + cell + `")`)
		}
		open()
		e.tableLoadsOnce("on opening", "5 is outside [0, 1]")
		e.js(`(() => { const f = window.fetch; window.fetch = async (...a) => { const r = await f(...a);
			if (a[0] !== "/api/doc" || !a[1] || a[1].method !== "POST") return r;
			const b = await r.json(); b.tables_unchecked = ["the file base.yaml cannot be found"]; return new Response(JSON.stringify(b), { status: r.status, headers: { "Content-Type": "application/json" } }); }; return true; })()`, nil)
		e.act350Type(cell, "0.2")
		e.js(saveClick, nil)
		e.tableLoadsOnce("after a save", "could not be checked, because the product does not load:Lapse rates by policy year[1] = 5 is outside [0, 1]")
		e.open("/liabilities/products")
		open()
		e.tableLoadsOnce("opened again", "The file does not load: ")
	})
}

// A second bad number typed into a table already bad: the save cannot check
// it, and says so; never a plain "Saved" over it.
func TestSecondBadNumberIsNotAPlainSave(t *testing.T) {
	for _, c := range []struct{ name, csv, row, typed, file, said string }{
		{"after the bad one", "policy_year,rate\n1,0.1\n2,-2\n3,0.05\n", "2", "-4", "1,0.1\n2,-2\n3,-4\n", "[1] = -2 is outside [0, 1]"},
		{"before it", "policy_year,rate\n1,0.1\n2,-2\n3,0.05\n", "0", "-4", "1,-4\n2,-2\n3,0.05\n", "[0] = -4 is outside [0, 1]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := termLapseCSV(t)
			writeTo(t, filepath.Join(e.td, "lapse.csv"), c.csv)
			e.open("/liabilities/products")
			e.open(lapsePage)
			cell := "[data-table-page-of] input[data-row='" + c.row + "'][data-col='0']"
			e.wait(`!!document.querySelector("` + cell + `")`)
			e.act350Type(cell, c.typed)
			e.js(saveClick, nil)
			e.tableLoadsOnce("after the save", "Saved, but the table could not be checked, because the product does not load:Lapse rates by policy year"+c.said)
			if _, toasts, _ := e.act383Page(); strings.Contains(toasts, "Saved") {
				t.Errorf("a plain %q", toasts)
			}
			if got := e.readFile("lapse.csv"); !strings.Contains(got, c.file) {
				t.Errorf("the file:\n%s", got)
			}
		})
	}
}

// The note is of this table's file: not of a file whose name ends the same,
// one of its name in another folder, or another input's.
func TestTableLoadsOfItsOwnFile(t *testing.T) {
	for _, c := range []struct {
		name, text, key string
		own             bool
	}{
		{"its file", "Lapse rates by policy year lapse.csv: policy_year 3 is missing", "lapse.rates_by_policy_year", true},
		{"its file, in its folder", "table testdata/lapse.csv, line 3", "", true},
		{"a longer name", "Shock lapse table shock_lapse.csv, line 3", "lapse.rates_by_policy_year", false},
		{"another folder", "table old/lapse.csv, line 3", "", false},
		{"another input", "table lapse.csv, line 3", "mortality.table", false},
		{"no file, its input", "Lapse rates by policy year[1] = 5 is outside [0, 1]", "lapse.rates_by_policy_year", true},
		{"no file, under its input", "Lapse rates need a scalar", "lapse.rates_by_policy_year.scalar", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := termLapseCSV(t)
			refs := "[]"
			if c.key != "" {
				refs = `[{key: ` + jsString(c.key) + `}]`
			}
			e.open("/liabilities/products")
			e.js(`(() => { const f = window.fetch; window.fetch = async (...a) => { const r = await f(...a);
				if (!String(a[0]).startsWith("/api/doc?") || (a[1] && a[1].method === "POST")) return r;
				const b = await r.json(); b.messages = [{text: `+jsString(c.text)+`, refs: `+refs+`}]; b.errors = [`+jsString(c.text)+`]; return new Response(JSON.stringify(b), { status: r.status, headers: { "Content-Type": "application/json" } }); }; return true; })()`, nil)
			e.js(`(location.hash = "#`+lapsePage+`", true)`, nil)
			e.wait(`!!document.querySelector("[data-table-page-of] input[data-row='0'][data-col='0']")`)
			var note string
			e.js(`(document.querySelector("[data-table-loads]:not([hidden])") || {}).textContent || ""`, &note)
			if want := map[bool]string{true: "The file does not load: " + c.text}[c.own]; note != want {
				t.Errorf("the note says %q, want %q", note, want)
			}
		})
	}
}
