//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// insetOf is how far the first source field's box on the page sits inside
// its kit group (left and top, in pixels), and whether it is in one.
const insetOf = `(() => {
	const s = document.querySelector("#main [data-withdrawals] .num, #main [data-lapse-rates] .num");
	const g = s && s.closest(".group");
	if (!g) return null;
	const a = s.getBoundingClientRect(), b = g.getBoundingClientRect();
	return { Left: Math.round(a.left - b.left), Top: Math.round(a.top - b.top) };
})()`

// Partial withdrawals (UI02_3d) has a master switch like Loans: off by
// default on a new FDA, the field drawn only while on, the index saying Off
// or On; its field is placed in its group exactly as Surrenders' is; an
// existing file with a schedule opens On; switched off, the file holds the
// engine's none value (an empty schedule).
func TestPartialWithdrawalsSwitch(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fda", "f1")
	e.open("/product/f1/withdrawals")
	e.wait(`!!document.querySelector("[data-master=partial_withdrawals]")`)
	if e.has("[data-master=partial_withdrawals].on") || e.has("[data-withdrawals]") {
		t.Fatal("a new FDA's Partial withdrawals is not off")
	}
	if got := e.indexState("withdrawals"); got != "Off" {
		t.Errorf("the index says %q, want Off", got)
	}
	e.screenshot("ui02_3d_fda_withdrawals_off")

	e.clickSel("[data-master=partial_withdrawals] .switch")
	e.wait(`!!document.querySelector("[data-withdrawals=grid] [data-varied]")`)
	if got := e.indexState("withdrawals"); got != "On" {
		t.Errorf("the index says %q, want On", got)
	}
	var w struct{ Left, Top int }
	e.js(insetOf, &w)
	e.screenshot("ui02_3d_fda_withdrawals_on")

	e.open("/product/f1/lapse")
	e.wait(`!!document.querySelector("[data-lapse-rates] .num")`)
	var s struct{ Left, Top int }
	e.js(insetOf, &s)
	e.screenshot("ui02_3d_fda_surrenders")
	if w.Left < 8 || w.Left != s.Left {
		t.Errorf("the withdrawals field is inset %+v, Surrenders' %+v", w, s)
	}

	// Saved with nothing typed, the file holds a share of 0 (ACT-346: an
	// empty schedule is Off).
	e.save()
	f1 := filepath.Join(e.td, "liability_assumptions_f1.yaml")
	if got := savedKey(t, f1, "account_value.contract.partial_withdrawal_by_policy_year"); fmt.Sprint(got) != "[0]" {
		t.Errorf("On with nothing typed saved %v, want [0]", got)
	}

	// An existing file with a schedule opens On (the fixture's FDA), and
	// switching it off writes the none value.
	e2 := newEnv(t)
	e2.open("/product/fda/withdrawals")
	e2.wait(`!!document.querySelector("[data-master=partial_withdrawals]")`)
	if !e2.has("[data-master=partial_withdrawals].on") || !e2.has("[data-withdrawals=grid] .num[data-source=table][data-list]") {
		t.Fatal("a file with a withdrawal schedule does not open On")
	}
	if got := e2.indexState("withdrawals"); got != "On" {
		t.Errorf("the index says %q, want On", got)
	}
	e2.clickSel("[data-master=partial_withdrawals] .switch")
	// It holds a schedule, so turning it off asks first.
	e2.wait(`!!document.querySelector("dialog #turn-off")`)
	e2.js(`([...document.querySelectorAll("dialog button")].find(b => b.textContent === "Turn off").click(), true)`, nil)
	e2.wait(`!document.querySelector("[data-withdrawals]")`)
	if got := e2.indexState("withdrawals"); got != "Off" {
		t.Errorf("the index says %q, want Off", got)
	}
	e2.save()
	got := savedKey(t, filepath.Join(e2.td, "liability_assumptions_fda.yaml"), "account_value.contract.partial_withdrawal_by_policy_year")
	if l, ok := got.([]any); !ok || len(l) != 0 {
		t.Errorf("switched off, the file holds %v, not an empty schedule", got)
	}
	e2.noErrors("withdrawals switch")
}

// withdrawalsOn turns Partial withdrawals' master switch on when the file
// left it off (no schedule: off).
func (e *env) withdrawalsOn() {
	e.t.Helper()
	e.wait(`!!document.querySelector("[data-master=partial_withdrawals]")`)
	if !e.has("[data-master=partial_withdrawals].on") {
		e.clickSel("[data-master=partial_withdrawals] .switch")
	}
}

// reinsOn turns Reinsurance's master switch on when the product names no
// treaty file (a product opens Off until it has one).
func (e *env) reinsOn() {
	e.t.Helper()
	e.wait(`!!document.querySelector("[data-master=reinsurance]")`)
	if !e.has("[data-master=reinsurance].on") {
		e.clickSel("[data-master=reinsurance] .switch")
	}
}

// Reinsurance has the kit's master switch (UI02_3d): a product with no
// treaty file opens Off, the index saying Off; On shows the treaty list and
// Add treaty; a product with a treaty opens On; turning it off asks, and
// only the product's link goes, the treaty file stays.
func TestReinsuranceSwitch(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.wait(`!!document.querySelector("[data-master=reinsurance]")`)
	if e.has("[data-master=reinsurance].on") || e.has("#reinsurance #add-treaty") {
		t.Fatal("a product with no treaty file does not open Off")
	}
	if got := e.indexState("reinsurance"); got != "Off" {
		t.Errorf("the index says %q, want Off", got)
	}
	e.screenshot("ui02_3d_reinsurance_off")
	e.clickSel("[data-master=reinsurance] .switch")
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	if got := e.indexState("reinsurance"); got != "On" {
		t.Errorf("the index says %q, want On", got)
	}
	e.screenshot("ui02_3d_reinsurance_on")

	// A product with a treaty opens On; Off asks, then drops the link only.
	e.open("/product/preneed_re/reinsurance")
	e.wait(`!!document.querySelector("[data-master=reinsurance].on") && !!document.querySelector("#reinsurance #add-treaty")`)
	if got := e.indexState("reinsurance"); got != "On" {
		t.Errorf("the index says %q, want On", got)
	}
	e.clickSel("[data-master=reinsurance] .switch")
	e.wait(`!!document.querySelector("dialog #turn-off")`)
	// One projection: nothing about other projections is said.
	if e.has("dialog #turn-off-others") {
		t.Error("the dialog names other projections in a model with one")
	}
	e.js(`([...document.querySelectorAll("dialog button")].find(b => b.textContent === "Turn off").click(), true)`, nil)
	e.wait(`!document.querySelector("#reinsurance #add-treaty") && !document.querySelector("[data-master=reinsurance].on")`)
	if got := e.indexState("reinsurance"); got != "Off" {
		t.Errorf("the index says %q, want Off", got)
	}
	raw, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if strings.Contains(string(raw), "reinsurance_preneed.yaml") {
		t.Errorf("the line still names its treaty file:\n%s", raw)
	}
	if _, err := os.Stat(filepath.Join(e.td, "reinsurance_preneed.yaml")); err != nil {
		t.Errorf("the treaty file is gone: %v", err)
	}
	e.noErrors("reinsurance switch")
}
