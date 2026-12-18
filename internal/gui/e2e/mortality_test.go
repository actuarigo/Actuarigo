//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The improvement's choices write rate or scale, type and years: a flat
// rate, for N years, frozen at valuation; a scale in place of the rate;
// years left blank is left out (keeps improving).
func TestImprovementChoices(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.wait(`!!document.getElementById("main")`)
	e.mount(`return ui.field({ key: "mortality.improvement", name: "How it improves", kind: "v_improvement" }, { rate: 0, type: "generational", base_year: 2015 }, (v) => { window.out = v; }, {});`)
	const h = "#harness"
	if got := e.segChosen(h, "Improve at") + "/" + e.segChosen(h, "During the projection"); got != "A flat rate/Generational" {
		t.Errorf("drawn as %s", got)
	}
	e.typeIn(`#harness [data-part="rate"] input`, "0.01")
	e.typeIn(`#harness [data-part="base_year"] input`, "2017")
	e.typeIn(`#harness [data-part="years"] input`, "20")
	if got := e.out(); got != `{"rate":0.01,"type":"generational","base_year":2017,"years":20}` {
		t.Errorf("a flat rate for 20 years writes %s", got)
	}
	var echo string
	e.js(`document.querySelector('#harness [data-part="rate"] [data-pct-echo]').textContent`, &echo)
	if echo != "= 1%" {
		t.Errorf("the rate's echo %q", echo)
	}
	e.segIn(h, "During the projection", "Frozen at valuation")
	var help string
	e.js(`document.querySelector('#harness [data-part="type"] [data-seg-desc]').textContent`, &help)
	if got := e.out(); got != `{"rate":0.01,"type":"static","base_year":2017,"years":20}` || help != "Frozen at valuation: rates are improved to the valuation year, then held there." {
		t.Errorf("frozen writes %s, says %q", got, help)
	}
	e.segIn(h, "Improve at", "A scale by age and year")
	if got := e.out(); got != `{"type":"static","base_year":2017,"years":20,"scale":""}` {
		t.Errorf("a scale writes %s", got)
	}
	e.typeIn(`#harness [data-part="scale"] input[aria-label="Scale"]`, "../tables/USA_Improvements/scale_g2_anb.csv")
	e.typeIn(`#harness [data-part="years"] input`, "")
	if got := e.out(); got != `{"type":"static","base_year":2017,"scale":"../tables/USA_Improvements/scale_g2_anb.csv"}` {
		t.Errorf("years blank writes %s", got)
	}
	e.segIn(h, "Improve at", "A flat rate")
	if got := e.out(); got != `{"type":"static","base_year":2017,"rate":0.01}` {
		t.Errorf("back to the flat rate: %s", got)
	}
	e.noErrors("improvement choices")
}

