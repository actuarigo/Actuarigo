//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A new preneed (SPEC_38d, UI01_1): its sections, no More options, the
// maturity age still needed and the mortality table and lapse rates
// blank, none tagged Required (SPEC_E1b); the face pattern above the
// maturity age, with preneed's help; the chargebacks a switch under the
// commissions' pick list.
func TestPreneedNewProductLayout(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("preneed", "p1")
	e.wait(`!!document.getElementById("readiness")`)
	if got := e.indexLabels(); !slices.Equal(got, lifeSections) {
		t.Errorf("sections %v, want %v", got, lifeSections)
	}
	var more int
	e.js(`[...document.querySelectorAll("#main button, #main a")].filter(b => /More options|Fewer options/.test(b.textContent)).length`, &more)
	if more != 0 {
		t.Errorf("%d More options links", more)
	}
	e.noRequiredTags("a new preneed")
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("%d still needed: %s", n, names)
	}
	var page struct {
		Maturity, Table, Lapse, LapseName string
		FaceFirst, Chargebacks            bool
	}
	e.toSection("features")
	e.js(`(() => { const face = document.getElementById("feature-death_benefit_options"), mat = document.getElementById("field-maturity_age");
		return { Maturity: mat.querySelector("input[type=text]").value, FaceFirst: !!(face.compareDocumentPosition(mat) & Node.DOCUMENT_POSITION_FOLLOWING) }; })()`, &page)
	e.toSection("mortality")
	e.js(`document.querySelector("[id='field-mortality.table'] input[type=text]").value`, &page.Table)
	e.toSection("lapse")
	e.js(`[...document.querySelectorAll("[id='field-lapse.rates_by_policy_year'] input")].filter(i => i.type !== "checkbox").map(i => i.value).join("")`, &page.Lapse)
	e.js(`(document.querySelector("[id='field-lapse.rates_by_policy_year'] .ksheet .ttl") || document.querySelector("[id='field-lapse.rates_by_policy_year'] [data-varied] .lbl > span")).textContent`, &page.LapseName)
	e.toSection("commissions")
	e.js(`(() => { const picks = document.getElementById("field-commissions.upfront_pct_of_premium"), cb = document.getElementById("feature-chargebacks");
		return !!cb && !!picks && !!(picks.compareDocumentPosition(cb) & Node.DOCUMENT_POSITION_FOLLOWING) && !document.getElementById("pick-chargebacks"); })()`, &page.Chargebacks)
	if page.Maturity != "" || page.Table != "" || page.Lapse != "" {
		t.Errorf("a new preneed holds values: %+v", page)
	}
	if page.LapseName != "Lapse rate, by policy year" || !page.FaceFirst || !page.Chargebacks {
		t.Errorf("the page: %+v", page)
	}
	e.screenshot("preneed_new_layout")
	e.noErrors("new preneed layout")
}

