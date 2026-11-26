//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// limitedProjection is a projection with one preneed line, pnl, on a copy
// of the preneed assumptions without their limited death benefit.
const limitedProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: pnl, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: pn_limited.yaml}
`

// withoutLimited writes pn_limited.yaml: liability_assumptions.yaml with
// its limited_death_benefit block (and the block's comment) left out; and
// takes the sensitivities out of the run file.
func withoutLimited(t *testing.T, td string) string {
	t.Helper()
	// The run file without the shared sensitivities, which name other lines.
	run := filepath.Join(td, "e2e_run.yaml")
	if rf, err := os.ReadFile(run); err == nil {
		os.WriteFile(run, []byte(strings.Replace(string(rf), "sensitivities: sensitivities.yaml\n", "", 1)), 0o644)
	}
	raw, err := os.ReadFile(filepath.Join(td, "liability_assumptions.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var out, comment []string
	in := false
	for _, l := range strings.Split(string(raw), "\n") {
		switch {
		case strings.HasPrefix(l, "limited_death_benefit:"):
			in, comment = true, nil
			continue
		case in && (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "-")):
			continue
		case strings.HasPrefix(l, "#"):
			comment = append(comment, l)
			continue
		}
		in = false
		out = append(append(out, comment...), l)
		comment = nil
	}
	p := filepath.Join(td, "pn_limited.yaml")
	os.WriteFile(p, []byte(strings.Join(out, "\n")), 0o644)
	return p
}

// limitedRows are the schedule's rows in the editor under sel, each
// "months|through|share/multiple/pays", and the tail's text.
func (e *env) limitedRows(sel string) (rows []string, tail string) {
	e.t.Helper()
	e.js(`[...document.querySelectorAll(`+jsString(sel+` .rangetable .rrow:not(.rhead):not(.rtail)`)+`)].map(r => {
		const c = r.querySelectorAll(".ryears"); const t = c[1] && c[1].querySelector("input");
		return c[0].textContent + "|" + (t ? t.value : "") + "|" + [...r.querySelectorAll(".rval")].map(td => { const i = td.querySelector("input[type=text]"); if (i) return i.value;
			const g = td.querySelector("input:checked"); return g ? g.value : ""; }).join("/"); })`, &rows)
	e.js(`(() => { const t = document.querySelector(`+jsString(sel+` .rangetable .rtail`)+`); return t ? t.textContent : ""; })()`, &tail)
	return rows, tail
}

// rowErrors are the row errors shown in the editor under sel.
func (e *env) rowErrors(sel string) []string {
	e.t.Helper()
	var errs []string
	e.js(`[...document.querySelectorAll(`+jsString(sel+` [data-row-error]`)+`)].map(x => x.textContent).filter(Boolean)`, &errs)
	return errs
}

// The schedule editor (one rule's value): none shows Full face from issue
// and Add a schedule; three rows typed (a premium refund, then shares of
// face) write the periods as SPEC_L2 writes them; a row's errors are said
// in place (a month not after the row above, a blank month above the last,
// Lesser with a multiple of 0); the last row's month left blank runs to
// the end (no Full face row); a pasted column of 24 shares is 24 rows,
// scrolling; Fill from writes a common design; the face and accidental
// deaths are pick-ones.
func TestLimitedScheduleEditor(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.wait(`!!document.getElementById("main")`)
	const h = "#harness"
	e.mount(`return ui.field({ key: "limited_death_benefit", name: "Limited death benefit", kind: "v_limited_death_benefit" }, "none", (v) => { window.out = v; }, {});`)
	var full string
	e.js(`document.querySelector("#harness [data-full-face]").textContent`, &full)
	if full != "Full face from issue" {
		t.Errorf("none shows %q", full)
	}
	e.clickSel(h + " [data-add-schedule]")
	if got := e.out(); got != `{"periods":[{"to_month":12,"face_share":0.5}]}` {
		t.Errorf("a new schedule writes %s", got)
	}
	// Row 1: through month 6, the whole face, 1.1 times the premiums, the lesser.
	e.typeIn(`#harness input[aria-label="Through month, policy months from 1"]`, "6")
	e.typeIn(`#harness input[aria-label="Share of face, policy months 1 to 6"]`, "1")
	e.typeIn(`#harness input[aria-label="Premiums paid ×, policy months 1 to 6"]`, "1.1")
	e.segIn(h, "Pays the, policy months 1 to 6", "Lesser")
	e.click(h+" .rfoot", "+ Add a row")
	e.typeIn(`#harness input[aria-label="Through month, policy months from 7"]`, "12")
	e.typeIn(`#harness input[aria-label="Share of face, policy months 7 to 12"]`, "0.35")
	e.typeIn(`#harness input[aria-label="Premiums paid ×, policy months 7 to 12"]`, "1")
	e.segIn(h, "Pays the, policy months 7 to 12", "Greater")
	e.click(h+" .rfoot", "+ Add a row")
	e.typeIn(`#harness input[aria-label="Share of face, policy months 13 to 24"]`, "0.75")
	want := `{"periods":[{"to_month":6,"face_share":1,"premiums_multiple":1.1,"pays":"lesser"},{"to_month":12,"face_share":0.35,"premiums_multiple":1},{"to_month":24,"face_share":0.75,"premiums_multiple":1}]}`
	if got := e.out(); got != want {
		t.Errorf("three rows write %s\nwant %s", got, want)
	}
	rows, tail := e.limitedRows(h)
	if strings.Join(rows, ";") != "1–6|6|1/1.1/lesser;7–12|12|0.35/1/greater;13–24|24|0.75/1/greater" || !strings.Contains(tail, "25+") || !strings.Contains(tail, "Full face, with growth") {
		t.Errorf("the rows %q, tail %q", rows, tail)
	}
	var echo string
	e.js(`document.querySelector('#harness input[aria-label="Share of face, policy months 7 to 12"]').parentElement.querySelector("[data-pct-echo]").textContent`, &echo)
	if echo != "= 35%" {
		t.Errorf("the share's echo: %q", echo)
	}
	e.screenshot("limited_schedule")

	// Errors in place, nothing written.
	e.typeIn(`#harness input[aria-label="Through month, policy months from 7"]`, "5")
	if errs := e.rowErrors(h); len(errs) != 1 || !strings.Contains(errs[0], "not after the row above (month 6)") || e.out() != want {
		t.Errorf("a month before the row above: %q, writes %s", errs, e.out())
	}
	e.typeIn(`#harness input[aria-label="Through month, policy months from 7"]`, "")
	if errs := e.rowErrors(h); len(errs) != 1 || !strings.Contains(errs[0], "blank above the last row") || e.out() != want {
		t.Errorf("a blank month above the last: %q", errs)
	}
	e.typeIn(`#harness input[aria-label="Through month, policy months from 7"]`, "12")
	e.typeIn(`#harness input[aria-label="Premiums paid ×, policy months 1 to 6"]`, "0")
	if errs := e.rowErrors(h); len(errs) != 1 || !strings.Contains(errs[0], "Lesser with a multiple of 0") {
		t.Errorf("Lesser with a multiple of 0: %q", errs)
	}
	e.typeIn(`#harness input[aria-label="Premiums paid ×, policy months 1 to 6"]`, "1.1")
	if errs := e.rowErrors(h); len(errs) != 0 {
		t.Errorf("errors left: %q", errs)
	}
	// The last row's month blank: to the end of the policy.
	e.typeIn(`#harness input[aria-label="Through month, policy months from 13"]`, "")
	if rows, tail := e.limitedRows(h); tail != "" || !strings.HasPrefix(rows[2], "13+||") || !strings.HasSuffix(e.out(), `{"face_share":0.75,"premiums_multiple":1}]}`) {
		t.Errorf("an open last row: %q, tail %q, writes %s", rows, tail, e.out())
	}

	// A column of 24 shares pasted: 24 rows, each through its month, multiple 0.
	var col []string
	for m := 1; m <= 24; m++ {
		col = append(col, fmtShare(m))
	}
	e.js(`(() => { document.querySelector("#harness [data-paste]").click(); const i = document.querySelector('#harness input[aria-label="Schedule by policy month as a list"]');
		const d = new DataTransfer(); d.setData("text", `+jsonString(strings.Join(col, "\n"))+`);
		i.value = ""; i.focus(); i.dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true }));
		i.dispatchEvent(new Event("change")); return true; })()`, nil)
	rows, tail = e.limitedRows(h)
	if len(rows) != 24 || rows[0] != "1|1|0.033/0/greater" || rows[23] != "24|24|0.9/0/greater" || !strings.Contains(tail, "25+") {
		t.Errorf("24 pasted shares: %d rows %q, tail %q", len(rows), rows, tail)
	}
	if got := e.out(); !strings.HasPrefix(got, `{"periods":[{"to_month":1,"face_share":0.033},{"to_month":2,"face_share":0.066},`) {
		t.Errorf("the pasted schedule writes %s", got)
	}
	var scrolls bool
	e.js(`!!document.querySelector("#harness [data-scroll] .rangetable")`, &scrolls)
	if !scrolls {
		t.Error("24 rows do not scroll inside the cell")
	}
	e.screenshot("limited_schedule_pasted")

	// Fill from a common design.
	e.js(`(() => { const s = document.querySelector("#harness [data-fill-from]"); s.value = "greater"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	if got := e.out(); got != `{"periods":[{"face_share":1,"premiums_multiple":1}]}` {
		t.Errorf("Fill from writes %s", got)
	}
	e.segIn(h, "Share of face applies to", "Face at issue")
	e.segIn(h, "Accidental deaths", "Pay the full face while the benefit is limited")
	if got := e.out(); got != `{"periods":[{"face_share":1,"premiums_multiple":1}],"face":"initial","accidental_deaths":"full_face"}` {
		t.Errorf("the face and accidental deaths write %s", got)
	}
	var help string
	e.js(`document.querySelector("#harness [data-accidental-help]").textContent`, &help)
	if !strings.Contains(help, "Share of deaths that are accidental") {
		t.Errorf("accidental deaths' help: %q", help)
	}
	e.clickSel(h + " [data-remove-schedule]")
	if got := e.out(); got != `"none"` {
		t.Errorf("Remove the schedule writes %s", got)
	}
	e.noErrors("limited schedule editor")
}

// fmtShare is month m's share of SPEC_L2's share of face by month: 3.3%
// a month to 40.0% in month 12, then 44.1% to 90.0% in month 24, as
// decimals ("0.033").
func fmtShare(m int) string {
	shares := []string{"0.033", "0.066", "0.1", "0.133", "0.166", "0.2", "0.233", "0.266", "0.3", "0.333", "0.366", "0.4",
		"0.441", "0.482", "0.523", "0.564", "0.605", "0.646", "0.687", "0.728", "0.769", "0.81", "0.85", "0.9"}
	return shares[m-1]
}

// The product page, end to end: premiums paid to date is read on
// Premiums, a muted row on the In-force file page when the file has none; the Limited death
// benefit's master switch on its sub-page of Product features draws its inputs
// (Full face from issue); varied by plan, MP3 takes the premium refund then
// share of face (three rows, Lesser on the first); saved, the file holds
// the block as SPEC_L2 writes it; accidental deaths on, the share of
// deaths that are accidental appears under Mortality › Accidental deaths,
// the save refused
// until entered; a 24-line column
// pasted for MP5 is 24 rows; the search finds the chunk; the product runs.
func TestLimitedDeathBenefit(t *testing.T) {
	e := newEnvWith(t, limitedProjection)
	file := withoutLimited(t, e.td)
	e.open("/product/pnl/policies/inforce")
	const fld = `[id="field-limited_death_benefit"]`
	var has bool
	// Premiums paid to date (SPEC_L1) is read on Current balances (CB1): not in
	// this file, so the In-force file page does not list it (UI02_3a).
	e.wait(`!!document.getElementById("identity-grid")`)
	if r := e.sourceRows()["premiums_paid"]; r.Section != "" {
		t.Errorf("premiums paid to date is listed on the In-force file page: %+v", r)
	}
	if n, _ := e.stillNeeded(); n != 0 {
		e.t.Errorf("%d inputs listed as still needed, want none (UI02_2a)", n)
	}
	e.toSection("features/limited_death_benefit")
	if e.js(`document.querySelector("#feature-limited_death_benefit input").checked`, &has); has {
		t.Error("the limited death benefit is on before it is switched on")
	}
	e.clickSel("#feature-limited_death_benefit .switch")
	e.wait(`!!document.querySelector('` + fld + ` [data-limited]')`)
	var full string
	e.js(`document.querySelector('`+fld+` [data-full-face]').textContent`, &full)
	if full != "Full face from issue" {
		t.Errorf("the chunk opens on %q", full)
	}
	if e.js(`!!document.getElementById("field-accidental_death_share")`, &has); has {
		t.Error("the accidental share is drawn while no rule pays accidental deaths the full face")
	}

	// Vary by plan; MP3's schedule.
	e.js(tickDim+`('`+fld+`', "plan")`, nil)
	e.wait(`document.querySelectorAll('` + fld + ` table.rules [data-limited]').length > 2`)
	planRow := func(plan string) string {
		var ok bool
		e.js(`(() => { const r = [...document.querySelectorAll('`+fld+` table.rules tr')].find(r => { const k = r.querySelector("td select, td input"); return (k ? k.value : r.cells[0] && r.cells[0].textContent) === `+jsString(plan)+`; });
			document.querySelectorAll("[data-test-plan]").forEach(x => x.removeAttribute("data-test-plan")); if (!r) return false; r.dataset.testPlan = `+jsString(plan)+`; return true; })()`, &ok)
		if !ok {
			t.Fatalf("no row for plan %s", plan)
		}
		return `[data-test-plan="` + plan + `"]`
	}
	r := planRow("MP3")
	e.clickSel(r + " [data-add-schedule]")
	r = planRow("MP3")
	e.typeIn(r+` input[aria-label="Through month, policy months from 1"]`, "6")
	e.typeIn(r+` input[aria-label="Share of face, policy months 1 to 6"]`, "1")
	e.typeIn(r+` input[aria-label="Premiums paid ×, policy months 1 to 6"]`, "1.1")
	e.segIn(r, "Pays the, policy months 1 to 6", "Lesser")
	e.click(r+" .rfoot", "+ Add a row")
	e.typeIn(r+` input[aria-label="Through month, policy months from 7"]`, "12")
	e.typeIn(r+` input[aria-label="Share of face, policy months 7 to 12"]`, "0.35")
	e.typeIn(r+` input[aria-label="Premiums paid ×, policy months 7 to 12"]`, "1")
	e.segIn(r, "Pays the, policy months 7 to 12", "Greater")
	e.click(r+" .rfoot", "+ Add a row")
	e.typeIn(r+` input[aria-label="Share of face, policy months 13 to 24"]`, "0.75")
	e.wait(`/For plan MP3: in policy months 1 to 6 a death pays the lesser of 1.1 times the premiums paid and 100% of the face; in months 7 to 12, the greater of the premiums paid and 35% of the face; in months 13 to 24, the greater of the premiums paid and 75% of the face. From month 25, the full face./.test(document.querySelector('[data-readback-for="limited_death_benefit"]').textContent)`)
	e.js(`(document.querySelector('`+r+`').scrollIntoView({block: "center"}), true)`, nil)
	e.screenshot("limited_by_plan")
	if !e.saveSetup() {
		t.Fatal("not saved")
	}
	text, _ := os.ReadFile(file)
	if !strings.Contains(string(text), "\n  - {plan: MP3, value: {periods: [{to_month: 6, face_share: 1, premiums_multiple: 1.1, pays: lesser}, {to_month: 12, face_share: 0.35, premiums_multiple: 1}, {to_month: 24, face_share: 0.75, premiums_multiple: 1}]}}\n") ||
		!strings.Contains(string(text), "\n  - {value: none}\n") {
		t.Errorf("saved:\n%s", text)
	}

	// Accidental deaths the full face: the share appears under Mortality.
	r = planRow("MP3")
	e.segIn(r, "Accidental deaths", "Pay the full face while the benefit is limited")
	e.toSection("mortality")
	e.wait(`!!document.querySelector('[id="field-accidental_death_share"]')`)
	var block string
	e.js(`(() => { const g = document.getElementById("field-accidental_death_share").closest(".kgroup"); return g ? g.dataset.block : ""; })()`, &block)
	if block != "Accidental deaths" {
		t.Errorf("the accidental share is under %q", block)
	}
	// The save writes the file (SPEC_E2c); left blank, the share is none (no
	// death is accidental, UI02_2a): "Before this product can run" does not
	// list it.
	e.saveSetup()
	e.wait(`!!document.querySelector("#readiness")`)
	var ready string
	e.js(`(async () => { await new Promise(r => setTimeout(r, 400)); return document.getElementById("readiness").textContent; })()`, &ready)
	if strings.Contains(ready, "Share of deaths that are accidental") {
		t.Errorf("saved listing the accidental share: %q", ready)
	}
	e.click(`[id="field-accidental_death_share"]`, "+ Add a range")
	e.typeIn(`[id="field-accidental_death_share"] input[aria-label="Share, ages 0 on"]`, "0.05")
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("entered, still needed %d, want none", n)
	}

	// A 24-line column pasted for MP5: 24 rows.
	e.toSection("features/limited_death_benefit")
	r = planRow("MP5")
	e.clickSel(r + " [data-add-schedule]")
	r = planRow("MP5")
	var col []string
	for m := 1; m <= 24; m++ {
		col = append(col, fmtShare(m))
	}
	e.js(`(() => { const w = document.querySelector('`+r+`'); w.querySelector("[data-paste]").click(); const i = w.querySelector('input[aria-label="Schedule by policy month as a list"]');
		const d = new DataTransfer(); d.setData("text", `+jsonString(strings.Join(col, "\n"))+`);
		i.value = ""; i.focus(); i.dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true }));
		i.dispatchEvent(new Event("change")); return true; })()`, nil)
	if rows, _ := e.limitedRows(r); len(rows) != 24 {
		t.Errorf("MP5's pasted schedule: %d rows %q", len(rows), rows)
	}
	if !e.saveSetup() {
		t.Fatal("not saved")
	}
	text, _ = os.ReadFile(file)
	for _, w := range []string{"{plan: MP3, value: {accidental_deaths: full_face, periods: [{to_month: 6,",
		"{plan: MP5, value: {periods: [{to_month: 1, face_share: 0.033}, {to_month: 2, face_share: 0.066},",
		"{to_month: 24, face_share: 0.9}]}}", "accidental_death_share: [{share: 0.05}]"} {
		if !strings.Contains(string(text), w) {
			t.Errorf("want %q in\n%s", w, text)
		}
	}

	// The searches find the chunk by its terms: the magnifier, and the rail.
	for _, q := range []string{"graded", "guaranteed issue", "return of premium", "accidental", "limited"} {
		e.searchFor(q)
		var found bool
		e.js(`[...document.querySelectorAll(".gsgroup[data-menu=liabilities] .gsrow .gstitle")].some(t => t.textContent === "Limited death benefit")`, &found)
		if !found {
			var titles []string
			e.js(`[...document.querySelectorAll(".gsrow .gstitle")].map(t => t.textContent)`, &titles)
			t.Errorf("the magnifier on %q finds %q", q, titles)
		}
	}
	e.open("/product/pnl")
	e.wait(`!!document.getElementById("search")`)
	var rail int
	e.js(`(async () => { const s = document.getElementById("search"); s.value = "guaranteed issue"; s.dispatchEvent(new Event("input")); await new Promise(r => setTimeout(r, 400));
		return document.querySelectorAll('`+fld+`').length; })()`, &rail)
	if rail != 1 {
		t.Errorf("the rail search for guaranteed issue shows the chunk %d times", rail)
	}

	e.runFromPage(filepath.Join(filepath.Dir(e.td), "out"))
	e.noErrors("limited death benefit")
}

// A file whose limited death benefit pays accidental deaths the full face
// without the share of deaths that are accidental: blank, no death is
// accidental (UI02_2a); the page does not list it, and the run check
// passes it.
func TestAccidentalShareBlocksRun(t *testing.T) {
	e := newEnvWith(t, limitedProjection)
	file := withoutLimited(t, e.td)
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, append(raw, []byte("\nlimited_death_benefit:\n  - {plan: MP3, value: {accidental_deaths: full_face, periods: [{to_month: 24, face_share: 0.5}]}}\n  - {value: none}\n")...), 0o644)
	e.open("/product/pnl/mortality")
	e.wait(`!!document.querySelector('[id="field-accidental_death_share"]')`)
	e.noRequiredTags("a missing accidental share")
	e.wait(`!!document.getElementById("readiness")`)
	var ready string
	e.js(`(async () => { await new Promise(r => setTimeout(r, 400)); return document.getElementById("readiness").textContent; })()`, &ready)
	if strings.Contains(ready, "Share of deaths that are accidental") {
		t.Errorf("the page lists the blank accidental share: %q", ready)
	}
	var check string
	e.js(`(async () => { const { api } = await import("./api.js"); return JSON.stringify(await api.check({ path: `+jsString(filepath.Join(e.td, "e2e_run.yaml"))+` })); })()`, &check)
	if strings.Contains(check, "Share of deaths that are accidental") || strings.Contains(check, "still needs") {
		t.Errorf("the run check: %s", check)
	}
	e.noErrors("accidental share blocks the run")
}

// Its switch off turns the limited death benefit off and takes the block
// out of the file (asking first while it holds a schedule).
func TestLimitedDeathBenefitOff(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("preneed", "p1")
	e.toSection("features/limited_death_benefit")
	e.clickSel("#feature-limited_death_benefit .switch")
	e.wait(`!!document.querySelector('[data-limited]')`)
	e.clickSel(`[data-add-schedule]`)
	e.clickSel("#feature-limited_death_benefit .switch")
	if text := e.dialogText(); !strings.Contains(text, "Turn off Limited death benefit?") {
		t.Errorf("the confirmation: %q", text)
	}
	e.click("dialog .dfoot", "Turn off")
	e.wait(`!document.querySelector("[data-limited]")`)
	if !e.saveSetup() {
		t.Fatal("not saved")
	}
	text, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_p1.yaml"))
	if regexp.MustCompile(`(?m)^limited_death_benefit:`).Match(text) {
		t.Errorf("the block is still in the file:\n%s", text)
	}
	e.noErrors("limited death benefit off")
}
