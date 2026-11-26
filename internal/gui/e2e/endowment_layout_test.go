//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A new endowment (SPEC_38e, UI01_1): its sections, no More options, and
// one input still needed, the maturity benefit (the blank mortality table
// and lapse rates are none, SPEC_E1b). Survival benefits on adds their
// inputs under Product features (SPEC_V12); off removes them. Dividends
// and Loans are switchable sections, Off in the index; on, their inputs
// (the dividends' interest switch with them), needing nothing more. With
// the three entered and survival benefits off, the saved file writes
// survival_benefits: [] and loads.
func TestEndowmentNewProductLayout(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	dir := filepath.Dir(e.td)
	e.newProduct("endowment", "e1")
	e.wait(`!!document.getElementById("readiness")`)
	want := []string{"Policies", "Current balances", "Product features", "Premiums", "Dividends", "Mortality", "Lapse", "Loans", "Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}
	if got := e.indexLabels(); !slices.Equal(got, want) {
		t.Errorf("sections %v, want %v", got, want)
	}
	for _, id := range []string{"dividends", "loans", "riders"} {
		if s := e.indexState(id); s != "Off" {
			t.Errorf("a new endowment's %s says %q, want Off", id, s)
		}
	}
	var more int
	e.js(`[...document.querySelectorAll("#main button, #main a")].filter(b => /More options|Fewer options/.test(b.textContent)).length`, &more)
	if more != 0 {
		t.Errorf("%d More options links", more)
	}
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("a new endowment: %d still needed: %s", n, names)
	}
	e.toSection("features")
	var label string
	e.js(`document.querySelector("[id='field-endowment.maturity_pct_of_face'] .row .lbl").firstChild.textContent`, &label)
	if label != "At maturity" {
		t.Errorf("the maturity benefit's label %q", label)
	}

	// Survival benefits.
	e.clickSel("#feature-survival_benefits .switch")
	e.wait(`!!document.querySelector("#feature-survival_benefits [id='field-endowment.survival_benefits']")`)
	e.clickSel("#feature-survival_benefits .switch")
	e.wait(`!document.querySelector("#feature-survival_benefits.on")`)

	// Dividends, then loans: their inputs, nothing more needed.
	e.toSection("dividends")
	e.clickSel("[data-master=dividends] .switch")
	e.wait(`!!document.querySelector("[id='field-dividends.method']") && !!document.querySelector("a[data-sub=interest_adjustment]")`)
	if s := e.indexState("dividends"); s != "On" {
		t.Errorf("Dividends on, the index says %q, want On", s)
	}
	e.clickSel("[data-master=dividends] .switch")
	e.wait(`!document.querySelector("[id='field-dividends.method']") && !document.querySelector("a[data-sub=interest_adjustment]")`)
	e.toSection("loans")
	e.clickSel("[data-master=policy_loans] .switch")
	e.wait(`!!document.querySelector("[id='field-policy_loans.repay_from_survival_benefits']")`)
	e.clickSel("[data-master=policy_loans] .switch")
	e.wait(`!document.querySelector("[id='field-policy_loans.repay_from_survival_benefits']")`)
	e.toSection("lapse")
	var lapse string
	e.js(`(document.querySelector("[id='field-lapse.rates_by_policy_year'] .ksheet .ttl") || document.querySelector("[id='field-lapse.rates_by_policy_year'] [data-varied] .lbl > span")).textContent`, &lapse)
	if lapse != "Lapse rate, by policy year" {
		t.Errorf("the lapse rates' label %q", lapse)
	}

	// The three entered: nothing none; saved, the file loads.
	e.toSection("features")
	e.typeIn("[id='field-endowment.maturity_pct_of_face'] input[type=text]", "1")
	e.toSection("mortality")
	e.chooseTable("[id='field-mortality.table']", filepath.Join(dir, "tables", "USA_Mortality", "2012_iam_period_anb.csv"))
	e.wait(`document.querySelector("[id='field-mortality.table'] input[type=text]").title.endsWith("/tables/USA_Mortality/2012_iam_period_anb.csv")`)
	e.toSection("lapse")
	e.pasteList("[id='field-lapse.rates_by_policy_year']", "0.05, 0.04, 0.03")
	if got := e.zeroNote(); got != "" {
		t.Errorf("a table and lapse rates entered, the zero note says %q", got)
	}
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		var text string
		e.js(`document.getElementById("banners").textContent`, &text)
		t.Fatalf("not saved: %s", text)
	}
	path := filepath.Join(e.td, "liability_assumptions_e1.yaml")
	raw, _ := os.ReadFile(path)
	for _, want := range []string{"maturity_pct_of_face: 1", "survival_benefits: []", "rates_by_policy_year: [0.05, 0.04, 0.03]"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the saved file has no %q:\n%s", want, raw)
		}
	}
	if _, err := assumptions.LoadBasis(path); err != nil {
		t.Errorf("the saved file does not load: %v", err)
	}
	e.screenshot("endowment_new_layout")
	e.noErrors("new endowment layout")
}
