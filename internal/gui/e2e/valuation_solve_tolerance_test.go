//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// PF3 test 8: the EBS valuation's Assets page has the solve tolerance row
// in a group of its own, Solve, in currency units, its small print the
// as decided; blank shows the plan's 1,000 (the input's placeholder
// 1000); 250 typed, saved and the
// page opened again shows 250, the valuation's file holds it, and the next
// run's solve read-back says the solves stopped at 250.
func TestValuationSolveTolerance(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	dir := filepath.Join(e.td, "reporting", "ebs")
	setupFile := filepath.Join(dir, "reporting", "setup.yaml")
	row := `document.querySelector('[data-row="setting:solve_tolerance"]')`
	e.open("/valuation/ebs/assets")
	e.wait(`document.getElementById("page-title").textContent === "Assets" && !!` + row)
	if got := e.valuationGroups()["Solve"]; strings.Join(got, "|") != "Solve tolerance" {
		t.Errorf("Assets › Solve: %v", got)
	}
	var r struct{ Small, Unit, Value, Blank string }
	e.js(`(() => { const r = `+row+`, i = r.querySelector("input"); return {Small: (r.querySelector(".lbl small") || {}).textContent || "",
		Unit: r.textContent.includes("currency units") ? "currency units" : "", Value: i.value, Blank: i.placeholder}; })()`, &r)
	const small = "How close to zero the lowest month-end asset value must be for a scenario's solve to stop. Blank: 1,000. 0 or less: 0.01."
	if r.Small != small || r.Unit != "currency units" || r.Value != "" || r.Blank != "1000" {
		t.Errorf("the row, blank: %+v", r)
	}
	valuationRuleCheck(e, "Assets with the solve tolerance")

	e.typeIn(`[data-row="setting:solve_tolerance"] input`, "250")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	raw, err := os.ReadFile(setupFile)
	if err != nil || !strings.Contains(string(raw), "solve_tolerance: 250") {
		t.Fatalf("the valuation's file (%v):\n%s", err, raw)
	}
	e.open("/home")
	e.open("/valuation/ebs/assets")
	e.wait(`!!` + row + ` && ` + row + `.querySelector("input").value === "250"`)
	e.noErrors("the solve tolerance saved")

	// The next run (the close made as TestValuationRun makes it, with the
	// fixture's curves): each run-off solve's read-back names the tolerance
	// it stopped at.
	model := filepath.Join(dir, "projection.yaml")
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(st, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model, session.Options("e2e", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.New(period.Model{Projection: model, Files: map[string][]string{"market": {filepath.Join(dir, "reporting/market.yaml")}}}, "2026-01-31", "none")
	if err != nil {
		t.Fatal(err)
	}
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="ebs"] [data-run-valuation]')`)
	e.clickSel(`[data-valuation="ebs"] [data-run-valuation]`)
	e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]')`)
	if c, err = f.Get("2026-01-31"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"ebs/bel_sba/block=deal_7", "ebs/lapse/stress=lapse_up/block=deal_7", "ebs/lapse/stress=lapse_down/block=deal_7"} {
		out, err := rungraph.ReadScalars(filepath.Join(c.Dir, period.ResultsFolder), id)
		if err != nil {
			t.Fatal(err)
		}
		if notes := strings.Join(out.Notes, "\n"); !strings.Contains(notes, "Solve: on · ") || !strings.Contains(notes, " · tolerance 250") {
			t.Errorf("%s's read-back:\n%s", id, notes)
		}
	}
}
