//go:build e2e

package e2e

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// SPEC_D1g: one percent format, share checks that match the engine, one
// row table.

// seasonalitySum is the sum of a plan's seasonality, and how many shares
// it has.
func seasonalitySum(t *testing.T, path string) (float64, int) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var plan struct {
		Seasonality []float64 `yaml:"seasonality"`
	}
	if err := yaml.Unmarshal(raw, &plan); err != nil {
		t.Fatalf("%s: %v\n%s", path, err, raw)
	}
	sum := 0.0
	for _, x := range plan.Seasonality {
		sum += x
	}
	return sum, len(plan.Seasonality)
}

// 1. New sales: "By month" on the default even split passes the check, and
// the saved seasonality is exact twelfths; on a plan saved evenly, By month
// the same.
func TestNewSalesEvenSeasonalityByMonth(t *testing.T) {
	proj := salesProjection + "  - {name: spda, product: fda, new_business: nb_fda.yaml, assumptions: liability_assumptions_fda.yaml, inforce_layout: inforce/actuarigo_fda.yaml}\n"
	e := newEnvWith(t, proj)
	e.open("/product/fda/policies/new_sales?start=1")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.typeCell("#ns-sales", 0, 0, "1000")
	e.setSeg("Through each year", "By month")
	e.wait(`document.querySelectorAll("#ns-season input.cell").length === 12`)
	var shown []string
	e.js(`[...document.querySelectorAll("#ns-season input.cell")].map((i) => i.value)`, &shown)
	var total string
	e.js(`document.querySelector("#ns-season-total").textContent`, &total)
	if shown[0] != "0.0833333333333" || shown[11] != "0.0833333333333" || total != "Total 100%" {
		t.Errorf("By month shows %v, %q", shown, total)
	}
	e.kitShot("UI01_6b_fda_by_month")
	e.clickSel("#copy-mix")
	e.wait(`!!document.querySelector("dialog #ns-copy #copy-summary")`)
	e.click("dialog .dfoot", "Use this mix")
	e.wait(`!document.querySelector("dialog")`)
	e.salesSave()
	if sum, n := seasonalitySum(t, filepath.Join(e.td, "sales_fda_nb.yaml")); n != 12 || math.Abs(sum-1) > 1e-9 {
		t.Errorf("saved %d shares summing to %v", n, sum)
	}

	// A plan with no seasonality (evenly).
	if s, _ := seasonalitySum(t, filepath.Join(e.td, "nb_fda.yaml")); s != 0 {
		t.Fatalf("nb_fda.yaml has a seasonality")
	}
	e.open("/product/spda/policies/new_sales")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.setSeg("Through each year", "By month")
	e.wait(`document.querySelectorAll("#ns-season input.cell").length === 12`)
	e.salesSave()
	if sum, n := seasonalitySum(t, filepath.Join(e.td, "nb_fda.yaml")); n != 12 || math.Abs(sum-1) > 1e-9 {
		t.Errorf("Save saved %d shares summing to %v", n, sum)
	}
	e.noErrors("seasonality by month")
}

