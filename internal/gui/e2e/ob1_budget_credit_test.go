//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// OB1: a Specified credit strategy crediting its option budget. Credit
// is: The option budget hides Credit, by policy year and shows Option
// budget is with its rows; Scenario rate saved and reloaded keeps the choice and
// the rate; Specified again, saved and reloaded, leaves no renewal on the
// strategy.
func TestStrategyCreditsBudget(t *testing.T) {
	e := newEnvWith(t, strategyScenarios)
	l := kitStrategyLines[0]
	e.open("/product/fia/strategies")
	e.wait(`!!document.querySelector("[data-add-strategy]")`)
	e.clickSel("[data-add-strategy]")
	e.wait(`!!document.querySelector(".kstrat[data-strategy='']")`)
	e.typeIn("[data-field=Name] input", "BUDGET")
	e.js(`(() => { const s = document.querySelector("select[aria-label=Method]"); s.value = "specified"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`!!document.querySelector('[data-row="renewal"]') && !!document.querySelector("[data-row=credit_by_policy_year]")`)
	var first string
	e.js(`document.querySelector('[data-row="renewal"] input:checked').value`, &first)
	if first != "specified" {
		t.Errorf("a new specified strategy's Credit is: %q, want specified", first)
	}
	e.clickSel(`[data-row="renewal"] label[data-value=budget]`)
	e.wait(`!!document.querySelector('[data-row="renewal.budget"]') && !document.querySelector("[data-row=credit_by_policy_year]")`)
	var shown struct{ Solve, Pricing, Guaranteed bool }
	e.js(`({ Solve: !!document.querySelector('[data-row="renewal.solve"]'), Pricing: [...document.querySelectorAll("#main .kgroup > .gh")].some(g => g.textContent === "Option pricing"),
		Guaranteed: !!document.querySelector('[data-varied="renewal.guaranteed"]') })`, &shown)
	if shown.Solve || shown.Pricing || shown.Guaranteed {
		t.Errorf("crediting the budget shows a renewal row it does not read: %+v", shown)
	}
	// Nothing filled in: the budget blank (a budget of 0), then Scenario rate with
	// no tenor chosen (its rate, 0) until one is picked.
	var blank struct{ Checked, Note string }
	e.js(`({ Checked: (document.querySelector('[data-row="renewal.budget"] input:checked') || {}).value || "", Note: (document.querySelector('[data-row="renewal.budget"] .lbl small') || {}).textContent || "" })`, &blank)
	if blank.Checked != "" || blank.Note != "Blank: a budget of 0" {
		t.Errorf("the option budget chosen, nothing typed: %+v", blank)
	}
	e.wait(`document.getElementById("page-title").textContent === "BUDGET"`)
	e.save()
	if txt := strategyText(t, filepath.Join(e.td, l.basis), "BUDGET"); !strings.Contains(txt, "budget: {}") || strings.Contains(txt, "budget: specified") {
		t.Errorf("the option budget left blank, the saved strategy:\n%s", txt)
	}
	e.clickSel(`[data-row="renewal.budget"] label[data-value=rate]`)
	e.wait(`document.querySelector('[data-row="renewal.budget"] input:checked').value === "rate" && (document.querySelector('[data-row="renewal.budget.rate"] .lbl small') || {}).textContent === "Blank: a rate of 0"`)
	var tenor string
	e.js(`(() => { const s = document.querySelector('select[aria-label="Scenario tenor"]'); s.value = [...s.options].find(o => !o.disabled && o.value).value; s.dispatchEvent(new Event("change")); return s.value; })()`, &tenor)
	e.wait(`!(document.querySelector('[data-row="renewal.budget.rate"] .lbl small') || {}).textContent`)
	e.wait(`document.getElementById("page-title").textContent === "BUDGET"`)
	e.kitShot("OB1_fia_strategy_credits_budget")
	e.save()
	txt := strategyText(t, filepath.Join(e.td, l.basis), "BUDGET")
	for _, want := range []string{"method: specified", "renewal:", "budget: {rate: {tenor: " + tenor + "}}"} {
		if !strings.Contains(txt, want) {
			t.Errorf("the saved strategy has no %q:\n%s", want, txt)
		}
	}
	if strings.Contains(txt, "credit_by_policy_year") || strings.Contains(txt, "solve:") || strings.Contains(txt, "term_months") {
		t.Errorf("the saved strategy credits its budget and keeps another key:\n%s", txt)
	}

	// Reloaded: the list row, then the sub-page as saved.
	e.open("/product/fia/strategies")
	e.wait(`!!document.querySelector('[data-index-strategies] a.row[data-item=BUDGET]')`)
	var line string
	e.js(`document.querySelector('[data-index-strategies] a.row[data-item=BUDGET] small').textContent`, &line)
	if !strings.Contains(line, "credit the option budget") {
		t.Errorf("BUDGET's line %q", line)
	}
	e.clickSel(`[data-index-strategies] a.row[data-item=BUDGET]`)
	e.wait(`!!document.querySelector("[data-strategy=BUDGET]") && !!document.querySelector('[data-row="renewal"] input:checked')`)
	var got struct {
		Credit, Budget string
		Grid           bool
		Words          string
	}
	e.wait(`!!document.querySelector("[data-readback] [data-words]") && document.querySelector("[data-readback] [data-words]").textContent.includes("option budget")`)
	e.js(`({ Credit: document.querySelector('[data-row="renewal"] input:checked').value, Budget: document.querySelector('[data-row="renewal.budget"] input:checked').value,
		Grid: !!document.querySelector("[data-row=credit_by_policy_year]"), Words: document.querySelector("[data-readback] [data-words]").textContent })`, &got)
	if got.Credit != "budget" || got.Budget != "rate" || got.Grid || !strings.Contains(got.Words, "scenario rate") || strings.Contains(got.Words, "renewal.") {
		t.Errorf("reloaded: %+v", got)
	}

	// Specified again: saved and reloaded, no renewal on the strategy.
	e.clickSel(`[data-row="renewal"] label[data-value=specified]`)
	e.wait(`!document.querySelector('[data-row="renewal.budget"]') && !!document.querySelector("[data-row=credit_by_policy_year]")`)
	e.save()
	if txt := strategyText(t, filepath.Join(e.td, l.basis), "BUDGET"); strings.Contains(txt, "renewal") || !strings.Contains(txt, "method: specified") {
		t.Errorf("specified again, the saved strategy:\n%s", txt)
	}
	e.open("/product/fia/strategies")
	e.wait(`!!document.querySelector('[data-index-strategies] a.row[data-item=BUDGET]')`)
	e.clickSel(`[data-index-strategies] a.row[data-item=BUDGET]`)
	e.wait(`!!document.querySelector("[data-strategy=BUDGET]") && document.querySelector('[data-row="renewal"] input:checked').value === "specified"`)

	// The budget does not cross to another method: crediting the budget on
	// Scenario rate, then Cap saves no renewal; Specified again brings the budget back.
	e.clickSel(`[data-row="renewal"] label[data-value=budget]`)
	e.wait(`!!document.querySelector('[data-row="renewal.budget"]')`)
	e.clickSel(`[data-row="renewal.budget"] label[data-value=rate]`)
	e.wait(`document.querySelector('[data-row="renewal.budget"] input:checked').value === "rate"`)
	setMethod := func(m string) {
		e.js(`(() => { const s = document.querySelector("select[aria-label=Method]"); s.value = "`+m+`"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	}
	setMethod("cap")
	e.wait(`!!document.querySelector('[data-row="renewal.solve"]') && document.querySelector('[data-row="renewal.solve"] input:checked').value === ""`)
	e.save()
	if txt := strategyText(t, filepath.Join(e.td, l.basis), "BUDGET"); strings.Contains(txt, "renewal") || !strings.Contains(txt, "method: cap") {
		t.Errorf("changed to cap, the saved strategy:\n%s", txt)
	}
	setMethod("specified")
	e.wait(`!!document.querySelector('[data-row="renewal"] input:checked') && document.querySelector('[data-row="renewal"] input:checked').value === "budget" && document.querySelector('[data-row="renewal.budget"] input:checked').value === "rate"`)
	e.noErrors("a strategy crediting its budget")
}
