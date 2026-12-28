//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ACT-383: a blank inside a list of numbers no longer loads as 0. A product
// whose file holds one says so, with the input's name and the place, and is
// put right on its page.
func TestBlankInListOnThePage(t *testing.T) {
	e := newEnv(t)
	const file = "liability_assumptions_term.yaml"
	raw := e.readFile(file)
	i := strings.Index(raw, "  rates_by_policy_year:")
	j := strings.Index(raw, "paid_up_lapse:")
	if i < 0 || j < i {
		t.Fatal("the fixture's lapse rates moved")
	}
	writeTo(t, filepath.Join(e.td, file), raw[:i]+"  rates_by_policy_year: [0.1, ~, 0.05]\n"+raw[j:])
	e.open("/product/term/lapse")
	var page string
	e.js(`document.getElementById("banners").textContent + document.getElementById("main").textContent`, &page)
	if !strings.Contains(page, "number 2 in the list is blank: give a number (0 for none)") {
		t.Fatalf("the page does not say it: %s", e.banners())
	}
	e.open(lapsePage)
	cell := `[data-table-page-of] input[data-row="1"][data-col="0"]`
	e.wait(`!!document.querySelector(` + jsString(cell) + `)`)
	if got := e.appFixValue(cell); got != "" {
		t.Errorf("the blank is shown as %q", got)
	}
	e.typeIn(cell, "0.08")
	e.saveNow("the blank filled")
	if got := e.readFile(file); !strings.Contains(got, "rates_by_policy_year: [0.1, 0.08, 0.05]") {
		t.Errorf("the saved file:\n%s", got)
	}
	e.open("/liabilities/products")
	e.open("/product/term/lapse")
	if b := e.banners(); strings.Contains(b, "is blank") {
		t.Errorf("put right, the page still says %q", b)
	}
}

// Each month's share of a year's sales, one left blank: no sales that
// month, written as 0 (it was written as a blank in the plan's list).
func TestBlankMonthShareSaves(t *testing.T) {
	e := newEnvWith(t, salesProjection+"  - {name: fda_nb, new_sales_of: fda, new_business: plan.yaml, assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows}\n")
	writeTo(t, filepath.Join(e.td, "plan.yaml"), "cells: nb_cells_fda.csv\nissues:\n  - {from: 2026-02, to: 2026-12, policies_per_month: 5000000}\n  - {from: 2027-01, to: 2028-12, policies_per_year: 50000000}\nsize: annual_premium\nseasonality: [0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.05, 0.05, 0.05, 0.05]\n")
	e.open("/product/fda/policies/new_sales")
	month := func(i int) string { return `#ns-season input[data-row="` + itoa(i) + `"]` }
	e.wait(`!!document.querySelector(` + jsString(month(1)) + `)`)
	e.act350Type(month(1), "")
	e.act350Type(month(2), "0.2")
	e.salesSave()
	if got := e.readFile("plan.yaml"); !strings.Contains(got, "seasonality: [0.1, 0, 0.2,") {
		t.Errorf("the plan:\n%s", got)
	}
}