// 2. A share of 0.123456 reads 12.3456% on the strategy page (its share box
// and % beside it) and on the product page's Reinsurance section (the
// treaty's row, which opens its page).
func TestShareTextSameOnStrategyAndReinsurance(t *testing.T) {
	e, _ := strategyModel(t, "mix", strings.Replace(mixStrategy, "weights: {corp_a_10y: 0.4, corp_bbb_5y: 0.3, corp_aa_30y: 0.3}", "weights: {corp_a_10y: 0.123456, corp_bbb_5y: 0.576544, corp_aa_30y: 0.3}", 1))
	e.open("/strategy/mix")
	e.wait(`!!document.querySelector('input[aria-label="Share of corp_a_10y"]')`)
	var strategy string
	e.js(`document.querySelector('input[aria-label="Share of corp_a_10y"]').closest(".ratebox").querySelector(".pct-echo").textContent.replace(/^= /, "")`, &strategy)

	f := newEnv(t)
	f.open("/product/term/reinsurance")
	f.reinsOn()
	f.pickPreset("pool")
	f.typeIn(`dialog.presets input[aria-label='Retention']`, "1000000")
	f.removeReinsurer(2)
	f.typeIn(`dialog.presets input[aria-label='Reinsurer 1 name']`, "Reinsurer A")
	f.typeIn(`dialog.presets input[aria-label='Reinsurer 1 share']`, "0.123456")
	f.typeIn(`dialog.presets input[aria-label='Reinsurer 1 rates table']`, "yrt_rates_made_up.csv")
	if msg := f.addAndSavePreset(); msg != "" {
		t.Fatalf("not added: %s", msg)
	}
	f.wait(`!!document.querySelector("#reinsurance [data-list='treaties'] a.row small")`)
	var reins string
	f.js(`document.querySelector("#reinsurance [data-list='treaties'] a.row small").textContent`, &reins)
	if strategy != "12.3456%" || !strings.Contains(reins, " "+strategy+" ") {
		t.Errorf("the strategy page shows %q, the treaty's row %q", strategy, reins)
	}
	f.js(`(() => { document.querySelector("#reinsurance [data-list='treaties'] a.row").click(); return true; })()`, nil)
	f.wait(`!!document.querySelector("#treaty-page")`)
	e.noErrors("share text, strategy")
	f.noErrors("share text, reinsurance")
}

// addReinsurer adds blank rows to a pool's or a cap's reinsurers until
// there are n.
func (e *env) addReinsurer(n int) {
	e.t.Helper()
	e.js(fmt.Sprintf(`(() => { const add = [...document.querySelectorAll("dialog.presets [data-input='reinsurers'] button")].find(b => b.textContent === "Add reinsurer");
		while (document.querySelectorAll("dialog.presets [data-reinsurer-row]").length < %d) add.click(); return true; })()`, n), nil)
	e.wait(fmt.Sprintf(`document.querySelectorAll("dialog.presets [data-reinsurer-row]").length === %d`, n))
}

// removeReinsurer takes a row out of the pool preset's reinsurers.
func (e *env) removeReinsurer(n int) {
	e.t.Helper()
	sel := fmt.Sprintf(`dialog.presets button[aria-label='Remove reinsurer %d']`, n)
	e.wait(`!!document.querySelector("` + sel + `")`)
	e.js(`(() => { document.querySelector("`+sel+`").click(); return true; })()`, nil)
	e.wait(fmt.Sprintf(`document.querySelectorAll("dialog.presets [data-reinsurer-row]").length === %d`, n-1))
}

// 3. Reinsurers' shares adding up to 1 + 5e-10 are refused, as the run
// refuses them (shareTolerance, 1e-12): the engine's band check, its own
// message.
func TestReinsuranceShareJustOverRefused(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.pickPreset("pool")
	e.typeIn(`dialog.presets input[aria-label='Retention']`, "1000000")
	for i, share := range []string{"0.5", "0.5000000005"} {
		n := string(rune('1' + i))
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` name']`, "Reinsurer "+string(rune('A'+i)))
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` share']`, share)
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` rates table']`, "yrt_rates_made_up.csv")
	}
	want := engineMessages(t, e.td, "term", "term", poolYAML("0.5", "0.5000000005"))
	if len(want) != 1 {
		t.Fatalf("the engine says %q", want)
	}
	if msg := e.presetAdd(); msg != want[0] {
		t.Errorf("Add with 0.5 and 0.5000000005: %q, the engine's %q", msg, want[0])
	}
	if _, err := os.Stat(filepath.Join(e.td, "reinsurance_term.yaml")); err == nil {
		t.Error("shares over 1 were written")
	}
	e.typeIn(`dialog.presets input[aria-label='Reinsurer 2 share']`, "0.5")
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("0.5 and 0.5 not added: %s", msg)
	}
	e.noErrors("share just over")
}

