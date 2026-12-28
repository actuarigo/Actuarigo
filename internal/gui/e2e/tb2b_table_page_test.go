//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TB2b: the full table page for every field on Table (D4), each table
// shape stored in its own format (D6); choosing a table is the table
// browser (CL4b, which replaced TB2b's drawer, D3).

// browserPick picks file in the table browser opened by the open source
// menu's Table… (in its first place: This folder, or the model's tables
// of the input's shape), and uses it.
func (e *env) browserPick(file string) {
	e.t.Helper()
	e.browserOpenOn(file)
	e.wait(`!!document.querySelector(".kbrowser [data-browser-use]:not(:disabled)")`)
	e.clickSel(".kbrowser [data-browser-use]")
	e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]")`)
}

// browserOpenOn opens the browser from the open source menu's Table… and
// shows file's details (in its first place).
func (e *env) browserOpenOn(file string) {
	e.t.Helper()
	e.wait(`!!document.querySelector(".kmenu button[data-value=drawer]")`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-place]")`)
	e.browserShow("", "/"+file)
}

// browserShow shows, in the open table browser, the table whose path ends
// with suffix in the place (its id; "" the first place): the place chosen,
// then each group in turn until the table's row is there, the row clicked
// and its details read.
func (e *env) browserShow(place, suffix string) {
	e.t.Helper()
	var found bool
	e.js(`(async () => {
		const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
		const until = async (f) => { for (let i = 0; i < 100 && !f(); i++) await sleep(50); return f(); };
		await until(() => document.querySelector(".kbrowser [data-place]"));
		const pl = `+jsString(place)+` ? document.querySelector(".kbrowser [data-place=" + `+jsString(place)+` + "]") : document.querySelector(".kbrowser [data-place]");
		if (!pl) return false;
		if (!pl.classList.contains("on")) { pl.click(); await sleep(50); }
		const row = () => [...document.querySelectorAll(".kbrowser [data-col=table] button[data-table]")].find((b) => b.dataset.table.replace(/\\/g, "/").endsWith(`+jsString(suffix)+`));
		if (!row()) for (const g of document.querySelectorAll(".kbrowser [data-col=group] button[data-group]")) { g.click(); await sleep(30); if (row()) break; }
		if (!row()) return false;
		row().click();
		return true; })()`, &found)
	if !found {
		var rows []string
		e.js(`[...document.querySelectorAll(".kbrowser [data-col=table] button[data-table]")].map((b) => b.dataset.table)`, &rows)
		e.t.Fatalf("the table browser has no %s in %q (shown: %q)", suffix, place, rows)
	}
	e.wait(`(() => { const s = document.querySelector(".kbrowser [data-browser-shape]"); return !!s && s.textContent !== "…" && !!document.querySelector(".kbrowser [data-browser-use], .kbrowser [data-browser-open], .kbrowser [data-browser-add]"); })()`)
}

// browserList are the tables of a place of the open browser, each "name
// group", every group read in turn.
func (e *env) browserList(place string) []string {
	e.t.Helper()
	var out []string
	e.js(`(async () => {
		const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
		const pl = document.querySelector(".kbrowser [data-place=" + `+jsString(place)+` + "]");
		if (!pl) return [];
		pl.click(); await sleep(50);
		const out = [];
		for (const g of document.querySelectorAll(".kbrowser [data-col=group] button[data-group]")) {
			g.click(); await sleep(30);
			for (const b of document.querySelectorAll(".kbrowser [data-col=table] button[data-table]")) out.push(b.querySelector("span").textContent + " " + g.dataset.group);
		}
		return out; })()`, &out)
	return out
}

