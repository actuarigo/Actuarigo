//go:build e2e

package e2e

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

func TestUF1bComputedRowsKeepUnsavedEdits(t *testing.T) {
	serial(t)
	release, restore := gui.HoldRunsForTest()
	defer restore()
	defer release()
	e, _ := up2bEnv(t)
	e.open("/valuation/a_stat/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.wait(`document.getElementById("runpanel-bar")?.dataset.running === "yes"`)
	e.clickSel(`#rail a[href="#/valuation/a_stat/covered"]`)
	const election = `[data-row="setting:elections=vm20_early@a"] input[type=checkbox]`
	var before bool
	e.js(`document.querySelector(`+jsString(election)+`).checked`, &before)
	e.clickSel(election)
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	release()
	e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]')`)
	e.wait(`!!document.querySelector('[data-counts="a"] tbody [data-value]')`)
	var result struct{ On, Unsaved bool }
	e.js(`({ On: document.querySelector(`+jsString(election)+`).checked,
		Unsaved: !document.getElementById("unsaved").classList.contains("hidden") })`, &result)
	if result.On == before || !result.Unsaved {
		t.Errorf("the VM-20 election's unsaved change was lost: %+v", result)
	}
	e.noErrors("Covered business refreshed during an edit")
}
