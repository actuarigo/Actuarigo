//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// ACT-192: a mix copied by issue age only, from policies whose commonest
// premium mode (single, tied with monthly) and commonest paying years (3)
// belong to different policies. The point saved is one a policy has, single
// paid for one year; it saves, reopens and runs, issuing the policies asked
// for.
func TestNewSalesAgeOnlyMix(t *testing.T) {
	e := newEnvWith(t, `valuation_date: 2026-01-31
horizon_years: 2
time_step: monthly
lines_of_business:
  - {name: wl, product: whole_life, inforce: age_only.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_wl.yaml}
`)
	row := func(id, count, mode, years, prem string) string {
		return id + ",WL20,M,45,2025-03-01,100000,0," + count + "," + mode + "," + years + "," + prem + ",N,,,N,,,,standard,nonsmoker,test\n"
	}
	if err := os.WriteFile(filepath.Join(e.td, "age_only.csv"), []byte("id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort\n"+
		row("S", "3", "single", "1", "30000")+row("M", "3", "monthly", "3", "900")+row("H", "2", "semiannual", "3", "5200")+row("Q", "1", "quarterly", "3", "2700")+row("A", "1", "annual", "5", "6500")), 0o644); err != nil {
		t.Fatal(err)
	}
	const route = "/product/wl/policies/new_sales"
	e.open(route + "?start=1")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.typeCell("#ns-sales", 0, 0, "22")
	e.clickSel("#copy-mix")
	e.wait(`!!document.querySelector("#copy-summary")`)
	for _, f := range []string{"plan_code", "sex"} {
		e.clickSel("dialog input[data-group='" + f + "']:checked")
		e.wait(`!!document.querySelector("#copy-summary") && !document.querySelector("dialog input[data-group='` + f + `']:checked")`)
	}
	e.quietPage()
	e.click("dialog .dfoot", "Use this mix")
	e.wait(`!document.querySelector("dialog")`)
	e.salesSave()

	cells := closeCSV(t, filepath.Join(e.td, "sales_wl_nb_cells.csv"))
	if len(cells) != 2 {
		t.Fatalf("want one point, got %v", cells)
	}
	at := func(col string) string { return cells[1][slices.Index(cells[0], col)] }
	if at("premium_mode") != "single" || at("pay_years") != "1" || at("weight") != "1" {
		t.Errorf("the point: %v", cells)
	}
	e.coldOpen(route)
	e.wait(`!!document.querySelector("#ns-sales") && /1 model point\b/.test(document.querySelector("[data-summary-row='Model points']").textContent)`)
	if _, issues := e.salesRun("wl_nb"); issues < 21.999 || issues > 22.001 {
		t.Errorf("the run issues %v policies, want 22", issues)
	}
	e.noErrors("a mix by issue age only")
}
