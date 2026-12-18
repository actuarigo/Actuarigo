//go:build e2e

package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAppFixB09(t *testing.T) {
	e := appFixStarter(t)
	e.open("/sensitivities/new")
	e.typeIn("#sensName", "walk_sensitivity")
	e.pick("#main", "Choose products")
	e.clickSel(`#main input[type=checkbox][aria-label="us_wl"]`)
	e.click("#main", "Create")
	e.wait(`location.hash.startsWith("#/sensitivity/walk_sensitivity")`)
	e.open("/projection?s=sensitivities")
	const chip = `input[aria-label="walk_sensitivity"]`
	e.wait(`document.querySelector(` + jsString(chip) + `)?.checked`)
	e.clickSel(chip)
	e.appFixSave()
	e.reload()
	e.wait(`!!document.querySelector('[data-sens-run="no"]') && ` + quiet)
	e.act(`(() => { document.querySelector(` + jsString(`#field-sensitivities_run`) + `).scrollIntoView({block:"center"}); return true; })()`)
	var base bool
	e.js(`document.querySelector('[data-sens-run="no"] input[aria-label="Run sensitivities"]')?.checked === false && !document.querySelector(`+jsString(chip+":checked")+`)`, &base)
	if !base {
		e.screenshot("b09_before")
		t.Fatal("the projection reopens without Base only")
	}
	e.screenshot("b09_after")
	// Run the starter block the test's sensitivity changes. This still
	// distinguishes Base only from accidentally running that sensitivity,
	// without running every other block on a busy test machine.
	e.projGo("liabilities")
	e.pickRuns("block:us_wl")
	e.appFixSave()
	e.projGo("summary")
	e.pressRun()
	out := filepath.Join(e.td, "output")
	if _, err := os.Stat(filepath.Join(out, "us_wl", "aggregate_summary.csv")); err != nil {
		t.Fatalf("the base projection produced no summary: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "sensitivities", "walk_sensitivity")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a base-only run wrote the sensitivity or could not verify its absence: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "sensitivity_summary.csv")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a base-only run wrote a sensitivity summary or could not verify its absence: %v", err)
	}
}
