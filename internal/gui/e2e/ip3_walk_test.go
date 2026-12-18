//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ip3Text is the main page's text.
func (e *env) ip3Text() string {
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	return text
}

// ip3Period is Results' result of the period as drawn: "name|amount".
func (e *env) ip3Period() []string {
	var lines []string
	e.js(`[...document.querySelectorAll("[data-period]")].map((s) => s.dataset.period + "|" + s.textContent)`, &lines)
	return lines
}

// ip3Steps are the roll-forward's step names as drawn.
const ip3Steps = `[...document.querySelectorAll("[data-results-rollforward] tbody tr")].map((r) => r.querySelector(".kr-label")?.textContent || "")`

// ip3NoActuals is Results' quiet note for a close with no actuals file.
const ip3NoActuals = "This close has no actuals file, so the cash flows of the period are taken as expected."

// ip3RunResults runs the valuation's current close from Results' Run and
// waits for the roll-forward.
func (e *env) ip3RunResults(v string) {
	e.t.Helper()
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.open("/valuation/" + v + "/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	var previous int
	e.js(`Number(document.getElementById("runpanel-bar")?.dataset.seq || "0")`, &previous)
	e.clickSel("#valuation-run")
	e.waitRun(`Number(document.getElementById("runpanel-bar")?.dataset.seq) > ` + strconv.Itoa(previous) +
		` && !!document.querySelector('#runpanel [data-state="done"]')`)
	e.afterRun(`!!document.querySelector("[data-results-rollforward] tbody tr")`)
	e.wait(`!!document.querySelector("[data-results-rollforward] tbody tr")`)
	e.js(`(() => { const x = document.getElementById("runpanel-close"); if (x) x.click(); return true; })()`, nil)
}

// ip3SignOff signs the current close off from Results' foot.
func (e *env) ip3SignOff(v, date string) {
	e.t.Helper()
	e.open("/valuation/" + v + "/results")
	e.wait(`!!document.getElementById("results-sign")`)
	e.clickSel("#results-sign")
	e.wait(`!!document.querySelector("dialog[open] [data-sign-name]")`)
	e.typeIn(`dialog[open] [data-sign-name]`, "Z. Walker")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `.some((c) => c.startsWith("` + date + `|Signed off by Z. Walker on "))`)
}

