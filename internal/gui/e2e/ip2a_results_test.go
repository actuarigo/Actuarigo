//go:build e2e

package e2e

import (
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// ifrs17Close makes the close of date on the ifrs17 valuation (the page's
// New close…, through its API).
func (e *env) ifrs17Close(date string) {
	e.t.Helper()
	var made string
	e.js(`(async () => { const t = new URLSearchParams(location.search).get("t") || "";
		const r = await fetch("/api/valuation/close?name=ifrs17", {method: "POST", headers: {"X-Token": t, "Content-Type": "application/json"}, body: JSON.stringify({date: "`+date+`"})});
		return r.ok ? "" : await r.text(); })()`, &made)
	if made != "" {
		e.t.Fatalf("the %s close: %s", date, made)
	}
}

// ifrs17Run runs the ifrs17 valuation's current close from Results and
// waits for its roll-forward.
func (e *env) ifrs17Run() {
	e.t.Helper()
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.open("/valuation/ifrs17/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	var previous int
	e.js(`Number(document.getElementById("runpanel-bar")?.dataset.seq || "0")`, &previous)
	e.clickSel("#valuation-run")
	e.waitRun(`Number(document.getElementById("runpanel-bar")?.dataset.seq) > ` + strconv.Itoa(previous) +
		` && !!document.querySelector('#runpanel [data-state="done"]') && !!document.querySelector("[data-results-rollforward]")`)
}

// ifrs17Pick opens the dropdown sel and chooses its entry labeled label
// (typed into the search box first, where the dropdown has one).
func (e *env) ifrs17Pick(sel, label string, search bool) {
	e.t.Helper()
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	e.clickSel(sel)
	e.wait(`!!document.querySelector(".kmenu")`)
	if search {
		e.typeIn(".kmenu .kmsearch", label)
	}
	pick := `[...document.querySelectorAll(".kmenu button[data-value]:not([hidden])")].find(b => b.querySelector(".kml").textContent.trim() === ` + jsString(label) + `)`
	e.wait(`!!` + pick)
	e.act(`(() => { ` + pick + `.click(); return true; })()`)
}

// ifrs17Chosen is the choice Results shows (the server's query) and the
// cohort's.
func (e *env) ifrs17Chosen() (url.Values, url.Values) {
	e.t.Helper()
	var got struct{ For, Cohort string }
	e.js(`(() => { const d = document.querySelector("[data-results-for]"); return d ? {For: d.dataset.resultsFor, Cohort: d.dataset.resultsCohort} : {}; })()`, &got)
	f, _ := url.ParseQuery(got.For)
	c, _ := url.ParseQuery(got.Cohort)
	return f, c
}

// IP2a §7 in the browser, the mixed fixture (block deal_t's cohorts by
// whole block): the first close run from Results and signed off, a second
// close run with no actuals file. Results shows the entity; a block
// chosen, then a cohort through the second dropdown's search; Back returns
// to the block; a treaty chosen; the earlier close chosen, the choice
// holds; the note's link goes to Actuals. With VP_SHOTS set, the four
// pages are captured beside their mockups' names.
func TestIP2aResults(t *testing.T) {
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", usWalkRun("ifrs17"), func(td string) {
		file := filepath.Join(td, "reporting", "ifrs17", "valuations", "ifrs17.yaml")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		next := strings.Replace(string(raw), "ifrs17:\n  lines:", "ifrs17:\n  blocks:\n    deal_t: {cohorts_by: whole_block}\n  lines:", 1)
		if next == string(raw) {
			t.Fatal("the fixture's valuation file changed")
		}
		if err := os.WriteFile(file, []byte(next), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.ifrs17Close("2026-01-31")
	e.ifrs17Run()
	var signed string
	e.js(`(async () => { const t = new URLSearchParams(location.search).get("t") || "";
		const r = await fetch("/api/reporting/periods/2026-01-31/sign?valuation=ifrs17", {method: "POST", headers: {"X-Token": t, "Content-Type": "application/json"}, body: JSON.stringify({by: "Z. Tester"})});
		return r.ok ? "" : await r.text(); })()`, &signed)
	if signed != "" {
		t.Fatalf("signing the first close: %s", signed)
	}
	e.ifrs17Close("2026-04-30")
	e.ifrs17Run()

	// The entity, and the note: no actuals file, linking to Actuals.
	if f, _ := e.ifrs17Chosen(); f.Get("entity") != "ifrs_co" || f.Get("block") != "" {
		t.Errorf("Results at first: %v", f)
	}
	var link string
	e.js(`(() => { const a = [...document.querySelectorAll("#main a")].find(a => a.textContent.includes("Actuals")); return a ? a.getAttribute("href") : ""; })()`, &link)
	if link != "#/valuation/ifrs17/actuals" {
		t.Errorf("the note's link: %q", link)
	}
	var note string
	e.js(`document.getElementById("main").textContent`, &note)
	if !strings.Contains(note, "This close has no actuals file, so the cash flows of the period are taken as expected.") {
		t.Errorf("no note on the missing actuals file")
	}
	var head []string
	e.js(`[...document.querySelectorAll("[data-results-rollforward] th[scope=col]")].map(x => x.textContent.trim()).filter(Boolean)`, &head)
	if strings.Join(head, "|") != "Step|Present value of future cash flows|Risk adjustment|Contractual service margin|Total" {
		t.Errorf("the roll-forward's columns: %v", head)
	}
	valuationRuleCheck(e, "IFRS 17 Results, the entity")
	e.vpShot("ip2a_results")
	e.clickSel("#results-for")
	e.wait(`!!document.querySelector(".kmenu")`)
	e.vpShot("ip2a_results_for_open")
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)

	// A block, then a cohort through the search; Back returns to the block.
	e.ifrs17Pick("#results-for", "general", false)
	e.wait(`!!document.getElementById("results-cohort")`)
	if f, c := e.ifrs17Chosen(); f.Get("block") != "general" || c.Get("cohort") != "" {
		t.Fatalf("general chosen: %v %v", f, c)
	}
	if !strings.Contains(e.hash(), "block=general") {
		t.Errorf("the address: %s", e.hash())
	}
	e.clickSel("#results-cohort")
	e.wait(`!!document.querySelector(".kmenu .kmsearch")`)
	e.vpShot("ip2a_results_cohorts_by_product")
	var cohorts []string
	e.js(`[...document.querySelectorAll(".kmenu button[data-value] .kml")].map(x => x.textContent.trim())`, &cohorts)
	if len(cohorts) < 2 || cohorts[0] != "All cohorts" {
		t.Fatalf("general's cohorts: %v", cohorts)
	}
	cohort := cohorts[1]
	e.ifrs17Pick("#results-cohort", cohort, true)
	e.wait(`document.querySelector("[data-results-for]")?.dataset.resultsCohort.includes("cohort=")`)
	if _, c := e.ifrs17Chosen(); c.Get("cohort") != cohort {
		t.Errorf("the cohort chosen: %v, want %q", c, cohort)
	}
	e.act(`(() => { history.back(); return true; })()`)
	e.wait(`(() => { const d = document.querySelector("[data-results-for]"); return d && d.dataset.resultsCohort.indexOf("cohort=") < 0 && d.dataset.resultsFor.includes("block=general"); })()`)

	// The block by whole block: its cohorts' labels.
	e.ifrs17Pick("#results-for", "deal_t", false)
	e.wait(`(document.querySelector("[data-results-for]")?.dataset.resultsFor || "").includes("block=deal_t")`)
	e.clickSel("#results-cohort")
	e.wait(`!!document.querySelector(".kmenu .kmsearch")`)
	e.vpShot("ip2a_results_cohorts_whole_block")
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)

	// A treaty: its own heading.
	e.ifrs17Pick("#results-for", "coins_term_50", false)
	e.wait(`(document.querySelector("[data-results-for]")?.dataset.resultsFor || "").includes("treaty=coins_term_50")`)
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if !strings.Contains(text, "Reinsurance held for remaining coverage, from the prior close to this one") || !strings.Contains(text, "Reinsurance result") {
		t.Errorf("the treaty's Results: %.300s", text)
	}
	if e.has("#results-cohort") {
		t.Error("a treaty with a cohort dropdown")
	}
	valuationRuleCheck(e, "IFRS 17 Results, a treaty")

	// The earlier close chosen: the choice holds.
	e.ifrs17Pick("#results-for", "general", false)
	e.wait(`(document.querySelector("[data-results-for]")?.dataset.resultsFor || "").includes("block=general")`)
	e.clickSel(`[data-close="2026-01-31"]`)
	e.wait(`location.hash.includes("close=2026-01-31")`)
	e.wait(`(document.querySelector("[data-results-for]")?.dataset.resultsFor || "").includes("block=general")`)
	e.noErrors("IFRS 17 Results")
}

// hash is the page's address after #.
func (e *env) hash() string {
	var h string
	e.js(`location.hash`, &h)
	return h
}
