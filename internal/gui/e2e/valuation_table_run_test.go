//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// A run starting and finishing while a curve's table page holds an unsaved
// edit: the page is not redrawn, the edit and its unsaved mark stay.
func TestValuationTableEditSurvivesRun(t *testing.T) {
	serial(t) // HoldRunsForTest holds every server's runs in the process
	release, restore := gui.HoldRunsForTest()
	defer restore()
	defer release()
	e := newModelEnv(t, "e2e_run.yaml", ebsRunFile, ownTableFixture)
	openOwnTable(e)
	cell := "[data-table-page-of] input[data-row='2'][data-col='0']"
	e.typeIn(cell, "0.036")
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	e.js(`(document.querySelector(`+jsString(cell)+`).dataset.kept = "yes", true)`, nil)
	e.js(`(async () => { const { api } = await import("./api.js"); await api.runValuation("ebs"); (await import("./shell.js")).runPanel.follow(); return true; })()`, nil)
	e.wait(`document.getElementById("runpanel-bar")?.dataset.running === "yes"`)
	release()
	e.wait(`!!document.querySelector('#runpanel [data-state="done"]')`)
	// The page's status read after the run's end has come and gone.
	e.js(`new Promise((r) => setTimeout(() => r(true), 1500))`, nil)
	var page struct {
		Value, Kept string
		Unsaved     bool
		Hash        string
	}
	e.js(`(() => { const c = document.querySelector(`+jsString(cell)+`); return {Value: c ? c.value : "", Kept: c ? c.dataset.kept || "" : "", Unsaved: !document.getElementById("unsaved").classList.contains("hidden"), Hash: location.hash}; })()`, &page)
	if page.Value != "0.036" || page.Kept != "yes" || !page.Unsaved || page.Hash != "#/valuation/ebs/scenarios/table:sba_curve" {
		t.Fatalf("the table page after a run: %+v", page)
	}
	// Saved, the edit is written.
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	csv := filepath.Join(e.td, "reporting", "ebs", "reporting", "ebs", "curves", "2026-01-31", "risk_free.csv")
	if raw, _ := os.ReadFile(csv); !strings.Contains(string(raw), "5y,0.036") {
		t.Fatalf("the table after the save:\n%s", raw)
	}
	e.noErrors("a run while a table page was edited")
}
