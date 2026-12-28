//go:build e2e

package e2e

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// act421Notes is each quiet line of the page (its banners but the red ones).
func (e *env) act421Notes() []string {
	e.t.Helper()
	var out []string
	e.js(`[...document.querySelectorAll("#banners .banner:not(.bad)")].map((b) => b.textContent.replace(/^✕/, ""))`, &out)
	return out
}

// act421Read has the page read a column, answered by window.__answer(), as a
// control does that no input's menu opened.
func (e *env) act421Read() {
	e.t.Helper()
	e.js(`(window.__answer = null, import("./picker.js").then((m) => { m.readingColumn(() => new Promise((r) => { window.__answer = () => { r("x"); return true; }; })); }), true)`, nil)
	e.wait(`!!window.__answer`)
}

// A menu used on one input, with no table or column picked there, has nothing
// to do with a pick made elsewhere: what is typed in the first is not said to
// be replaced.
func TestNoteNamesThePicksOwnInput(t *testing.T) {
	for _, other := range []string{"value picked", "table browser left"} {
		t.Run(other, func(t *testing.T) {
			e := newEnv(t)
			e.act421Open()
			male := act421Row("male")
			if other == "value picked" {
				e.srcPick(act421Additive, "value")
				male = act421Additive
			} else {
				e.srcPick(male, "drawer")
				e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
				e.clickSel(".kbrowser [data-browser-browse]")
				e.wait(`!!document.querySelector("dialog[open] .dfoot button")`)
				e.click("dialog[open] .dfoot", "Cancel")
				e.wait(`!document.querySelector("dialog[open]")`)
			}
			// A read started by no menu of an input.
			e.act421Read()
			e.typeIn(male+" input", "0.5")
			e.js(`window.__answer()`, nil)
			e.act421Landed()
			if n := e.act421Notes(); len(n) > 0 {
				t.Errorf("the page says %q", n)
			}
		})
	}
}

// What the page says of picks is one line: a later one takes the place of the
// one before, the save's own is in the same line, and a save that completes
// does not take it away unread.
func TestPicksSayOneLine(t *testing.T) {
	e := newEnv(t)
	e.act421Open()
	e.js(`import("./picker.js").then((m) => { m.holdLimit.note = 100; return true; })`, nil)
	e.act421PickAway("table")
	e.act421Section("lapse")
	e.act421Unfold()
	e.typeIn(act421Row("female")+" input", "0.777")
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(act421Copying)
	e.wait(`document.querySelectorAll("#banners .banner").length > 0`)
	e.act378Release()
	e.act421Landed()
	if n := e.act421Notes(); len(n) != 1 || !strings.Contains(n[0], "was not used") {
		t.Errorf("a pick not used under a Save: the page says %q", n)
	}
	// Another pick, refused, with a Save waiting.
	e.act421Hold()
	e.act421Pick("column", "male")
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(act421Copying)
	e.js(`(window.__refuse = "The column cannot be read.", true)`, nil)
	e.act378Release()
	e.act421Landed()
	if n := e.act421Notes(); len(n) != 1 || !strings.Contains(n[0], "Not saved:") || strings.Contains(n[0], "was not used") {
		t.Errorf("a column refused after it: the page says %q", n)
	}
	// A red banner that comes after it is above it.
	var last bool
	e.js(`import("./shell.js").then((m) => { const b = m.shell.banner("bad", "Refused.", []); const last = [...document.querySelectorAll("#banners .banner")].at(-1); const ok = last !== b && last.textContent.includes("Not saved:"); b.remove(); return ok; })`, &last)
	if !last {
		t.Error("the quiet line is above a red banner")
	}
	// Saved, what was said of the save before is gone.
	var ok bool
	if e.js(saveClick, &ok); !ok {
		t.Fatalf("not saved: %s", e.banners())
	}
	e.quietPage()
	if n := e.act421Notes(); len(n) != 0 {
		t.Errorf("saved, the page still says %q", n)
	}
}

// Save pressed while a column that never answers is read, then the page left:
// it says it was not saved and asks. Save there waits for the column again:
// leaving then ends that wait, and says so, and the next time the page asks
// again. Discard leaves.
func TestSaveThenLeaveWithNoAnswer(t *testing.T) {
	e := newEnv(t)
	e.act421Open()
	before := e.readFile(act421File)
	e.js(`import("./shell.js").then((m) => { m.leaveAfter.ms = 1500; return true; })`, nil)
	e.act421Pick("column", "female")
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(act421Copying)
	leave := func() { e.js(`(location.hash = "#/liabilities/products", true)`, nil) }
	ended := func() {
		t.Helper()
		e.wait(`!(` + act421Copying + `)`)
		if n := e.act421Notes(); len(n) != 1 || !strings.Contains(n[0], "Not saved: the column was still being read.") {
			t.Errorf("the page says %q", n)
		}
	}
	leave()
	e.wait(`!!document.querySelector("dialog[open] .dfoot")`)
	ended()
	e.click("dialog[open] .dfoot", "Save")
	e.wait(act421Copying)
	leave()
	ended()
	e.quietPage()
	leave()
	e.leaveBy("Discard")
	e.wait(`location.hash === "#/liabilities/products" && !/^Opening/.test(document.getElementById("main").textContent)`)
	if e.readFile(act421File) != before {
		t.Error("the page discarded was saved")
	}
}

