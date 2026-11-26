//go:build e2e

package e2e

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reserves"
	"github.com/chromedp/chromedp"
)

// UP1c: the yearly averages (the Moody's series), a default cost by rating
// and weighted average life (NAIC Table A) and a spread by rating and
// weighted average life (NAIC Tables F and G, H and I) on the standard
// table field, the drawer and the table page, opened here from the plain
// document pages of the two-entity US statutory fixture's valuation file
// and asset rules (the valuation page's rows are wave 2's).

// shapedShot captures the page at 1400 × 1100 into E2E_SHOTS (the spec's
// screenshots), the window put back after.
func (e *env) shapedShot(name string) {
	dir := os.Getenv("E2E_SHOTS")
	if dir == "" {
		return
	}
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1100), chromedp.Sleep(200e6), chromedp.CaptureScreenshot(&buf)); err == nil {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644)
	}
	chromedp.Run(e.ctx, chromedp.EmulateViewport(1280, 900))
}

// shapedPage reads a table page of one of the shapes as drawn.
type shapedPage struct {
	Rows, Cols, Between, Title, Name, Refused, Err string
	Heads, Tabs, Lines                             []string
	RowCount                                       int
	AddRow                                         bool
}

const readShapedPage = `(() => {
	const p = document.querySelector(".ktablepage");
	const val = (x) => (!x ? "" : x.tagName === "SELECT" ? x.selectedOptions[0].textContent : x.textContent);
	const sw = p.querySelector("[data-values-switch]");
	return { Rows: val(p.querySelector("[data-shape-rows]")), Cols: val(p.querySelector("[data-shape-cols]")),
		Between: val(p.querySelector("[data-shape-between]")),
		Title: document.getElementById("page-title").textContent, Name: (p.querySelector("[data-table-name]") || {}).textContent || "",
		Refused: (p.querySelector("[data-table-refused]") || {}).textContent || "", Err: (p.querySelector("[data-table-err]") || {}).textContent || "",
		Heads: [...p.querySelectorAll(".tsheet tr:first-child th")].map((x) => x.textContent).filter(Boolean),
		Tabs: sw ? [...sw.querySelectorAll("label")].map((b) => b.textContent) : [],
		Lines: [...p.querySelectorAll("[data-readback-line], [data-table-source-line]")].map((x) => x.textContent),
		RowCount: p.querySelectorAll(".tsheet tr[data-table-row]").length, AddRow: !!p.querySelector("[data-row-add]") };
})()`

// typeShaped types text into a table page's cell.
func (e *env) typeShaped(sel, text string) {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
	e.js(`(() => { const i = document.querySelector(`+jsString(sel)+`); i.value = `+jsString(text)+`; i.dispatchEvent(new Event("input", { bubbles: true })); return true; })()`, nil)
}

// shapedFixture is the two-entity fixture in the env's testdata: entity
// a's valuation file and asset rules.
func shapedFixture(e *env) (valuation, rules, naic string) {
	root := filepath.Join(e.td, "reporting", "us_stat_two_entities")
	return filepath.Join(root, "a", "valuation.yaml"), filepath.Join(root, "a", "asset_rules.yaml"), filepath.Join(root, "naic", "2026-01-31")
}

