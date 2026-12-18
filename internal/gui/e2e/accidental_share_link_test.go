//go:build e2e

package e2e

import "testing"

// The starter's whole life (us_wl), Product features › Limited death
// benefit: the WLGD plan's rule pays accidental deaths the full face, and
// its help's link "Mortality › Share of deaths that are accidental" opens
// the Mortality section with that share in view (the input sits on another
// section's page; the link used to scroll only the page it was on, which
// left the page where it was).
func TestAccidentalShareLinkOpensMortality(t *testing.T) {
	e := newPageWalkStarter(t)
	e.open("/product/us_wl/features/limited_death_benefit")
	const fld = `[id="field-limited_death_benefit"]`
	e.wait(`document.querySelectorAll('` + fld + ` table.rules [data-limited]').length > 0`)
	// mark marks the WLGD rule's row (the editor redraws its rows).
	mark := func() {
		var ok bool
		e.js(`(() => { const r = [...document.querySelectorAll('`+fld+` table.rules tr')].find(r => { const k = r.querySelector("td select, td input"); return (k ? k.value : r.cells[0] && r.cells[0].textContent) === "WLGD"; });
			if (!r) return false; r.dataset.testPlan = "WLGD"; return true; })()`, &ok)
		if !ok {
			t.Fatal("no rule for plan WLGD")
		}
	}
	const row = `[data-test-plan="WLGD"]`
	mark()
	e.segIn(row, "Accidental deaths", "Pay the full face while the benefit is limited")
	e.wait(`!!document.querySelector('` + fld + ` [data-accidental-help] a')`)
	mark()
	e.clickSel(row + " [data-accidental-help] a")
	e.wait(`location.hash.split("?")[0] === "#/product/us_wl/mortality" && !!document.getElementById("field-accidental_death_share")`)
	// The share input in view once the scroll settles.
	e.wait(`(() => { const r = document.getElementById("field-accidental_death_share").getBoundingClientRect(); return r.bottom > 0 && r.top < innerHeight; })()`)
	if title := e.pageTitle(); title != "Mortality" {
		t.Errorf("the link opened %q, want Mortality", title)
	}
	e.noErrors("accidental share link")
}
