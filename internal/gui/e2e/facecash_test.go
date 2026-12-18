//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// segIn picks a pick-one control's option by its label: the control named
// group (its aria-label) inside the element within finds.
func (e *env) segIn(within, group, label string) {
	e.t.Helper()
	if !e.act(`(() => { const w = document.querySelector(` + jsString(within) + `); const g = w && w.querySelector("[role=radiogroup][aria-label="+JSON.stringify(` + jsString(group) + `)+"]");
		const l = g && [...g.querySelectorAll("label")].find((x) => x.textContent === ` + jsString(label) + `); if (!l) return false; l.click(); return true; })()`) {
		e.t.Fatalf("no %q in %s in %s", label, group, within)
	}
}

// segChosen is the label of the option chosen in a pick-one control named
// group inside within ("" for none).
func (e *env) segChosen(within, group string) string {
	e.t.Helper()
	var s string
	e.js(`(() => { const w = document.querySelector(`+jsString(within)+`); const g = w && w.querySelector("[role=radiogroup][aria-label="+JSON.stringify(`+jsString(group)+`)+"]");
		const r = g && g.querySelector("input:checked"); return r ? g.querySelector("label[for='" + r.id + "']").textContent : ""; })()`, &s)
	return s
}

// readBackFor waits for a block's read-back to hold words and returns them.
func (e *env) readBackFor(key string) string {
	e.t.Helper()
	sel := `[data-readback-for="` + key + `"]`
	e.wait(`!!document.querySelector('` + sel + `') && !document.querySelector('` + sel + `').classList.contains("pending")`)
	var s string
	e.js(`document.querySelector('`+sel+`').textContent`, &s)
	return s
}

// Face amount over time: each design writes its shape (Level [1]; growth
// face_growth with only the keys set; a schedule by policy year, here
// pasted from 20 values, collapsing into ranges); nothing written shows as
// growth with the engine's defaults and writes nothing.
func TestFaceAmountDesigns(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.wait(`!!document.getElementById("main")`)
	e.mount(`return ui.field({ key: "death_benefit", name: "Face amount over time", kind: "v_death_benefit" }, undefined, (v) => { window.out = v; }, {});`)
	const h = "#harness"
	if got := e.segChosen(h, "Face amount over time: design"); got != "Grows at each policy's rate" {
		t.Errorf("nothing written shows %q, want growth", got)
	}
	if got := e.segChosen(h, "How it grows") + "/" + e.segChosen(h, "Applied"); got != "Compound/Monthly" {
		t.Errorf("the engine's defaults shown: %s", got)
	}
	if got := e.out(); got != "null" {
		t.Errorf("drawing writes %s", got)
	}
	var note string
	e.js(`document.querySelector("#harness [data-face-column]").textContent`, &note)
	if !strings.Contains(note, "face_growth") {
		t.Errorf("the in-force note: %q", note)
	}
	e.segIn(h, "Face amount over time: design", "Level")
	if got := e.out(); got != `{"face_by_policy_year":[1]}` {
		t.Errorf("Level writes %s", got)
	}
	e.segIn(h, "Face amount over time: design", "Grows at each policy's rate")
	if got := e.out(); got != `{"face_growth":{}}` {
		t.Errorf("growth, nothing set, writes %s", got)
	}
	e.segIn(h, "How it grows", "Simple")
	e.typeIn(`#harness [data-part="max_multiple"] input`, "1.5")
	if got := e.out(); got != `{"face_growth":{"basis":"simple","max_multiple":1.5}}` {
		t.Errorf("growth with two keys set writes %s", got)
	}
	e.typeIn(`#harness [data-part="max_multiple"] input`, "")
	e.segIn(h, "Applied", "At each anniversary")
	e.typeIn(`#harness [data-part="to_policy_year"] input`, "10")
	if got := e.out(); got != `{"face_growth":{"basis":"simple","step":"annual","to_policy_year":10}}` {
		t.Errorf("growth: %s", got)
	}
	e.js(`(document.getElementById("harness").scrollIntoView(), true)`, nil)
	e.screenshot("face_growth")

	e.segIn(h, "Face amount over time: design", "Set by policy year")
	if got := e.out(); got != `{"face_by_policy_year":[1]}` {
		t.Errorf("a new schedule writes %s", got)
	}
	col := []string{"1", "1", "1", "1", "1", "0.95", "0.9", "0.85", "0.8", "0.75"}
	for len(col) < 20 {
		col = append(col, "0.5")
	}
	e.js(`(() => { document.querySelector("#harness [data-paste]").click(); const i = document.querySelector('#harness input[aria-label="Multiple of the face at issue as a list"]');
		const d = new DataTransfer(); d.setData("text", `+jsonString(strings.Join(col, "\n"))+`);
		i.value = ""; i.focus(); i.dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true }));
		i.dispatchEvent(new Event("change")); return true; })()`, nil)
	if got := e.out(); got != `{"face_by_policy_year":[1,1,1,1,1,0.95,0.9,0.85,0.8,0.75,0.5]}` {
		t.Errorf("the pasted schedule writes %s", got)
	}
	if rows := e.rangeRows(); len(rows) != 7 || rows[0] != "1 to 5|1" || rows[6] != "11 on|0.5" {
		t.Errorf("the pasted schedule's ranges: %q", rows)
	}
	var head []string
	e.js(`[...document.querySelectorAll("#harness .rhead .rc")].map(c => c.textContent)`, &head)
	if len(head) < 2 || head[1] != "Multiple of the face at issue" {
		t.Errorf("the schedule's columns: %q", head)
	}
	e.screenshot("face_schedule")
	// A file's [1] is Level; any other schedule is Set by policy year.
	e.mount(`return ui.field({ key: "death_benefit", name: "Face amount over time", kind: "v_death_benefit" }, { face_by_policy_year: [1] }, (v) => { window.out = v; }, {});`)
	if got := e.segChosen(h, "Face amount over time: design"); got != "Level" {
		t.Errorf("[1] shows %q", got)
	}
	e.noErrors("face amount designs")
}

