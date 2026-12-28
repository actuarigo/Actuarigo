//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// Until ACT-115 adds the controls, editing visible statutory elections
// must leave the file's asset adequacy settings and dated inputs intact.
func TestUSStatHiddenAdequacySurvivesSave(t *testing.T) {
	e := newReportingFixtureEnv(t, "us_stat_two_entities")
	file := filepath.Join(e.td, "reporting", "us_stat_two_entities", "a", "valuation.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "us_stat:\n", "us_stat:\n  asset_adequacy: {a: {enabled: true, sets: [ny7]}}\n", 1)
	text = strings.Replace(text, "  2026-01-31:\n", "  2026-01-31:\n    asset_adequacy: {a: {ledger: ledger.csv}}\n", 1)
	writeTo(t, file, text)
	const vm20 = `[data-row="setting:elections=vm20_early@a"] input[type=checkbox]`
	e.open("/valuation/a_stat/covered")
	e.wait(`!!document.querySelector('` + vm20 + `')`)
	var shown bool
	e.js(`!!document.querySelector('[data-row*="asset_adequacy"]')`, &shown)
	if shown {
		t.Fatal("asset adequacy has a visible row")
	}
	e.clickSel(vm20)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.open("/valuation/a_stat/covered")
	e.wait(`document.querySelector('` + vm20 + `').checked === true`)
	setup, err := reporting.LoadSetup(file, "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	election := setup.USStat.AssetAdequacy["a"]
	if !election.Enabled || len(election.Sets) != 1 || election.Sets[0] != "ny7" {
		t.Fatalf("saved election = %+v", election)
	}
	if got := setup.AdequacyFiles["2026-01-31"]["a"]["ledger"]; got != filepath.Join(filepath.Dir(file), "ledger.csv") {
		t.Fatalf("saved ledger path = %q", got)
	}
	e.noErrors("Saving a visible statutory election")
}
