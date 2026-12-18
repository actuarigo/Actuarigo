//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/actuarigo/actuarigo/internal/xlsx"
)

// ifrs17TwoProjection is the IFRS 17 two-entity model's file, as the
// acceptance test writes it over a copy of its fixture
// (testdata/reporting/ifrs17_two_entities; every projection file under
// testdata/ is read by the grouping-pairs test, so the fixture has none).
const ifrs17TwoProjection = `# TEST FIXTURE (IP2b): the two-entity IFRS 17 model. Made up.
valuation_date: 2026-03-31
horizon_years: 15
time_step: monthly
scenarios: {interest: ../../interest_scenarios.yaml, run: 1}
cash_flow_timing: 0.5
valuations:
  - {name: dec_ifrs17, file: valuations/dec.yaml}
  - {name: mar_ifrs17, file: valuations/mar.yaml}
structure: {entities: entities.yaml, blocks: blocks.yaml}
lines_of_business:
  - {name: term, product: term, inforce: inforce/term.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml}
  - {name: wl, product: whole_life, inforce: inforce/wl.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/wl.yaml}
  - {name: term_coins, product: term, inforce: inforce/term_coins.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml,
     reinsurance: reinsurance/coins_50.yaml, reserve_method: pv_cash_flows}
  - {name: term_m, product: term, inforce: inforce/term_m.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml}
  - {name: spia_m, product: spia, inforce: inforce/spia_m.csv, inforce_layout: inforce/spia_layout.yaml, assumptions: assumptions/spia.yaml}
  - {name: wl_out, product: whole_life, inforce: inforce/wl_out.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/wl.yaml}
`

// ifrs17TwoDir is the two-entity model's folder in the copy's testdata.
const ifrs17TwoDir = "reporting/ifrs17_two_entities"

// newIFRS17TwoEnv is a server on the two-entity model, laid over the IF
// fixture's assumptions, in-force layouts and treaty as the acceptance test
// lays it; the December valuation's March close run and signed off, its
// June close run on the June in-force files, the March valuation's
// September close run: each made and run from the pages.
func newIFRS17TwoEnv(t *testing.T) *env {
	t.Helper()
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", "projection: "+ifrs17TwoDir+"/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		dir := filepath.Join(td, ifrs17TwoDir)
		base := filepath.Join(td, "reporting/ifrs17")
		for _, rel := range []string{"assumptions/term.yaml", "assumptions/wl.yaml", "assumptions/spia.yaml", "inforce/life_layout.yaml", "inforce/spia_layout.yaml",
			"reinsurance/coins_50.yaml"} {
			copyInto(t, filepath.Join(base, rel), filepath.Join(dir, rel))
		}
		if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(ifrs17TwoProjection), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	close := func(name, date string) {
		e.js(`(async () => { const {api} = await import('/api.js'); await api.newClose("`+name+`", {date: "`+date+`"}); return true; })()`, nil)
		e.sweepRunHome(name)
	}
	e.open("/home")
	close("dec_ifrs17", "2026-03-31")
	e.js(`(async () => { const {api} = await import('/api.js'); await api.signClose("dec_ifrs17", "2026-03-31", "Z. Tester"); return true; })()`, nil)
	for _, f := range []string{"term", "wl"} {
		copyInto(t, filepath.Join(e.td, ifrs17TwoDir, "inforce", "2026-06-30", f+".csv"), filepath.Join(e.td, ifrs17TwoDir, "inforce", f+".csv"))
	}
	close("dec_ifrs17", "2026-06-30")
	close("mar_ifrs17", "2026-09-30")
	return e
}

