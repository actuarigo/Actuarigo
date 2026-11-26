//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// iswlField is the selector of an ISWL field's box.
func iswlField(key string) string { return "[id='field-interest_sensitive_whole_life." + key + "']" }

// in reports whether the element sel is in the section titled group: on
// the product page, drawn on that section's page (going there); on a page
// drawing every section (a sensitivity's), inside its card.
func (e *env) in(group, sel string) bool {
	e.t.Helper()
	var framed, ok bool
	e.js(`!!document.getElementById("page-title")`, &framed)
	if framed {
		e.toSectionTitled(group)
		e.js(`!!document.querySelector("`+sel+`")`, &ok)
		return ok
	}
	e.js(`(() => { const el = document.querySelector("`+sel+`"); const g = el && el.closest("section.card.group"); return !!g && g.querySelector("header h2").textContent === "`+group+`"; })()`, &ok)
	return ok
}

// iswlSections are an ISWL's index.
var iswlSections = []string{"Policies", "Current balances", "Product features", "Premiums", "Crediting rates", "COI and charges", "Mortality", "Lapse", "Loans", "Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}

// A new ISWL (SPEC_38h, UI01_1): its sections in order; the COI and the
// charges on COI and charges, the surrender value and excess interest
// under Product features, the accumulation rate one block on Crediting
// rates with the guaranteed fund rate in it (SPEC_V15); its required
// inputs still needed, not the blank experience ones (SPEC_E1b).
func TestISWLNewProductLayout(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("iswl", "w1")
	e.wait(`!!document.getElementById("readiness")`)
	if got := e.indexLabels(); !slices.Equal(got, iswlSections) {
		t.Errorf("sections %v, want %v", got, iswlSections)
	}
	// Product features' three sub-pages (UI01_3d).
	for k, sub := range map[string]string{"pua_purchase_rate.table": "excess_interest", "surrender_charge_by_policy_year": "surrender", "death_benefit_fund_factor": "death_benefit"} {
		var ok bool
		e.toSection("features/" + sub)
		if e.js(`!!document.querySelector("`+iswlField(k)+`")`, &ok); !ok {
			t.Errorf("%s is not on Product features › %s", k, sub)
		}
	}
	for _, k := range []string{"coi.table", "premium_load_by_policy_year", "policy_fee_monthly", "pct_of_fund_annual"} {
		if !e.in("COI and charges", iswlField(k)) {
			t.Errorf("%s is not on COI and charges", k)
		}
	}
	if !e.in("Modeling", iswlField("conversion")) {
		t.Error("the conversion is not on Modeling")
	}
	var labels struct{ COI, Guaranteed, Lapse string }
	e.toSection("charges")
	e.js(`document.querySelector("`+iswlField("coi.table")+` .fname").textContent`, &labels.COI)
	if !e.in("Crediting rates", iswlField("accumulation_rate")) {
		t.Error("the accumulation rate is not on Crediting rates")
	}
	e.js(`document.querySelector("`+iswlField("accumulation_rate")+` [data-part=guaranteed_rate] .lbl > span").textContent`, &labels.Guaranteed)
	e.toSection("lapse")
	e.js(`(document.querySelector("[id='field-lapse.rates_by_policy_year'] .ksheet .ttl") || document.querySelector("[id='field-lapse.rates_by_policy_year'] [data-varied] .lbl > span")).textContent`, &labels.Lapse)
	if labels.COI != "COI rates" || labels.Guaranteed != "Guaranteed fund rate" || labels.Lapse != "Lapse rate, by policy year" {
		t.Errorf("labels: %+v", labels)
	}
	var dynamic bool
	e.js(`!!document.getElementById("feature-dynamic_lapse")`, &dynamic)
	if dynamic {
		t.Error("an ISWL offers dynamic lapse")
	}
	e.noRequiredTags("a new ISWL")
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("%d still needed: %s", n, names)
	}
	e.screenshot("iswl_new_layout")
	e.noErrors("new ISWL layout")
}

