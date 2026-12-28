//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/financials"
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
// (SPEC_V15), a sub-row holding the rate of a loan with none (blank: 0%) and how many loans have none; its tab's Value stops the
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

	// The rate for a loan with none left blank: it runs at 0%
	// (charged_rate left out).
	e.typeIn(`[data-loan-one] .num input`, "")
	e.wait(`document.querySelector('[data-readback-for="policy_loans.charged_rate"]').textContent.includes("(0% per year where a policy has none)")`)
	e.js(`document.querySelector("[data-loan-missing]").dataset.loanMissing`, &missing)
	if !strings.Contains(missing, "have no rate in loan_rate: they run at 0%") {
		t.Errorf("a blank rate, the line under it: %q", missing)
	}
	path := filepath.Join(e.td, "wl_loans.yaml")
	var saved bool
	e.js(saveClick, &saved)
	if b, err := loadBasis(path); err != nil || !b.PolicyLoans.NoChargedRate {
		raw, _ := os.ReadFile(path)
		t.Errorf("a blank rate: the saved file gives a charged rate (%v):\n%s", err, raw)
	}
	// A rate for them: 0.07.
	e.typeIn(`[data-loan-one] .num input`, "0.07")
	e.js(saveClick, &saved)
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "charged_rate: 0.07") {
		t.Errorf("a rate: the saved file has no charged_rate 0.07:\n%s", raw)
	}

	// The statements' choice, saved to the projection's financials file.
	e.loanLabels("[data-loan-statements]")
	e.pick(`[data-loan-statements]`, "Carried as an asset")
	e.wait(`document.querySelector('[data-readback-for="policy_loans.charged_rate"]').textContent.includes("loans are an asset")`)
	fin, _ := os.ReadFile(filepath.Join(e.td, "financials.yaml"))
	if !strings.Contains(string(fin), "policy_loans: asset") {
		t.Errorf("the financials file has no policy_loans: asset:\n%s", fin)
	}

	e.checkTreatment(financials.LoansAsset)
	e.reload()
	e.wait(`document.querySelector("#loan-statements-asset")?.checked`)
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
	e.loanLabels("[data-loan-statements]")
	before := e.readFile("liability_assumptions_ul.yaml")
	e.pick("[data-loan-statements]", "Carried as an asset")
	e.wait(`document.querySelector(".toast")?.textContent.includes("Saved to financials.yaml")`)
	e.checkTreatment(financials.LoansAsset)
	if before != e.readFile("liability_assumptions_ul.yaml") {
		t.Fatal("statement choice flushed staged rates")
	}
	e.save()
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	fileHas(t, p, "charged_rate: 0.05", "credited_rate_on_collateral: 0.03")
	if _, err := loadBasis(p); err != nil {
		raw, _ := os.ReadFile(p)
		t.Errorf("the saved file does not load: %v\n%s", err, raw)
	}
	e.noErrors("loans page")
}

func (e *env) loanLabels(selector string) {
	e.t.Helper()
	e.wait("!!document.querySelector(" + jsString(selector+" .seg label") + ")")
	var labels []string
	e.js("[...document.querySelectorAll("+jsString(selector+" .seg label")+")].map(l=>l.textContent)", &labels)
	if !slices.Equal(labels, []string{"Netted from the reserve", "Carried as an asset"}) {
		e.t.Errorf("%s labels %q", selector, labels)
	}
}

func TestLoanStatementRefusal(t *testing.T) {
	e := newEnvWith(t, loansProjection)
	e.open("/product/wl_loans/loans")
	e.loanLabels("[data-loan-statements]")
	before := e.readFile("financials.yaml")
	e.holdAction("/api/doc", "financials", true, "#loan-statements-asset")
	e.js("probe.release()", nil)
	e.wait("probe.finished===1 && " + quiet)
	if !e.act(`document.querySelector("#loan-statements-liability_offset").checked && document.body.textContent.includes("Rejected")`) || e.readFile("financials.yaml") != before {
		t.Error("refusal did not restore the committed choice and report the reason")
	}
	e.pick("[data-loan-statements]", "Carried as an asset")
	e.wait("probe.finished===2 && " + quiet)
	e.checkTreatment(financials.LoansAsset)
}

func (e *env) checkTreatment(want string) {
	e.t.Helper()
	cfg, err := financials.LoadConfig(filepath.Join(e.td, "financials.yaml"))
	if err != nil || cfg.PolicyLoans != want {
		e.t.Fatalf("want %s in loaded statements, got %+v, %v", want, cfg, err)
	}
}

