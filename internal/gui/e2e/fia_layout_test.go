//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// fiaSections are an FIA's index.
var fiaSections = []string{"Policies", "Current balances", "Product features", "Premiums", "Fixed account", "Index strategies", "Fees", "Mortality", "Surrenders", "Partial withdrawals", "Annuitization", "Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}

// A new FIA (SPEC_38i, UI01_1): its sections, no More options, Index
// strategies a section of its own, and the contract terms and a strategy
// still needed (the blank mortality table and surrender rates are none,
// SPEC_E1b); none holds a value (no 9% to 3% surrender charges, no FIXED
// strategy). The MVA row starts off.
func TestFIANewProductLayout(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fia", "x1")
	e.wait(`!!document.getElementById("readiness")`)
	if got := e.indexLabels(); !slices.Equal(got, fiaSections) {
		t.Errorf("sections %v, want %v", got, fiaSections)
	}
	var more int
	e.js(`[...document.querySelectorAll("#main button, #main a")].filter(b => /More options|Fewer options/.test(b.textContent)).length`, &more)
	if more != 0 {
		t.Errorf("%d More options links", more)
	}
	e.noRequiredTags("a new FIA")
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("%d still needed: %s", n, names)
	}
	var blank struct {
		Charges, Free string
		Strategies    int
		MVA           bool
	}
	e.toSection("features/surrender")
	e.js(`(() => ({ Charges: document.querySelector("[id='field-fixed_indexed_annuity.contract.surrender_charge_by_policy_year']").textContent,
		Free: document.querySelector("[id='field-fixed_indexed_annuity.contract.free_withdrawal'] input[type=text]").value,
		MVA: !!document.getElementById("feature-mva") }))()`, &blank)
	e.toSection("strategies")
	e.js(`document.querySelectorAll("[id='field-fixed_indexed_annuity.strategies'] input[value='FIXED']").length`, &blank.Strategies)
	// The free amount is empty, its blank meaning (0, decided
	// 2026-11-05) muted (UI02_2d).
	if strings.Contains(blank.Charges, "0.09") || blank.Free != "" || blank.Strategies != 0 || blank.MVA {
		t.Errorf("a new FIA holds values: %+v", blank)
	}
	var labels struct{ Premium, Lapse, Alloc, Rider string }
	e.js(`document.querySelector("[data-row=default_premium_allocation] .lbl span").textContent`, &labels.Alloc)
	// A single premium contract in force: its premiums paid to date on
	// Current balances (CB1), no single premium row on Premiums (UI02_3c).
	e.toSection("balances")
	e.js(`document.querySelector("[data-inforce=premiums_paid] .fname").textContent`, &labels.Premium)
	e.toSection("premiums")
	var single bool
	e.js(`!!document.querySelector("[data-inforce=modal_premium]") || !!document.querySelector("#main [data-inforce=premiums_paid]")`, &single)
	if single {
		labels.Premium += " + a premium row on Premiums"
	}
	e.toSection("lapse")
	e.js(`(document.querySelector("[id='field-lapse.rates_by_policy_year'] .ksheet .ttl") || document.querySelector("[id='field-lapse.rates_by_policy_year'] [data-varied] .lbl > span")).textContent`, &labels.Lapse)
	e.toSection("charges")
	e.js(`(f => (f.querySelector(".fname") || f.querySelector(".lbl > span")).textContent)(document.querySelector("[id='field-fixed_indexed_annuity.rider_fee_pct_of_av']"))`, &labels.Rider)
	if labels.Premium != "Premiums paid to date" || labels.Lapse != "Surrender rate, by policy year" || labels.Alloc != "New premium allocation, by strategy" || labels.Rider != "Rider fee" {
		t.Errorf("labels: %+v", labels)
	}
	e.screenshot("fia_new_layout")
	e.noErrors("new FIA layout")
}

// The GLWB on (Riders) adds its rider, and more still needed; off again, as many as before. Flexible premiums: the
// premium's source; saved as fixed_indexed_annuity.premium_type flexible.
func TestFIAFeatureSwitches(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fia", "x1")
	if n, _ := e.stillNeeded(); n != 0 {
		e.t.Errorf("%d inputs listed as still needed, want none (UI02_2a)", n)
	}
	e.toSection("riders")
	e.clickSel("#feature-glwb .switch")
	e.wait(`!!document.querySelector("#feature-glwb.on") && !!document.querySelector("[data-income-riders] a.row")`)
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("GLWB on: %d still needed, want none", n)
	}
	e.clickSel("#feature-glwb .switch")
	e.wait(`!document.querySelector("#feature-glwb.on")`)
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("GLWB off again: %d still needed, want none", n)
	}
	e.toSection("premiums")
	e.pick("[id='field-fixed_indexed_annuity.premium_type']", "Flexible")
	e.wait(`!!document.querySelector("[data-scheduled-premium] .num.linked") && !document.querySelector("[data-inforce=modal_premium]")`)
	e.save()
	raw, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_x1.yaml"))
	if !strings.Contains(string(raw), "premium_type: flexible") {
		t.Errorf("flexible premiums are not saved as fixed_indexed_annuity.premium_type flexible:\n%s", raw)
	}
	e.noErrors("FIA feature switches")
}

