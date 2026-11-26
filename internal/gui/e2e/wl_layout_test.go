//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A new whole life (SPEC_38c, UI01_1): its sections, no More options, the
// maturity age still needed (the mortality table and lapse rates blank are
// none, SPEC_E1b); the face pattern above the maturity age (UI01_3d,
// mockup wl_features_page; as preneed's).
func TestWholeLifeNewProductLayout(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("whole_life", "w1")
	e.wait(`!!document.getElementById("readiness")`)
	if got := e.indexLabels(); !slices.Equal(got, lifeSections) {
		t.Errorf("sections %v, want %v", got, lifeSections)
	}
	var more int
	e.js(`[...document.querySelectorAll("#main button, #main a")].filter(b => /More options|Fewer options/.test(b.textContent)).length`, &more)
	if more != 0 {
		t.Errorf("%d More options links", more)
	}
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("%d still needed: %s", n, names)
	}
	var page struct {
		LapseName     string
		MaturityFirst bool
	}
	e.toSection("features")
	e.js(`!!(document.getElementById("field-maturity_age").compareDocumentPosition(document.getElementById("feature-death_benefit_options")) & Node.DOCUMENT_POSITION_FOLLOWING)`, &page.MaturityFirst)
	e.toSection("lapse")
	e.js(`(document.querySelector("[id='field-lapse.rates_by_policy_year'] .ksheet .ttl") || document.querySelector("[id='field-lapse.rates_by_policy_year'] [data-varied] .lbl > span")).textContent`, &page.LapseName)
	if page.LapseName != "Lapse rate, by policy year" || page.MaturityFirst {
		t.Errorf("the page: %+v", page)
	}
	e.screenshot("wl_new_layout")
	e.noErrors("new whole life layout")
}

// The switches drive the page: Dividends on adds the dividends, whose
// method shows only its own keys; When a policy stops paying, extended
// term shows its inputs, none when it takes the cash value; Loans on adds
// the loans, the loan rate inside.
func TestWholeLifeFeatureSwitches(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("whole_life", "w1")
	e.toSection("dividends")
	e.clickSel("[data-master=dividends] .switch")
	e.wait(`!!document.querySelector("[id='field-dividends.scale.table']") && !!document.querySelector("a[data-sub=interest_adjustment]")`)
	if e.shown("field-dividends.bonus.rate_by_policy_year")[0] {
		t.Error("method scale shows the reversionary bonus' keys")
	}
	e.clickSel(`[id='field-dividends.method'] label[data-value='reversionary_bonus']`)
	e.wait(`!!document.querySelector("[id='field-dividends.bonus.rate_by_policy_year']") && !document.querySelector("[id='field-dividends.scale.table']")`)

	shown := func() []string {
		var ids []string
		e.toSection("features")
		e.js(`["rpu_basis", "rpu_min_premium_years", "eti_amount", "eti_mortality_scalar"].filter(k => !!document.getElementById("field-" + k))`, &ids)
		e.toSection("lapse")
		if e.shown("field-paid_up_lapse.rates_by_policy_year")[0] {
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
		t.Errorf("lapsing again, the page shows %v", got)
	}

	e.toSection("loans")
	e.clickSel("[data-master=policy_loans] .switch")
	e.wait(`!!document.querySelector("[id='field-policy_loans.charged_rate'] [data-loans]")`)
	e.noErrors("whole life feature switches")
}

// shown reports which of the elements (by id) the page draws.
func (e *env) shown(ids ...string) []bool {
	e.t.Helper()
	var out []bool
	e.js(`(() => [`+jsStrings(ids)+`].map(id => !!document.getElementById(id)))()`, &out)
	return out
}

func jsStrings(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += ","
		}
		out += jsString(s)
	}
	return out
}

// The sensitivity page on a whole life line draws the product page's sections in
// sensitivity mode (SN2b).
func TestWholeLifeSensitivityLayout(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.td, "sens")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "wl_up.yaml")
	os.WriteFile(p, []byte("format_version: 2\nextends: ../liability_assumptions_wl.yaml\nbasis_name: wl up\nlapse:\n  scalar: 1.1\n"), 0o644)
	e.newProduct("whole_life", "w1")
	e.openSens("wl_up", "w1", p, "lapse")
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
	e.noErrors("whole life sensitivity layout")
}
