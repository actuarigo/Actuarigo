package projection

// Policy loans: each policy's balance at the valuation date (the in-force
// loan_balance) accrues at the charged rate, interest capitalized, and is
// never repaid. No new loans are taken from YAML (the loader refuses a
// utilization above 0): the new-loan model below (utilization, the maximum)
// is a Go hook, set in code only. The balance is settled when the policy leaves: the death
// benefit, cash value or maturity value is paid net of it. Products
// whole_life, preneed, endowment (traditional: this file, called once from
// projectTraditional) and ul, iul, iswl (account value products: the loan
// block of accountvalue.go, set up here) take a policy_loans block
// (assumptions/loans.go).
//
// Per policy, each month at the contract's loan step (the monthiversary for
// UL, IUL and ISWL, otherwise the run's cash_flow_timing τ):
//   - The balance accrues at the charged rate: the record's loan_rate, else
//     the basis' charged_rate (a specified rate, or a scenario tenor ×
//     scalar + spread), else 0. Loan rates are constant: the loader reads a
//     by-policy-year rate only when its values are equal, as the one rate
//     (a rate by policy year, ChargedByPolicyYear, is a Go hook).
//   - The available value is the policy's loanable value: the cash value
//     (loan_basis cash_value; on an account value product, the account
//     value less the surrender charge, as the cash value module pays it) or
//     the account value (loan_basis account_value, account value products
//     only), with a participating policy's paid-up additions' (or attached
//     bonuses') cash value and dividend accumulations, and an ISWL's
//     increased sum assured's cash value.
//   - Overloan: when the accrued balance has reached the value the test
//     reads, and overloan_lapse is true (the default), every policy that
//     does not die that month lapses as a surrender, settled against its
//     cash value (below). On a UL or IUL with the net cash value lapse
//     trigger and a grace period, the overloaned policy is in default
//     instead (its net cash value is at most 0): it stays in force through
//     the grace period, charged as in any month, and lapses at its end.
//     The test reads the available value on a traditional policy; on an account value product it reads the gross
//     value (LoanModel.Gross): the account value at the loan step, before surrender
//     charges, a guarantee deficit, an MVA and a low cash value factor
//     (with an ISWL's increased sum assured's cash value), so that none of
//     those alone lapses the policy. A secondary guarantee does not hold an
//     overloaned policy, whatever its loans setting (which says only what
//     the balance does to the guarantee's own test): the overloan lapse
//     ends it, as above. In a grace period the balance accrues on, with no
//     new loan.
//   - Otherwise the new loan is utilization(policy year) / 12 × available,
//     capped so the balance stays at most max_loan_pct_of_available ×
//     available.
//   - Every policy leaving (death, surrender, maturity, the end of cover, an
//     overloan lapse) settles the balance accrued to τ: the benefit columns
//     (DeathBenefits, Surrenders, Maturities) stay gross, and
//     LoanFlows.Netting is the balance the company recovers by paying that
//     much less, at most the benefit each policy is paid (with a
//     participating policy's additions, accumulations and terminal
//     dividend; an overloaned one's accumulations so go to the loan before
//     its cash value). The balance beyond the benefit is written off
//     (LoanFlows.WriteOff): closed with no cash. Reinsurance cedes the gross
//     benefits (the reinsurer is not party to the loan), never the
//     write-off.
//   - An endowment's survival benefit repays the balance of the policies
//     staying, up to the benefit, at the month-end with its interest
//     (repay_from_survival_benefits, the default): the repayment is in
//     Netting and the policyholder is paid the rest. With false the benefit
//     is paid in full and the balance stays.
//   - After the loan step the balance accrues to τ for the policies leaving
//     and to the month-end for the policies staying.
//
// Account value products also move each new loan from the earning accounts
// into a collateral account credited at credited_rate_on_collateral (or
// credited_rate_on_collateral_by_policy_year, by policy year) (see Policy
// loans in accountvalue.go): a standard loan. At the loan step they also
// sweep into it the collateral's shortfall below the balance (the interest
// charged beyond the interest credited), as far as the earning accounts
// hold it. The collateral equals the balance at the loan step while the
// earning accounts cover it. A participating loan (policy_loans.type
// participating, account value products only) has no
// collateral account: a new loan is a balance only, and the loaned value
// stays in the earning accounts (every strategy), credited at their rates;
// its net cost is the charged rate less those credits. Everything else
// (the available value, the maximum, overloan, netting at exit) is a
// standard loan's, and collateral_value_eom stays 0. The account value, death benefit, net
// amount at risk, COI and cash value are all gross of the loan; the opening
// account_value includes the collateral (loan_balance of it), as admin
// systems report it. A UL secondary guarantee's test sees the balance at
// the loan step (GuaranteeState.Debt), and its loans key says what it does with it
// (ulsg.go).
//
// Traditional products have no collateral account: the reserve basis and
// the cash values are unchanged, and the loaned part of the cash value is
// the balance itself (LoanFlows.CollateralValue). A policy electing
// extended term converts its balance: its cover is bought with the cash
// value less the balance (the net cash value), and the balance is closed
// (LoanFlows.PaidUpConversion, no cash). Dividends are unchanged by loans (direct recognition is a hook).
//
// Company cash flows: a new loan is outgo and the netting is income
// (CashFlows.Net), at the surrender timing; capitalized interest and the
// write-off are not cash. The reserve methods are gross of the loan, except pv_cash_flows,
// which values the future loan flows with the rest (LoanFlows.InReserve);
// the statements carry the loan as an offset to the reserve or as an asset
// (financials/statements.go).
//
// Not modeled: repayments, interest paid in cash, automatic premium loans,
// direct recognition, overloan protection riders, the collateral interest
// bonus on participating loans, tax on loans.

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// LoanTerms are a policy's loan at the valuation date: the in-force fields
// loan_balance and loan_rate.
type LoanTerms struct {
	// Balance is the loan balance per policy, interest capitalized. On an
	// account value product (ul, iul, iswl) the collateral is inside the
	// account value.
	Balance float64
	// Rate is the annual effective rate charged on this contract's loan;
	// nil means the basis' policy_loans.charged_rate, 0 when that is left
	// out too.
	Rate *float64
	// Collateral is a standard loan's collateral per policy on an account
	// value product (loan_collateral, a rolled snapshot's record, VB01_4d):
	// its collateral account's opening value; nil means the balance.
	Collateral *float64
}

// loanCollateral names the collateral account of an account value
// product with policy loans.
const loanCollateral = "loan collateral"

