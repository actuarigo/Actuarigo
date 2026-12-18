//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chromedp/chromedp/kb"
)

// harness mounts one of the shared inputs (SPEC_V0a) on the page, from
// the modules the pages import, in a box of its own (#harness); its
// output, what onChange last got, is window.out (JSON). body is the
// function's body: it gets ui and widgets (the modules) and box, and
// returns the element to mount.
const harness = `(async (body) => {
  const ui = await import("./ui.js"), widgets = await import("./widgets.js");
  document.getElementById("harness")?.remove();
  const box = ui.h("div", { id: "harness" });
  document.getElementById("main").prepend(box);
  window.out = null;
  box.append(new Function("ui", "widgets", "box", body)(ui, widgets, box));
  return true; })`

func (e *env) mount(body string) {
	e.t.Helper()
	e.js(harness+`(`+jsonString(body)+`)`, nil)
}

// jsonString is s as a JavaScript string literal, line breaks and all.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// out is what the harness's onChange last got, as JSON.
func (e *env) out() string {
	e.t.Helper()
	var s string
	e.js(`JSON.stringify(window.out)`, &s)
	return s
}

// rangeRows are the range editor's rows in #harness, each "years|values".
func (e *env) rangeRows() []string {
	e.t.Helper()
	var rows []string
	e.js(`[...document.querySelectorAll("#harness .rangetable .rrow:not(.rhead)")].map(r => {
		const y = r.querySelector(".ryears"); const yt = y ? [...y.childNodes].map(n => n.value ?? n.textContent).join("") : "";
		return (r.classList.contains("rfold") ? "fold:" + r.textContent : yt + "|" + [...r.querySelectorAll(".rval")].map(td => { const i = td.querySelector("input"); return i ? i.value : td.textContent; }).join("/")); })`, &rows)
	return rows
}

