//go:build e2e

package e2e

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// The beta build (gui.Scope = "beta"): the bar has no Assets menu and no
// Generators; a route to a hidden page (a bookmark, a link) lands on
// Home with a banner saying the page is not in this release; New product offers preneed, term, whole life and the FDA; a
// line of another product still opens.
func TestBetaScopePages(t *testing.T) {
	gui.Scope = "beta"
	t.Cleanup(func() { gui.Scope = "" })
	e := newEnv(t)
	e.open("/liabilities/products")
	var bar []string
	e.js(`[...document.querySelectorAll(".menubar .menu.full")].map((m) => m.dataset.menu)`, &bar)
	if strings.Join(bar, " ") != "liabilities structure economics sensitivities outputs" {
		t.Errorf("the beta bar: %v", bar)
	}
	var gen bool
	e.js(`!![...document.querySelectorAll(".menubar a, .menubar [role=menuitem]")].find((a) => /Generators/.test(a.textContent))`, &gen)
	if gen {
		t.Error("Generators is on the beta bar")
	}
	for _, r := range []string{"/assets/portfolios", "/portfolio/main", "/assets/strategies", "/economics/generators", "/assets"} {
		e.open(r)
		e.wait(`location.hash === "#/home" && /not in this release/.test(document.getElementById("banners").textContent)`)
	}
	e.screenshot("beta_hidden_page")
	e.open("/economics/sets")
	var at string
	e.js(`location.hash`, &at)
	if at != "#/economics/sets" {
		t.Errorf("Scenario sets went to %s", at)
	}

	// The projection page names the hidden Assets pages as text, never as
	// a link that would only bounce (spec 25c).
	e.open("/projection?s=assets")
	e.wait(`!!document.querySelector('[data-income="asset_portfolio"]')`)
	e.clickSel(`[data-income="asset_portfolio"]`)
	e.wait(`!!document.getElementById("field-portfolios") && !!document.getElementById("field-strategy") && !!document.getElementById("portfolio-note")`)
	var assetLinks int
	e.js(`document.querySelectorAll('#main a[href^="#/assets/"], #main a[href^="#/portfolio/"], #main a[href^="#/strategy/"]').length`, &assetLinks)
	if assetLinks != 0 {
		t.Errorf("the projection page links to %d hidden Assets pages", assetLinks)
	}
	// Back to the fixed rate, unsaved.
	e.clickSel(`[data-income="nier"]`)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Error("the projection page did not save")
	}

	e.open("/liabilities/products")
	e.js(`[...document.querySelectorAll("button")].find(b => b.textContent === "New product…").click()`, nil)
	e.wait(`!!document.querySelector("dialog select[aria-label='Product type']")`)
	var types []string
	e.js(`[...document.querySelectorAll("dialog select[aria-label='Product type'] option")].map(o => o.value)`, &types)
	if strings.Join(types, " ") != "term whole_life preneed fda" {
		t.Errorf("the beta picker: %v", types)
	}
	// New sales (SPEC_45) are off in the beta: no In-force block question,
	// no + Add new sales, and the steps' route is hidden.
	var inforceQ bool
	e.js(`!!document.querySelector("dialog #new-inforce")`, &inforceQ)
	if inforceQ {
		t.Error("New product asks for the In-force block in the beta")
	}
	e.js(`document.querySelector("dialog .dhead .x").click()`, nil)
	var addSales bool
	e.js(`!!document.querySelector("[data-add-sales]")`, &addSales)
	if addSales {
		t.Error("+ Add new sales is on the beta's products")
	}
	e.open("/newsales/new?parent=fda")
	e.wait(`location.hash === "#/home" && /not in this release/.test(document.getElementById("banners").textContent)`)
	e.open("/product/fda/policies/new_sales")
	e.wait(`!!document.getElementById("page-title") && !!document.querySelector("#policies-page")`)
	e.js(`!!document.querySelector("#policies-new-sales, #new-sales")`, &addSales)
	if addSales {
		t.Error("Policies › New sales is on the beta's product page")
	}
	e.open("/product/spia")
	e.wait(`!!document.getElementById("page-title")`)
	e.noErrors("beta scope")
}
