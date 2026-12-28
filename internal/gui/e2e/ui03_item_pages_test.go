//go:build e2e

package e2e

// UI03 on item pages (UI03_standard_source_field):
// the numbers of an index strategy, a fixed account, an income rider and a
// treaty are each the standard source field.

import (
	"path/filepath"
	"strings"
	"testing"
)

// A strategy's and the fixed account's numbers on their pages: each the
// standard field with the five sources; a value typed, a schedule's one
// rate for every year and Default saved and read back as the file holds
// them.
func TestUI03StrategyNumbers(t *testing.T) {
	e := newEnvWith(t, strategyScenarios)
	l := kitStrategyLines[0]
	e.open("/product/fia/strategies/0")
	e.wait(`!!document.querySelector("[data-strategy=SP500_CAP]")`)
	five := []string{"Default", "Value", "In-force", "Table", "Varies by"}
	for _, row := range []string{"term_months", "floor", "cap_by_policy_year", "credit_multiplier_by_policy_year", "index.dividend_yield"} {
		if got := e.sourcesOf(`[data-row="` + row + `"]`); strings.Join(got, ",") != strings.Join(five, ",") {
			t.Errorf("%s offers %v", row, got)
		}
	}
	e.typeIn(`[data-row=floor] input`, "-0.01")
	e.typeIn(`[data-row="index.dividend_yield"] input`, "0.015")
	e.pickSource(`[data-row=credit_multiplier_by_policy_year]`, "value")
	e.typeIn(`[data-row=credit_multiplier_by_policy_year] input`, "1.1")
	e.pickSource(`[data-row=term_months]`, "default")
	e.save()
	txt := strategyText(t, filepath.Join(e.td, l.basis), "SP500_CAP")
	for _, want := range []string{"floor: -0.01", "dividend_yield: 0.015", "credit_multiplier_by_policy_year: [1.1]"} {
		if !strings.Contains(txt, want) {
			t.Errorf("the saved strategy has no %q:\n%s", want, txt)
		}
	}
	if strings.Contains(txt, "term_months") {
		t.Errorf("Default kept term_months:\n%s", txt)
	}
	// Reopened: the values as saved.
	e.open("/product/fia/strategies/0")
	e.wait(`!!document.querySelector("[data-strategy=SP500_CAP] [data-row=floor] input")`)
	var got struct{ Floor, Yield string }
	e.js(`({ Floor: document.querySelector("[data-row=floor] input").value, Yield: document.querySelector('[data-row="index.dividend_yield"] input').value })`, &got)
	if got.Floor != "-0.01" || got.Yield != "0.015" {
		t.Errorf("reopened: %+v", got)
	}
	// The fixed account: floor, ceiling, declared rate and its share.
	e.open("/product/fia/fixed")
	e.wait(`!!document.querySelector("[data-fixed-account]")`)
	if e.has(`[data-fixed-account] .klist`) {
		e.clickSel(`[data-fixed-account] .klist a.row`)
		e.wait(`!!document.querySelector("[data-fixed-account] [data-strategy]")`)
	}
	for _, row := range []string{"floor", "ceiling", "declared_rate_by_policy_year", "default_premium_allocation"} {
		if got := e.sourcesOf(`[data-fixed-account] [data-row="` + row + `"]`); strings.Join(got, ",") != strings.Join(five, ",") {
			t.Errorf("fixed %s offers %v", row, got)
		}
	}
	e.noErrors("UI03 strategy numbers")
}

// An income rider's numbers on its page: each the standard field with the
// five sources; values typed saved and read back.
func TestUI03IncomeRiderNumbers(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fia/riders")
	e.wait(`!!document.querySelector("[data-master='glwb'] input")`)
	e.js(`(() => { const i = document.querySelector("[data-master='glwb'] input"); if (!i.checked) i.click(); return true; })()`, nil)
	every := `[data-income-riders='fixed_indexed_annuity.contract.glwb'] a.row[data-item='Every policy']`
	e.wait(`!!document.querySelector(` + jsString(every) + `)`)
	e.clickSel(every)
	e.wait(`/\/riders\/0$/.test(location.hash) && !!document.querySelector(".kincome [data-row='fee_pct'] input")`)
	five := []string{"Default", "Value", "In-force", "Table", "Varies by"}
	for _, k := range []string{"benefit_base_bonus_pct", "benefit_base_bonus_months", "roll_up.rate", "roll_up.years", "income_available.min_age", "income_available.after_policy_years", "fee_pct", "fee_years", "efficiency"} {
		if got := e.sourcesOf(`.kincome [data-row="` + k + `"]`); strings.Join(got, ",") != strings.Join(five, ",") {
			t.Errorf("%s offers %v", k, got)
		}
	}
	e.typeIn(`.kincome [data-row="roll_up.rate"] input`, "0.05")
	e.typeIn(`.kincome [data-row="fee_years"] input`, "10")
	e.typeIn(`.kincome [data-row="fee_pct"] input`, "0.011")
	e.save()
	raw := e.readFile("liability_assumptions_fia.yaml")
	for _, want := range []string{"rate: 0.05", "fee_years: 10", "fee_pct: 0.011"} {
		if !strings.Contains(raw, want) {
			t.Errorf("the saved rider has no %q:\n%s", want, raw)
		}
	}
	e.open("/product/fia/riders/0")
	e.wait(`!!document.querySelector(".kincome [data-row='fee_pct'] input")`)
	var got struct{ Rate, Years string }
	e.js(`({ Rate: document.querySelector('.kincome [data-row="roll_up.rate"] input').value, Years: document.querySelector('.kincome [data-row="fee_years"] input').value })`, &got)
	if got.Rate != "0.05" || got.Years != "10" {
		t.Errorf("reopened: %+v", got)
	}
	e.noErrors("UI03 income rider numbers")
}

