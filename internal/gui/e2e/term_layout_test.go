//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// termSections are term's index.
var termSections = []string{"Policies", "Current balances", "Product features", "Premiums", "Mortality", "Lapse", "Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}

// A new term product (SPEC_38b, UI01_1): its sections in order, no More
// options; its mortality table and lapse rates blank, none still needed
// (SPEC_E1b); the lapse rates and the shock at an anniversary in term's
// words; the modeling choices in their order; Riders a switchable section,
// the cash values under Product features.
func TestTermNewProductLayout(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("term", "t1")
	e.wait(`!!document.getElementById("readiness")`)
	if got := e.indexLabels(); !slices.Equal(got, termSections) {
		t.Errorf("sections %v, want %v", got, termSections)
	}
	var more int
	e.js(`[...document.querySelectorAll("#main button, #main a")].filter(b => /More options|Fewer options/.test(b.textContent)).length`, &more)
	if more != 0 {
		t.Errorf("%d More options links", more)
	}
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("%d still needed: %s", n, names)
	}
	var labels struct{ Lapse, Skew, Premium string }
	e.toSection("lapse")
	e.js(`(() => ({ Lapse: (document.querySelector("[id='field-lapse.rates_by_policy_year'] .ksheet .ttl") || document.querySelector("[id='field-lapse.rates_by_policy_year'] [data-varied] .lbl > span")).textContent,
		Skew: document.querySelector("#feature-skew .fhead .name").textContent }))()`, &labels)
	e.toSection("premiums")
	e.js(`document.querySelector("[id='field-premium.type'] .lbl span").textContent`, &labels.Premium)
	if labels.Lapse != "Lapse rate, by policy year" || labels.Skew != "Shock lapse at an anniversary" || labels.Premium != "The premium comes from" {
		t.Errorf("labels: %+v", labels)
	}
	// The mortality and lapse mechanics moved to Mortality and Lapse (UI01_4b, UI01_4a).
	want := []string{"discount_rate", "lapse_at_horizon"}
	e.toSection("modeling")
	if got := e.fieldOrder("Modeling", ""); !slices.Equal(got, want[:]) && !slices.Equal(got, append([]string{"basis_name"}, want...)) {
		t.Errorf("Modeling shows %v, want %v", got, want)
	}
	if s := e.indexState("riders"); s != "Off" {
		t.Errorf("Riders says %q, want Off", s)
	}
	if !e.in("Product features", "a[data-sub=cash_values]") {
		t.Error("cash values are not under Product features")
	}
	e.screenshot("term_new_layout")
	e.noErrors("new term layout")
}