// LoanFlows are a line's policy loan columns, all policies, one value per
// projection month; nil on CashFlows for a line without a policy_loans
// block. Balance roll-forward:
//
//	BalanceEOM = BalanceBOM + NewLoans + InterestAccrued − Netting − WriteOff − PaidUpConversion
type LoanFlows struct {
	BalanceBOM      []float64 // the balance at the start of the month
	NewLoans        []float64 // taken at τ: cash out
	InterestAccrued []float64 // charged over the month, capitalized: not cash
	// Netting is the balance settled by the policies leaving at τ, recovered
	// by paying their benefits net of it, at most each one's benefit: cash
	// in. With repay_from_survival_benefits it also holds the balance a
	// survival benefit repays.
	Netting []float64
	// WriteOff is the balance of the policies leaving beyond the benefit it
	// settles against: closed with no cash (a memo, not in Net).
	WriteOff []float64
	// OverloanLapses are the policies lapsing overloaned (inside Lapses and,
	// at their gross cash value, Surrenders).
	OverloanLapses []float64
	// CollateralValue is the loaned part of the account value at the
	// month-end (the collateral account), or of the cash value (the balance,
	// for traditional products); CollateralInterest is credited on it over
	// the month.
	CollateralValue    []float64
	CollateralInterest []float64
	BalanceEOM         []float64 // the balance at the month-end
	// PaidUpConversion is the balance closed against the cover of policies
	// electing extended term (traditional products): not cash.
	PaidUpConversion []float64
	// InReserve reports whether the line's reserve method values the loan
	// flows (pv_cash_flows), so that its reserve is already net of the loan.
	InReserve bool
	// PVNewLoans, PVNetting and PVWriteOff are discounted to the projection
	// start at the surrender timing; OpeningBalance is the balance at the
	// valuation date.
	PVNewLoans, PVNetting, PVWriteOff, OpeningBalance float64
}

// loanFlowCols are LoanFlows' monthly columns.
var loanFlowCols = colSet[LoanFlows]{
	{"BalanceBOM", func(l *LoanFlows) *[]float64 { return &l.BalanceBOM }, nil},
	{"NewLoans", func(l *LoanFlows) *[]float64 { return &l.NewLoans }, nil},
	{"InterestAccrued", func(l *LoanFlows) *[]float64 { return &l.InterestAccrued }, nil},
	{"Netting", func(l *LoanFlows) *[]float64 { return &l.Netting }, nil},
	{"WriteOff", func(l *LoanFlows) *[]float64 { return &l.WriteOff }, nil},
	{"OverloanLapses", func(l *LoanFlows) *[]float64 { return &l.OverloanLapses }, nil},
	{"CollateralValue", func(l *LoanFlows) *[]float64 { return &l.CollateralValue }, nil},
	{"CollateralInterest", func(l *LoanFlows) *[]float64 { return &l.CollateralInterest }, nil},
	{"BalanceEOM", func(l *LoanFlows) *[]float64 { return &l.BalanceEOM }, nil},
	{"PaidUpConversion", func(l *LoanFlows) *[]float64 { return &l.PaidUpConversion }, nil},
}

func (f *LoanFlows) clone() *LoanFlows { return cloneFlows(f, loanFlowCols) }

// loanFlowsFor returns cf's loan columns, cleared, for a policy of a line
// with policy loans.
func (e *Engine) loanFlowsFor(cf *CashFlows) *LoanFlows {
	l := reuse(&cf.Loans, e.n, loanFlowCols)
	loanFlowCols.clear(l)
	l.PVNewLoans, l.PVNetting, l.PVWriteOff, l.OpeningBalance = 0, 0, 0, 0
	l.InReserve = false
	if v, ok := e.reserves.(interface{ ValuesLoans() bool }); ok {
		l.InReserve = v.ValuesLoans()
	}
	return l
}

// finishLoanFlows sets the PVs and the opening balance, once the columns
// and the timing are written.
func (f *LoanFlows) finish(cf *CashFlows, opening float64) {
	d := cf.discountAt(cf.Timing.Surrenders)
	for t := range f.NewLoans {
		f.PVNewLoans += f.NewLoans[t] * d[t]
		f.PVNetting += f.Netting[t] * d[t]
		f.PVWriteOff += f.WriteOff[t] * d[t]
	}
	f.OpeningBalance = opening
}

// loanCash is month t's loan cash flow, the netting less the new loans; 0
// for a line without loans.
func (c *CashFlows) loanCash(t int) float64 {
	if c.Loans == nil {
		return 0
	}
	return c.Loans.Netting[t] - c.Loans.NewLoans[t]
}

// checkLoanRecord checks a record's loan fields against the line's basis.
func checkLoanRecord(mp *ModelPoint, pl *assumptions.PolicyLoanTerms) error {
	l := &mp.Loans
	if pl == nil && (l.Balance != 0 || l.Rate != nil) {
		return fmt.Errorf("%s: loan_balance and loan_rate are for a line whose basis has a policy_loans block; this one has none", mp.ID)
	}
	if pl == nil && l.Collateral != nil {
		return fmt.Errorf("%s: loan_collateral is for a line whose basis has a policy_loans block; this one has none", mp.ID)
	}
	if err := yamlx.NonNegative(mp.ID+": loan_balance", l.Balance); err != nil {
		return err
	}
	if c := l.Collateral; c != nil {
		if err := yamlx.NonNegative(mp.ID+": loan_collateral", *c); err != nil {
			return err
		}
		if pl.Type == assumptions.LoanParticipating {
			return fmt.Errorf("%s: loan_collateral is for a standard loan, and this line's policy_loans are participating (no collateral account)", mp.ID)
		}
	}
	if l.Rate != nil {
		return yamlx.NonNegative(mp.ID+": loan_rate", *l.Rate)
	}
	return nil
}

// checkLoanBasis checks a line's policy_loans block against its product,
// for what the loader and the feature table cannot: an account value
// product's standard loans need the collateral rate (only those take it:
// blockLoanCollateral; a participating loan has none), and only they have
// an account value basis and participating loans.
func checkLoanBasis(product string, pl *assumptions.PolicyLoans) error {
	if pl == nil {
		return nil
	}
	var errs []error
	av := productTakesAccountValue(product)
	participating := pl.Type == assumptions.LoanParticipating
	errs = append(errs, CheckLoanCollateral(product, pl))
	if !av && pl.LoanBasis == assumptions.LoanBasisAccountValue {
		errs = append(errs, fmt.Errorf("product %s has no account value: policy_loans.loan_basis must be cash_value", product))
	}
	if !av && participating {
		errs = append(errs, fmt.Errorf("product %s has no account value for the loaned value to stay in: policy_loans.type must be standard", product))
	}
	return errors.Join(errs...)
}

