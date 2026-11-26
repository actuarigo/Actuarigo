//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// OB2: the hedge of the index strategies, and the credit of a strategy
// crediting its option budget grown over the term, on both products' pages.

// ob2Projection is both indexed products on the interest rate scenarios
// of tenors 3m, 5y and 10y (interest_scenarios_3.yaml), or with none
// (interest false: the index scenarios only).
func ob2Projection(interest bool) string {
	rates := "  interest: interest_scenarios_3.yaml\n"
	if !interest {
		rates = ""
	}
	return "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nscenarios:\n" + rates + "  index: index_scenarios.yaml\n  run: 1\nlines_of_business:\n" +
		"  - {name: fia, product: fia, inforce: modelpoints_fia.csv, inforce_layout: inforce/actuarigo_fia.yaml, assumptions: liability_assumptions_fia.yaml}\n" +
		"  - {name: iul, product: iul, inforce: modelpoints_iul.csv, inforce_layout: inforce/actuarigo_iul.yaml, assumptions: liability_assumptions_iul.yaml}\n"
}

// addBudgetStrategy adds a strategy BUDGET on line's Index strategies,
// a specified credit crediting its option budget, and leaves its sub-page
// open.
func (e *env) addBudgetStrategy(line string) {
	e.t.Helper()
	e.open("/product/" + line + "/strategies")
	e.wait(`!!document.querySelector("[data-add-strategy]")`)
	e.clickSel("[data-add-strategy]")
	e.wait(`!!document.querySelector("[data-strategy=STRATEGY]")`)
	e.typeIn("[data-field=Name] input", "BUDGET")
	e.js(`(() => { const s = document.querySelector("select[aria-label=Method]"); s.value = "specified"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`!!document.querySelector('[data-row="renewal"]')`)
	e.clickSel(`[data-row="renewal"] label[data-value=budget]`)
	e.wait(`!!document.querySelector('[data-row="renewal.budget"]')`)
}

// growthText is the strategy page's read-only growth row ("" when none).
func (e *env) growthText() string {
	e.t.Helper()
	var got string
	e.js(`(() => { const r = document.querySelector("[data-growth]"); return r ? r.querySelector(".val").textContent : ""; })()`, &got)
	return got
}

// On a strategy crediting its option budget, on each product: the
// read-only row under Crediting term says what the budget grows at, and
// follows the term as it is edited: between the 3 month and 5 year
// columns for the blank 12 months, the term's length at 60 months, the
// nearest at 180; the option budget's third choice reads Scenario rate, its
// row Scenario tenor, its dropdown the tenors in words; the read-back says
// the budget is grown over the term. With no interest rate scenarios:
// No growth.
func TestStrategyBudgetGrowthRow(t *testing.T) {
	e := newEnvWith(t, ob2Projection(true))
	for _, line := range []string{"fia", "iul"} {
		e.addBudgetStrategy(line)
		e.wait(`!!document.querySelector("[data-growth]")`)
		var row struct{ Label, Group string }
		e.js(`(() => { const r = document.querySelector("[data-growth]"); return { Label: r.querySelector(".lbl").textContent, Group: r.closest("[data-group]").dataset.group }; })()`, &row)
		if row.Label != "Credit grows over the term at" || row.Group != "Crediting method" {
			t.Errorf("%s: the growth row %+v", line, row)
		}
		if got := e.growthText(); got != "The 1 year scenario rate, between the 3 month and 5 year columns" {
			t.Errorf("%s: a blank term (12 months): %q", line, got)
		}
		e.typeIn(`[data-row="term_months"] input`, "60")
		e.wait(`document.querySelector("[data-growth] .val").textContent.includes("5 year")`)
		if got := e.growthText(); got != "The 5 year scenario rate, the term's length" {
			t.Errorf("%s: a 60-month term: %q", line, got)
		}
		e.typeIn(`[data-row="term_months"] input`, "180")
		e.wait(`document.querySelector("[data-growth] .val").textContent.includes("nearest")`)
		if got := e.growthText(); got != "The 10 year scenario rate, the nearest to the term's length" {
			t.Errorf("%s: a 180-month term: %q", line, got)
		}
		// The scenario rate choice's words.
		var words struct {
			Choice  string
			Row     string
			Options []string
		}
		e.js(`document.querySelector('[data-row="renewal.budget"] label[data-value=rate]').textContent`, &words.Choice)
		e.clickSel(`[data-row="renewal.budget"] label[data-value=rate]`)
		e.wait(`!!document.querySelector('select[aria-label="Scenario tenor"]')`)
		e.js(`({ Choice: document.querySelector('[data-row="renewal.budget"] label[data-value=rate]').textContent,
			Row: document.querySelector('[data-row="renewal.budget.rate"] .lbl span').textContent,
			Options: [...document.querySelector('select[aria-label="Scenario tenor"]').options].filter(o => o.value).map(o => o.textContent) })`, &words)
		if words.Choice != "Scenario rate" || words.Row != "Scenario tenor" || strings.Join(words.Options, "|") != "3 months|5 years|10 years" {
			t.Errorf("%s: the scenario rate choice's words %+v", line, words)
		}
		e.wait(`!!document.querySelector("[data-readback] [data-words]") && document.querySelector("[data-readback] [data-words]").textContent.includes("grown over the term")`)
		e.save()
	}
	e.noErrors("the growth row")

	none := newEnvWith(t, ob2Projection(false))
	for _, line := range []string{"fia", "iul"} {
		none.addBudgetStrategy(line)
		none.wait(`!!document.querySelector("[data-growth]")`)
		if got := none.growthText(); got != "No growth: the projection has no interest rate scenarios" {
			t.Errorf("%s, no interest rate scenarios: %q", line, got)
		}
		none.save()
	}
}

// Hedging on each product's Index strategies: the group's two-way
// choices; the payoff of the options held at the valuation date shown only
// with the hedge On; On and Included saved and reloaded are kept; Off
// saved leaves the file with no hedge keys. The read-back says each.
func TestHedgingGroup(t *testing.T) {
	e := newEnvWith(t, ob2Projection(true))
	for _, l := range kitStrategyLines {
		read := func() string { raw, _ := os.ReadFile(filepath.Join(e.td, l.basis)); return string(raw) }
		e.open("/product/" + l.line + "/strategies")
		e.wait(`!!document.querySelector('[data-group="Hedging"]')`)
		var got struct {
			On, Held bool
			Words    string
		}
		state := func() {
			e.js(`({ On: !!document.querySelector('[data-group="Hedging"] [data-row$="hedge.cash_flows"] input[value=on]:checked'),
				Held: !!document.querySelector('[data-row$="hedge.term_in_progress_payoff"]'),
				Words: document.querySelector("[data-hedge-readback]").textContent })`, &got)
		}
		state()
		if got.On || got.Held || !strings.Contains(got.Words, "not in the projection") {
			t.Errorf("%s: blank, the hedge %+v", l.line, got)
		}
		e.clickSel(`[data-row$="hedge.cash_flows"] label[data-value=on]`)
		e.wait(`!!document.querySelector('[data-row$="hedge.term_in_progress_payoff"]')`)
		e.clickSel(`[data-row$="hedge.term_in_progress_payoff"] label[data-value=yes]`)
		e.wait(`document.querySelector("[data-hedge-readback]").textContent.includes("is included")`)
		e.save()
		if txt := read(); !strings.Contains(txt, "hedge:") || !strings.Contains(txt, `cash_flows: "true"`) || !strings.Contains(txt, `term_in_progress_payoff: "true"`) {
			t.Errorf("%s: On and Included, the saved file:\n%s", l.line, txt)
		}
		if b, err := assumptions.LoadBasis(filepath.Join(e.td, l.basis)); err != nil {
			t.Errorf("%s: the saved file does not load: %v", l.line, err)
		} else if h := hedgeOf(b); !h.CashFlows || !h.TermInProgressPayoff {
			t.Errorf("%s: the saved file loads the hedge %+v", l.line, h)
		}
		e.open("/product/" + l.line + "/strategies")
		e.wait(`!!document.querySelector('[data-row$="hedge.term_in_progress_payoff"] input[value=yes]:checked')`)
		state()
		if !got.On || !strings.Contains(got.Words, "are in the projection") || !strings.Contains(got.Words, "is included") || strings.Contains(got.Words, "hedge.") {
			t.Errorf("%s: reloaded %+v", l.line, got)
		}
		e.clickSel(`[data-row$="hedge.cash_flows"] label[data-value=off]`)
		e.wait(`!document.querySelector('[data-row$="hedge.term_in_progress_payoff"]')`)
		e.save()
		if txt := read(); strings.Contains(txt, "hedge") || strings.Contains(txt, "term_in_progress_payoff") {
			t.Errorf("%s: Off, the saved file keeps hedge keys:\n%s", l.line, txt)
		}
		e.open("/product/" + l.line + "/strategies")
		e.wait(`!!document.querySelector('[data-group="Hedging"]')`)
		state()
		if got.On || got.Held {
			t.Errorf("%s: Off, reloaded %+v", l.line, got)
		}
	}
	e.noErrors("the Hedging group")
}

// hedgeOf is a loaded basis' hedge, on either product.
func hedgeOf(b *assumptions.Basis) assumptions.Hedge {
	if b.IndexedUniversalLife != nil {
		return b.IndexedUniversalLife.Indexed.Hedge
	}
	return b.FixedIndexedAnnuity.Hedge
}

// OB1 on indexed universal life (OB2 step 8): a strategy set to The option
// budget on Scenario rate with a tenor, saved and reloaded, keeps the
// choice and the rate, and Credit, by policy year is not shown.
func TestStrategyCreditsBudgetIUL(t *testing.T) {
	e := newEnvWith(t, ob2Projection(true))
	l := kitStrategyLines[1]
	e.addBudgetStrategy(l.line)
	e.clickSel(`[data-row="renewal.budget"] label[data-value=rate]`)
	e.wait(`!!document.querySelector('select[aria-label="Scenario tenor"]')`)
	var tenor string
	e.js(`(() => { const s = document.querySelector('select[aria-label="Scenario tenor"]'); s.value = [...s.options].find(o => o.value).value; s.dispatchEvent(new Event("change")); return s.value; })()`, &tenor)
	e.wait(`document.getElementById("page-title").textContent === "BUDGET"`)
	e.save()
	txt := strategyText(t, filepath.Join(e.td, l.basis), "BUDGET")
	for _, want := range []string{"method: specified", "renewal:", "budget: {rate: {tenor: " + tenor + "}}"} {
		if !strings.Contains(txt, want) {
			t.Errorf("the saved IUL strategy has no %q:\n%s", want, txt)
		}
	}
	if strings.Contains(txt, "credit_by_policy_year") {
		t.Errorf("the saved IUL strategy keeps its credit:\n%s", txt)
	}
	e.open("/product/iul/strategies")
	e.wait(`!!document.querySelector('[data-index-strategies] a.row[data-item=BUDGET]')`)
	e.clickSel(`[data-index-strategies] a.row[data-item=BUDGET]`)
	e.wait(`!!document.querySelector("[data-strategy=BUDGET]") && !!document.querySelector('[data-row="renewal"] input:checked')`)
	var got struct {
		Credit, Budget, Tenor string
		Grid, Growth          bool
	}
	e.js(`({ Credit: document.querySelector('[data-row="renewal"] input:checked').value, Budget: document.querySelector('[data-row="renewal.budget"] input:checked').value,
		Tenor: document.querySelector('select[aria-label="Scenario tenor"]').value, Grid: !!document.querySelector("[data-row=credit_by_policy_year]"), Growth: !!document.querySelector("[data-growth]") })`, &got)
	if got.Credit != "budget" || got.Budget != "rate" || got.Tenor != tenor || got.Grid || !got.Growth {
		t.Errorf("reloaded on the IUL: %+v", got)
	}
	e.noErrors("an IUL strategy crediting its budget")
}
