//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// spiaSections are a SPIA's index: no Product features, Premiums or
// Riders.
var spiaSections = []string{"Policies", "Current balances", "Mortality", "Commissions", "Expenses", "Reinsurance", "Valuation settings", "Modeling"}

// A new SPIA (SPEC_38j, UI01_1): the note on where its contract terms come
// from, its sections, no More options; nothing still needed, and the
// zero note says the blank mortality table is no deaths (SPEC_E1b).
func TestSPIANewProductLayout(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("spia", "s1")
	e.wait(`!!document.getElementById("layout-note") && !!document.getElementById("readiness")`)
	if got := e.indexLabels(); !slices.Equal(got, spiaSections) {
		t.Errorf("sections %v, want %v", got, spiaSections)
	}
	var page struct {
		Note  string
		Setup bool
		More  int
	}
	e.js(`({ Note: document.getElementById("layout-note").textContent, Setup: false,
		More: [...document.querySelectorAll("#main button, #main a")].filter(b => /More options|Fewer options/.test(b.textContent)).length })`, &page)
	if !strings.Contains(page.Note, "come from each record in the in-force file") {
		t.Errorf("the note: %q", page.Note)
	}
	if page.Setup {
		t.Error("a SPIA shows a Product setup card")
	}
	if page.More != 0 {
		t.Errorf("%d More options links", page.More)
	}
	if got := e.zeroNote(); got != "This product projects no deaths: the mortality table is blank." {
		t.Errorf("the zero note: %q", got)
	}
	e.noRequiredTags("a new SPIA")
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("%d still needed: %s", n, names)
	}
	want := []string{"basis_name", "discount_rate", "lapse_at_horizon"}
	e.toSection("modeling")
	if got := e.fieldOrder("Modeling", ""); !slices.Equal(got, want) {
		t.Errorf("Modeling shows %v, want %v", got, want)
	}
	e.noErrors("new SPIA layout")
}

// The sensitivity page on a SPIA line draws the product page's sections in
// sensitivity mode (SN2b).
func TestSPIASensitivityLayout(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.td, "sens")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "spia_up.yaml")
	os.WriteFile(p, []byte("format_version: 2\nextends: ../liability_assumptions_spia.yaml\nbasis_name: spia up\nmortality:\n  scalar: 0.9\n"), 0o644)
	e.openSens("spia_up", "spia", p, "mortality")
	// The product page in sensitivity mode (SN2b): its sections but
	// Policies, Current balances and Reinsurance, by name in the index; the value the file
	// holds tinted; the rest on Base.
	if got, want := e.railSections(), []string{"Mortality", "Commissions", "Expenses", "Modeling"}; !slices.Equal(got, want) {
		t.Errorf("the sensitivity's sections %v, want %v", got, want)
	}
	var marked bool
	e.js(`!!document.querySelector("[id='field-mortality.scalar'] .num[data-source=value].linked") && !!document.querySelector(".kpage .num[data-source=base]") && !document.querySelector(".kpage [data-inherited], .kpage .opmode, .kpage .unset")`, &marked)
	if !marked {
		t.Error("the sensitivity page is not in sensitivity mode: its own value tinted, the others on Base")
	}
	e.noErrors("SPIA sensitivity layout")
}
