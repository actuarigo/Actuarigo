//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

)

// ownTableFixture names the fixture's curves file at its first close and
// gives the risk-free curve (rf) as a table in the close's own folder,
// ebs/curves/2026-01-31/risk_free.csv beside the valuation's file: its
// table page saves it in place.
func ownTableFixture(td string) {
	r := filepath.Join(td, "reporting", "ebs", "reporting")
	raw, _ := os.ReadFile(filepath.Join(r, "setup.yaml"))
	os.WriteFile(filepath.Join(r, "setup.yaml"), []byte(strings.Replace(string(raw), "    ecr: {entities: {reinsurer_a: 5000}}\n", "    ecr: {entities: {reinsurer_a: 5000}}\n    market: market.yaml\n", 1)), 0o644)
	raw, _ = os.ReadFile(filepath.Join(r, "market.yaml"))
	os.WriteFile(filepath.Join(r, "market.yaml"), []byte(strings.Replace(string(raw), "  - {name: rf, source: synthetic fixture, values: {3m: 0.025, 1y: 0.03, 5y: 0.035, 10y: 0.04, 30y: 0.045}}\n", "  - {name: rf, file: ebs/curves/2026-01-31/risk_free.csv}\n", 1)), 0o644)
	os.MkdirAll(filepath.Join(r, "ebs", "curves", "2026-01-31"), 0o755)
	os.WriteFile(filepath.Join(r, "ebs", "curves", "2026-01-31", "risk_free.csv"), []byte("tenor,rate\n3m,0.025\n1y,0.03\n5y,0.035\n10y,0.04\n30y,0.045\n"), 0o644)
}

// openOwnTable opens the risk-free curve's table page.
func openOwnTable(e *env) {
	e.open("/valuation/ebs/scenarios")
	e.wait(`!!document.querySelector('[data-row="setting:sba_curve"] a[data-table-page]')`)
	e.clickSel(`[data-row="setting:sba_curve"] a[data-table-page]`)
	e.wait(`location.hash === "#/valuation/ebs/scenarios/table:sba_curve" && document.querySelectorAll("[data-table-page-of] [data-index-cell]").length === 5`)
}

// A curve's table edited in place to a rate typed as a percent: Save is
// refused in the row's words (the server's check, as for a picked table),
// the table file is byte for byte as it was, and the edit stays on the
// page, unsaved.
func TestValuationTableEditPercentRefused(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", ebsRunFile, ownTableFixture)
	csv := filepath.Join(e.td, "reporting", "ebs", "reporting", "ebs", "curves", "2026-01-31", "risk_free.csv")
	before, _ := os.ReadFile(csv)
	openOwnTable(e)
	cell := "[data-table-page-of] input[data-row='1'][data-col='0']"
	e.typeIn(cell, "3")
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	e.save()
	e.wait(`/Risk-free curve: a rate of 3 in this table looks like a percent/.test((document.getElementById("valuation-refused") || {}).textContent || "")`)
	if raw, _ := os.ReadFile(csv); !bytes.Equal(raw, before) {
		t.Fatalf("the table was written:\n%s", raw)
	}
	var page struct {
		Value   string
		Unsaved bool
		Note    string
	}
	e.js(`({Value: document.querySelector(`+jsString(cell)+`).value, Unsaved: !document.getElementById("unsaved").classList.contains("hidden"), Note: document.getElementById("valuation-refused").textContent})`, &page)
	if page.Value != "3" || !page.Unsaved || !strings.HasSuffix(page.Note, "(risk_free.csv).") {
		t.Fatalf("the page after the refusal: %+v", page)
	}
	// Put right, it saves in place.
	e.typeIn(cell, "0.031")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if raw, _ := os.ReadFile(csv); !strings.Contains(string(raw), "1y,0.031") {
		t.Fatalf("the table after the fix:\n%s", raw)
	}
	e.noErrors("a curve's table refused, then saved")
}