// 4. The cells table's weights need not make 100%: at 99.96% it shows the
// total and saves.
func TestNewSalesTableAnyTotal(t *testing.T) {
	e := newEnvWith(t, salesProjection)
	e.open("/product/fda/policies/new_sales?start=1")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.typeCell("#ns-sales", 0, 0, "1000")
	e.clickSel("[data-summary-row='Model points']")
	e.wait(`!!document.querySelector("[aria-label='Model points are']")`)
	e.setSeg("Model points are", "A table")
	e.wait(`!!document.querySelector("#mix-table")`)
	e.clickSel("#paste")
	e.wait(`!!document.querySelector("dialog #paste-text")`)
	e.js(`(() => { const t = document.querySelector("#paste-text"); t.value = "plan_code\tSex\tissue_age\tpremium_mode\tpay_years\tmodal_premium\tShare %\nSPDA7\tM\t60\tsingle\t1\t100000\t50%\nSPDA5\tF\t65\tsingle\t1\t50000\t49.96%\n"; return true; })()`, nil)
	e.click("dialog .dfoot", "Paste")
	e.wait(`document.querySelectorAll("#mix-table tr:not(.blank) input.cell[data-col='0']").length === 2`)
	var total string
	e.js(`document.querySelector("#share-total").textContent`, &total)
	if total != "99.96%" {
		t.Errorf("total %q", total)
	}
	e.salesSave()
	cells, _ := os.ReadFile(filepath.Join(e.td, "sales_fda_nb_cells.csv"))
	if !strings.Contains(string(cells), "SPDA7,M,60,single,1,100000,0.5\n") || !strings.Contains(string(cells), "SPDA5,F,65,single,1,50000,0.4996\n") {
		t.Errorf("cells:\n%s", cells)
	}
	e.noErrors("table at 99.96%")
}

// 5. A cleared jump-ratio cell goes to the save blank, not 0 (the save
// refuses a point without its ratio); text that is not a number marks the
// cell invalid and is not saved.
func TestJumpRatioCellBlankAndInvalid(t *testing.T) {
	e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions_term.yaml,", "assumptions: liability_assumptions_term_plt.yaml,", 1))
	file := filepath.Join(e.td, "liability_assumptions_term_plt.yaml")
	e.open("/product/term/features/post_level_term")
	box := `document.querySelector('[data-key="post_level_term.shock_lapse_by_jump_ratio"]')`
	e.wait(`!!` + box + ` && !!` + box + `.querySelector('input[aria-label="jump ratio"]')`)
	set := func(v string) {
		e.js(`(() => { const i = `+box+`.querySelectorAll('input[aria-label="jump ratio"]')[1]; i.value = `+jsq(v)+`; i.dispatchEvent(new Event("input", {bubbles: true})); return true; })()`, nil)
	}
	set("abc")
	var invalid struct {
		Class, Aria bool
		Msg         string
	}
	e.js(`(() => { const i = `+box+`.querySelectorAll('input[aria-label="jump ratio"]')[1]; return { Class: i.classList.contains("invalid"), Aria: i.getAttribute("aria-invalid") === "true", Msg: i.nextElementSibling.textContent }; })()`, &invalid)
	if !invalid.Class || !invalid.Aria || invalid.Msg != "Not a number: this value is not saved." {
		t.Errorf("abc: %+v", invalid)
	}
	// (The page counts the text as unsaved, so leaving asks: ACT-350.) Its
	// value is as it was: Save is refused and the file unchanged.
	before := e.readFile("liability_assumptions_term_plt.yaml")
	var saved bool
	e.js(saveClick, &saved)
	if saved || e.readFile("liability_assumptions_term_plt.yaml") != before {
		t.Errorf("abc: saved %v, or the file changed", saved)
	}
	set("")
	e.js(saveClick, &saved)
	text, _ := os.ReadFile(file)
	line := ""
	for _, l := range strings.Split(string(text), "\n") {
		if strings.Contains(l, "shock_lapse_by_jump_ratio") {
			line = l
		}
	}
	var banner string
	e.js(`[...document.querySelectorAll(".banner")].map((b) => b.textContent).join(" | ")`, &banner)
	// The blank goes to the save as no value: a point needs both numbers,
	// so the save refuses it and the file keeps its points (never a 0).
	if saved || !strings.Contains(banner, "Jump ratio → shock lapse: point 2: number 1 in the list is blank") || !strings.Contains(line, "[[1.5, 0.166], [2.5, 0.306],") {
		t.Errorf("saved %v (%s), the jump ratios: %q", saved, banner, line)
	}
}
