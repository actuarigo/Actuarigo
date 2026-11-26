//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/chromedp/chromedp"
)

// sunsetLine is a line on the Sunset extract, with its own copy of the
// preneed assumptions.
const sunsetLine = "  - {name: sunset, product: preneed, inforce: inforce/sunset_preneed.txt, inforce_layout: inforce/sunset_preneed.yaml, assumptions: liability_assumptions_sunset.yaml}\n"

func newSunsetEnv(t *testing.T) *env {
	t.Helper()
	e := newEnvWith(t, e2eProjection+sunsetLine)
	raw, err := os.ReadFile(filepath.Join(e.td, "liability_assumptions.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(e.td, "liability_assumptions_sunset.yaml"), raw, 0o644)
	return e
}

// varyOptions is a field's Varies by list: offered (enabled) and not
// offered (disabled, their text).
const varyOptions = `((sel) => { const s = document.querySelector(sel + " .vpanel"); if (!s) return null;
  return { offered: [...s.querySelectorAll("input[data-dim]:not(:disabled)")].map(i => i.dataset.dim),
    not: [...s.querySelectorAll(".unoffered label")].map(l => l.textContent) }; })`

// tickDim ticks (or unticks) a condition in a field's Varies by list,
// opening the list first, and waits for the redraw.
const tickDim = `(async (sel, dim) => { const box = document.querySelector(sel);
  if (!box.querySelector(".vpanel") || box.querySelector(".vpanel.hidden")) box.querySelector(".vary-by button.varyby").click();
  box.querySelector('.vpanel input[data-dim="' + dim + '"]').click();
  await new Promise(r => setTimeout(r, 200)); return true; })`

// ruleRows are a field's table rows as text: each cell's input or its text.
const ruleRows = `((sel) => [...document.querySelectorAll(sel + " table.rules tr")].map(r => [...r.querySelectorAll("td")].map(td => { const x = td.querySelector("select,input"); return x ? x.value : td.textContent; }).join("|")))`

type varyChoices struct {
	Offered []string `json:"offered"`
	Not     []string `json:"not"`
}

// On the Sunset line the vary-by choices are the extract's: its declared
// attributes (channel, state, assign) are offered, underwriting class and
// smoker status are listed as not in the file (in the scalar's rules
// editor). Choosing channel builds one row per channel code and everyone
// else; the save writes {channel: <code>, value: …} rules, and the page
// reopens on the scalar varied by channel.
func TestVaryByAttributes(t *testing.T) {
	e := newSunsetEnv(t)
	e.open("/product/sunset/mortality")
	e.toRulesEditor(`#field-mortality\\.scalar`)
	e.wait(`!!document.querySelector('#field-mortality\\.scalar .vary-by')`)
	var scalar varyChoices
	e.js(varyOptions+`('#field-mortality\\.scalar')`, &scalar)
	for _, c := range []varyChoices{scalar} {
		for _, want := range []string{"channel", "state", "assign"} {
			if !strings.Contains(strings.Join(c.Offered, ","), want) {
				t.Errorf("offered %v lacks %s", c.Offered, want)
			}
		}
		not := strings.Join(c.Not, "\n")
		if !strings.Contains(not, "underwriting class: not in the in-force file") || !strings.Contains(not, "smoker status: not in the in-force file") {
			t.Errorf("not offered: %v", c.Not)
		}
		if strings.Contains(strings.Join(c.Offered, ","), "uw_class") {
			t.Errorf("uw_class offered: %v", c.Offered)
		}
	}
	// No trip to the wizard: the file's other columns are in the list
	// (SPEC_I3b), under Advanced too.
	e.advanced(true)
	var link bool
	e.js(`!!document.querySelector('#field-mortality\\.scalar [data-vary-more]')`, &link)
	if link {
		t.Error("Vary by something else… shown")
	}
	e.advanced(false)
	e.js(`(document.getElementById("field-mortality.scalar").scrollIntoView({block: "center"}), true)`, nil)
	e.screenshot("varies_by_choices")

	// Vary the scalar by channel (the source menu's Varies by…): a row per
	// channel code.
	e.varyByKit(`#field-mortality\\.scalar`, "channel")
	var rows []string
	e.js(`[...document.querySelectorAll('#field-mortality\\.scalar [data-branch]')].map(r => r.dataset.branch)`, &rows)
	if strings.Join(rows, "|") != "DIRECT|FH" {
		t.Errorf("rows %q", rows)
	}
	var saved bool
	e.js(saveClick, &saved)
	raw, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_sunset.yaml"))
	for _, want := range []string{"{channel: DIRECT, value: 1}", "{channel: FH, value: 1}"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("saved file lacks %q:\n%s", want, raw)
		}
	}
	e.open("/product/sunset/mortality")
	var summary string
	// Reopened: the varied input at rest, varied by channel.
	e.wait(`!!document.querySelector('#field-mortality\\.scalar [data-varied-summary], #field-mortality\\.scalar [data-varied-chip]')`)
	e.js(`(document.querySelector('#field-mortality\\.scalar [data-varied-summary]') || document.querySelector('#field-mortality\\.scalar [data-varied-chip]')).textContent`, &summary)
	if !strings.HasPrefix(summary, "Channel") {
		t.Errorf("reopened: %q", summary)
	}
	e.js(`(document.getElementById("field-mortality.scalar").scrollIntoView({block: "center"}), true)`, nil)
	e.screenshot("varies_by_channel")
	e.noErrors("vary by an attribute")
}

// A line whose file holds several underwriting classes offers underwriting
// class; one whose file holds one says so.
func TestVaryByUWClass(t *testing.T) {
	e := newEnv(t)
	var c varyChoices
	e.open("/product/ul/mortality")
	e.toRulesEditor(`#field-mortality\\.additive`)
	e.wait(`!!document.querySelector('#field-mortality\\.additive .vary-by')`)
	e.js(varyOptions+`('#field-mortality\\.additive')`, &c)
	if !strings.Contains(strings.Join(c.Offered, ","), "uw_class") {
		t.Errorf("ul: offered %v", c.Offered)
	}
	e.open("/product/preneed/mortality")
	e.toRulesEditor(`#field-mortality\\.scalar`)
	e.wait(`!!document.querySelector('#field-mortality\\.scalar .vary-by')`)
	e.js(varyOptions+`('#field-mortality\\.scalar')`, &c)
	if !strings.Contains(strings.Join(c.Not, "\n"), "underwriting class: one value only (standard)") {
		t.Errorf("preneed: not offered %v", c.Not)
	}
	e.noErrors("vary by class")
}

// A rule on a characteristic the line's file does not hold (underwriting
// class on the Sunset line) shows with a warning mark on its column, in
// the table and in the full view; the full view has a column only for the
// conditions the rules use, not for every one the file offers.
func TestVaryByNotInFile(t *testing.T) {
	e := newSunsetEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_sunset.yaml")
	raw, _ := os.ReadFile(p)
	text := strings.Replace(string(raw), "  scalar: 1.00 ", "  scalar: [{uw_class: preferred, value: 0.9}, {value: 1}] ", 1)
	if text == string(raw) {
		t.Fatal("no mortality scalar to replace")
	}
	os.WriteFile(p, []byte(text), 0o644)
	e.open("/product/sunset/mortality")
	e.toRulesEditor(`#field-mortality\\.scalar`)
	e.wait(`!!document.querySelector('#field-mortality\\.scalar table.rules')`)
	heads := `[...document.querySelectorAll('#field-mortality\\.scalar table.rules th')].map(th => (th.classList.contains("notinfile") ? "!" : "") + th.textContent.trim())`
	var got []string
	e.js(heads, &got)
	if len(got) == 0 || got[0] != "!Underwriting class ⚠" {
		t.Errorf("table heads %q", got)
	}
	e.js(`(async () => { [...document.querySelectorAll('#field-mortality\\.scalar button')].find(b => b.textContent === "more…").click(); await new Promise(r => setTimeout(r, 200)); return `+heads+`; })()`, &got)
	if len(got) != 3 || got[0] != "!Underwriting class ⚠" {
		t.Errorf("full view heads %q, want the one condition the rules use", got)
	}
	e.noErrors("not in the file")
}

// A line whose assumptions vary by underwriting class, on the Sunset
// extract's format (no class): the File formats card, the In-force files
// card, the menu item and the product's In-force file page say so.
func TestFormatNeeds(t *testing.T) {
	e := newSunsetEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_sunset.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(raw), "  scalar: 1.00 ", "  scalar: [{uw_class: preferred, value: 0.9}, {value: 1}] ", 1)), 0o644)
	const want = "sunset: varies by underwriting class, which the format does not map: the rules on underwriting class never match; every record takes the others"
	e.open("/liabilities/formats")
	e.wait(`!!document.querySelector('.fmtcard .needs li[data-missing="uw_class"]')`)
	var text string
	e.js(`document.querySelector('.fmtcard .needs li[data-missing="uw_class"]').textContent`, &text)
	if text != want {
		t.Errorf("formats card: %q", text)
	}
	e.wait(`[...document.querySelectorAll('.menubar [data-item="liabilities/formats"] .mi-tags .tag')].some(t => t.textContent === "1 format is missing fields its assumptions use")`)
	e.open("/liabilities/inforce")
	e.wait(`!!document.querySelector('.ifile .needs li[data-line="sunset"][data-missing="uw_class"]')`)
	// The In-force file page keeps no list of what the file lacks (UI02_3a).
	e.open("/product/sunset/policies/inforce")
	e.wait(`!!document.getElementById("identity-grid")`)
	var listed bool
	e.js(`!!document.getElementById("inforce-needs")`, &listed)
	if listed {
		t.Error("the In-force file page lists what the file lacks")
	}
	e.noErrors("format needs")
}

