//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// EM_1: an engine message reads in the page's labels and leads to the
// input. A UL product whose new business credited rate reads {tenor: 5y},
// in a projection with no interest rate scenarios: the product list's
// tooltip says so in plain words, once, with a link to the projection's
// Scenarios card (and no engine key, no deprecated-key hint).
func TestEngineMessageInPlainWords(t *testing.T) {
	e := newEnvWith(t, "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: ul_tenor, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: ul_tenor.yaml}\n")
	src, err := os.ReadFile(filepath.Join(e.td, "liability_assumptions_ul.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	for old, repl := range map[string]string{
		"  interest_scenarios: interest_scenarios.yaml\n": "",
		"  scenario: 1\n":               "",
		"    issue:   {rate: 0.0400}\n": "    issue:   {tenor: 5y}\n",
		"    renewal: {tenor: 5y, scalar: 1.0, spread: -0.0125}\n": "    renewal: {rate: 0.0350}\n",
	} {
		if !strings.Contains(s, old) {
			t.Fatalf("the UL fixture has no %q", old)
		}
		s = strings.Replace(s, old, repl, 1)
	}
	os.WriteFile(filepath.Join(e.td, "ul_tenor.yaml"), []byte(s), 0o644)

	e.open("/projection")
	e.wait(`!!document.querySelector("[data-why='ul_tenor']")`)
	var got struct{ Title, Href, Text string }
	e.js(`(() => { const a = document.querySelector("[data-why='ul_tenor']");
		const box = document.querySelector("input[aria-label='Include ul_tenor']") || a.closest("tr");
		return { Title: box.title, Href: a.getAttribute("href"), Text: a.textContent }; })()`, &got)
	const want = "New business credited rate reads a scenario rate: choose interest rate scenarios on the projection's Scenarios card"
	if got.Title != want {
		t.Errorf("the product's tooltip %q, want %q", got.Title, want)
	}
	if got.Href != "#/projection?s=scenarios-card" || got.Text != "Interest rate scenarios ›" {
		t.Errorf("the link to the input: %+v", got)
	}
	for _, raw := range []string{"universal_life", "crediting.issue", "projection.scenarios", "deprecated"} {
		if strings.Contains(got.Title, raw) {
			t.Errorf("the tooltip names %q: %q", raw, got.Title)
		}
	}
	// The link brings the Scenarios card into view on the same page.
	e.clickSel("[data-why='ul_tenor']")
	e.wait(`(() => { const r = document.getElementById("scenarios-card").getBoundingClientRect(); return r.top < innerHeight && r.bottom > 0; })()`)
	e.noErrors("engine message in plain words")
}

// EM_1: a scenario description that does not read is said once, on the
// set's row of the Scenarios card, not again in the card's box; the
// message reads the set's label and the file's name, its path on hover.
func TestScenarioFileErrorOnce(t *testing.T) {
	e := newEnvWith(t, "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nscenarios:\n  interest: scenario_rates.yaml\nlines_of_business:\n"+
		"  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml}\n")
	os.WriteFile(filepath.Join(e.td, "scenario_rates.yaml"), []byte("name: broken\nfile: [unclosed\nscenario: 1\n"), 0o644)
	e.open("/projection")
	e.wait(`!!document.querySelector("[data-field-note='scenarios.interest']")`)
	var got struct {
		Note, Title string
		Box         bool
		Count       int
	}
	e.js(`(() => { const n = document.querySelector("[data-field-note='scenarios.interest']");
		const card = document.getElementById("scenarios-card");
		return { Note: n.textContent, Title: n.title, Box: !!document.getElementById("scenarios-error"),
			Count: card.textContent.split("must be specified").length - 1 }; })()`, &got)
	if !strings.HasPrefix(got.Note, "Interest rate scenarios: scenario_rates.yaml: line ") || got.Box || got.Count != 1 {
		t.Errorf("the scenario file's message: %+v", got)
	}
	if !strings.Contains(got.Title, filepath.Join(e.td, "scenario_rates.yaml")) || strings.Contains(got.Note, "/") {
		t.Errorf("the path: in the title only: %+v", got)
	}
	e.noErrors("scenario file error once")
}
