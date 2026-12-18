//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// The product page on the v2 kit (UI01_1): one section per page,
// #/product/<line>/<section>[/<sub>], the index on the left. These helpers
// move between sections and read the index; the browser tests of the
// kit itself are below.

// indexLabels are the index's section names, in order.
func (e *env) indexLabels() []string {
	e.t.Helper()
	var out []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map(a => a.firstChild.textContent)`, &out)
	return out
}

// indexState is a switchable section's Off or On ("" for none), read from
// the index's link, where it is kept unseen (the index shows names only,
// UI04).
func (e *env) indexState(id string) string {
	e.t.Helper()
	var s string
	e.js(`(() => { const a = document.querySelector('#rail nav.list a[data-section="`+id+`"]'); return a ? a.dataset.state || "" : ""; })()`, &s)
	return s
}

// indexExtras is any index entry showing more than its name (UI04: none
// may).
func (e *env) indexExtras() []string {
	e.t.Helper()
	var out []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].filter(a => a.children.length > 1 || a.textContent.trim() !== (a.firstElementChild ? a.firstElementChild.textContent.trim() : a.textContent.trim())).map(a => a.textContent.trim())`, &out)
	return out
}

// currentLine is the product page's line, from the route.
func (e *env) currentLine() string {
	e.t.Helper()
	var h string
	e.js(`decodeURIComponent(location.hash.replace(/^#\/product\//, "").split(/[/?]/)[0])`, &h)
	return h
}

// toSection opens a section (and sub-page: "features/secondary_guarantees")
// of the product page open now, as its index link or a sub-page's row
// does: the same document, its unsaved changes kept.
func (e *env) toSection(path string) {
	e.t.Helper()
	line := e.currentLine()
	to := "#/product/" + line + "/" + path
	e.js(`location.hash = `+jsString(to), nil)
	e.wait(`location.hash.split("?")[0] === ` + jsString(to) + ` && !!document.getElementById("page-title")`)
	e.quietPage()
}

// toSectionTitled opens the section the index names title.
func (e *env) toSectionTitled(title string) {
	e.t.Helper()
	var id string
	e.js(`(() => { const a = [...document.querySelectorAll("#rail nav.list a")].find(a => a.firstChild.textContent === `+jsString(title)+`); return a ? a.dataset.section : ""; })()`, &id)
	if id == "" {
		e.t.Fatalf("the index has no section %q: %v", title, e.indexLabels())
	}
	e.toSection(id)
}

// pageTitle is the framed page's title.
func (e *env) pageTitle() string {
	e.t.Helper()
	var s string
	e.js(`(document.getElementById("page-title") || {}).textContent || ""`, &s)
	return s
}

// chooseTable picks a table file for a table field (its source tab's
// Choose a table…), through the file picker.
func (e *env) chooseTable(fieldSel, path string) {
	e.t.Helper()
	e.clickSel(fieldSel + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value=drawer]")`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
	e.clickSel(".kbrowser [data-browser-browse]")
	e.pickPath(path)
}

// The index lists every section of the product's layout in the rule's
// order, the active one the pill, names only (Loans' Off kept unseen); an old route (#/product/ul, ?s=field-<key>) goes
// to the section holding its target; moving between sections keeps the
// page's unsaved changes; the nav control goes back, then forward; a
// sub-page adds to the crumb and has Back in its footer.
func TestProductSections(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul")
	e.wait(`location.hash === "#/product/ul/policies" && document.getElementById("page-title").textContent === "Policies"`)
	// A document can open while the browser refreshes the product schema.
	var loaded bool
	path := jsString(filepath.Join(e.td, "liability_assumptions_ul.yaml"))
	e.js(`(async () => {
		const { api } = await import("./api.js");
		const [schema, doc] = await Promise.all([api.schema(true), api.doc("liability", `+path+`, "ul")]);
		const guarantees = schema.kinds.liability.fields.find(f => f.key === "universal_life.secondary_guarantees");
		return doc.exists && guarantees.block && guarantees.item.some(f => f.key === "kind" && f.name === "Kind");
	})()`, &loaded)
	if !loaded {
		t.Fatal("concurrent reads did not load the UL document and its secondary guarantee schema")
	}
	want := []string{"Policies", "Current balances", "Product features", "Premiums", "Crediting rates", "COI and charges", "Mortality", "Lapse", "Partial withdrawals", "Loans",
		"Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}
	if got := e.indexLabels(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("the index %v, want %v", got, want)
	}
	if x := e.indexExtras(); len(x) > 0 {
		t.Errorf("the index shows more than names: %v (UI04)", x)
	}
	if s := e.indexState("loans"); s != "Off" {
		t.Errorf("Loans' state %q, want Off (UI02_3d)", s)
	}
	if s := e.indexState("premiums"); s != "" {
		t.Errorf("Premiums shows %q", s)
	}
	var active string
	e.js(`document.querySelector("#rail nav.list a.on").dataset.section`, &active)
	if active != "policies" {
		t.Errorf("the active section %q", active)
	}
	// An old route to a field lands on its section.
	e.open("/product/ul?s=field-lapse.rates_by_policy_year")
	e.wait(`location.hash.startsWith("#/product/ul/lapse") && document.getElementById("page-title").textContent === "Lapse"`)
	// A change, then another section and back: still there, unsaved.
	e.toSection("modeling")
	e.typeIn("#main input[aria-label='Discount rate']", "0.0375")
	e.toSection("premiums")
	var dirty bool
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &dirty)
	if !dirty {
		t.Error("moving to another section dropped the unsaved change")
	}
	e.clickSel("#page-nav [data-nav=back]")
	e.wait(`location.hash === "#/product/ul/modeling" && document.querySelector("#main input[aria-label='Discount rate']").value === "0.0375"`)
	e.clickSel("#page-nav [data-nav=fwd]")
	e.wait(`location.hash === "#/product/ul/premiums"`)
	// A sub-page: Product features › Secondary guarantees, its master
	// switch, Back in its footer.
	e.toSection("features")
	e.clickSel(`a[data-sub="secondary_guarantees"]`)
	e.wait(`location.hash === "#/product/ul/features/secondary_guarantees" && !!document.getElementById("page-back")`)
	var crumb string
	e.js(`document.getElementById("page-crumb").textContent`, &crumb)
	if crumb != "ul › Product features › Secondary guarantees" {
		t.Errorf("the crumb %q", crumb)
	}
	e.wait(`!!document.querySelector("[data-master=secondary_guarantees] input[type=checkbox]")`)
	e.clickSel("#page-back")
	e.wait(`location.hash === "#/product/ul/features"`)
	e.noErrors("sections")
}

