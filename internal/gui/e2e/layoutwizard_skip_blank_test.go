//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWizardGuessSkipsOnlyHeadingRecord(t *testing.T) {
	e := newEnv(t)
	const file = "heading-and-blank.csv"
	data := "Extract as of 2026-09-30\r\n\r\nP001,M,65,10000\r\nP002,F,70,20000\r\nP003,M,60,30000\r\n"
	if err := os.WriteFile(filepath.Join(e.td, file), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/assets/formats")
	e.wait(`!!document.getElementById("new-asset-format")`)
	e.js(`document.getElementById("new-asset-format").click()`, nil)
	e.dialogNext("What does the file hold?")
	e.wait(`!!document.querySelector("#step-1 button.primary")`)
	e.js(`document.querySelector("#step-1 button.primary").click()`, nil)
	e.pickSample(nil, file)
	e.wait(`document.getElementById("w-skip")?.value === "1" &&
		document.getElementById("w-header")?.value === "no" &&
		document.querySelector("#step-1").textContent.includes("3 data rows") &&
		[...document.querySelectorAll(".wsample tr:not(.skipped)")].some(row => row.cells[0]?.textContent === "P001")`)
	e.noErrors("the guessed format")
}
