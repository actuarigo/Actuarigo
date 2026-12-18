//go:build e2e

package e2e

// The fixes from a walk of the Expenses and Commissions pages.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two expenses with one name write one output column, which the loader
// refuses naming both (overview P7). Saving such a list keeps the file
// (the save's own values are not refused) and says why it will not run:
// the list's page and the item's sub-page each show the loader's message
// as a muted line (the walk's F1: the cost lists drew no line of the
// field's, so the message was lost and only Home said a projection is
// skipped). Renaming one and saving again clears it.
func TestEC3CostItemNameClash(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_fia.yaml")
	const list = "expenses.items"
	e.open("/product/fia/expenses")
	e.wait(`!!document.querySelector("[data-add-item='` + list + `']")`)
	if e.has("[data-list-err]") {
		t.Fatal("a line before any save")
	}
	e.clickSel("[data-add-item='" + list + "']")
	e.wait(`/\/expenses\/4$/.test(location.hash.split("?")[0]) && !!document.querySelector("` + costRow(list, "name") + ` input")`)
	e.typeIn(costRow(list, "name")+" input", "Acquisition per policy")
	e.save()
	const said = "both write the output column expense_acquisition_per_policy"
	e.wait(`(document.querySelector("` + costPage(list) + ` [data-list-err]") || {textContent: ""}).textContent.includes("` + said + `")`)
	fileHas(t, p, "- name: Acquisition per policy")
	var text string
	e.js(`document.querySelector("[data-list-err]").textContent`, &text)
	if !strings.HasPrefix(text, "Expenses: the expense items Acquisition per policy and Acquisition per policy") {
		t.Errorf("the item page's line %q", text)
	}
	e.vpShot("ec3_expense_name_clash_item")
	// The list's page: the same line over its groups.
	e.toSection("expenses")
	e.wait(`(document.querySelector("[data-cost-list='` + list + `'] [data-list-err]") || {textContent: ""}).textContent.includes("` + said + `")`)
	var red bool
	e.js(`!!document.querySelector("#main .banner.bad, #main [data-file-error]")`, &red)
	if red {
		t.Error("the line is red")
	}
	e.vpShot("ec3_expense_name_clash_list")
	// Renamed and saved: no line.
	e.open("/product/fia/expenses/4")
	e.wait(`!!document.querySelector("` + costRow(list, "name") + ` input")`)
	e.typeIn(costRow(list, "name")+" input", "Second issue cost")
	e.save()
	e.wait(`!document.querySelector("[data-list-err]")`)
	fileHas(t, p, "- name: Second issue cost")
}

// The product's Remove is in the footer of the product's own pages, not of
// an item's sub-page, whose ⋯ menu removes the item (the walk's F6: on an
// expense's page the footer's Remove asked "Remove fia?"): an expense, a
// commission and a rider (preneed's, the list editor's); moving back to a
// section shows it again.
func TestEC3NoProductRemoveOnItemPage(t *testing.T) {
	shown := `(() => { const b = document.getElementById("remove-product"); return !!b && !!b.offsetParent; })()`
	check := func(e *env, page, drawn string, menu bool) {
		t.Helper()
		product, _, _ := strings.Cut(page, "/")
		e.open("/product/" + product + "/expenses")
		e.wait(`!!document.querySelector("[data-add-item='expenses.items']") && ` + shown)
		e.open("/product/" + page)
		e.wait(drawn + ` && !!document.getElementById("remove-product") && !` + shown)
		if got := e.has("[data-page-more]"); got != menu {
			t.Errorf("%s: a ⋯ menu %v, want %v", page, got, menu)
		}
		e.toSection("expenses")
		e.wait(`!!document.querySelector("[data-add-item='expenses.items']") && ` + shown)
	}
	e := newEnv(t)
	more := `!!document.querySelector("[data-page-more]")`
	check(e, "fia/expenses/0", more, true)
	check(e, "fia/commissions/0", more, true)
	// Opened on an item's page first, then moving to a section.
	e.open("/product/fia/expenses/1")
	e.wait(more + ` && !` + shown)
	e.toSection("policies")
	e.wait(shown)
	e.noErrors("product remove")

	r := newEnvWith(t, ridersProjection)
	base, err := os.ReadFile(filepath.Join(r.td, "liability_assumptions.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.td, "liability_assumptions_v0b_riders.yaml"), append(base, ridersBlock...), 0o644); err != nil {
		t.Fatal(err)
	}
	check(r, "rid/riders/1", `!!document.querySelector(".krider[data-rider='WP']") && `+more, true)
	r.noErrors("product remove, riders")
}