// The table browser opened from an input (CL4b, the drawer's test moved
// onto it): it opens from Table… as a sheet headed "Choose a table" with
// the input's place, on This folder (the input names no table), New
// table… and Choose a file… at the foot of Where; a picked file shows its
// name, its shape in words, its first rows and Used by; Esc closes it with
// nothing changed, the focus back on the field; a click outside closes it
// too; Use this table sets the field.
func TestTableDrawer(t *testing.T) {
	e := fdaQualified(t, nil, nil, "fda_q")
	os.WriteFile(filepath.Join(e.td, "scal.csv"), []byte("plan_code,value\nSPDA7,1.1\nSPDA5,0.9\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "zz_bad_shape.csv"), []byte("policy_year,rate\n1,0.1\n"), 0o644)
	file := filepath.Join(e.td, "liability_assumptions_fda.yaml")
	e.open("/product/fda_q/mortality")
	e.openMenu(scalSel)
	var words []string
	e.js(`[...document.querySelectorAll(".kmenu:not(.kflyout) .kmitems > button .kml")].map(x => x.textContent)`, &words)
	if strings.Join(words, "|") != "Default|Value|In-force column|Table…|Varies by…" {
		t.Errorf("the menu %v", words)
	}
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-col=table] button[data-table$='/scal.csv']")`)
	var st struct {
		Head, For, Where, On, Foot string
	}
	e.js(`({ Head: document.querySelector(".kbrowser .kbtitle").textContent, For: document.querySelector("[data-browser-for]").textContent,
		Where: [...document.querySelectorAll(".kbrowser [data-place]")].map(b => b.textContent.replace("›", "")).join("|"),
		On: document.querySelector(".kbrowser [data-place].on").dataset.place,
		Foot: [...document.querySelectorAll(".kbrowser .kbft button")].map(b => b.textContent).join("|") })`, &st)
	if st.Head != "Choose a table" || st.For != "fda_q › Scale" || st.Where != "This folder|This model|Library" || st.On != "folder" || st.Foot != "New table…|Choose a file…" {
		t.Errorf("the browser opened %+v", st)
	}
	// A file the input reads: its details.
	e.browserShow("folder", "/scal.csv")
	var pv struct{ Name, Shape, Used, Grid string }
	e.js(`({ Name: document.querySelector("[data-browser-name]").textContent, Shape: document.querySelector("[data-browser-shape]").textContent, Used: document.querySelector("[data-browser-used]").textContent,
		Grid: [...document.querySelectorAll(".kbrowser [data-browser-grid] td")].map(x => x.textContent).join(",") })`, &pv)
	if pv.Name != "scal.csv" || !strings.Contains(pv.Shape, "Varies by plan code") || pv.Used != "Nothing in this model yet" || pv.Grid != "SPDA7,1.1,SPDA5,0.9" {
		t.Errorf("the details %+v", pv)
	}
	e.wait(`!document.querySelector(".kbrowser [data-browser-use]").disabled`)
	// A constant may read an indexed table.
	e.browserShow("folder", "/zz_bad_shape.csv")
	e.wait(`!document.querySelector(".kbrowser [data-browser-use]").disabled`)
	// Esc: closed, nothing changed, the focus back on the field.
	e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })), true)`, nil)
	e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]")`)
	var back string
	e.js(`document.activeElement.closest("[id]") ? document.activeElement.closest("[id]").id : ""`, &back)
	if back != "field-mortality.scalar" {
		t.Errorf("the focus went to %q", back)
	}
	e.js(`document.querySelector('`+scalSel+` .num').dataset.source`, &back)
	if back == "table" {
		t.Error("Esc set the field")
	}
	// A click outside closes it too, and the ✕.
	e.openMenu(scalSel)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser[data-browser=sheet]")`)
	e.js(`(document.querySelector("#main").dispatchEvent(new MouseEvent("mousedown", { bubbles: true })), true)`, nil)
	e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]")`)
	e.openMenu(scalSel)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-close]")`)
	e.clickSel(".kbrowser [data-browser-close]")
	e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]")`)
	// Use this table: the field reads it.
	e.openMenu(scalSel)
	e.browserPick("scal.csv")
	e.wait(`document.querySelector('` + scalSel + ` .num').dataset.source === "table"`)
	e.save()
	after, _ := os.ReadFile(file)
	if !strings.Contains(string(after), "from_table: scal.csv") {
		t.Errorf("saved:\n%s", after)
	}
	e.noErrors("the browser")
}

