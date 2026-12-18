//go:build e2e

package e2e

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func TestNewSalesCopiedMixedModes(t *testing.T) {
	e := newEnvWith(t, `valuation_date: 2026-01-31
horizon_years: 2
time_step: monthly
lines_of_business:
  - {name: wl, product: whole_life, inforce: mixed_modes.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_wl.yaml}
`)
	if err := os.WriteFile(filepath.Join(e.td, "mixed_modes.csv"), []byte(`id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort
A,WL20,M,45,2025-03-01,100000,0,11,annual,20,1200,N,,,N,,,,standard,nonsmoker,test
M,WL20,M,46,2025-04-01,100000,0,10,monthly,20,100,N,,,N,,,,standard,nonsmoker,test
`), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/wl/policies/new_sales?start=1")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.setSeg("Amounts are in", "Premium")
	e.typeCell("#ns-sales", 0, 0, "25200")
	e.clickSel("#copy-mix")
	e.wait(`!!document.querySelector("#copy-summary")`)
	e.click("dialog .dfoot", "Use this mix")
	e.wait(`!document.querySelector("dialog")`)
	e.salesSave()

	cells := closeCSV(t, filepath.Join(e.td, "sales_wl_nb_cells.csv"))
	if len(cells) != 2 {
		t.Fatalf("want one copied cell, got %v", cells)
	}
	mode, modal := slices.Index(cells[0], "premium_mode"), slices.Index(cells[0], "modal_premium")
	// Annual is the commonest mode (11 versus 10). The one copied cell
	// pays (11*1200 + 10*100*12)/21 = 1,200 per policy per year.
	if mode < 0 || modal < 0 || cells[1][mode] != "annual" || !same(cells[1][modal], 1200) {
		t.Errorf("want one cell at 1,200 annual premium, got %v", cells)
	}

	e.runAll()
	out := filepath.Join(filepath.Dir(e.td), "out", "wl_nb")
	summary := closeCSV(t, filepath.Join(out, "aggregate_summary.csv"))
	// The first projection year's 25,200 annual premium buys 25,200/1,200
	// = 21 issues. No issues are scheduled beyond the first year.
	issues := slices.Index(summary[0], "issues")
	total := slices.IndexFunc(summary[1:], func(row []string) bool { return row[0] == "ALL" })
	if issues < 0 || total < 0 {
		t.Fatal("no total issues in the new sales summary")
	}
	if got := summary[total+1][issues]; !same(got, 21) {
		t.Errorf("want 21 issues, got %s", got)
	}
	cashflows := closeCSV(t, filepath.Join(out, "aggregate_cashflows.csv"))
	firstIssues := slices.Index(cashflows[0], "new_issues")
	firstPremium := slices.Index(cashflows[0], "new_business_premium")
	if len(cashflows) < 2 || firstIssues < 0 || firstPremium < 0 {
		t.Fatal("no new sales cash flows")
	}
	// The first month issues 21/11 policies (Feb–Dec). Each pays 1,200
	// at issue, so the first month receives 25,200/11 in new premium.
	gotIssues, issueErr := strconv.ParseFloat(cashflows[1][firstIssues], 64)
	gotPremium, premiumErr := strconv.ParseFloat(cashflows[1][firstPremium], 64)
	if issueErr != nil || premiumErr != nil || math.Abs(gotIssues-21.0/11) > 1e-6 || math.Abs(gotPremium-25200.0/11) > 1e-6 {
		t.Errorf("first month: %s issues and %s premium", cashflows[1][firstIssues], cashflows[1][firstPremium])
	}
	e.noErrors("new sales copied from mixed premium modes")
}
