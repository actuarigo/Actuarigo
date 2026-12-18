//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

func TestAppFixB08(t *testing.T) {
	t.Run("Annuity modeling", func(t *testing.T) {
		appFixBadNumber(t, "/product/bm_spia/modeling", "#field-discount_rate", "0.05", "0.06", "b08")
	})
	t.Run("Bonds investment expenses", func(t *testing.T) {
		appFixBadNumber(t, "/asset/us_preneed%20bonds/expenses", "#field-investment_expense", "", "0.001", "b08_bonds")
	})
}

func appFixBadNumber(t *testing.T, route, field, before, corrected, shot string) {
	t.Helper()
	e := appFixStarter(t)
	e.open(route)
	input := field + " input[type=text]"
	e.wait(`!!document.querySelector(` + jsString(input) + `) && ` + quiet)
	if before != "" && e.appFixValue(input) != before {
		t.Fatalf("original value = %q, want %q", e.appFixValue(input), before)
	}
	e.typeIn(input, "abc")
	hint := `document.querySelector("` + field + `")?.textContent.includes("Must be a number")`
	e.wait(hint)
	var saved, notes bool
	e.js(saveClick, &saved)
	e.js(hint, &notes)
	var banner string
	e.js(`[...document.querySelectorAll("#banners, .toast")].map(e => e.textContent).join(" ")`, &banner)
	if got := e.appFixValue(input); got != "abc" || !notes || strings.Contains(banner, "Saved") {
		e.screenshot(shot + "_before")
		t.Fatalf("after invalid Save: value=%q note=%t clean=%t message=%q", got, notes, saved, banner)
	}
	e.screenshot(shot + "_after")
	e.typeIn(input, corrected)
	e.appFixSave()
	e.reload()
	e.wait(`document.querySelector(` + jsString(input) + `)?.value === ` + jsString(corrected))
}
