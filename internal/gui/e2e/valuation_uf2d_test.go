//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestUSStatValuationOptionPricing(t *testing.T) {
	const fixture = "us_stat_all_products"
	const route = "/valuation/us_stat_all/scenarios"
	const risk = `[data-row="close_option_pricing:risk_free"] input`
	const index = `[data-row="close_option_pricing:indices.SP500"]`
	const volatility = index + ` [data-cell="volatility"]`
	const yield = index + ` [data-cell="dividend_yield"]`
	const clean = `document.getElementById("unsaved").classList.contains("hidden")`
	e := newModelEnv(t, "e2e_run.yaml", usWalkRun(fixture), func(td string) {
		nameBrowserIULIndex(t, td, fixture)
	})
	check := func(date, r, v, y string) {
		t.Helper()
		e.wait(`document.querySelector('` + risk + `')?.value === '` + r + `' && document.querySelector('` + volatility + `')?.value === '` + v + `' && document.querySelector('` + yield + `')?.value === '` + y + `'`)
		_, groups := e.usScenarioRows()
		if !slices.Contains(groups, "Option pricing at "+date) {
			t.Fatalf("option pricing group not in %v", groups)
		}
		reportingRuleCheck(e, "VM-20 option pricing")
	}
	e.open(route)
	check("2026-01-31", "", "", "")
	e.wait(`document.querySelector('[data-row="close_option_pricing:risk_free"] small')?.textContent === 'Prices the indexed credit above the floor in the net premium reserve.'`)
	e.uf2dShot("option_pricing_blank", risk)
	e.js(`(() => {
		const field = document.querySelector('[data-row="block:us_stat.vm20.index_funds.SP500"] select');
		field.value = 'Large Cap';
		field.dispatchEvent(new Event('change', {bubbles: true}));
	})()`, nil)
	e.save()
	e.afterRun(clean)
	e.wait(clean)
	e.usRun("us_stat_all")
	const note = "Where option pricing is blank, the net premium reserve for indexed universal life uses the floor with no option cost."
	e.wait(`document.getElementById('valuation-page').innerText.includes('` + note + `')`)
	var occurrences int
	e.js(`document.getElementById('valuation-page').innerText.split('`+note+`').length - 1`, &occurrences)
	if occurrences != 1 {
		t.Errorf("Results show the floor note %d times", occurrences)
	}
	link := `#valuation-page [data-requirement-link="#/valuation/us_stat_all/scenarios"]`
	e.wait(`!!document.querySelector('` + link + `')`)
	e.uf2dShot("option_pricing_results", link)
	e.clickSel(link)
	check("2026-01-31", "", "", "")
	e.typeIn(risk, "0.035")
	e.typeIn(volatility, "0.18")
	e.typeIn(yield, "0")
	e.save()
	e.afterRun(clean)
	e.wait(clean)
	e.open(route)
	check("2026-01-31", "0.035", "0.18", "0")
	var refused struct {
		Refused []struct{ Text string }
	}
	e.js(`(async () => {
		const { api } = await import("./api.js");
		return api.saveValuation("us_stat_all", { members: { "close_option_pricing:indices.SP500": { volatility: 18 } } });
	})()`, &refused)
	if len(refused.Refused) != 1 || !strings.Contains(refused.Refused[0].Text, "between 0% and 500%") {
		t.Fatalf("1800%% volatility was not refused: %+v", refused)
	}
	e.open(route)
	check("2026-01-31", "0.035", "0.18", "0")
	e.uf2dShot("option_pricing_saved", risk)

	e.open("/valuation/us_stat_all/methodology")
	e.wait(`!!document.getElementById("new-close")`)
	e.clickSel("#new-close")
	e.wait(`!!document.querySelector("dialog [data-close-input]")`)
	var sentence string
	e.js(`document.querySelector("[data-close-sentence]").textContent`, &sentence)
	if !strings.Contains(sentence, "option pricing") {
		t.Fatalf("new close does not say that option pricing carries forward: %s", sentence)
	}
	e.typeIn(`dialog [data-close-input]`, "2027-01-31")
	e.wait(`document.querySelector("dialog [data-close-problem]").textContent === ""`)
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Create close").click()`, nil)
	// Creating the close reads the valuation again after its run: wait on
	// that request's answer, not for a fixed time.
	e.waitAnswered(`!document.querySelector("dialog[open]") && document.querySelector("[data-close-date]")?.textContent === "2027-01-31"`)
	e.open(route)
	check("2027-01-31", "0.035", "0.18", "0")
	e.uf2dShot("option_pricing_carried", risk)
	e.typeIn(volatility, "")
	e.save()
	e.afterRun(clean)
	e.wait(clean)
	e.open(route)
	check("2027-01-31", "0.035", "", "0")
	e.noErrors("VM-20 option pricing")
}

func TestUSStatValuationOptionPricingHidden(t *testing.T) {
	const fixture = "us_stat_two_entities"
	e := newModelEnv(t, "e2e_run.yaml", usWalkRun(fixture), nil)
	e.open("/valuation/a_stat/scenarios")
	e.wait(`!!document.querySelector('[data-row="market:shock_sets.vm20_exclusion"]')`)
	_, groups := e.usScenarioRows()
	if slices.ContainsFunc(groups, func(s string) bool { return strings.HasPrefix(s, "Option pricing") }) {
		t.Fatalf("option pricing appeared on a valuation without indexed universal life: %v", groups)
	}
}

func TestUSStatValuationOptionPricingHiddenForLegacyIUL(t *testing.T) {
	const fixture = "us_stat_all_products"
	e := newModelEnv(t, "e2e_run.yaml", usWalkRun(fixture), func(td string) {
		nameBrowserIULIndex(t, td, fixture)
		path := filepath.Join(td, "us_stat", "fixture_iul_reserve.csv")
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		legacy := strings.NewReplacer("2021-02-01", "2016-02-01", "2022-02-01", "2016-02-01").Replace(string(body))
		if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	e.open("/valuation/us_stat_all/scenarios")
	e.wait(`!!document.querySelector('[data-row="block:us_stat.vm20.index_funds.SP500"]')`)
	_, groups := e.usScenarioRows()
	if slices.ContainsFunc(groups, func(s string) bool { return strings.HasPrefix(s, "Option pricing") }) {
		t.Fatalf("legacy indexed universal life showed option pricing: %v", groups)
	}
}

func (e *env) uf2dShot(name, anchor string) {
	e.t.Helper()
	dir := os.Getenv("ACTUARIGO_UF2D_SHOTS")
	if dir == "" {
		return
	}
	e.js(`(() => {
		document.activeElement?.blur();
		document.querySelectorAll(".toasts, .toast").forEach((t) => t.remove());
		document.querySelector(`+jsString(anchor)+`).scrollIntoView({block: 'center'});
		return true;
	})()`, nil)
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1100), chromedp.CaptureScreenshot(&buf)); err != nil {
		e.t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644); err != nil {
		e.t.Fatal(err)
	}
}
