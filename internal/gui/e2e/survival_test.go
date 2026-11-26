//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The survival benefits' payment table (SPEC_V12): empty reads None; + Add
// a payment adds a row; a share typed as a decimal shows its percent; the
// Every N years… helper fills a regular pattern, totalled under the rows;
// ✕ removes a row; a year typed out of order is put in its place.
func TestSurvivalBenefitsTable(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.wait(`!!document.getElementById("main")`)
	e.mount(`return ui.field({ key: "endowment.survival_benefits", name: "Survival benefits", kind: "v_survival_benefits" }, [], (v) => { window.out = v; }, {});`)
	const h = "#harness"
	var none bool
	e.js(`!!document.querySelector("#harness [data-sb-none]")`, &none)
	if !none {
		t.Error("an empty schedule does not read None")
	}
	e.click(h, "+ Add a payment")
	e.typeIn(`#harness [data-sb-row="0"] input.rate`, "0.2")
	if got := e.out(); got != `[{"policy_year":5,"pct_of_face":0.2}]` {
		t.Errorf("a payment added and its share typed: %s", got)
	}
	var echo string
	e.js(`document.querySelector('#harness [data-sb-row="0"] .pct-echo').textContent`, &echo)
	if echo != "= 20%" {
		t.Errorf("the share's echo: %q", echo)
	}
	e.click(h, "+ Add a payment")
	if got := e.out(); got != `[{"policy_year":5,"pct_of_face":0.2},{"policy_year":10,"pct_of_face":0.2}]` {
		t.Errorf("a second payment, 5 years on at the same share: %s", got)
	}

	// Every 4 years, 0.1 each, until year 12.
	e.click(h, "Every N years…")
	e.typeIn(`#harness [data-sb-every-n]`, "4")
	e.typeIn(`#harness [data-sb-pattern] input.rate`, "0.1")
	e.typeIn(`#harness [data-sb-every-until]`, "12")
	e.click(h, "Fill")
	if got := e.out(); got != `[{"policy_year":4,"pct_of_face":0.1},{"policy_year":8,"pct_of_face":0.1},{"policy_year":12,"pct_of_face":0.1}]` {
		t.Errorf("the pattern: %s", got)
	}
	var sum string
	e.js(`document.querySelector("#harness [data-sb-sum]").textContent`, &sum)
	if sum != "0.3" {
		t.Errorf("Total before maturity: %q", sum)
	}
	e.screenshot("survival_table")
	e.js(`(document.querySelector('#harness [data-sb-row="1"] .sb-x button').click(), true)`, nil)
	if got := e.out(); got != `[{"policy_year":4,"pct_of_face":0.1},{"policy_year":12,"pct_of_face":0.1}]` {
		t.Errorf("✕ on the second row: %s", got)
	}
	e.typeIn(`#harness [data-sb-row="1"] input.year`, "2")
	if got := e.out(); got != `[{"policy_year":2,"pct_of_face":0.1},{"policy_year":4,"pct_of_face":0.1}]` {
		t.Errorf("a year typed out of order is sorted: %s", got)
	}
	e.noErrors("survival benefits table")
}