// Minimum cash value on: its three fields appear blank, and the count
// still needed rises by 3.
func TestFIAMinimumCashValue(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fia", "x1")
	if n, _ := e.stillNeeded(); n != 0 {
		e.t.Errorf("%d inputs listed as still needed, want none (UI02_2a)", n)
	}
	e.toSection("features/minimum_cash_value")
	e.clickSel("#feature-minimum_cash_value .switch input")
	e.wait(`!!document.querySelector("[id='field-fixed_indexed_annuity.contract.minimum_cash_value.rate'] [data-varied] .num")`)
	// Three source fields, each at none.
	var cv []string
	e.js(`["premium_pct", "rate", "annual_fee"].map(k => "fixed_indexed_annuity.contract.minimum_cash_value." + k).map(k => document.querySelector("[id='field-" + k + "'] [data-varied] .num[data-source=value] input").value).map(v => v === "0" ? "" : v)`, &cv)
	if !slices.Equal(cv, []string{"", "", ""}) {
		t.Errorf("the minimum cash value's fields: %v", cv)
	}
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("minimum cash value on: %d still needed, want none", n)
	}
	e.noErrors("FIA minimum cash value")
}

// The sensitivity page on an FIA line draws the product page's sections in
// sensitivity mode (SN2b).
func TestFIASensitivityLayout(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.td, "sens")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "fia_up.yaml")
	os.WriteFile(p, []byte("format_version: 2\nextends: ../liability_assumptions_fia.yaml\nbasis_name: fia up\nlapse:\n  scalar: 1.1\n"), 0o644)
	e.openSens("fia_up", "fia", p, "lapse")
	// The product page in sensitivity mode (SN2b): its sections but
	// Policies, Current balances and Reinsurance, by name in the index; the value the file
	// holds tinted; the rest on Base.
	if got, want := e.railSections(), append(slices.Clone(fiaSections[2:len(fiaSections)-3]), "Valuation settings", "Modeling"); !slices.Equal(got, want) {
		t.Errorf("the sensitivity's sections %v, want %v", got, want)
	}
	var marked bool
	e.js(`!!document.querySelector("[id='field-lapse.scalar'] .num[data-source=value].linked") && !!document.querySelector(".kpage .num[data-source=base]") && !document.querySelector(".kpage [data-inherited], .kpage .opmode, .kpage .unset")`, &marked)
	if !marked {
		t.Error("the sensitivity page is not in sensitivity mode: its own value tinted, the others on Base")
	}
	e.noErrors("FIA sensitivity layout")
}

func TestFIAMarketValueAdjustmentReferenceRow(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fia", "x1")
	e.toSection("features/mva")
	if e.featureIsOn("mva") {
		t.Fatal("a new FIA’s MVA is on")
	}
	e.clickSel("#feature-mva .switch")
	e.wait(`!!document.querySelector("#feature-mva.on") && !!document.querySelector("[data-part=reference_rate] input")`)
	var row struct{ Value, Text string }
	e.js(`(() => { const row = document.querySelector("[data-part=reference_rate]"); return {Value: row.querySelector("input").value, Text: row.textContent}; })()`, &row)
	if row.Value != "" || !strings.Contains(row.Text, "guaranteed rate") {
		t.Fatalf("reference rate field: %+v", row)
	}
	e.noRequiredTags("an FIA with blank MVA terms")
	e.typeIn("[data-part=reference_rate] input", "0.03")
	e.typeIn("[data-part=market_rate] [data-part=rate] input", "0.04")
	e.save()
	contents, err := os.ReadFile(filepath.Join(e.td, "liability_assumptions_x1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contents), "reference_rate: 0.03") || !strings.Contains(string(contents), "market_rate: {rate: 0.04}") {
		t.Fatalf("saved MVA terms: %s", contents)
	}
	e.noErrors("FIA MVA reference rate")
}

// An FIA's MVA left blank says what each blank means (the market rate: no
// adjustment; the floor and cap: no limit; the scenario mode's scale and
// spread: 1 and 0), and saved with the market rate blank it loads as no
// adjustment, not as a market rate of 0.
func TestFIAMarketValueAdjustmentBlanks(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fia", "x1")
	e.toSection("features/mva")
	e.clickSel("#feature-mva .switch")
	e.wait(`!!document.querySelector("#feature-mva.on") && !!document.querySelector("[data-part=market_rate] [data-part=rate] input")`)
	placeholder := func(sel string) string {
		var p string
		e.js(`(() => { const i = document.querySelector(`+strconv.Quote(sel+" input")+`); return i ? i.value === "" ? i.placeholder : "value " + i.value : "no input"; })()`, &p)
		return p
	}
	for sel, want := range map[string]string{"[data-part=market_rate] [data-part=rate]": "no adjustment", "[data-part=floor]": "no limit", "[data-part=cap]": "no limit"} {
		if got := placeholder(sel); got != want {
			t.Errorf("%s: blank shows %q, want %q", sel, got, want)
		}
	}
	e.typeIn("[data-part=reference_rate] input", "0.03")
	e.save()
	b, err := assumptions.LoadBasis(filepath.Join(e.td, "liability_assumptions_x1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := b.FixedIndexedAnnuity.MVA.Values(); len(got) != 1 || got[0] != nil {
		t.Errorf("an MVA saved with a blank market rate loads as %+v, want no adjustment", got)
	}
	// The scenario mode's scale and spread.
	var picked bool
	e.js(`(() => { const b = [...document.querySelectorAll("[data-part=market_rate] button, [data-part=market_rate] label")].find((x) => x.textContent.trim() === "From scenarios"); if (b) b.click(); return !!b; })()`, &picked)
	if !picked {
		t.Fatal("no From scenarios choice on the MVA market rate")
	}
	e.wait(`!!document.querySelector("[data-part=market_rate] [data-part=spread] input")`)
	for sel, want := range map[string]string{"[data-part=market_rate] [data-part=scalar]": "1", "[data-part=market_rate] [data-part=spread]": "0"} {
		if got := placeholder(sel); got != want {
			t.Errorf("%s: blank shows %q, want %q", sel, got, want)
		}
	}
	e.noErrors("FIA MVA blanks")
}