// MissingCollateralError is checkLoanBasis' refusal of standard loans on
// an account value product whose policy_loans block gives no collateral
// rate: the rate has no default (the GUI refuses a save that would leave
// it out, internal/gui/loancollateral.go).
type MissingCollateralError struct{ Product string }

func (e *MissingCollateralError) Error() string {
	return fmt.Sprintf("product %s needs policy_loans.credited_rate_on_collateral (the rate the collateral account is credited)", e.Product)
}

// CheckLoanCollateral is checkLoanBasis' collateral check: a
// *MissingCollateralError when product takes an account value, its loans
// are standard and pl gives no collateral rate; nil otherwise (no block,
// participating loans, a product without an account value, a rate given).
func CheckLoanCollateral(product string, pl *assumptions.PolicyLoans) error {
	if pl == nil || !productTakesAccountValue(product) || pl.Type == assumptions.LoanParticipating || pl.HasCredited() {
		return nil
	}
	return &MissingCollateralError{Product: product}
}

// chargedRates is the annual rate charged on a policy's loan by projection
// month: the record's loan_rate, else the basis' charged_rate, or the Go
// hook's ChargedByPolicyYear at each month's policy year; 0 when all are
// left out.
func (e *Engine) chargedRates(mp *ModelPoint, pl *assumptions.PolicyLoanTerms) ([]float64, error) {
	if r := mp.Loans.Rate; r != nil {
		out := make([]float64, e.n)
		for t := range out {
			out[t] = *r
		}
		return out, nil
	}
	if pl.NoChargedRate && pl.ChargedByPolicyYear == nil {
		return make([]float64, e.n), nil
	}
	if by := pl.ChargedByPolicyYear; by != nil {
		out := make([]float64, e.n)
		for t := range out {
			out[t] = by.At((mp.DurationMonths+t)/12 + 1)
		}
		return out, nil
	}
	rates, _ := e.basis.InterestScenarios()
	path, err := pl.ChargedRate.Path(rates, e.Scenario(), e.n)
	if err != nil {
		return nil, fmt.Errorf("%s: policy_loans.charged_rate: %w", mp.ID, err)
	}
	for t, r := range path {
		if !(r >= 0) || math.IsInf(r, 1) { // yamlx.NonNegative's test, before building its key: this runs every month
			return nil, yamlx.NonNegative(fmt.Sprintf("%s: policy_loans.charged_rate in month %d", mp.ID, t+1), r)
		}
	}
	return path, nil
}

// NoRepaymentLoans is the LoanModel the YAML builds: utilization as a share
// of the available value by policy year, up to a maximum share, no
// repayments.
type NoRepaymentLoans struct {
	dur0        int                         // policy month at the projection start
	charged     []float64                   // by projection month
	credited    assumptions.RepeatingVector // by policy year, the last repeating; nil for none (participating)
	utilization assumptions.RepeatingVector // annual, by policy year
	max         float64
	overloan    bool
	available   func(policyMonth int, av float64) float64
	// more is the loanable value outside the account value, per policy at
	// τ (an ISWL's increased sum assured's cash value); nil for none.
	more func(policyMonth int) float64
}

func (l *NoRepaymentLoans) Available(policyMonth int, av float64) float64 {
	if l.more == nil {
		return l.available(policyMonth, av)
	}
	return l.available(policyMonth, av) + l.more(policyMonth)
}

// Gross is the account value with the loanable value outside it: the value
// before surrender charges, an MVA and a low cash value factor.
func (l *NoRepaymentLoans) Gross(policyMonth int, av float64) float64 {
	if l.more == nil {
		return av
	}
	return av + l.more(policyMonth)
}

// SetMore sets the loanable value outside the account value, per policy at
// τ of each policy month (an ISWL's increased sum assured's cash value).
func (l *NoRepaymentLoans) SetMore(more func(policyMonth int) float64) { l.more = more }

func (l *NoRepaymentLoans) Utilization(policyMonth int, available, balance float64) float64 {
	u := l.utilization.At(policyMonth/12+1) / 12 * available
	return math.Max(math.Min(u, l.max*available-balance), 0)
}

func (l *NoRepaymentLoans) ChargedRate(policyMonth int) float64 {
	t := min(max(policyMonth-l.dur0, 0), len(l.charged)-1)
	return l.charged[t]
}

func (l *NoRepaymentLoans) CreditedRate(policyMonth int) float64 {
	if len(l.credited) == 0 {
		return 0
	}
	return l.credited.At(policyMonth/12 + 1)
}

func (l *NoRepaymentLoans) Repayment(int, float64) float64 { return 0 }

func (l *NoRepaymentLoans) OverloanLapse() bool { return l.overloan }

// pointCashValue is a cash value per policy at τ of policy month dur, from
// the account value then, for the cash values that are a function of it
// alone: the loan's available value inside the roll-forward.
func pointCashValue(cv CashValue, issueAge, dur int, av float64) (float64, error) {
	policyYear := dur/12 + 1
	switch c := cv.(type) {
	case SurrenderValue:
		if len(c.Accounts) == 0 {
			return av * (1 - c.SurrenderCharge.At(policyYear)*(1-c.FreeWithdrawal)), nil
		}
	case SurrenderChargePer1000:
		// The charge the cash value paid takes: graded monthly with
		// surrender_charge_grading monthly (F-17), none after the table's
		// last year.
		return math.Max(av-c.charge(issueAge, dur), 0), nil
	case ScaledWhilePaying:
		v, err := pointCashValue(c.Of, issueAge, dur, av)
		if dur < c.PayMonths {
			v *= c.Factor
		}
		return v, err
	}
	return 0, fmt.Errorf("policy_loans.loan_basis cash_value needs a cash value the loan can read from the account value alone (%s is not one); use loan_basis account_value", cv.Name())
}