// Face amount over time on the term page, varying by plan: each rule its
// own design, the read-back rule by rule, a rule's change saved with the
// other kept.
func TestFaceAmountVariesBy(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, append(raw, []byte("\ndeath_benefit:\n  - {plan: T10, value: {face_by_policy_year: [1, 0.9, 0.8]}}\n  - {value: {face_growth: {basis: simple}}}\n")...), 0o644)
	e.open("/product/term?s=field-death_benefit")
	const fld = `[id="field-death_benefit"]`
	e.wait(`document.querySelectorAll('` + fld + ` [data-face]').length === 2`)
	var name string
	e.js(`document.querySelector("#feature-death_benefit_options .fhead .name").textContent`, &name)
	if name != "Face amount changes over time" {
		t.Errorf("the block is named %q", name)
	}
	rb := e.readBackFor("death_benefit")
	if rb != "For plan T10: face is set by policy year as a multiple of the face at issue: 1 in policy year 1, 0.9 in year 2, then 0.8. Every other policy: face grows at each policy's own rate, simple, monthly." {
		t.Errorf("the read-back: %q", rb)
	}
	var designs []string
	e.js(`[...document.querySelectorAll('`+fld+` [data-face]')].map(w => { const g = w.querySelector("[role=radiogroup]"); const r = g.querySelector("input:checked"); return g.querySelector("label[for='" + r.id + "']").textContent; })`, &designs)
	if strings.Join(designs, "|") != "Set by policy year|Grows at each policy's rate" {
		t.Errorf("the rules' designs: %q", designs)
	}
	var note string
	e.js(`document.querySelectorAll('`+fld+` [data-face]')[1].querySelector("[data-face-column]").textContent`, &note)
	if !strings.HasPrefix(note, "Column face_growth, ") || !strings.HasSuffix(note, "policies") {
		t.Errorf("the in-force column's note: %q", note)
	}
	e.js(`(() => { const w = document.querySelectorAll('`+fld+` [data-face]')[1]; [...w.querySelectorAll(".seg label")].find(l => l.textContent === "Level").click(); return true; })()`, nil)
	e.wait(`/Every other policy: face is level/.test(document.querySelector('[data-readback-for="death_benefit"]').textContent)`)
	e.js(`(document.querySelector('`+fld+`').scrollIntoView({block: "center"}), true)`, nil)
	e.screenshot("face_varies_by")
	var saved bool
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	text, _ := os.ReadFile(file)
	if !strings.Contains(string(text), "  - {plan: T10, value: {face_by_policy_year: [1, 0.9, 0.8]}}\n  - {value: {face_by_policy_year: [1]}}\n") {
		t.Errorf("saved:\n%s", text)
	}
	e.noErrors("face amount varies by")
}

