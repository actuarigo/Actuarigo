package gui

// The policy loans block (SPEC_V14): Features and riders › Policy loans,
// for every product with loans. Only each policy's balance at the
// valuation date is projected, grown at a constant loan rate and never
// repaid (assumptions.NoNewLoans): the block says so first, then asks
// where the loan rate comes from (each record's loan_rate in the in-force
// file, or one rate, charged_rate), what the collateral earns (account
// value products with standard loans), what a policy reaching its cash
// value does, the IUL's collateral source and the endowment's survival
// benefits, and how the projection's statements show loans (its
// financials file's policy_loans, saved there). The page's values are
// written as the file holds them (emitGeneric) and read through the
// loader (assumptions.ReadPolicyLoans); the words are built from what it
// builds, with what the page knows of the in-force file and the
// statements (loanCtx keys). The widgets are web/loans.js.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The policy_loans keys the block draws or reads.
const (
	loansKey           = "policy_loans"
	loanChargedKey     = loansKey + ".charged_rate"
	loanCreditedKey    = loansKey + ".credited_rate_on_collateral"
	loanOverloanKey    = loansKey + ".overloan_lapse"
	loanFromKey        = loansKey + ".collateral_from"
	loanRepayKey       = loansKey + ".repay_from_survival_benefits"
	loanTypeKey        = loansKey + ".type"
	loanBasisKey       = loansKey + ".loan_basis"
	loanUtilisationKey = loansKey + ".utilisation_by_policy_year"
)

// widgetPolicyLoans draws the Rates group's first two rows: the loan
// balance at the valuation date (the in-force file's loan_balance, linked
// and read only until UI01_6a) and the loan rate charged, a source field:
// Value (charged_rate) or In-force (each record's loan_rate, the format's
// mapping, with charged_rate a sub-row for a loan with none; web/loans.js).
const widgetPolicyLoans = "policy_loans"

// The page's context the block's read-back is given beside the block's
// values (web/loans.js): what the in-force file holds and the statements'
// setting. Not liability keys: never written to the file.
const (
	// loanCtxPolicies is the number of policies with a loan in the
	// in-force file; absent while no file is read.
	loanCtxPolicies = "$loans.policies"
	// loanCtxWithRate is, of them, those giving their own loan_rate.
	loanCtxWithRate = "$loans.with_rate"
	// loanCtxRateColumn is where the file's loan_rate is read ("" while
	// the format does not read it).
	loanCtxRateColumn = "$loans.rate_column"
	// loanCtxStatements is the projection's financials policy_loans
	// (financials.LoanTreatments); "" without statements.
	loanCtxStatements = "$statements.policy_loans"
)

// loanBlockKeys are the keys the block's read-back reads, in the order it
// draws them; the file-only keys last.
var loanBlockKeys = []string{loanChargedKey, loanCreditedKey, loanOverloanKey, loanFromKey, loanRepayKey, loanTypeKey, loanBasisKey}

// loanFileOnly are the keys the block does not draw: shown under Also set
// in the file while the file sets them.
var loanFileOnly = []string{loanTypeKey, loanBasisKey}

// loanSingleValue are the loan keys with a single value the engine
// supports (interest capitalised, no repayment, no automatic premium loan,
// no direct recognition): not drawn (UI01_decisions Rule 7). They stay in
// the file at their one value, under Also set in the file while it sets
// them; any other value is the loader's error.
var loanSingleValue = []string{loansKey + ".interest", loansKey + ".repayment", loansKey + ".automatic_premium_loan", loansKey + ".direct_recognition"}