// Open the full table (the drawer's Edit) sets the field and opens the table's page: the file, Used by, its
// shape (read once per policy: Varies by only), a grid per value; the
// field opens the page when clicked, and its value edited and saved is
// written to the CSV.
func TestTableDrawerEdit(t *testing.T) {
	e := fdaQualified(t, nil, nil, "fda_q")
	csv := filepath.Join(e.td, "scal.csv")
	os.WriteFile(csv, []byte("plan_code,value\nSPDA7,1.1\nSPDA5,0.9\n"), 0o644)
	e.open("/product/fda_q/mortality")
	e.openMenu(scalSel)
	e.browserOpenOn("scal.csv")
	e.wait(`!document.querySelector(".kbrowser [data-browser-open]").disabled`)
	e.clickSel(".kbrowser [data-browser-open]")
	e.wait(`location.hash.startsWith("#/product/fda_q/mortality/table:mortality.scalar?file=") && !!document.querySelector("[data-table-page-of='mortality.scalar'] [data-values-switch]")`)
	var pg struct{ Name, Shape, Title string }
	e.js(`({ Name: document.querySelector("[data-table-name]").textContent, Shape: document.querySelector("[data-table-shape]").textContent, Title: document.getElementById("page-title").textContent })`, &pg)
	if pg.Name != "scal.csv" || !strings.Contains(pg.Shape, "Rows") || !strings.Contains(pg.Shape, "Columns") || !strings.Contains(pg.Shape, "plan code") || pg.Title == "Mortality" {
		t.Errorf("the page %+v", pg)
	}
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='0']", "1.25")
	e.save()
	raw, _ := os.ReadFile(csv)
	if tableBody(t, raw) != "plan_code,value\nSPDA7,1.25\nSPDA5,0.9\n" {
		t.Errorf("the table saved as %q", raw)
	}
	y, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	if !strings.Contains(string(y), "from_table: scal.csv") {
		t.Errorf("the field not set:\n%s", y)
	}
	// Back on the field's page, the field on Table opens its page.
	e.open("/product/fda_q/mortality")
	e.wait(`!!document.querySelector('` + scalSel + ` a[data-table-open]')`)
	e.clickSel(scalSel + ` a[data-table-open]`)
	e.wait(`location.hash.startsWith("#/product/fda_q/mortality/table:mortality.scalar") && !!document.querySelector("[data-table-page-of]")`)
	e.noErrors("Edit")
}

