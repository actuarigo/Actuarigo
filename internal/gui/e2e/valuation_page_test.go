//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// vpShot writes the viewport, 1400 × 1100, to VP_SHOTS/<name>.png when
// VP_SHOTS names a folder (the VP series' screenshots).
func (e *env) vpShot(name string) {
	dir := os.Getenv("VP_SHOTS")
	if dir == "" {
		return
	}
	e.js(`(() => { document.activeElement && document.activeElement.blur(); document.querySelectorAll(".toasts, .toast").forEach((t) => t.remove()); return true; })()`, nil)
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1100), chromedp.Sleep(150_000_000), chromedp.CaptureScreenshot(&buf)); err == nil {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644)
	}
}

// valuationSections are the rail's sections after Results, in D3's order.
var valuationSections = []struct{ id, title string }{
	{"covered", "Covered business"}, {"methodology", "Methodology"}, {"liabilities", "Liabilities"}, {"assets", "Assets"},
	{"reinvestment", "Reinvestment"}, {"scenarios", "Scenarios and rates"}, {"capital", "Capital"},
}

// vpShotName is each section's screenshot, named after its mockup where it
// has one (the mockups). Scenarios and rates and
// Capital have none here: their mockup-named captures are VP2d's, filled
// (TestValuationScenariosCapitalFilled), never this unfilled page's.
var vpShotName = map[string]string{
	"results": "valuation_results", "covered": "valuation_covered", "methodology": "valuation_methodology", "liabilities": "valuation_liabilities",
	"assets": "ebs_assets", "reinvestment": "ebs_reinvestment",
}