// §3.1 for the yearly averages: the valuation file's series opens on the
// table page with its rows by year and its two columns headed in words,
// the read-back the server's (the last year it holds); a value changed,
// saved: the file differs in that value only, its source note kept; a
// percent typed is refused in words, nothing written; a row added.
func TestShapedAveragesPage(t *testing.T) {
	e := newEnv(t)
	val, _, _ := shapedFixture(e)
	series := filepath.Join(e.td, "us_stat", "moodys_june30.csv")
	orig, _ := os.ReadFile(series)
	origVal, _ := os.ReadFile(val)
	doc := "/doc/valuation/" + url.PathEscape(val)
	// The field: the standard table field, its small line the server's.
	e.open(doc)
	e.wait(`!!document.querySelector('[id="field-us_stat.vm20.npr_rates.series"] [data-table-summary]')`)
	var small string
	e.js(`document.querySelector('[id="field-us_stat.vm20.npr_rates.series"] [data-table-summary]').textContent`, &small)
	if small != "by year · 45 years · through 2025" {
		t.Errorf("the field's small line %q", small)
	}
	e.open(doc + "/table:us_stat.vm20.npr_rates.series")
	e.wait(`document.querySelectorAll(".ktablepage .tsheet tr[data-table-row]").length > 0`)
	var p shapedPage
	e.js(readShapedPage, &p)
	if p.Rows != "Year" || p.Cols != "12 and 36 months to June 30" || !strings.HasSuffix(strings.Join(p.Heads, "|"), "|12 months to June 30|36 months to June 30") || !p.AddRow || p.Name != "moodys_june30.csv" {
		t.Errorf("the page %+v", p)
	}
	if len(p.Lines) < 2 || p.Lines[0] != "moodys_june30.csv: the averages of the 12 and of the 36 months to June 30, for each year from 1981 through 2025." || !strings.HasPrefix(p.Lines[1], "Source: NY DFS") {
		t.Errorf("the read-back %v", p.Lines)
	}
	e.shapedShot("averages_moodys")
	// A percent (2025's 12-month average typed 5.59): refused in words,
	// nothing written.
	e.typeShaped(`.ktablepage .tsheet input[data-row="0"][data-col="1"]`, "13.71")
	var saved bool
	e.js(saveClick, &saved)
	e.wait(`!!document.querySelector(".ktablepage [data-table-refused]")`)
	e.js(readShapedPage, &p)
	if !strings.Contains(p.Refused, "moodys_june30.csv holds 13.71 for 1981, 12 months to June 30, which looks like a percent; rates are decimals: 0.1371 for 13.71%") {
		t.Errorf("the refusal %q", p.Refused)
	}
	if now, _ := os.ReadFile(series); !bytes.Equal(now, orig) {
		t.Fatalf("a refused table was written:\n%s", now)
	}
	// The value fixed and another changed: that value only.
	e.typeShaped(`.ktablepage .tsheet input[data-row="0"][data-col="1"]`, "0.1371")
	e.clickSel(".ktablepage [data-more-rows]")
	e.typeShaped(`.ktablepage .tsheet input[data-row="44"][data-col="2"]`, "0.0545")
	e.js(saveClick, &saved)
	now, _ := os.ReadFile(series)
	if want := strings.Replace(string(orig), "2025,0.0559,0.0544", "2025,0.0559,0.0545", 1); !saved || tableBody(t, now) != tableBody(t, []byte(want)) {
		t.Fatalf("saved %v:\n%s", saved, now)
	}
	if v, _ := os.ReadFile(val); !bytes.Equal(v, origVal) {
		t.Errorf("the valuation file changed:\n%s", v)
	}
	// A row added: 2026, the read-back the server's again.
	e.open(doc + "/table:us_stat.vm20.npr_rates.series")
	e.wait(`document.querySelectorAll(".ktablepage .tsheet tr[data-table-row]").length > 0`)
	e.clickSel(".ktablepage [data-more-rows]")
	e.clickSel(".ktablepage [data-row-add]")
	e.wait(`document.querySelectorAll(".ktablepage .tsheet tr[data-table-row]").length === 46`)
	var year string
	e.js(`document.querySelector('.ktablepage .tsheet input[data-row="45"][data-index-cell]').value`, &year)
	if year != "2026" {
		t.Errorf("the new row's year %q", year)
	}
	e.typeShaped(`.ktablepage .tsheet input[data-row="45"][data-col="1"]`, "0.0561")
	e.typeShaped(`.ktablepage .tsheet input[data-row="45"][data-col="2"]`, "0.0552")
	e.wait(`(document.querySelector(".ktablepage [data-readback-line]") || {}).textContent.endsWith("through 2026.")`)
	e.js(saveClick, &saved)
	if now, _ := os.ReadFile(series); !strings.HasSuffix(string(now), "2025,0.0559,0.0545\n2026,0.0561,0.0552\n") {
		t.Errorf("the row added:\n%s", now)
	}
	if _, err := reserves.LoadRateSeries(series); err != nil {
		t.Errorf("the engine's reader: %v", err)
	}
	e.noErrors("the yearly averages' table page")
}