// The post-level term period's master switch (its sub-page of Product
// features) adds its inputs,
// its sub-blocks in order; off removes them. When a policy stops paying,
// Extended term shows what it covers and its mortality (Product features)
// and its lapses (Lapse); Takes the cash value hides them again. Filling
// the required inputs makes the product ready (only its in-force file
// left).
func TestTermPostLevelAndOnStopping(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("term", "t1")
	e.toSection("features/post_level_term")
	if e.featureIsOn("post_level_term") {
		t.Error("a new term's post-level period is on")
	}
	e.clickSel("#feature-post_level_term .switch")
	e.wait(`!!document.querySelector(".kpage [id='field-post_level_term.art_premium_per_1000']")`)
	var heads []string
	e.js(`[...document.querySelectorAll(".kpage .chunk-subhead")].map(h => h.textContent)`, &heads)
	if want := []string{"Premium", "Shock lapse", "Mortality deterioration"}; !slices.Equal(heads, want) {
		t.Errorf("the post-level sub-blocks %v, want %v", heads, want)
	}
	e.js(`document.getElementById("feature-post_level_term").scrollIntoView()`, nil)
	e.screenshot("term_post_level")
	e.clickSel("#feature-post_level_term .switch")
	e.wait(`!document.querySelector("#feature-post_level_term.on")`)

	shown := func() bool {
		var on, lapse bool
		e.toSection("features")
		e.js(`!!document.querySelector("[id='field-eti_amount']") && !!document.querySelector("[id='field-eti_mortality_scalar']")`, &on)
		e.toSection("lapse")
		e.js(`!!document.querySelector("[id='field-paid_up_lapse.rates_by_policy_year']")`, &lapse)
		return on && lapse
	}
	if shown() {
		t.Error("the extended term inputs show before Extended term is picked")
	}
	e.toSection("features")
	e.pick("[id='field-eti_election']", "Extended term")
	if !shown() {
		t.Error("Extended term does not show what it covers, its mortality and its lapses")
	}
	e.toSection("features")
	e.pick("[id='field-eti_election']", "Lapses")
	if shown() {
		t.Error("Takes the cash value still shows the extended term inputs")
	}

	e.toSection("mortality")
	e.js(`(() => { const i = document.getElementById("field-mortality.table").querySelector("input[type=text]"); i.value = "../tables/USA_Mortality/2012_iam_period_anb.csv"; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.toSection("lapse")
	e.pasteList("[id='field-lapse.rates_by_policy_year']", "0.08, 0.05, 0.04")
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("filled in: %d still needed", n)
	}
	e.save()
	if items, _ := e.readiness(); len(items) != 0 {
		t.Errorf("filled in and saved, the page's red line says %v, want nothing", items)
	}
	raw, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_t1.yaml"))
	if !strings.Contains(string(raw), "eti_election: 0") || strings.Contains(string(raw), "rpu_") {
		t.Errorf("a lapse taking the cash value: want eti_election 0 and no reduced paid-up key in the file:\n%s", raw)
	}
	e.noErrors("post-level and on stopping")
}

// The sensitivity page on a term line draws the product page's sections in
// sensitivity mode (SN2b).
func TestTermSensitivityLayout(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.td, "sens")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "term_up.yaml")
	os.WriteFile(p, []byte("format_version: 2\nextends: ../liability_assumptions_term.yaml\nbasis_name: term up\nlapse:\n  scalar: 1.1\n"), 0o644)
	e.openSens("term_up", "term", p, "lapse")
	// The product page in sensitivity mode (SN2b): its sections but
	// Policies, Current balances and Reinsurance, by name in the index; the value the file
	// holds tinted; the rest on Base.
	if got, want := e.railSections(), append(slices.Clone(termSections[2:len(termSections)-3]), "Modeling"); !slices.Equal(got, want) {
		t.Errorf("the sensitivity's sections %v, want %v", got, want)
	}
	var marked bool
	e.js(`!!document.querySelector("[id='field-lapse.scalar'] .num[data-source=value].linked") && !!document.querySelector(".kpage .num[data-source=base]") && !document.querySelector(".kpage [data-inherited], .kpage .opmode, .kpage .unset")`, &marked)
	if !marked {
		t.Error("the sensitivity page is not in sensitivity mode: its own value tinted, the others on Base")
	}
	e.noErrors("term sensitivity layout")
}

// The guaranteed renewable term scale (DC2b item 1) is entered on the
// post-level term sub-page beside the current scale, with the same
// widgets: its start age, its rate (Value: one rate at every age) and its
// policy fee, saved and read back on reopening. Blank, nothing is written.
func TestTermGuaranteedScaleRoundTrip(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, append(raw, []byte("post_level_term:\n  art_premium_per_1000: {start_age: 45, rates: [2, 2, 2.5, 3, 3]}\n")...), 0o644)
	const scale, fee = "[id='field-post_level_term.guaranteed_art_premium_per_1000']", "[id='field-post_level_term.guaranteed_art_policy_fee_annual']"
	open := func() {
		e.open("/product/term/features/post_level_term")
		e.wait(`!!document.querySelector("` + scale + ` [data-part='start_age'] input") && !!document.querySelector("` + fee + ` input")`)
	}
	open()
	var order []string
	e.js(`[...document.querySelectorAll(".kpage [id^='field-post_level_term.']")].map(n => n.id.slice(6)).filter(k => /art_(premium_per_1000|policy_fee_annual)$/.test(k))`, &order)
	if want := []string{"post_level_term.art_premium_per_1000", "post_level_term.art_policy_fee_annual", "post_level_term.guaranteed_art_premium_per_1000", "post_level_term.guaranteed_art_policy_fee_annual"}; !slices.Equal(order, want) {
		t.Errorf("the post-level premium rows %v, want %v", order, want)
	}
	var also string
	e.js(`document.body.innerText`, &also)
	if strings.Contains(also, "reduced paid-up is not supported") {
		t.Error("the page still gives the reduced paid-up reason")
	}
	e.save()
	if after, _ := os.ReadFile(file); strings.Contains(string(after), "guaranteed_art") {
		t.Errorf("a blank guaranteed scale is written:\n%s", after)
	}

	value := func(sel string) {
		e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
		e.clickSel(sel + " .num .src")
		e.wait(`!!document.querySelector(".kmenu button[data-value='value']")`)
		e.clickSel(".kmenu button[data-value='value']")
		e.wait(`!document.querySelector("` + sel + ` .num input").readOnly`)
	}
	e.setIn(scale+" [data-part='start_age']", "input", "50")
	value(scale + " [data-part='rates']")
	e.setIn(scale+" [data-part='rates']", "input", "3.5")
	value(fee)
	e.setIn(fee, "input", "70")
	e.save()
	saved, _ := os.ReadFile(file)
	if !strings.Contains(string(saved), "guaranteed_art_premium_per_1000:") || !strings.Contains(string(saved), "guaranteed_art_policy_fee_annual: 70") {
		t.Errorf("saved:\n%s", saved)
	}
	open()
	var got []string
	e.js(`[document.querySelector("`+scale+` [data-part='start_age'] input").value, document.querySelector("`+scale+` [data-part='rates'] input").value, document.querySelector("`+fee+` input").value]`, &got)
	if !slices.Equal(got, []string{"50", "3.5", "70"}) {
		t.Errorf("reopened %v, want [50 3.5 70]\nsaved:\n%s", got, saved)
	}
	e.noErrors("guaranteed ART scale")
}