func TestLoanStatementDiagnostics(t *testing.T) {
	e := newEnvWith(t, loansProjection)
	path := filepath.Join(e.td, "financials.yaml")
	if err := os.WriteFile(path, []byte("format_version: 2\nnier: 2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/wl_loans/loans")
	e.loanLabels("[data-loan-statements]")
	e.holdAction("/api/doc", "financials", false, "#loan-statements-asset")
	e.js("probe.release()", nil)
	e.wait("probe.finished===1 && " + quiet)
	var ok bool
	e.js(`probe.replies[0].saved && !probe.replies[0].ok && document.querySelector("#banners").textContent.includes(probe.replies[0].errors[0]) && !document.body.textContent.includes("Saved to financials.yaml")`, &ok)
	if !ok {
		t.Error("written file with loader diagnostics reported as success")
	}
	fileHas(t, path, "policy_loans: asset")
	if _, err := financials.LoadConfig(path); err == nil {
		t.Fatal("expected loader failure")
	}
	e.reload()
	e.wait(`document.querySelector("#loan-statements-asset")?.checked`)
	e.open("/projection/e2e_run/statements")
	e.loanLabels("#field-policy_loans")
	e.pick("#field-policy_loans", "Netted from the reserve")
	e.holdWrite("/api/doc", "financials", false)
	e.js("probe.release()", nil)
	e.wait("probe.finished===1 && " + quiet)
	e.js(`probe.replies[0].saved && !probe.replies[0].ok && document.querySelector("#banners").textContent.includes(probe.replies[0].errors[0]) && !document.querySelector(".toast")`, &ok)
	if !ok {
		t.Error("staged write did not report the loader diagnostic")
	}
	e.reload()
	e.wait(`document.querySelector("#field-policy_loans input:checked")?.value==="liability_offset"`)
}

func TestLoanStatementStaging(t *testing.T) {
	e := newEnvWith(t, loansProjection)
	e.open("/projection/e2e_run/statements")
	const sel = `[data-binding="financials.policy_loans"][data-mode=staged]`
	e.loanLabels(sel)
	before := e.readFile("financials.yaml")
	e.pick(sel, "Carried as an asset")
	e.projGo("assets")
	e.projGo("statements")
	e.wait(`document.querySelector("#field-policy_loans input:checked")?.value==="asset"`)
	if e.readFile("financials.yaml") != before {
		t.Fatal("staged choice leaked to disk")
	}
	e.holdAction("/api/doc", "financials", true, "#btnSave")
	e.js("probe.release()", nil)
	e.wait(`document.querySelector("#banners").textContent.includes("Rejected")`)
	if !e.act(`document.querySelector("#field-policy_loans input:checked").value==="asset"`) || e.readFile("financials.yaml") != before {
		t.Fatal("refusal lost the pending choice or wrote the file")
	}
	e.clickSel("#btnSave")
	e.wait("probe.finished===2 && " + quiet)
	e.checkTreatment(financials.LoansAsset)
	fileHas(t, filepath.Join(e.td, "financials.yaml"), "policy_loans: asset")
	e.reload()
	e.wait(`document.querySelector("#field-policy_loans input:checked")?.value==="asset"`)
}

func TestLoanStatementLostReply(t *testing.T) {
	e := newEnvWith(t, loansProjection)
	e.open("/product/wl_loans/loans")
	e.loanLabels("[data-loan-statements]")
	e.holdAction("/api/doc", "financials", false, "#loan-statements-asset")
	e.js("probe.lostAck=true; probe.release()", nil)
	e.wait(`document.querySelector("[data-loan-statements] [role=status]").textContent.includes("unconfirmed")`)
	if !e.act(`!document.querySelector(".toast") && document.querySelector("#loan-statements-asset").checked`) {
		t.Fatal("unconfirmed save reported success or lost pending choice")
	}
	e.clickSel("[data-loan-statements] button")
	e.wait(`document.querySelector(".toast")?.textContent.includes("Saved to financials.yaml")`)
	if !e.act("probe.started===1") {
		t.Fatal("retry repeated a verified write")
	}
	e.checkTreatment(financials.LoansAsset)
}

func TestLoanStatementNewerEdit(t *testing.T) {
	e := newEnvWith(t, loansProjection)
	e.open("/projection/e2e_run/statements")
	e.loanLabels("#field-policy_loans")
	e.pick("#field-policy_loans", "Carried as an asset")
	e.holdWrite("/api/doc", "financials", false)
	e.pick("#field-policy_loans", "Netted from the reserve")
	e.js("probe.release()", nil)
	e.wait("probe.finished===1 && " + quiet)
	e.checkTreatment(financials.LoansAsset)
	if !e.act(`document.querySelector("#field-policy_loans input:checked").value==="liability_offset" && !document.querySelector(".toast")`) {
		t.Fatal("old response replaced or acknowledged newer selection")
	}
	e.clickSel("#btnSave")
	e.wait("probe.finished===2 && " + quiet)
	e.checkTreatment(financials.LoansLiabilityOffset)
}

// Start each editor on the same financials bytes. Compare the saved
// documents and the statements produced by a real whole life projection.
func TestLoanStatementParity(t *testing.T) {
	e := newEnvWith(t, loansProjection)
	// Whole life loans need cash values from the nonforfeiture basis.
	writeTo(t, filepath.Join(e.td, "e2e_run.yaml"), strings.Replace(e.readFile("e2e_run.yaml"), "nonforfeiture: none", "nonforfeiture: nonforfeiture/preneed_us_snfl.yaml", 1))
	const file = "financials.yaml"
	before := e.readFile(file)
	e.open("/product/wl_loans/loans")
	e.loanLabels("[data-loan-statements]")
	e.pick("[data-loan-statements]", "Carried as an asset")
	e.wait(`document.querySelector(".toast")?.textContent.includes("Saved to financials.yaml")`)
	product := e.readFile(file)
	e.checkTreatment(financials.LoansAsset)
	immediate := e.switchRun("wl_loans", "")

	writeTo(t, filepath.Join(e.td, file), before)
	e.coldOpen("/projection/e2e_run/statements")
	e.wait(`document.querySelector("#field-policy_loans input:checked")?.value==="liability_offset"`)
	e.pick("#field-policy_loans", "Carried as an asset")
	e.save()
	e.checkTreatment(financials.LoansAsset)
	if e.readFile(file) != product {
		t.Fatal("the editors wrote different financials files")
	}
	staged := e.switchRun("wl_loans", "")
	for _, name := range []string{"income_statement_monthly.csv", "balance_sheet_monthly.csv"} {
		a, err := os.ReadFile(filepath.Join(immediate, name))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(staged, name))
		if err != nil {
			t.Fatal(err)
		}
		if len(a) == 0 || !slices.Equal(a, b) {
			t.Errorf("product and projection disagree on %s", name)
		}
	}
}
