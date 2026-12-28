//go:build e2e

package e2e

import (
	"maps"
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
		i.value = ""; i.focus(); i.dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true })); return true; })()`, nil)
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
	// The row is below the window until the link's landing scrolls to it: landed on, and in view.
	e.wait(`location.hash === "#/projection?s=field-nonforfeiture" && document.getElementById("page-title").textContent === "Liabilities" && ` + landedOn("field-nonforfeiture") + ` && ((r) => r.top >= 0 && r.bottom <= innerHeight)(document.getElementById("field-nonforfeiture").getBoundingClientRect())`)
	e.noErrors("cash value on the product page")
}

// ACT-429: a face growth number given by rules and a schedule or a share of
// face read from a table are drawn as the file gives them, in words with
// their source; another setting of the block changed saves with them kept;
// and a table picked in the share's menu is written.
func TestFaceCashReads(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	raw, _ := os.ReadFile(file)
	writeTo(t, filepath.Join(e.td, "shares.csv"), "policy_year,rate\n1,0.1\n2,0.2\n")
	write := func(block string) { writeTo(t, file, string(raw)+"\n"+block+"\n") }
	save := func(want string) {
		t.Helper()
		var ok bool
		if e.js(saveClick, &ok); !ok {
			t.Fatal("not saved")
		}
		var text string
		for range 50 {
			if text = e.readFile("liability_assumptions_term.yaml"); strings.Contains(text, want) {
				return
			}
			e.js(`new Promise((r) => setTimeout(() => r(true), 100))`, nil)
		}
		t.Fatalf("saved, want %q in\n%s", want, text)
	}
	const face, cash = `[id="field-death_benefit"]`, `[id="field-cash_values"]`

	write("death_benefit: {face_growth: {basis: simple, to_policy_year: [{sex: female, value: 10}, {value: 12}]}}")
	e.open("/product/term/features/death_benefit")
	if rb := e.readBackFor("death_benefit"); !strings.Contains(rb, "through a policy year set per policy by rules on sex") {
		t.Errorf("rules in words: %q", rb)
	}
	e.wait(`/2 rules|Varies/.test(document.querySelector('` + face + ` [data-part="to_policy_year"]').textContent + [...document.querySelectorAll('` + face + ` [data-part="to_policy_year"] input')].map((x) => x.value).join())`)
	e.screenshot("face_growth_by_rules")
	e.segIn(face, "Applied", "At each anniversary")
	// The rules not changed keep the file's own text; the block holds the same
	// values however it is spelled, and runs as they do.
	const kept = "death_benefit: {face_growth: {basis: simple, step: annual, to_policy_year: [{sex: female, value: 10}, {value: 12}]}}"
	save(kept)
	saved := e.readFile("liability_assumptions_term.yaml")
	if want := string(raw) + "\n" + kept + "\n"; saved != want {
		t.Errorf("more than the block changed in\n%s", saved)
	}
	if held := jsonText(t, savedKey(t, file, "death_benefit")); held != `{"face_growth":{"basis":"simple","step":"annual","to_policy_year":[{"sex":"female","value":10},{"value":12}]}}` {
		t.Errorf("the file holds %s", held)
	}
	run := e.kb8Run("term", "")
	write(`death_benefit: {face_growth: {basis: simple, step: annual, to_policy_year: [{"sex":"female","value":10},{"value":12}]}}`)
	if spelled := e.kb8Run("term", ""); len(run) == 0 || !maps.Equal(run, spelled) {
		t.Error("the saved file does not run as the same values written out")
	}
	writeTo(t, file, saved)
	e.open("/home")
	e.open("/product/term/features/death_benefit")
	if rb := e.readBackFor("death_benefit"); !strings.Contains(rb, "through a policy year set per policy by rules on sex") {
		t.Errorf("opened again, the rules in words: %q", rb)
	}
	if got := e.segChosen(face, "Applied"); got != "At each anniversary" {
		t.Errorf("opened again, applied %q", got)
	}
	e.saveNow("nothing changed")
	if again := e.readFile("liability_assumptions_term.yaml"); again != saved {
		t.Errorf("a save of nothing changed the file:\n%s", again)
	}

	write("death_benefit: {face_by_policy_year: {from_table: shares.csv}}")
	e.open("/home")
	e.open("/product/term/features/death_benefit")
	if rb := e.readBackFor("death_benefit"); !strings.Contains(rb, "read per policy from the table shares.csv") {
		t.Errorf("a table in words: %q", rb)
	}
	if got := e.segChosen(face, "Face amount over time: design"); got != "Set by policy year" {
		t.Errorf("a schedule read from a table is drawn as %q", got)
	}
	e.screenshot("face_from_table")

	write("cash_values: {pct_of_face: {by_policy_year: {from_table: shares.csv}}}")
	e.open("/home")
	e.open("/product/term/features/cash_values")
	if rb := e.readBackFor("cash_values"); !strings.Contains(rb, "read per policy from the table shares.csv") {
		t.Errorf("a table in words: %q", rb)
	}
	e.screenshot("cash_from_table")
	e.segIn(cash, "Within a policy year", "Grows monthly to the year-end value")
	save("cash_values: {pct_of_face: {by_policy_year: {from_table: shares.csv}, interpolate: true}}")

	write("cash_values: {pct_of_face: {by_policy_year: [0.05]}}")
	e.open("/home")
	e.open("/product/term/features/cash_values")
	e.act355Pick(cash+` [data-part="by_policy_year"]`, filepath.Join(e.td, "shares.csv"))
	save("cash_values: {pct_of_face: {by_policy_year: {from_table: shares.csv}}}")
	e.noErrors("numbers of a block read per policy")
}

// ACT-429: another choice made in the block while a picked table is read. The
// cash value's own setting is kept beside the table; another design takes no
// table, even when the first is chosen again, and the page says it was not
// used. What the page shows is what is saved.
func TestFaceCashPickLandsAfterAChoice(t *testing.T) {
	for _, c := range []struct {
		name, block, route, sel, in, label string
		choices                            []string
		want                               string
		lost                               bool
	}{
		{name: "cash value within a year", block: "cash_values: {pct_of_face: {by_policy_year: [0.05]}}", route: "/product/term/features/cash_values",
			sel: `[id="field-cash_values"] [data-part="by_policy_year"]`, in: `[id="field-cash_values"]`, label: "Within a policy year", choices: []string{"Grows monthly to the year-end value"},
			want: "interpolate: true"},
		{name: "face design", block: "death_benefit: {face_by_policy_year: [0.5]}", route: "/product/term/features/death_benefit",
			sel: `[id="field-death_benefit"] [data-part="face_by_policy_year"]`, in: `[id="field-death_benefit"]`, label: "Face amount over time: design", choices: []string{"Level"},
			want: "death_benefit: {face_by_policy_year: [1]}", lost: true},
		{name: "face growth's last year", block: "death_benefit: {face_growth: {to_policy_year: {from_inforce: issue_age}}}", route: "/product/term/features/death_benefit",
			sel: `[id="field-death_benefit"] [data-part="to_policy_year"]`, in: `[id="field-death_benefit"]`, label: "Face amount over time: design", choices: []string{"Level"},
			want: "death_benefit: {face_by_policy_year: [1]}", lost: true},
		{name: "cash value design", block: "cash_values: {pct_of_face: {by_policy_year: [0.05]}}", route: "/product/term/features/cash_values",
			sel: `[id="field-cash_values"] [data-part="by_policy_year"]`, in: `[id="field-cash_values"]`, label: "Cash value paid on lapse: design", choices: []string{"None"},
			want: "cash_values: {pct_of_face: {by_policy_year: [0]}}", lost: true},
		{name: "cash value design and back", block: "cash_values: {pct_of_face: {by_policy_year: [0.05]}}", route: "/product/term/features/cash_values",
			sel: `[id="field-cash_values"] [data-part="by_policy_year"]`, in: `[id="field-cash_values"]`, label: "Cash value paid on lapse: design", choices: []string{"None", "Share of face by policy year"},
			want: "cash_values: {pct_of_face: {by_policy_year: [0.05]}}", lost: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, act355Projection)
			act429Block(c.block)(t, e)
			picked := filepath.Join(filepath.Dir(e.td), "act429_late.csv")
			writeTo(t, picked, act355ByYear)
			e.open(c.route)
			e.wait(`!!document.querySelector(` + jsString(c.sel+" .src") + `)`)
			e.act421HoldPath("/api/tables/pick")
			e.act355Pick(c.sel, picked)
			e.wait(`window.__held > 0 && !document.querySelector("dialog[open]")`)
			for _, choice := range c.choices {
				e.segIn(c.in, c.label, choice)
			}
			last := c.choices[len(c.choices)-1]
			e.js(`window.__let()`, nil)
			e.act421Landed()
			if got := e.segChosen(c.in, c.label); got != last {
				t.Errorf("the choice made meanwhile reads %q, want %q", got, last)
			}
			if said := strings.Contains(e.banners(), "was not used"); said != c.lost {
				t.Errorf("the page says the pick was not used: %v, want %v (%q)", said, c.lost, e.banners())
			}
			var ok bool
			if !e.has("#unsaved.hidden") {
				if e.js(saveClick, &ok); !ok {
					t.Fatalf("not saved: %s", e.banners())
				}
			}
			e.quietPage()
			text := e.readFile("liability_assumptions_term.yaml")
			if !strings.Contains(text, c.want) || strings.Contains(text, "act429_late") == c.lost {
				t.Errorf("want %q, the table kept %v, in\n%s", c.want, !c.lost, text[strings.LastIndex(text[:len(text)-1], "\n")+1:])
			}
			e.noErrors(c.name)
		})
	}
}
