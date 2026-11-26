//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// iulSections are an IUL's index.
var iulSections = []string{"Policies", "Current balances", "Product features", "Premiums", "Fixed account", "Index strategies", "COI and charges", "Mortality", "Lapse", "Partial withdrawals", "Loans",
	"Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}

// A new IUL (SPEC_38g, UI01_1): its sections, Index strategies in place
// of Crediting rates and no crediting anywhere, the charge source last on
// Modeling; the secondary guarantees a sub-page of Product features under
// its own switch (its lapse inputs with it), Loans a switchable section; no
// Required tag on the page (SPEC_E1b).
func TestIULNewProductLayout(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("iul", "i1")
	e.wait(`!!document.getElementById("readiness")`)
	if got := e.indexLabels(); !slices.Equal(got, iulSections) {
		t.Errorf("sections %v, want %v", got, iulSections)
	}
	var crediting int
	e.toSection("strategies")
	e.js(`document.querySelectorAll("[id*='crediting']").length`, &crediting)
	if crediting != 0 {
		t.Errorf("%d crediting fields on Index strategies", crediting)
	}
	var grace bool
	e.toSection("lapse")
	e.js(`!!document.querySelector("[id='field-indexed_universal_life.grace_period_months']")`, &grace)
	if !grace {
		t.Error("no grace period on Lapse (UI01_4a moves it there)")
	}
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("%d still needed: %s", n, names)
	}

	// The secondary guarantees' and the loans' switches.
	e.toSection("features/secondary_guarantees")
	e.clickSel("[data-master=secondary_guarantees] .switch")
	e.wait(`!!document.querySelector("[id='field-lapse.scalar_while_guaranteed'], [data-guarantees]")`)
	e.toSection("loans")
	e.clickSel("[data-master=policy_loans] .switch")
	e.wait(`!!document.querySelector("[id='field-policy_loans.charged_rate']")`)
	if s := e.indexState("loans"); s != "On" {
		t.Errorf("Loans says %q, want On", s)
	}

	e.noRequiredTags("a new IUL")
	e.screenshot("iul_new_layout")
	e.noErrors("new IUL layout")
}

// The IUL's sensitivity (iul_coi_up_10's shape) draws the product page's sections in
// sensitivity mode (SN2b).
func TestIULSensitivityLayout(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.td, "sens")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "iul_up.yaml")
	os.WriteFile(p, []byte("format_version: 2\nextends: ../liability_assumptions_iul.yaml\nbasis_name: iul up\nindexed_universal_life:\n  coi:\n    scalar: 1.10\n"), 0o644)
	e.openSens("iul_up", "iul", p, "charges")
	// The product page in sensitivity mode (SN2b): its sections but
	// Policies, Current balances and Reinsurance, by name in the index; the value the file
	// holds tinted; the rest on Base.
	if got, want := e.railSections(), append(slices.Clone(iulSections[2:len(iulSections)-3]), "Modeling"); !slices.Equal(got, want) {
		t.Errorf("the sensitivity's sections %v, want %v", got, want)
	}
	var marked bool
	e.js(`!!document.querySelector("[id='field-indexed_universal_life.coi.scalar'] .num[data-source=value].linked") && !!document.querySelector(".kpage .num[data-source=base]") && !document.querySelector(".kpage [data-inherited], .kpage .opmode, .kpage .unset")`, &marked)
	if !marked {
		t.Error("the sensitivity page is not in sensitivity mode: its own value tinted, the others on Base")
	}
	e.noErrors("IUL sensitivity layout")
}