// lapseNew opens a new table's page for the term line's lapse rates from
// the field's Table… › New table….
func (e *env) lapseNew() {
	e.t.Helper()
	e.open("/product/term/lapse")
	e.openMenu(`[id="field-lapse.rates_by_policy_year"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-new]")`)
	e.clickSel(".kbrowser [data-browser-new]")
	e.wait(`location.hash === "#/product/term/lapse/table:lapse.rates_by_policy_year?new=1" && !!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
}

// New table on a lapse input: by policy year, no varies-by, it stays
// inline in rates_by_policy_year after Save; the index column is typed in
// (a gap steps: 1 covers 1–2).
func TestTableNewInline(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	e.lapseNew()
	var rows string
	e.js(`document.querySelector("select[data-shape-rows]").value`, &rows)
	if rows != "" {
		t.Errorf("a new table's rows: %q", rows)
	}
	e.typeIn("select[data-shape-rows]", "policy_year")
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='0']", "0.05")
	e.clickSel("[data-row-add]")
	e.wait(`document.querySelectorAll("[data-index-cell]").length === 2 && document.querySelectorAll("[data-index-cell]")[1].value === "2"`)
	e.typeIn("[data-table-page-of] input[data-row='1'][data-col='0']", "0.04")
	e.typeIn("[data-table-page-of] input[data-index-cell][data-row='1']", "3")
	var rb string
	e.js(`document.querySelector("[data-table-readback]").textContent`, &rb)
	if !strings.Contains(rb, "1 covers 1–2, 3 on") || !strings.Contains(rb, "Saved in this assumptions file") {
		t.Errorf("the read-back %q", rb)
	}
	e.save()
	raw, _ := os.ReadFile(file)
	if !strings.Contains(string(raw), "rates_by_policy_year: [0.05, 0.05, 0.04]") {
		t.Errorf("saved:\n%s", raw)
	}
	if ents, _ := os.ReadDir(filepath.Join(e.td, "tables")); len(ents) > 0 {
		for _, x := range ents {
			if strings.HasPrefix(x.Name(), "liability_assumptions_term") {
				t.Errorf("a table file written: %s", x.Name())
			}
		}
	}
	// Opened again: the list as a table, the same rows.
	e.open("/product/term/lapse/table:lapse.rates_by_policy_year")
	e.wait(`document.querySelectorAll("[data-index-cell]").length === 2`)
	var idx []string
	e.js(`[...document.querySelectorAll("[data-index-cell]")].map(x => x.value)`, &idx)
	if strings.Join(idx, ",") != "1,3" {
		t.Errorf("reopened rows %v", idx)
	}
	e.noErrors("new table inline")
}

// The same with plan added as Varies by: Save writes a CSV in tables/
// named from the file and the input, long, in the reader's names, and the
// field a from_table pick of it.
func TestTableNewVariesByPlan(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	e.lapseNew()
	e.typeIn("select[data-shape-rows]", "policy_year")
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='0']", "0.05")
	e.clickSel("[data-varies-add]")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-add] button[data-value=plan_code]")`)
	e.clickSel(".kmenu[data-menu=varies-add] button[data-value=plan_code]")
	e.wait(`!!document.querySelector("[data-values-switch]")`)
	// The first plan's grid: its own value.
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='0']", "0.07")
	var store string
	e.js(`document.querySelector("[data-table-store]").dataset.tableStore`, &store)
	if store != "new" {
		t.Errorf("stored as %q", store)
	}
	e.save()
	e.wait(`location.hash === "#/product/term/lapse/table:lapse.rates_by_policy_year"`)
	raw, _ := os.ReadFile(file)
	if !strings.Contains(string(raw), "rates_by_policy_year: {from_table: tables/liability_assumptions_term_lapse_rates.csv}") {
		t.Errorf("saved:\n%s", raw)
	}
	csv, err := os.ReadFile(filepath.Join(e.td, "tables", "liability_assumptions_term_lapse_rates.csv"))
	if err != nil || !strings.HasPrefix(tableBody(t, csv), "plan_code,policy_year,rate\n") || !regexp.MustCompile(`\n\w+,1,0\.07\n`).Match(csv) || !strings.Contains(string(csv), ",1,0.05\n") {
		t.Errorf("the table %q (%v)", csv, err)
	}
	// A second new table takes a number.
	e.lapseNew()
	e.clickSel("[data-varies-add]")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-add] button[data-value=sex]")`)
	e.clickSel(".kmenu[data-menu=varies-add] button[data-value=sex]")
	e.wait(`!!document.querySelector("[data-values-switch]")`)
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='0']", "0.03")
	e.save()
	p := filepath.Join(e.td, "tables", "liability_assumptions_term_lapse_rates_2.csv")
	if data, err := os.ReadFile(p); err != nil || !strings.HasPrefix(tableBody(t, data), "sex,rate\n") {
		t.Errorf("the second table: %s (%v)", data, err)
	}
	if _, err := loadBasis(file); err != nil {
		t.Errorf("the flat table does not load: %v", err)
	}
	e.noErrors("varies by plan")
}