// A portfolio with no holdings file (a reported test): Default rate ›
// vary by rating is a table by rating alone (not a column for every
// condition), with no "null" anywhere in the field and one row to type
// a rating in; BBB and every other holding save as one rule each. The
// list says to choose a holdings file to see values. Default multiplier's
// + Add a range starts at 1, labelled projection years 1 on.
func TestVaryByHoldingNoFile(t *testing.T) {
	e := newALMEnv(t)
	p := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, append(raw, []byte("  - name: treaty_c\n    tags: [treaty_c]\n    assumptions: assets/treaty_c_assumptions.yaml\n")...), 0o644)
	os.WriteFile(filepath.Join(e.td, "assets", "treaty_c_assumptions.yaml"), []byte("format_version: 3\n\nratings: {scheme: letters}\ndefaults:\n  method: par_decrement\n"), 0o644)
	// The default rate is a class's (AC1): its file, opened on its own
	// until AC2a's class pages.
	assumptions := filepath.Join(e.td, "assets", "treaty_c_class.yaml")
	os.WriteFile(assumptions, []byte("format_version: 3\n\ninvestment_expense: 0.0010\ndefaults:\n  rate: 0.0010\n"), 0o644)
	e.open("/doc/asset_class/" + enc(assumptions))
	const fld = `[id="field-defaults.rate"]`
	e.wait(`!!document.querySelector('` + fld + ` .vary-by')`)
	e.js(tickDim+`('`+fld+`', "rating")`, nil)
	var st struct {
		Heads []string `json:"heads"`
		Text  string   `json:"text"`
		Rows  []string `json:"rows"`
		Note  bool     `json:"note"`
	}
	e.js(`(() => { const f = document.querySelector('`+fld+`');
		return { heads: [...f.querySelectorAll("table.rules th")].map(th => th.textContent), text: f.textContent, rows: `+ruleRows+`('`+fld+`'),
			note: f.textContent.includes("Choose a holdings file to see its values") }; })()`, &st)
	if len(st.Heads) != 3 || st.Heads[0] != "Rating" {
		t.Errorf("table heads %q, want Rating alone", st.Heads)
	}
	if strings.Contains(st.Text, "null") {
		t.Errorf("the field says null: %s", st.Text)
	}
	if len(st.Rows) != 3 || !strings.HasPrefix(st.Rows[1], "|") || !strings.HasPrefix(st.Rows[2], "Every other holding|") || !st.Note {
		t.Errorf("rows %q, note %v", st.Rows, st.Note)
	}
	e.screenshot("varies_by_holding_no_file")
	e.js(`(async () => { `+wizJS+`
		await type('`+fld+` table.rules input[aria-label="Rating"]', "BBB");
		const nums = document.querySelectorAll('`+fld+` table.rules input[aria-label="Default rate"]');
		nums[0].value = "0.004"; nums[0].dispatchEvent(new Event("input"));
		await sleep(100);
		return true; })()`, nil)
	// Default multiplier: + Add a range starts at 1, by projection year.
	var cell struct {
		Value string `json:"value"`
		Label string `json:"label"`
	}
	e.js(`(async () => { const f = document.querySelector('[id="field-defaults.scalar_by_projection_year"]');
		[...f.querySelectorAll("button")].find(b => b.textContent === "+ Add a range").click();
		await new Promise(r => setTimeout(r, 100));
		const i = f.querySelector(".ranges input.rv");
		return { value: i.value, label: i.getAttribute("aria-label") }; })()`, &cell)
	if cell.Value != "1" || cell.Label != "Default multiplier by projection year, projection years 1 on" {
		t.Errorf("+ year: %+v", cell)
	}
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	text, _ := os.ReadFile(assumptions)
	if !strings.Contains(string(text), "rating: BBB") || !strings.Contains(string(text), "0.004") || strings.Count(string(text), "value:") != 2 {
		t.Errorf("default rate by rating, saved:\n%s", text)
	}
	if !strings.Contains(string(text), "scalar_by_projection_year: [1]") {
		t.Errorf("default multiplier, saved:\n%s", text)
	}
	e.noErrors("vary by a holding's rating, no file")
}

