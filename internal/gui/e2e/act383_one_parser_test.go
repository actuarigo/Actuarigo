//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ACT-383: the boxes that read typed text themselves took 0x10 as 16. Each
// refuses it, and a refused Save says why at the top of the page, also
// where the box says it beside itself.
func TestTypedNumbersAreReadInOnePlace(t *testing.T) {
	const loan = `[id="field-prepayment.cpr"] input.rto`
	strategy := func(t *testing.T) *env { e, _ := strategyModel(t, "later", laterStrategy); return e }
	for _, c := range []struct {
		name  string
		env   func(t *testing.T) *env
		page  string // "": the asset classes' file
		box   string
		n     int
		text  string
		words []string // on the page once Save is refused
	}{
		{"months a rate is declared for", newEnv, "/product/iswl/crediting", aria("Rate declared every (months)"), 0, "0x10", []string{"“0x10” in Rate declared every (months)"}},
		{"the end of a range of loan years", newCoverageEnv, "", loan, 0, "0x10", []string{"“0x10” in "}},
		{"a through month", newEnv, "/product/preneed/features/limited_death_benefit", "#main input.rto", 0, "0x10", []string{"“0x10” in Through month"}},
		{"a strategy's from year", strategy, "/strategy/later", aria("From year of change 1"), 0, "0x10", []string{"From year 2 or later"}},
		{"a rule of the COI scalar", newEnv, "/product/ul/charges", "[id='field-universal_life.coi.scalar'] " + `input[aria-label="COI scalar"]`, 1, "5%", []string{"“5%” in COI scalar"}},
		{"a rule of the mortality scale", newEnv, "/product/ul/mortality", "[id='field-mortality.scalar'] " + `input[aria-label="Scale"]`, 1, "5%", []string{"“5%” in Scale"}},
		{"an ISWL's current rate", newEnv, "/product/iswl/crediting", aria("Current (stub) rate"), 0, "5%", []string{"“5%” in Current (stub) rate"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := c.env(t)
			page := c.page
			if page == "" {
				page = "/doc/asset_class/" + enc(filepath.Join(e.td, "assets_scheduled", "class_assumptions.yaml"))
			}
			e.open(page)
			e.wait(`document.querySelectorAll(` + jsString(c.box) + `).length > ` + itoa(c.n))
			files := moreFiles(e.td)
			e.act383Put(c.box, c.n, c.text)
			var saved bool
			e.js(saveClick, &saved)
			var said string
			e.js(`document.getElementById("banners").textContent + " " + document.getElementById("main").textContent`, &said)
			for _, w := range c.words {
				if saved || !strings.Contains(said, w) {
					t.Errorf("saved %v, and the page does not say %q (%s)", saved, w, e.banners())
				}
			}
			if d := act350Texts(files, moreFiles(e.td)); d != "" {
				t.Errorf("the files changed:\n%s", d)
			}
		})
	}
}