// A 2-D table (attained age × calendar year) created, saved and read
// back: its indexes and cells as typed, and the coverage check reads it
// with no error.
func TestTableTwoIndexes(t *testing.T) {
	e := newEnv(t)
	key := "universal_life.premium_persistency_by_policy_year"
	e.open("/product/ul/premiums/table:" + key + "?new=1")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
	e.typeIn("select[data-shape-rows]", "attained_age")
	e.typeIn("select[data-shape-cols]", "calendar_year")
	e.wait(`!!document.querySelector("input[data-col-index='0']")`)
	e.typeIn("input[data-index-cell][data-row='0']", "40")
	e.typeIn("input[data-col-index='0']", "2026")
	e.clickSel("[data-col-add]")
	e.typeIn("input[data-col-index='1']", "2028")
	e.clickSel("[data-row-add]")
	e.typeIn("input[data-index-cell][data-row='1']", "60")
	for _, c := range [][3]string{{"0", "0", "0.9"}, {"0", "1", "0.8"}, {"1", "0", "0.7"}, {"1", "1", "0.6"}} {
		e.typeIn("[data-table-page-of] input[data-row='"+c[0]+"'][data-col='"+c[1]+"']", c[2])
	}
	e.save()
	e.wait(`location.hash === "#/product/ul/premiums/table:` + key + `" && !!document.querySelector("input[data-col-index='1']")`)
	// The saved table's own route reads it again: drawn once that is in.
	e.quietPage()
	e.wait(`!!document.querySelector("select[data-shape-rows]") && !!document.querySelector("input[data-col-index='1']")`)
	csv, _ := os.ReadFile(filepath.Join(e.td, "tables", "liability_assumptions_ul_premium_persistency.csv"))
	if tableBody(t, csv) != "attained_age,calendar_year,rate\n40,2026,0.9\n40,2028,0.8\n60,2026,0.7\n60,2028,0.6\n" {
		t.Errorf("the table %q", csv)
	}
	var back struct {
		Rows, Cols, Cells string
	}
	e.js(`({ Rows: document.querySelector("select[data-shape-rows]").value, Cols: document.querySelector("select[data-shape-cols]").value,
		Cells: [...document.querySelectorAll("[data-table-page-of] input.cell")].map(x => x.value).join(",") })`, &back)
	if back.Rows != "attained_age" || back.Cols != "calendar_year" || back.Cells != "2026,2028,40,0.9,0.8,60,0.7,0.6" {
		t.Errorf("read back %+v", back)
	}
	var errs []string
	e.js(`(async () => { const { api } = await import("./api.js"); const r = await api.rateTableCheck({ line: "ul", key: `+jsString(key)+`, file: "tables/liability_assumptions_ul_premium_persistency.csv" }); return r.errors; })()`, &errs)
	if len(errs) > 0 {
		t.Errorf("the check: %v", errs)
	}
	e.noErrors("2-D table")
}

// Leaving a table page with unsaved changes asks first; Keep editing
// stays.
func TestTablePageLeave(t *testing.T) {
	e := newEnv(t)
	e.lapseNew()
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='0']", "0.05")
	e.js(`(location.hash = "#/product/term/mortality", true)`, nil)
	e.wait(`!!document.querySelector("dialog") && document.querySelector("dialog").textContent.includes("Leave the table?")`)
	e.js(`([...document.querySelectorAll("dialog button")].find(b => b.textContent === "Keep editing").click(), true)`, nil)
	e.wait(`!document.querySelector("dialog") && location.hash.startsWith("#/product/term/lapse/table:")`)
	e.noErrors("leave")
}

// Save never refuses (UI02): an index that is not a number or repeats is
// tinted (no red), one quiet line says what Save leaves out, and Save
// writes the rest, a file that loads.
func TestTableQuietSave(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	e.lapseNew()
	e.typeIn("select[data-shape-rows]", "policy_year")
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='0']", "0.05")
	e.clickSel("[data-row-add]")
	e.typeIn("[data-table-page-of] input[data-row='1'][data-col='0']", "0.04")
	e.typeIn("[data-table-page-of] input[data-index-cell][data-row='1']", "1")
	e.wait(`!!document.querySelector("[data-table-left-out]") && document.querySelectorAll("[data-index-cell]")[1].parentNode.classList.contains("bad")`)
	e.save()
	var red int
	e.js(`document.querySelectorAll(".toast.bad, .banner.bad").length`, &red)
	if red > 0 {
		t.Error("a red message on Save")
	}
	raw, _ := os.ReadFile(file)
	if !strings.Contains(string(raw), "rates_by_policy_year: [0.05]") {
		t.Errorf("saved:\n%s", raw)
	}
	e.noErrors("quiet save")
}