// One Varies by control on the FDA withdrawals (by plan in the file):
// tick sex, a two-column table; untick plan, one column (sex) with each
// row's values; untick sex, which loses a value, asks first, then the
// same for all policies. The keyboard alone opens the list and ticks and
// unticks.
func TestVaryByTickUntick(t *testing.T) {
	e := newEnv(t)
	// The rules editor on the withdrawals, given the lapse fixture's rules
	// by plan, reached from the field's Varies by….
	p := filepath.Join(e.td, "liability_assumptions_fda.yaml")
	raw0, _ := os.ReadFile(p)
	const pw = "    partial_withdrawal_by_policy_year: [0.00, 0.02]  # 2% of the account value a year from year 2\n"
	if !strings.Contains(string(raw0), pw) {
		t.Fatal("not the FDA fixture this test knows")
	}
	os.WriteFile(p, []byte(strings.Replace(string(raw0), pw, "    partial_withdrawal_by_policy_year:\n      - {plan: SPDA5, value: [0.02, 0.03, 0.035, 0.04, 0.05, 0.20, 0.08]}\n      - {value: [0.02, 0.025, 0.03, 0.035, 0.04, 0.05, 0.06, 0.20, 0.08]}\n", 1)), 0o644)
	e.open("/product/fda/withdrawals")
	const fld = `[id="field-account_value.contract.partial_withdrawal_by_policy_year"]`
	// The withdrawals by plan are a Table that varies by plan (TB3): its
	// Varies by… is the rules editor, then its simpler view, the table by
	// plan.
	e.openMenu(fld)
	e.clickSel(".kmenu button[data-value='more:Varies by…']")
	e.wait(`!!document.querySelector('` + fld + ` .vary-by .chip')`)
	e.js(`([...document.querySelectorAll('`+fld+` button')].find(b => b.textContent === "simpler view").click(), true)`, nil)
	e.wait(`!!document.querySelector('` + fld + ` .vary-by .chip')`)
	chips := `[...document.querySelectorAll('` + fld + ` .vary-by .chip')].map(c => c.textContent).join(",")`
	var got string
	e.js(chips, &got)
	if got != "plan" {
		t.Fatalf("opens varying by %q, want plan", got)
	}
	// The keyboard alone: Enter on the button opens the list, focused on
	// its first condition; Tab to sex, Space ticks it.
	e.js(`(document.querySelector('`+fld+` .vary-by button.varyby').focus(), true)`, nil)
	e.key("\r")
	e.settleKeys()
	var focused string
	e.js(`document.activeElement.dataset.dim || ""`, &focused)
	if focused == "" {
		t.Fatal("Enter on Varies by does not open the list on a condition")
	}
	for i := 0; i < 8 && focused != "sex"; i++ {
		e.key("\t")
		e.js(`document.activeElement.dataset.dim || ""`, &focused)
	}
	if focused != "sex" {
		t.Fatal("Tab does not reach sex")
	}
	e.key(" ")
	e.settleKeys()
	e.js(chips, &got)
	if got != "plan,sex" {
		t.Fatalf("after ticking sex: %q", got)
	}
	var heads []string
	e.js(`(() => { const t = document.querySelector('`+fld+` table.rules'); return [...t.querySelectorAll('th')].filter(th => th.closest("table") === t).map(th => th.textContent); })()`, &heads)
	if len(heads) != 4 || heads[0] != "Plan" || heads[1] != "Sex" {
		t.Errorf("two-column table: %q", heads)
	}
	// SPDA5's row for male; a new row (everyone else's values) for female.
	e.js(`(async () => { const f = document.querySelector('`+fld+`');
		const set = (el, v) => { el.value = v; el.dispatchEvent(new Event(el.tagName === "SELECT" ? "change" : "input")); };
		set(f.querySelectorAll('table.rules [aria-label="Sex"]')[0], "male");
		[...f.querySelectorAll("button")].find(b => b.textContent === "+ row").click();
		await new Promise(r => setTimeout(r, 100));
		set(f.querySelectorAll('table.rules [aria-label="Sex"]')[1], "female");
		return true; })()`, nil)
	// Untick plan with the keyboard: Space on its focused checkbox.
	e.js(`(() => { const f = document.querySelector('`+fld+`'); if (f.querySelector(".vpanel.hidden")) f.querySelector(".vary-by button.varyby").click();
		f.querySelector('.vpanel input[data-dim="plan"]').focus(); return true; })()`, nil)
	e.key(" ")
	e.wait(`!document.querySelector('` + fld + ` .vary-by .chip[data-dim="plan"]')`)
	var rows []string
	e.js(chips, &got)
	// The rules table's own rows, each key and its list's shape (a Table:
	// TB3).
	e.js(`(() => { const t = document.querySelector('`+fld+` table.rules'); return [...t.querySelectorAll("tr")].filter(r => r.closest("table") === t).slice(1).map(r => { const k = r.querySelector("td select, td input");
		const l = (r.querySelector(".num .txt") || { textContent: "" }).textContent;
		return (k && k.tagName === "SELECT" ? k.value : r.cells[0].textContent) + "|" + l; }); })()`, &rows)
	if got != "sex" || len(rows) != 3 || rows[0] != "male|By policy year · 7 years" || rows[1] != "female|By policy year · 9 years" {
		t.Errorf("after unticking plan: %q, rows %q", got, rows)
	}
	// Untick sex: male's rates (SPDA5's) differ from everyone else's: asked.
	e.js(tickDim+`('`+fld+`', "sex")`, nil)
	if text := e.dialogText(); !strings.Contains(text, "keep everyone else's for all?") {
		t.Errorf("the dialog: %s", text)
	}
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
	e.wait(`!document.querySelector('` + fld + ` table.rules')`)
	// One schedule for every policy again: the standard field (UI03).
	e.wait(`!!document.querySelector('` + fld + ` [data-varied]') && ["one", "list"].includes(document.querySelector('` + fld + ` [data-varied]').dataset.view)`)
	var saved bool
	e.js(saveClick, &saved)
	raw, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	if strings.Contains(string(raw), "partial_withdrawal_by_policy_year:\n") || !strings.Contains(string(raw), "partial_withdrawal_by_policy_year: [0.02, 0.025") {
		t.Errorf("saved:\n%s", raw)
	}
	e.noErrors("tick and untick")
}

