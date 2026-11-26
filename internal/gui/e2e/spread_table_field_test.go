//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// VP1b: a spread table on the standard table field, the table drawer and
// the table page.

// spreadRun runs the starter's projection into a folder of its own and
// returns every CSV it wrote, by its path under the folder.
func spreadRun(t *testing.T, model string) map[string][]byte {
	t.Helper()
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out = filepath.Join(t.TempDir(), "out")
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("run: %v", err)
	}
	out := map[string][]byte{}
	filepath.WalkDir(o.Out, func(p string, d fs.DirEntry, err error) error {
		// (run_inputs.csv records each input file's modified time, which a
		// save of the page touches even when its bytes are the same.)
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".csv") && d.Name() != "run_inputs.csv" {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(o.Out, p)
			out[rel] = b
		}
		return nil
	})
	if len(out) == 0 {
		t.Fatal("the run wrote no CSV")
	}
	return out
}

// spreadPage reads the spread table's page as drawn.
type spreadPage struct {
	Rows, Cols, Between, ValueHead, Title, Used string
	Tabs                                        []string
	Lines                                       []string
	ReadOnly, BaseRow                           bool
}

const readSpreadPage = `(() => {
	const p = document.querySelector(".ktablepage");
	const rows = p.querySelector("[data-shape-rows]"), cols = p.querySelector("[data-shape-cols]"), val = (x) => (!x ? "" : x.tagName === "SELECT" ? x.value : x.textContent);
	const sw = p.querySelector("[data-values-switch]");
	return { Rows: val(rows), Cols: val(cols),
		Between: val(p.querySelector("[data-shape-between]")),
		ValueHead: [...p.querySelectorAll(".tsheet th")].map((x) => x.textContent).pop() || "",
		Title: document.getElementById("page-title").textContent, Used: p.querySelector("[data-used-by]").textContent,
		Tabs: sw ? [...sw.querySelectorAll("label")].map((b) => b.textContent) : [],
		Lines: [...p.querySelectorAll("[data-readback-line]")].map((x) => x.textContent),
		ReadOnly: "readOnly" in p.dataset, BaseRow: !!p.querySelector("[data-sens-base-table]") };
})()`

