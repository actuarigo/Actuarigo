//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// ip2cRun runs the IFRS 17 valuation from its Results page and waits for
// the run's end (the run's status counting one more run, not running): its
// log, the close's information lines among them, and its error.
func ip2cRun(e *env) (log, failed string) {
	e.t.Helper()
	e.open("/valuation/ifrs17/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	var seq float64
	e.js(`(async () => { const { api } = await import("./api.js"); return (await api.runStatus(0)).seq || 0; })()`, &seq)
	e.clickSel("#valuation-run")
	var st struct {
		Done       bool
		Log, Error string
	}
	e.js(`(async () => { const { api } = await import("./api.js"); for (let i = 0; i < 1800; i++) { const s = await api.runStatus(0);
		if ((s.seq || 0) > `+strconv.FormatFloat(seq, 'f', -1, 64)+` && !s.running) return { Done: true, Log: s.log, Error: s.error || "" };
		await new Promise((r) => setTimeout(r, 100)); } return { Done: false }; })()`, &st)
	if !st.Done {
		e.t.Fatal("the valuation's run did not end in three minutes")
	}
	return st.Log, st.Error
}

// ip2cCohorts is the count of the close's cohorts on Covered business for
// a block of the mixed fixture's entity, and its link.
func ip2cCohorts(e *env, block string) (int, string) {
	e.t.Helper()
	e.open("/valuation/ifrs17/covered")
	e.wait(`!!document.querySelector('[data-choice-table] [data-row="` + block + `"]')`)
	var cell struct{ Text, Href string }
	e.js(`(() => { const td = document.querySelector('[data-choice-table] [data-row="`+block+`"]').children[3]; const a = td.querySelector("a"); return { Text: td.textContent, Href: a ? a.getAttribute("href") : "" }; })()`, &cell)
	n, _ := strconv.Atoi(strings.Fields(cell.Text + " x")[0])
	return n, cell.Href
}

// ip2cMeasured waits for Covered business to show the close's counts.
func ip2cMeasured(e *env) {
	e.t.Helper()
	e.open("/valuation/ifrs17/covered")
	e.wait(`!!document.querySelector('[data-choice-table] [data-row="general"]') && document.querySelector('[data-choice-table] [data-row="general"]').children[3].textContent !== "—"`)
}

// IP2c §1, §2, §3 in the browser on the mixed IFRS 17 fixture: Covered
// business's cohorts table (dashes before the run, the close's counts
// after, opening Cohorts on the block); Whole block chosen and saved, the
// file holds the key, the quiet line says it applies from the next run,
// and the run measures fewer cohorts for the block. Actuals: no file, the
// one line; a template saved to a folder and its rows; a file chosen on
// the file row, saved, the table fills, and the run's information no
// longer says no actual premiums were given; taken off, the line returns;
// a file named and then gone stops the run with its name. The opening
// group shows while the first close is the only one.
func TestIP2cCoveredAndActuals(t *testing.T) {
	e := newReportingFixtureEnv(t, "ifrs17")
	dir := filepath.Join(e.td, "reporting", "ifrs17")
	file := filepath.Join(dir, "valuations", "ifrs17.yaml")
	read := func() string { raw, _ := os.ReadFile(file); return string(raw) }

	// Covered business, never run: the blocks in Structure's order, their
	// product types, Product type chosen, dashes.
	e.open("/valuation/ifrs17/covered")
	e.wait(`!!document.querySelector('[data-choice-table] [data-row="deal_t"]')`)
	var table struct {
		Heading string
		Head    []string
		Lines   [][]string
		Choice  []string
		Small   string
	}
	readTable := func() {
		e.js(`(() => { const t = document.querySelector("[data-choice-table]"); const g = t.closest("[data-group]");
			return { Heading: g ? g.dataset.group : "", Head: [...t.querySelectorAll("thead th")].map((x) => x.textContent),
				Lines: [...t.querySelectorAll("tbody tr")].map((r) => [...r.children].map((c) => c.textContent)),
				Choice: [...t.querySelectorAll("tbody select")].map((s) => s.value),
				Small: g ? g.querySelector(".formula").textContent : "" }; })()`, &table)
	}
	readTable()
	if !strings.HasSuffix(table.Heading, " · cohorts") {
		t.Errorf("the group: %q", table.Heading)
	}
	if strings.Join(table.Head[:4], "|") != "Block|Product types in it|Cohorts by|Cohorts at this close" || len(table.Lines) != 2 ||
		table.Lines[0][0] != "general" || table.Lines[1][0] != "deal_t" || table.Lines[0][3] != "—" || strings.Join(table.Choice, "|") != "product_type|product_type" {
		t.Fatalf("never run: %+v", table)
	}
	if !strings.HasPrefix(table.Small, "A cohort carries one contractual service margin.") {
		t.Errorf("the line above: %q", table.Small)
	}
	e.noErrors("Covered business, never run")

	// Actuals, never run and no file: the file row blank, the one line,
	// the opening group (no close yet).
	e.open("/valuation/ifrs17/actuals")
	e.wait(`!!document.querySelector('[data-file-row="close:actuals"]') && !!document.querySelector('[data-amounts-empty]')`)
	var page struct{ Text, Subtitle string }
	readPage := func() {
		e.js(`({ Text: document.querySelector("main, #main, body").textContent, Subtitle: (document.querySelector("[data-subtitle]") || {}).textContent || "" })`, &page)
	}
	readPage()
	if !strings.Contains(page.Subtitle, "The cash received and paid in the period ending 2026-01-31. A new close starts with none.") ||
		!strings.Contains(page.Text, "Opening at the first close") || !strings.Contains(page.Text, "Contracts already in force") {
		t.Errorf("Actuals with no close: %q / %.600q", page.Subtitle, page.Text)
	}

	// A template saved to a folder of its own.
	out := filepath.Join(filepath.Dir(e.td), "templates")
	os.MkdirAll(out, 0o755)
	e.clickSel(`[data-save-file="text:actuals_template"]`)
	e.wait(`!!document.querySelector("dialog [data-pick-name]")`)
	var offered string
	e.js(`document.querySelector("dialog [data-pick-name]").value`, &offered)
	if offered != "actuals_2026-01-31.csv" {
		t.Errorf("the name offered: %q", offered)
	}
	e.pickFolder(out)
	e.wait(`(document.querySelector("[data-saved-file]") || {}).textContent?.includes("Saved actuals_2026-01-31.csv")`)
	tmpl, err := os.ReadFile(filepath.Join(out, "actuals_2026-01-31.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, l := range strings.Split(string(tmpl), "\n") {
		if l != "" && !strings.HasPrefix(l, "#") {
			rows = append(rows, l)
		}
	}
	if len(rows) != 1+4*6 || rows[0] != "line,cohort,item,amount" || rows[1] != "term,,premiums," || rows[24] != "term_coins,,outstanding_claims," {
		t.Errorf("the template's rows: %q", rows)
	}
	e.noErrors("the template")

	// The first run: counts, the link to Cohorts, the information says no
	// actual premiums were given.
	if log, failed := ip2cRun(e); failed != "" || !strings.Contains(log, "no actual premiums are given") {
		t.Errorf("the run with no actuals (%s):\n%s", failed, log)
	}
	ip2cMeasured(e)
	before, href := ip2cCohorts(e, "general")
	if before < 2 || href != "#/valuation/ifrs17/cohorts?block=general&entity=ifrs_co" {
		t.Errorf("after the run: %d cohorts, %q", before, href)
	}
	e.vpShot("ip2c_covered_business")

	// Whole block for general: saved as the key, the quiet line, the next
	// run's fewer cohorts.
	e.typeIn(`[data-choice-table] [data-row="general"] select`, "whole_block")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if !strings.Contains(read(), "cohorts_by: whole_block") {
		t.Fatalf("the valuation file:\n%s", read())
	}
	e.wait(`(document.querySelector("[data-choice-foot]") || {}).textContent === ` + jsString("A change to \"Cohorts by\" applies to contracts first recognized from the next run on; the contracts already in a cohort keep it."))
	if _, failed := ip2cRun(e); failed != "" {
		t.Fatalf("the run on Whole block: %s", failed)
	}
	e.open("/valuation/ifrs17/covered")
	e.wait(`!!document.querySelector('[data-choice-table] [data-row="general"]') && !document.querySelector('[data-choice-table] [data-row="general"]').children[3].textContent.startsWith(` + jsString(strconv.Itoa(before)+" ") + `)`)
	after, _ := ip2cCohorts(e, "general")
	if after >= before || after < 1 {
		t.Errorf("Whole block: %d cohorts, %d before", after, before)
	}
	e.noErrors("Covered business, Whole block")
	// The count opens Cohorts (IP2b) on the block: its cohorts only, as many
	// as the count says, each by whole block (its label a year, no product).
	e.clickSel(`[data-choice-table] [data-row="general"] td a`)
	e.wait(`location.hash.includes("/cohorts?") && document.querySelector("[data-cohorts]")?.dataset.cohorts === "block=general&entity=ifrs_co" && !!document.querySelector("[data-cohorts] tr[data-name]")`)
	var shown []string
	e.js(`[...document.querySelectorAll('[data-cohorts] tr[data-line="block"]')].map((r) => r.querySelector(".kr-label").textContent)`, &shown)
	if len(shown) != after {
		t.Errorf("Cohorts on general: %q, the count %d", shown, after)
	}
	for _, c := range shown {
		if strings.Contains(c, "Term life") || strings.Contains(c, "Whole life") {
			t.Errorf("Cohorts on general after Whole block: %q", shown)
			break
		}
	}
	e.noErrors("Cohorts from Covered business")

	// An actuals file: premiums for every product, chosen on the file row.
	actuals := filepath.Join(dir, "actuals_q1.csv")
	os.WriteFile(actuals, []byte("line,item,amount\nterm,premiums,1000\nwl,premiums,2000\nspia,premiums,3000\nterm_coins,premiums,400\nterm,claims,50\n"), 0o644)
	e.open("/valuation/ifrs17/actuals")
	e.wait(`!!document.querySelector('[data-file-row="close:actuals"]')`)
	e.clickSel(`[data-file-row="close:actuals"]`)
	e.wait(`!!document.querySelector('[data-menu="file"] button[data-value=pick]')`)
	e.clickSel(`[data-menu="file"] button[data-value=pick]`)
	e.pickPath(actuals)
	e.wait(`document.querySelector('[data-file-row="close:actuals"]').textContent.includes("actuals_q1.csv")`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !!document.querySelector("[data-amounts]")`)
	if !strings.Contains(read(), "actuals: ../actuals_q1.csv") {
		t.Fatalf("the valuation file:\n%s", read())
	}
	var given [][]string
	e.js(`[...document.querySelectorAll("[data-amounts] tbody tr")].map((r) => [...r.children].map((c) => c.textContent))`, &given)
	// deal_t holds one product: its line first, with no heading; general's
	// three under its heading.
	if len(given) != 5 || len(given[0]) < 2 || given[0][1] != "term_coins" || given[1][0] != "general" {
		t.Fatalf("what the file gives: %q", given)
	}
	var term []string
	for _, r := range given {
		if len(r) > 1 && r[1] == "term" {
			term = r
		}
	}
	if len(term) != 8 || !strings.HasPrefix(term[2], "1,000") || !strings.HasPrefix(term[3], "50") || term[4] != "—" || term[7] != "—" {
		t.Errorf("term's line: %q", term)
	}
	e.vpShot("ip2c_actuals")
	e.noErrors("Actuals, a file chosen")
	if log, failed := ip2cRun(e); failed != "" || strings.Contains(log, "no actual premiums are given") {
		t.Errorf("the run with actuals still says none were given (%s):\n%s", failed, log)
	}

	// Taken off: the one line again, and the run says so again.
	e.open("/valuation/ifrs17/actuals")
	e.wait(`!!document.querySelector('[data-file-row="close:actuals"]')`)
	e.clickSel(`[data-file-row="close:actuals"]`)
	e.wait(`!!document.querySelector('[data-menu="file"] button[data-value=""]')`)
	e.clickSel(`[data-menu="file"] button[data-value=""]`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !!document.querySelector("[data-amounts-empty]")`)
	if strings.Contains(read(), "actuals_q1.csv") {
		t.Fatalf("taken off, the valuation file:\n%s", read())
	}
	if log, failed := ip2cRun(e); failed != "" || !strings.Contains(log, "no actual premiums are given") {
		t.Errorf("the run with the file taken off (%s):\n%s", failed, log)
	}

	// The next close (the first signed off): no actuals file, and Results'
	// note (IP2a) that the cash flows were taken as expected opens Actuals,
	// blank for the new close.
	var signed string
	e.js(`(async () => { const t = new URLSearchParams(location.search).get("t") || "";
		const r = await fetch("/api/reporting/periods/2026-01-31/sign?valuation=ifrs17", {method: "POST", headers: {"X-Token": t, "Content-Type": "application/json"}, body: JSON.stringify({by: "Z. Tester"})});
		return r.ok ? "" : await r.text(); })()`, &signed)
	if signed != "" {
		t.Fatalf("signing the first close: %s", signed)
	}
	e.ifrs17Close("2026-04-30")
	e.ifrs17Run()
	e.wait(`!!document.querySelector('#main a[href="#/valuation/ifrs17/actuals"]')`)
	e.clickSel(`#main a[href="#/valuation/ifrs17/actuals"]`)
	e.wait(`location.hash === "#/valuation/ifrs17/actuals" && !!document.querySelector('[data-file-row="close:actuals"]') && !!document.querySelector("[data-amounts-empty]") && /2026-04-30/.test(document.querySelector("[data-subtitle]").textContent)`)
	e.noErrors("Actuals from Results' note")

	// At this close, Results' no-actuals note (IP2a): a file chosen and
	// run, the note is gone; taken off and run, it is back.
	const noActuals = "This close has no actuals file, so the cash flows of the period are taken as expected."
	resultsSay := func() string {
		var text string
		e.js(`document.getElementById("main").textContent`, &text)
		return text
	}
	e.open("/valuation/ifrs17/results")
	e.wait(`!!document.querySelector("[data-results-rollforward]")`)
	if !strings.Contains(resultsSay(), noActuals) {
		t.Errorf("Results at the next close with no file: no note")
	}
	e.open("/valuation/ifrs17/actuals")
	e.wait(`!!document.querySelector('[data-file-row="close:actuals"]')`)
	e.clickSel(`[data-file-row="close:actuals"]`)
	e.wait(`!!document.querySelector('[data-menu="file"] button[data-value=pick]')`)
	e.clickSel(`[data-menu="file"] button[data-value=pick]`)
	e.pickPath(actuals)
	e.wait(`document.querySelector('[data-file-row="close:actuals"]').textContent.includes("actuals_q1.csv")`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !!document.querySelector("[data-amounts]")`)
	e.ifrs17Run()
	if text := resultsSay(); strings.Contains(text, noActuals) || strings.Contains(text, "Actuals ›") {
		t.Errorf("Results with a file still has the note")
	}
	e.open("/valuation/ifrs17/actuals")
	e.wait(`!!document.querySelector('[data-file-row="close:actuals"]')`)
	e.clickSel(`[data-file-row="close:actuals"]`)
	e.wait(`!!document.querySelector('[data-menu="file"] button[data-value=""]')`)
	e.clickSel(`[data-menu="file"] button[data-value=""]`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !!document.querySelector("[data-amounts-empty]")`)
	e.ifrs17Run()
	if !strings.Contains(resultsSay(), noActuals) {
		t.Errorf("Results with the file taken off: no note")
	}

	// Named and then gone: the run stops with its name.
	gone := filepath.Join(dir, "actuals_gone.csv")
	os.WriteFile(gone, []byte("line,item,amount\nterm,premiums,1\n"), 0o644)
	e.open("/valuation/ifrs17/actuals")
	e.wait(`!!document.querySelector('[data-file-row="close:actuals"]')`)
	e.clickSel(`[data-file-row="close:actuals"]`)
	e.wait(`!!document.querySelector('[data-menu="file"] button[data-value=pick]')`)
	e.clickSel(`[data-menu="file"] button[data-value=pick]`)
	e.pickPath(gone)
	e.wait(`document.querySelector('[data-file-row="close:actuals"]').textContent.includes("actuals_gone.csv")`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	os.Remove(gone)
	if _, failed := ip2cRun(e); !strings.Contains(failed, "actuals_gone.csv") {
		t.Errorf("the run with its actuals file gone: %q", failed)
	}
}
