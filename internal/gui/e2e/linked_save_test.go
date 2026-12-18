//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A product whose assumptions file is a symbolic link to the file another
// product reads (group 171): Save writes the edit into that shared file,
// keeps the link, and its message names the other product (owner,
// 2026-12-02: never silently split off a copy).
func TestSaveThroughLinkNamesOtherProducts(t *testing.T) {
	e := newEnvWith(t, `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml}
  - {name: linked, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: linked_assumptions.yaml}
`)
	shared := filepath.Join(e.td, "liability_assumptions.yaml")
	link := filepath.Join(e.td, "linked_assumptions.yaml")
	if err := os.Symlink("liability_assumptions.yaml", link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	before, _ := os.ReadFile(shared)
	e.open("/product/linked/features")
	e.wait(`!!document.querySelector("[id='field-maturity_age'] input[type=text]")`)
	e.typeIn("[id='field-maturity_age'] input[type=text]", "97")
	e.save()
	var toast string
	e.js(`[...document.querySelectorAll(".toast")].map((x) => x.textContent).join(" ")`, &toast)
	if !strings.Contains(toast, "Saved") || !strings.Contains(toast, "Also used by preneed") {
		t.Errorf("the save's message %q does not name preneed, which reads the same file", toast)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("linked_assumptions.yaml is no longer a link: %v", err)
	}
	after, _ := os.ReadFile(shared)
	if string(after) == string(before) || !strings.Contains(string(after), "97") {
		t.Errorf("the shared file did not take the edit:\n%s", after)
	}
	e.noErrors("save through a link")
}