// A spread table opened from a strategy's page (the ALM starter's): the
// standard source field on Table under Advanced, its small line the
// server's; its chevron opens the table page with rows by years to
// maturity, a tab for each rating and no between-rows choice; saved
// unchanged, the table and the run's outputs are unchanged; a value
// changed, saved and reloaded; the strategy file still names the table by
// its file name; the long-term table left blank keeps its meaning.
func TestSpreadTableFromStrategy(t *testing.T) {
	e, model := newStarterEnv(t, "alm")
	table := filepath.Join(model, "assets", "spreads.csv")
	strat := filepath.Join(model, "strategies", "starter_fixed.yaml")
	origTable, _ := os.ReadFile(table)
	origStrat, _ := os.ReadFile(strat)
	before := spreadRun(t, model)

	openAdvanced := func() {
		e.open("/strategy/starter_fixed")
		e.wait(`!!document.querySelector('#buys-table tr[data-row="corp_a_10y"]')`)
		e.clickSel("#advanced-toggle")
		e.wait(`!!document.querySelector('[id="field-spreads.table"] [data-table-summary]')`)
	}
	openAdvanced()
	var f struct {
		Mode, Small, Href, Long, LongMode, LongBlank string
		Menu                                         []string
	}
	e.js(`(() => {
		const r = document.querySelector('[id="field-spreads.table"]'), l = document.querySelector('[id="field-spreads.long_term_table"]');
		return { Mode: r.querySelector("[data-table-std]").dataset.tableMode, Small: r.querySelector("[data-table-summary]").textContent,
			Href: r.querySelector("[data-table-page]").getAttribute("href"), Long: l.querySelector("input").value,
			LongMode: l.querySelector("[data-table-std]").dataset.tableMode, LongBlank: l.querySelector("input").placeholder || l.textContent, Menu: [] };
	})()`, &f)
	if f.Mode != "table" || f.Small != "years to maturity · 4 rows · by rating" || f.Href != "#/strategy/starter_fixed/table:spreads.table" {
		t.Errorf("the spread table's field %+v", f)
	}
	if f.Long != "" || f.LongMode != "table" || !strings.Contains(f.LongBlank, "first table throughout") {
		t.Errorf("the long-term table left blank %+v", f)
	}
	// Its source menu: Table… (the drawer), no flat rate.
	e.openMenu(`[id="field-spreads.table"]`)
	var words []string
	e.js(`[...document.querySelectorAll(".kmenu:not(.kflyout) .kmitems > button .kml")].map(x => x.textContent)`, &words)
	if strings.Join(words, "|") != "Table…" {
		t.Errorf("the menu %v", words)
	}
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)

	// The table page.
	e.open("/strategy/starter_fixed/table:spreads.table")
	e.wait(`!!document.querySelector(".ktablepage [data-col-index]")`)
	var p spreadPage
	e.js(readSpreadPage, &p)
	if p.Rows != "rating" || p.Cols != "tenor" || p.Between != "interpolate" ||
		len(p.Tabs) != 0 || p.Title != "New money spread table" || !strings.Contains(p.Used, "starter_fixed") {
		t.Errorf("the table page %+v", p)
	}
	if len(p.Lines) != 1 || !strings.Contains(p.Lines[0], "always read in a straight line between the rows") {
		t.Errorf("the read-back %v", p.Lines)
	}
	if e.act(`!!document.querySelector(".ktablepage [data-shape-row='Between rows'] [role=radiogroup], .ktablepage #tb-between-step")`) {
		t.Error("a between-rows choice is drawn")
	}
	e.screenshot("vp1b_ebs_current_spreads")
	// Saved unchanged: nothing written.
	var saved bool
	e.js(saveClick, &saved)
	if now, _ := os.ReadFile(table); !bytes.Equal(now, origTable) {
		t.Fatalf("saved unchanged, the table changed:\n%s", now)
	}
	if now, _ := os.ReadFile(strat); !bytes.Equal(now, origStrat) {
		t.Fatalf("saved unchanged, the strategy changed:\n%s", now)
	}
	after := spreadRun(t, model)
	for k, b := range before {
		if !bytes.Equal(after[k], b) {
			t.Errorf("saved unchanged, the run's %s changed", k)
		}
	}
	// A value changed (BBB, 5 years), saved and reloaded.
	bbb := `.ktablepage .tsheet input[aria-label="Rating BBB, tenor 5y"]`
	e.typeIn(bbb, "0.0160")
	e.js(saveClick, &saved)
	now, _ := os.ReadFile(table)
	if want := strings.Replace(string(origTable), "BBB,5,0.0150", "BBB,5,0.0160", 1); !saved || tableBody(t, now) != tableBody(t, []byte(want)) {
		t.Fatalf("saved %v:\n%s", saved, now)
	}
	if raw, _ := os.ReadFile(strat); !strings.Contains(string(raw), "spreads: {table: ../assets/spreads.csv}") {
		t.Errorf("the strategy no longer names the table by its file name:\n%s", raw)
	}
	e.open("/strategy/starter_fixed/table:spreads.table")
	e.wait(`!!document.querySelector(".ktablepage [data-col-index]")`)
	var v string
	e.js(`document.querySelector(`+jsString(bbb)+`).value`, &v)
	if v != "0.0160" {
		t.Errorf("reloaded, BBB at 5 years shows %q", v)
	}
	// Back to the strategy page by the frame's Back.
	e.clickSel("#page-back")
	e.wait(`location.hash === "#/strategy/starter_fixed" && !!document.querySelector('#buys-table')`)
	e.noErrors("a spread table from the strategy page")
}