// A treaty's numbers on its page: each the standard field with the five
// sources (the rates' Value a flat rate per 1,000, Table the rate table);
// values typed saved and read back.
func TestUI03TreatyNumbers(t *testing.T) {
	e := newEnv(t)
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.treatyRow("yrt_xs_600")
	five := []string{"Default", "Value", "In-force", "Table", "Varies by"}
	for _, k := range []string{"excess_of_retention", "layer_limit", "recapture_after_policy_year", "recapture_fee", "per_policy_annual", "rates", "rates.scalar"} {
		want := five
		if k == "rates" { // a YRT treaty needs its rates: no Default (TestYRTRatesOfferNoDefault)
			want = five[1:]
		}
		if got := e.sourcesOf(`#treaty-page [data-row="` + k + `"]`); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("yrt %s offers %v", k, got)
		}
	}
	e.typeIn(`#treaty-page [data-row="per_policy_annual"] input`, "1.5")
	e.typeIn(`#treaty-page [data-row="recapture_after_policy_year"] input`, "12")
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("not saved: %s", msg)
	}
	blk := treatyBlock(e.readFile("reinsurance_preneed.yaml"), "yrt_xs_600")
	for _, want := range []string{"per_policy_annual: 1.5", "recapture_after_policy_year: 12", "excess_of_retention: 600"} {
		if !strings.Contains(blk, want) {
			t.Errorf("the saved treaty has no %q:\n%s", want, blk)
		}
	}
	// The rates as one rate per 1,000 (Value).
	e.pickSource(`#treaty-page [data-row="rates"]`, "value")
	e.typeIn(`#treaty-page [data-row="rates"] input`, "1.25")
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("not saved: %s", msg)
	}
	if blk := treatyBlock(e.readFile("reinsurance_preneed.yaml"), "yrt_xs_600"); !strings.Contains(blk, "rates:\n      1.25\n") { // where the block it replaces stood (kindSwap)
		t.Errorf("the flat rate:\n%s", blk)
	}
	// The coinsurance treaty: its allowance by policy year and commission.
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.treatyRow("coins_mp5_50")
	for _, k := range []string{"allowance_pct_of_premium_by_policy_year", "recapture_after_policy_year", "initial_ceding_commission", "initial_ceding_commission_pct_of_ceded_reserve"} {
		if got := e.sourcesOf(`#treaty-page [data-row="` + k + `"]`); strings.Join(got, ",") != strings.Join(five, ",") {
			t.Errorf("coinsurance %s offers %v", k, got)
		}
	}
	e.noErrors("UI03 treaty numbers")
}

// A life rider's numbers on its page: each the standard field with the
// five sources; a value typed saved.
func TestUI03RiderNumbers(t *testing.T) {
	e := ridersEnv(t)
	e.open("/product/rterm/riders")
	e.wait(`!!document.querySelector("[data-list='riders'] a.row[data-item='ADB']")`)
	e.js(`(() => { document.querySelector("[data-list='riders'] a.row[data-item='ADB']").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector(".krider[data-rider='ADB'] [data-row='to_age'] input")`)
	five := []string{"Default", "Value", "In-force", "Table", "Varies by"}
	for _, k := range []string{"to_age", "term_years", "expense_pct_of_premium"} {
		if !e.has(`.krider [data-row="` + k + `"]`) {
			continue
		}
		if got := e.sourcesOf(`.krider [data-row="` + k + `"]`); strings.Join(got, ",") != strings.Join(five, ",") {
			t.Errorf("%s offers %v", k, got)
		}
	}
	e.typeIn(`.krider [data-row="to_age"] input`, "65")
	e.save()
	if body := e.readFile("riders_term.yaml"); !strings.Contains(body, "to_age: 65") {
		t.Errorf("the saved riders:\n%s", body)
	}
	e.noErrors("UI03 rider numbers")
}

// pickSource opens the source menu of the standard field in the row sel
// and picks the source value (value, default,
// inforce:<column>, table:<file>).
func (e *env) pickSource(sel, value string) {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
	e.clickSel(sel + " .src")
	item := `.kmenu button[data-value=` + jsString(value) + `]`
	e.wait(`!!document.querySelector(` + jsString(item) + `)`)
	e.clickSel(item)
}

// sourcesOf are the sources the standard field in the row sel offers, as
// the UI03 walk names them.
func (e *env) sourcesOf(sel string) []string {
	e.t.Helper()
	var out []string
	e.js(`(async () => {
		const src = document.querySelector(`+jsString(sel+" .src")+`);
		if (!src) return [];
		src.click();
		for (let i = 0; i < 40 && !document.querySelector('.kmenu'); i++) await new Promise(r => setTimeout(r, 25));
		const vals = [...document.querySelectorAll('.kmenu button')].map(b => b.dataset.value || "");
		const heads = [...document.querySelectorAll('.kmenu .kmh, .kmenu button.kmsub .kml')].map(h => h.textContent);
		document.querySelectorAll('.kmenu').forEach(m => { m.unplace && m.unplace(); m.remove(); });
		const out = [];
		if (vals.includes("default")) out.push("Default");
		if (vals.includes("value")) out.push("Value");
		if (vals.some(v => v.startsWith("inforce:")) || heads.includes("In-force column")) out.push("In-force");
		if (vals.some(v => v.startsWith("table:") || v === "browse" || v === "drawer")) out.push("Table");
		if (vals.includes("more:Varies by…")) out.push("Varies by");
		return out;
	})()`, &out)
	return out
}