// setAVLoans sets up policy loans on an account value contract's bases:
// the loan model, and, for a standard loan, the collateral account, opening
// at loan_collateral (default loan_balance), taken out of the earning accounts' opening
// values (values, by account name, changed in place) in proportion. A
// participating loan has no collateral account: the earning accounts keep
// the loaned value. Either debt can also be secured by more (the ISWL
// additions' opening cash value), but collateral comes only from the
// earning accounts. A no-op without a policy_loans block.
func (e *Engine) setAVLoans(mp *ModelPoint, pl *assumptions.PolicyLoanTerms, avb *AccountValueBasis, cvb CashValueBasis, values map[string]float64, more float64) error {
	if err := checkLoanRecord(mp, pl); err != nil || pl == nil {
		return err
	}
	participating := pl.Type == assumptions.LoanParticipating
	if pl.Credited == nil && !participating {
		return fmt.Errorf("%s: product %s needs policy_loans.credited_rate_on_collateral", mp.ID, e.cfg.Product)
	}
	charged, err := e.chargedRates(mp, pl)
	if err != nil {
		return err
	}
	l := &NoRepaymentLoans{dur0: mp.DurationMonths, charged: charged, credited: pl.Credited, utilization: pl.Utilization,
		max: pl.MaxLoanPct, overloan: pl.OverloanLapse, available: func(_ int, av float64) float64 { return av }}
	if pl.LoanBasis == assumptions.LoanBasisCashValue {
		paid, age := cvb.Paid, mp.IssueAge
		if _, err := pointCashValue(paid, age, mp.DurationMonths, 0); err != nil {
			return fmt.Errorf("%s: %w", mp.ID, err)
		}
		l.available = func(dur int, av float64) float64 {
			v, _ := pointCashValue(paid, age, dur, av)
			return v
		}
	}
	avb.Loans = l
	if !participating {
		avb.Accounts = append(avb.Accounts, Account{Name: loanCollateral, Kind: CollateralAccount, Crediting: FixedRate{ByPolicyYear: pl.Credited}})
	}
	earning := 0.0
	for _, a := range avb.Accounts {
		if a.Kind != ShadowAccount && a.Kind != CollateralAccount {
			earning += values[a.Name]
		}
	}
	b := mp.Loans.Balance
	if participating || mp.Loans.Collateral != nil {
		if limit := earning + more; b > limit*(1+1e-12) {
			if more > 0 {
				return fmt.Errorf("%s: loan_balance %v is more than the account value %v and the paid-up additions' cash value %v", mp.ID, b, earning, more)
			}
			return fmt.Errorf("%s: loan_balance %v is more than the account value %v", mp.ID, b, earning)
		}
		if participating {
			return nil
		}
	} else if b > earning*(1+1e-12) {
		return fmt.Errorf("%s: loan_balance %v is more than the account value %v (which includes the loan's collateral)", mp.ID, b, earning)
	}
	if c := mp.Loans.Collateral; c != nil { // the collateral account apart from the balance (loan_collateral)
		if b = *c; b > earning*(1+1e-12) {
			return fmt.Errorf("%s: loan_collateral %v is more than the account value %v (which includes it)", mp.ID, b, earning)
		}
	}
	if b > 0 {
		for _, a := range avb.Accounts {
			if a.Kind != ShadowAccount && a.Kind != CollateralAccount {
				if b == earning { // the whole opening value is collateral
					values[a.Name] = 0
				} else {
					values[a.Name] -= b * values[a.Name] / earning
				}
			}
		}
	}
	values[loanCollateral] = b
	return nil
}

// writeAVLoans writes an account value contract's loan columns from its
// projection, once cf's timing, death benefit and cash value per policy are
// set. A no-op without policy loans. Netting is capped at the amount paid
// at each exit (avNetting).
func (e *Engine) writeAVLoans(cf *CashFlows, f *AccountValueFlows, mp *ModelPoint, pl *assumptions.PolicyLoanTerms) {
	if pl == nil {
		return
	}
	opening := mp.PolicyCount * mp.Loans.Balance
	out := e.loanFlowsFor(cf)
	copy(out.BalanceBOM, f.LoanBalanceBOM)
	copy(out.NewLoans, f.NewLoans)
	copy(out.InterestAccrued, f.LoanInterestCharged)
	for t := range out.Netting {
		out.Netting[t], out.WriteOff[t] = avNetting(cf, f, t)
	}
	copy(out.OverloanLapses, f.OverloanLapses)
	copy(out.BalanceEOM, f.LoanBalance)
	if a, ok := f.Account(loanCollateral); ok {
		copy(out.CollateralValue, a.AVEnd)
		copy(out.CollateralInterest, a.Interest)
	}
	out.finish(cf, opening)
}

// avNetting is month t's netting and write-off of an account value
// contract: each policy leaving at τ settles the balance then (a per
// policy, the module's netting over the policies leaving: with a balance,
// none lapses with nothing paid) against what it is paid, the netting at
// most that: a death the death benefit (cf.DeathBenefit), a surrender,
// overloaned or not, the cash value (cf.CashValue: the product's, with an
// ISWL's increased sum assured), an annuitization the account value at τ,
// a maturity what it is paid (MaturityAV: the account value at τ with an
// indexed account's term credit). The rest of the balance is written off.
// When every benefit covers the balance the netting is the module's, as it
// is.
func avNetting(cf *CashFlows, f *AccountValueFlows, t int) (netting, writeOff float64) {
	netting = f.LoanNetting[t]
	leaving := f.Deaths[t] + f.Surrenders[t] + f.Annuitizations[t] + f.Maturities[t]
	if !(netting > 0) || !(leaving > 0) {
		return netting, 0
	}
	a := netting / leaving
	type exit struct{ n, paid float64 }
	matured := 0.0 // per policy maturing: the account value at τ with any term credit
	if f.Maturities[t] > 0 {
		matured = f.Total.MaturityAV[t] / f.Maturities[t]
	}
	exits := [...]exit{{f.Deaths[t], cf.DeathBenefit[t]}, {f.Surrenders[t], cf.CashValue[t]},
		{f.Annuitizations[t], f.Total.AVAtTiming[t]}, {f.Maturities[t], matured}}
	short := false
	for _, x := range exits {
		short = short || (x.n > 0 && x.paid < a)
	}
	if !short {
		return netting, 0
	}
	settled := 0.0
	for _, x := range exits {
		settled += x.n * math.Min(a, math.Max(x.paid, 0))
	}
	settled = math.Min(settled, netting) // never a negative write-off from rounding
	return settled, netting - settled
}

