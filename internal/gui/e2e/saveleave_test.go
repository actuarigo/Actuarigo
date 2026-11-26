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

// A product page always saves (SPEC_E2c): a value that keeps the file from
// loading is written, the field says it in muted text (not a file: no red
// line, UI02_4), and the page is
// left with no second question; the leave dialog's Save leaves once saved.
// The product cannot run then: the products list carries no chip, Home tags
// it and refuses its row's Run, and the projection page's Check leaves it
// out of the run.
func TestSaveAlwaysLeaves(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_term.yaml")
	e.open("/product/term?s=field-discount_rate")
	e.typeIn(`#field-discount_rate input`, "-2")
	e.save()
	if raw, _ := os.ReadFile(p); !strings.Contains(string(raw), "discount_rate: -2") {
		t.Fatalf("Save did not write the value that breaks the file:\n%s", raw)
	}
	// Not a file: no red line (UI02_4); the field says it, muted.
	items, _ := e.readiness()
	if slices.Contains(items, "error") {
		t.Errorf("the page's red line lists %v, want it for a missing file only", items)
	}
	e.wait(`[...document.querySelectorAll("#field-discount_rate .errtext")].some((x) => x.textContent.trim() !== "")`)
	var why struct{ Text, Color string }
	e.js(`(() => { const x = [...document.querySelectorAll("#field-discount_rate .errtext")].find((x) => x.textContent.trim() !== ""); return { Text: x.textContent, Color: getComputedStyle(x).color }; })()`, &why)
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
	e.js(`document.querySelector("[data-line='term']").textContent`, &chips)
	if strings.Contains(chips, "incomplete") {
		t.Errorf("the products list tags term: %q", chips)
	}

	// The leave dialog's Save on a value that breaks the file: saved, left.
	e.open("/product/term?s=field-discount_rate")
	e.typeIn(`#field-discount_rate input`, "-3")
	e.js(`document.querySelector("#crumbs a").click()`, nil)
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog .dfoot", "Save")
	e.wait(`location.hash === "#/liabilities/products" && !document.querySelector("dialog")`)
	if raw, _ := os.ReadFile(p); !strings.Contains(string(raw), "discount_rate: -3") {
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
	if len(rf.Lines) == 0 || strings.Contains(" "+strings.Join(rf.Lines, " ")+" ", " term ") {
		t.Errorf("the run's lines after Check: %v, want term left out", rf.Lines)
	}
	e.noErrors("save and leave")
}

// A line with its own reserve basis: the Policies page says so in
// one muted line, naming only what it sets; the page has no Valuation and
// run.
func TestOwnBasisNote(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/policies")
	e.wait(`!!document.getElementById("own-basis")`)
	var text string
	e.js(`document.getElementById("own-basis").textContent`, &text)
	if text != "This product uses its own reserve basis (reserves/reserves.yaml), set in the projection file." {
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