// Cash value paid on lapse: each design writes its shape; a greater of two
// parts round-trips; a part that is itself a greater or lesser of is
// listed under "Also set in the file" and kept.
func TestCashValueDesigns(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.wait(`!!document.getElementById("main")`)
	const h = "#harness"
	const design = "Cash value paid on lapse: design"
	e.mount(`return ui.field({ key: "cash_values", name: "Cash value paid on lapse", kind: "v_cash_value" }, undefined, (v) => { window.out = v; }, {});`)
	if got := e.segChosen(h, design); got != "Nonforfeiture minimum" || e.out() != "null" {
		t.Errorf("nothing written shows %q and writes %s", got, e.out())
	}
	e.segIn(h, design, "None")
	if got := e.out(); got != `{"pct_of_face":{"by_policy_year":[0]}}` {
		t.Errorf("None writes %s", got)
	}
	e.segIn(h, design, "Nonforfeiture minimum")
	if got := e.out(); got != `{"nonforfeiture_minimum":{}}` {
		t.Errorf("the minimum writes %s", got)
	}
	e.segIn(h, design, "Share of face by policy year")
	e.typeIn(`#harness input[aria-label="Share of face, policy years 1 on"]`, "0.05")
	e.segIn(h, "Within a policy year", "Grows monthly to the year-end value")
	if got := e.out(); got != `{"pct_of_face":{"by_policy_year":[0.05],"interpolate":true}}` {
		t.Errorf("a share of face writes %s", got)
	}
	var foot string
	e.js(`document.querySelector("#harness .cvpct .vfoot").textContent`, &foot)
	if foot != "Values are year-end values; the last repeats." {
		t.Errorf("under the table: %q", foot)
	}

	// A greater of two parts, as a file holds it: drawn, and written back
	// the same.
	two := `{"greatest_of":[{"nonforfeiture_minimum":{}},{"pct_of_face":{"by_policy_year":[0,0.02,0.05,0.08],"interpolate":true}}]}`
	e.mount(`return ui.field({ key: "cash_values", name: "Cash value paid on lapse", kind: "v_cash_value" }, ` + two + `, (v) => { window.out = v; }, {});`)
	var parts int
	e.js(`document.querySelectorAll("#harness .cvpart").length`, &parts)
	if got := e.segChosen(h, design); got != "Greater or lesser of" || parts != 2 || e.segChosen(h, "Pays the") != "Greater" {
		t.Errorf("a greater of: %q, %d parts", got, parts)
	}
	e.segIn(h, "Pays the", "Lesser")
	if got := e.out(); got != strings.Replace(two, "greatest_of", "least_of", 1) {
		t.Errorf("Lesser writes %s", got)
	}
	e.segIn(h, "Pays the", "Greater")
	if got := e.out(); got != two {
		t.Errorf("back to Greater: %s, want %s", got, two)
	}
	e.click(h, "+ Add a part")
	e.js(`document.querySelectorAll("#harness .cvpart").length`, &parts)
	if parts != 3 {
		t.Errorf("+ Add a part: %d parts", parts)
	}
	e.js(`(document.querySelector('#harness [data-cv-remove="2"]').click(), true)`, nil)
	if got := e.out(); got != two {
		t.Errorf("Remove: %s", got)
	}
	e.js(`(document.getElementById("harness").scrollIntoView(), true)`, nil)
	e.screenshot("cash_value_greatest_of")

	// A greater of inside a part: under "Also set in the file", kept.
	nested := `{"least_of":[{"nonforfeiture_minimum":{}},{"greatest_of":[{"nonforfeiture_minimum":{}},{"pct_of_face":{"by_policy_year":[0.5]}}]}]}`
	e.mount(`return ui.field({ key: "cash_values", name: "Cash value paid on lapse", kind: "v_cash_value" }, ` + nested + `, (v) => { window.out = v; }, {});`)
	var also string
	e.js(`(() => { const p = document.querySelector('#harness [data-cv-part="1"][data-cv-nested]'); const a = p && p.querySelector("[data-also]"); return a ? a.dataset.also + ": " + a.textContent : ""; })()`, &also)
	if !strings.HasPrefix(also, "greatest_of: Also set in the file") {
		t.Errorf("the nested part: %q", also)
	}
	e.segIn(h, "Pays the", "Greater")
	e.segIn(h, "Pays the", "Lesser")
	if got := e.out(); got != nested {
		t.Errorf("the nested part is not kept: %s", got)
	}
	e.noErrors("cash value designs")
}