// copyInto copies the file from to the path to, making its folder.
func copyInto(t *testing.T, from, to string) {
	t.Helper()
	raw, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// cohortRows are the Cohorts table's rows as drawn: "block|product|year|
// profitability" for a cohort, "total|<label>" for a totals line.
const cohortRows = `[...document.querySelectorAll("#valuation-cohorts [data-cohorts] tr[data-name]")].map((r) => r.dataset.line === "total" ? "total|" + r.querySelector(".kr-label").textContent : [r.querySelector(".kr-label").textContent, ...[...r.querySelectorAll("td.kr-word")].map((c) => c.textContent)].join("|"))`

// disclosureHeadings are Disclosures' groups' headings as drawn.
const disclosureHeadings = `[...document.querySelectorAll("#valuation-disclosures .kgroup")].map((g) => g.dataset.group)`

// IP2b: an IFRS 17 valuation's Cohorts and Disclosures, indented under
// Results: Cohorts lists the June close's cohorts (two blocks of the
// December entity, its totals, the treaty's cohort under reinsurance
// held); Show narrows to a block (its own totals, in the address, Back
// returning to every block); the search narrows to a product; a row lands
// on Results naming that cohort; the March close chosen in the strip, its
// own cohorts, the block still shown; the March entity's block by whole
// block, "All products" and the line's link to Covered business;
// Disclosures shows the five tables for the entity and for a block, the
// treaty's own, the choice in the address.
func TestValuationCohortsAndDisclosures(t *testing.T) {
	e := newIFRS17TwoEnv(t)
	e.openAnswered("/valuation/dec_ifrs17/cohorts")
	e.waitAnswered(`!!document.querySelector("#valuation-cohorts [data-cohorts] tr[data-name]")`)
	e.js(`(() => { const x = document.getElementById("runpanel-close"); if (x) x.click(); return true; })()`, nil)
	var rail []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map((a) => (a.classList.contains("sub") ? ">" : "") + (a.classList.contains("rule") ? "|" : "") + a.textContent.trim())`, &rail)
	if len(rail) < 4 || !slices.Equal(rail[:4], []string{"Results", ">Cohorts", ">Disclosures", "|Covered business"}) {
		t.Errorf("the rail: %v", rail)
	}
	var crumbs string
	e.js(`document.getElementById("page-crumb")?.textContent || ""`, &crumbs)
	if !strings.Contains(crumbs, "Results") || !strings.Contains(crumbs, "Cohorts") {
		t.Errorf("the crumb: %q", crumbs)
	}
	var shown string
	e.js(`document.getElementById("cohorts-block").textContent`, &shown)
	if shown != "Every block" {
		t.Errorf("Show reads %q, want Every block", shown)
	}
	var rows []string
	e.js(cohortRows, &rows)
	blocks := []string{}
	for _, r := range rows {
		b := strings.Split(r, "|")[0]
		if b != "total" && !slices.Contains(blocks, b) {
			blocks = append(blocks, b)
		}
	}
	if !slices.Equal(blocks, []string{"dec_life", "dec_deal"}) || rows[len(rows)-1] != "total|dec_co" || slices.Contains(rows, "total|dec_life") {
		t.Fatalf("the June close's cohorts: %v", rows)
	}
	all := len(rows)
	var heading, held string
	e.js(`[...document.querySelectorAll("#valuation-cohorts .kgroup")].map((g) => g.dataset.group).join(" / ")`, &heading)
	if !strings.Contains(heading, "Cohorts at 2026-06-30") || !strings.Contains(heading, "Reinsurance held at 2026-06-30") {
		t.Errorf("the groups: %q", heading)
	}
	e.js(`[...document.querySelectorAll("[data-cohorts-held] tr[data-name]")].map((r) => r.querySelector(".kr-label").textContent).join(",")`, &held)
	if held != "coins_term_50,dec_co" {
		t.Errorf("reinsurance held: %q", held)
	}
	var foot string
	e.js(`document.getElementById("cohorts-foot").textContent`, &foot)
	if foot != "A row opens Results on that cohort." {
		t.Errorf("the line beneath: %q", foot)
	}
	e.vpShot("ip2b_cohorts")
	e.ruleCheck("Cohorts")
	e.noErrors("Cohorts")

	// Walk 21: at 1440 x 900 the table fits its card, no horizontal
	// scroll, even with the walk's widest words and figures in every cell.
	cohortsFit(t, e)

	// Show narrows to a block, in the address; Back returns to every block.
	e.ifrs17Pick("#cohorts-block", "dec_deal", false)
	e.wait(`location.hash.includes("block=dec_deal") && location.hash.includes("entity=dec_co") && document.querySelector("[data-cohorts]").dataset.cohorts === "block=dec_deal&entity=dec_co"`)
	e.js(cohortRows, &rows)
	for _, r := range rows[:len(rows)-1] {
		if !strings.HasPrefix(r, "dec_deal|") {
			t.Errorf("a row of another block under dec_deal: %v", rows)
			break
		}
	}
	if rows[len(rows)-1] != "total|dec_deal" {
		t.Errorf("dec_deal's totals: %v", rows)
	}
	e.vpShot("ip2b_cohorts_block")
	e.js(`history.back(), true`, nil)
	e.wait(`!location.hash.includes("block=") && document.querySelector("[data-cohorts]")?.dataset.cohorts === ""`)
	e.js(cohortRows, &rows)
	if len(rows) != all {
		t.Errorf("Back: %d rows, every block has %d", len(rows), all)
	}

	// The search narrows to a product as the user types.
	e.typeIn("[data-cohorts-search]", "whole")
	e.wait(`[...document.querySelectorAll("[data-cohorts] tr[data-name]")].length < ` + strconv.Itoa(all))
	e.js(cohortRows, &rows)
	for _, r := range rows {
		if !strings.Contains(r, "|Whole life|") {
			t.Errorf("the search for whole (no total while a search is active, walk 14): %v", rows)
			break
		}
	}
	e.typeIn("[data-cohorts-search]", "")
	e.wait(`[...document.querySelectorAll("[data-cohorts] tr[data-name]")].length === ` + strconv.Itoa(all))
	e.js(cohortRows, &rows)
	if rows[len(rows)-1] != "total|dec_co" {
		t.Errorf("the search cleared: the entity's totals do not return: %v", rows)
	}

	// A row lands on Results naming its cohort.
	var label string
	e.js(`document.querySelector('[data-cohorts] tr[data-line="block"]').dataset.name.split("|")[1]`, &label)
	e.clickSel(`[data-cohorts] tr[data-line="block"] td.kr-word`)
	e.wait(`location.hash.startsWith("#/valuation/dec_ifrs17/results?") && new URLSearchParams(location.hash.split("?")[1]).get("entity") === "dec_co" && new URLSearchParams(location.hash.split("?")[1]).get("block") === "dec_life" && new URLSearchParams(location.hash.split("?")[1]).get("cohort") === ` + jsString(label))

	// An address naming a block (Covered business's counts link so) shows
	// it; an earlier close chosen in the strip: its own cohorts, the block
	// kept.
	e.openAnswered("/valuation/dec_ifrs17/cohorts?block=dec_life&entity=dec_co")
	e.waitAnswered(`document.querySelector("[data-cohorts]")?.dataset.cohorts === "block=dec_life&entity=dec_co"`)
	e.clickSel(`.kr-period[data-close="2026-03-31"]`)
	e.waitAnswered(`location.hash.includes("close=2026-03-31") && location.hash.includes("block=dec_life") && document.querySelector("#valuation-cohorts .kgroup")?.dataset.group === "Cohorts at 2026-03-31"`)
	e.js(cohortRows, &rows)
	if len(rows) == 0 || !strings.HasPrefix(rows[0], "dec_life|") || rows[len(rows)-1] != "total|dec_life" {
		t.Errorf("the March close's dec_life: %v", rows)
	}

	// A block by whole block: All products, and the line's link.
	e.openAnswered("/valuation/mar_ifrs17/cohorts")
	e.waitAnswered(`!!document.querySelector("#valuation-cohorts [data-cohorts] tr[data-name]")`)
	e.js(cohortRows, &rows)
	if !strings.HasPrefix(rows[0], "mar_life|All products|") {
		t.Errorf("the March entity's cohorts: %v", rows)
	}
	e.js(`document.getElementById("cohorts-foot").textContent`, &foot)
	if foot != "A row opens Results on that cohort. All products: the block's cohorts are by whole block, chosen on Covered business." {
		t.Errorf("the line beneath: %q", foot)
	}
	var none bool
	e.js(`!document.querySelector("[data-cohorts-held]")`, &none)
	if !none {
		t.Error("a close with no reinsurance held draws its table")
	}
	e.vpShot("ip2b_cohorts_whole_block")
	e.clickSel("[data-cohorts-link]")
	e.wait(`location.hash === "#/valuation/mar_ifrs17/covered"`)

	// Disclosures: the five tables for the entity and for a block, the
	// treaty's own; the choice in the address.
	five := []string{"Remaining coverage and incurred claims, from the prior close to this one", "Insurance revenue", "Contracts initially recognized in the period",
		"Contractual service margin expected to be recognized", "Risk adjustment"}
	e.openAnswered("/valuation/dec_ifrs17/disclosures")
	e.waitAnswered(`document.querySelector("#valuation-disclosures")?.dataset.for === "entity=dec_co"`)
	var heads []string
	e.js(disclosureHeadings, &heads)
	if !slices.Equal(heads, five) {
		t.Errorf("the entity's tables: %v", heads)
	}
	e.vpShot("ip2b_disclosures")
	e.ruleCheck("Disclosures")
	e.ifrs17Pick("#disclosures-for", "dec_life", false)
	e.wait(`location.hash.includes("block=dec_life") && location.hash.includes("entity=dec_co") && document.querySelector("#valuation-disclosures").dataset.for === "block=dec_life&entity=dec_co"`)
	e.js(disclosureHeadings, &heads)
	if !slices.Equal(heads, five) {
		t.Errorf("dec_life's tables: %v", heads)
	}
	e.vpShot("ip2b_disclosures_block")
	e.ifrs17Pick("#disclosures-for", "coins_term_50", false)
	e.wait(`location.hash.includes("treaty=coins_term_50") && document.querySelector("#valuation-disclosures").dataset.for === "entity=dec_co&treaty=coins_term_50"`)
	e.js(disclosureHeadings, &heads)
	if len(heads) == 0 || heads[1] != "Reinsurance result" {
		t.Errorf("the treaty's tables: %v", heads)
	}
	e.vpShot("ip2b_disclosures_treaty")
	e.noErrors("Disclosures")
}

// cohortsFit checks at 1440 x 900 that the Cohorts table fits its card
// (walk 21: 981 px in 870 px, the last column behind a scroll bar), as
// drawn and with the walk's widest texts in every cell (an entity total of
// hundreds of millions, Universal life, the longest profitability); the
// table is drawn again from the page's data after.
func cohortsFit(t *testing.T, e *env) {
	t.Helper()
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1440, 900)); err != nil {
		t.Fatal(err)
	}
	defer chromedp.Run(e.ctx, chromedp.EmulateViewport(1280, 900))
	const fits = `(() => { const s = document.querySelector("#valuation-cohorts [data-cohorts] .kr-scroll"); const c = s.closest(".kgroup"); return [s.scrollWidth, s.clientWidth, Math.round(s.querySelector("table").getBoundingClientRect().width), Math.round(c.getBoundingClientRect().width)]; })()`
	check := func(what string) {
		var w []int
		e.js(fits, &w)
		if len(w) != 4 || w[0] > w[1] || w[2] > w[3] {
			t.Errorf("%s at 1440 x 900: table %v px in a card %v px (scroll %v in %v)", what, w[2], w[3], w[0], w[1])
		}
	}
	check("the Cohorts table")
	e.js(`(() => { const rows = document.querySelectorAll("#valuation-cohorts [data-cohorts] tr[data-name]");
		for (const r of rows) {
			r.querySelectorAll("td.kr-number").forEach((c) => { c.textContent = "-140,336,280.31"; });
			const w = r.querySelectorAll("td.kr-word");
			if (w.length === 3) { w[0].textContent = "Universal life"; w[2].textContent = "No significant possibility of becoming onerous"; }
		}
		return true; })()`, nil)
	check("the Cohorts table with the walk's widest cells")
	e.typeIn("[data-cohorts-search]", "x")
	e.typeIn("[data-cohorts-search]", "")
}

// Walk 1 (IF4 I, owner 2026-12-10): with a large onerous test load on
// whole life the test sorts its contracts onerous, but the cohort's own
// risk adjustment measures it with a contractual service margin. Cohorts
// shows it Not onerous (no cohort shown Onerous without a loss
// component), and This run says so once for the product, naming the load.
func TestCohortsShownNotOnerous(t *testing.T) {
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", "projection: "+ifrs17TwoDir+"/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		dir := filepath.Join(td, ifrs17TwoDir)
		base := filepath.Join(td, "reporting/ifrs17")
		for _, rel := range []string{"assumptions/term.yaml", "assumptions/wl.yaml", "assumptions/spia.yaml", "inforce/life_layout.yaml", "inforce/spia_layout.yaml",
			"reinsurance/coins_50.yaml"} {
			copyInto(t, filepath.Join(base, rel), filepath.Join(dir, rel))
		}
		if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(ifrs17TwoProjection), 0o644); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "valuations", "dec.yaml")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Replace(string(raw), "    wl: {finance_income: oci}\n", "    wl: {finance_income: oci, onerous_ra_load: 5}\n", 1)
		if text == string(raw) {
			t.Fatal("the December valuation's wl line moved")
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	e.open("/home")
	e.js(`(async () => { const {api} = await import('/api.js'); await api.newClose("dec_ifrs17", {date: "2026-03-31"}); return true; })()`, nil)
	e.sweepRunHome("dec_ifrs17")
	e.openAnswered("/valuation/dec_ifrs17/cohorts")
	e.waitAnswered(`!!document.querySelector("#valuation-cohorts [data-cohorts] tr[data-name]")`)
	var rows [][]string
	e.js(`[...document.querySelectorAll("#valuation-cohorts [data-cohorts] tr[data-line='block']")].map((r) => [...r.querySelectorAll("td")].map((c) => c.textContent))`, &rows)
	// td: label, product, year, profitability, then the five amounts (the
	// loss component the eighth).
	shown, year := 0, ""
	for _, r := range rows {
		if len(r) < 9 {
			t.Fatalf("a row: %q", r)
		}
		switch r[3] {
		case "Onerous":
			if r[7] == "—" {
				t.Errorf("a cohort shown Onerous with no loss component: %q", r)
			}
		case "Not onerous":
			if r[7] != "—" {
				t.Errorf("a cohort shown not onerous with a loss component: %q", r)
			}
			if r[1] == "Whole life" {
				shown++
				year = r[2]
			}
		}
	}
	if shown == 0 {
		t.Fatalf("no whole life cohort shown Not onerous: %q", rows)
	}
	name := "Whole life " + year + " · Not onerous"
	sorted := "Whole life " + year + " · Onerous"

	// The row opens Results on the cohort: its chooser names it as shown.
	e.js(`(() => { for (const r of document.querySelectorAll("#valuation-cohorts [data-cohorts] tr[data-line='block']")) {
		const c = [...r.querySelectorAll("td")].map((x) => x.textContent);
		if (c[1] === "Whole life" && c[2] === `+jsString(year)+` && c[3] === "Not onerous") { r.querySelector("td.kr-word").click(); return true; } }
		return false; })()`, nil)
	e.waitAnswered(`location.hash.startsWith("#/valuation/dec_ifrs17/results?") && !!document.getElementById("results-cohort")`)
	var chosen string
	e.js(`document.getElementById("results-cohort").textContent`, &chosen)
	if !strings.Contains(chosen, name) || strings.Contains(chosen, sorted) {
		t.Errorf("Results' cohort chooser reads %q, want %q", chosen, name)
	}

	// The results workbook's cohorts tab names it as shown, never as sorted.
	var book string
	filepath.WalkDir(e.td, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Base(p) == "dec_ifrs17_2026-03-31.xlsx" {
			book = p
		}
		return nil
	})
	if book == "" {
		t.Fatal("no results workbook for the close")
	}
	c, err := xlsx.ReadFile(book)
	if err != nil {
		t.Fatal(err)
	}
	named, wrong := false, false
	for _, s := range c.Sheets {
		for _, cell := range s.Cells {
			named = named || cell.Text == name
			wrong = wrong || cell.Text == sorted
		}
	}
	if !named || wrong {
		t.Errorf("the workbook names the cohort %q: %v, %q: %v", name, named, sorted, wrong)
	}

	e.openAnswered("/valuation/dec_ifrs17/results")
	e.waitAnswered(`!!document.getElementById("results-this-run")`)
	var run string
	e.js(`document.getElementById("results-this-run").textContent`, &run)
	if n := strings.Count(run, "shown as not onerous"); n != 1 || !strings.Contains(run, "sorted as onerous by the test's risk adjustment load of 5 but carr") {
		t.Errorf("This run says it %d times: %q", n, run)
	}
	e.noErrors("Cohorts shown not onerous")
}
