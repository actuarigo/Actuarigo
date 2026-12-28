//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDelayedSensitivityCopy(t *testing.T) {
	e, model := sn2aEnv(t)
	base := filepath.Join(model, "liability_assumptions.yaml")
	before, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	route := sensRoute("lapse_fda", "fda", "mortality/table")
	e.open(route)
	e.wait(`!!document.querySelector("[data-sens-copy]")`)
	e.holdAction("/api/table/write", "", false, "[data-sens-copy]")
	e.js(`window.copyButton = document.querySelector("[data-sens-copy]");`, nil)
	e.clickSel("[data-table-pick]")
	e.browserShow("library", "USA_Mortality/2017_cso_loaded_anb.csv")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-use]:not(:disabled)")`)
	e.clickSel(".kbrowser [data-browser-use]")
	const picked = `document.querySelector("[data-table-name]")?.textContent==="2017_cso_loaded_anb.csv"`
	e.wait(picked)
	e.js(`probe.release()`, nil)
	e.wait(`!copyButton.disabled`)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("Save did not complete")
	}
	if got := sensKeys(t, filepath.Join(model, "sens", "fda_lapse_fda.yaml")); !strings.Contains(got, "2017_cso_loaded_anb.csv") {
		t.Fatal(got)
	}
	e.open("/sensitivities/all")
	e.open(route)
	e.wait(picked)
	if after, err := os.ReadFile(base); err != nil || string(after) != string(before) {
		t.Fatal("base file changed", err)
	}
	e.noErrors("delayed copy")
}
