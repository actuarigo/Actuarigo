//go:build e2e

package e2e

import (
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// keys types text into the element sel finds, key by key, as a person does.
func (e *env) keys(sel, text string) {
	e.t.Helper()
	if err := chromedp.Run(e.ctx, chromedp.Click(sel, chromedp.ByQuery), chromedp.SendKeys(sel, text, chromedp.ByQuery)); err != nil {
		e.t.Fatalf("typing %q into %s: %v", text, sel, err)
	}
}

// A source field's menu opens at its field (under it, or above it when
// there is no room below), whatever box holds the field; it once fell to
// the page's top left. An in-force field no column feeds is on Default
// (UI03): its blank meaning, untinted, and its menu maps it.
func TestSourceMenuAtItsField(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/premiums")
	const py = "[data-pay-years]"
	e.wait(`!!document.querySelector("` + py + ` .src")`)
	e.clickSel(py + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='default']")`)
	e.clickSel(".kmenu button[data-value='default']")
	e.wait(`(() => { const n = document.querySelector("` + py + ` .num"); return n && n.dataset.source === "default" && n.dataset.mapped === ""; })()`)
	var st struct {
		Text, Bg string
	}
	e.js(`(() => { const n = document.querySelector("`+py+` .num"); return { Text: n.querySelector("input").placeholder, Bg: getComputedStyle(n).backgroundColor }; })()`, &st)
	if st.Text == "" || strings.HasPrefix(st.Text, "pick a column") || st.Bg != "rgb(255, 255, 255)" {
		t.Errorf("the unmapped field: %+v", st)
	}
	e.clickSel(py + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='inforce:pay_years']")`)
	var at struct{ Near bool }
	e.js(`(() => { const f = document.querySelector("`+py+` .num").getBoundingClientRect(), m = document.querySelector(".kmenu").getBoundingClientRect();
		const v = m.top >= f.bottom - 1 || m.bottom <= f.top + 1; return { Near: v && Math.abs(m.left - f.left) < 2 }; })()`, &at)
	if !at.Near {
		t.Error("the menu does not open at its field")
	}
	e.clickSel(".kmenu button[data-value='inforce:pay_years']")
	e.wait(`document.querySelector("` + py + ` .num").dataset.mapped === "pay_years"`)
	e.noErrors("source menu")
}

// An input page has no From the in-force file group and no Map another
// field (Policies › In-force file keeps it): its in-force fields are rows
// in its own groups (UI04).
func TestNoMapAnotherOnInputPages(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/premiums")
	e.wait(`!!document.querySelector("[data-other-inforce]") && !!document.querySelector('#main [data-inforce="target_premium"]')`)
	if e.has("#main #map-another") || e.has("#main [data-other]") {
		t.Error("Map another field or a Change… row on the Premiums page")
	}
}
