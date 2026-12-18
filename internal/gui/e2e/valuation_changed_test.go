//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// inputRows are an open input's rows as the page draws them:
// "label|earlier|this".
const inputRows = `(key) => [...document.querySelectorAll('li[data-input="' + key + '"] [data-input-rows] tr[data-name]')].map((r) => [...r.children].map((c) => c.textContent).join("|"))`

// CL1d on the EBS fixture: a close run, a product's assumptions edited and
// the next close made with the earlier one not signed off: Results' What
// changed opens the whole list, the assumptions file by its product's name,
// and its rows the input's label with the earlier and the new value. The
// earlier close signed off from the strip and this one run: on the
// Analysis of change the non-economic step's line opens its inputs (the
// assumptions file, its rows the same), another step's says none
// differs.
func TestWhatChanged(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	_, dir := signOffFolder(t, e)
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run")`)
	if e.has("[data-changed-link]") {
		t.Error("a first close's What changed")
	}
	e.clickSel("#valuation-run")
	e.waitRun(`/^2026-01-31\|Ran /.test(` + cells + `[0])`)
	e.afterRun(`!!document.getElementById("results-sign")`)

	// The product's assumptions edited, the next close made.
	term := filepath.Join(dir, "term.yaml")
	raw, err := os.ReadFile(term)
	if err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(string(raw), "rate: 60.00", "rate: 65.00", 1) // the maintenance per policy item
	if next == string(raw) {
		t.Fatal("the fixture's maintenance line moved")
	}
	if err := os.WriteFile(term, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
	e.clickSel("#results-new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	e.typeIn(`dialog[open] [data-close-input]`, "2026-04-30")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `.length === 2`)

	// Results, the earlier close not signed off: What changed.
	e.wait(`document.querySelector("[data-changed-link]")?.textContent === "What changed" && !!document.querySelector("[data-unsigned]")`)
	e.clickSel("[data-changed-link]")
	e.wait(`document.querySelector("[data-changed-list] h3")?.textContent === "Inputs that differ from the 2026-01-31 close"`)
	var listed []string
	e.js(`[...document.querySelectorAll("[data-changed-list] li[data-input]")].map((li) => li.dataset.input + "|" + li.querySelector(".vin-head").textContent)`, &listed)
	if !slices.Equal(listed, []string{"term.yaml|term assumptionsterm.yamlChanged"}) {
		t.Fatalf("What changed: %v", listed)
	}
	e.clickSel(`[data-changed-list] li[data-input="term.yaml"] summary`)
	e.wait(`!!document.querySelector('[data-changed-list] li[data-input="term.yaml"] details[open] [data-input-rows] tr[data-name]')`)
	var rows []string
	e.js(`(`+inputRows+`)("term.yaml")`, &rows)
	if !slices.Equal(rows, []string{"Maintenance per policy › Rate|60|65"}) {
		t.Errorf("the assumptions file's rows: %v", rows)
	}
	var heads []string
	e.js(`[...document.querySelectorAll('li[data-input="term.yaml"] [data-input-rows] th')].map((c) => c.textContent)`, &heads)
	if !slices.Equal(heads, []string{"Input", "2026-01-31 close", "2026-04-30 close"}) {
		t.Errorf("the rows' columns: %v", heads)
	}
	e.vpShot("cl1d_results_what_changed")
	e.ruleCheck("Results' What changed")

	// The earlier close signed off from the strip, then this one run.
	e.clickSel(`.kr-period[data-close="2026-01-31"]`)
	e.wait(`!!document.getElementById("results-sign")`)
	e.clickSel("#results-sign")
	e.wait(`!!document.querySelector("dialog[open] [data-sign-name]")`)
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `[0].startsWith("2026-01-31|Signed off")`)
	e.open("/valuation/ebs/change")
	e.wait(`!!document.getElementById("change-run")`)
	e.clickSel("#change-run")
	e.waitRun(`!!document.querySelector("#valuation-change [data-change-view]")`)
	e.afterRun(`!!document.querySelector('[data-step-inputs="non_economic"]')`)
	var toggles []string
	e.js(`[...document.querySelectorAll("[data-step-inputs]")].map((b) => b.dataset.stepInputs + "|" + b.textContent)`, &toggles)
	if len(toggles) != 8 || toggles[0] != "model_setup|Inputs that differ" || slices.ContainsFunc(toggles, func(x string) bool { return strings.HasPrefix(x, "other_inputs") }) {
		t.Errorf("the steps' toggles: %v", toggles)
	}
	e.clickSel(`[data-step-inputs="non_economic"]`)
	e.wait(`!!document.querySelector('tr[data-step-list="non_economic"] li[data-input="term.yaml"]')`)
	e.clickSel(`tr[data-step-list="non_economic"] li[data-input="term.yaml"] summary`)
	e.wait(`!!document.querySelector('tr[data-step-list="non_economic"] details[open] [data-input-rows] tr[data-name]')`)
	e.js(`(`+inputRows+`)("term.yaml")`, &rows)
	if !slices.Equal(rows, []string{"Maintenance per policy › Rate|60|65"}) {
		t.Errorf("the step's assumptions rows: %v", rows)
	}
	e.js(`(() => { document.querySelector('tr[data-name="non_economic"]').scrollIntoView({ block: "start" }); return true; })()`, nil)
	e.vpShot("cl1d_step_list")
	e.clickSel(`[data-step-inputs="model_setup"]`)
	e.wait(`document.querySelector('tr[data-step-list="model_setup"]')?.textContent === "No input differs in this step."`)
	e.js(`(() => { window.scrollTo(0, 0); return true; })()`, nil)
	e.vpShot("cl1d_step_none")
	// Closed again: the line beneath it goes.
	e.clickSel(`[data-step-inputs="model_setup"]`)
	e.wait(`!document.querySelector('tr[data-step-list="model_setup"]')`)
	e.ruleCheck("the Analysis of change's inputs")
	e.noErrors("What changed")
}