// A switchable section (Loans) shows only its master switch while off;
// turned on, its inputs, its master switch on and the index saying On
// (UI02_3d: the index says Off or On).
func TestSwitchableSection(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/loans")
	e.wait(`!!document.querySelector("[data-master=policy_loans] input[type=checkbox]")`)
	var fields int
	e.js(`document.querySelectorAll("#main .field").length`, &fields)
	if fields != 0 {
		t.Errorf("Loans off draws %d fields", fields)
	}
	e.clickSel("[data-master=policy_loans] .switch")
	e.wait(`document.querySelectorAll("#main .field").length > 0`)
	var on bool
	e.js(`document.querySelector("[data-master=policy_loans] input[type=checkbox]").checked`, &on)
	if s := e.indexState("loans"); s != "On" || !on {
		t.Errorf("Loans on: the index says %q, the master switch on %v", s, on)
	}
	e.noErrors("loans")
}

// The source field: a number on a kit page is a source field (its source
// tab, the value in mono, the unit tab); a typed value is saved; a share
// outside 0 to 1 says so under the row's label; In-force links it to a
// column (tinted), Value takes it back.
func TestSourceField(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/premiums")
	tax := "[id='field-expenses.premium_tax']"
	e.wait(`!!document.querySelector("` + tax + ` .num[data-source=value] input")`)
	e.typeIn(tax+" .num input", "1.3")
	var msg string
	e.js(`(document.querySelector("`+tax+` .lbl .errtext") || {}).textContent || ""`, &msg)
	if msg != "Must be between 0 and 1 — you typed 1.3" {
		t.Errorf("a share of 1.3 says %q", msg)
	}
	e.typeIn(tax+" .num input", "0.021")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	e.open("/product/ul/premiums")
	e.wait(`document.querySelector("` + tax + ` .num input").value === "0.021"`)
	e.noErrors("source field")
}

// The source field's In-force pick on a line whose file declares
// attributes: the premium tax linked to MortAdj, the column the attribute
// mort_adj reads (tinted, the column's header in it; UI01_6c), Value takes
// it back.
func TestSourceFieldInforce(t *testing.T) {
	e, _ := newAttributesEnv(t, "1.0")
	scalar := "[id='field-expenses.premium_tax']"
	e.open("/product/attributes/premiums")
	e.wait(`!!document.querySelector("` + scalar + ` .num .src")`)
	e.clickSel(scalar + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='inforce:MortAdj']")`)
	e.clickSel(".kmenu button[data-value='inforce:MortAdj']")
	e.wait(`!!document.querySelector("` + scalar + ` .num.linked[data-source=inforce] .txt[data-linked=MortAdj]")`)
	e.clickSel(scalar + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value=value]")`)
	e.clickSel(".kmenu button[data-value=value]")
	e.wait(`!!document.querySelector("` + scalar + ` .num[data-source=value] input")`)
	e.noErrors("source field")
}

