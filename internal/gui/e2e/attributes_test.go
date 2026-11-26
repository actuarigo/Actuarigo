//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A product whose assumptions vary by in-force attributes opens: the rules
// on an attribute as conditions, a number read from the in-force file
// (from_inforce) in its own view, one whose rules read it read-only; a save
// with no edit leaves the file as it was.
func TestAttributeAssumptionsOpen(t *testing.T) {
	e := newEnvWith(t, e2eProjection+"  - {name: attributes, product: term, inforce: inforce_attributes.csv, inforce_layout: inforce_attributes_layout.yaml, assumptions: liability_assumptions_attributes_values.yaml}\n")
	p := filepath.Join(e.td, "liability_assumptions_attributes_values.yaml")
	before, _ := os.ReadFile(p)
	// The mortality scale reads mort_adj (Mortality); a lapse rule reads
	// lapse_adj (Lapse).
	var text, lapse string
	e.open("/product/attributes/mortality")
	e.js(`new Promise(r => setTimeout(() => r(document.getElementById("main").textContent), 1500))`, &text)
	e.toSection("lapse")
	e.js(`new Promise(r => setTimeout(() => r(document.getElementById("main").textContent), 500))`, &lapse)
	text += lapse
	// The lapse scalar's rules by channel, one reading lapse_adj, open in
	// place (TB2a, D13): "Channel · 2 rules", not the read-only rules.
	for _, want := range []string{"Channel · 2 rules", "2 of 8 rows have no scale in mort_adj"} {
		if !strings.Contains(text, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	e.noErrors("the attributes product")
	e.js(`(() => { const c = [...document.querySelectorAll(".summary")].find(x => /in-force file/.test(x.textContent)); if (c) c.scrollIntoView({block: "center"}); return true; })()`, nil)
	e.screenshot("attributes")
	var saved bool
	e.js(saveClick, &saved)
	after, _ := os.ReadFile(p)
	if !bytes.Equal(before, after) {
		t.Errorf("open and save changed the file:\n%s", after)
	}
}
