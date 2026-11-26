//go:build e2e

package e2e

import (
	"fmt"
	"testing"
)

// annuitySourceFields are the FDA's and FIA's contract numbers that are
// each one source field (Value / In-force column / Varies by…), by the
// product page's section they are drawn on.
var annuitySourceFields = []struct {
	line, section string
	keys          []string
}{
	{"fda", "charges", []string{"account_value.contract.policy_fee"}},
	{"fda", "annuitization", []string{"account_value.contract.annuitization_rate"}},
	{"fda", "valuation", []string{"account_value.contract.annuitization_purchase.rate"}},
	{"fda", "features/minimum_cash_value", []string{
		"account_value.contract.minimum_cash_value.premium_pct", "account_value.contract.minimum_cash_value.rate",
		"account_value.contract.minimum_cash_value.annual_fee", "account_value.contract.minimum_cash_value.premium_tax_pct",
		"account_value.contract.minimum_cash_value.redetermination.every_years",
		"account_value.contract.minimum_cash_value.present_value_test.maturity_years",
		"account_value.contract.minimum_cash_value.present_value_test.max_rate_over_contract",
		"account_value.contract.minimum_cash_value.maturity_income.rate", "account_value.contract.minimum_cash_value.maturity_income.maturity_years"}},
	{"fia", "charges", []string{"fixed_indexed_annuity.contract.policy_fee", "fixed_indexed_annuity.rider_fee_pct_of_av"}},
	{"fia", "annuitization", []string{"fixed_indexed_annuity.contract.annuitization_rate"}},
	{"fia", "valuation", []string{"fixed_indexed_annuity.contract.annuitization_purchase.rate"}},
	{"fia", "features/minimum_cash_value", []string{
		"fixed_indexed_annuity.contract.minimum_cash_value.premium_pct", "fixed_indexed_annuity.contract.minimum_cash_value.rate",
		"fixed_indexed_annuity.contract.minimum_cash_value.annual_fee", "fixed_indexed_annuity.contract.minimum_cash_value.premium_tax_pct",
		"fixed_indexed_annuity.contract.minimum_cash_value.redetermination.every_years",
		"fixed_indexed_annuity.contract.minimum_cash_value.maturity_income.rate", "fixed_indexed_annuity.contract.minimum_cash_value.maturity_income.maturity_years"}},
}

// Every number of a deferred annuity's contract (the policy fee, the rider
// fee, the annuitization rate, the minimum cash value's numbers and Model
// 805 options, the annuity purchase rate) is one source field on its page:
// a varied input whose source menu offers the in-force file's columns and
// Varies by….
func TestAnnuityContractSourceFields(t *testing.T) {
	e := newEnv(t)
	for _, s := range annuitySourceFields {
		e.open("/product/" + s.line + "/" + s.section)
		if s.section == "features/minimum_cash_value" {
			e.wait(`!!document.querySelector("#feature-minimum_cash_value")`)
			if !e.has("#feature-minimum_cash_value.on") {
				e.clickSel("#feature-minimum_cash_value .switch input")
				e.wait(`!!document.querySelector("#feature-minimum_cash_value.on")`)
			}
		}
		for _, k := range s.keys {
			sel := fmt.Sprintf("[id='field-%s']", k)
			e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied] .num") + `)`)
			e.js(`(document.querySelector(`+jsString(sel)+`).scrollIntoView({block: "center"}), true)`, nil)
			e.openMenu(sel)
			if cols := e.menuColumns(); len(cols) == 0 {
				t.Errorf("%s on %s/%s: its source menu has no In-force columns", k, s.line, s.section)
			}
			if !e.has(".kmenu button[data-value='more:Varies by…']") {
				t.Errorf("%s on %s/%s: its source menu has no Varies by…", k, s.line, s.section)
			}
			e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
		}
	}
	e.noErrors("annuity contract source fields")
}
