//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Crediting rates on the kit (UI01_3a): an FDA's, a UL's and an ISWL's
// crediting rules as the page's groups, one value of the block; a block
// varied by policy keeps the rules editor.

// creditingField is the crediting field's box of a product page.
func creditingField(key string) string {
	return `document.querySelector('[id="field-` + key + `"]')`
}

// creditingRow is a row (an inner key's) of the FDA's crediting page.
func creditingRow(part string) string {
	return kitRow("account_value.crediting", part)
}

// kitRow is the row of the crediting rules at key drawing the inner key
// part (data-part).
func kitRow(key, part string) string {
	return `document.querySelector('[data-crediting="` + key + `"] [data-part="` + part + `"]')`
}

// creditingSub is a sub-row of the crediting rules at key, by its data
// attribute (data-rate-of="renewal", ...).
func creditingSub(key, attr string) string {
	return `document.querySelector('[data-crediting="` + key + `"] [` + attr + `]')`
}

// pickIn clicks the choice named label of a row's pick-one.
func (e *env) pickIn(row, label string) {
	e.t.Helper()
	var ok bool
	e.js(`(() => { const l = [...`+row+`.querySelectorAll(".seg label")].find(x => x.textContent === "`+label+`"); if (!l) return false; l.click(); return true; })()`, &ok)
	if !ok {
		e.t.Fatalf("no choice %q in %s", label, row)
	}
}

// typeAt types text into the input matched by sel inside row.
func (e *env) typeAt(row, sel, text string) {
	e.t.Helper()
	var ok bool
	e.js(`(() => { const i = `+row+`.querySelector('`+sel+`'); if (!i) return false; i.value = "`+text+`"; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change")); return true; })()`, &ok)
	if !ok {
		e.t.Fatalf("no input %s in %s", sel, row)
	}
}

// saveCrediting saves the page and returns the crediting block as written
// (the <block>.crediting lines).
func (e *env) saveCrediting(file string) string {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		e.t.Fatal("the save did not complete")
	}
	body, _ := os.ReadFile(filepath.Join(e.td, file))
	m := regexp.MustCompile(`(?s)\n  crediting:(.*?)\n  [a-z]`).FindStringSubmatch(string(body))
	if m == nil {
		m = regexp.MustCompile(`\n  crediting: (\{.*\})\n`).FindStringSubmatch(string(body))
	}
	if m == nil {
		e.t.Fatalf("no crediting in the saved file:\n%s", body)
	}
	return m[1]
}

// creditingGroups are the page's group headings and the crediting rows'
// inner keys, in order.
func (e *env) creditingGroups(key string) ([]string, []string) {
	e.t.Helper()
	var rows []string
	e.js(`[...document.querySelectorAll('[data-crediting="`+key+`"] [data-part]')].map(x => x.dataset.part)`, &rows)
	return e.groupHeads(), rows
}

// warnOf is the row validation under a crediting row's label.
func (e *env) warnOf(row string) string {
	e.t.Helper()
	var w string
	e.js(`(() => { const r = `+row+`; const x = r && r.querySelector("[data-crediting-warn]"); return x ? x.textContent : ""; })()`, &w)
	return w
}