// A spread table in the old layout (one line per rating, the years across
// the top): the field is red, and the table page says EF1b's one message,
// once, and nothing of the strategy's other errors (engine keys).
func TestSpreadTableOldLayout(t *testing.T) {
	e, model := newStarterEnv(t, "alm")
	os.WriteFile(filepath.Join(model, "assets", "spreads.csv"), []byte("rating,1,5,10,30\nA,0.007,0.009,0.011,0.0125\nBBB,0.012,0.015,0.0175,0.019\n"), 0o644)
	e.open("/strategy/starter_fixed")
	e.wait(`!!document.querySelector('#buys-table')`)
	e.clickSel("#advanced-toggle")
	e.wait(`!!document.querySelector('[id="field-spreads.table"] [data-file-error]')`)
	e.open("/strategy/starter_fixed/table:spreads.table")
	e.wait(`!!document.querySelector(".ktablepage [data-table-err]")`)
	var p struct {
		Msg, Banners     string
		Reds             int
		Values, Readback bool
	}
	e.js(`(() => { const pg = document.querySelector(".ktablepage"); const shown = (sel) => { const x = pg.querySelector(sel); return !!x && !x.hidden && x.offsetParent !== null; };
		return { Msg: pg.querySelector("[data-table-err]").textContent, Banners: [...document.querySelectorAll(".banner")].map((b) => b.textContent).join(" | "),
			Reds: document.querySelectorAll("[data-file-error], .banner.bad").length, Values: shown('[data-group="Values"]'), Readback: shown('[data-group="Read-back"]') }; })()`, &p)
	if !strings.Contains(p.Msg, "a layout that is no longer read") || !strings.Contains(p.Msg, "one row for each rating and years to maturity") {
		t.Errorf("the message %q", p.Msg)
	}
	if p.Reds != 0 || p.Banners != "" || !p.Values || !p.Readback || strings.Contains(p.Msg, "weights.") || strings.Contains(p.Msg, "give templates") {
		t.Errorf("the table page %+v", p)
	}
	e.ruleCheck("a spread table in the old layout")
}

// The stress page's spread table (a strategy variant in a sensitivity)
// reaches the same table page, read only while it is the base's table.
func TestSpreadTableFromStress(t *testing.T) {
	e, _ := sn3aEnv(t, "alm", `{name: "v", strategy_variant: true}`)
	e.open("/sensitivity/v/strategy/spreads")
	e.wait(`!!document.querySelector('[id="field-spreads.table"] [data-table-page]')`)
	var href string
	e.js(`document.querySelector('[id="field-spreads.table"] [data-table-page]').getAttribute("href")`, &href)
	if href != "#/sensitivity/v/strategy/spreads/table:spreads.table" {
		t.Errorf("the chevron leads to %q", href)
	}
	e.open("/sensitivity/v/strategy/spreads/table:spreads.table")
	e.wait(`!!document.querySelector(".ktablepage [data-col-index]")`)
	var p spreadPage
	e.js(readSpreadPage, &p)
	if !p.ReadOnly || !p.BaseRow || p.Rows != "rating" || p.Cols != "tenor" || p.Between != "interpolate" || len(p.Tabs) != 0 {
		t.Errorf("the stress's table page %+v", p)
	}
	e.noErrors("a spread table from a stress")
}

// editOwnTable opens the spread table field's drawer, shows the table the
// field already names (spreads.csv, listed by its full path while the field
// spells it ../assets/spreads.csv) and clicks Edit: the page must stay
// clean (no "Save changes" question at any point) and land on want, the
// page's own table page with no ?file=.
func (e *env) editOwnTable(want string) {
	e.t.Helper()
	e.js(`(() => { window.__askedSave = false; if (!window.__watchAsk) { window.__watchAsk = new MutationObserver(() => { if (document.querySelector("dialog[open]")) window.__askedSave = true; }); window.__watchAsk.observe(document.body, { childList: true, subtree: true, attributes: true }); } return true; })()`, nil)
	e.openMenu(`[id="field-spreads.table"]`)
	e.drawerShow("spreads.csv")
	e.wait(`!document.querySelector(".kdrawer [data-drawer-edit]").disabled`)
	e.clickSel(".kdrawer [data-drawer-edit]")
	e.wait(`location.hash === ` + jsString(want) + ` && !!document.querySelector(".ktablepage [data-col-index]")`)
	var st struct {
		Asked, Dialog, Unsaved bool
		Hash                   string
	}
	e.js(`({ Asked: !!window.__askedSave, Dialog: !!document.querySelector("dialog[open]"), Unsaved: !document.getElementById("unsaved").classList.contains("hidden"), Hash: location.hash })`, &st)
	if st.Asked || st.Dialog || st.Unsaved || st.Hash != want {
		e.t.Errorf("Edit on the field's own table: %+v, want %q with no question and nothing unsaved", st, want)
	}
}

