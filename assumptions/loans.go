package assumptions

import (
	"errors"
	"fmt"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// PolicyLoans holds a line's policy loan assumptions (projection/loans.go
// and the loan block of projection/accountvalue.go). Products whole_life,
// preneed, endowment, iswl, ul and iul take it (the feature table in
// projection/products.go); it is optional. In YAML:
//
//	policy_loans:
//	  type: standard                        # optional; standard (the default) or participating (account value products)
//	  charged_rate: 0.06                    # annual; or {tenor: 5y, scalar: 1.0, spread: 0.02} (a variable loan rate)
//	  credited_rate_on_collateral: 0.04     # annual; the collateral account's rate (standard loans on account value products)
//	  interest: capitalized                 # optional; capitalized (paid_in_cash is not yet supported)
//	  loan_basis: cash_value                # optional; or account_value (account value products)
//	  collateral_from: pro_rata             # optional, IUL standard loans; fixed_first or pro_rata; default the line's charge_source
//	  overloan_lapse: true                  # optional; default true
//	  repay_from_survival_benefits: true    # optional; default true; an endowment's survival benefits repay the balance
//	  repayment: none                       # optional; repayments are not yet supported
//	  automatic_premium_loan: false         # optional; true is not yet supported
//	  direct_recognition: none              # optional; direct recognition is not yet supported
//
// New loans are not modeled: only each policy's balance at the valuation
// date (the in-force loan_balance) is projected, grown at the loan rate and
// never repaid. utilization_by_policy_year is accepted only absent or all
// zeros (it may vary by policy, each value checked; one read from the
// in-force file is refused, whatever its default), and
// max_loan_pct_of_available, which only new loans read, is refused. The
// new-loan mechanics stay in the engine as a Go hook (Utilization and
// MaxLoanPct, set in code).
//
// Loan rates are constant: each record's loan_rate, else charged_rate (one
// rate, or a tenor of the interest scenario, which can vary by policy:
// rules, or its rate, scalar or spread read per policy from the in-force
// file or a table, flooredrate.go; optional), else 0%, and
// credited_rate_on_collateral. The by-policy-year forms
// charged_rate_by_policy_year and
// credited_rate_on_collateral_by_policy_year load only when every value is
// equal, read as the one rate. The checks that need the product
// (credited_rate_on_collateral and loan_basis account_value only on account
// value products) are the projection's. A participating loan (type
// participating) has no collateral account: the loaned value stays in the
// earning accounts, credited at their rates, so it takes no credited rate.
type PolicyLoans struct {
	// Utilization is the annual share of the available value borrowed, by
	// policy year (the last repeats), taken monthly at 1/12. The loader
	// leaves it unset or all zeros (new loans are not modeled); a non-zero
	// value is a Go hook only.
	Utilization Varying[[]float64]
	// MaxLoanPct stops new loans once the balance reaches this share of the
	// available value (a Go hook, with Utilization; the loader refuses it).
	MaxLoanPct Varying[float64]
	// ChargedRate is the annual effective rate charged on the balance: a
	// specified rate, or a tenor of InterestRates' scenario, which can vary
	// by policy (PolicyLoanTerms.ChargedRate is the policy's); a record's
	// loan_rate replaces it.
	ChargedRate Varying[scenarios.RateSource]
	// NoChargedRate is charged_rate left out: each policy is charged its
	// own loan_rate, 0% when it gives none, and ChargedRate is unused.
	NoChargedRate bool
	// ChargedByPolicyYear, when set, is the charged rate by policy year,
	// the last repeating, in place of ChargedRate: a Go hook only (the
	// loader reads charged_rate_by_policy_year's one rate into ChargedRate).
	ChargedByPolicyYear RepeatingVector
	// CreditedRate is the annual effective rate credited on the collateral
	// account, which can vary by policy; the zero Varying (no rules) when
	// the file leaves it out. CreditedByPolicyYear, when
	// set, is that rate by policy year, the last repeating, in its place: a
	// Go hook only, as ChargedByPolicyYear.
	CreditedRate         Varying[float64]
	CreditedByPolicyYear RepeatingVector
	// Type is LoanStandard (the loaned value moves to a collateral account)
	// or LoanParticipating (it stays in the earning accounts).
	Type string
	// LoanBasis is cash_value or account_value: the value new loans are a
	// share of, and the overloan test's.
	LoanBasis string
	// OverloanLapse lapses a policy, with its net cash value settled, when
	// the balance reaches the available value.
	OverloanLapse bool
	// RepayFromSurvival has an endowment's survival benefits repay the
	// balance, up to the benefit, the rest paid to the policyholder
	// (repay_from_survival_benefits); false pays them in full.
	RepayFromSurvival bool
	// CollateralFrom is which strategies an IUL's standard loans take their
	// collateral (the new loan and the capitalized interest swept to the
	// collateral account) from: ChargeFixedFirst, the fixed strategies
	// first, or ChargeProRata, every strategy in proportion to its value
	// after the month's deductions; "" (left out) follows the line's
	// indexed_universal_life.charge_source.
	CollateralFrom ChargeSource
	// InterestRates is the interest rate scenario file a ChargedRate with a
	// tenor reads, when the basis has no other (nil when none); Scenario its
	// scenario, numbered from 1.
	InterestRates *scenarios.InterestRates
	Scenario      int
}

// The policy loan switches' values; the first of each is the default.
var (
	LoanBasisValues = []string{LoanBasisCashValue, LoanBasisAccountValue}
	LoanTypeValues  = []string{LoanStandard, LoanParticipating}
	// LoanCollateralFromValues are collateral_from's values; it has no
	// default of its own (the line's charge_source).
	LoanCollateralFromValues = []string{string(ChargeFixedFirst), string(ChargeProRata)}
	// The hooks: one value each until the feature is built.
	LoanInterestValues          = []string{"capitalized"}
	LoanRepaymentValues         = []string{"none"}
	LoanDirectRecognitionValues = []string{"none"}
)

// Loan bases.
const (
	LoanBasisCashValue    = "cash_value"
	LoanBasisAccountValue = "account_value"
)

// Loan types.
const (
	// LoanStandard moves the loaned value into a collateral account
	// credited at credited_rate_on_collateral.
	LoanStandard = "standard"
	// LoanParticipating leaves the loaned value in the earning accounts
	// (the index strategies), credited at their rates: a balance only.
	LoanParticipating = "participating"
)

const loansKey = "policy_loans"

// PolicyLoanTerms is the block resolved for one policy.
type PolicyLoanTerms struct {
	Utilization RepeatingVector
	MaxLoanPct  float64
	ChargedRate scenarios.RateSource
	// NoChargedRate is PolicyLoans.NoChargedRate.
	NoChargedRate bool
	// ChargedByPolicyYear is PolicyLoans.ChargedByPolicyYear, in place of
	// ChargedRate; nil when left out.
	ChargedByPolicyYear RepeatingVector
	// Credited is the collateral's credited rate by policy year, the last
	// repeating (credited_rate_on_collateral is one rate); nil when left out.
	Credited          RepeatingVector
	LoanBasis         string
	OverloanLapse     bool
	RepayFromSurvival bool
	Type              string
	CollateralFrom    ChargeSource // "": the line's charge_source
}

// For resolves the block for one policy.
func (l *PolicyLoans) For(p Policy) (*PolicyLoanTerms, error) {
	u, err1 := l.Utilization.For(p)
	m, err2 := l.MaxLoanPct.For(p)
	credited, err3 := l.credited(p)
	charged, err4 := l.ChargedRate.For(p)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return nil, err
	}
	// A policy given no rate (a rule with no value, no table row) is charged
	// 0, which its record's own loan_rate replaces: never a stop (owner,
	// 2026-12-22).
	return &PolicyLoanTerms{Utilization: u, MaxLoanPct: m, ChargedRate: charged, NoChargedRate: l.NoChargedRateFor(p), ChargedByPolicyYear: l.ChargedByPolicyYear,
		Credited: credited, LoanBasis: l.LoanBasis, OverloanLapse: l.OverloanLapse, RepayFromSurvival: l.RepayFromSurvival, Type: l.Type, CollateralFrom: l.CollateralFrom}, nil
}