// The FDA's page (UI01_3a): the groups and rows in order, the read-back;
// each renewal choice writes its source (declared: rate; scenario: tenor
// and spread; earned rate: earned_rate, net or gross, and spread;
// Maintain current: hold_stub and no renewal) with its sub-rows and the
// formula line; the at-issue choice has no Maintain current; the ceiling
// is drawn only while a rate reads a scenario or the earned rate; a
// declared or scenario rate below the guaranteed minimum is warned.
func TestCreditingBlock(t *testing.T) {
	e := newEnvWith(t, e2eProjection)
	e.open("/product/fda/crediting")
	e.wait(`!!` + creditingRow("renewal"))
	heads, rows := e.creditingGroups("account_value.crediting")
	if want := []string{"Current rate", "Renewal rate", "Guarantee", "New sales", "Read-back"}; !slices.Equal(heads, want) {
		t.Errorf("groups %v, want %v", heads, want)
	}
	if want := []string{"stub", "guarantee_months", "renewal", "floor", "ceiling", "issue"}; !slices.Equal(rows, want) {
		t.Errorf("rows %v, want %v", rows, want)
	}
	const readBack = `document.querySelector('[data-readback-for="account_value.crediting"].block-readback')`
	e.wait(`!!` + readBack + ` && !` + readBack + `.classList.contains("pending")`)
	var words string
	e.js(readBack+`.textContent`, &words)
	if want := "Policies earn 4.25% to the end of their 12-month period, then the 5-year scenario rate less 1%, never below the guaranteed 1% or above 20%. New sales start at 4.5%."; words != want {
		t.Errorf("read-back %q, want %q", words, want)
	}
	var choices []string
	e.js(`[...`+creditingRow("issue")+`.querySelectorAll(".seg label")].map(l => l.textContent)`, &choices)
	if !slices.Equal(choices, []string{"Declared", "Scenario", "Earned rate"}) {
		t.Errorf("the at-issue choices: %v", choices)
	}
	e.js(`[...`+creditingRow("renewal")+`.querySelectorAll(".seg label")].map(l => l.textContent)`, &choices)
	if !slices.Equal(choices, []string{"Declared", "Scenario", "Earned rate", "Maintain current"}) {
		t.Errorf("the renewal choices: %v", choices)
	}
	const key = "account_value.crediting"
	// Scenario (as the file has it): its sub-rows, the minimum credited
	// below a 5y rate of 0.02, the formula line.
	var sub struct{ Tenor, Scalar, Spread, Formula string }
	scenarioRows := func() {
		e.js(`(() => ({ Tenor: `+creditingSub(key, `data-tenor-of="renewal"`)+`?.querySelector("select").value || "",
			Scalar: `+creditingSub(key, `data-scalar-of="renewal"`)+`?.querySelector("input").value || "",
			Spread: `+creditingSub(key, `data-spread-of="renewal"`)+`?.querySelector("input").value || "",
			Formula: document.querySelector('[data-crediting="`+key+`"] [data-crediting-formula]').textContent }))()`, &sub)
	}
	scenarioRows()
	if sub.Tenor != "5y" || sub.Scalar != "1" || sub.Spread != "-0.01" || sub.Formula != "Renewal rate = the 5-year scenario rate − 1%, set every 12 months." {
		t.Errorf("the scenario renewal's rows: %+v", sub)
	}
	if w := e.warnOf(creditingRow("renewal")); w != "Credited at the 1% minimum when the 5y rate is below 2%" {
		t.Errorf("scenario renewal's warning %q", w)
	}
	e.fullShot("crediting_fda")

	// Declared: one rate.
	e.pickIn(creditingRow("renewal"), "Declared")
	declared := creditingSub(key, `data-rate-of="renewal"`)
	e.typeAt(declared, ".num input", "0.005")
	if w := e.warnOf(creditingRow("renewal")); w != "Credited at the 1% minimum" {
		t.Errorf("declared renewal 0.005's warning %q", w)
	}
	e.typeAt(declared, ".num input", "0.035")
	var ceiling, also bool
	e.js(`!!`+creditingRow("ceiling")+`?.querySelector(".num")`, &ceiling)
	e.js(`!!document.querySelector('[data-crediting="`+key+`"] [data-also-ceiling]')`, &also)
	if ceiling || !also {
		t.Errorf("every rate declared: the ceiling's field %v, its set-in-the-file row %v; want none and the row", ceiling, also)
	}
	if got := e.saveCrediting("liability_assumptions_fda.yaml"); !strings.Contains(got, "renewal: {rate: 0.035}") {
		t.Errorf("declared: %s", got)
	}
	// Scenario: the remembered tenor and spread; the ceiling's field back.
	e.pickIn(creditingRow("renewal"), "Scenario")
	e.js(`!!`+creditingRow("ceiling")+`?.querySelector(".num")`, &ceiling)
	if !ceiling {
		t.Error("a scenario renewal: no ceiling field")
	}
	if got := e.saveCrediting("liability_assumptions_fda.yaml"); !strings.Contains(got, "renewal: {tenor: 5y, spread: -0.01}") {
		t.Errorf("scenario: %s", got)
	}
	// Earned rate: gross (the switch off), less a spread.
	e.pickIn(creditingRow("renewal"), "Earned rate")
	e.clickSel(`[data-crediting="` + key + `"] [data-net-of="renewal"] input[type=checkbox]`)
	e.typeAt(creditingSub(key, `data-spread-of="renewal"`), ".num input", "-0.015")
	if w := e.warnOf(creditingRow("renewal")); w != "Credited at the 1% minimum when the NIER is below 2.5%" {
		t.Errorf("earned renewal's warning %q", w)
	}
	scenarioRows()
	if sub.Formula != "Renewal rate = the gross earned rate − 1.5%, set every 12 months." {
		t.Errorf("the earned rate's formula %q", sub.Formula)
	}
	if got := e.saveCrediting("liability_assumptions_fda.yaml"); !strings.Contains(got, "renewal: {earned_rate: {portfolio: ALL, income: gross}, spread: -0.015}") {
		t.Errorf("earned rate: %s", got)
	}
	// Maintain current: hold_stub, renewal removed, no sub-rows.
	e.pickIn(creditingRow("renewal"), "Maintain current")
	var inputs int
	e.js(`document.querySelectorAll('[data-crediting="`+key+`"] [data-cgroup="renewal"] input:not([type=radio]), [data-crediting="`+key+`"] [data-cgroup="renewal"] select').length`, &inputs)
	if inputs != 0 {
		t.Errorf("maintaining the current rate, the renewal group still has %d inputs", inputs)
	}
	got := e.saveCrediting("liability_assumptions_fda.yaml")
	if !strings.Contains(got, "hold_stub: true") || strings.Contains(got, "renewal") {
		t.Errorf("maintain current: %s", got)
	}
	e.wait(`!` + readBack + `.classList.contains("pending") && /for the whole projection/.test(` + readBack + `.textContent)`)
	e.js(readBack+`.textContent`, &words)
	if !strings.HasPrefix(words, "Policies keep their current rate, 4.25%, for the whole projection") {
		t.Errorf("maintain current's read-back: %q", words)
	}
	b, err := loadBasis(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c := b.AccountValue.Crediting.Values()[0]; !c.HoldStub || c.Issue.Rate != 0.045 {
		t.Errorf("loaded: %+v", c)
	}
	e.noErrors("the crediting page")
}

// The Current credited rate's source menu: an in-force column maps it to
// credited_rate through the line's format (the field linked; its blank
// cells the rate under it; the records below the minimum warned, counted
// on the rail); Value stops reading it; a scenario tenor makes the stub a
// scenario rate with its spread.
func TestCreditingCurrentFromInforce(t *testing.T) {
	e := newEnvWith(t, e2eProjection+"  - {name: fda_cur, product: fda, inforce: modelpoints_fda_cur.csv, inforce_layout: inforce/fda_cur.yaml, assumptions: liability_assumptions_fda.yaml}\n")
	raw, _ := os.ReadFile(filepath.Join(e.td, "modelpoints_fda_rates.csv"))
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	rows[2] = strings.Replace(rows[2], ",0.0475,", ",,", 1)     // one blank current rate
	rows[1] = strings.Replace(rows[1], ",0.045,", ",0.005,", 1) // one below the 0.01 minimum
	os.WriteFile(filepath.Join(e.td, "modelpoints_fda_cur.csv"), []byte(strings.Join(rows, "\n")+"\n"), 0o644)
	layout, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_fda_rates.yaml"))
	os.WriteFile(filepath.Join(e.td, "inforce", "fda_cur.yaml"), []byte(strings.Replace(string(layout), "  credited_rate:      {column: current_credited_rate}\n", "", 1)), 0o644)
	e.open("/product/fda_cur/crediting")
	stub := creditingRow("stub")
	e.wait(`!!` + stub + `?.querySelector(".num[data-source=value]")`)
	e.clickSel(`[data-crediting="account_value.crediting"] [data-part="stub"] .num .src`)
	e.wait(`!!document.querySelector(".kmenu button[data-value='inforce:current_credited_rate']")`)
	e.clickSel(".kmenu button[data-value='inforce:current_credited_rate']")
	e.wait(`!!` + stub + `?.querySelector(".num.linked[data-source=inforce]")`)
	var st struct{ Linked, Note, Blank string }
	e.js(`(() => ({ Linked: `+stub+`.querySelector(".num .txt").textContent, Note: `+stub+`.querySelector(".lbl small")?.textContent || "",
		Blank: document.querySelector('[data-crediting="account_value.crediting"] [data-stub-blank] input').value }))()`, &st)
	if st.Linked != "current_credited_rate" || !strings.HasPrefix(st.Note, "1 of ") || st.Blank != "0.0425" {
		t.Errorf("read from the file: %+v", st)
	}
	format, _ := os.ReadFile(filepath.Join(e.td, "inforce", "fda_cur.yaml"))
	if !regexp.MustCompile(`credited_rate:\s*\{column: current_credited_rate\}`).Match(format) {
		t.Errorf("the format does not read credited_rate:\n%s", format)
	}
	if w := e.warnOf(stub); w != "1 record below the guaranteed minimum — lifted to it when run" {
		t.Errorf("in-force warning %q", w)
	}
	const readBack = `document.querySelector('[data-readback-for="account_value.crediting"].block-readback')`
	e.wait(`/from the in-force file \(4.25% where none is given\)/.test(` + readBack + `?.textContent || "")`)
	e.fullShot("crediting_current_from_inforce")
	// Value: the format stops reading it.
	e.clickSel(`[data-crediting="account_value.crediting"] [data-part="stub"] .num .src`)
	e.wait(`!!document.querySelector(".kmenu button[data-value=value]")`)
	e.clickSel(".kmenu button[data-value=value]")
	e.wait(`!!` + stub + `?.querySelector(".num[data-source=value]")`)
	format, _ = os.ReadFile(filepath.Join(e.td, "inforce", "fda_cur.yaml"))
	if regexp.MustCompile(`(?m)^\s+credited_rate:`).Match(format) {
		t.Errorf("the format still reads credited_rate:\n%s", format)
	}
	// A scenario rate: the tenor linked, its spread a sub-row.
	e.clickSel(`[data-crediting="account_value.crediting"] [data-part="stub"] .num .src`)
	e.wait(`!!document.querySelector(".kmenu button[data-value='tenor:5y']")`)
	e.clickSel(".kmenu button[data-value='tenor:5y']")
	e.wait(`!!` + stub + `?.querySelector(".num.linked[data-source=scenario]")`)
	e.typeAt(creditingSub("account_value.crediting", `data-spread-of="stub"`), ".num input", "-0.005")
	if got := e.saveCrediting("liability_assumptions_fda.yaml"); !strings.Contains(got, "stub:    {tenor: 5y, spread: -0.005}") {
		t.Errorf("a scenario stub: %s", got)
	}
	e.noErrors("the current rate from the in-force file")
}

// UL's page (UI01_3a's check): the account value bonus grid after New
// sales; the renewal rate switched to the earned rate with a spread,
// saved and reopened; with no new sales on the line and no at-issue rate,
// New sales is one muted row; on a line with new sales an at-issue rate
// set and saved; the saved YAML holds the block as entered.
func TestCreditingUL(t *testing.T) {
	e := newEnvWith(t, e2eProjection+
		"  - {name: ul_off, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul_off.yaml}\n"+
		"  - {name: ul_on, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul_off.yaml, new_business: nb_iul.yaml}\n")
	src, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_ul.yaml"))
	off := strings.Replace(string(src), "    issue:   {rate: 0.0400}\n", "", 1)
	os.WriteFile(filepath.Join(e.td, "liability_assumptions_ul_off.yaml"), []byte(off), 0o644)
	const key = "universal_life.crediting"

	e.open("/product/ul/crediting")
	e.wait(`!!` + kitRow(key, "renewal"))
	if want := []string{"Current rate", "Renewal rate", "Guarantee", "New sales", "Account value bonus", "Read-back"}; !slices.Equal(e.groupHeads(), want) {
		t.Errorf("UL's groups %v, want %v", e.groupHeads(), want)
	}
	var linked string
	e.js(kitRow(key, "stub")+`.querySelector(".num").dataset.source`, &linked)
	if linked != "inforce" {
		t.Errorf("the current credited rate's source %q, want inforce (the format maps credited_rate)", linked)
	}
	e.fullShot("crediting_ul")
	e.pickIn(kitRow(key, "renewal"), "Earned rate")
	e.typeAt(creditingSub(key, `data-spread-of="renewal"`), ".num input", "-0.015")
	if got := e.saveCrediting("liability_assumptions_ul.yaml"); !strings.Contains(got, "renewal: {earned_rate: portfolio, spread: -0.015}") {
		t.Errorf("UL earned rate: %s", got)
	}
	e.open("/product/ul/crediting")
	e.wait(`!!` + creditingSub(key, `data-spread-of="renewal"`))
	var back struct {
		Net    bool
		Spread string
	}
	e.js(`(() => ({ Net: `+creditingSub(key, `data-net-of="renewal"`)+`.querySelector("input").checked, Spread: `+creditingSub(key, `data-spread-of="renewal"`)+`.querySelector("input").value }))()`, &back)
	if !back.Net || back.Spread != "-0.015" {
		t.Errorf("reopened: %+v", back)
	}

	// No new sales, no at-issue rate: one muted row to Policies.
	e.open("/product/ul_off/crediting")
	e.wait(`!!` + kitRow(key, "issue"))
	var offRow struct {
		Text, Href string
		Seg        bool
	}
	e.js(`(() => { const r = `+kitRow(key, "issue")+`; const a = r.querySelector("[data-new-sales-off]"); return { Text: a ? a.textContent : "", Href: a ? a.getAttribute("href") : "", Seg: !!r.querySelector(".seg") }; })()`, &offRow)
	if offRow.Text != "New sales is off · Policies ›" || offRow.Href != "#/product/ul_off/policies" || offRow.Seg {
		t.Errorf("new sales off: %+v", offRow)
	}
	e.screenshot("crediting_ul_new_sales_off")
	// New sales on: blank is the renewal rate; an at-issue rate set.
	e.open("/product/ul_on/crediting")
	e.wait(`!!` + kitRow(key, "issue") + `?.querySelector(".seg")`)
	var note string
	e.js(kitRow(key, "issue")+`.querySelector(".lbl small").textContent`, &note)
	if note != "Same as renewal" {
		t.Errorf("new sales on, no at-issue rate: %q", note)
	}
	e.pickIn(kitRow(key, "issue"), "Declared")
	e.typeAt(creditingSub(key, `data-rate-of="issue"`), ".num input", "0.045")
	if got := e.saveCrediting("liability_assumptions_ul_off.yaml"); !strings.Contains(got, "issue: {rate: 0.045}") {
		t.Errorf("the at-issue rate: %s", got)
	}
	b, err := loadBasis(filepath.Join(e.td, "liability_assumptions_ul_off.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c := b.UniversalLife.Crediting.Values()[0]; c.Issue.Rate != 0.045 || c.Renewal.Tenor != "5y" {
		t.Errorf("loaded: %+v", c)
	}
	e.noErrors("UL's crediting")
}

// ISWL's page: its guaranteed fund rate in Guarantee before the minimum
// (one value), drawn once, not on its own; varied by plan (the fixture),
// the rules editor, the fund rate above it.
func TestCreditingISWL(t *testing.T) {
	e := newEnvWith(t, e2eProjection+"  - {name: iswl_one, product: iswl, inforce: modelpoints_iswl.csv, inforce_layout: inforce/actuarigo_iswl.yaml, assumptions: liability_assumptions_iswl_one.yaml}\n")
	src, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_iswl.yaml"))
	one := regexp.MustCompile(`(?s)  accumulation_rate:\n.*?\n  guaranteed_rate:`).ReplaceAllString(string(src),
		"  accumulation_rate:\n    guarantee_months: 12\n    stub:    {rate: 0.025}\n    renewal: {tenor: 10y, scalar: 1.0, spread: -0.020}\n    floor: 0.015\n  guaranteed_rate:")
	os.WriteFile(filepath.Join(e.td, "liability_assumptions_iswl_one.yaml"), []byte(one), 0o644)
	key := "interest_sensitive_whole_life.accumulation_rate"

	e.open("/product/iswl_one/crediting")
	e.wait(`!!` + kitRow(key, "guaranteed_rate"))
	var rows []string
	e.js(`[...document.querySelectorAll('[data-crediting="`+key+`"] [data-cgroup="guarantee"] [data-part]')].map(x => x.dataset.part)`, &rows)
	if !slices.Equal(rows, []string{"guaranteed_rate", "floor", "ceiling"}) {
		t.Errorf("ISWL's Guarantee rows %v", rows)
	}
	var fund string
	e.js(kitRow(key, "guaranteed_rate")+`.querySelector("input").value`, &fund)
	if fund != "0.015" {
		t.Errorf("the guaranteed fund rate %q", fund)
	}
	var drawnAlone bool
	e.js(`!!document.getElementById("field-interest_sensitive_whole_life.guaranteed_rate")`, &drawnAlone)
	if drawnAlone {
		t.Error("the guaranteed fund rate is drawn on its own too")
	}
	e.fullShot("crediting_iswl")
	e.typeAt(kitRow(key, "guaranteed_rate"), ".num input", "0.02")
	// Paid-up additions require the accumulation floor to match the fund guarantee.
	e.typeAt(kitRow(key, "floor"), ".num input", "0.02")
	if msg := e.saveDocument(filepath.Join(e.td, "liability_assumptions_iswl_one.yaml")); msg != "" {
		t.Fatal(msg)
	}
	e.reload()
	for _, part := range []string{"guaranteed_rate", "floor"} {
		e.wait(kitRow(key, part) + `?.querySelector("input")?.value === "0.02"`)
	}
	if raw := e.readFile("liability_assumptions_iswl_one.yaml"); !strings.Contains(raw, "guaranteed_rate: 0.02") {
		t.Errorf("the saved fund rate:\n%s", raw)
	}

	e.open("/product/iswl/crediting")
	e.wait(`!!document.querySelector('[data-crediting="` + key + `"][data-view="rules"] table.rules')`)
	e.js(`[...document.querySelectorAll('[data-crediting="`+key+`"] [data-cgroup] [data-part="guaranteed_rate"]')].map(x => x.closest("[data-cgroup]").dataset.cgroup)`, &rows)
	if !slices.Equal(rows, []string{"guarantee"}) {
		t.Errorf("varied by plan, the fund rate's places: %v", rows)
	}
	e.noErrors("ISWL's crediting")
}
