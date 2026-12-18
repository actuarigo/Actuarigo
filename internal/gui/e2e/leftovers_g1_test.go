//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// g1Projection is preneed, its load filter keeping the records
// under issue age 60 (18 of the file's 29), on scenarios 1-5 of a set of
// 3, and ulsg, which reads a scenario rate.
const g1Projection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, run: 1-5}
lines_of_business:
  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml, reserve_method: pv_cash_flows, keep_records: [{field: issue_age, below: 60}]}
  - {name: ulsg, product: ul, inforce: modelpoints_ulsg.csv, inforce_layout: inforce/actuarigo_ulsg.yaml, assumptions: liability_assumptions_ulsg.yaml, reserve_method: pv_cash_flows}
`

// Home reads a projection as its run does: the income method and the
// strategy in any case (NIER is the fixed rate, Asset_Portfolio the
// portfolios, strategy None no strategy); scenarios past the set's end
// are said in one quiet line where the count would be, not as a set that
// can't be read; a product's records are those its load filter keeps.
func TestG1HomeReadsAsTheRun(t *testing.T) {
	e := newEnvWith(t, g1Projection)
	raw, err := os.ReadFile(filepath.Join(e.td, "financials.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(e.td, "financials_case.yaml"), []byte(strings.Replace(string(raw), "nier: 0.05", "investment_income: NIER\nnier: 0.05", 1)), 0o644)
	raw, err = os.ReadFile(filepath.Join(e.td, "financials_assets.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(e.td, "financials_assets_case.yaml"), []byte(strings.Replace(string(raw), "investment_income: asset_portfolio", "investment_income: Asset_Portfolio", 1)), 0o644)
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ = os.ReadFile(run)
	os.WriteFile(run, []byte(strings.Replace(string(raw), "financials: financials.yaml", "financials: financials_case.yaml", 1)), 0o644)
	os.MkdirAll(filepath.Join(e.td, "projections"), 0o755)
	os.WriteFile(filepath.Join(e.td, "projections", "p2.yaml"), []byte("projection: ../e2e_projection.yaml\nnonforfeiture: none\nfinancials: ../financials_assets_case.yaml\nstrategy: None\nout: "+filepath.Join(filepath.Dir(e.td), "out_p2")+"\n"), 0o644)

	e.open("")
	e.wait(`document.querySelectorAll("article.hrow").length === 2`)
	const row = `article[data-projection='e2e_run']`
	var fixed bool
	e.js(`!!document.querySelector("`+row+` [data-income='nier']") && /Fixed earned rate 5/.test(document.querySelector("`+row+` .hcard.assets").textContent)`, &fixed)
	if !fixed {
		var text string
		e.js(`document.querySelector("`+row+` .hcard.assets").textContent`, &text)
		t.Errorf("investment_income NIER: the assets card says %q", text)
	}
	var assets string
	e.js(`document.querySelector("article[data-projection='p2'] .hcard.assets").textContent`, &assets)
	if strings.Contains(assets, "No investment income") || strings.Contains(assets, "Reinvests with") || !strings.Contains(assets, "No reinvestment strategy") {
		t.Errorf("investment_income Asset_Portfolio, strategy None: the assets card says %q", assets)
	}

	// Scenarios 1-5 of a set of 3: one quiet line, no warning tag.
	e.wait(`!!document.querySelector("` + row + ` [data-past-end]")`)
	var sc struct {
		Text string
		Tags int
	}
	e.js(`({ text: document.querySelector("`+row+` .hcard.scenarios").textContent, tags: document.querySelectorAll("`+row+` .hcard.scenarios .tag").length })`, &sc)
	if sc.Tags != 0 || !strings.Contains(sc.Text, "The set has 3 scenarios; scenario 4 is past its end, so the run would stop.") || strings.Contains(sc.Text, "can't be read") {
		t.Errorf("scenarios 1-5 of 3: the card says %q with %d tags", sc.Text, sc.Tags)
	}
	// Once the products are read, that card's line is the one note: no
	// Skips line, no Can't run line, and no misleading reason from a
	// product read without the scenarios (ulsg reads a scenario rate).
	e.wait(`document.querySelector("#home-run-queue").title === "" && !!document.querySelector("[data-run='e2e_run']") && document.querySelector("[data-run='e2e_run']").disabled`)
	var notes struct {
		PerRow  []int
		Skips   bool
		CantRun int
		Choose  bool
	}
	e.js(`({ perRow: [...document.querySelectorAll("article.hrow")].map((r) => r.textContent.split("past its end").length - 1),
		skips: !!document.getElementById("home-skips"), cantRun: document.querySelectorAll("[data-cant-run]").length,
		choose: /choose interest rate scenarios/i.test(document.getElementById("main").textContent) })`, &notes)
	if len(notes.PerRow) != 2 || notes.PerRow[0] != 1 || notes.PerRow[1] != 1 || notes.Skips || notes.CantRun != 0 || notes.Choose {
		t.Errorf("scenarios past the end: want one note a row, got %+v", notes)
	}

	// The load filter keeps 18 of the 29 records.
	e.wait(`/record/.test(document.querySelector("` + row + ` [data-product='preneed'] .hrecs").textContent)`)
	var recs string
	e.js(`document.querySelector("`+row+` [data-product='preneed'] .hrecs").textContent`, &recs)
	if recs != "18 records" {
		t.Errorf("preneed keeps 18 of 29 records: Home says %q", recs)
	}
	e.noErrors("home reads as the run")
}

// All runs: a finished run with no scenario list counts one scenario, and
// the portfolios' folder is not listed among the products.
func TestG1AllRunsColumns(t *testing.T) {
	e := newEnv(t)
	out := filepath.Join(filepath.Dir(e.td), "out")
	for _, rel := range []string{"aggregate_summary.csv", "preneed/aggregate_summary.csv", "term/aggregate_summary.csv", "assets/s_main/asset_cashflows.csv"} {
		p := filepath.Join(out, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x\n"), 0o644)
	}
	e.open("/outputs/runs")
	e.wait(`document.querySelectorAll("table.runs tbody tr").length === 1`)
	var cells []string
	e.js(`[...document.querySelectorAll("table.runs tbody tr td")].map((c) => c.textContent)`, &cells)
	if len(cells) < 6 || cells[3] != "preneed, term" || cells[4] != "1" {
		t.Errorf("the run's row: %q", cells)
	}
	e.noErrors("all runs")
}

// Projection › Output: a run file that leaves out load_report writes the
// load report, and the page shows it on.
func TestG1LoadReportOnByDefault(t *testing.T) {
	e := newEnv(t)
	e.open("/projection")
	e.waitReadback([]string{"Projects "})
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.projGo("output")
	e.wait(`!!document.querySelector("#output-card #field-load_report input")`)
	var on struct{ Report, Seriatim bool }
	e.js(`({ report: document.querySelector("#field-load_report input").checked, seriatim: document.querySelector("#field-seriatim input").checked })`, &on)
	if !on.Report || on.Seriatim {
		t.Errorf("load_report left out: the switch is %v (seriatim %v)", on.Report, on.Seriatim)
	}
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.noErrors("load report default")
}
