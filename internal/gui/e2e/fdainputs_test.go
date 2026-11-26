//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// fdaRatesProjection is a projection with one FDA line on the in-force file
// that gives each contract's current rate (credited_rate) and declares its
// guaranteed minimum rate as an attribute (spec 20c).
const fdaRatesProjection = e2eProjection + "  - {name: fda_rates, product: fda, inforce: modelpoints_fda_rates.csv, inforce_layout: inforce/actuarigo_fda_rates.yaml, assumptions: liability_assumptions_fda.yaml}\n"

// The crediting floor read from an in-force attribute through the page
// (UI01_3a): the Guaranteed minimum rate's source menu lists the file's
// columns (UI01_6c); guaranteed_min_rate, declared as an attribute, picked, the field is linked to it, its blank cells
// the rate typed under it (blank: the run stops); saved as {from_inforce,
// default}, it loads, each policy's floor its own; Value is the rate it
// was.
func TestCreditingFloorFromInforcePage(t *testing.T) {
	e := newEnvWith(t, fdaRatesProjection)
	e.open("/product/fda_rates/crediting")
	floor := creditingRow("floor")
	e.wait(`!!` + floor + `?.querySelector(".num[data-source=value]")`)
	e.clickSel(`[data-crediting="account_value.crediting"] [data-part="floor"] .num .src`)
	e.wait(`!!document.querySelector(".kmenu button[data-value='inforce:guaranteed_min_rate']")`)
	var opts []string
	e.js(`[...document.querySelectorAll(".kmenu button[data-value^='inforce:']")].map(b => b.dataset.value)`, &opts)
	// Every column of the file holding numbers (UI01_6c); the attribute
	// declared on guaranteed_min_rate is the one read.
	if strings.Join(opts, ",") != "inforce:issue_age,inforce:policy_count,inforce:pay_years,inforce:modal_premium,inforce:account_value,inforce:current_credited_rate,inforce:guaranteed_min_rate" {
		t.Fatalf("the floor's columns: %v", opts)
	}
	e.clickSel(".kmenu button[data-value='inforce:guaranteed_min_rate']")
	blank := `document.querySelector('[data-crediting="account_value.crediting"] [data-floor-blank] input')`
	e.wait(`!!` + floor + `?.querySelector(".num.linked") && !!` + blank)
	var st struct{ Linked, Blank, Placeholder string }
	e.js(`(() => ({ Linked: `+floor+`.querySelector(".num .txt").textContent, Blank: `+blank+`.value, Placeholder: `+blank+`.placeholder }))()`, &st)
	if st.Linked != "guaranteed_min_rate" || st.Blank != "" || st.Placeholder != "blank: stop the run" {
		t.Errorf("picked: %+v", st)
	}
	e.typeIn(`[data-crediting="account_value.crediting"] [data-floor-blank] input`, "0.01")
	e.fullShot("crediting_floor_from_inforce")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the save did not complete")
	}
	e.noErrors("the floor read from the in-force file")
	p := filepath.Join(e.td, "liability_assumptions_fda.yaml")
	body, _ := os.ReadFile(p)
	if !strings.Contains(string(body), "floor: {from_inforce: guaranteed_min_rate, default: 0.01}") {
		t.Fatalf("saved file:\n%s", body)
	}
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	for cell, want := range map[string]float64{"0.02": 0.02, "": 0.01} {
		c, err := b.AccountValue.Crediting.For(assumptions.Policy{Attrs: map[string]string{"guaranteed_min_rate": cell}})
		if err != nil || c.Floor != want {
			t.Errorf("%q: floor %v (%v), want %v", cell, c.Floor, err, want)
		}
	}
	// Value: the rate of a blank cell, typed as one rate again.
	e.clickSel(`[data-crediting="account_value.crediting"] [data-part="floor"] .num .src`)
	e.wait(`!!document.querySelector(".kmenu button[data-value=value]")`)
	e.clickSel(".kmenu button[data-value=value]")
	e.wait(`` + floor + `?.querySelector(".num[data-source=value] input")?.value === "0.01"`)
}

// With credited_rate mapped, the Current credited rate is In-force (the
// field linked to its column), the stub the rate of a blank cell under
// it; Maintain current (hold_stub) leaves the renewal group no inputs and
// is saved.
func TestCreditingStubNoteAndHold(t *testing.T) {
	e := newEnvWith(t, fdaRatesProjection)
	e.open("/product/fda_rates/crediting")
	stub := creditingRow("stub")
	e.wait(`!!` + stub + `?.querySelector(".num.linked[data-source=inforce]")`)
	var st struct{ Linked, Blank string }
	e.js(`(() => ({ Linked: `+stub+`.querySelector(".num .txt").textContent, Blank: document.querySelector('[data-crediting="account_value.crediting"] [data-stub-blank] input').value }))()`, &st)
	if st.Linked != "current_credited_rate" || st.Blank != "0.0425" {
		t.Errorf("the current rate from the file: %+v", st)
	}
	e.pickIn(creditingRow("renewal"), "Maintain current")
	var inputs int
	e.js(`document.querySelectorAll('[data-crediting="account_value.crediting"] [data-cgroup="renewal"] input:not([type=radio]), [data-crediting="account_value.crediting"] [data-cgroup="renewal"] select').length`, &inputs)
	if inputs != 0 {
		t.Errorf("maintaining the current rate, the renewal rate still has %d inputs", inputs)
	}
	e.screenshot("crediting_hold_stub")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the save did not complete")
	}
	e.noErrors("the stub and hold_stub")
	body, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	if !strings.Contains(string(body), "hold_stub: true") {
		t.Fatalf("saved file:\n%s", body)
	}
	b, err := assumptions.LoadBasis(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := b.AccountValue.Crediting.For(assumptions.Policy{}); !c.HoldStub {
		t.Error("hold_stub not loaded")
	}
}