// NoChargedRateFor reports whether the block gives the policy no charged
// rate: charged_rate left out (a rule with no value is a rate of 0).
func (l *PolicyLoans) NoChargedRateFor(p Policy) bool {
	return l.NoChargedRate || l.ChargedRate.leftOutFor(p)
}

// credited is the policy's collateral credited rate by policy year, the
// last repeating: CreditedByPolicyYear, else credited_rate_on_collateral
// as one rate; nil when the basis has neither.
func (l *PolicyLoans) credited(p Policy) ([]float64, error) {
	switch {
	case len(l.CreditedByPolicyYear) > 0:
		return l.CreditedByPolicyYear, nil
	case l.CreditedRate.IsSet():
		r, err := l.CreditedRate.For(p)
		if err != nil {
			return nil, err
		}
		return []float64{r}, nil
	}
	return nil, nil
}

// HasCredited reports whether the collateral has a credited rate:
// credited_rate_on_collateral (or its by-policy-year form), or a Go
// hook's CreditedByPolicyYear.
func (l *PolicyLoans) HasCredited() bool {
	return len(l.CreditedByPolicyYear) > 0 || l.CreditedRate.IsSet() && !l.CreditedRate.leftOut()
}

// ReadsScenario reports whether the charged rate reads an interest rate
// scenario (for some policy).
func (l *PolicyLoans) ReadsScenario() bool { return l.scenarioTenor() != "" }