// answerLeave waits for the page's "Save changes" question and answers it
// (Cancel, Discard or Save).
func (e *env) answerLeave(label string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("dialog[open]")`)
	e.js(`(() => { const b = [...document.querySelectorAll("dialog[open] button")].find((x) => x.textContent === `+jsString(label)+`); b.click(); return true; })()`, nil)
	e.wait(`!document.querySelector("dialog[open]")`)
}

// spreadOtherTable is TestSpreadTableOtherTable on one page with no layout
// of its own: open() draws the page with the spread table field (naming
// spreads.csv, beside spreads2.csv), base its route, file the YAML it
// edits, rel2 spreads2.csv as the field spells it.
func spreadOtherTable(t *testing.T, e *env, open func(), base, file, rel2 string) {
	t.Helper()
	orig, _ := os.ReadFile(file)
	own := base + "/table:spreads.table"
	field := `[id="field-spreads.table"]`
	shown := func(name string) string {
		return `location.hash === ` + jsString(own) + ` && (document.querySelector(".ktablepage [data-table-name]") || {}).textContent === ` + jsString(name) + ` && !!document.querySelector(".ktablepage [data-col-index]")`
	}
	// Edit on another table: the page has a change not saved, so it asks;
	// Cancel stays, the pick kept, written relative as the field spells it.
	open()
	e.openMenu(field)
	e.drawerShow("spreads2.csv")
	e.wait(`!document.querySelector(".kdrawer [data-drawer-edit]").disabled`)
	e.clickSel(".kdrawer [data-drawer-edit]")
	e.answerLeave("Cancel")
	var st struct{ Hash, Value string }
	e.js(`({ Hash: location.hash, Value: document.querySelector('`+field+` input').value })`, &st)
	if st.Hash != base || st.Value != rel2 {
		t.Errorf("%s: after Cancel %+v, want %q naming %q", base, st, base, rel2)
	}
	// The chevron after that unsaved change: Discard drops it and lands on
	// the table the field names, spreads.csv (never spreads2.csv).
	e.clickSel(field + ` [data-table-page]`)
	e.answerLeave("Discard")
	e.wait(shown("spreads.csv"))
	if now, _ := os.ReadFile(file); !bytes.Equal(now, orig) {
		t.Errorf("%s: Discard changed the file:\n%s", base, now)
	}
	// Edit on another table, Discard: the pick dropped, the table page the
	// field's own (spreads.csv), never the dropped spreads2.csv.
	open()
	e.openMenu(field)
	e.drawerShow("spreads2.csv")
	e.wait(`!document.querySelector(".kdrawer [data-drawer-edit]").disabled`)
	e.clickSel(".kdrawer [data-drawer-edit]")
	e.answerLeave("Discard")
	e.wait(shown("spreads.csv"))
	if now, _ := os.ReadFile(file); !bytes.Equal(now, orig) {
		t.Errorf("%s: Discard after Edit changed the file:\n%s", base, now)
	}
	// Edit on another table, Save: the file names it, relative, and the
	// table page shows it.
	open()
	e.openMenu(field)
	e.drawerShow("spreads2.csv")
	e.wait(`!document.querySelector(".kdrawer [data-drawer-edit]").disabled`)
	e.clickSel(".kdrawer [data-drawer-edit]")
	e.answerLeave("Save")
	e.wait(shown("spreads2.csv"))
	if now, _ := os.ReadFile(file); !strings.Contains(string(now), rel2) {
		t.Errorf("%s: saved:\n%s", base, now)
	}
	os.WriteFile(file, orig, 0o644)
}

// Edit on a different table, and the chevron after an unsaved edit, on
// the pages whose table page is a document of its own (the strategy page,
// the plain document page, a sensitivity's copy of the old asset file):
// the page asks to save first; Discard lands on the table the field names,
// never the one picked and dropped; Save names the picked table, relative.
func TestSpreadTableOtherTable(t *testing.T) {
	e, model := newStarterEnv(t, "alm")
	assetsDir := filepath.Join(model, "assets")
	two, _ := os.ReadFile(filepath.Join(assetsDir, "spreads.csv"))
	os.WriteFile(filepath.Join(assetsDir, "spreads2.csv"), bytes.Replace(two, []byte("AAA,1,0.0030"), []byte("AAA,1,0.0031"), 1), 0o644)
	strat := filepath.Join(model, "strategies", "starter_fixed.yaml")
	spreadOtherTable(t, e, func() {
		e.open("/strategy/starter_fixed")
		e.wait(`!!document.querySelector('#buys-table')`)
		e.clickSel("#advanced-toggle")
		e.wait(`!!document.querySelector('[id="field-spreads.table"] [data-table-std]')`)
	}, "#/strategy/starter_fixed", strat, "../assets/spreads2.csv")
	doc := "#/doc/strategy/" + url.PathEscape(strat)
	spreadOtherTable(t, e, func() {
		e.open(doc[1:])
		e.wait(`!!document.querySelector('[id="field-spreads.table"] [data-table-std]')`)
	}, doc, strat, "../assets/spreads2.csv")
	// A sensitivity's copy of the old asset file, its tables beside it.
	legacy, err := os.ReadFile("../../../testdata/assets/assets_trading.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sens := filepath.Join(model, "sens")
	os.MkdirAll(sens, 0o755)
	cp := filepath.Join(sens, "assets_copy.yaml")
	os.WriteFile(cp, bytes.Replace(legacy, []byte("spreads: {table: spreads_by_rating_term.csv}"), []byte("spreads: {table: spreads.csv}"), 1), 0o644)
	os.WriteFile(filepath.Join(sens, "spreads.csv"), two, 0o644)
	os.WriteFile(filepath.Join(sens, "spreads2.csv"), two, 0o644)
	asset := "#/sensitivities/assets/" + url.PathEscape(cp)
	spreadOtherTable(t, e, func() {
		e.open(asset[1:])
		e.wait(`!!document.querySelector('[id="field-spreads.table"] [data-table-std]')`)
	}, asset, cp, "spreads2.csv")
	e.noErrors("another table from a page with no layout")
}

// tableHrefNow is the route the drawer's Edit and New table… would take
// now for a key ("" when they are off).
const tableHrefNow = `(async () => { const { tablePages } = await import("./kit.js"); return tablePages.href ? tablePages.href("spreads.table", "") : ""; })()`

// The drawer's Edit stays on its own page: a page with a table page route
// (the strategy page), then the same strategy as a plain document
// (#/doc/strategy/<path>): Edit opens that page's own table page, never
// the strategy page's; then a page with no route of its own (the run's
// financials, no layout and no table page route): Edit and New table… are
// off, not left on an earlier page's route (another file's).
func TestSpreadTableDrawerStaysOnItsPage(t *testing.T) {
	e, model := newStarterEnv(t, "alm")
	strat := filepath.Join(model, "strategies", "starter_fixed.yaml")
	e.open("/strategy/starter_fixed")
	e.wait(`!!document.querySelector('#buys-table')`)
	var href string
	e.js(tableHrefNow, &href)
	if href != "#/strategy/starter_fixed/table:spreads.table" {
		t.Fatalf("the strategy page's table route %q", href)
	}
	own := "#/doc/strategy/" + url.PathEscape(strat) + "/table:spreads.table"
	e.open("/doc/strategy/" + url.PathEscape(strat))
	e.wait(`!!document.querySelector('[id="field-spreads.table"] [data-table-std]')`)
	e.js(tableHrefNow, &href)
	if href != own {
		t.Errorf("on the plain document the drawer leads to %q, want %q", href, own)
	}
	var chev string
	e.js(`(() => { const a = document.querySelector('[id="field-spreads.table"] [data-table-page]'); return a ? a.getAttribute("href") : ""; })()`, &chev)
	if chev != own {
		t.Errorf("the chevron leads to %q, want %q", chev, own)
	}
	// Edit from the drawer on the table the field already names: the
	// document's own table page, the field untouched (no unsaved changes,
	// no question), the strategy file unchanged.
	before, _ := os.ReadFile(strat)
	e.editOwnTable(own)
	// The same on the strategy page.
	e.open("/strategy/starter_fixed")
	e.wait(`!!document.querySelector('#buys-table')`)
	e.clickSel("#advanced-toggle")
	e.wait(`!!document.querySelector('[id="field-spreads.table"] [data-table-std]')`)
	e.editOwnTable("#/strategy/starter_fixed/table:spreads.table")
	if now, _ := os.ReadFile(strat); !bytes.Equal(now, before) {
		t.Errorf("Edit changed the strategy file:\n%s", now)
	}
	// A page with no table page route of its own: Edit and New table… off.
	e.open("/strategy/starter_fixed")
	e.wait(`!!document.querySelector('#buys-table')`)
	e.open("/doc/financials/" + url.PathEscape(filepath.Join(model, "financials.yaml")))
	e.wait(`!!document.querySelector(".form")`)
	e.js(tableHrefNow, &href)
	if href != "" {
		t.Errorf("a page with no route keeps an earlier page's: %q", href)
	}
	e.noErrors("the drawer's Edit on its own page")
}