// settleKeys lets the page redraw after a key.
func (e *env) settleKeys() { chromedp.Run(e.ctx, chromedp.Sleep(150*time.Millisecond)) }

// has reports whether a selector finds an element.
func (e *env) has(sel string) bool {
	e.t.Helper()
	var ok bool
	e.js(`!!document.querySelector(`+jsString(sel)+`)`, &ok)
	return ok
}

// toReadView reads a number per record from the in-force file: the source
// field's In-force pick of column (a header; UI01_6c: every column of the
// file is listed).
func (e *env) toReadView(sel, column string) {
	e.t.Helper()
	e.wait(`!!document.querySelector('` + sel + ` .num .src, ` + sel + ` [data-view="read"]')`)
	var link bool
	e.js(`!!document.querySelector('`+sel+` [data-view="read"]')`, &link)
	if link { // a number scaled in overrides mode keeps the link
		e.clickSel(sel + ` [data-view="read"]`)
		return
	}
	e.clickSel(sel + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='inforce:` + column + `']")`)
	e.clickSel(".kmenu button[data-value='inforce:" + column + "']")
}

// attributesLine is a term line on the in-force file with attributes
// (mort_table, channel, mort_adj with 2 blank cells of 8, lapse_adj), on its
// own copy of the assumptions that read them, the mortality scalar set to
// scalar (YAML text).
func newAttributesEnv(t *testing.T, scalar string) (*env, string) {
	t.Helper()
	e := newEnvWith(t, e2eProjection+"  - {name: attributes, product: term, inforce: inforce_attributes.csv, inforce_layout: inforce_attributes_layout.yaml, assumptions: liability_assumptions_attributes_values.yaml}\n")
	p := filepath.Join(e.td, "liability_assumptions_attributes_values.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	const was = "  scalar: {from_inforce: mort_adj, default: 1.0}\n"
	if !strings.Contains(string(raw), was) {
		t.Fatal("test setup: the mortality scalar's line moved")
	}
	os.WriteFile(p, []byte(strings.Replace(string(raw), was, "  scalar: "+scalar+"\n", 1)), 0o644)
	return e, p
}

// readState is a field read from the in-force file (UI03: the standard
// field on In-force): the column named in the box, what the column holds,
// the blank cells' choice.
type readState struct {
	View   string `json:"view"`
	Column string `json:"column"`
	Facts  string `json:"facts"`
	Blanks string `json:"blanks"`
	Stop   bool   `json:"stop"`
	Use    bool   `json:"use"`
}

const readStateOf = `((sel) => { const f = document.querySelector(sel); const v = f.querySelector("[data-varied]"); if (!v) return null;
  const b = f.querySelector("[data-read-blank]");
  return { view: v.dataset.view, column: (f.querySelector(".num .txt") || {}).textContent || "", facts: f.querySelector("[data-read-facts]")?.textContent || "",
    blanks: b ? b.textContent : "", stop: !!f.querySelector('input[data-blank="stop"]:checked'), use: !!f.querySelector('input[data-blank="use"]:checked') }; })`

// A number assumption read from the in-force file: the In-force pick of
// MortAdj reads its attribute; the channel column, whose cells are not
// numbers, says so; mort_adj shows its range and its blank cells, a blank
// stopping the run until Use this value 1.0; saved as {from_inforce,
// default}, the file loads, and reopened the field is on In-force.
func TestReadFromInforceView(t *testing.T) {
	e, p := newAttributesEnv(t, "1.0")
	e.open("/product/attributes/mortality")
	const sel = `[id="field-mortality.scalar"]`
	pick := func(col string) {
		e.openMenu(sel)
		e.clickSel(`.kmenu button[data-value="inforce:` + col + `"]`)
		e.wait(`document.querySelector('` + sel + ` [data-varied]').dataset.view === "inforce"`)
	}
	var st readState
	// Channel holds text: greyed in the In-force list (UI01_6c).
	e.openMenu(sel)
	var greyed bool
	e.js(`[...document.querySelectorAll(".kmenu button:disabled .kml")].some(x => x.textContent === "Channel")`, &greyed)
	if !greyed {
		t.Error("the text column Channel is offered")
	}
	pick("MortAdj")
	e.js(readStateOf+`('`+sel+`')`, &st)
	if !st.Stop || st.Use || st.Facts != "In the file: 0.9 – 1.2 × table" {
		t.Errorf("mort_adj: %+v", st)
	}
	if !strings.HasPrefix(st.Blanks, "2 of 8 rows have no scale in mort_adj. For those rows:") {
		t.Errorf("mort_adj's blanks: %q", st.Blanks)
	}
	e.js(`(() => { const i = document.querySelector('`+sel+` .readchoice input[type=text]'); i.value = "1.0"; i.dispatchEvent(new Event("input")); return true; })()`, nil)
	e.js(readStateOf+`('`+sel+`')`, &st)
	if st.Stop || !st.Use {
		t.Errorf("use this value: %+v", st)
	}
	e.js(`(document.getElementById("field-mortality.scalar").scrollIntoView({block: "center"}), true)`, nil)
	e.screenshot("read_from_inforce")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the save did not complete")
	}
	e.noErrors("read from the in-force file")
	body, _ := os.ReadFile(p)
	if !strings.Contains(string(body), "  scalar: {from_inforce: mort_adj, default: 1}\n") {
		t.Fatalf("saved file:\n%s", body)
	}
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	for cell, want := range map[string]float64{"0.9": 0.9, "": 1} {
		if x, err := b.MortalityScalar.For(assumptions.Policy{Attrs: map[string]string{"mort_adj": cell}}); err != nil || x != want {
			t.Errorf("%q: scalar %v (%v), want %v", cell, x, err, want)
		}
	}
	e.open("/liabilities/products")
	e.open("/product/attributes/mortality")
	e.wait(`document.querySelector('` + sel + ` [data-varied]') && document.querySelector('` + sel + ` [data-varied]').dataset.view === "inforce"`)
	e.js(readStateOf+`('`+sel+`')`, &st)
	if !st.Use {
		t.Errorf("reopened: %+v", st)
	}
	e.noErrors("reopened")
}