// Each switch adds or removes its inputs: Dividends (a switchable
// section) the dividends (and the interest adjustment's switch), Loans the
// policy loans (adding nothing still needed); When a policy stops paying,
// extended term, its inputs (and the paid-up lapses on Lapse).
func TestPreneedFeatureSwitches(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("preneed", "p1")
	for _, id := range []string{"dividends", "loans"} {
		if s := e.indexState(id); s != "Off" {
			t.Errorf("a new preneed's %s says %q, want Off", id, s)
		}
	}
	if n, _ := e.stillNeeded(); n != 0 {
		e.t.Errorf("%d inputs listed as still needed, want none (UI02_2a)", n)
	}

	e.toSection("dividends")
	e.clickSel("[data-master=dividends] .switch")
	e.wait(`!!document.querySelector("[id='field-dividends.method']") && !!document.querySelector("a[data-sub=interest_adjustment]")`)
	e.clickSel("[data-master=dividends] .switch")
	e.wait(`!document.querySelector("[id='field-dividends.method']") && !document.querySelector("a[data-sub=interest_adjustment]")`)

	e.toSection("loans")
	e.clickSel("[data-master=policy_loans] .switch")
	e.wait(`!!document.querySelector("[id='field-policy_loans.charged_rate'] [data-loans]")`)
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("loans on: %d still needed, want none", n)
	}
	e.clickSel("[data-master=policy_loans] .switch")
	e.wait(`!document.querySelector("[id='field-policy_loans.charged_rate']")`)
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("loans off: %d still needed, want none", n)
	}

	shown := func() []string {
		var ids []string
		e.toSection("features")
		e.js(`["rpu_election", "rpu_basis", "rpu_min_premium_years", "eti_amount", "eti_mortality_scalar"].filter(k => !!document.getElementById("field-" + k))`, &ids)
		var lapse bool
		e.toSection("lapse")
		e.js(`!!document.getElementById("field-paid_up_lapse.rates_by_policy_year")`, &lapse)
		if lapse {
			ids = append(ids, "paid_up_lapse.rates_by_policy_year")
		}
		return ids
	}
	if got := shown(); len(got) != 0 {
		t.Errorf("taking the cash value on stopping, the page shows %v", got)
	}
	e.toSection("features")
	e.pick("[id='field-eti_election']", "Extended term")
	if got := shown(); !slices.Equal(got, []string{"eti_amount", "eti_mortality_scalar", "paid_up_lapse.rates_by_policy_year"}) {
		t.Errorf("extended term, the page shows %v", got)
	}
	e.toSection("features")
	e.pick("[id='field-eti_election']", "Lapses")
	if got := shown(); len(got) != 0 {
		t.Errorf("the cash value again, the page shows %v", got)
	}
	e.noErrors("preneed feature switches")
}

// A preneed whose election varies by plan shows what extended term needs
// (its lapses among them); reduced paid-up's keys are never drawn.
func TestPreneedElectionByPlan(t *testing.T) {
	e := newEnvWith(t, emptyProjection[:len(emptyProjection)-len("lines_of_business: []\n")]+
		"lines_of_business:\n  - {name: pnm, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: pn_mixed.yaml}\n")
	os.WriteFile(filepath.Join(e.td, "pn_mixed.yaml"), []byte("format_version: 2\nextends: liability_assumptions.yaml\nbasis_name: pn_mixed\neti_election:\n  - {plan: MP3, value: 1}\n  - {value: 0}\n"), 0o644)
	e.open("/product/pnm/features")
	e.wait(`!!document.querySelector("[id='field-eti_amount']")`)
	var ids []string
	e.js(`["rpu_election", "eti_election", "rpu_basis", "eti_amount", "eti_mortality_scalar"].filter(k => !!document.getElementById("field-" + k))`, &ids)
	if !slices.Equal(ids, []string{"eti_election", "eti_amount", "eti_mortality_scalar"}) {
		t.Errorf("by plan, Product features shows %v", ids)
	}
	e.toSection("lapse")
	e.wait(`!!document.getElementById("field-paid_up_lapse.rates_by_policy_year")`)
	e.noErrors("preneed election by plan")
}

// The sensitivity page on a preneed line draws the product page's sections in
// sensitivity mode (SN2b).
func TestPreneedSensitivityLayout(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.td, "sens")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "preneed_up.yaml")
	os.WriteFile(p, []byte("format_version: 2\nextends: ../liability_assumptions.yaml\nbasis_name: preneed up\nlapse:\n  scalar: 1.1\n"), 0o644)
	e.openSens("preneed_up", "preneed", p, "lapse")
	// The product page in sensitivity mode (SN2b): its sections but
	// Policies, Current balances and Reinsurance, by name in the index; the value the file
	// holds tinted; the rest on Base.
	if got, want := e.railSections(), append(slices.Clone(lifeSections[2:len(lifeSections)-3]), "Modeling"); !slices.Equal(got, want) {
		t.Errorf("the sensitivity's sections %v, want %v", got, want)
	}
	var marked bool
	e.js(`!!document.querySelector("[id='field-lapse.scalar'] .num[data-source=value].linked") && !!document.querySelector(".kpage .num[data-source=base]") && !document.querySelector(".kpage [data-inherited], .kpage .opmode, .kpage .unset")`, &marked)
	if !marked {
		t.Error("the sensitivity page is not in sensitivity mode: its own value tinted, the others on Base")
	}
	e.noErrors("preneed sensitivity layout")
}
