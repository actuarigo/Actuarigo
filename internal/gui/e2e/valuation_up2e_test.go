//go:build e2e

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// usCloseRun refreshes and runs the two-entity fixture copy's close of
// date of a_stat, and answers its open requirements.
func usCloseRun(t *testing.T, dir, date string) []string {
	t.Helper()
	proj := filepath.Join(dir, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, proj, period.Options{Version: "test", Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get(date)
	if err != nil {
		if p, err = f.New(period.Model{Projection: proj}, date, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Refresh(nil); err != nil {
		t.Fatal(err)
	}
	r, err := p.Run(context.Background())
	if err != nil || len(r.Failed) > 0 {
		t.Fatalf("run %s: %v %v", date, err, r.Failed)
	}
	return r.Open
}

// usScenarioRows are the Scenarios and rates page's dated rows' text, by
// input, and its groups' headings.
func (e *env) usScenarioRows() (map[string]string, []string) {
	var page struct {
		Rows   map[string]string
		Groups []string
	}
	e.js(`(() => ({Rows: Object.fromEntries([...document.querySelectorAll('#valuation-page [data-row^="market:"]')].map((r) => [r.dataset.row, r.innerText.replace(/\s+/g, " ").trim() + ((r.nextElementSibling && r.nextElementSibling.classList.contains("formula")) ? " | " + r.nextElementSibling.textContent : "")])),
		Groups: [...document.querySelectorAll("#valuation-page .kgroup .gh")].map((g) => g.textContent)}))()`, &page)
	return page.Rows, page.Groups
}

// UP2e §4: a US statutory valuation's Scenarios and rates on the
// two-entity fixture. (1) The three rows show the first close's files
// with their start dates and counts, rows 1 and 2 the same file. (2) The
// stochastic file cleared and saved, the close runs to the end and says
// the stochastic set has no file. (4) The curve group is drawn only once
// the split is by present value of liabilities, saved. (3) New close…:
// the three rows blank with the line saying the last close's date; the
// next date's files picked (the deterministic row's "Same file as the
// exclusion test scenarios") and saved, the new close runs on them.
func TestUSStatScenariosAndRates(t *testing.T) {
	e := newReportingFixtureEnv(t, "us_stat_two_entities")
	dir := filepath.Join(e.td, "reporting", "us_stat_two_entities")
	const (
		exc = "market:shock_sets.vm20_exclusion"
		det = "market:shock_sets.vm20_deterministic"
		sto = "market:shock_sets.vm20_stochastic"
	)
	e.open("/valuation/a_stat/scenarios")
	e.wait(`document.getElementById("page-title").textContent === "Scenarios and rates" && !!document.querySelector('[data-row="` + sto + `"]')`)
	rows, groups := e.usScenarioRows()
	if !slices.Equal(groups, []string{"Scenarios at 2026-01-31"}) {
		t.Errorf("the groups %v", groups)
	}
	for in, want := range map[string]string{
		exc: "Exclusion test scenarios The 16 prescribed scenarios · 16 scenarios · starting 2026-01-31 goes_exclusion_test_20260131.csv",
		det: "Deterministic reserve scenario Scenario 12. Usually in the exclusion test file. · Scenario 12 of the file's 16 · starting 2026-01-31 goes_exclusion_test_20260131.csv",
		sto: "Stochastic scenarios The prescribed stochastic set · 3 scenarios · starting 2026-01-31 goes_stochastic_20260131.csv",
	} {
		if !strings.HasPrefix(rows[in], want) {
			t.Errorf("%s: %q, want %q", in, rows[in], want)
		}
	}
	if _, ok := rows["market:curves.asset_split"]; ok {
		t.Error("the curve is drawn while the split is by statutory reserve")
	}
	e.open("/valuation/a_stat/methodology")
	e.wait(`!!document.getElementById("new-close")`)
	e.clickSel("#new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	e.wait(`!document.querySelector("dialog[open] [data-close-sentence]").textContent.includes("starting asset split curve")`)
	e.clickSel(`dialog[open] button[aria-label="Close"]`)
	e.wait(`!document.querySelector("dialog[open]")`)
	e.open("/valuation/a_stat/scenarios")
	e.wait(`!!document.querySelector('[data-row="market:shock_sets.vm20_stochastic"]')`)
	valuationRuleCheck(e, "US statutory Scenarios and rates")
	e.upShot("us_scenarios")
	e.noErrors("Scenarios and rates")

	// (2) The stochastic file cleared: No file, Save.
	e.clickSel(`[data-row="` + sto + `"]`)
	e.wait(`!!document.querySelector('[data-menu="dated-file"]')`)
	var items []string
	e.js(`[...document.querySelectorAll('[data-menu="dated-file"] button')].map((b) => b.textContent)`, &items)
	if !slices.Equal(items, []string{"Choose a file…", "No file"}) {
		t.Errorf("the stochastic row's menu %v", items)
	}
	e.clickSel(`[data-menu="dated-file"] button[data-value=""]`)
	e.wait(`document.querySelector('[data-row="` + sto + `"]').textContent.includes("Blank: The stochastic reserve is not calculated")`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if raw, _ := os.ReadFile(filepath.Join(dir, "market", "2026-01-31.yaml")); !strings.Contains(string(raw), "vm20_stochastic: {}") {
		t.Fatalf("the market file after the stochastic file is cleared:\n%s", raw)
	}
	e.upShot("us_scenarios_stochastic_blank")
	open := usCloseRun(t, dir, "2026-01-31")
	if !slices.ContainsFunc(open, func(o string) bool {
		return strings.Contains(o, "scenario set market.vm20_stochastic is not built: the market snapshot names no GOES file for it")
	}) {
		t.Errorf("the close does not say the stochastic set has no file: %q", open)
	}

	// (4) The curve: drawn once the split is by present value of
	// liabilities and saved (the split's row on Assets is UP2d's; saved
	// here as the page saves it).
	var code int
	e.js(`(async () => (await fetch("/api/valuation?name=a_stat", {method: "POST", headers: {"Content-Type": "application/json", "X-Token": new URLSearchParams(location.search).get("t") || ""},
		body: JSON.stringify({values: {"block:us_stat.asset_split.driver": "pv_liability"}})})).status)()`, &code)
	if code != 200 {
		t.Fatalf("saving the split: %d", code)
	}
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.open("/valuation/a_stat/scenarios")
	e.wait(`!!document.querySelector('[data-row="market:curves.asset_split"]')`)
	if _, groups = e.usScenarioRows(); !slices.Equal(groups, []string{"Scenarios at 2026-01-31", "Curves at 2026-01-31"}) {
		t.Errorf("the groups with the split by present value %v", groups)
	}
	valuationRuleCheck(e, "US statutory Scenarios and rates, the curve")
	e.upShot("us_scenarios_curve")
	e.noErrors("the curve")

	// (3) New close…: the three rows blank, the last close's date said.
	e.open("/valuation/a_stat/methodology")
	e.wait(`!!document.getElementById("new-close")`)
	e.clickSel(`#new-close`)
	e.wait(`!!document.querySelector("dialog [data-close-input]")`)
	var sentence string
	e.js(`document.querySelector("[data-close-sentence]").textContent`, &sentence)
	for _, want := range []string{"NAIC Table A", "Tables F and G", "Tables H and I", "starting asset split curve", "The scenario files start blank."} {
		if !strings.Contains(sentence, want) {
			t.Errorf("the New close dialog does not mention %q: %s", want, sentence)
		}
	}
	e.upShot("us_new_close")
	e.typeIn(`dialog [data-close-input]`, "2027-01-31")
	e.wait(`document.querySelector("dialog [data-close-problem]").textContent === ""`)
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Create close").click()`, nil)
	e.wait(`!document.querySelector("dialog[open]") && document.querySelector("[data-close-date]").textContent === "2027-01-31"`)
	e.open("/valuation/a_stat/scenarios")
	e.wait(`!!document.querySelector('[data-row="` + sto + `"]') && /2027-01-31/.test(document.querySelector("[data-subtitle]").textContent)`)
	rows, _ = e.usScenarioRows()
	for in, want := range map[string]string{
		exc: "Exclusion test scenarios The 16 prescribed scenarios · Blank: The stochastic exclusion ratio test is not calculated Choose a file ›",
		det: "Deterministic reserve scenario Scenario 12. Usually in the exclusion test file. · Blank: The deterministic reserve is not calculated Choose a file ›",
		sto: "Stochastic scenarios The prescribed stochastic set · Blank: The stochastic reserve is not calculated Choose a file › | The last close's files were for 2026-01-31.",
	} {
		if rows[in] != want {
			t.Errorf("%s at the new close: %q, want %q", in, rows[in], want)
		}
	}
	valuationRuleCheck(e, "US statutory Scenarios and rates, a new close")
	e.upShot("us_scenarios_new_close")
	// The next date's files: the exclusion test file picked; the
	// deterministic row's first choice the same file; the stochastic file.
	goes := filepath.Join(dir, "goes", "2027-01-31")
	pick := func(in, file string) {
		e.clickSel(`[data-row="` + in + `"]`)
		e.wait(`!!document.querySelector('[data-menu="dated-file"] button[data-value=pick]')`)
		e.clickSel(`[data-menu="dated-file"] button[data-value=pick]`)
		e.pickPath(filepath.Join(goes, file))
		e.wait(`document.querySelector('[data-row="` + in + `"]').textContent.includes(` + jsString(file) + `)`)
	}
	pick(exc, "goes_exclusion_test_20270131.csv")
	e.clickSel(`[data-row="` + det + `"]`)
	e.wait(`!!document.querySelector('[data-menu="dated-file"]')`)
	e.js(`[...document.querySelectorAll('[data-menu="dated-file"] button')].map((b) => b.textContent)`, &items)
	if len(items) == 0 || items[0] != "Same file as the exclusion test scenarios" {
		t.Fatalf("the deterministic row's menu %v", items)
	}
	e.clickSel(`[data-menu="dated-file"] button[data-value^="same:"]`)
	e.wait(`document.querySelector('[data-row="` + det + `"]').textContent.includes("goes_exclusion_test_20270131.csv")`)
	pick(sto, "goes_stochastic_20270131.csv")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	rows, _ = e.usScenarioRows()
	for _, in := range []string{exc, det, sto} {
		if !strings.Contains(rows[in], "starting 2027-01-31") || strings.Contains(rows[in], "|") {
			t.Errorf("%s with the next date's file: %q", in, rows[in])
		}
	}
	if rows[det] != strings.Replace(rows[exc], "Exclusion test scenarios The 16 prescribed scenarios · 16 scenarios", "Deterministic reserve scenario Scenario 12. Usually in the exclusion test file. · Scenario 12 of the file's 16", 1) {
		t.Errorf("rows 1 and 2: %q and %q", rows[exc], rows[det])
	}
	e.upShot("us_scenarios_next_files")
	e.noErrors("the next date's files")
	if open := usCloseRun(t, dir, "2027-01-31"); slices.ContainsFunc(open, func(o string) bool { return strings.Contains(o, "scenario set") }) {
		t.Errorf("the new close's scenario sets: %q", open)
	}
}
