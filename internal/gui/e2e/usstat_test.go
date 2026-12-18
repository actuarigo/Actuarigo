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

// usStatProjection is a projection with one whole life line, the us_stat
// fixture line's records (testdata/us_stat/, USL01_5a), on legacy US
// statutory reserves with the settings file BASIS.
const usStatProjection = `valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
lines_of_business:
  - {name: us_wl, product: whole_life, inforce: us_stat/fixture_wl.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_wl.yaml, reserve_method: us_stat, statutory_basis: BASIS}
`

// The US statutory reserve method, set by the product's keys (USL01_5a,
// PJ1b): a statutory_basis that names no file makes Check report it; the
// fixture's settings file instead checks, runs, and Outputs shows
// reserve_eom in the run's aggregate_cashflows.csv, the reserves the run
// outside the GUI writes. The projection page has no Reserves row.
func TestUSStatReservesRun(t *testing.T) {
	e := newEnvWith(t, strings.Replace(usStatProjection, "BASIS", "us_stat/no_such_basis.yaml", 1))
	run := filepath.Join(e.td, "e2e_run.yaml")
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nout: "+out+"\nlines: [us_wl]\n"), 0o644)

	// A bad statutory_basis path: Check names it.
	e.open("/projection?s=statements")
	e.wait(`!!document.getElementById("statement-settings")`)
	var reservesRow bool
	e.js(`!!document.querySelector("#field-reserves, select[aria-label='Reserves']")`, &reservesRow)
	if reservesRow {
		t.Error("the projection page has a Reserves row")
	}
	e.open("/projection")
	e.wait(`!!document.getElementById("proj-check")`)
	e.js(`(async () => { await new Promise(r => setTimeout(r, 300)); document.getElementById("proj-check").click(); return true; })()`, nil)
	e.wait(`!!document.getElementById("check-errors")`)
	var text string
	e.js(`document.getElementById("runpanel-notice").textContent`, &text)
	if !strings.Contains(text, "Check found:") || !strings.Contains(text, "Legacy US statutory settings file") || !strings.Contains(text, "no_such_basis.yaml") {
		t.Errorf("Check on a bad statutory_basis: %q", text)
	}
	e.screenshot("usstat_check_bad_basis")
	e.clickSel("#runpanel-notice button.x")
	e.wait(`document.getElementById("runpanel").classList.contains("hidden")`)
	if err := os.WriteFile(filepath.Join(e.td, "e2e_projection.yaml"), []byte(strings.Replace(usStatProjection, "BASIS", "us_stat/fixture_basis.yaml", 1)), 0o644); err != nil {
		t.Fatal(err)
	}

	// The fixture's settings file: Check passes, Run, and Outputs shows reserve_eom.
	e.open("/projection")
	e.checkRun()
	e.runFromPage(out)
	pageOut, n := e.sameAsCLI(run)
	if pageOut != out || n < 3 {
		t.Errorf("the run wrote %d files to %s, want 3 or more to %s", n, pageOut, out)
	}
	e.open("/outputs/latest")
	e.wait(`[...document.querySelectorAll("#main .outlist a")].some((a) => a.textContent.startsWith("aggregate_cashflows.csv"))`)
	e.js(`(() => { [...document.querySelectorAll("#main .outlist a")].find((a) => a.textContent.startsWith("aggregate_cashflows.csv")).click(); return true; })()`, nil)
	e.wait(`!!document.querySelector('[data-file="aggregate_cashflows.csv"] table')`)
	var head []string
	e.js(`[...document.querySelectorAll('[data-file="aggregate_cashflows.csv"] table thead th')].map((th) => th.textContent)`, &head)
	i := slices.Index(head, "reserve_eom")
	if i < 0 {
		t.Fatalf("aggregate_cashflows.csv in Outputs has no reserve_eom: %v", head)
	}
	var first string
	e.js(`document.querySelector('[data-file="aggregate_cashflows.csv"] table tbody tr').cells[`+strconv.Itoa(i)+`].textContent`, &first)
	if first == "" || strings.Trim(first, "0.") == "" {
		t.Errorf("reserve_eom in the first row: %q, want the us_stat reserve", first)
	}
	e.screenshot("usstat_outputs_reserve")
	e.noErrors("us_stat reserves")
}
