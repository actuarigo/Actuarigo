//go:build e2e

package e2e

import (
	"slices"
	"testing"
)

// AC4 §4's other screenshots (E2E_SHOTS): the class list, New asset class
// and the portfolio page, on the coverage starter as it ships.
func TestAC4Screens(t *testing.T) {
	e, _ := newClassesEnv(t)
	e.open("/assets/classes")
	e.wait(`document.querySelectorAll(".pcard[data-class]").length === 5`)
	var names []string
	e.js(`[...document.querySelectorAll(".pcard[data-class] .title a")].map((a) => a.textContent)`, &names)
	if want := []string{"Bonds", "Commercial mortgage loans", "CMBS tranches", "CLO tranches", "ABS tranches"}; !slices.Equal(names, want) {
		t.Errorf("the coverage starter's classes %q, want %q", names, want)
	}
	e.ruleCheck("the class list")
	e.kitShot("ac4_class_list")
	e.clickSel("#new-asset-class")
	e.wait(`document.querySelectorAll('dialog .kind-opt[data-kind]').length === 7`)
	e.js(`(() => { const r = document.querySelector('dialog .kind-opt[data-kind="cml"] input'); r.click(); r.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.typeIn(`dialog input[aria-label="Name"]`, "Loans 2027")
	e.ruleCheck("New asset class")
	e.kitShot("ac4_new_asset_class")
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Cancel").click()`, nil)
	// The portfolio page: its classes, no holdings files or table (each
	// class's Holdings page has its file).
	e.open("/portfolio/coverage")
	e.wait(`document.querySelectorAll("#portfolio-classes [data-item]").length === 5`)
	var old bool
	e.js(`!!document.querySelector("#holdings, .holdingscard, [data-holdings-table]")`, &old)
	if old {
		t.Error("the portfolio page still holds the holdings files card or table")
	}
	e.ruleCheck("the portfolio page")
	e.kitShot("ac4_portfolio")
	e.open("/portfolio/coverage/ratings")
	e.wait(`!!document.querySelector('[id="field-defaults.method"]')`)
	e.kitShot("ac4_portfolio_ratings")
	e.open("/portfolio/coverage/sales")
	e.wait(`!!document.querySelector('[id="field-sale_priority"]')`)
	e.kitShot("ac4_portfolio_sales")
	e.noErrors("AC4 screens")
}