// A list by policy year on a kit page (TB3, D1): Table… · New table on its
// table page, a row per year, saved: the YAML holds the values as entered,
// and the field is then on Table, its shape its text, opening its page.
func TestListOnTable(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/crediting")
	key := "universal_life.account_value_bonus_pct_by_policy_year"
	sel := "[id='field-" + key + "']"
	e.pasteList(sel, "0, 0.005")
	raw := e.readFile("liability_assumptions_ul.yaml")
	if !strings.Contains(raw, "account_value_bonus_pct_by_policy_year: [0, 0.005]") {
		t.Errorf("the saved file:\n%s", raw)
	}
	var f struct {
		Source, Text, Href string
		Linked             bool
	}
	e.js(`(() => { const n = document.querySelector("`+sel+` .num"); const a = n.querySelector("a[data-table-open]");
		return { Source: n.dataset.source, Text: n.querySelector(".txt").textContent, Href: a ? a.getAttribute("href") : "", Linked: n.classList.contains("linked") }; })()`, &f)
	if f.Source != "table" || f.Text != "By policy year · 2 years" || !f.Linked || f.Href != "#/product/ul/crediting/table:"+key {
		t.Errorf("the list on Table: %+v", f)
	}
	if e.has(sel + " .ksheet") {
		t.Error("an inline grid under the field")
	}
	e.noErrors("list on table")
}

// tableKeyOfSel is the key of the field sel names ([id='field-<key>'],
// or a row holding data-table-key / data-key), as its table page names it.
func (e *env) tableKeyOfSel(sel string) string {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
	var key string
	e.js(`(() => { const el = document.querySelector(`+jsString(sel)+`); const id = /^field-(.+)$/.exec(el.id || "");
		if (id) return id[1];
		const r = el.querySelector("[data-table-key]") || el.closest("[data-table-key], [data-key]");
		return r ? (r.dataset.tableKey !== undefined ? r.dataset.tableKey : r.dataset.key) : ""; })()`, &key)
	if key == "" {
		e.t.Fatalf("no key for %s", sel)
	}
	return key
}

// tablePageOf opens the table page of the field sel names (TB3: a list
// by year is a Table, edited on its page; query ?new=1 for a new table)
// and gives the route to go back to.
func (e *env) tablePageOf(sel, query string) string {
	e.t.Helper()
	key := e.tableKeyOfSel(sel)
	var back, at string
	e.js(`location.hash.split("?")[0]`, &back)
	e.js(`location.hash.split("?")[0].split("/").slice(0, 4).join("/")`, &at)
	e.js(`(location.hash = `+jsString(at+"/table:"+key+query)+`, true)`, nil)
	e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
	return back
}

// pasteList enters a list by year into the schedule in sel, as a comma
// list: a new table on its page (TB3), a row per year, saved; then back on
// the field's page.
func (e *env) pasteList(sel, list string) {
	e.t.Helper()
	back := e.tablePageOf(sel, "?new=1")
	var axis string
	e.js(`(async () => {
		const { api } = await import("./api.js");
		const key = document.querySelector("[data-table-page-of]").dataset.tablePageOf;
		const cls = /^#\/asset\/([^/?]+)/.exec(location.hash);
		return (await api.tableInput(key, cls ? decodeURIComponent(cls[1]) : "")).list_index || "";
	})()`, &axis)
	if axis == "" {
		e.t.Fatalf("the table opened from %s has no inline list axis", sel)
	}
	e.typeIn("[data-shape-rows]", axis)
	for i, x := range strings.Split(list, ",") {
		if i > 0 {
			e.clickSel("[data-row-add]")
			e.wait(fmt.Sprintf(`document.querySelectorAll("[data-table-page-of] [data-index-cell]").length === %d`, i+1))
		}
		e.typeIn(fmt.Sprintf(`[data-table-page-of] input[data-row='%d'][data-col='0']`, i), strings.TrimSpace(x))
	}
	e.save()
	e.wait(`!location.hash.includes("?new=1")`)
	e.js(`(location.hash = `+jsString(back)+`, true)`, nil)
	// Back on the page (a list's item drawn closed again may hold sel no
	// longer).
	e.wait(`!document.querySelector("[data-table-page-of]") && !!document.querySelector("#main .kpage")`)
}

// listOf is a schedule's values as a comma list, year by year from its
// first row, as its table page holds them (TB3); then back on the
// field's page.
func (e *env) listOf(sel string) string {
	e.t.Helper()
	back := e.tablePageOf(sel, "")
	var out string
	e.js(`(() => { const idx = [...document.querySelectorAll("[data-table-page-of] [data-index-cell]")].map(i => Number(i.value));
		const vs = idx.map((_, r) => document.querySelector("[data-table-page-of] input[data-row='" + r + "'][data-col='0']").value);
		const list = [];
		for (let y = idx[0]; y <= idx[idx.length - 1]; y++) { let v = vs[0]; idx.forEach((x, r) => { if (x <= y) v = vs[r]; }); list.push(v); }
		return list.join(", "); })()`, &out)
	e.js(`(location.hash = `+jsString(back)+`, true)`, nil)
	e.wait(`!document.querySelector("[data-table-page-of]")`)
	return out
}
