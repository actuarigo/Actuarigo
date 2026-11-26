//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// usStatProjection is a projection with one whole life line, the us_stat
// fixture line's records (testdata/us_stat/, USL01_5a), on the run's
// reserves.
const usStatProjection = `valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
lines_of_business:
  - {name: us_wl, product: whole_life, inforce: us_stat/fixture_wl.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_wl.yaml}
`

// The US statutory reserve method on the projection page (USL01_5a): a
// reserve file on method us_stat whose valuation_basis names no file is
// picked in Reserves, saved, and Check reports the valuation_basis error;
// the us_stat reserve file picked instead checks, runs, and Outputs shows
// reserve_eom in the run's aggregate_cashflows.csv, the reserves the run
// outside the GUI writes.
func TestUSStatReservesRun(t *testing.T) {
	e := newEnvWith(t, usStatProjection)
	run := filepath.Join(e.td, "e2e_run.yaml")
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(filepath.Join(e.td, "reserves", "us_stat.yaml"), []byte("method: us_stat\nvaluation_basis: ../us_stat/fixture_basis.yaml\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "reserves", "us_stat_bad.yaml"), []byte("method: us_stat\nvaluation_basis: ../us_stat/no_such_basis.yaml\n"), 0o644)
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nreserves: reserves/reserves.yaml\nnonforfeiture: none\nfinancials: none\nout: "+out+"\nlines: [us_wl]\n"), 0o644)

	pick := func(file string) {
		t.Helper()
		e.open("/projection")
		e.wait(`!!document.querySelector("select[aria-label='Reserves'] option[value='` + file + `']")`)
		e.js(`(() => { const s = document.querySelector("select[aria-label='Reserves']"); s.value = "`+file+`"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
		var saved bool
		e.js(saveClick, &saved)
		if !saved {
			t.Fatal("the projection page did not save")
		}
		if rf, err := runner.LoadRunFile(run); err != nil || rf.Reserves != file {
			t.Fatalf("the run file's reserves after the page: %q (%v), want %s", rf.Reserves, err, file)
		}
	}

	// A bad valuation_basis path: Check names it.
	pick("reserves/us_stat_bad.yaml")
	e.open("/projection")
	e.wait(`!!document.getElementById("proj-check")`)
	e.js(`(async () => { await new Promise(r => setTimeout(r, 300)); document.getElementById("proj-check").click(); return true; })()`, nil)
	e.wait(`!!document.getElementById("check-errors")`)
	var text string
	e.js(`document.getElementById("runpanel-notice").textContent`, &text)
	if !strings.Contains(text, "Check found:") || !strings.Contains(text, "valuation_basis") || !strings.Contains(text, "no_such_basis.yaml") {
		t.Errorf("Check on a bad valuation_basis: %q", text)
	}
	e.screenshot("usstat_check_bad_basis")
	e.clickSel("#runpanel-notice button.x")
	e.wait(`document.getElementById("runpanel").classList.contains("hidden")`)

	// The us_stat reserve file: Check passes, Run, and Outputs shows reserve_eom.
	pick("reserves/us_stat.yaml")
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