// scenarioTenor is the first tenor the charged rate reads; "" for none.
func (l *PolicyLoans) scenarioTenor() string {
	for _, r := range l.ChargedRate.Values() {
		if r.ReadsScenario() {
			return r.Tenor
		}
	}
	return ""
}

type policyLoansFile struct {
	Utilization       *Varying[[]float64]       `yaml:"utilization_by_policy_year" blank:"0" blankclass:"feature"`                                                                                                             // optional; absent or all zeros (no new loans)
	MaxLoanPct        *Varying[float64]         `yaml:"max_loan_pct_of_available" operator:"base" blank:"0.9" blankclass:"rate"`                                                                                               // refused (new loans only)
	Type              *string                   `yaml:"type"`                                                                                                                                                                  // optional; default standard
	ChargedRate       *Varying[flooredRateFile] `yaml:"charged_rate" form:"block" without:"floor"`                                                                                                                             // optional: left out, each record's loan_rate, else 0
	ChargedByYear     []float64                 `yaml:"charged_rate_by_policy_year" indexes:"policy_year" blank:"0" blankclass:"rate"`                                                                                         // or charged_rate; every value equal
	CreditedRate      *Varying[float64]         `yaml:"credited_rate_on_collateral" operator:"base" blank:"none" blankclass:"rate" blankhelp:"standard loans need a rate; a policy a table of rates has no row for runs at 0"` // optional (standard loans on account value products need it: no default when left out; a table runs a policy it has no row for at 0)
	CreditedByYear    []float64                 `yaml:"credited_rate_on_collateral_by_policy_year" indexes:"policy_year" blank:"0" blankclass:"rate"`                                                                          // or credited_rate_on_collateral; every value equal
	Interest          *string                   `yaml:"interest"`                                                                                                                                                              // optional; capitalized
	LoanBasis         *string                   `yaml:"loan_basis"`                                                                                                                                                            // optional; default cash_value
	CollateralFrom    *string                   `yaml:"collateral_from"`                                                                                                                                                       // optional (IUL); default the line's charge_source
	OverloanLapse     *yesNo                    `yaml:"overloan_lapse"`                                                                                                                                                        // optional; default true
	RepaySurvival     *yesNo                    `yaml:"repay_from_survival_benefits"`                                                                                                                                          // optional; default true
	Repayment         *string                   `yaml:"repayment"`                                                                                                                                                             // optional; none (a hook)
	AutomaticPremium  *yesNo                    `yaml:"automatic_premium_loan"`                                                                                                                                                // optional; false (a hook)
	DirectRecognition *string                   `yaml:"direct_recognition"`                                                                                                                                                    // optional; none (a hook)
}

