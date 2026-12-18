//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

func TestHoldingsColumnWaitsForSave(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	e := startServer(t, needChrome(t), model, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) { s.OpenModel(filepath.Join(model, "config", "projection.yaml")) })
	format := filepath.Join(model, "config", "formats", "assets", "bond_holdings.yaml")
	readFormat := func() []byte {
		t.Helper()
		b, err := os.ReadFile(format)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := readFormat()
	e.open("/assets/classes")
	e.wait(`!!document.querySelector('[data-class="us_preneed bonds"] a')`)
	e.clickSel(`[data-class="us_preneed bonds"] a`)
	const sel = `#class-identity select[data-map="purchase_date"]`
	const input = `document.querySelector('` + sel + `')`
	e.wait(`!!` + input)
	var original string
	e.js(input+`.value`, &original)
	const target = "sink_start_date"
	if original == target {
		t.Fatalf("starter Purchase date already reads %s", target)
	}
	assign := func() {
		t.Helper()
		e.js(`(() => { const s = `+input+`; s.value = "`+target+`"; s.dispatchEvent(new Event("change", {bubbles: true})); })()`, nil)
		e.wait(`!!document.querySelector("dialog[open] #move-column")`)
		e.click("dialog[open]", "Read it for both")
		e.wait(`!document.querySelector("dialog[open] #move-column") && ` + input + `?.value === "` + target + `"`)
	}
	assign()
	// Wait for the application to settle and record the state immediately
	// after the assignment (before invoking any save action).
	e.wait(`!!document.querySelector(".toast") || document.querySelector("#src-purchase_date")?.dataset.kind === "column"`)
	unchanged := bytes.Equal(before, readFormat())
	if unchanged {
		e.screenshot("n04_after")
	} else {
		e.screenshot("n04_before")
		t.Error("assigning a column wrote the shared holdings format before Save and check")
	}
	e.reload()
	e.wait(`!!` + input)
	var reopened string
	e.js(input+`.value`, &reopened)
	if reopened != original {
		t.Fatalf("reloading without saving reopened Purchase date as %q, want %q", reopened, original)
	}
	assign()
	e.clickSel("#btnSave")
	e.wait(`!!document.querySelector(".toast")`)
	if bytes.Equal(before, readFormat()) {
		t.Fatal("Save and check did not write the holdings format")
	}
	e.reload()
	e.wait(input + `?.value === "` + target + `"`)
	e.noErrors("the saved holdings column")
}