// The endowment's Benefits block on the product page, the fixture's
// survival benefits varying by plan: a table per rule, everyone else's
// empty schedule reading None; the block's read-back through the loader;
// with the death benefit falling by the share paid, a total above 1 shows
// the engine's rule on the total row (and the loader's under the
// read-back), gone again when the death benefit stays the full face; and
// saved, the rules are kept, everyone else's empty list included.
func TestEndowmentBenefitsBlock(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(e.td, "liability_assumptions_endowment.yaml")
	e.open("/product/endowment?s=field-endowment.survival_benefits")
	const fld = `[id="field-endowment.survival_benefits"]`
	e.wait(`document.querySelectorAll('` + fld + ` [data-survival]').length === 2`)
	var where struct {
		Group, Heading string
		None           int
	}
	e.js(`(() => { const f = document.querySelector('`+fld+`');
		return { Group: f.closest(".kpage").id, Heading: (f.closest(".kgroup").querySelector(".gh") || {}).textContent || "",
			None: f.querySelectorAll("[data-sb-none]").length }; })()`, &where)
	if where.Group != "section-Product-features" || where.None != 1 {
		t.Errorf("the survival benefits: %+v", where)
	}
	// At maturity is a share of face, in a source field.
	var src bool
	e.js(`!!document.querySelector('[id="field-endowment.maturity_pct_of_face"] .num[data-source]')`, &src)
	if !src {
		t.Error("At maturity: not a source field")
	}
	rb := e.readBackFor("endowment.maturity_pct_of_face")
	const want = "Plans MB20 and MB20L pay 20% of face at the end of years 5, 10 and 15. Every other plan pays nothing before maturity. " +
		"At maturity, plans MB20 and MB20L: 40% of face; every other plan: the full face. Deaths pay the full face, including after a survival benefit."
	if rb != want {
		t.Errorf("the read-back:\n got %q\nwant %q", rb, want)
	}
	e.js(`(document.querySelector('`+fld+`').scrollIntoView(), true)`, nil)
	e.screenshot("endowment_benefits")
	e.js(`(document.querySelector('[data-readback-for="endowment.maturity_pct_of_face"]').scrollIntoView({ block: "center" }), true)`, nil)
	e.screenshot("endowment_benefits_readback")
	var labels []string
	e.js(`["endowment.face_after_survival_benefit", "endowment.death_benefit"].map(k => [...document.querySelectorAll('[id="field-' + k + '"] .seg label')].map(l => l.textContent).join("/"))`, &labels)
	if strings.Join(labels, "|") != "Stays the full face/Falls by the share paid|The face/Nothing (pure endowment)" {
		t.Errorf("the pick-ones: %q", labels)
	}

	// Falls by the share paid: the plans' 0.6 is within 1; a fourth
	// payment of 0.6 is not.
	e.pick(`[id="field-endowment.face_after_survival_benefit"]`, "Falls by the share paid")
	shown := func() bool {
		var on bool
		e.js(`!!document.querySelector('`+fld+` [data-sb-error]:not(.hidden)')`, &on)
		return on
	}
	if shown() {
		t.Error("0.6 in all, reduced: the total row shows an error")
	}
	e.wait(`document.querySelector('[data-readback-for="endowment.maturity_pct_of_face"]').textContent.includes("less the share of face already paid")`)
	e.click(fld+` [data-survival]`, "+ Add a payment")
	e.typeIn(fld+` [data-sb-row="3"] input.rate`, "0.6")
	if !shown() {
		t.Error("1.2 in all, reduced: no error on the total row")
	}
	var total string
	e.js(`document.querySelector('`+fld+` [data-sb-error]').textContent`, &total)
	if !strings.Contains(total, "add up to 120% of the face") {
		t.Errorf("the total row's error: %q", total)
	}
	// The loader's error names the survival benefits, so the block's
	// read-back draws it under that field (SPEC_V7's rule), else under the words.
	e.wait(`[...document.querySelectorAll('[data-readback-for="endowment.maturity_pct_of_face"] .errtext, ` + fld + ` [data-block-err]')].some((x) => x.textContent.includes("at most 1"))`)
	e.screenshot("endowment_benefits_reduced")
	e.pick(`[id="field-endowment.face_after_survival_benefit"]`, "Stays the full face")
	e.wait(`!document.querySelector('` + fld + ` [data-sb-error]:not(.hidden)')`)

	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		var text string
		e.js(`document.getElementById("banners").textContent`, &text)
		t.Fatalf("not saved: %s", text)
	}
	raw, _ := os.ReadFile(path)
	for _, w := range []string{"{pct_of_face: 0.6, policy_year: 20}", "- {value: []}", "face_after_survival_benefit: unchanged"} {
		if !strings.Contains(strings.ReplaceAll(string(raw), "pct_of_face: 0.60", "pct_of_face: 0.6"), w) {
			t.Errorf("the saved file has no %q:\n%s", w, raw)
		}
	}
	if _, err := assumptions.LoadBasis(path); err != nil {
		t.Errorf("the saved file does not load: %v", err)
	}
	e.noErrors("endowment benefits")
}