// tradLoans is a traditional policy's loan, per policy of the original
// (premium-paying or paid) policies; nil without policy loans, and every
// method then leaves the projection as it is.
type tradLoans struct {
	tau, max    float64
	utilization assumptions.RepeatingVector
	charged     []float64 // by projection month
	overloan    bool
	repaySB     bool // survival benefits repay the balance (repay_from_survival_benefits)
	dur0        int
	cashValues  []float64 // per policy, 0 = valuation date, t+1 = end of month t
	startValues []float64 // per policy just after the start of month t (cashValuesStart, traditional.go)
	out         *LoanFlows

	loan                float64 // per policy, start of the month
	accrued, atTau, end float64 // per policy: before the new loan at τ, after it, at the month-end
	newLoan             float64
	overloaned          bool
	// res is an accelerated CI rider's residual group's balance in total
	// (the group is not in the original policies), at the start of the
	// month, and resTau the same accrued to τ: the part of the claimants'
	// balances their claims do not settle, carried on with them.
	res, resTau float64
}

// newTraditionalLoans sets up a traditional policy's loan; nil without a
// policy_loans block. An opening balance above the opening cash value (with
// a participating policy's paid-up additions' cash value and
// accumulations, par), a policy already overloaned at the valuation date,
// is an error. max_loan_pct limits new loans only: a balance between it and
// the cash value (grown past it by capitalized interest) loads, and takes
// no new loan while it is at or above the loanable value (month).
func (e *Engine) newTraditionalLoans(mp *ModelPoint, pl *assumptions.PolicyLoanTerms, cashValues, startValues []float64, par *parPolicy, cf *CashFlows) (*tradLoans, error) {
	if pl == nil {
		return nil, nil
	}
	if cashValues == nil {
		return nil, fmt.Errorf("%s: policy loans are a share of the cash value, and the line has none (give cash_values or a nonforfeiture basis)", mp.ID)
	}
	opening := cashValues[0]
	if par != nil {
		opening += par.openingCashValue(mp.DurationMonths)
	}
	if mp.Loans.Balance > opening {
		return nil, fieldErr(fmt.Errorf("%s: loan_balance %v is above the opening cash value %v: the policy is overloaned at the valuation date",
			mp.ID, mp.Loans.Balance, opening), "loan_balance")
	}
	charged, err := e.chargedRates(mp, pl)
	if err != nil {
		return nil, err
	}
	l := &tradLoans{tau: e.tau, max: pl.MaxLoanPct, utilization: pl.Utilization, charged: charged, overloan: pl.OverloanLapse,
		repaySB: pl.RepayFromSurvival, dur0: mp.DurationMonths, cashValues: cashValues, startValues: startValues, out: e.loanFlowsFor(cf), loan: mp.Loans.Balance}
	l.out.OpeningBalance = mp.PolicyCount * mp.Loans.Balance
	return l, nil
}

// month accrues the balance to τ of month t, and takes the month's new
// loan, or finds the policy overloaned; it returns the month's lapse rate:
// 1 when overloaned (every policy that does not die lapses), else wm.
// A maturing endowment matures instead, and takes no new loan. The policy
// is overloaned when the balance reaches what a lapse would be paid:
// lapseValue, the value the month's cash lapses take (after a premium due,
// or before it under before_premium), with a participating policy's (par,
// nil for none) paid-up additions' (or attached bonuses') cash value and
// accumulations. The new loan is a share of the available value: the cash
// value at τ, blended from the start of the month before its premium, with
// the same participating values.
func (l *tradLoans) month(t int, wm float64, maturing bool, lapseValue float64, par *parPolicy) float64 {
	if l == nil {
		return wm
	}
	ch := l.charged[t]
	l.accrued = l.loan * math.Pow(1+ch, l.tau/12)
	l.resTau = l.res * math.Pow(1+ch, l.tau/12)
	loanable := par.loanable(t, l.dur0+t)
	avail := (1-l.tau)*l.startValues[t] + l.tau*l.cashValues[t+1] + loanable
	l.overloaned = l.overloan && !maturing && l.accrued > 0 && l.accrued >= lapseValue+loanable
	l.newLoan = 0
	if !l.overloaned && !maturing {
		u := l.utilization.At((l.dur0+t)/12+1) / 12 * avail
		l.newLoan = math.Max(math.Min(u, l.max*avail-l.accrued), 0)
	}
	l.atTau = l.accrued + l.newLoan
	l.end = l.atTau * math.Pow(1+ch, (1-l.tau)/12)
	if l.overloaned {
		return 1
	}
	return wm
}

// endBalance is the balance per policy at the month-end, which a policy
// electing extended term converts: it buys its cover with the cash value
// less the balance.
func (l *tradLoans) endBalance() float64 {
	if l == nil {
		return 0
	}
	return l.end
}

// tradExits are a traditional policy's month for its loan: the policies
// in force at the start of the month and at its end (after deaths, lapses,
// maturities and expiries), those electing extended term, and the lapses (of them overloaned); then, for the netting floor,
// the deaths, cash lapses, accelerated CI claimants and policies whose
// cover ends (expiry or maturity) with what each is paid, and the survival
// benefit per policy paid to the policies staying (0 for none).
//
// The residual group of an accelerated CI rider (residual_death_benefit):
// carry says the claimants' unsettled balance goes on with them (else it
// is written off); resLives the group at the start of the month, resDeaths
// its deaths and resDeath what each is paid, resJoined the claimants
// joining it, resEnded those whose cover ends with it and resEnd what each
// is paid then, and resSurvival the survival benefit each member staying
// is paid.
type tradExits struct {
	lives, stay, elect, lapses           float64
	deaths, cashLapses, claimants, ended float64
	death, lapse, claim, end             float64
	survivalPaid                         float64

	carry                          bool
	resLives, resDeaths, resJoined float64
	resEnded, resDeath, resEnd     float64
	// resSurvival is the survival benefit each member of the residual group
	// staying is paid at the month-end (its residual share of the base's).
	resSurvival float64
}