// policyLoansBlocks are the Loans page's groups for a product (UI01_4d,
// mockup ul_loans_page), each under the section's master switch: Rates
// (the loan balance at the valuation date, from the in-force file, and
// the loan rate charged: the widget's two rows; what the collateral earns
// and, an IUL's, where it is taken from), Behavior (the overloan lapse,
// an endowment's survival benefits repaying the loan), then the
// read-back with the statements' choice above it (the extra, web/loans.js)
// and the file-only keys under it.
func policyLoansBlocks(product string) []layoutBlock {
	rates := []layoutItem{field(loanChargedKey).label("Loan rate charged").rows(widgetPolicyLoans)}
	if productTakes(loanCreditedKey, product) {
		rates = append(rates, field(loanCreditedKey).label("Collateral earns").unitAs("rate / yr").varied().quiet().
			help("The rate credited on the loaned part of the account value (the collateral account), the same every year."))
	}
	if productTakes(loanFromKey, product) && product == projection.ProductIUL {
		rates = append(rates, field(loanFromKey).label("Collateral taken from").pick().
			options(choiceItem{Value: string(assumptions.ChargeFixedFirst), Label: "Fixed strategies first"}, choiceItem{Value: string(assumptions.ChargeProRata), Label: "Every strategy pro rata"}))
	}
	behavior := []layoutItem{field(loanOverloanKey).label("Lapse when the loan reaches the cash value").toggle().quiet().
		help("On: in the month its loan reaches the cash value (on account value products, the value before surrender charges), settled against it, any excess written off; a secondary guarantee does not hold it. Off: the loan keeps growing, and what it owes beyond its benefit is written off when it leaves.")}
	if productTakes(loanRepayKey, product) && product == projection.ProductEndowment {
		behavior = append(behavior, field(loanRepayKey).label("Survival benefits repay the loan").toggle())
	}
	var keys, also []string
	for _, k := range loanBlockKeys {
		if productTakes(k, product) {
			keys = append(keys, k)
		}
	}
	for _, k := range append(slices.Clone(loanFileOnly), loanSingleValue...) {
		if productTakes(k, product) {
			also = append(also, k)
		}
	}
	rb := blockReadBack(loanChargedKey, keys...)
	rb.Extra, rb.Also = widgetPolicyLoans, also
	return []layoutBlock{
		{Heading: "Rates", Items: []layoutItem{masterChunk("policy_loans", rates...)}},
		{Heading: "Behavior", Items: []layoutItem{masterChunk("policy_loans", behavior...)}},
		{Heading: "Read-back", Items: []layoutItem{rb}},
	}
}

// loanNotOnPage are the loan keys a product takes that its block does not
// draw: the file-only keys and the single-value keys, under Also set in
// the file, and collateral_from and repay_from_survival_benefits on the
// products whose loans have no use for them (the loader takes them for
// every product).
func loanNotOnPage(product string) []notOnPage {
	var out []notOnPage
	for _, k := range loanFileOnly {
		if productTakes(k, product) {
			out = append(out, notOnPage{k, "set in the file only: shown under the block's Also set in the file"})
		}
	}
	for _, k := range loanSingleValue {
		if productTakes(k, product) {
			out = append(out, notOnPage{k, "a single supported value: shown under the block's Also set in the file"})
		}
	}
	if productTakes(loanFromKey, product) && product != projection.ProductIUL {
		out = append(out, notOnPage{loanFromKey, "indexed universal life only: shown under Also set in the file"})
	}
	if productTakes(loanRepayKey, product) && product != projection.ProductEndowment {
		out = append(out, notOnPage{loanRepayKey, "endowments only: shown under Also set in the file"})
	}
	return out
}

// readLoansBlock writes the page's values of the block's keys (by key; a
// key not given is left out, the loader's default) as a file saved from
// the page writes them (emitGeneric) and reads the block through the
// loader.
func readLoansBlock(values map[string]any) (*assumptions.PolicyLoans, error) {
	var fs []assumptionField
	for _, f := range loanFields {
		if slices.Contains(loanBlockKeys, f.Key) {
			fs = append(fs, f)
		}
	}
	text, err := emitGeneric(documentSchema{Fields: fs, Header: "#\n"}, values, "")
	if err != nil {
		return nil, err
	}
	if !strings.Contains(string(text), loansKey+":") {
		text = []byte(loansKey + ": {}\n") // every key left out
	}
	return assumptions.ReadPolicyLoans(text)
}

