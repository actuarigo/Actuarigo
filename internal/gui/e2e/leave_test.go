//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// click clicks the first button in the page (or a dialog) whose text is
// label, within the elements a selector finds.
func (e *env) click(sel, label string) {
	e.t.Helper()
	if !e.act(`(() => { const b = [...document.querySelectorAll(` + "`" + sel + " button`" + `)].find(b => b.textContent === ` + "`" + label + "`" + `); if (!b) return false; b.click(); return true; })()`) {
		e.t.Fatalf("no %q button in %s", label, sel)
	}
}

// pick picks an option of a pick-one control (ui.js segmented) by its
// label, within the elements a selector finds.
func (e *env) pick(sel, label string) {
	e.t.Helper()
	if !e.act(`(() => { const l = [...document.querySelectorAll(` + "`" + sel + " .seg label`" + `)].find(b => b.textContent === ` + "`" + label + "`" + `); if (!l) return false; l.click(); return true; })()`) {
		e.t.Fatalf("no %q option in %s", label, sel)
	}
}

// type sets a text input's value, as typing does.
func (e *env) typeIn(sel, value string) {
	e.t.Helper()
	if !e.act(`(() => { const i = document.querySelector(` + "`" + sel + "`" + `); if (!i) return false; i.value = ` + "`" + value + "`" + `; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change")); return true; })()`) {
		e.t.Fatalf("no input %s", sel)
	}
}

// A treaty added from the product page: Add treaty → a preset → its terms
// → Save and check writes reinsurance_<line>.yaml and names it on the line, as the card
// says; removing the last treaty stops reinsuring (the file is kept).
func TestReinsuranceFromProductPage(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	var text string
	e.js(`document.getElementById("section-Reinsurance").textContent`, &text)
	if !strings.Contains(text, "Not reinsured") {
		t.Fatalf("the Reinsurance section says %q", text)
	}
	// One coinsurance treaty of half of every record.
	e.pickPreset("coins_qs")
	e.typeIn(`dialog.presets input[aria-label='Share ceded']`, "0.5")
	e.js(`(() => { [...document.querySelectorAll("dialog.presets [data-input='allowance'] button")].find(b => b.textContent === "+ Add a range").click(); return true; })()`, nil)
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("not added: %s", msg)
	}
	e.wait(`!!document.getElementById("reins-most")`)
	e.js(`document.getElementById("reinsurance").textContent`, &text)
	if !strings.Contains(text, "reinsurance_term.yaml") {
		t.Errorf("its Reinsurance says %q", text)
	}
	proj, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if !regexp.MustCompile(`name: term\n(\s+[a-z_]+: .*\n)*\s+reinsurance: reinsurance_term\.yaml\n`).Match(proj) {
		t.Errorf("the projection does not name the treaty file:\n%s", proj)
	}
	if b := treatyBlock(e.readFile("reinsurance_term.yaml"), "coinsurance_1"); !strings.Contains(b, "form: coinsurance") || !strings.Contains(b, "0.5") {
		t.Errorf("the treaty:\n%s", b)
	}
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("[data-line='term'] .meta") && document.querySelector("[data-line='term'] .meta").textContent !== ""`)
	// Remove the last treaty: the line names no treaties (the file is kept).
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.openTreaty("coinsurance_1")
	e.pageMenu("Remove treaty")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog", "Remove treaty")
	e.wait(reinsEmpty)
	if _, err := os.Stat(filepath.Join(e.td, "reinsurance_term.yaml")); err != nil {
		t.Errorf("the treaty file is gone: %v", err)
	}
	e.noErrors("reinsurance from the product page")
}

// The product page's footer saves (its Save); the crumb's product name
// goes to Policies, within the page; leaving with changes asks Save /
// Discard / Cancel.
func TestLeavingTheProductPage(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_term.yaml")
	edit := func(v string) {
		e.typeIn(`#field-discount_rate input`, v)
	}
	e.open("/product/term/modeling")
	var inFoot bool
	e.js(`!!document.querySelector("#page-foot #btnSave") && document.getElementById("btnDone").classList.contains("hidden")`, &inFoot)
	if !inFoot {
		t.Fatalf("Save is not in the page's footer, or Done shows")
	}
	edit("0.041")
	var saved bool
	e.js(saveClick, &saved)
	if raw, _ := os.ReadFile(p); !saved || !strings.Contains(string(raw), "discount_rate: 0.041") {
		t.Errorf("Save did not save")
	}

	// A tab with changes: Cancel stays, Discard leaves without saving.
	e.open("/product/term/modeling")
	edit("0.042")
	e.js(`document.querySelector(".menubar .menu.full [data-item='outputs/runs']").click()`, nil)
	e.wait(`!!document.querySelector("dialog") && /Save changes to term\?/.test(document.querySelector("dialog").textContent)`)
	e.click("dialog .dfoot", "Cancel")
	e.wait(`location.hash.split("?")[0].split("/").slice(0, 3).join("/") === "#/product/term" && !document.querySelector("dialog")`)
	e.js(`document.querySelector(".menubar .menu.full [data-item='liabilities/products']").click()`, nil)
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog .dfoot", "Discard")
	e.wait(`location.hash === "#/liabilities/products" && !!document.querySelector(".pcard")`)
	if raw, _ := os.ReadFile(p); strings.Contains(string(raw), "0.042") {
		t.Errorf("Discard saved the change")
	}

	// Leaving with changes: Save saves, then leaves.
	e.open("/product/term/modeling")
	edit("0.043")
	e.js(`document.querySelector(".menubar .menu.full [data-item='liabilities/products']").click()`, nil)
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog .dfoot", "Save")
	e.wait(`location.hash === "#/liabilities/products" && !!document.querySelector(".pcard")`)
	if raw, _ := os.ReadFile(p); !strings.Contains(string(raw), "discount_rate: 0.043") {
		t.Errorf("Save in the leave dialog did not save")
	}
	e.noErrors("leaving the product page")
}