// monthEnd writes month t's loan columns. The policies leaving settle the
// balance at τ against what each is paid, at most that: a death, a cash
// lapse (overloaned or not), an accelerated CI claim and the end of cover
// against their benefits, a shock lapse in full; the rest is written off,
// but the claimants' with a residual death benefit, which goes on as the
// residual group's balance (residual). With repay_from_survival_benefits a
// survival benefit repays the balance of the policies staying, up to the
// benefit: the base's, and the residual group's members' from what each is
// paid on the residual face.
func (l *tradLoans) monthEnd(t int, x *tradExits) {
	if l == nil {
		return
	}
	o := l.out
	o.BalanceBOM[t] = x.lives*l.loan + l.res
	o.NewLoans[t] = x.lives * l.newLoan
	o.InterestAccrued[t] = x.lives*(l.accrued-l.loan) + (x.stay+x.elect)*(l.end-l.atTau)
	var excess float64
	o.Netting[t], o.WriteOff[t], excess = l.netting(x)
	if !x.carry {
		o.WriteOff[t] += excess
		excess = 0
	}
	resNet, resOff, resInterest := l.residual(t, x, excess, l.repaySB)
	o.Netting[t] += resNet
	o.WriteOff[t] += resOff
	o.InterestAccrued[t] += resInterest
	o.PaidUpConversion[t] = x.elect * l.end
	if l.overloaned {
		o.OverloanLapses[t] = x.lapses
	}
	if l.repaySB && x.survivalPaid > 0 && x.stay > 0 {
		repaid := math.Min(l.end, x.survivalPaid)
		o.Netting[t] += x.stay * repaid
		l.end -= repaid
	}
	stay := x.stay
	l.loan = l.end
	if stay <= 0 {
		l.loan = 0
	}
	o.BalanceEOM[t] = stay*l.loan + l.res
	o.CollateralValue[t], o.CollateralInterest[t] = o.BalanceEOM[t], o.InterestAccrued[t] // the loaned part of the cash value is the balance
}

// residual rolls the residual group's balance through month t, with
// excess, the claimants' balance their claims did not settle, joining it
// at τ: the group's deaths, then those whose cover ends, each settle their
// share of the balance at τ against what each is paid, at most that, the
// rest written off; what is left grows to the month-end, where, with
// repaySB, the survival benefit each member staying is paid repays its
// share, up to the benefit. It returns the netting, the write-off and the
// interest accrued.
func (l *tradLoans) residual(t int, x *tradExits, excess float64, repaySB bool) (netting, writeOff, interest float64) {
	if l.res == 0 && excess == 0 {
		return 0, 0, 0
	}
	settle := func(n, per, paid float64) {
		net := n * math.Min(per, math.Max(paid, 0))
		netting += net
		writeOff += math.Max(n*per-net, 0) // never a negative write-off from rounding (arm64 fuses n*per - net)
	}
	pool, members := l.resTau, x.resLives
	interest = l.resTau - l.res
	if members > 0 && x.resDeaths > 0 {
		per := pool / members
		settle(x.resDeaths, per, x.resDeath)
		pool -= x.resDeaths * per
	}
	pool += excess
	members += x.resJoined - x.resDeaths
	if members > 0 && x.resEnded > 0 {
		per := pool / members
		settle(x.resEnded, per, x.resEnd)
		pool -= x.resEnded * per
	}
	if !(members-x.resEnded > 0) {
		pool = 0
	}
	l.res = pool * math.Pow(1+l.charged[t], (1-l.tau)/12)
	interest += l.res - pool
	if staying := members - x.resEnded; repaySB && x.resSurvival > 0 && staying > 0 && l.res > 0 {
		repaid := staying * math.Min(l.res/staying, x.resSurvival)
		netting += repaid
		l.res -= repaid
	}
	return netting, writeOff, interest
}

// loanMonthEnd is the policy loan's month-end (tradLoans.monthEnd), on the
// month's exits x with the base's death benefit and lapse value per
// policy: it adds a participating policy's values on exit, and what a
// policy whose cover ends is paid (an endowment's maturity, a maturity
// age's face, the premiums back at expiry, ropAcc accumulated) and the
// survival benefit paid. Nothing without policy loans.
func (st *tradSteps) loanMonthEnd(mp *ModelPoint, t, dur, endMonths int, face, ropAcc float64, x tradExits) {
	if st.loans == nil {
		return
	}
	base := 0.0 // what a policy whose cover ends this month is paid, the base's
	switch {
	case st.endow != nil && st.endow.matures(dur):
		base = st.endow.pe.MaturityPct * face
	case dur+1 == st.matMonths:
		base = face
	case dur+1 == endMonths && mp.ROPAtExpiry():
		base = mp.ROPExpiryAmount(ropAcc)
	}
	st.ci.loanExits(&x, base) // before the participating values: the residual group has none
	d, l, end := st.par.exits()
	x.death += d
	x.lapse += l
	if x.ended > 0 {
		x.end = end + base
	}
	x.survivalPaid = st.endow.survivalPaid()
	x.resSurvival = st.ci.residualSurvival(x.survivalPaid)
	st.loans.monthEnd(t, &x)
}

// netting is the month's netting and write-off of the policies leaving
// (monthEnd), and the claimants' balance above their claims (excess),
// neither netted nor written off. When every exit's benefit covers the
// balance at τ it is the balance, leaving × it, as it is.
func (l *tradLoans) netting(x *tradExits) (netting, writeOff, excess float64) {
	a, leaving := l.atTau, x.lives-x.stay-x.elect
	netting = leaving * a
	if !(a > 0) || !(x.deaths > 0 && x.death < a || x.cashLapses > 0 && x.lapse < a || x.ended > 0 && x.end < a || x.claimants > 0 && x.claim < a) {
		return netting, 0, 0
	}
	settle := func(n, paid float64) float64 { return n * math.Min(a, math.Max(paid, 0)) }
	claims := settle(x.claimants, x.claim)
	excess = x.claimants*a - claims
	settled := settle(x.deaths, x.death) + settle(x.cashLapses, x.lapse) + settle(x.ended, x.end) + claims +
		(leaving-x.deaths-x.cashLapses-x.ended-x.claimants)*a // shock lapses, in full
	settled = math.Min(settled, netting-excess) // never a negative write-off from rounding
	return settled, netting - excess - settled, excess
}

// loanable is a participating policy's value a policy loan is a share of
// beside the base cash value, per original policy at τ of month t (policy
// month dur), before the month's dividends: its paid-up additions' (or
// attached bonuses') cash value and its accumulations. 0 on a nil policy.
func (p *parPolicy) loanable(t, dur int) float64 {
	if p == nil {
		return 0
	}
	v := p.acc * math.Pow(1+p.accRate[t], p.tau/12)
	if p.pua != 0 {
		v += p.pua * ((1-p.tau)*p.cvAt(dur) + p.tau*p.cvAt(dur+1))
	}
	return v
}

// exits are what an original policy leaving in the month is paid on top
// of the base's: on death, on a cash lapse, at the end of cover. Zeros on
// a nil policy.
func (p *parPolicy) exits() (death, lapse, end float64) {
	if p == nil {
		return 0, 0, 0
	}
	return p.exitDeath, p.exitLapse, p.exitEnd
}