// describePolicyLoans is the Policy loans block's read-back: value is the
// page's values of the block's keys, by key, with the page's context
// (loanCtx keys). For example "640 policies keep their loans, growing at
// each policy's own loan rate from the in-force file and never repaid. The
// collateral earns 0.04 per year. A policy lapses when its loan reaches its
// cash value. In the statements, loans reduce the reserves."
func describePolicyLoans(_ assumptionField, product string, value any, _ string) described {
	out := described{Errors: []describeError{}}
	values, _ := value.(map[string]any)
	l, err := readLoansBlock(values)
	if err != nil {
		for _, m := range splitErr(err) {
			out.Errors = append(out.Errors, describeError{Key: loanKeyIn(m), Message: m})
		}
		return out
	}
	policies, known := ctxCount(values[loanCtxPolicies])
	withRate, _ := ctxCount(values[loanCtxWithRate])
	column, _ := values[loanCtxRateColumn].(string)
	fromFile := column != ""
	missing := known && fromFile && withRate < policies

	var rate string
	switch {
	case fromFile && missing && !l.NoChargedRate:
		rate = "each policy's own loan rate from the in-force file (" + chargedRateWords(l.ChargedRate) + " where a policy has none)"
	case fromFile:
		rate = "each policy's own loan rate from the in-force file"
	case l.NoChargedRate:
		rate = "each policy's own loan rate"
	default:
		rate = chargedRateWords(l.ChargedRate)
	}
	var sentences []string
	switch {
	case known && policies == 0:
		sentences = append(sentences, "No policy in the in-force file has a loan at the valuation date, and no new loans are taken.")
	case known && policies == 1:
		sentences = append(sentences, "1 policy keeps its loan, growing at "+rate+" and never repaid.")
	case known:
		sentences = append(sentences, fmt.Sprintf("%d policies keep their loans, growing at %s and never repaid.", policies, rate))
	default:
		sentences = append(sentences, "Each policy keeps its loan at the valuation date, growing at "+rate+" and never repaid.")
	}
	switch {
	case missing && l.NoChargedRate:
		n := policies - withRate
		sentences = append(sentences, fmt.Sprintf("%d %s a loan and no rate: the run stops and lists them.", n, plural(n, "policy has", "policies have")))
	case !fromFile && l.NoChargedRate:
		sentences = append(sentences, "A policy with a loan and no loan rate in the in-force file stops the run.")
	}
	if productTakesAV(product) {
		switch {
		case l.Type == assumptions.LoanParticipating:
			sentences = append(sentences, "The loaned value stays in the account value, earning its credits.")
		case l.CreditedRate.IsSet():
			sentences = append(sentences, "The collateral earns "+varWords(l.CreditedRate, shareWord, "a rate")+" per year.")
		}
		if product == projection.ProductIUL && l.Type != assumptions.LoanParticipating {
			switch l.CollateralFrom {
			case assumptions.ChargeFixedFirst:
				sentences = append(sentences, "The collateral comes from the fixed strategies first.")
			case assumptions.ChargeProRata:
				sentences = append(sentences, "The collateral comes from every strategy pro rata.")
			}
		}
	}
	if l.OverloanLapse {
		sentences = append(sentences, "A policy lapses when its loan reaches its cash value.")
	} else {
		sentences = append(sentences, "A policy stays in force when its loan reaches its cash value; what it owes beyond its benefit is written off when it leaves.")
	}
	if product == projection.ProductEndowment {
		if l.RepayFromSurvival {
			sentences = append(sentences, "Survival benefits repay the loan first.")
		} else {
			sentences = append(sentences, "Survival benefits are paid in full, and the loan stays.")
		}
	}
	switch values[loanCtxStatements] {
	case financials.LoansLiabilityOffset:
		sentences = append(sentences, "In the statements, loans reduce the reserves.")
	case financials.LoansAsset:
		sentences = append(sentences, "In the statements, loans are an asset.")
	}
	out.Text = strings.Join(sentences, " ")
	return out
}

// chargedWords is a charged rate in words: "0.06 per year", or a scenario
// tenor's rate with its scalar and spread.
// chargedRateWords is the charged rate in words: chargedWords of its one
// value, or "a rate that varies by policy".
func chargedRateWords(v assumptions.Varying[scenarios.RateSource]) string {
	if r, ok := flatOf(v); ok {
		return chargedWords(r)
	}
	return "a rate that varies by policy"
}

func chargedWords(r scenarios.RateSource) string {
	if !r.ReadsScenario() {
		return shareWord(r.Rate) + " per year"
	}
	w := "the interest scenario's " + r.Tenor + " rate"
	if r.Scalar != 0 && r.Scalar != 1 {
		w += " × " + timesWord(r.Scalar)
	}
	if r.Spread != 0 {
		w += " plus " + shareWord(r.Spread)
	}
	return w
}

// productTakesAV reports whether a product's loans have an account value:
// a collateral account, or participating loans.
func productTakesAV(product string) bool { return productTakes(loanCreditedKey, product) }

// ctxCount is a context count as the page sends it (a JSON number); false
// when absent.
func ctxCount(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case int:
		return x, true
	}
	return 0, false
}

// loanKeyIn is the block's key a loader error names ("" for none).
func loanKeyIn(msg string) string {
	for _, k := range loanBlockKeys {
		if strings.Contains(msg, k) {
			return k
		}
	}
	return ""
}