// IP3 §1: the walk from nothing to a roll-forward, on a copy of the
// two-entity model with its valuations removed, doing only what a user
// does on the pages: New valuation (IFRS 17, the December entity);
// Covered business, one block by whole block; Scenarios and rates, the
// current discount curve typed on its table; Risk adjustment, two
// shocks; Run, Results shows the cohorts' opening and no note on actuals
// (a first close); Sign off…, New close…, the next curve, Run: the note
// that there is no actuals file; Actuals, the close's file chosen, Run:
// the note is gone and the result of the period changed; Results, a
// block, a cohort by search, a treaty; Cohorts narrowed to a block, a
// cohort opened; Disclosures' five tables for the entity; Sign off…,
// then Check. The in-force files of the second close are the model's
// new extract, copied in as a user's would be.
func TestIP3Walk(t *testing.T) {
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", "projection: "+ifrs17TwoDir+"/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		dir := filepath.Join(td, ifrs17TwoDir)
		base := filepath.Join(td, "reporting/ifrs17")
		for _, rel := range []string{"assumptions/term.yaml", "assumptions/wl.yaml", "assumptions/spia.yaml", "inforce/life_layout.yaml", "inforce/spia_layout.yaml",
			"reinsurance/coins_50.yaml"} {
			copyInto(t, filepath.Join(base, rel), filepath.Join(dir, rel))
		}
		proj := strings.Replace(ifrs17TwoProjection, "valuations:\n  - {name: dec_ifrs17, file: valuations/dec.yaml}\n  - {name: mar_ifrs17, file: valuations/mar.yaml}\n", "", 1)
		if proj == ifrs17TwoProjection {
			t.Fatal("the two-entity model's file changed")
		}
		if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(dir, "valuations")); err != nil {
			t.Fatal(err)
		}
	})
	const v = "walk"
	dir := filepath.Join(e.td, ifrs17TwoDir)

	// 1. Home › New valuation: IFRS 17, the December entity only.
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] #new-valuation-name')`)
	e.pick(`dialog[aria-label="New valuation"]`, "IFRS 17")
	e.wait(`!!document.querySelector('#new-valuation-entities input[data-entity="mar_co"]')`)
	e.act(`(() => { for (const b of document.querySelectorAll("#new-valuation-entities input[data-entity]")) { if (b.checked !== (b.dataset.entity === "dec_co")) b.click(); } return true; })()`)
	e.typeIn("#new-valuation-name", v)
	// PJ1a: New valuation offers no date; the dialog's date is typed.
	e.typeIn("#new-valuation-date", "2026-03-31")
	e.click("dialog", "Create")
	e.wait(`location.hash.startsWith("#/valuation/` + v + `/") && !!document.querySelector("#valuation-page")`)
	e.noErrors("New valuation")
	var rail []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map((a) => a.textContent.trim())`, &rail)
	for _, want := range []string{"Results", "Cohorts", "Disclosures", "Covered business", "Actuals", "Methodology", "Liabilities", "Risk adjustment", "Scenarios and rates"} {
		if !slices.Contains(rail, want) {
			t.Errorf("the rail has no %s: %v", want, rail)
		}
	}

	// 2. Covered business: the December entity's two blocks; dec_deal by
	// whole block.
	e.open("/valuation/" + v + "/covered")
	e.wait(`!!document.querySelector('[data-choice-table] [data-row="dec_deal"] select')`)
	var blocks []string
	e.js(`[...document.querySelectorAll("[data-choice-table] tbody tr")].map((r) => r.children[0].textContent)`, &blocks)
	if !slices.Equal(blocks, []string{"dec_life", "dec_deal"}) {
		t.Errorf("Covered business's blocks: %v", blocks)
	}
	e.typeIn(`[data-choice-table] [data-row="dec_deal"] select`, "whole_block")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && document.querySelector('[data-choice-table] [data-row="dec_deal"] select').value === "whole_block"`)
	e.vpShot("ip3_covered_business")
	valuationRuleCheck(e, "IP3 walk, Covered business")

	// 3. Scenarios and rates: the current discount curve, typed on its
	// table; the note that nothing is measured goes.
	e.open("/valuation/" + v + "/scenarios")
	e.wait(`!!document.querySelector('[data-section-note="scenarios"]')`)
	e.walkCurve(v, "current_curve", [][2]string{{"1y", "0.033"}, {"5y", "0.037"}, {"10y", "0.041"}, {"30y", "0.045"}})
	e.open("/valuation/" + v + "/scenarios")
	e.wait(`!!document.querySelector('[data-row="setting:current_curve"] input') && !document.querySelector('[data-section-note="scenarios"]')`)

	// 4. Risk adjustment: two shocks for the entity; the note goes.
	e.open("/valuation/" + v + "/risk")
	e.wait(`!!document.querySelector('[data-row="setting:ra_mortality_shock@dec_co"] input') && !!document.querySelector('[data-section-note="risk"]')`)
	e.typeIn(`[data-row="setting:ra_mortality_shock@dec_co"] input`, "0.1")
	e.typeIn(`[data-row="setting:ra_lapse_up_shock@dec_co"] input`, "0.25")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !document.querySelector('[data-section-note="risk"]')`)
	e.noErrors("Risk adjustment")

	// 5. Run: Results shows the cohorts' opening (a first close: started
	// fresh and recognized at this close), no note on actuals.
	e.ip3RunResults(v)
	var steps []string
	e.js(ip3Steps, &steps)
	if !slices.Contains(steps, "Cohorts started fresh at the first close") || !slices.Contains(steps, "Contracts initially recognized in the period") {
		t.Errorf("the first close's roll-forward: %v", steps)
	}
	if text := e.ip3Text(); strings.Contains(text, ip3NoActuals) {
		t.Error("a first close says it has no actuals file")
	}
	var ra string
	e.js(`(() => { const t = document.querySelector("[data-results-rollforward]"); const head = [...t.querySelectorAll("thead th")].map((x) => x.textContent.trim()).filter(Boolean);
		const i = head.indexOf("Risk adjustment"); const cells = [...t.querySelector('tr[data-line="total"]').querySelectorAll("td.kr-number")]; return i > 0 && cells[i - 1] ? cells[i - 1].dataset.value || "" : ""; })()`, &ra)
	if ra == "" || ra == "0" {
		t.Errorf("the risk adjustment at the close with two shocks: %q", ra)
	}
	valuationRuleCheck(e, "IP3 walk, Results at the first close")
	e.vpShot("ip3_results_first_close")

	// 6. Sign off…, New close…, the next close's curve, Run: the note that
	// there is no actuals file.
	e.ip3SignOff(v, "2026-03-31")
	for _, f := range []string{"term", "wl"} {
		copyInto(t, filepath.Join(dir, "inforce", "2026-06-30", f+".csv"), filepath.Join(dir, "inforce", f+".csv"))
	}
	e.open("/valuation/" + v + "/results")
	e.wait(`!!document.getElementById("results-new-close")`)
	e.clickSel("#results-new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	e.typeIn(`dialog[open] [data-close-input]`, "2026-06-30")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `.length === 2`)
	e.walkCurve(v, "current_curve", [][2]string{{"1y", "0.035"}, {"5y", "0.039"}, {"10y", "0.043"}, {"30y", "0.047"}})
	e.ip3RunResults(v)
	if text := e.ip3Text(); !strings.Contains(text, ip3NoActuals) {
		t.Errorf("the second close with no actuals file: no note")
	}
	before := e.ip3Period()
	if len(before) < 4 {
		t.Fatalf("the result of the period: %v", before)
	}

	// 7. Actuals: the close's file chosen on the page; Run: the note is
	// gone and the result of the period changed.
	e.open("/valuation/" + v + "/actuals")
	e.wait(`!!document.querySelector('[data-file-row="close:actuals"]') && !!document.querySelector("[data-amounts-empty]")`)
	e.clickSel(`[data-file-row="close:actuals"]`)
	e.wait(`!!document.querySelector('[data-menu="file"] button[data-value=pick]')`)
	e.clickSel(`[data-menu="file"] button[data-value=pick]`)
	e.pickPath(filepath.Join(dir, "actuals", "2026-06-30.csv"))
	e.wait(`document.querySelector('[data-file-row="close:actuals"]').textContent.includes("2026-06-30.csv")`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !!document.querySelector("[data-amounts]")`)
	var given []string
	e.js(`[...document.querySelectorAll("[data-amounts] tbody tr")].map((r) => [...r.children].map((c) => c.textContent).join("|"))`, &given)
	if !slices.ContainsFunc(given, func(r string) bool { return strings.Contains(r, "|term|1,480") }) {
		t.Errorf("what the file gives: %q", given)
	}
	e.vpShot("ip3_actuals")
	valuationRuleCheck(e, "IP3 walk, Actuals")
	e.ip3RunResults(v)
	if text := e.ip3Text(); strings.Contains(text, ip3NoActuals) {
		t.Errorf("Results with the actuals file still has the note")
	}
	if after := e.ip3Period(); slices.Equal(after, before) {
		t.Errorf("the result of the period did not change with the actuals file: %v", after)
	}

	// 8. Results: a block, a cohort found by searching, then a treaty.
	e.ifrs17Pick("#results-for", "dec_life", false)
	e.wait(`!!document.getElementById("results-cohort") && (document.querySelector("[data-results-for]")?.dataset.resultsFor || "").includes("block=dec_life")`)
	e.clickSel("#results-cohort")
	e.wait(`!!document.querySelector(".kmenu .kmsearch")`)
	var cohorts []string
	e.js(`[...document.querySelectorAll(".kmenu button[data-value] .kml")].map((x) => x.textContent.trim())`, &cohorts)
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	var wl string
	for _, c := range cohorts {
		if strings.HasPrefix(c, "Whole life 2026 · ") {
			wl = c
		}
	}
	if len(cohorts) < 2 || cohorts[0] != "All cohorts" || wl == "" {
		t.Fatalf("dec_life's cohorts: %v", cohorts)
	}
	e.ifrs17Pick("#results-cohort", wl, true)
	e.wait(`(document.querySelector("[data-results-for]")?.dataset.resultsCohort || "").includes("cohort=")`)
	if _, c := e.ifrs17Chosen(); c.Get("cohort") != wl {
		t.Errorf("the cohort chosen: %v, want %q", c, wl)
	}
	e.ifrs17Pick("#results-for", "coins_term_50", false)
	e.wait(`(document.querySelector("[data-results-for]")?.dataset.resultsFor || "").includes("treaty=coins_term_50")`)
	if text := e.ip3Text(); !strings.Contains(text, "Reinsurance held for remaining coverage, from the prior close to this one") {
		t.Errorf("the treaty's Results: %.300s", text)
	}
	e.noErrors("IP3 walk, Results")

	// 9. Cohorts: narrowed to a block; a cohort opens Results on it.
	e.openAnswered("/valuation/" + v + "/cohorts")
	e.waitAnswered(`!!document.querySelector("#valuation-cohorts [data-cohorts] tr[data-name]")`)
	e.ifrs17Pick("#cohorts-block", "dec_deal", false)
	e.wait(`document.querySelector("[data-cohorts]")?.dataset.cohorts === "block=dec_deal&entity=dec_co"`)
	var rows []string
	e.js(cohortRows, &rows)
	if len(rows) < 2 || !strings.HasPrefix(rows[0], "dec_deal|All products|") || rows[len(rows)-1] != "total|dec_deal" {
		t.Errorf("Cohorts on dec_deal, by whole block: %v", rows)
	}
	var foot string
	e.js(`document.getElementById("cohorts-foot").textContent`, &foot)
	if !strings.Contains(foot, "All products: the block's cohorts are by whole block") {
		t.Errorf("the line beneath Cohorts: %q", foot)
	}
	e.vpShot("ip3_cohorts_block")
	e.clickSel(`[data-cohorts] tr[data-line="block"] td.kr-word`)
	e.wait(`location.hash.startsWith("#/valuation/` + v + `/results?") && new URLSearchParams(location.hash.split("?")[1]).get("block") === "dec_deal" && !!new URLSearchParams(location.hash.split("?")[1]).get("cohort")`)
	e.wait(`(document.querySelector("[data-results-for]")?.dataset.resultsCohort || "").includes("cohort=")`)

	// 10. Disclosures: the five tables for the entity.
	e.openAnswered("/valuation/" + v + "/disclosures")
	e.waitAnswered(`document.querySelector("#valuation-disclosures")?.dataset.for === "entity=dec_co"`)
	var heads []string
	e.js(disclosureHeadings, &heads)
	if !slices.Equal(heads, []string{"Remaining coverage and incurred claims, from the prior close to this one", "Insurance revenue", "Contracts initially recognized in the period",
		"Contractual service margin expected to be recognized", "Risk adjustment"}) {
		t.Errorf("Disclosures for the entity: %v", heads)
	}
	// "CSM" only after the words in full, on the same page (the Terms).
	text := e.ip3Text()
	if i, j := strings.Index(text, "CSM"), strings.Index(text, "ontractual service margin"); i >= 0 && (j < 0 || j > i) {
		t.Errorf("Disclosures says CSM before the words in full: %.200q", text[max(0, i-100):])
	}
	for _, bad := range []string{"Method for the line", "the treaty's lines"} {
		if strings.Contains(text, bad) {
			t.Errorf("Disclosures says %q", bad)
		}
	}
	valuationRuleCheck(e, "IP3 walk, Disclosures")
	e.noErrors("IP3 walk, Disclosures")

	// 11. Sign off…, then Check: its line under the strip says the close is
	// as it was signed.
	e.ip3SignOff(v, "2026-06-30")
	e.wait(`!!document.getElementById("results-check")`)
	e.clickSel("#results-check")
	e.waitRun(`(document.getElementById("valuation-check")?.textContent || "").includes("2026-06-30")`)
	var check string
	e.js(`document.getElementById("valuation-check").textContent`, &check)
	if check != "The 2026-06-30 close is as it was signed." {
		t.Errorf("Check: got %q, want the close as it was signed", check)
	}
	e.noErrors("IP3 walk, Check")
}

