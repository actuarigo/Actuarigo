//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The file format wizard returns to the page it was opened from (spec
// 37b): Save and Cancel go to the back= route, else the route before the
// wizard's, else the formats list.

// noFileLine is a preneed line with no in-force file yet.
const noFileLine = "  - {name: sunset, product: preneed, assumptions: liability_assumptions.yaml}\n"

// Reinvestment strategy › Advanced › New file format… for its universe ›
// Save: back on the strategy page, its universe read through the new
// format once saved.
func TestWizardReturnStrategy(t *testing.T) {
	e := newALMEnv(t)
	uni := filepath.Join(e.td, "universe_core.csv")
	os.WriteFile(uni, []byte("name,term_years,frequency,rating,spread\nust_5y,5,2,AAA,0.002\ncorp_a_10y,10,2,A,0.012\n"), 0o644)
	e.open("/assets/strategies")
	e.wait(`!!document.getElementById("new-strategy")`)
	e.clickSel("#new-strategy")
	e.wait(`!!document.getElementById("strategy-name")`)
	e.typeIn("#strategy-name", "core")
	e.dialogNext("Kind")
	e.wait(`location.hash === "#/strategy/core" && !!document.getElementById("universe-choose")`)
	e.clickSel("#advanced-toggle")
	e.clickSel("#universe-choose")
	e.pickPath(uni)
	var ok bool
	e.js(saveClick, &ok)
	e.wait(`[...document.querySelectorAll("#section-Read-from-a-file a")].some((a) => a.textContent === "New file format…")`)
	e.js(`[...document.querySelectorAll("#section-Read-from-a-file a")].find((a) => a.textContent === "New file format…").click()`, nil)
	e.wait(`location.hash.startsWith("#/assets/formats/new?record=purchase_universe") && !!document.getElementById("w-delim")`)
	e.js(`(async () => { `+wizJS+`
		while (q("#step-3 .tag.suggested")) await click("#step-3 .tag.suggested");
		await type("#w-name", "Core universe");
		await settled();
		await until(() => !q("#w-save").disabled, "save");
		await click("#w-save");
		return true; })()`, nil)
	// Back on the strategy, the layout= argument taken (and dropped from
	// the route): the universe's layout set, to save.
	e.wait(`location.hash === "#/strategy/core" && !!document.getElementById("universe-choose") && !document.getElementById("unsaved").classList.contains("hidden")`)
	e.js(`(async () => { `+wizJS+`
		await type('#buys-table input[aria-label="Share of ust_5y"]', "0.4");
		await type('#buys-table input[aria-label="Share of corp_a_10y"]', "0.6");
		return true; })()`, nil)
	e.js(saveClick, &ok)
	if !ok {
		t.Fatal("the strategy was not saved")
	}
	st, _ := os.ReadFile(filepath.Join(e.td, "strategies", "core.yaml"))
	if !strings.Contains(string(st), "layout: ../formats/assets/core_universe.yaml") {
		t.Errorf("strategy:\n%s", st)
	}
	e.wait(`[...document.querySelectorAll("#section-Read-from-a-file a")].some((a) => a.textContent === "core_universe.yaml")`)
	e.noErrors("the strategy after the wizard")
}

// Holdings files › Add a file › a new format › Save: back on holdings
// with the file added (unchanged).
func TestWizardReturnHoldings(t *testing.T) {
	e := newALMEnv(t)
	e.open("/assets/holdings?portfolio=treaty_b")
	e.wait(`!!document.querySelector('[data-add="treaty_b"][data-add-record="bond_holdings"]')`)
	e.clickSel(`[data-add="treaty_b"][data-add-record="bond_holdings"]`)
	e.pickPath(filepath.Join(e.td, "assets", "vendor_like", "bonds_sp.csv"))
	e.wait(`!!document.getElementById("add-format")`)
	e.js(`(() => { const s = document.getElementById("add-format"); s.value = "new"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.dialogNext("Its format")
	e.wait(`location.hash.startsWith("#/assets/formats/new?record=bond_holdings") && !!document.getElementById("w-delim")`)
	e.js(`(async () => { `+wizJS+`
		while (q("#step-3 .tag.suggested")) await click("#step-3 .tag.suggested");
		await choose('[data-scale="spread"]', "0.0001");
		await type("#w-name", "Custodian bonds");
		await settled();
		await until(() => !q("#w-save").disabled, "save");
		await click("#w-save");
		return true; })()`, nil)
	e.wait(`location.hash === "#/assets/holdings?portfolio=treaty_b" && [...document.querySelectorAll('#holdings-treaty_b .assetfile')].some((x) => x.dataset.file.endsWith("bonds_sp.csv"))`)
}