// A valuation's page (VP1) on the EBS fixture's valuation: the rail's
// nine items (Results, the Analysis of change (CL1b), a divider, the seven
// sections) under the
// valuation's name and "<basis> valuation · close <date>"; each section
// opens with the basis's note above its first group and keeps the UI02
// rule and D28's words (a section's subtitle, VP2c, may come first); a
// value changed, saved and read back after a
// reload; an unknown name is the plain "not found".
func TestValuationPage(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	e.open("/valuation/ebs")
	// No run yet: the page opens on Covered business.
	e.wait(`location.hash === "#/valuation/ebs/covered" && !!document.querySelector("#valuation-page")`)
	var rail struct {
		Names   []string
		Rule    string
		Product string
	}
	e.js(`(() => ({Names: [...document.querySelectorAll("#rail nav.list a")].map((a) => a.textContent.trim()),
		Rule: (document.querySelector("#rail nav.list a.rule") || {}).textContent || "",
		Product: document.querySelector("#rail .product").textContent}))()`, &rail)
	want := []string{"Results", "Analysis of change"}
	for _, s := range valuationSections {
		want = append(want, s.title)
	}
	if !slices.Equal(rail.Names, want) || rail.Rule != "Covered business" {
		t.Fatalf("the rail: %v (divider above %q), want %v", rail.Names, rail.Rule, want)
	}
	if !strings.Contains(rail.Product, "EBS") || !strings.Contains(rail.Product, "Bermuda EBS valuation · close 2026-01-31") {
		t.Fatalf("the rail's head: %q", rail.Product)
	}
	for _, s := range append([]struct{ id, title string }{{"results", "Results"}}, valuationSections...) {
		e.open("/valuation/ebs/" + s.id)
		e.wait(`document.getElementById("page-title").textContent === ` + jsString(s.title) + ` && !!document.querySelector("#valuation-page > .note")`)
		var first bool
		e.js(`(() => { const n = document.querySelector("#valuation-page > .note"); const p = document.querySelector("#valuation-page"); const lead = p.firstElementChild && p.firstElementChild.hasAttribute("data-subtitle") ? p.firstElementChild.nextElementSibling : p.firstElementChild; return n === lead && n.textContent.startsWith(`+strconv.Quote(yamlx.UnvettedNote)+`); })()`, &first)
		if !first {
			t.Errorf("%s: the basis's note is not above the first group", s.title)
		}
		valuationRuleCheck(e, "valuation "+s.title)
		if n := vpShotName[s.id]; n != "" {
			e.vpShot(n)
		}
		e.noErrors(s.title)
	}
	// The rail's search finds the valuation's inputs on every section.
	e.open("/valuation/ebs/capital")
	e.typeIn(`#search`, "risk margin")
	e.wait(`document.getElementById("page-title").textContent === "Search results" && [...document.querySelectorAll(".search-section h2 a")].map((a) => a.textContent).join("|") === "Scenarios and rates|Capital"`)
	e.typeIn(`#search`, "")
	e.wait(`document.getElementById("page-title").textContent === "Capital"`)
	// Reset goes back to the saved values.
	e.typeIn(`[data-row="setting:coc_rate"] input`, "0.09")
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	e.clickSel(`#valuation-reset`)
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && document.querySelector('[data-row="setting:coc_rate"] input').value === "0.06"`)
	// One value changed, saved, reloaded.
	e.open("/valuation/ebs/capital")
	e.wait(`!!document.querySelector('[data-row="setting:coc_rate"] input')`)
	e.typeIn(`[data-row="setting:coc_rate"] input`, "0.07")
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	e.vpShot("ebs_capital_unsaved")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	raw, err := os.ReadFile(filepath.Join(e.td, "reporting", "ebs", "reporting", "setup.yaml"))
	if err != nil || !strings.Contains(string(raw), "coc_rate: 0.07") {
		t.Fatalf("the save did not reach the valuation's file (%v):\n%s", err, raw)
	}
	e.open("/valuation/ebs/capital")
	e.wait(`document.querySelector('[data-row="setting:coc_rate"] input').value === "0.07"`)
	// A per-close group carries the close's date.
	var heading bool
	e.js(`[...document.querySelectorAll(".kgroup .gh")].some((g) => g.textContent === "Modified ECR at 2026-01-31")`, &heading)
	if !heading {
		t.Error("the modified ECR's group does not carry the close's date")
	}
	// An unknown name.
	e.open("/valuation/nope")
	e.wait(`!!document.querySelector("[data-not-found]") && !!document.querySelector('[data-not-found] a[href="#/"]')`)
	e.vpShot("valuation_not_found")
	// A file of a valuation the model lists that cannot be read is named,
	// not "not found".
	if err := os.WriteFile(filepath.Join(e.td, "reporting", "ebs", "reporting", "sba_asset_rules.yaml"), []byte("replace: [unclosed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/valuation/ebs")
	e.wait(`!!document.querySelector("[data-file-error]") && document.querySelector("[data-file-error]").textContent.includes("sba_asset_rules.yaml") && !document.querySelector("[data-not-found]")`)
	e.vpShot("valuation_file_unreadable")
	e.noErrors("valuation page")
}

// d28Words are the words never on a valuation's page (VP_overview D28).
var d28Words = []string{"reporting", "period", "periods", "setup", "basis page", "plan", "plans", "setting", "settings", "overlay", "overlays", "segment", "segments", "chapter", "chapters"}

// upWords are UP_overview's additions to D28's words, matched as written:
// abbreviations and the elections' key names.
var upWords = []string{"GOES", "NPR", "DR", "SR", "SERT", "vm20_early", "vm22_early"}

// valuationRuleCheck is reportingRuleCheck on a valuation's page, with
// D28's words: none of reporting, period, setup, basis page, plan,
// setting, overlay, segment or chapter in the page's words.
func valuationRuleCheck(e *env, where string) {
	e.t.Helper()
	reportingRuleCheck(e, where)
	var read struct {
		Text   string
		Values []string
	}
	// The page's words: its visible text, each box's placeholder and each
	// box's value at rest (what a user reads in a field: a table's name,
	// never a file's path), a select's chosen option.
	e.js(`(() => { const out = []; const w = document.createTreeWalker(document.getElementById("main"), NodeFilter.SHOW_TEXT);
		for (let n = w.nextNode(); n; n = w.nextNode()) { const el = n.parentElement; if (!el || !el.checkVisibility() || el.closest("code,script,style")) continue; out.push(n.textContent); }
		const values = [];
		for (const i of document.querySelectorAll("#main input, #main select")) {
			if (!i.checkVisibility()) continue;
			if (i.placeholder) out.push(i.placeholder);
			const v = i.tagName === "SELECT" ? (i.selectedOptions[0] || {}).textContent || "" : (i.type === "checkbox" || i.type === "radio" ? "" : i.value);
			if (v) { values.push(v); out.push(v); }
		}
		return {Text: out.join(" \n "), Values: values}; })()`, &read)
	text := read.Text
	for _, v := range read.Values {
		if regexp.MustCompile(`[\\/]|\.(csv|ya?ml)$`).MatchString(v) {
			e.t.Errorf("%s: a file's path in a field: %q", where, v)
		}
	}
	// "Grade-in period" is D19's own name for the spreads' grade-in (and
	// the mockup's): not a reporting period. "Valuation settings" is a
	// product page's section, named where a US statutory valuation points
	// to it (UP_overview's placement table).
	text = regexp.MustCompile(`(?i)grade-in period`).ReplaceAllString(text, "grade-in")
	text = strings.ReplaceAll(text, "Valuation settings", "Valuation")
	// On an IFRS 17 valuation's page only (its unvetted line names IFRS
	// 17; an EBS or US statutory page never does), "the period" is
	// IP_overview's Terms (the result of the period, the cash flows of the
	// period, the amounts given for the period), and a payout annuity's
	// certain periods are its own: neither is a reporting period.
	if strings.Contains(text, "not IFRS 17 financial statements") {
		text = regexp.MustCompile(`(?i)\b(of|in|for) the period\b|\bcertain periods\b`).ReplaceAllString(text, "")
	}
	// The unvetted sentence is prescribed wording (PB D6), said as written:
	// its "valuation reporting" is not D28's "reporting".
	text = strings.ReplaceAll(text, yamlx.UnvettedNote, "")
	// UP_overview's additions: never subgroup, an election's key name or
	// these abbreviations, as written.
	for _, w := range upWords {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(w) + `\b`).MatchString(text) {
			e.t.Errorf("%s: %q on the page", where, w)
		}
	}
	if regexp.MustCompile(`(?i)\bsubgroups?\b`).MatchString(text) {
		e.t.Errorf("%s: \"subgroup\" on the page", where)
	}
	for _, w := range d28Words {
		if regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(w) + `\b`).MatchString(text) {
			e.t.Errorf("%s: %q on the page", where, w)
		}
	}
}
