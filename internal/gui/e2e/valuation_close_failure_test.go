//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// A close with a failed calculation shows as failed (IV1a, D1): on the
// EBS fixture, a standard approach curve's 12-month spot of -1 in the
// close's curves file is refused, and the run fails. The run panel says
// the close did not complete, with its count; its log lists the failures
// first; Home's row and Results' status say Failed with the count, never
// up to date. A blank (the scenario-based curve left out) ends done with
// what it could not calculate, as before.
func TestValuationCloseFailure(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	dir := filepath.Join(e.td, "reporting/ebs")
	model := filepath.Join(dir, "projection.yaml")
	market := filepath.Join(dir, "reporting/market.yaml")
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(st, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model, session.Options("e2e", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.New(period.Model{Projection: model, Files: map[string][]string{"market": {market}}}, "2026-01-31", "none"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(market)
	if err != nil {
		t.Fatal(err)
	}
	const spot = "      12m: 0.034999999999999996\n"
	if !strings.Contains(string(raw), spot) {
		t.Fatalf("the fixture's curves file has no %q", spot)
	}
	if err := os.WriteFile(market, []byte(strings.Replace(string(raw), spot, "      12m: -1\n", 1)), 0o644); err != nil {
		t.Fatal(err)
	}

	// Run: the panel says it did not complete, with the count.
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel [data-state="failed"]')`)
	var panel struct {
		Text string
		Done bool
	}
	e.js(`(() => ({Text: document.querySelector('#runpanel [data-state="failed"]').textContent, Done: !!document.querySelector('#runpanel [data-state="done"]')}))()`, &panel)
	headline := regexp.MustCompile(`^Bermuda EBS didn't finish: The close for 2026-01-31 did not complete: ([1-9][0-9]*) calculations? failed\.$`)
	m := headline.FindStringSubmatch(panel.Text)
	if m == nil || panel.Done {
		t.Fatalf("the failed close's panel: %+v", panel)
	}
	count := m[1]
	// Its log lists the failures first: the line after the run's start
	// is the refusal, in the loader's words.
	e.clickSel("#runpanel-toggle")
	e.wait(`!!document.getElementById("runpanel-log")`)
	var logText string
	e.js(`document.getElementById("runpanel-log").textContent`, &logText)
	after := logText[strings.Index(logText, "Calculating the 2026-01-31 close"):]
	lines := strings.Split(after, "\n")
	// The first failure names the user's file and the loader's own
	// message, never the close's work copy or a generated name.
	if len(lines) < 2 || lines[1] != "Failed: reporting/market.yaml: curves[1] sa: 12m rate = -1 must be greater than -1" {
		t.Fatalf("the failures are not first in the log:\n%s", logText)
	}
	// Results' status and Home's row: failed, with the count.
	e.wait(`/^Valuation date 2026-01-31 · ran 20.* · failed · ` + count + ` calculations? failed$/.test(document.querySelector("#valuation-status")?.textContent || "")`)
	e.open("/home")
	status := `document.querySelector('[data-valuation="ebs"] .hfresh')?.textContent || ""`
	e.wait(`(` + status + `) === "Failed · ` + count + ` calculation` + map[bool]string{true: "", false: "s"}[count == "1"] + ` failed"`)

	// A blank: the curves restored, the scenario-based curve left out.
	// The run ends done with what it could not calculate, as before.
	if err := os.WriteFile(market, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	setupFile := filepath.Join(dir, "reporting/setup.yaml")
	text, err := os.ReadFile(setupFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(setupFile, []byte(strings.Replace(string(text), "  sba_curve: rf\n", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel [data-done-note]')`)
	var end struct {
		Note string
		Red  bool
	}
	e.js(`(() => ({Note: document.querySelector('#runpanel [data-done-note]').textContent, Red: !!document.querySelector("#runpanel .rpbad")}))()`, &end)
	if !strings.HasPrefix(end.Note, ", with ") || !strings.HasSuffix(end.Note, " not calculated") || end.Red {
		t.Fatalf("a blank's end: %+v", end)
	}
	e.open("/home")
	e.wait(`(` + status + `).startsWith("Up to date · ran 20")`)
}