// The Mortality page on the kit (UI01_4b): a generational scale running
// to a calendar year saves last_year and reopens as drawn; For N years
// clears it and writes years; Static, a flat rate again, then None; the
// read-back follows each.
func TestMortalityImprovementRuns(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	e.open("/product/ul/mortality")
	const imp = `[data-improvement]`
	e.wait(`!!document.querySelector('` + imp + `')`)
	if got := e.segChosen(imp, "Improvement"); got != "None" {
		t.Fatalf("Improvement is %q, want None", got)
	}
	if e.has(imp + ` [data-part=rate]`) {
		t.Error("None draws the improvement's sub-rows")
	}
	e.segIn(imp, "Improvement", "Generational")
	e.wait(`!!document.querySelector('` + imp + ` [data-part=rate]')`)
	if got := e.segChosen(imp, "Improvement runs"); got != "Without end" {
		t.Errorf("Improvement runs starts %q", got)
	}
	// Improves by: Table, a scale.
	scale := filepath.Join(filepath.Dir(e.td), "tables", "USA_Improvements", "scale_g2_anb.csv")
	e.chooseTable(imp+` [data-part=rate]`, scale)
	e.wait(`!!document.querySelector('` + imp + ` [data-part=scale] .num.table')`)
	var shown string
	e.js(`document.querySelector('`+imp+` [data-part=scale] .num input').value`, &shown)
	if shown != "#scale_g2_anb" {
		t.Errorf("the scale is shown as %q", shown)
	}
	e.typeIn(imp+` [data-part=base_year] input`, "2017")
	e.segIn(imp, "Improvement runs", "To a calendar year")
	e.wait(`!!document.querySelector('` + imp + ` [data-part=last_year] input')`)
	e.typeIn(imp+` [data-part=last_year] input`, "2040")
	e.wait(`/improving by scale_g2_anb\.csv's rates by attained age from 2017 to 2040,/.test(document.querySelector('[data-readback-for="mortality"]').textContent)`)
	e.kitShot("ui01_4b_ul_mortality_scale")
	var saved bool
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	text := readText(t, file)
	for _, want := range []string{"scale_g2_anb.csv", "type: generational", "base_year: 2017", "last_year: 2040"} {
		if !strings.Contains(text, want) {
			t.Errorf("saved without %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "rate: 0") && strings.Contains(improvementOf(text), "rate:") {
		t.Errorf("the flat rate is still written beside the scale:\n%s", improvementOf(text))
	}

	// Reopened: drawn as saved; For N years clears last_year and writes years.
	e.open("/home")
	e.open("/product/ul/mortality")
	e.wait(`!!document.querySelector('` + imp + ` [data-part=last_year] input')`)
	var last string
	e.js(`document.querySelector('`+imp+` [data-part=last_year] input').value`, &last)
	if got := e.segChosen(imp, "Improvement runs"); got != "To a calendar year" || last != "2040" {
		t.Errorf("reopened: runs %q to %q", got, last)
	}
	e.segIn(imp, "Improvement runs", "For N years from valuation")
	e.wait(`!!document.querySelector('` + imp + ` [data-part=years] input') && !document.querySelector('` + imp + ` [data-part=last_year]')`)
	e.typeIn(imp+` [data-part=years] input`, "20")
	e.wait(`/from 2017 for 20 years from the valuation date,/.test(document.querySelector('[data-readback-for="mortality"]').textContent)`)
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	text = improvementOf(readText(t, file))
	if !strings.Contains(text, "years: 20") || strings.Contains(text, "last_year") {
		t.Errorf("For N years saved:\n%s", text)
	}

	// Static; Value again (the flat rate set aside); Without end.
	e.segIn(imp, "Improvement", "Static")
	e.clickSel(imp + ` [data-part=scale] .num .src`)
	e.wait(`!!document.querySelector(".kmenu button[data-value=value]")`)
	e.clickSel(".kmenu button[data-value=value]")
	e.wait(`!!document.querySelector('` + imp + ` [data-part=rate] input')`)
	e.typeIn(imp+` [data-part=rate] input`, "0.01")
	e.segIn(imp, "Improvement runs", "Without end")
	e.wait(`/improving 1% per year from 2017, frozen at the valuation year/.test(document.querySelector('[data-readback-for="mortality"]').textContent)`)
	e.kitShot("ui01_4b_ul_mortality_static")
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	text = improvementOf(readText(t, file))
	if !strings.Contains(text, "rate: 0.01") || !strings.Contains(text, "type: static") || strings.Contains(text, "scale") || strings.Contains(text, "years") {
		t.Errorf("Static at a flat rate saved:\n%s", text)
	}

	// None: the improvement off (asked first: it holds values).
	e.segIn(imp, "Improvement", "None")
	e.dialogNext("Turn off")
	e.wait(`!document.querySelector('` + imp + ` [data-part=rate]')`)
	e.wait(`/with no improvement/.test(document.querySelector('[data-readback-for="mortality"]').textContent)`)
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	if text = improvementOf(readText(t, file)); !strings.Contains(text, "rate: 0") || strings.Contains(text, "static") {
		t.Errorf("None saved:\n%s", text)
	}
	e.noErrors("mortality improvement")
}

// improvementOf is the mortality improvement's lines in a saved file.
func improvementOf(text string) string {
	if m := regexp.MustCompile(`(?m)^  improvement:.*(\n    .*)*`).FindString(text); m != "" {
		return m
	}
	return text
}

// readText is a file's text.
func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The Mortality page's rows on every product: Base table, Improvement,
// Within the year (moved from Modeling), Read-back (Accidental deaths,
// on whole life and preneed while the limited death benefit pays them the
// full face: TestLimitedDeathBenefit); no Deaths within the year on
// Modeling. A table
// file that is missing is an error on its row. With E2E_SHOTS set, UL,
// SPIA and whole life are screenshots.
func TestMortalityPages(t *testing.T) {
	e := newEnvWith(t, featuresProjection)
	want := map[string]string{
		"ul": "Base table|Improvement|Within the year|Read-back", "spia": "Base table|Improvement|Within the year|Read-back|Rated ages",
		"fda": "Base table|Improvement|Within the year|Read-back", "fia": "Base table|Improvement|Within the year|Read-back",
		"iul": "Base table|Improvement|Within the year|Read-back", "iswl": "Base table|Improvement|Within the year|Read-back",
		"term": "Base table|Improvement|Within the year|Read-back", "endowment": "Base table|Improvement|Within the year|Read-back",
		"wl": "Base table|Improvement|Within the year|Read-back", "preneed": "Base table|Improvement|Within the year|Read-back",
	}
	for line, groups := range want {
		e.open("/product/" + line + "/mortality")
		e.wait(`!!document.querySelector(".kpage[data-section=mortality]") && !!document.querySelector('[data-readback-for="mortality"]')`)
		if got := strings.Join(e.groupHeads(), "|"); got != groups {
			t.Errorf("%s: groups %s, want %s", line, got, groups)
		}
		var rows []string
		e.js(`["mortality.table", "mortality.scalar", "mortality.additive", "mortality.monthly_conversion"].map((k) => { const f = document.getElementById("field-" + k); return f ? f.querySelector(".lbl").innerText.split("\n")[0] : ""; })`, &rows)
		if got := strings.Join(rows, "|"); got != "Mortality table|Scale|Addition|Deaths within the year" {
			t.Errorf("%s: rows %s", line, got)
		}
		if got := e.segChosen(`[id="field-mortality.monthly_conversion"]`, "Deaths within the year"); got != "Exponential" {
			t.Errorf("%s: deaths within the year %q", line, got)
		}
		switch line {
		case "ul", "spia", "wl":
			e.kitShot("ui01_4b_" + line + "_mortality")
		}
		e.open("/product/" + line + "/modeling")
		e.wait(`!!document.querySelector(".kpage[data-section=modeling]")`)
		if e.has(`[id="field-mortality.monthly_conversion"]`) {
			t.Errorf("%s: Modeling still draws the mortality conversion", line)
		}
	}

	// The table's chevron: its full-width page, mortality/table.
	e.open("/product/ul/mortality")
	e.wait(`!!document.querySelector('a[data-table-page="mortality.table"]')`)
	e.clickSel(`a[data-table-page="mortality.table"]`)
	e.wait(`location.hash.endsWith("/mortality/table") && !!document.querySelector('[data-table-page-of="mortality.table"]')`)
	e.kitShot("ui01_4b_ul_mortality_table")

	// A table file that is not there: the field is outlined and says no
	// second message (the page's one red line says it, UI02_2b).
	e.open("/product/ul/mortality")
	const tbl = `[id="field-mortality.table"]`
	e.wait(`!!document.querySelector('` + tbl + ` .num input')`)
	e.js(`(() => { const i = document.querySelector('`+tbl+` .num input'); i.focus(); i.value = "#no_such_table"; i.dispatchEvent(new Event("input", {bubbles: true})); i.blur(); return true; })()`, nil)
	e.wait(`!!document.querySelector('` + tbl + ` [data-table-err]')`)
	var msg string
	e.js(`document.querySelector('`+tbl+` [data-table-err]').textContent`, &msg)
	if msg != "" {
		t.Errorf("a missing table says %q under its field, want nothing", msg)
	}
	e.kitShot("ui01_4b_ul_mortality_missing_table")
	e.noErrors("mortality pages")
}

// A file whose improvement holds last_year: drawn as "To a calendar year"
// with its year, kept as written when the page saves other changes and
// when the improvement's rate changes.
func TestMortalityLastYearKept(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions.yaml")
	raw, _ := os.ReadFile(file)
	const base = "    base_year: 2000            # year the table rates apply to before improvement\n"
	if !strings.Contains(string(raw), base) {
		t.Fatal("test setup: the improvement's base_year line moved")
	}
	withLast := strings.Replace(string(raw), base, base+"    last_year: 2030\n", 1)
	os.WriteFile(file, []byte(withLast), 0o644)
	improvementBlock := regexp.MustCompile(`(?s)  improvement:.*?last_year: 2030\n`)
	before := improvementBlock.FindString(withLast)

	e.open("/product/preneed/mortality")
	const imp = `[data-improvement]`
	e.wait(`!!document.querySelector('` + imp + ` [data-part=last_year] input')`)
	var last string
	e.js(`document.querySelector('`+imp+` [data-part=last_year] input').value`, &last)
	if got := e.segChosen(imp, "Improvement runs"); got != "To a calendar year" || last != "2030" {
		t.Errorf("drawn as %q to %q", got, last)
	}
	if rb := e.readBackFor("mortality"); !strings.Contains(rb, "with no improvement") {
		t.Errorf("the read-back: %q", rb)
	}
	e.typeIn(`[id="field-mortality.scalar"] input[aria-label="Scale"]`, "1.1")
	var saved bool
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	text, _ := os.ReadFile(file)
	if got := improvementBlock.FindString(string(text)); got != before {
		t.Errorf("the improvement moved:\n%s\nwant\n%s", got, before)
	}
	e.typeIn(imp+` [data-part=rate] input`, "0.005")
	e.wait(`/improving 0.5% per year from 2000 to 2030/.test(document.querySelector('[data-readback-for="mortality"]').textContent)`)
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	text, _ = os.ReadFile(file)
	if !strings.Contains(string(text), "last_year: 2030") || !strings.Contains(string(text), "rate: 0.005") {
		t.Errorf("after changing the rate:\n%s", text)
	}
	e.noErrors("last_year kept")
}
