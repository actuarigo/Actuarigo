//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDelayedStatementsText(t *testing.T) {
	e := newEnv(t)
	e.projectionSection("", "statements")
	e.advanced(true)
	defer e.advanced(false)
	e.wait(`!!document.querySelector("#financials-text")`)
	e.holdAction("/api/file", "", false, "")
	e.clickSel("#financials-text")
	e.wait(`!!document.querySelector('dialog textarea')`)
	e.js(`document.querySelector("dialog textarea").value += "\n# edited as text\n"`, nil)
	e.click("dialog .dfoot", "Save text")
	e.wait(`!!probe.release`)
	e.wait(`!!document.querySelector("#field-statement_units select").closest("[inert]")`)
	e.js(`probe.release()`, nil)
	e.wait(`!!document.querySelector("#field-statement_units select") && !document.querySelector("#field-statement_units select").closest("[inert]")`)
	e.js(`(() => {
		const units = document.querySelector("#field-statement_units select");
		units.value = "millions";
		units.dispatchEvent(new Event("change"));
	})()`, nil)
	e.wait(`!document.querySelector("#unsaved").classList.contains("hidden")`)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("Save did not complete")
	}
	fin, err := os.ReadFile(filepath.Join(e.td, "financials.yaml"))
	if err != nil || !strings.Contains(string(fin), "# edited as text") || !strings.Contains(string(fin), "statement_units: millions") {
		t.Fatalf("%v: %s", err, fin)
	}
	e.open("/home")
	e.projectionSection("", "statements")
	e.wait(`document.querySelector("#field-statement_units select")?.value === "millions"`)
	e.noErrors("delayed statement text")
}
