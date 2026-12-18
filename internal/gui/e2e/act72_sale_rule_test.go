//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ACT-72 item 4: on the starter's p_us_preneed, Sales › Add rule opens the
// new rule's editor at once (Holdings it applies to, Sold), with nothing
// asked and nothing written; Back to Sales lists the rule, still unsaved;
// leaving the page asks as any unsaved edit does, and Discard writes
// nothing. Save then writes the rule.
func TestSaleRuleAddOpensEditor(t *testing.T) {
	e := newPageWalkStarter(t)
	file := filepath.Join(e.td, "config", "assets", "portfolio_assumptions.yaml")
	before, _ := os.ReadFile(file)
	unchanged := func(where string) {
		t.Helper()
		if now, _ := os.ReadFile(file); string(now) != string(before) {
			t.Errorf("%s: the portfolio's assumptions file changed:\n%s", where, now)
		}
	}
	e.open("/portfolio/p_us_preneed/sales")
	e.wait(`!!document.querySelector('[data-list=sale_priority] button.addrow')`)
	e.js(`document.querySelector('[data-list=sale_priority] button.addrow').click(), true`, nil)
	e.wait(`!!document.querySelector("dialog[open]") || !!document.querySelector("[data-sale-rule]")`)
	var page struct {
		Dialog bool     `json:"dialog"`
		Hash   string   `json:"hash"`
		Groups []string `json:"groups"`
		Tier   bool     `json:"tier"`
	}
	e.js(`(() => ({ dialog: !!document.querySelector("dialog[open]"), hash: location.hash,
		groups: [...document.querySelectorAll("[data-sale-rule] .kgroup")].map((g) => g.dataset.group),
		tier: !!document.querySelector('[data-sale-rule] [data-row="value"]') }))()`, &page)
	if page.Dialog || page.Hash != "#/portfolio/p_us_preneed/sales/0" || !page.Tier || strings.Join(page.Groups, "|") != "Holdings it applies to|Sold" {
		t.Fatalf("Add rule did not open the rule's editor: %+v", page)
	}
	unchanged("after Add rule")
	// Back to Sales: the new rule listed, nothing asked, still unsaved.
	e.clickSel("#page-back")
	e.wait(`location.hash === "#/portfolio/p_us_preneed/sales" && !!document.querySelector('[data-list=sale_priority] a.row')`)
	var dialog bool
	e.js(`!!document.querySelector("dialog[open]")`, &dialog)
	if dialog {
		t.Errorf("Back to Sales asked to save")
	}
	unchanged("after Back to Sales")
	// Leaving the page asks; Discard writes nothing.
	e.js(`document.querySelector(".menubar .menu.full [data-item='liabilities/products']").click(), true`, nil)
	e.wait(`!!document.querySelector("dialog[open]") && /Save changes/.test(document.querySelector("dialog[open]").textContent)`)
	e.click("dialog .dfoot", "Discard")
	e.wait(`location.hash === "#/liabilities/products" && !!document.querySelector(".pcard")`)
	unchanged("after Discard")
	// The discarded rule's page, by the browser's Back (Back to Sales's
	// entry, then the rule's) or opened afresh, is Sales: never an empty
	// rule page.
	onSales := `location.hash === "#/portfolio/p_us_preneed/sales" && !document.querySelector("[data-sale-rule]") && !!document.querySelector('[data-list=sale_priority] button.addrow') && document.getElementById("page-title").textContent === "Sales"`
	e.js(`history.back(), true`, nil)
	e.wait(`location.hash === "#/portfolio/p_us_preneed/sales" && !!document.querySelector('[data-list=sale_priority] button.addrow')`)
	e.js(`document.querySelector('[data-list=sale_priority] button.addrow').dataset.drawnBefore = "1", history.back(), true`, nil)
	e.wait(`!document.querySelector("[data-drawn-before]") && ` + onSales)
	e.open("/portfolio/p_us_preneed/sales/0")
	e.wait(onSales)
	unchanged("after Back to the discarded rule")
	// Again, saved: the rule is written.
	e.open("/portfolio/p_us_preneed/sales")
	e.wait(`!!document.querySelector('[data-list=sale_priority] button.addrow')`)
	e.js(`document.querySelector('[data-list=sale_priority] button.addrow').click(), true`, nil)
	e.wait(`!!document.querySelector('[data-sale-rule] [data-row="value"]') && !document.querySelector("dialog[open]")`)
	var saved bool
	e.js(saveClick, &saved)
	if raw, _ := os.ReadFile(file); !saved || !strings.Contains(string(raw), "sale_priority") {
		t.Errorf("Save did not write the rule (saved %v):\n%s", saved, raw)
	}
	e.noErrors("sale rule add")
}