// A list key by attained age (the ART premiums, {start_age, rates}) opens
// as a table on attained age, saves unchanged byte-identical, and an edit
// stays inline in the key's own form.
func TestTableListByAge(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, append(raw, []byte("post_level_term:\n  art_premium_per_1000: {start_age: 45, rates: [2, 2, 2.5, 3, 3]}\n")...), 0o644)
	before, _ := os.ReadFile(file)
	route := "/product/term/premiums/table:post_level_term.art_premium_per_1000"
	e.open(route)
	e.wait(`document.querySelectorAll("[data-index-cell]").length === 4`)
	var cells string
	e.js(`[...document.querySelectorAll("[data-table-page-of] input.cell")].map(x => x.value).join(",") + "|" + document.querySelector("select[data-shape-rows]").value`, &cells)
	if cells != "45,2,47,2.5,48,3,49,3|attained_age" {
		t.Errorf("opened as %q", cells)
	}
	e.save()
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("an unchanged save changed the file:\n%s", after)
	}
	e.typeIn("[data-table-page-of] input[data-row='1'][data-col='0']", "2.75")
	e.save()
	after, _ := os.ReadFile(file)
	if !strings.Contains(string(after), "art_premium_per_1000: {start_age: 45, rates: [2, 2, 2.75, 3, 3]}") {
		t.Errorf("saved:\n%s", after)
	}
	var red int
	e.js(`document.querySelectorAll(".banner.bad").length`, &red)
	if red > 0 {
		t.Error("the saved file does not load")
	}
	e.noErrors("list by age")
}

// A list key by calendar year (the dividend scale's changes, {year:
// value}) opens as a table on calendar year, saves unchanged
// byte-identical, and an edit stays inline in the key's own form.
func TestTableListByCalendarYear(t *testing.T) {
	e := newParEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_wl_par.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, []byte(strings.Replace(string(raw), "  method: scale\n", "  method: scale\n  scale_scalar_by_calendar_year: {2027: 0.9, 2030: 0.8}\n", 1)), 0o644)
	before, _ := os.ReadFile(file)
	e.open("/product/wl/dividends/table:dividends.scale_scalar_by_calendar_year")
	e.wait(`document.querySelectorAll("[data-index-cell]").length === 2`)
	var cells string
	e.js(`[...document.querySelectorAll("[data-table-page-of] input.cell")].map(x => x.value).join(",") + "|" + document.querySelector("select[data-shape-rows]").value`, &cells)
	if cells != "2027,0.9,2030,0.8|calendar_year" {
		t.Errorf("opened as %q", cells)
	}
	e.save()
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("an unchanged save changed the file:\n%s", after)
	}
	e.typeIn("[data-table-page-of] input[data-row='1'][data-col='0']", "0.85")
	e.save()
	after, _ := os.ReadFile(file)
	if !regexp.MustCompile(`scale_scalar_by_calendar_year: \{2027: 0\.9, 2030: 0\.85\}`).Match(after) {
		t.Errorf("saved:\n%s", after)
	}
	var red int
	e.js(`document.querySelectorAll(".banner.bad").length`, &red)
	if red > 0 {
		t.Error("the saved file does not load")
	}
	e.noErrors("list by calendar year")
}

// Removing an inherited dividend scale row from the table must also
// remove it from the liability assumptions the engine loads.
func TestInheritedDividendScaleRowRemoved(t *testing.T) {
	e := newParEnv(t)
	child := filepath.Join(e.td, "liability_assumptions_wl_par.yaml")
	base := filepath.Join(e.td, "dividends_base.yaml")
	raw, err := os.ReadFile(child)
	if err != nil {
		t.Fatal(err)
	}
	original := strings.Replace(string(raw), "  method: scale\n", "  method: scale\n  scale_scalar_by_calendar_year: {2027: 0.9, 2030: 0.8}\n", 1)
	if err := os.WriteFile(base, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(child, []byte("format_version: 2\nextends: dividends_base.yaml\nbasis_name: child\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/wl/dividends/table:dividends.scale_scalar_by_calendar_year")
	e.wait(`document.querySelectorAll("[data-index-cell]").length === 2`)
	e.clickSel(`[data-row-drop="1"]`)
	e.wait(`document.querySelectorAll("[data-index-cell]").length === 1`)
	e.save()
	b, err := loadBasis(child)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.Dividends.CalendarScalar(2030); got != 0.9 {
		t.Errorf("2030 dividend scalar = %v, want 0.9", got)
	}
	if got, err := os.ReadFile(base); err != nil || string(got) != original {
		t.Fatalf("base file changed: %s (%v)", got, err)
	}
	e.noErrors("inherited dividend scale")
}