// A column not used yet: picked in the From the in-force file view, the
// column is declared in a dialog without leaving the page and is the one
// read; in the Varies by list, one of the other columns in the file,
// picked, is declared with no dialog and becomes the table's condition.
// The layout has both attributes.
func TestReadFromNewColumn(t *testing.T) {
	e, _ := newAttributesEnv(t, "1.0")
	csv := filepath.Join(e.td, "inforce_attributes.csv")
	raw, _ := os.ReadFile(csv)
	var rows []string
	for i, l := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if i == 0 {
			rows = append(rows, l+",Extra,Region")
		} else {
			rows = append(rows, l+",1."+fmt.Sprint(i)+","+[]string{"north", "south"}[i%2])
		}
	}
	os.WriteFile(csv, []byte(strings.Join(rows, "\n")+"\n"), 0o644)
	e.open("/product/attributes/mortality")
	const sel = `[id="field-mortality.scalar"]`
	var hash string
	e.js(`location.hash`, &hash)
	// A column the format does not read yet, picked from the In-force
	// list, is declared and read (UI01_6c), without leaving the page.
	e.openMenu(sel)
	e.clickSel(`.kmenu button[data-value="inforce:Extra"]`)
	e.wait(`document.querySelector('` + sel + ` [data-varied]').dataset.view === "inforce"`)
	var st readState
	e.js(readStateOf+`('`+sel+`')`, &st)
	if st.Facts != "In the file: 1.1 – 1.8 × table" || !strings.HasPrefix(st.Blanks, "No blank cells in this file") {
		t.Errorf("the declared column: %+v", st)
	}
	var now string
	e.js(`location.hash`, &now)
	if now != hash {
		t.Errorf("the page moved: %s, was %s", now, hash)
	}
	// Varies by: maintenance expense's list declares Region and varies by
	// it. A varied input (UI01_4d): its source menu's Varies by…, then
	// More than one field…, the rules editor.
	const lapse = `#field-expenses\\.per_policy_annual`
	e.toSection("expenses")
	e.js(`location.hash`, &hash)
	e.wait(`!!document.querySelector('` + lapse + ` [data-varied] .num .src')`)
	e.clickSel(lapse + " [data-varied] .num .src")
	e.clickSel(".kmenu button[data-value='more:Varies by…']")
	e.clickSel(".kmenu[data-menu=varies-by] button[data-value=more]")
	e.wait(`!!document.querySelector('` + lapse + ` .vary-by')`)
	var offered []string
	e.js(`(async () => { const box = document.querySelector('`+lapse+`'); box.querySelector(".vary-by button.varyby").click(); await new Promise(r => setTimeout(r, 100));
		return [...box.querySelectorAll(".othercols input[data-col]")].map(i => i.dataset.col); })()`, &offered)
	if strings.Join(offered, ",") != "Region" {
		t.Errorf("columns offered: %v", offered)
	}
	e.js(`(document.querySelector('`+lapse+` .othercols input[data-col="Region"]').click(), true)`, nil)
	e.wait(`!document.querySelector("dialog") && !!document.querySelector('` + lapse + ` .vary-by .chip[data-dim="region"]')`)
	// The rules table's condition: Region, its values the file's.
	var cond struct {
		Head    []string
		Options []string
	}
	e.js(`(() => { const t = document.querySelector('`+lapse+` table.rules'); return { Head: [...t.querySelectorAll("th")].map(x => x.textContent),
		Options: [...t.querySelectorAll("select[aria-label=region] option")].map(o => o.value) }; })()`, &cond)
	if len(cond.Head) < 2 || cond.Head[0] != "Region" || strings.Join(cond.Options, ",") != ",north,south" {
		t.Errorf("by region: %+v", cond)
	}
	e.js(`location.hash`, &now)
	if now != hash {
		t.Errorf("the page moved: %s, was %s", now, hash)
	}
	layout, _ := os.ReadFile(filepath.Join(e.td, "inforce_attributes_layout.yaml"))
	for _, want := range []string{`\n  extra: +\{column: Extra(, kind: number)?\}`, `\n  region: +\{column: Region\}`} {
		if !regexp.MustCompile(want).Match(layout) {
			t.Errorf("layout lacks %q:\n%s", want, layout)
		}
	}
	e.noErrors("a column not used yet")
}