// DefaultMaxLoanPct is max_loan_pct_of_available when left out (the Go
// hook's default; the loader refuses the key).
const DefaultMaxLoanPct = 0.9

// NoNewLoans is the refusal of the new-loan keys: a utilization above 0 and
// max_loan_pct_of_available.
const NoNewLoans = "new loans are not modeled: only balances at the valuation date are projected"

// ConstantLoanRates is the refusal of a by-policy-year loan rate whose
// values differ, followed by the one-rate key to give in its place.
const ConstantLoanRates = "loan rates are constant: give "

// noNewLoans checks a utilization by policy year is all zeros.
func noNewLoans(key string, u []float64) error {
	for _, x := range u {
		if x != 0 {
			return fmt.Errorf("%s: %s", key, NoNewLoans)
		}
	}
	return nil
}

// constantRate is a by-policy-year loan rate's one value, every value equal
// (an error naming key, and the one-rate key to give, otherwise).
func constantRate(key, give string, by []float64) (float64, error) {
	for _, x := range by[1:] {
		if x != by[0] {
			return 0, fmt.Errorf("%s: %s%s", key, ConstantLoanRates, give)
		}
	}
	return by[0], nil
}

// build checks the block; the interest scenario path is relative to the
// YAML file at base.
func (f *policyLoansFile) build(src *scenarioSource, base string) (*PolicyLoans, error) {
	const key = loansKey
	l := &PolicyLoans{MaxLoanPct: Flat(DefaultMaxLoanPct), LoanBasis: LoanBasisValues[0], OverloanLapse: true, RepayFromSurvival: true, Scenario: 1, Type: LoanTypeValues[0]}
	b := &block{key: key}
	if f.Utilization != nil {
		u := f.Utilization.Named(b.at("utilization_by_policy_year"))
		if errs := Check(&u, b.at("utilization_by_policy_year"), noNewLoans); len(errs) > 0 {
			b.add(errs[0]) // once, whichever rule borrows
		} else if u.ReadsInforce() { // what the column holds is known only at the run, where nothing reads it
			b.add(fmt.Errorf("%s: %s", b.at("utilization_by_policy_year"), NoNewLoans))
		}
	}
	if f.MaxLoanPct != nil {
		b.add(fmt.Errorf("%s: %s", b.at("max_loan_pct_of_available"), NoNewLoans))
	}
	// "None" values: an empty by-policy-year list is the key left out.
	if len(f.ChargedByYear) == 0 {
		f.ChargedByYear = nil
	}
	if len(f.CreditedByYear) == 0 {
		f.CreditedByYear = nil
	}
	switch {
	case f.ChargedRate != nil && f.ChargedByYear != nil:
		b.errorf("give charged_rate or charged_rate_by_policy_year, not both")
	case f.ChargedByYear != nil:
		r, err := constantRate(b.at("charged_rate_by_policy_year"), "charged_rate", f.ChargedByYear)
		b.add(err)
		if err == nil {
			l.ChargedRate = Flat(scenarios.RateSource{Rate: r, Scalar: 1}).Named(b.at("charged_rate"))
			b.add(yamlx.NonNegative(b.at("charged_rate_by_policy_year"), r))
		}
	case f.ChargedRate == nil:
		// Left out: each policy's own loan_rate, 0% when it gives none.
		l.NoChargedRate = true
	default:
		// One rate, rules, or read per policy (flooredrate.go); no floor.
		rates := buildFlooredRate(b, f.ChargedRate, "charged_rate", false, yamlx.NonNegative)
		var err error
		l.ChargedRate, err = mapVarying(rates, func(r FlooredRate) (scenarios.RateSource, error) { return r.Source, nil })
		b.add(err)
	}
	if f.CreditedRate != nil && f.CreditedByYear != nil {
		b.errorf("give credited_rate_on_collateral or credited_rate_on_collateral_by_policy_year, not both")
	}
	if f.CreditedRate != nil {
		l.CreditedRate = given(b, f.CreditedRate, "credited_rate_on_collateral")
		b.add(Check(&l.CreditedRate, b.at("credited_rate_on_collateral"), yamlx.AboveMinusOne)...)
	}
	if f.CreditedByYear != nil {
		k := b.at("credited_rate_on_collateral_by_policy_year")
		if r, err := constantRate(k, "credited_rate_on_collateral", f.CreditedByYear); err != nil {
			b.add(err)
		} else if err := yamlx.AboveMinusOne(k, r); err != nil {
			b.add(err)
		} else if f.CreditedRate == nil {
			l.CreditedRate = Flat(r)
		}
	}
	l.LoanBasis = choice(b, f.LoanBasis, "loan_basis", l.LoanBasis, LoanBasisValues...)
	l.Type = choice(b, f.Type, "type", l.Type, LoanTypeValues...)
	if l.Type == LoanParticipating && (f.CreditedRate != nil || f.CreditedByYear != nil) {
		b.errorf("participating loans take no credited_rate_on_collateral: the loaned value stays in the strategies")
	}
	if f.CollateralFrom != nil {
		l.CollateralFrom = ChargeSource(choice(b, f.CollateralFrom, "collateral_from", "", LoanCollateralFromValues...))
		if l.Type == LoanParticipating {
			b.errorf("participating loans take no collateral_from: the loaned value stays in the strategies, so no collateral is taken from them")
		}
	}
	// Keys whose other values are Go hooks only: anything but the values
	// given is not yet supported (an error, never a default).
	for _, h := range []struct {
		p      *string
		name   string
		values []string
		hook   string
	}{
		{f.Interest, "interest", LoanInterestValues, "loan interest paid in cash"},
		{f.Repayment, "repayment", LoanRepaymentValues, "loan repayment"},
		{f.DirectRecognition, "direct_recognition", LoanDirectRecognitionValues, "direct recognition of loans in dividends"},
	} {
		_, err := optionalChoice(h.p, b.at(h.name), "", h.values...)
		b.add(yamlx.Hint(err, h.hook+" is not yet supported"))
	}
	if f.AutomaticPremium != nil && bool(*f.AutomaticPremium) {
		b.addf("automatic_premium_loan: automatic premium loans are not yet supported; leave it out or set false")
	}
	if f.OverloanLapse != nil {
		l.OverloanLapse = bool(*f.OverloanLapse)
	}
	if f.RepaySurvival != nil {
		l.RepayFromSurvival = bool(*f.RepaySurvival)
	}
	l.InterestRates = loadInterestScenarios(src, &l.Scenario)
	if err := errors.Join(b.errs...); err != nil {
		return nil, err
	}
	switch rates := l.InterestRates; {
	case rates == nil:
	case l.Scenario > len(rates.Scenarios):
		return nil, fmt.Errorf("%s.scenario %d is not in %s (it has %d)", key, l.Scenario, rates.LayoutFile, len(rates.Scenarios))
	default:
		for _, r := range l.ChargedRate.Values() {
			if !r.ReadsScenario() {
				continue
			}
			if _, err := scenarios.TenorIndex(rates.Tenors, r.Tenor); err != nil {
				return nil, fmt.Errorf("%s.charged_rate: tenor %s is not in %s", key, r.Tenor, rates.LayoutFile)
			}
		}
	}
	return l, nil
}

// ReadPolicyLoans reads a document holding a policy_loans block (as YAML
// text) through the loader's checks, with no scenario file: the GUI's
// read-back puts the block in words from what it builds.
func ReadPolicyLoans(raw []byte) (*PolicyLoans, error) {
	var doc struct {
		PolicyLoans *policyLoansFile `yaml:"policy_loans"`
	}
	if err := yamlx.Decode(raw, &doc); err != nil {
		return nil, err
	}
	if doc.PolicyLoans == nil {
		doc.PolicyLoans = &policyLoansFile{}
	}
	return doc.PolicyLoans.build(nil, "")
}