// Cash value paid on lapse on the term page: switched on, the minimum and
// its basis' note (none here: the run stops), the read-back; a greater of
// saved and read back.
func TestCashValueOnProductPage(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	e.open("/product/term?s=feature-cash_values")
	e.wait(`!!document.querySelector("#feature-cash_values .switch input")`)
	e.clickSel("#feature-cash_values .switch input")
	const fld = `[id="field-cash_values"]`
	e.wait(`!!document.querySelector('` + fld + ` [data-cv-basis]') && /No nonforfeiture basis/.test(document.querySelector('` + fld + ` [data-cv-basis]').textContent)`)
	if rb := e.readBackFor("cash_values"); rb != "A lapsing policy is paid the nonforfeiture minimum." {
		t.Errorf("the read-back: %q", rb)
	}
	e.segIn(fld, "Cash value paid on lapse: design", "Greater or lesser of")
	e.typeIn(fld+` [data-part="by_policy_year"] .num input[aria-label="Share of face"]`, "0.02")
	e.segIn(fld, "Within a policy year", "Grows monthly to the year-end value")
	e.wait(`/greater of the nonforfeiture minimum and a share of face growing monthly to 2%/.test(document.querySelector('[data-readback-for="cash_values"]').textContent)`)
	e.js(`(document.querySelector('`+fld+`').scrollIntoView({block: "center"}), true)`, nil)
	e.screenshot("cash_value_product_page")
	var saved bool
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	text, _ := os.ReadFile(file)
	if !strings.Contains(string(text), "cash_values: {greatest_of: [{nonforfeiture_minimum: {}}, {pct_of_face: {by_policy_year: [0.02], interpolate: true}}]}") {
		t.Errorf("saved:\n%s", text)
	}
	// The note's link: Liabilities' Nonforfeiture basis row.
	var link string
	e.js(`document.querySelector('`+fld+` [data-cv-basis] a').textContent`, &link)
	if link != "Liabilities › Cash values on the projection page" {
		t.Errorf("the basis note's link: %q", link)
	}
	e.js(`document.querySelector('`+fld+` [data-cv-basis] a').click()`, nil)
	e.wait(`location.hash === "#/projection?s=field-nonforfeiture" && document.getElementById("page-title").textContent === "Liabilities" && !!document.querySelector("#field-nonforfeiture.landed")`)
	e.noErrors("cash value on the product page")
}
