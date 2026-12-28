//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// blockListMenu is what the menu of a list by year inside a block offers:
// its In-force column and Varies by… open to a pick, and in its Table…
// drawer Choose a file… and New table….
type blockListMenu struct{ Column, Varies, File, New bool }

func (e *env) blockListMenu(field string) blockListMenu {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(field+" .src") + `)`)
	e.clickSel(field + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value=drawer]")`)
	var m blockListMenu
	e.js(`(() => { const on = (t) => [...document.querySelectorAll(".kmenu button:not(:disabled) .kml")].some((x) => x.textContent === t);
		return { Column: on("In-force column"), Varies: on("Varies by…") }; })()`, &m)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-place]")`)
	e.js(`!!document.querySelector(".kbrowser [data-browser-browse]")`, &m.File)
	e.js(`!!document.querySelector(".kbrowser [data-browser-new]")`, &m.New)
	e.js(`(document.body.dispatchEvent(new MouseEvent("mousedown", { bubbles: true })), true)`, nil)
	e.wait(`!document.querySelector(".kbrowser")`)
	return m
}

// A list by year inside a block offers what its save takes (ACT-356): a
// cash value's share of face and the face's multiple take an in-force column
// and a table file too (ACT-429); the ART scales take a value or a list typed
// on their own table page, so neither; and what it does offer saves.
func TestBlockListMenus(t *testing.T) {
	e := newEnv(t)
	saved := func(file, want string) {
		t.Helper()
		waitFor(t, func() bool {
			raw, _ := os.ReadFile(filepath.Join(e.td, file))
			return strings.Contains(string(raw), want)
		})
	}
	own, reads := blockListMenu{New: true}, blockListMenu{Column: true, File: true, New: true}
	const term = "liability_assumptions_term.yaml"
	raw, err := os.ReadFile(filepath.Join(e.td, term))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(e.td, term), append(raw, []byte("cash_values: {pct_of_face: {by_policy_year: [0.03]}}\ndeath_benefit: {face_by_policy_year: [0.9]}\npost_level_term:\n  art_premium_per_1000: {start_age: 45, rates: [2]}\n  guaranteed_art_premium_per_1000: {start_age: 45, rates: [3]}\n")...), 0o644)
	for _, c := range []struct {
		page, field, typed, want string
		menu                     blockListMenu
	}{
		{"/product/term/features/cash_values", `[id="field-cash_values"] [data-part="by_policy_year"]`, "0.25", "cash_values: {pct_of_face: {by_policy_year: [0.25]}}", reads},
		{"/product/term/features/death_benefit", `[id="field-death_benefit"] [data-part="face_by_policy_year"]`, "0.75", "death_benefit: {face_by_policy_year: [0.75]}", reads},
		{"/product/term/features/post_level_term", `[id="field-post_level_term.art_premium_per_1000"] [data-part="rates"]`, "2.5", "  art_premium_per_1000: {start_age: 45, rates: [2.5]}", own},
		{"/product/term/features/post_level_term", `[id="field-post_level_term.guaranteed_art_premium_per_1000"] [data-part="rates"]`, "3.5", "  guaranteed_art_premium_per_1000: {start_age: 45, rates: [3.5]}", own},
	} {
		e.open("/home")
		e.open(c.page)
		if got := e.blockListMenu(c.field); got != c.menu {
			t.Errorf("%s offers %+v, want %+v", c.field, got, c.menu)
		}
		e.typeIn(c.field+" input", c.typed)
		var ok bool
		if e.js(saveClick, &ok); !ok {
			t.Fatalf("%s: not saved", c.field)
		}
		saved(term, c.want)
	}

	// A list typed on its own table page: New table….
	e.open("/home")
	e.open("/product/term/features/cash_values")
	share := `[id="field-cash_values"] [data-part="by_policy_year"]`
	e.wait(`!!document.querySelector(` + jsString(share+" .src") + `)`)
	e.clickSel(share + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value=drawer]")`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-new]")`)
	e.clickSel(".kbrowser [data-browser-new]")
	e.wait(`location.hash.includes("table:cash_values.pct_of_face.by_policy_year")`)
	e.noErrors("lists inside a block")
}

// The one list inside a block that reads a table file (an index's specified
// returns; no product page draws its input today, so it is mounted alone)
// is written as {from_table: file}, by a path that is the picked file's:
// one in the model's folder, one below it and one beside it whose name
// begins with the folder's.
func TestBlockListReadsTable(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fia/strategies")
	e.wait(`!!document.querySelector("[data-index-strategies]")`)
	field := `#harness [data-part="specified_by_policy_year"]`
	for _, c := range []struct{ path, want string }{
		{filepath.Join(e.td, "returns.csv"), "returns.csv"},
		{filepath.Join(e.td, "sub", "returns.csv"), "sub/returns.csv"},
		{e.td + "2/returns.csv", "tables/returns.csv"}, // outside: copied in (ACT-378)
	} {
		if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
			t.Fatal(err)
		}
		text := "policy_year,value\n1,0.05\n2,0.06\n"
		writeTo(t, c.path, text)
		e.mount(`return ui.field({ key: "index", name: "Index", kind: "index_ref" }, { specified_by_policy_year: [0.05] }, (v) => { window.out = v; },
			{ kit: true, line: "fia", dir: ` + jsString(e.td) + `, tableKey: "index", summary: {} });`)
		e.act355Pick(field, c.path)
		e.wait(`!!window.out?.specified_by_policy_year?.from_table`)
		var out struct {
			Returns map[string]string `json:"specified_by_policy_year"`
		}
		if err := json.Unmarshal([]byte(e.out()), &out); err != nil {
			t.Fatalf("%s: %v", e.out(), err)
		}
		if len(out.Returns) != 1 {
			t.Errorf("written %s, want from_table alone", e.out())
		}
		act378Same(t, "specified returns", e.td, out.Returns["from_table"], c.path, text, c.want)
		e.wait(`(document.querySelector('` + field + ` .num[data-source=table]')?.textContent + (document.querySelector('` + field + ` .num[data-source=table] input')?.value || "")).includes("returns.csv")`)
	}
	e.noErrors("a list read from a table")
}