// Excess interest (a pick on Product features › Excess interest) switches the PUA
// inputs: credited to the fund hides the purchase table (and it is no
// longer counted), the cash value table stays; the MVA on (Product
// features) adds its market rate to what is still needed; Loans and Riders
// are switchable sections, loans requiring nothing.
func TestISWLFeatureSwitches(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("iswl", "w1")
	if n, _ := e.stillNeeded(); n != 0 {
		e.t.Errorf("%d inputs listed as still needed, want none (UI02_2a)", n)
	}
	e.toSection("features/excess_interest")
	shown := func() (purchase, cash bool) {
		e.js(`!!document.querySelector("`+iswlField("pua_purchase_rate.table")+`")`, &purchase)
		e.js(`!!document.querySelector("`+iswlField("pua_cash_value_rate.table")+`")`, &cash)
		return
	}
	if p, c := shown(); !p || !c {
		t.Errorf("paid-up additions: purchase table %v, cash value table %v; want both", p, c)
	}
	e.pick(iswlField("increase"), "Credited to the fund")
	e.wait(`!document.querySelector("` + iswlField("pua_purchase_rate.table") + `")`)
	if p, c := shown(); p || !c {
		t.Errorf("credited to the fund: purchase table %v, cash value table %v; want the cash value table only", p, c)
	}
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("credited to the fund: %d still needed, want none", n)
	}
	e.pick(iswlField("increase"), "Buys paid-up additions")
	e.wait(`!!document.querySelector("` + iswlField("pua_purchase_rate.table") + `")`)
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("back to paid-up additions: %d still needed, want none", n)
	}
	e.toSection("features/surrender")
	if e.featureIsOn("mva") {
		t.Error("a new ISWL's MVA is on")
	}
	e.clickSel("#feature-mva .switch")
	e.wait(`!!document.querySelector("#feature-mva.on ` + iswlField("market_value_adjustment") + `")`)
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("MVA on: %d still needed, want none (its market rate; the period is the guarantee period)", n)
	}
	e.toSection("loans")
	e.clickSel("[data-master=policy_loans] .switch")
	e.wait(`!!document.querySelector("[id='field-policy_loans.charged_rate']")`)
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("loans on: %d still needed, want none (loans require nothing)", n)
	}
	if s := e.indexState("riders"); s != "Off" {
		t.Errorf("Riders says %q, want Off", s)
	}
	e.noErrors("ISWL feature switches")
}

// The shipped ISWL fixture is complete: its page needs nothing; a
// sensitivity on it draws the product page's sections in sensitivity mode (SN2b).
func TestISWLSensitivityLayout(t *testing.T) {
	e := newEnv(t)
	e.open("/product/iswl")
	e.wait(`!!document.getElementById("readiness")`)
	if n, groups := e.stillNeeded(); n != 0 {
		t.Errorf("the ISWL fixture still needs %d: %s", n, groups)
	}
	dir := filepath.Join(e.td, "sens")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "iswl_up.yaml")
	os.WriteFile(p, []byte("format_version: 2\nextends: ../liability_assumptions_iswl.yaml\nbasis_name: iswl up\nlapse:\n  scalar: 1.1\n"), 0o644)
	e.openSens("iswl_up", "iswl", p, "lapse")
	// The product page in sensitivity mode (SN2b): its sections but
	// Policies, Current balances and Reinsurance, by name in the index; the value the file
	// holds tinted; the rest on Base.
	if got, want := e.railSections(), append(slices.Clone(iswlSections[2:len(iswlSections)-3]), "Modeling"); !slices.Equal(got, want) {
		t.Errorf("the sensitivity's sections %v, want %v", got, want)
	}
	var marked bool
	e.js(`!!document.querySelector("[id='field-lapse.scalar'] .num[data-source=value].linked") && !!document.querySelector(".kpage .num[data-source=base]") && !document.querySelector(".kpage [data-inherited], .kpage .opmode, .kpage .unset")`, &marked)
	if !marked {
		t.Error("the sensitivity page is not in sensitivity mode: its own value tinted, the others on Base")
	}
	e.noErrors("ISWL sensitivity layout")
}

// ISWL's raw annual rate survives repeated browser edits and saves.
func TestISWLCOIAnnualDecimalRateRoundTrip(t *testing.T) {
	e := newEnv(t)
	for _, rate := range []string{"0.0005", "0.5", "0.0005"} {
		e.open("/product/iswl/charges")
		sel := iswlField("coi.additive")
		e.wait(`!!document.querySelector("` + sel + ` input")`)
		var words string
		e.js(`document.querySelector("`+sel+`").innerText`, &words)
		if !strings.Contains(words, "annual decimal rate") || strings.Contains(words, "per 1,000 / yr") {
			t.Errorf("COI editor: %s", words)
		}
		e.setIn(sel, "input", rate)
		e.save()
		e.open("/product/iswl/charges")
		e.wait(`!!document.querySelector("` + sel + ` input")`)
		var got string
		e.js(`document.querySelector("`+sel+` input").value`, &got)
		if got != rate {
			t.Errorf("saved %s, reopened %s", rate, got)
		}
	}
	e.noErrors("ISWL annual decimal COI rate")
}
