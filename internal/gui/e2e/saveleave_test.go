//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A product page always saves a file that is merely incomplete (SPEC_E2c;
// a value that breaks its range is refused at the field instead, IV1f): a
// limited death benefit switched on with its schedule's every row removed
// keeps the file from loading and is written, the field says it in muted
// text (not a file: no red line, UI02_4), and the page is left with no
// second question; the leave dialog's Save leaves once saved. The product
// cannot run then: the products list carries no chip, Home tags it and
// refuses its row's Run, and the projection page's Check leaves it out of
// the run.
func TestSaveAlwaysLeaves(t *testing.T) {
	e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions.yaml,", "assumptions: pn_limited.yaml,", 1))
	p := withoutLimited(t, e.td)
	const fld = `[id="field-limited_death_benefit"]`
	e.open("/product/preneed/features")
	e.toSection("features/limited_death_benefit")
	e.clickSel("#feature-limited_death_benefit .switch")
	e.wait(`!!document.querySelector('` + fld + ` [data-add-schedule]')`)
	e.clickSel(fld + " [data-add-schedule]")
	e.wait(`[...document.querySelectorAll('` + fld + ` .rangetable button')].some((x) => x.textContent.trim() === "✕")`)
	e.js(`[...document.querySelectorAll('`+fld+` .rangetable button')].find((x) => x.textContent.trim() === "✕").click()`, nil)
	e.save()
	if raw, _ := os.ReadFile(p); !strings.Contains(string(raw), "limited_death_benefit: {periods: []}") {
		t.Fatalf("Save did not write the value that keeps the file from loading:\n%s", raw)
	}
	// Not a file: no red line (UI02_4); the field says it, muted.
	items, _ := e.readiness()
	if slices.Contains(items, "error") {
		t.Errorf("the page's red line lists %v, want it for a missing file only", items)
	}
	e.wait(`[...document.querySelectorAll('` + fld + ` .errtext')].some((x) => x.textContent.trim() !== "")`)
	var why struct{ Text, Color string }
	e.js(`(() => { const x = [...document.querySelectorAll('`+fld+` .errtext')].find((x) => x.textContent.trim() !== ""); return { Text: x.textContent, Color: getComputedStyle(x).color }; })()`, &why)
	if why.Color != "rgb(110, 110, 115)" {
		t.Errorf("the field's message %q is %s, want muted", why.Text, why.Color)
	}
	e.js(`document.querySelector(".menubar .menu.full [data-item='liabilities/products']").click()`, nil)
	e.wait(`location.hash === "#/liabilities/products" && !!document.querySelector(".pcard")`)
	var asked bool
	e.js(`!!document.querySelector("dialog")`, &asked)
	if asked {
		t.Error("leaving after a save asked again")
	}
	var chips string
	e.js(`document.querySelector("[data-line='preneed']").textContent`, &chips)
	if strings.Contains(chips, "incomplete") {
		t.Errorf("the products list tags preneed: %q", chips)
	}

	// The leave dialog's Save on a file that still does not load: saved, left.
	e.open("/product/preneed?s=field-discount_rate")
	e.typeIn(`#field-discount_rate input`, "0.041")
	e.js(`document.querySelector("#crumbs a").click()`, nil)
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog .dfoot", "Save")
	e.wait(`location.hash === "#/liabilities/products" && !document.querySelector("dialog")`)
	if raw, _ := os.ReadFile(p); !strings.Contains(string(raw), "discount_rate: 0.041") {
		t.Errorf("the leave dialog's Save did not write:\n%s", raw)
	}

	// Home: the product tagged, the row's Run refused.
	e.open("/home")
	e.wait(`!!document.querySelector("[data-cant-run='e2e_run']") && document.querySelector("[data-run='e2e_run']").disabled`)

	// The projection page's Check leaves it out of the run file.
	e.open("/projection")
	e.wait(`!!document.getElementById("proj-check")`)
	e.js(`document.getElementById("proj-check").click()`, nil)
	run := filepath.Join(e.td, "e2e_run.yaml")
	e.wait(`!!document.getElementById("check-ok") || !!document.getElementById("check-errors") || !!document.getElementById("run-none")`)
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	if len(rf.Lines) == 0 || strings.Contains(" "+strings.Join(rf.Lines, " ")+" ", " preneed ") {
		t.Errorf("the run's lines after Check: %v, want preneed left out", rf.Lines)
	}
	e.noErrors("save and leave")
}

// A line with its own ledger: the Policies page says so in one muted
// line, naming only what it sets (its reserve_method is not among them:
// PJ1b); the page has no Valuation and run.
func TestOwnBasisNote(t *testing.T) {
	const own = "assumptions: liability_assumptions.yaml, reserve_method: pv_cash_flows}"
	if !strings.Contains(e2eProjection, own) {
		t.Fatal("the preneed line not found in the projection")
	}
	e := newEnvWith(t, strings.Replace(e2eProjection, own, "assumptions: liability_assumptions.yaml, reserve_method: pv_cash_flows, ledger: ledger_preneed.csv}", 1))
	e.open("/product/preneed/policies")
	e.wait(`!!document.getElementById("own-basis")`)
	var text string
	e.js(`document.getElementById("own-basis").textContent`, &text)
	if text != "This product uses its own ledger (ledger_preneed.csv), set in the projection file." {
		t.Errorf("the note says %q", text)
	}
	var placed bool
	e.js(`!!document.getElementById("own-basis").closest("#policies-page") && document.getElementById("own-basis").classList.contains("muted") && !document.getElementById("section-Valuation-and-run")`, &placed)
	if !placed {
		t.Error("the note is not a muted line of the Policies page, or Valuation and run is still there")
	}
	e.open("/product/term/policies")
	e.wait(`!!document.getElementById("policies-inforce")`)
	var none bool
	e.js(`!document.getElementById("own-basis")`, &none)
	if !none {
		t.Error("term, with no basis of its own, has the note")
	}
	e.noErrors("own basis note")
}
