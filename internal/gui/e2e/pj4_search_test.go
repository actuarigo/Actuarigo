//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

// Global search lands each projection input on its section of the
// projection page (never on Summary, which holds no input), Advanced on so
// its keys are listed too; and the product's Reserve method on its
// Valuation settings row (PJ4 item 7).
func TestSearchLandsOnProjectionSections(t *testing.T) {
	e := newEnv(t)
	e.open("/")
	e.advanced(true)
	defer e.advanced(false)
	var routes []string
	e.js(`(async () => { const { api } = await import("./api.js"); const x = await api.searchIndex();
		return [...new Set(x.entries.filter((en) => en.route.startsWith("#/projection?")).map((en) => en.route))]; })()`, &routes)
	if len(routes) < 15 {
		t.Fatalf("the index lists %d routes to the projection page: %v", len(routes), routes)
	}
	for _, r := range routes {
		e.open(strings.TrimPrefix(r, "#"))
		e.wait(`!!document.getElementById("projection-page") && !!document.querySelector('#rail nav a[aria-current="page"][data-section]')`)
		var at string
		e.js(`document.querySelector('#rail nav a[aria-current="page"][data-section]').dataset.section`, &at)
		if at == "summary" || at == "" {
			t.Errorf("%s lands on %q, not on a section holding it", r, at)
		}
	}
	e.open("/liabilities/products")
	e.searchFor("reserve method")
	e.js(`(`+rowSel("liabilities", "Reserve method")+`).click()`, nil)
	e.wait(`/^#\/product\/[^/]+\/valuation\?/.test(location.hash) && !!document.getElementById("reserve-method")`)
	if !e.inView("reserve-method") {
		t.Error("the Reserve method row is not in view")
	}
	e.noErrors("search lands on the projection's sections")
}