// A value read with codes (an attribute's codes mapped to values) is shown
// as the file writes it and saved unchanged when another key is edited.
func TestReadCodesUnchanged(t *testing.T) {
	const codes = `{from_inforce: mort_adj, codes: {"0.9": 0.9}, default: 1.0}`
	e, p := newAttributesEnv(t, codes)
	e.open("/product/attributes/mortality")
	const sel = `#field-mortality\\.scalar`
	e.wait(`!!document.querySelector('` + sel + ` code')`)
	var text string
	e.js(`document.querySelector('`+sel+`').textContent`, &text)
	if !strings.Contains(text, "Read from the in-force file; edit it in the file") || !strings.Contains(text, "codes:") {
		t.Errorf("codes: %q", text)
	}
	var read bool
	e.js(`!!document.querySelector('`+sel+` [data-read-summary], `+sel+` [data-view="read"]')`, &read)
	if read {
		t.Error("a value with codes is offered the From the in-force file view")
	}
	e.toSection("modeling")
	e.js(`(() => { const i = document.querySelector('#field-basis_name input'); i.value = "renamed"; i.dispatchEvent(new Event("input")); return true; })()`, nil)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the save did not complete")
	}
	body, _ := os.ReadFile(p)
	if !strings.Contains(string(body), "  scalar: "+codes+"\n") || !strings.Contains(string(body), "renamed") {
		t.Fatalf("saved file:\n%s", body)
	}
	if _, err := assumptions.LoadBasis(p); err != nil {
		t.Fatal(err)
	}
	e.noErrors("codes")
}