// §3.1 for the cost and spread by WAL: each of the asset rules' three
// tables opens on the table page with rows by weighted average life, a
// tab for each rating as the file has them and no between-rows choice
// (the nearest row, always); a value changed and saved: that value only;
// a percent refused in words.
func TestShapedWALPages(t *testing.T) {
	e := newEnv(t)
	_, rules, naic := shapedFixture(e)
	origRules, _ := os.ReadFile(rules)
	doc := "/doc/asset_overlay/" + url.PathEscape(rules)
	for _, c := range []struct{ key, file, value, shot, was, now string }{
		{"replace.defaults.baseline_table", "table_a.csv", "Annual default cost", "cost_by_wal_table_a", "PBR6,5,0.0008", "PBR6,5,0.0009"},
		{"replace.defaults.current_spread_table", "tables_f_g.csv", "Annual spread", "spread_by_wal_tables_f_g", "PBR6,5,0.0100", "PBR6,5,0.0105"},
		{"replace.defaults.long_term_spread_table", "tables_h_i.csv", "Annual spread", "", "PBR6,5,0.0090", "PBR6,5,0.0095"},
	} {
		table := filepath.Join(naic, c.file)
		orig, _ := os.ReadFile(table)
		e.open(doc)
		e.wait(`!!document.querySelector('[id="field-` + c.key + `"] [data-table-summary]')`)
		var small string
		e.js(`document.querySelector('[id="field-`+c.key+`"] [data-table-summary]').textContent`, &small)
		if small != "weighted average life · 4 rows · by rating" {
			t.Errorf("%s: the field's small line %q", c.key, small)
		}
		e.open(doc + "/table:" + c.key)
		e.wait(`!!document.querySelector(".ktablepage [data-values-switch]")`)
		var p shapedPage
		e.js(readShapedPage, &p)
		if p.Rows != "Weighted average life (years)" || p.Between != "Step" || p.Heads[len(p.Heads)-1] != c.value || len(p.Tabs) < 2 || p.Tabs[0] != "PBR3" {
			t.Errorf("%s: the page %+v", c.key, p)
		}
		if len(p.Lines) == 0 || !strings.Contains(p.Lines[0], "read at the nearest weighted average life the table has") {
			t.Errorf("%s: the read-back %v", c.key, p.Lines)
		}
		if e.act(`!!document.querySelector(".ktablepage #tb-between-step")`) {
			t.Errorf("%s: a between-rows choice is drawn", c.key)
		}
		if c.shot != "" {
			e.shapedShot(c.shot)
		}
		// A percent at PBR6, 5 years: refused.
		e.js(`(() => { const sw = document.querySelector(".ktablepage [data-values-switch]"); [...sw.querySelectorAll("label")].find((b) => b.textContent === "PBR6").click(); return true; })()`, nil)
		e.wait(`document.querySelector("[data-grid-title]").textContent === "Values · PBR6"`)
		e.typeShaped(`.ktablepage .tsheet input[data-row="1"][data-col="0"]`, "1.5")
		var saved bool
		e.js(saveClick, &saved)
		e.wait(`!!document.querySelector(".ktablepage [data-table-refused]")`)
		e.js(readShapedPage, &p)
		if !strings.Contains(p.Refused, c.file+" holds 1.5 for PBR6 at 5 years, which looks like a percent; rates are decimals: 0.015 for 1.5%") {
			t.Errorf("%s: the refusal %q", c.key, p.Refused)
		}
		if now, _ := os.ReadFile(table); !bytes.Equal(now, orig) {
			t.Fatalf("%s: a refused table was written", c.key)
		}
		e.typeShaped(`.ktablepage .tsheet input[data-row="1"][data-col="0"]`, strings.Split(c.now, ",")[2])
		e.js(saveClick, &saved)
		now, _ := os.ReadFile(table)
		if want := strings.Replace(string(orig), c.was, c.now, 1); !saved || tableBody(t, now) != tableBody(t, []byte(want)) {
			t.Errorf("%s: saved %v:\n%s", c.key, saved, now)
		}
		if r, _ := os.ReadFile(rules); !bytes.Equal(r, origRules) {
			t.Errorf("%s: the asset rules changed:\n%s", c.key, r)
		}
	}
	e.noErrors("the tables by weighted average life")
}

