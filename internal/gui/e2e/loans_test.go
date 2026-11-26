//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// loansProjection is the e2e projection with a whole life line holding
// policy loans: its format reads loan_balance and loan_rate, and some of
// its loans have no rate.
const loansProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: wl_loans, product: whole_life, inforce: modelpoints_wl_loans.csv, inforce_layout: inforce/actuarigo_loans.yaml, assumptions: wl_loans.yaml}
`

// Loans (SPEC_V14, UI01_4d): the loan balance at the valuation date is
// the in-force file's loan_balance, linked and read only; the loan rate
// charged a source field, In-force on the format's loan_rate column
// (SPEC_V15), a sub-row holding the rate of a loan with none (blank: the
// run stops) and how many loans have none; its tab's Value stops the
// format reading loan_rate, and an in-force column picked from the tab
// maps it again; the statements' choice is saved to the projection's
// financials file; the read-back says each.
func TestPolicyLoansBlock(t *testing.T) {
	e := newEnvWith(t, loansProjection)
	e.open("/product/wl_loans/loans")
	e.wait(`!!document.querySelector("[data-loan-file]")`)
	var balance, read, missing string
	e.js(`document.querySelector("[data-loan-balance] .num").textContent`, &balance)
	e.js(`document.querySelector("[data-loan-rate] .num").dataset.loanRead`, &read)
	e.js(`document.querySelector("[data-loan-missing]").dataset.loanMissing`, &missing)
	if !strings.Contains(balance, "In-force") || !strings.Contains(balance, "loan_balance") || read != "loan_rate" ||
		!strings.Contains(missing, "have no rate in loan_rate: they take this rate") {
		t.Errorf("the balance %q, the rate %q, the line under it %q", balance, read, missing)
	}
	e.wait(`document.querySelector('[data-readback-for="policy_loans.charged_rate"]').textContent.includes("In the statements")`)
	rb := e.readBackFor("policy_loans.charged_rate")
	if !strings.Contains(rb, "growing at each policy's own loan rate from the in-force file (6% per year where a policy has none)") ||
		!strings.Contains(rb, "In the statements, loans reduce the reserves.") {
		t.Errorf("the read-back: %q", rb)
	}
	e.chargesShot("UI01_4d_wl_loans")

	// The rate for a loan with none left blank: the run stops for it
	// (charged_rate left out).
	e.typeIn(`[data-loan-one] .num input`, "")
	e.wait(`document.querySelector('[data-readback-for="policy_loans.charged_rate"]').textContent.includes("the run stops and lists them")`)
	path := filepath.Join(e.td, "wl_loans.yaml")
	var saved bool
	e.js(saveClick, &saved)
	if b, err := assumptions.LoadBasis(path); err != nil || !b.PolicyLoans.NoChargedRate {
		raw, _ := os.ReadFile(path)
		t.Errorf("stop the run: the saved file gives a charged rate (%v):\n%s", err, raw)
	}
	// A rate for them: 0.07.
	e.typeIn(`[data-loan-one] .num input`, "0.07")
	e.js(saveClick, &saved)
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "charged_rate: 0.07") {
		t.Errorf("a rate: the saved file has no charged_rate 0.07:\n%s", raw)
	}

	// The statements' choice, saved to the projection's financials file.
	e.pick(`[data-loan-statements]`, "As an asset")
	e.wait(`document.querySelector('[data-readback-for="policy_loans.charged_rate"]').textContent.includes("loans are an asset")`)
	fin, _ := os.ReadFile(filepath.Join(e.td, "financials.yaml"))
	if !strings.Contains(string(fin), "policy_loans: asset") {
		t.Errorf("the financials file has no policy_loans: asset:\n%s", fin)
	}

	// Value: the format stops reading loan_rate.
	e.clickSel("[data-loan-rate] .num .src")
	e.clickSel(".kmenu button[data-value=value]")
	e.wait(`!document.querySelector("[data-loan-file]") && !!document.querySelector("[data-loan-rate] .num[data-source=value] input")`)
	layout, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_loans.yaml"))
	if strings.Contains(string(layout), "loan_rate:") {
		t.Errorf("one number: the format still reads loan_rate:\n%s", layout)
	}
	e.wait(`document.querySelector('[data-readback-for="policy_loans.charged_rate"]').textContent.includes("growing at 7% per year")`)
	// An in-force column from the tab: the format reads it as loan_rate.
	e.clickSel("[data-loan-rate] .num .src")
	e.clickSel(".kmenu button[data-value='inforce:loan_rate']")
	e.wait(`!!document.querySelector("[data-loan-file]")`)
	layout, _ = os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_loans.yaml"))
	if !regexp.MustCompile(`(?m)^\s+loan_rate:\s+\{column: loan_rate\}`).Match(layout) {
		t.Errorf("picked: the format does not read loan_rate:\n%s", layout)
	}
	e.noErrors("policy loans")
}

// Loans on a UL (UI01_4d): the master switch on, Rates (the balance, the
// loan rate, what the collateral earns) and Behavior (the overloan lapse,
// a switch); the rate and the collateral's rate saved; the keys with a
// single value the engine supports (loan interest, repayment, automatic
// premium loan, direct recognition) are not on the page.
func TestLoansPage(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/loans")
	e.wait(`!!document.querySelector("[data-master=policy_loans] .switch input")`)
	var rows int
	e.js(`document.querySelectorAll("[data-loan-rate], [id='field-policy_loans.credited_rate_on_collateral']").length`, &rows)
	if rows != 0 {
		t.Errorf("loans off: %d rate rows", rows)
	}
	e.chargesShot("UI01_4d_ul_loans_off")
	e.clickSel("[data-master=policy_loans] .switch input")
	const coll = "[id='field-policy_loans.credited_rate_on_collateral']"
	e.wait(`!!document.querySelector("[data-loan-rate] .num input") && !!document.querySelector("` + coll + ` .num input")`)
	var page struct {
		Groups []string
		Single []string
		Switch bool
	}
	e.js(`(() => ({ Groups: [...document.querySelectorAll(".kpage > .kgroup > .gh > span:first-child")].map(x => x.textContent),
		Single: ["interest", "repayment", "automatic_premium_loan", "direct_recognition"].filter(k => !!document.getElementById("field-policy_loans." + k)),
		Switch: !!document.querySelector("[id='field-policy_loans.overloan_lapse'] .switch input") }))()`, &page)
	if !slices.Equal(page.Groups, []string{"Rates", "Behavior", "Read-back"}) || len(page.Single) != 0 || !page.Switch {
		t.Errorf("the page: %+v", page)
	}
	e.typeIn("[data-loan-rate] .num input", "0.05")
	e.typeIn(coll+" .num input", "0.03")
	e.wait(`/growing at 5% per year.*The collateral earns 3% per year/.test(document.querySelector('[data-readback-for="policy_loans.charged_rate"]').textContent)`)
	e.chargesShot("UI01_4d_ul_loans")
	e.save()
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	fileHas(t, p, "charged_rate: 0.05", "credited_rate_on_collateral: 0.03")
	if _, err := assumptions.LoadBasis(p); err != nil {
		raw, _ := os.ReadFile(p)
		t.Errorf("the saved file does not load: %v\n%s", err, raw)
	}
	e.noErrors("loans page")
}