// finish sets the PVs, once the projection is done.
func (l *tradLoans) finish(cf *CashFlows) {
	if l != nil {
		l.out.finish(cf, l.out.OpeningBalance)
	}
}

// LoanAggregate holds a group's loan totals by month (LoanFlows' columns),
// the PVs of the new loans and of the netting, and the opening balance.
// BalanceInReserve is the part of BalanceEOM (OpeningInReserve of
// OpeningBalance) whose line's reserve values the loan flows
// (pv_cash_flows), so is already net of it; WriteOffInReserve the part of
// WriteOff on those lines, which the reserve released already.
type LoanAggregate struct {
	BalanceBOM, NewLoans, InterestAccrued, Netting, WriteOff, OverloanLapses []float64
	CollateralValue, CollateralInterest, BalanceEOM, PaidUpConversion        []float64
	BalanceInReserve, WriteOffInReserve                                      []float64
	PVNewLoans, PVNetting, PVWriteOff, OpeningBalance, OpeningInReserve      float64
}

// loanAggCols are LoanAggregate's monthly columns.
var loanAggCols = colSet[LoanAggregate]{
	{"BalanceBOM", func(l *LoanAggregate) *[]float64 { return &l.BalanceBOM }, nil},
	{"NewLoans", func(l *LoanAggregate) *[]float64 { return &l.NewLoans }, nil},
	{"InterestAccrued", func(l *LoanAggregate) *[]float64 { return &l.InterestAccrued }, nil},
	{"Netting", func(l *LoanAggregate) *[]float64 { return &l.Netting }, nil},
	{"WriteOff", func(l *LoanAggregate) *[]float64 { return &l.WriteOff }, nil},
	{"OverloanLapses", func(l *LoanAggregate) *[]float64 { return &l.OverloanLapses }, nil},
	{"CollateralValue", func(l *LoanAggregate) *[]float64 { return &l.CollateralValue }, nil},
	{"CollateralInterest", func(l *LoanAggregate) *[]float64 { return &l.CollateralInterest }, nil},
	{"BalanceEOM", func(l *LoanAggregate) *[]float64 { return &l.BalanceEOM }, nil},
	{"PaidUpConversion", func(l *LoanAggregate) *[]float64 { return &l.PaidUpConversion }, nil},
	{"BalanceInReserve", func(l *LoanAggregate) *[]float64 { return &l.BalanceInReserve }, nil},
	{"WriteOffInReserve", func(l *LoanAggregate) *[]float64 { return &l.WriteOffInReserve }, nil},
}

// loanPairs add a policy's loan columns into the group's (BalanceInReserve and WriteOffInReserve by hand: only a line whose reserve values the loans).
var loanPairs = pairsByName(loanAggCols, loanFlowCols, "BalanceInReserve", "WriteOffInReserve")

// addLoans adds a policy's loan columns; nothing for a line without loans.
func (a *Aggregate) addLoans(f *LoanFlows) {
	if f == nil {
		return
	}
	l := orNew(&a.Loans, a.Len(), loanAggCols)
	loanPairs.add(l, f)
	if f.InReserve { // by hand: only the loans a line's reserve values
		for t, x := range f.BalanceEOM {
			l.BalanceInReserve[t] += x
		}
		for t, x := range f.WriteOff {
			l.WriteOffInReserve[t] += x
		}
		l.OpeningInReserve += f.OpeningBalance
	}
	l.PVNewLoans += f.PVNewLoans
	l.PVNetting += f.PVNetting
	l.PVWriteOff += f.PVWriteOff
	l.OpeningBalance += f.OpeningBalance
}

// mergeLoans adds another aggregate's loan totals.
func (a *Aggregate) mergeLoans(o *LoanAggregate) {
	if o == nil {
		return
	}
	l := orNew(&a.Loans, a.Len(), loanAggCols)
	loanAggCols.add(l, o)
	l.PVNewLoans += o.PVNewLoans
	l.PVNetting += o.PVNetting
	l.PVWriteOff += o.PVWriteOff
	l.OpeningBalance += o.OpeningBalance
	l.OpeningInReserve += o.OpeningInReserve
}

// LoanCash is month t's loan cash flow, the netting less the new loans; 0
// for a group without loans.
func (a *Aggregate) LoanCash(t int) float64 {
	if a.Loans == nil {
		return 0
	}
	return a.Loans.Netting[t] - a.Loans.NewLoans[t]
}

// loanStep is a policy's loans in the account value month loop
// (accountvalue.go): the collateral account, the loan at τ, overloan and
// the netting at τ, at the places they act in the month. Nil without
// policy loans: every method then does nothing, or returns its input.
type loanStep struct {
	model   LoanModel
	coll    *accountState // the collateral account; nil for participating loans
	collIdx int           // its index among the accounts
	tau     float64       // contract step
	exitGap float64       // months from the contract step to settlement
	// balance is the loan per policy at the start of the month.
	balance       float64
	rolledBalance float64 // per policy at the roll cut, before multiplication by lives
	// The month's new loan and repayment per policy at τ, the balance at
	// τ and at the month-end, and whether the policies are overloaned, and
	// overloaned in a grace period (graced: in default, not surrendering).
	newLoan, repaid, atTau, end float64
	overloan, graced            bool
	rateBase                    float64 // one plus the charged annual effective rate this month
}

// start readies the step for a policy: its opening balance, and the
// collateral account (collIdx −1 for none).
func (l *loanStep) start(model LoanModel, accts []accountState, collIdx int, tau, settlement, balance float64) {
	*l = loanStep{model: model, collIdx: collIdx, tau: tau, exitGap: settlement - tau, balance: balance}
	if collIdx >= 0 {
		l.coll = &accts[collIdx]
	}
}

// addCollateral is av with the collateral account's value added: the
// policy's account value includes it.
func (l *loanStep) addCollateral(av float64) float64 {
	if l == nil || l.coll == nil {
		return av
	}
	return av + l.coll.av
}

// collateralToTau is the account value after premiums with the collateral
// grown to τ added.
func (l *loanStep) collateralToTau(afterPremium float64) float64 {
	if l == nil || l.coll == nil {
		return afterPremium
	}
	return afterPremium + l.coll.av*l.coll.growTo
}

// collateralAtTau grows the collateral to τ untouched (no premium,
// deductions or withdrawals), and adds it to the account value at τ.
func (l *loanStep) collateralAtTau(avTau float64) float64 {
	if l == nil || l.coll == nil {
		return avTau
	}
	s := l.coll
	s.prem, s.fees, s.coi, s.pw, s.share = 0, 0, 0, 0, 0
	s.pre = s.av * s.growTo
	s.avTau = s.pre
	return avTau + s.avTau
}