// toRulesEditor turns a varied input on a kit page (sel, its field) into
// the rules editor: at one value its source menu's Varies by… › More than
// one field…; varied by one field, the values shown, then show as table.
func (e *env) toRulesEditor(sel string) {
	e.t.Helper()
	box := `document.querySelector('` + sel + ` [data-varied]')`
	e.wait(`!!` + box)
	var view string
	e.js(box+`.dataset.view`, &view)
	switch view {
	case "one", "default":
		e.js(`(`+box+`.querySelector(".num .src").click(), true)`, nil)
		e.wait(`!!document.querySelector('.kmenu button[data-value="more:Varies by…"]')`)
		e.js(`(document.querySelector('.kmenu button[data-value="more:Varies by…"]').click(), true)`, nil)
		e.wait(`!!document.querySelector('.kmenu button[data-value="more"]')`)
		e.js(`(document.querySelector('.kmenu button[data-value="more"]').click(), true)`, nil)
	case "collapsed":
		e.js(`(`+box+`.querySelector("[data-varied-toggle]").click(), true)`, nil)
		e.wait(`!!` + box + `.querySelector("[data-varied-table]")`)
		fallthrough
	case "expanded":
		e.js(`(`+box+`.querySelector("[data-varied-table]").click(), true)`, nil)
	}
	e.wait(box + `.dataset.view === "rules"`)
}

// varyByKit varies a varied input at one value (sel, its field) by dim
// through its source menu's Varies by…: a row per value of dim.
func (e *env) varyByKit(sel, dim string) { e.t.Helper(); e.varyByKitTo(sel, dim, "expanded") }

// varyByKitTo is varyByKit landing on the varied input's view ("rules":
// the rules editor's table, for a number or a field the file lists no
// values of).
func (e *env) varyByKitTo(sel, dim, view string) {
	e.t.Helper()
	box := `document.querySelector('` + sel + ` [data-varied]')`
	e.wait(`!!` + box + ` && ` + box + `.dataset.view === "one"`)
	e.js(`(`+box+`.querySelector(".num .src").click(), true)`, nil)
	e.wait(`!!document.querySelector('.kmenu button[data-value="more:Varies by…"]')`)
	e.js(`(document.querySelector('.kmenu button[data-value="more:Varies by…"]').click(), true)`, nil)
	e.wait(`!!document.querySelector('.kmenu button[data-value="dim:` + dim + `"]')`)
	e.js(`(document.querySelector('.kmenu button[data-value="dim:`+dim+`"]').click(), true)`, nil)
	e.wait(box + `.dataset.view === "` + view + `"`)
}