// IP3 §1, the second walk: the payout case with its product in its legal
// entity and in no block. "No block" reads sensibly on Covered business
// (a row of its own, Product type and no choice, the count opening
// Cohorts), on Results (under the entity in For, its cohorts in the
// second dropdown) and on Cohorts (the block column).
func TestIP3NoBlockWalk(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/ifrs17/payout/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		proj := filepath.Join(td, "reporting/ifrs17/payout/projection.yaml")
		raw, err := os.ReadFile(proj)
		if err != nil {
			t.Fatal(err)
		}
		next := strings.Replace(string(raw), "structure: {entities: entities.yaml, blocks: blocks.yaml}", "structure: {entities: entities.yaml}", 1)
		if next == string(raw) {
			t.Fatal("the payout model's file changed")
		}
		if err := os.WriteFile(proj, []byte(next), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	const v = "ifrs17"
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.ip3RunResults(v)

	// Covered business: one row, No block, Product type with no choice,
	// the close's count opening Cohorts on the entity.
	e.open("/valuation/" + v + "/covered")
	e.wait(`!!document.querySelector("[data-choice-table] tbody tr")`)
	var lines [][]string
	e.js(`[...document.querySelectorAll("[data-choice-table] tbody tr")].map((r) => [...r.children].map((c) => c.textContent.trim()))`, &lines)
	if len(lines) != 1 || lines[0][0] != "No block" || lines[0][2] != "Product type" || !strings.HasSuffix(lines[0][3], "cohort") && !strings.HasSuffix(lines[0][3], "cohorts") {
		t.Fatalf("Covered business with no block: %q", lines)
	}
	if e.has("[data-choice-table] tbody select") {
		t.Error("No block offers a choice of Cohorts by")
	}
	e.vpShot("ip3_no_block_covered_business")
	e.clickSel("[data-choice-table] tbody tr td a")
	e.wait(`location.hash.includes("/cohorts?") && !!document.querySelector("[data-cohorts] tr[data-name]")`)

	// Cohorts: the block column reads No block.
	var rows []string
	e.js(cohortRows, &rows)
	if len(rows) < 2 || !strings.HasPrefix(rows[0], "No block|Payout annuity") || rows[len(rows)-1] != "total|No block" && rows[len(rows)-1] != "total|payout_co" {
		t.Errorf("Cohorts with no block: %v", rows)
	}
	e.vpShot("ip3_no_block_cohorts")
	valuationRuleCheck(e, "IP3 no block, Cohorts")

	// Results: the entity, No block beneath it, its cohorts.
	e.open("/valuation/" + v + "/results")
	e.wait(`!!document.querySelector("[data-results-rollforward]")`)
	e.clickSel("#results-for")
	e.wait(`!!document.querySelector(".kmenu")`)
	var choices []string
	e.js(`[...document.querySelectorAll(".kmenu button[data-value] .kml")].map((x) => x.textContent.trim())`, &choices)
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	if !slices.Equal(choices, []string{"payout_co", "No block"}) {
		t.Errorf("For with no block: %v", choices)
	}
	e.ifrs17Pick("#results-for", "No block", false)
	e.wait(`!!document.getElementById("results-cohort")`)
	e.clickSel("#results-cohort")
	e.wait(`!!document.querySelector(".kmenu .kmsearch")`)
	var cohorts []string
	e.js(`[...document.querySelectorAll(".kmenu button[data-value] .kml")].map((x) => x.textContent.trim())`, &cohorts)
	if len(cohorts) < 2 || cohorts[0] != "All cohorts" || !strings.HasPrefix(cohorts[1], "Payout annuity") || !strings.Contains(cohorts[1], "2026 · ") {
		t.Errorf("No block's cohorts: %v", cohorts)
	}
	e.vpShot("ip3_no_block_results")
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	valuationRuleCheck(e, "IP3 no block, Results")
	e.noErrors("IP3 no block")
}