// A file of another shape is refused in words: the yearly averages' key
// pointed at Table A, Table A's at the series. The drawer lists the
// model's tables of the field's shape (both closes' Tables F and G and H
// and I for a spread), each with its folder.
func TestShapedOtherShapeAndDrawer(t *testing.T) {
	e := newEnv(t)
	val, rules, _ := shapedFixture(e)
	raw, _ := os.ReadFile(val)
	os.WriteFile(val, bytes.Replace(raw, []byte("series: ../../../us_stat/moodys_june30.csv"), []byte("series: ../naic/2026-01-31/table_a.csv"), 1), 0o644)
	e.open("/doc/valuation/" + url.PathEscape(val) + "/table:us_stat.vm20.npr_rates.series")
	e.wait(`!!document.querySelector(".ktablepage [data-table-err]")`)
	var p shapedPage
	e.js(readShapedPage, &p)
	if !strings.Contains(p.Err, "table_a.csv is not a table of averages by year of the 12 and 36 months to June 30: it needs a row for each year") {
		t.Errorf("the series on Table A: %q", p.Err)
	}
	// In the page's words: the shape's headings, never the engine's columns.
	if !strings.Contains(p.Err, "with the columns Year, 12 months to June 30 and 36 months to June 30") {
		t.Errorf("the series on Table A, its columns: %q", p.Err)
	}
	for _, n := range []string{"moodys_12m", "moodys_36m", "wal_at_valuation"} {
		if strings.Contains(p.Err, n) {
			t.Errorf("the refusal names the engine's column %s: %q", n, p.Err)
		}
	}
	e.ruleCheck("a table of another shape")
	// The drawer of the current spreads: the model's spreads by WAL.
	e.open("/doc/asset_overlay/" + url.PathEscape(rules))
	e.wait(`!!document.querySelector('[id="field-replace.defaults.current_spread_table"] [data-table-summary]')`)
	e.openMenu(`[id="field-replace.defaults.current_spread_table"]`)
	e.wait(`!!document.querySelector(".kmenu button[data-value=drawer]")`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`document.querySelectorAll(".kdrawer .kdlist button").length > 0`)
	var d struct {
		Heading string
		Items   []string
	}
	e.js(`({ Heading: document.querySelector(".kdrawer [data-drawer-heading]").textContent,
		Items: [...document.querySelectorAll(".kdrawer .kdlist button")].map((b) => b.textContent) })`, &d)
	want := []string{"tables_f_g.csv reporting/us_stat_two_entities/naic/2026-01-31", "tables_h_i.csv reporting/us_stat_two_entities/naic/2026-01-31",
		"tables_f_g.csv reporting/us_stat_two_entities/naic/2027-01-31", "tables_h_i.csv reporting/us_stat_two_entities/naic/2027-01-31"}
	for _, w := range want {
		if !strings.Contains(strings.Join(d.Items, "|"), w) {
			t.Errorf("the drawer lists %v, want %q among them", d.Items, w)
		}
	}
	if d.Heading != "Tables of this kind in the model" || strings.Contains(strings.Join(d.Items, "|"), "table_a.csv") {
		t.Errorf("the drawer %+v", d)
	}
	// A table picked: its preview headed in the page's words.
	e.js(`(() => { [...document.querySelectorAll(".kdrawer .kdlist button")].find((b) => b.textContent.startsWith("tables_f_g.csv")).click(); return true; })()`, nil)
	e.wait(`!!document.querySelector(".kdrawer [data-drawer-preview] .kdgrid th")`)
	var heads []string
	e.js(`[...document.querySelectorAll(".kdrawer [data-drawer-preview] .kdgrid th")].map((x) => x.textContent)`, &heads)
	if strings.Join(heads, "|") != "Rating|Weighted average life (years)|Annual spread" {
		t.Errorf("the drawer's preview headings %v", heads)
	}
	e.shapedShot("drawer_spread_by_wal")
	e.noErrors("the drawer of a spread by WAL")
}

// §2.3 and §3.2: New table… opens the table page with the shape's
// headings and no rows; rows typed and saved, the file is one the
// engine's reader accepts, and the field names it.
func TestShapedNewTables(t *testing.T) {
	e := newEnv(t)
	val, rules, _ := shapedFixture(e)
	// The yearly averages.
	doc := "/doc/valuation/" + url.PathEscape(val)
	e.open(doc + "/table:us_stat.vm20.npr_rates.series?new=1")
	e.wait(`!!document.querySelector(".ktablepage [data-shape-rows]")`)
	var p shapedPage
	e.js(readShapedPage, &p)
	if p.Rows != "None" || p.Cols != "None" || p.Name != "New table" {
		t.Errorf("a new series %+v", p)
	}
	e.shapedShot("averages_new_table")
	e.typeIn("[data-shape-rows]", "projection_year")
	e.typeShaped(`.ktablepage .tsheet input[data-row="0"][data-index-cell]`, "2025")
	e.typeShaped(`.ktablepage .tsheet input[data-row="0"][data-col="1"]`, "0.0559")
	e.typeShaped(`.ktablepage .tsheet input[data-row="0"][data-col="2"]`, "0.0544")
	e.wait(`(document.querySelector(".ktablepage [data-readback-line]") || {}).textContent.endsWith("through 2025.")`)
	var saved bool
	e.js(saveClick, &saved)
	raw, _ := os.ReadFile(val)
	newSeries := filepath.Join(filepath.Dir(val), "tables", "valuation_us_stat_vm20_npr_rates_series.csv")
	if !strings.Contains(string(raw), "series: tables/valuation_us_stat_vm20_npr_rates_series.csv") {
		t.Fatalf("the valuation file:\n%s", raw)
	}
	s, err := reserves.LoadRateSeries(newSeries)
	if err == nil {
		_, err = s.Averages("moodys_12m", "moodys_36m")
	}
	if err != nil {
		t.Errorf("the engine's reader: %v", err)
	}
	// A spread by WAL: rows by WAL, varied by rating (added on the page).
	doc = "/doc/asset_overlay/" + url.PathEscape(rules)
	e.open(doc + "/table:replace.defaults.long_term_spread_table?new=1")
	e.wait(`!!document.querySelector(".ktablepage [data-varies-add]")`)
	e.js(readShapedPage, &p)
	if p.Rows != "None" || p.Cols != "None" || p.Between != "Step" {
		t.Errorf("the new table starts with %+v", p)
	}
	e.noErrors("new tables of the shapes")
}