// A table's cells typed before another table is picked are the picked table's
// to replace, on the page drawn again too: the page says so.
func TestPickOverCellsTypedBefore(t *testing.T) {
	e := termLapseCSV(t)
	picked := filepath.Join(filepath.Dir(e.td), "act421_other.csv")
	writeTo(t, picked, "policy_year,rate\n1,0.21\n2,0.22\n")
	e.open(lapsePage)
	e.wait(`!!document.querySelector("` + act348Cell + `")`)
	e.typeIn(act348Cell, "0.31")
	e.act421HoldPath("/api/tables/pick")
	e.clickSel("#main [data-table-file] [data-table-pick]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
	e.clickSel(".kbrowser [data-browser-browse]")
	e.pickPath(picked)
	e.wait(`window.__held > 0 && !document.querySelector("dialog[open]")`)
	e.railSearch("discount")
	e.railSearch("")
	e.wait(`(document.querySelector("` + act348Cell + `") || {}).value === "0.31"`)
	e.typeIn(act348Cell, "0.33")
	e.js(`window.__let()`, nil)
	e.act421Landed()
	var cell string
	e.js(`document.querySelector("`+act348Cell+`").value`, &cell)
	if cell != "0.21" || !strings.Contains(e.banners(), "you picked replaced the cells typed") {
		t.Errorf("the cell reads %s, and the page says %q", cell, e.banners())
	}
}

// Save pressed while a column is read, then Cancel: the page is left and
// nothing is written, when the column comes in at once too.
func TestCancelEndsAWaitingSave(t *testing.T) {
	const file = "liability_assumptions_fda_new_sales.yaml"
	e := newEnvWith(t, salesProjection+"  - {name: fda_new_sales, new_sales_of: fda, new_business: nb_fda.yaml, assumptions: "+file+"}\n")
	writeTo(t, filepath.Join(e.td, file), "extends: liability_assumptions_fda.yaml\nbasis_name: fda_new_sales\nlapse:\n  scalar: 0.9\n")
	const row = `[id='diff-lapse.scalar'] .dme`
	e.open("/product/fda_new_sales")
	e.wait(`!!document.querySelector("` + row + ` input")`)
	e.quietPage()
	before := e.readFile(file)
	e.typeIn(row+" input", "0.8")
	e.act421Read()
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(act421Copying)
	e.clickSel("#diff-cancel")
	e.js(`window.__answer()`, nil)
	e.wait(`location.hash === "#/liabilities/products" && !/^Opening/.test(document.getElementById("main").textContent)`)
	e.quietPage()
	if got := e.readFile(file); got != before {
		t.Errorf("canceled, the page was saved:\n%s", got)
	}
	if !e.has("#unsaved.hidden") {
		t.Error("the next page is marked unsaved")
	}
}

// act421Copy has the page copy a table, held until window.__let(), as a
// control does that takes one from outside the model.
func (e *env) act421Copy(name string) {
	e.t.Helper()
	picked := filepath.Join(filepath.Dir(e.td), name)
	writeTo(e.t, picked, "sex,value\nM,1\nF,2\n")
	e.act421HoldPath("/api/tables/pick")
	e.js(`(import("./picker.js").then((m) => m.tableIntoModel(`+jsString(picked)+`)), true)`, nil)
	e.wait(`window.__held > 0`)
}

// A Save queued behind another write as the page is canceled writes nothing:
// the first, already sent, is the last.
func TestCancelEndsAQueuedSave(t *testing.T) {
	const file = "liability_assumptions_fda_new_sales.yaml"
	const row = `[id='diff-lapse.scalar'] .dme`
	e := newEnvWith(t, salesProjection+"  - {name: fda_new_sales, new_sales_of: fda, new_business: nb_fda.yaml, assumptions: "+file+"}\n")
	writeTo(t, filepath.Join(e.td, file), "extends: liability_assumptions_fda.yaml\nbasis_name: fda_new_sales\nlapse:\n  scalar: 0.9\n")
	e.open("/product/fda_new_sales")
	e.wait(`!!document.querySelector("` + row + ` input")`)
	e.quietPage()
	e.js(`(() => { const f = window.fetch, waiting = []; window.__docs = 0; window.__send = () => { waiting.splice(0).forEach((r) => r()); return true; };
		window.fetch = async (...a) => { if (a[0] === "/api/doc" && a[1]?.method && a[1].method !== "GET") { window.__docs++; if (window.__docs === 1) await new Promise((r) => waiting.push(r)); } return f(...a); }; return true; })()`, nil)
	e.typeIn(row+" input", "0.8")
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(`window.__docs === 1`)
	e.typeIn(row+" input", "0.7")
	e.act421Copy("act421_c.csv")
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.clickSel("#diff-cancel")
	e.js(`(window.__send(), window.__let())`, nil)
	e.wait(`location.hash === "#/liabilities/products" && !/^Opening/.test(document.getElementById("main").textContent)`)
	e.quietPage()
	if got := e.readFile(file); strings.Contains(got, "0.7") {
		t.Errorf("canceled, the second Save was written:\n%s", got)
	}
}

// New sales only, not made yet: Save waiting for a table, then Cancel. The page
// asks, and nothing is made; kept editing, the page is as it was, and Save makes
// it.
func TestCancelNewSalesEndsAWaitingSave(t *testing.T) {
	for _, answer := range []string{"Cancel new sales", "Keep editing"} {
		t.Run(answer, func(t *testing.T) {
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
			e.setSeg("Amounts are in", "Policies")
			e.typeIn("#ns-sales [data-field='Starts'] input", "2027-01")
			e.clickSel("#fill-years")
			e.wait(`!!document.querySelector("dialog input[aria-label='Start at']")`)
			e.typeIn("dialog input[aria-label='Start at']", "100")
			e.typeIn("dialog input[aria-label='For']", "3")
			e.click("dialog .dfoot", "Fill")
			e.wait(`!document.querySelector("dialog") && document.querySelectorAll("#ns-sales tr:not(.blank):not(.tail) td.k").length === 3`)
			made := func() bool { return strings.Contains(e.readFile("e2e_projection.yaml"), "term_2027") }
			e.act421Copy("act421_n.csv")
			e.js(`(document.getElementById("btnSave").click(), true)`, nil)
			e.wait(act421Copying)
			e.clickSel("#ns-cancel")
			e.wait(`!!document.querySelector("dialog[open]")`) // (it does not wait for the table)
			e.js(`window.__let()`, nil)
			e.quietPage()
			if made() {
				t.Fatal("the new sales were made after Cancel")
			}
			e.leaveBy(answer)
			if answer == "Cancel new sales" {
				e.wait(`location.hash === "#/liabilities/products" && !/^Opening/.test(document.getElementById("main").textContent)`)
				e.quietPage()
				if made() {
					t.Error("the new sales canceled were made")
				}
				return
			}
			e.act421Landed()
			var ok bool
			if e.js(saveClick, &ok); !ok || !made() {
				t.Errorf("kept editing, Save made them: %v, %v: %s", ok, made(), e.banners())
			}
		})
	}
}

// A UL's sensitivity whose current credited rate the in-force file gives: the
// page cannot stop reading the column, as a sensitivity never changes the
// format, so its menu offers no source that would do nothing, and says where the
// column is changed. The product's own page offers them.
func TestCurrentRateColumnOnSensitivity(t *testing.T) {
	e := newEnv(t)
	writeTo(t, filepath.Join(e.td, "sens", "act421.yaml"), "format_version: 2\nextends: ../liability_assumptions_ul.yaml\nbasis_name: act421\n")
	writeTo(t, filepath.Join(e.td, "sensitivities.yaml"), "format_version: 2\nsensitivities:\n  - name: act421\n    lines:\n      ul: sens/act421.yaml\n")
	menu := func(route string) (now string, entries []string) {
		e.open(route)
		e.wait(`!!document.querySelector('[data-part="stub"] .src')`)
		e.quietPage()
		e.js(`document.querySelector('[data-part="stub"] .num').dataset.source`, &now)
		e.clickSel(`[data-part="stub"] .src`)
		e.wait(`!!document.querySelector(".kmenu button")`)
		e.js(`[...document.querySelectorAll(".kmenu:not([hidden]) button")].map((b) => b.querySelector(".kml").textContent + (b.disabled ? " (off)" : ""))`, &entries)
		e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })), true)`, nil)
		return now, entries
	}
	now, got := menu(sensRoute("act421", "ul", "crediting"))
	if now != "inforce" || !slices.Contains(got, "Change on the product's In-force page (off)") || slices.Contains(got, "Default") || slices.Contains(got, "Value") {
		t.Errorf("a sensitivity's current rate is on %s and offers %q", now, got)
	}
	if now, got = menu("/product/ul/crediting"); now != "inforce" || !slices.Contains(got, "Default") || !slices.Contains(got, "Value") {
		t.Errorf("the product's current rate is on %s and offers %q", now, got)
	}
	e.noErrors("the current rate's menu")
}
