//go:build e2e

package e2e

import (
	"slices"
	"testing"
)

// AC4 §2: one component, one change. The words of the source menu are
// kit.js SOURCE_MENU's: changed there (in the page, as a test build would),
// a commercial mortgage loan class's input and a UL product's input list
// the same words, changed, in the same order. With TestOneSourceMenu (no
// other file writes a menu entry), a change in one place reaches both
// sides.
func TestAC4OneSourceField(t *testing.T) {
	e := newEnvWith(t, e2eProjection+`asset_portfolios:
  - name: coverage
    assumptions: assets_scheduled/portfolio_assumptions.yaml
    classes:
      - {name: Loans, type: cml, file: assets_scheduled/mortgages.csv, layout: assets_scheduled/formats/mortgages.yaml, assumptions: assets_scheduled/class_assumptions.yaml}
`)
	// The menu's words changed in the page's one kit.js (its modules stay
	// loaded across routes).
	e.open("/assets/classes")
	e.wait(`!!document.querySelector('.pcard[data-class="Loans"]')`)
	e.js(`(async () => { const { SOURCE_MENU } = await import("./kit.js");
		SOURCE_MENU.default = "Blank meaning"; SOURCE_MENU.value = "Typed number"; SOURCE_MENU.columns = "Holdings or policy column"; SOURCE_MENU.table = "Lookup…"; SOURCE_MENU.varies = "Split by…";
		return true; })()`, nil)
	// menuWords opens the source menu of the input sel and lists its words
	// that are SOURCE_MENU's (its in-force columns and tables are the
	// file's and the folder's, not the field's).
	menuWords := func(route, sel string) []string {
		t.Helper()
		e.js(`(location.hash = `+jsString(route)+`, true)`, nil)
		e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
		e.quietPage()
		e.clickSel(sel + " .src")
		e.wait(`!!document.querySelector(".kmenu")`)
		var words []string
		e.js(`(async () => { const { SOURCE_MENU } = await import("./kit.js"); const w = new Set(Object.values(SOURCE_MENU));
			const out = [...document.querySelectorAll(".kmenu .kmh, .kmenu button .kml")].map((x) => x.textContent).filter((x) => w.has(x));
			document.querySelectorAll(".kmenu").forEach((m) => { m.unplace && m.unplace(); m.remove(); });
			return out; })()`, &words)
		return words
	}
	cml := menuWords("#/asset/Loans/expenses", `[id="field-investment_expense"]`)
	ul := menuWords("#/product/ul/premiums", `[id="field-expenses.premium_tax"] .num`)
	want := []string{"Blank meaning", "Typed number", "Holdings or policy column", "Lookup…", "Split by…"}
	if !slices.Equal(cml, want) || !slices.Equal(ul, cml) {
		t.Errorf("the source menus after one change in kit.js: CML %q, UL %q, want both %q", cml, ul, want)
	}
	e.noErrors("one source field")
}
