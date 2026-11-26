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

// Annuitization (UI01_4d): the annuitization rate, then the read-back in
// the settled wording (the account value paid out that month, no payout
// annuity projected); an FDA's and an FIA's statutory valuation terms on
// Valuation settings (purchase mortality as a table source field, purchase
// rate, current rates if better and rates guaranteed on future premiums
// switches), saved.
func TestAnnuitizationPage(t *testing.T) {
	e := newEnv(t)
	const fiaRate = "[id='field-fixed_indexed_annuity.contract.annuitization_rate']"
	e.open("/product/fia/annuitization")
	e.wait(`!!document.querySelector("` + fiaRate + ` .num input")`)
	e.typeIn(fiaRate+" .num input", "0.01")
	want := "1% of contracts annuitize each year; their account value is paid out that month as an annuitization benefit. No payout annuity is projected."
	e.wait(`document.querySelector('[data-readback-for="annuitization"]').textContent === ` + jsString(want))
	var groups []string
	e.js(`[...document.querySelectorAll(".kpage > .kgroup > .gh > span:first-child")].map(x => x.textContent)`, &groups)
	if !slices.Equal(groups, []string{"Read-back"}) {
		t.Errorf("FIA: groups %v", groups)
	}
	e.chargesShot("UI01_4d_fia_annuitization")
	e.save()
	fileHas(t, filepath.Join(e.td, "liability_assumptions_fia.yaml"), "annuitization_rate: 0.01")

	// An FIA's statutory valuation terms (shared with the FDA's, AG33/AG35)
	// are on its Valuation settings too (UI02_3b).
	const fc = "fixed_indexed_annuity.contract."
	e.open("/product/fia/valuation")
	e.wait(`!!document.querySelector("[id='field-` + fc + `annuitization_purchase.mortality'] [data-table-std] .num[data-source]")`)
	e.js(`[...document.querySelectorAll(".kpage > .kgroup > .gh > span:first-child")].map(x => x.textContent)`, &groups)
	if !slices.Equal(groups, []string{"US statutory reserve (CARVM)"}) {
		t.Errorf("FIA valuation: groups %v", groups)
	}
	e.chooseTable("[id='field-"+fc+"annuitization_purchase.mortality']", filepath.Join(filepath.Dir(e.td), "tables", "USA_Mortality", "2012_iam_period_anb.csv"))
	e.typeIn("[id='field-"+fc+"annuitization_purchase.rate'] .num input", "0.015")
	e.clickSel("[id='field-" + fc + "annuitization_purchase.current_rates_if_better'] .switch input")
	e.wait(`document.querySelector("[id='field-` + fc + `annuitization_purchase.current_rates_if_better'] .switch input").checked`)
	e.save()
	fileHas(t, filepath.Join(e.td, "liability_assumptions_fia.yaml"), "2012_iam_period_anb.csv", "rate: 0.015", `current_rates_if_better: "true"`)

	// UI02_3b: the valuation-only terms are on Valuation settings, not here.
	const c = "account_value.contract."
	e.open("/product/fda/annuitization")
	e.wait(`!!document.querySelector("[id='field-` + c + `annuitization_rate']")`)
	e.js(`[...document.querySelectorAll(".kpage > .kgroup > .gh > span:first-child")].map(x => x.textContent)`, &groups)
	if !slices.Equal(groups, []string{"Read-back"}) {
		t.Errorf("FDA annuitization: groups %v", groups)
	}
	var onAnnuitization bool
	e.js(`!!document.querySelector("[id='field-`+c+`annuitization_purchase.mortality'], [id='field-`+c+`annuitization_purchase.rate'], [id='field-`+c+`future_premium_rate_guarantee']")`, &onAnnuitization)
	if onAnnuitization {
		t.Errorf("FDA annuitization still draws the valuation terms")
	}
	e.chargesShot("UI02_3b_fda_annuitization")

	e.open("/product/fda/valuation")
	e.wait(`!!document.querySelector("[id='field-` + c + `annuitization_purchase.mortality'] [data-table-std] .num[data-source]")`)
	e.js(`[...document.querySelectorAll(".kpage > .kgroup > .gh > span:first-child")].map(x => x.textContent)`, &groups)
	if !slices.Equal(groups, []string{"US statutory reserve (CARVM)"}) {
		t.Errorf("FDA valuation: groups %v", groups)
	}
	e.chargesShot("UI02_3b_fda_valuation")
	// The purchase basis: a table and a rate (the loader asks for both).
	e.chooseTable("[id='field-"+c+"annuitization_purchase.mortality']", filepath.Join(filepath.Dir(e.td), "tables", "USA_Mortality", "2012_iam_period_anb.csv"))
	e.typeIn("[id='field-"+c+"annuitization_purchase.rate'] .num input", "0.03")
	e.clickSel("[id='field-" + c + "future_premium_rate_guarantee'] .switch input")
	e.wait(`document.querySelector("[id='field-` + c + `future_premium_rate_guarantee'] .switch input").checked`)
	e.save()
	p := filepath.Join(e.td, "liability_assumptions_fda.yaml")
	fileHas(t, p, "2012_iam_period_anb.csv", "rate: 0.03", `future_premium_rate_guarantee: "true"`)
	if _, err := assumptions.LoadBasis(p); err != nil {
		raw, _ := os.ReadFile(p)
		t.Errorf("the saved FDA does not load: %v\n%s", err, raw)
	}
	// Another product's Valuation settings: no inputs of its own, only its
	// "Belongs to" row (ST3a).
	e.open("/product/ul/valuation")
	e.wait(`!!document.querySelector("#product-belongs-to a.row") && !document.querySelector("#section-empty")`)
	e.chargesShot("UI02_3b_ul_valuation")
	e.noErrors("annuitization")
}

// Modeling (UI01_4d): the discount rate and lapsing everything at the
// horizon (a switch); the keys UI01_4a and UI01_4b move stay until they
// do. Expenses on a UL, for the page's screenshot.
func TestModelingPage(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/modeling")
	e.wait(`!!document.querySelector("#field-lapse_at_horizon .switch input") && !!document.querySelector("#field-discount_rate .num input")`)
	var help string
	e.js(`document.querySelector("#field-discount_rate .lbl small").textContent`, &help)
	if help != "For present values" {
		t.Errorf("the discount rate's line %q", help)
	}
	e.chargesShot("UI01_4d_ul_modeling")
	e.open("/product/ul/expenses")
	e.wait(`!!document.querySelector("a[data-crumb=premiums]") && !document.querySelector('[data-readback-for="expenses"]').classList.contains("pending")`)
	var rb string
	e.js(`document.querySelector('[data-readback-for="expenses"]').textContent`, &rb)
	if !strings.HasPrefix(rb, "Acquisition: ") {
		t.Errorf("UL expenses read back %q", rb)
	}
	e.chargesShot("UI01_4d_ul_expenses")
	e.noErrors("modeling")
}