// The range editor: + Add a range, Split, ✕, a pasted 20-year column
// collapsing into ranges and writing the same list as typing each year,
// a grading schedule folded, several columns with a computed one, and 0
// after the last for an ending list.
func TestRangeEditor(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.wait(`!!document.getElementById("main")`)
	e.mount(`return ui.field({ key: "x", name: "Lapse", kind: "vector", vec_label: "policy year", rate: true }, [], (v) => { window.out = v; });`)
	var text string
	e.js(`document.getElementById("harness").textContent`, &text)
	if !strings.Contains(text, "None") {
		t.Errorf("an empty list does not say None: %q", text)
	}
	click := func(sel string) {
		t.Helper()
		var ok bool
		e.js(`(() => { const b = document.querySelector(`+jsString("#harness "+sel)+`); if (!b) return false; b.click(); return true; })()`, &ok)
		if !ok {
			t.Fatalf("no %s", sel)
		}
	}
	set := func(sel, v string) {
		t.Helper()
		e.typeIn("#harness "+sel, v)
	}
	click("[data-add-range]")
	if got := e.out(); got != "[0]" {
		t.Errorf("+ Add a range on an empty list writes %s, want [0]", got)
	}
	set(`input[aria-label="Lapse, policy years 1 on"]`, "0.05")
	if got := e.out(); got != "[0.05]" {
		t.Errorf("typed 0.05: %s", got)
	}
	var echo string
	e.js(`document.querySelector("#harness .rval .pct-echo").textContent`, &echo)
	if echo != "= 5%" {
		t.Errorf("the rate's echo %q, want = 5%%", echo)
	}
	// Split the open range: year 1, then 2 on; the new range's own value.
	click(`[data-split="1"]`)
	if rows := e.rangeRows(); len(rows) != 2 || rows[0] != "1 to 1|0.05" || rows[1] != "2 on|0.05" {
		t.Errorf("after Split: %q", rows)
	}
	set(`input[aria-label="Lapse, policy years 2 on"]`, "0.03")
	set(`input[aria-label="Lapse, policy years from 1: to"]`, "4")
	if got := e.out(); got != "[0.05,0.05,0.05,0.05,0.03]" {
		t.Errorf("years 1 to 4 at 0.05, then 0.03: %s", got)
	}
	click("[data-add-range]")
	set(`input[aria-label="Lapse, policy years 6 on"]`, "0.02")
	if got := e.out(); got != "[0.05,0.05,0.05,0.05,0.03,0.02]" {
		t.Errorf("+ Add a range: %s", got)
	}
	// ✕ merges year 5 into the range above.
	click(`[data-merge="5"]`)
	if rows := e.rangeRows(); len(rows) != 2 || rows[0] != "1 to 5|0.05" || rows[1] != "6 on|0.02" {
		t.Errorf("after ✕: %q", rows)
	}
	if got := e.out(); got != "[0.05,0.05,0.05,0.05,0.05,0.02]" {
		t.Errorf("after ✕: %s", got)
	}

	// A 20-year column pasted from a spreadsheet: equal years collapse.
	col := []string{"0.1", "0.1", "0.1", "0.08", "0.08", "0.06", "0.06", "0.06", "0.06", "0.05"}
	for len(col) < 20 {
		col = append(col, "0.04")
	}
	click("[data-paste]")
	e.js(`(() => { const i = document.querySelector('#harness input[aria-label="Lapse as a list"]');
		const d = new DataTransfer(); d.setData("text", `+jsonString(strings.Join(col, "\n"))+`);
		i.value = ""; i.focus(); i.dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true }));
		i.dispatchEvent(new Event("change")); return true; })()`, nil)
	pasted := e.out()
	if rows := e.rangeRows(); len(rows) != 5 || rows[0] != "1 to 3|0.1" || rows[3] != "10 to 10|0.05" || rows[4] != "11 on|0.04" {
		t.Errorf("the pasted column's ranges: %q", rows)
	}
	if pasted != "[0.1,0.1,0.1,0.08,0.08,0.06,0.06,0.06,0.06,0.05,0.04]" {
		t.Errorf("the pasted column writes %s", pasted)
	}
	// Typed year by year (Show every year), the same list.
	e.mount(`return ui.field({ key: "x", name: "Lapse", kind: "vector", vec_label: "policy year" }, [], (v) => { window.out = v; });`)
	click("[data-add-range]")
	click("[data-every-year]")
	for i, v := range col {
		if i > 0 {
			click("[data-add-range]")
		}
		e.js(`(() => { const r = [...document.querySelectorAll("#harness .rangetable .rrow:not(.rhead)")].pop(); const i = r.querySelector("input.rv"); i.value = `+jsString(v)+`; i.dispatchEvent(new Event("input")); return true; })()`, nil)
	}
	if typed := e.out(); typed != pasted {
		t.Errorf("typed year by year %s, pasted %s", typed, pasted)
	}
	if rows := e.rangeRows(); len(rows) != 20 {
		t.Errorf("Show every year: %d rows, want 20", len(rows))
	}

	// A surrender charge grading down every year, 0 after the last: the
	// middle years on one line, shown on asking.
	e.mount(`return ui.field({ key: "x", name: "Surrender charge", kind: "vector", vec_label: "policy year", ending: true }, [0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01], (v) => { window.out = v; });`)
	rows := e.rangeRows()
	if len(rows) != 5 || rows[2] != "fold:Policy years 3 to 6: 0.05, 0.04, 0.03, 0.02 — show" || rows[3] != "7 to 7|0.01" || rows[4] != "8 on|0" {
		t.Errorf("a grading schedule: %q", rows)
	}
	e.screenshot("range_editor_folded")
	click("[data-unfold]")
	if rows := e.rangeRows(); len(rows) != 8 {
		t.Errorf("shown: %q", rows)
	}

	// Two value columns and a computed one: ranges break where either
	// changes.
	e.mount(`return ui.rangeEditor({ name: "Charges", cell: "policy year", columns: [{ name: "Current", label: "Current", rate: true }, { name: "Guaranteed", label: "Guaranteed maximum", rate: true }],
		computed: [{ label: "Charged", value: (v) => Math.min(v[0], v[1]) }], values: [[0.01, 0.01, 0.02], [0.03, 0.02, 0.02]], onChange: (v) => { window.out = v; } });`)
	if rows := e.rangeRows(); len(rows) != 3 || rows[0] != "1 to 1|0.01/0.03" || rows[2] != "3 on|0.02/0.02" {
		t.Errorf("two columns: %q", rows)
	}
	var charged []string
	e.js(`[...document.querySelectorAll("#harness .rcomp")].map(td => td.textContent)`, &charged)
	if strings.Join(charged, ",") != "0.01,0.01,0.02" {
		t.Errorf("computed column: %q", charged)
	}
	set(`input[aria-label="Current, policy year 1"]`, "0.05")
	e.js(`[...document.querySelectorAll("#harness .rcomp")].map(td => td.textContent)`, &charged)
	if got := e.out(); got != "[[0.05,0.01,0.02],[0.03,0.02,0.02]]" || charged[0] != "0.03" {
		t.Errorf("after an edit: %s, charged %q", got, charged)
	}
	click("[data-paste]")
	e.js(`(() => { const a = document.querySelector('#harness textarea[aria-label="Charges as columns"]'); a.value = "0.01\t0.02\n0.01\t0.02\n0.01\t0.03"; a.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.screenshot("range_editor_columns")
	if rows := e.rangeRows(); len(rows) != 2 || rows[0] != "1 to 2|0.01/0.02" {
		t.Errorf("pasted columns: %q", rows)
	}
	e.noErrors("range editor")
}

// A schedule's rules (its Varies by… past a list per plan): each rule's
// list is a Table opening its table page by the rule's place (TB3:
// lapse.rates_by_policy_year[0]), no grid; a list entered there saves as
// that rule's list.
func TestRangeEditorInVariesBy(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/lapse")
	const fld = `[id="field-lapse.rates_by_policy_year"]`
	e.openMenu(fld)
	e.clickSel(".kmenu button[data-value='more:Varies by…']")
	e.wait(`!!document.querySelector('` + fld + ` table.rules [data-table-key] .num[data-source=table]')`)
	var keys []string
	e.js(`[...document.querySelectorAll('`+fld+` table.rules [data-table-key]')].map(x => x.dataset.tableKey)`, &keys)
	if len(keys) < 2 || keys[0] != "lapse.rates_by_policy_year[0]" || e.has(fld+" .ksheet, "+fld+" table.rules [data-ranges]") {
		t.Fatalf("the rules' lists %q, want a Table each by its place (and no grid)", keys)
	}
	e.js(`(document.querySelector('`+fld+`').scrollIntoView({block: "center"}), true)`, nil)
	e.screenshot("range_editor_in_rule")
	e.pasteList(fld+` table.rules [data-table-key="lapse.rates_by_policy_year[0]"]`, "0.09, 0.09, 0.07, 0.07, 0.07, 0.05")
	text, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	if !regexp.MustCompile(`\{plan: SPDA5, value: \[0\.09, 0\.09, 0\.07, 0\.07, 0\.07, 0\.05\]\}`).Match(text) {
		t.Errorf("the rule's list is not saved:\n%s", text)
	}
	e.noErrors("a rule's list on its table page")
}

// The decimal rate box: 0.1 saves 0.1 and shows "= 10%"; 1.5 in a share
// box shows the hint, and the hint's fix types 0.015. On an endowment's
// survival benefit (a share of the face; the commissions' boxes, its page
// before UI01_4d, are source fields now).
func TestDecimalRateBox(t *testing.T) {
	e := newEnv(t)
	e.open("/product/endowment/features")
	e.wait(`!!document.getElementById("feature-survival_benefits")`)
	var on bool
	if e.js(`!!document.querySelector("#feature-survival_benefits.on")`, &on); !on {
		e.clickSel("#feature-survival_benefits .switch")
	}
	e.wait(`!!document.querySelector("[data-sb-add]")`)
	e.clickSel("[data-sb-add]")
	const fld = `[data-sb-row="0"] .sb-share`
	e.wait(`!!document.querySelector('` + fld + ` input[data-rate]')`)
	file := filepath.Join(e.td, "liability_assumptions_endowment.yaml")
	e.typeIn(fld+` input[data-rate]`, "0.1")
	var st struct {
		Echo string `json:"echo"`
		Hint bool   `json:"hint"`
	}
	read := `(() => { const f = document.querySelector('` + fld + `'); return { echo: f.querySelector(".pct-echo").textContent, hint: !f.querySelector(".rate-hint").classList.contains("hidden") }; })()`
	e.js(read, &st)
	if st.Echo != "= 10%" || st.Hint {
		t.Errorf("0.1: %+v", st)
	}
	var saved bool
	if e.js(saveClick, &saved); !saved {
		t.Fatal("0.1 not saved")
	}
	if text, _ := os.ReadFile(file); !regexp.MustCompile(`pct_of_face: 0\.10*\b`).Match(text) {
		t.Errorf("0.1 saved as:\n%s", text)
	}
	e.typeIn(fld+` input[data-rate]`, "1.5")
	var hint string
	e.js(read, &st)
	e.js(`document.querySelector('`+fld+` .rate-hint').textContent`, &hint)
	if st.Echo != "= 150%" || !st.Hint || !strings.HasPrefix(hint, "1.5 is 150%: did you mean 0.015?") {
		t.Errorf("1.5: %+v %q", st, hint)
	}
	e.js(`(document.querySelector('`+fld+`').scrollIntoView({block: "center"}), true)`, nil)
	e.screenshot("rate_box_hint")
	e.js(`(document.querySelector('`+fld+` [data-rate-fix]').click(), true)`, nil)
	var v string
	e.js(`document.querySelector('`+fld+` input[data-rate]').value`, &v)
	e.js(read, &st)
	if v != "0.015" || st.Echo != "= 1.5%" || st.Hint {
		t.Errorf("the fix: %q %+v", v, st)
	}
	if e.js(saveClick, &saved); !saved {
		t.Fatal("0.015 not saved")
	}
	if text, _ := os.ReadFile(file); !regexp.MustCompile(`pct_of_face: 0\.0150*\b`).Match(text) {
		t.Errorf("the fix saved as:\n%s", text)
	}
	// On a kit page (Crediting rates, UI01_3a; Expenses, UI01_4d) each rate
	// is a source field whose unit tab says rate / year; a multiple is not.
	e.open("/product/fda/crediting")
	e.wait(`!!document.querySelector("[data-crediting] .num .unit")`)
	var kitRates, times int
	e.js(`[...document.querySelectorAll("[data-crediting] .num .unit")].filter(u => u.textContent === "rate / year").length`, &kitRates)
	e.toSection("lapse")
	e.js(`document.querySelectorAll("[id='field-lapse.scalar'] input[data-rate]").length`, &times)
	if kitRates < 2 || times != 0 {
		t.Errorf("rate boxes on the FDA page: %d rates, %d multiples", kitRates, times)
	}
	e.noErrors("decimal rate box")
}

// The pick-one control: a radio group, the arrow keys moving between its
// options; the value picked saves.
func TestPickOneControl(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda?s=field-account_value.contract.free_withdrawal_on_full_surrender")
	const fld = `[id="field-account_value.contract.free_withdrawal_on_full_surrender"]`
	e.wait(`!!document.querySelector('` + fld + ` .seg[role=radiogroup]')`)
	checked := `document.querySelector('` + fld + ` .seg input:checked + label').textContent`
	var was string
	e.js(checked, &was)
	e.js(`(document.querySelector('`+fld+` .seg input:checked').focus(), true)`, nil)
	k := kb.ArrowRight
	want := "No, withdrawals only" // the page's name for No (SPEC_V7)
	if was == want {
		k, want = kb.ArrowLeft, "Yes"
	}
	e.key(k)
	e.settleKeys()
	var now string
	e.js(checked, &now)
	if now != want {
		t.Fatalf("the arrow key moves %s to %s, want %s", was, now, want)
	}
	var saved bool
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	text, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	if !regexp.MustCompile(`free_withdrawal_on_full_surrender: "?` + map[string]string{"Yes": "true", "No, withdrawals only": "false"}[want] + `"?\n`).Match(text) {
		t.Errorf("saved:\n%s", text)
	}
	// One style for every pick-one control: no page draws the old ones.
	var old int
	e.js(`document.querySelectorAll(".toggle, .seg2, .segb").length`, &old)
	if old != 0 {
		t.Errorf("%d old toggles on the page", old)
	}
	// A description under the control, while its option is chosen.
	e.mount(`return widgets.segmented("Basis", [["a", "Alpha", "The first."], ["b", "Beta", "The second."]], "a", (v) => { window.out = v; });`)
	var desc string
	e.js(`document.querySelector("#harness [data-seg-desc]").textContent`, &desc)
	if desc != "The first." {
		t.Errorf("description %q", desc)
	}
	e.js(`(document.querySelector('#harness input[value="b"]').click(), true)`, nil)
	e.js(`document.querySelector("#harness [data-seg-desc]").textContent`, &desc)
	if desc != "The second." || e.out() != `"b"` {
		t.Errorf("picked b: %q, %s", desc, e.out())
	}
	e.noErrors("pick-one control")
}

// The formula block: in words, its inputs named as on the page, and the
// worked example computed again as an input changes.
func TestFormulaBlock(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.wait(`!!document.getElementById("main")`)
	e.mount(`const rate = ui.rateBox("Base lapse rate", 0.05, () => {});
		const f = widgets.formulaBlock({ name: "lapse",
			lines: [["Lapse rate = ", { input: "Base lapse rate" }, " × the dynamic factor"]],
			constraints: ["kept between the dynamic minimum and the dynamic maximum"],
			example: () => ["With an account value of 100,000: ", { input: "Base lapse rate" }, " " + widgets.roundShown(Number(rate.input.value) * 100000) + " a year"],
			watch: rate });
		return ui.h("div", {}, rate, f);`)
	var st struct {
		Names   []string `json:"names"`
		Example string   `json:"example"`
		Lines   int      `json:"lines"`
	}
	read := `(() => { const f = document.querySelector("#harness .formula"); return { names: [...f.querySelectorAll(".feq .fname")].map(n => n.textContent),
		example: f.querySelector("[data-formula-example]").textContent, lines: f.querySelectorAll(".feq, .fcons").length }; })()`
	e.js(read, &st)
	if len(st.Names) != 1 || st.Names[0] != "Base lapse rate" || st.Lines != 2 || st.Example != "For example: With an account value of 100,000: Base lapse rate 5,000 a year" {
		t.Errorf("the formula: %+v", st)
	}
	e.typeIn(`#harness input[aria-label="Base lapse rate"]`, "0.075")
	e.js(read, &st)
	if !strings.HasSuffix(st.Example, "7,500 a year") {
		t.Errorf("the example after 0.075: %q", st.Example)
	}
	e.noErrors("formula block")
}

// The strategy page and the reinsurance drawer take decimals: 0.4 is a
// 40% share, shown so beside the box.
func TestDecimalsOnStrategyAndReinsurance(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.pickPreset("coins_qs")
	e.wait(`!!document.querySelector("dialog.presets [data-input='share'] input")`)
	e.typeIn(`dialog.presets [data-input='share'] input`, "0.4")
	var echo string
	e.js(`document.querySelector("dialog.presets [data-input='share'] .pct-echo").textContent`, &echo)
	if echo != "= 40%" {
		t.Errorf("the treaty's share 0.4 shows %q", echo)
	}
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("not added: %s", msg)
	}
	text, _ := os.ReadFile(filepath.Join(e.td, "reinsurance_term.yaml"))
	if !strings.Contains(string(text), "0.4") {
		t.Errorf("the treaty saved:\n%s", text)
	}
	e.noErrors("decimals in reinsurance")
}