// collateralExitGap is the collateral's interest from the contract step to
// the exits. It is part of the death benefit's account value at exit timing,
// just as it is part of the surrender and maturity account values.
func (l *loanStep) collateralExitGap() float64 {
	if l == nil || l.coll == nil {
		return 0
	}
	return l.coll.avTau * (l.coll.gap - 1)
}

// collateralEnd is the collateral at the month-end (0 without).
func (l *loanStep) collateralEnd() float64 {
	if l == nil || l.coll == nil {
		return 0
	}
	return l.coll.end
}

// month is the loan at τ in policy month dur: the balance accrued at the
// charged rate, the overloan test on gross (the account value at τ, before
// a guarantee deficit; LoanModel.Gross), the new loan on lendOn (the value
// at τ loans are a share of: at most what the earning accounts hold, moved
// from them into the collateral in proportion), the sweep (the shortfall of
// the collateral at τ below the balance accrued to τ, at most what the
// earning accounts hold after the new loan, moved with it), the repayment,
// and the balance at τ and at the month-end. Overloaned, neither.
func (l *loanStep) month(dur int, lendOn, gross float64, accts []accountState, realIdx []int) {
	if l == nil {
		return
	}
	l.newLoan, l.repaid, l.atTau, l.end, l.overloan, l.graced = 0, 0, 0, 0, false, false
	l.rateBase = 1 + l.model.ChargedRate(dur)
	accrued := l.balance * math.Pow(l.rateBase, l.tau/12)
	l.overloan = l.model.OverloanLapse() && accrued > 0 && accrued >= l.model.Gross(dur, gross)
	if !l.overloan {
		free := 0.0 // what the earning accounts hold at τ
		for _, k := range realIdx {
			free += math.Max(accts[k].avTau, 0)
		}
		l.newLoan = math.Min(math.Max(l.model.Utilization(dur, l.model.Available(dur, lendOn), accrued), 0), free)
		if l.coll != nil {
			// The new loan and the sweep: the collateral at τ (before the new
			// loan) brought up to the balance then (the interest charged
			// beyond what it was credited), as far as the earning accounts
			// hold it; both from them in proportion.
			sweep := math.Min(math.Max(accrued-l.coll.avTau, 0), free-l.newLoan)
			if moved := l.newLoan + sweep; moved > 0 {
				for _, k := range realIdx {
					s := &accts[k]
					s.loanIn = -moved * math.Max(s.avTau, 0) / free
					s.avTau += s.loanIn
				}
				l.coll.loanIn = moved
				l.coll.avTau += moved
			}
		}
	}
	l.repaid = l.model.Repayment(dur, accrued+l.newLoan)
	l.atTau = accrued + l.newLoan - l.repaid
	l.end = l.atTau * math.Pow(l.rateBase, (1-l.tau)/12)
}

// startBalance is the balance per policy at the start of the month: 0
// without loans.
func (l *loanStep) startBalance() float64 {
	if l == nil {
		return 0
	}
	return l.balance
}

// debt is the balance per policy at τ: 0 without loans.
func (l *loanStep) debt() float64 {
	if l == nil {
		return 0
	}
	return l.atTau
}

// overloaned reports whether the policies are overloaned this month: the
// balance at τ has reached the gross value (false without loans). A
// guarantee does not hold them (guaranteeStep.overloan).
func (l *loanStep) overloaned() bool { return l != nil && l.overloan }

// overloanRates are the month's surrender and annuitization rates: every
// policy that does not die surrenders when overloaned, unless a grace
// period (g, nil for none) applies to it (graceStep.graces): the policy is
// then in default on its net cash value, and lapses when its grace period
// ends (graceStep.exits, then exits below), the rates as they are.
func (l *loanStep) overloanRates(wm, am float64, g *graceStep, dur int) (float64, float64) {
	if l == nil || !l.overloan {
		return wm, am
	}
	if g.graces(dur) {
		l.graced = true
		return wm, am
	}
	return 1, 0
}

// exits are the month's surrenders, exits and zero-AV lapses, and the
// overloan lapses: the surrenders when overloaned, and the zero-AV lapses
// with a balance, which surrender instead, settling it.
func (l *loanStep) exits(surrenders, exits, zeroLapses float64) (float64, float64, float64, float64) {
	if l == nil {
		return surrenders, exits, zeroLapses, 0
	}
	overloaned := 0.0
	if l.overloan && !l.graced { // in a grace period, the surrenders are the month's own
		overloaned = surrenders
	}
	if l.atTau > 0 && zeroLapses > 0 { // they surrender, settling the balance
		surrenders, exits, overloaned = surrenders+zeroLapses, exits+zeroLapses, overloaned+zeroLapses
		zeroLapses = 0
	}
	return surrenders, exits, zeroLapses, overloaned
}

// write writes month t's loan columns: the opening balance, the new loans
// and repayments, the overloan lapses; the balance accrued to settlement
// for the policies leaving, the interest charged and credited (the collateral
// account's interest, or a participating loan's credited rate on the
// balance); and the balance at the month-end, which it rolls forward.
func (l *loanStep) write(f *AccountValueFlows, t, dur int, lives, stay, overloaned float64) {
	if l == nil {
		return
	}
	f.LoanBalanceBOM[t] = lives * l.balance
	f.NewLoans[t], f.LoanRepayments[t] = lives*l.newLoan, lives*l.repaid
	f.OverloanLapses[t] = overloaned
	leaving := lives - stay
	atExit := l.atTau
	if leaving > 0 && atExit != 0 && l.exitGap != 0 {
		atExit *= math.Pow(l.rateBase, l.exitGap/12)
	}
	f.LoanNetting[t] = leaving * atExit
	f.LoanInterestCharged[t] = lives*(l.atTau-l.balance-l.newLoan+l.repaid) + stay*(l.end-l.atTau) + leaving*(atExit-l.atTau)
	if l.coll != nil {
		f.LoanInterestCredited[t] = f.Accounts[l.collIdx].Interest[t]
	} else {
		cr := l.model.CreditedRate(dur)
		f.LoanInterestCredited[t] = lives*l.balance*(math.Pow(1+cr, l.tau/12)-1) + stay*l.atTau*(math.Pow(1+cr, (1-l.tau)/12)-1)
	}
	l.balance = l.end
	if stay <= 0 {
		l.balance = 0
	}
	f.LoanBalance[t] = stay * l.balance
}
