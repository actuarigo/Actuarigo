package projection

// Fixed deferred annuities (FDA): single or flexible premium deferred
// annuities with one fixed account. Every policy of a line with product fda
// (whose basis must have an account_value block) is projected by
// the account value module (accountvalue.go) and valued by the cash value
// module (cashvalue.go), and the results are written into the same
// CashFlows as every other product, so they add up into the line, company
// and statement totals.
//
// The contract, per policy:
//   - One fixed account, credited at a CreditingRate (crediting.go) built
//     from account_value.crediting: a declared rate reset every guarantee
//     period, specified or from the interest rate scenario, between the floor
//     and ceiling. Every premium goes into it.
//   - Deductions: partial withdrawals (account_value.partial_withdrawal_by_policy_year,
//     a share of the account value) and the policy fee. There is no COI or
//     M&E charge.
//   - Decrements: deaths at the basis' mortality, then surrenders at
//     lapse_by_policy_year (with its scalar and additive), then
//     annuitizations at account_value.annuitization_rate, a constant annual
//     rate. The account value of the contracts that annuitize leaves the
//     rollforward (AnnuitizationAV) and is paid out that month as an
//     annuitization benefit, a cash flow (CashFlows.Net); no payout is
//     projected from it.
//   - Death benefit: the account value (level option, no face, no corridor).
//     Death, annuitization, maturity and an exhausted account value each pay
//     at least the guaranteed minimum cash value below, as a surrender does
//     (writeMinimumAtExits).
//   - Surrender: the greatest of the account value less the surrender charge
//     (account_value.surrender_charge_by_policy_year, charged only on the
//     account value above the free withdrawal allowance,
//     account_value.free_withdrawal, unless free_withdrawal_on_full_surrender
//     is false; with a market value adjustment, the
//     account value above the allowance takes the MVA and the charge
//     together, AV × (1 + MVA − SC)) and, when
//     minimum_cash_value.premium_pct is set, the guaranteed minimum cash
//     value: that share of premiums less withdrawals and the annual fee,
//     accumulated at its rate. The minimum at the projection start is the
//     model point's minimum_cash_value, or else rebuilt from the premiums
//     paid before the projection start, with no withdrawals: the single
//     premium, or for a flexible premium product every premium due since
//     issue (so a record whose GLWB withdrawals had started must give it:
//     checkStartedMinimum). A contract issued at the projection start pays
//     its first premium in month 0. Model 805 (current text: 87.5% of gross
//     considerations; the rate the 5-year CMT less 1.25%, at most 3%, at
//     least a floor of 0.15% since the 9 December 2020 amendment, enacted
//     state by state): minimum_cash_value's optional keys set the rate from
//     the CMT and a required floor, the fee once a year, premium tax,
//     redetermination, the Section 6 present value test (a run-log check)
//     and the maturity paid-up income (GuaranteedMinimum, model805.go). The
//     indexed extra reduction's condition is the user's, not checked: there
//     is no option value until AG35 (deferred).
//   - Premiums: the product's account_value.premium_type is single (the
//     default: every contract premium_mode single, pay_years 1) or
//     flexible (a premium mode over the premium-paying years). Flexible
//     premiums are paid as scheduled while the contract is in force, from
//     the premium module (premium.go): the modal premium or a % of the
//     account value, less any front-end load and plus any premium bonus
//     into the account (pay_years 1 with a mode is a pay period like any
//     other). A single premium takes only the module's front-end load and
//     premium bonus, on a new issue's premium (an in-force record's account
//     value already holds them).
//   - Commissions and expenses (expenses.go), including the % of account
//     value rates.
//
// Every flow happens at τ (cash_flow_timing) and is discounted at
// v^((t+τ)/12), so the three discount columns of CashFlows all hold that
// factor. Surrenders are the cash paid on full surrender plus partial
// withdrawals (both are surrender benefits on the income statement);
// SurrenderCharges is what the company keeps of the account value released.
// CashValue is the cash value per policy at τ, what a surrender is paid.
// CashValueInForce at the end of month t is the policies in force then ×
// the cash value at that month-end (CashValueEOM, CashValueResult.PaidEnd):
// the account value then less the next policy month's surrender charge, at
// least the minimum cash value grown to the month-end, with no flow of
// month t+1.

import (
	"fmt"

	"github.com/actuarigo/actuarigo/assumptions"
)

// FDA account and cash value names, as they appear in results.
const (
	fdaAccount        = "fixed"
	fdaSurrenderValue = "av less surrender charge"
	fdaMVAValue       = "av with mva less surrender charge"
	fdaMinimum        = "minimum cash value"
)

// fdaBases builds the account value and cash value bases for one policy;
// credited is the contract's current declared rate, or nil, maturityAge the
// policy's (0: none) and tau the run's cash flow timing.
func fdaBases(av *assumptions.PolicyAccountValue, credited *float64, maturityAge int, tau float64) (AccountValueBasis, CashValueBasis) {
	avb := deferredBasis(&av.Terms, av.PartialWithdrawal, av.PartialWithdrawalIndex, 0, maturityAge, tau)
	avb.Accounts = []Account{{Name: fdaAccount, Kind: FixedAccount, PremiumAllocation: 1, Crediting: creditingRate(av.Crediting, credited)}}
	return avb, deferredCashValues(&av.Terms, av.SurrenderCharge, av.FreeWithdrawal, av.MVA)
}

// deferredBasis is a deferred annuity's (FDA's or FIA's) account value
// basis without its accounts: from its contract terms (the policy's), the partial
// withdrawals (pw, the policy's), the policy fee, annuitization (a
// decrement at a constant annual rate) and the interest rate scenario, with
// riderFee (an annual share of the account value), the policy's maturity
// age (0: none; the contracts in force at that attained age's anniversary
// are paid their account value, a maturity benefit) and the run's cash
// flow timing tau.
func deferredBasis(terms *assumptions.PolicyContractTerms, pw []float64, pwIndex assumptions.ListIndex, riderFee float64, maturityAge int, tau float64) AccountValueBasis {
	return AccountValueBasis{
		PartialWithdrawal:      pw,
		PartialWithdrawalIndex: pwIndex,
		PolicyFee:              terms.PolicyFee,
		RiderFee:               riderFee,
		MaturityAge:            maturityAge,
		Annuitization:          assumptions.ExperienceLapse{ByPolicyYear: []float64{terms.AnnuitizationRate}, Scalar: 1},
		Timing:                 tau,
		InterestRates:          terms.InterestRates,
		Scenario:               terms.Scenario,
	}
}

// deferredCashValues is the cash value paid on surrender of a deferred
// annuity (FDA or FIA): the free withdrawal amount, plus the account value
// above it with any MVA and less the surrender charge (MVAOnChargeable:
// free × AV + (1 − free) × AV × (1 + MVA − SC)), and at least the
// guaranteed minimum cash value when the terms have one.
// terms, surrenderCharge, free and mva are the policy's.
func deferredCashValues(terms *assumptions.PolicyContractTerms, surrenderCharge []float64, free float64, mva *assumptions.AVMarketValueAdjustment) CashValueBasis {
	partialFree := free
	if terms.FreeWithdrawalPartialOnly { // a full surrender is charged on all of it
		free = 0
	}
	var paid CashValue = SurrenderValue{Label: fdaSurrenderValue, SurrenderCharge: surrenderCharge, FreeWithdrawal: free}
	if m := mva; m != nil {
		mv := MarketValueAdjusted{Label: fdaMVAValue, SurrenderCharge: surrenderCharge, FreeWithdrawal: free, Composition: MVAOnChargeable,
			PeriodMonths: m.PeriodMonths, Renews: m.Renews, Credited: fdaAccount, ReferenceRate: m.ReferenceRate, PartialFreeWithdrawal: partialFree, Market: m.Market, Floor: m.Floor, Cap: m.Cap, LimitToSurrenderCharge: m.LimitToSurrenderCharge}
		if m.Formula == assumptions.MVALinear {
			mv.Formula = MVALinear
		}
		paid = mv
	}
	if terms.MinimumCashValue.PremiumPct > 0 {
		paid = GreatestOf{Label: "cash value", Of: []CashValue{paid, minimumOf(terms)}}
	}
	return CashValueBasis{Paid: paid}
}

// projectFDA projects a fixed deferred annuity into cf. mp.DurationMonths
// is set.
func (e *Engine) projectFDA(mp ModelPoint, pb *assumptions.PolicyBasis, cf *CashFlows) (Summary, error) {
	if pb.AccountValue == nil {
		return Summary{}, fmt.Errorf("%s: product fda needs account_value", mp.ID)
	}
	const key = "account_value"
	if err := checkPremiumType(mp, pb.AccountValue.PremiumType, key); err != nil {
		return Summary{}, err
	}
	avb, cvb := fdaBases(pb.AccountValue, mp.AccountValue.CreditedRate, pb.MaturityAge, e.tau)
	e.runSettings(&avb)
	var err error
	if avb.LivingBenefit, err = newGLWBFor(&mp, e.policyOf(&mp), pb.AccountValue.GLWB, &pb.AccountValue.ContractTerms, key, &avb, e.n); err != nil {
		return Summary{}, err
	}
	setGLWBRoll(avb.LivingBenefit, e.rollAt)
	d := deferredTerms{terms: &pb.AccountValue.Terms, key: key, db: DBLevel}
	var sum Summary
	err = e.projectGLWBCell(&mp, pb, d, &avb, cvb, map[string]float64{fdaAccount: mp.AccountValue.Value}, cf, nil, &sum)
	noteIgnoredRollUpYears(avb.LivingBenefit, &mp, &sum)
	sum.Deferred = DeferredValuation{Terms: pb.AccountValue, Timing: e.tau, MaturityAge: pb.MaturityAge, GLWB: sum.Deferred.GLWB}
	return sum, err
}

// checkPremiumType checks a deferred annuity's (FDA's or FIA's) premium
// mode against the product's premium type, set in the block at key, and
// refuses a new sale with no premium: at duration 0 with no months paid, a
// contract with no modal_premium would have no value.
func checkPremiumType(mp ModelPoint, pt assumptions.PremiumType, key string) error {
	switch {
	case pt == assumptions.FlexiblePremium && (mp.PremiumMode == "" || mp.PremiumMode == Single && !mp.defaultSingle):
		return fieldErr(fmt.Errorf("%s: the product is flexible premium, so premium_mode must be annual, semiannual, quarterly or monthly, not %q", mp.ID, mp.PremiumMode), "premium_mode")
	case pt != assumptions.FlexiblePremium && (mp.PremiumMode != Single || mp.PayYears != 1):
		return fieldErr(fmt.Errorf("%s: the product is single premium, so premium_mode must be single and pay_years 1 (set %s.premium_type: flexible for a flexible premium product)", mp.ID, key), "premium_mode", "pay_years")
	case mp.DurationMonths == 0 && mp.PaidMonths == 0 && mp.ModalPremium == 0:
		return fieldErr(fmt.Errorf("%s: a new sale (a new business cell, or an undated record at duration 0) needs a modal_premium above 0", mp.ID), "modal_premium")
	}
	return nil
}

// checkStartedMinimum refuses a record whose GLWB withdrawals had started by
// the valuation date with no minimum_cash_value, when its terms have a
// minimum cash value: rebuilt from premiums, it would leave out the
// withdrawals taken. minimumPct is the record's minimum cash value share of
// premiums (0: none).
func checkStartedMinimum(mp *ModelPoint, minimumPct float64) error {
	if minimumPct == 0 || !mp.AccountValue.GLWB.WithdrawalsStarted || mp.AccountValue.MinimumCashValue != nil {
		return nil
	}
	return fieldErr(fmt.Errorf("%s: minimum_cash_value is required when glwb_withdrawals_started is Y: rebuilding it from premiums ignores past withdrawals", mp.ID),
		"minimum_cash_value", "glwb_withdrawals_started")
}

// writeSurrenders writes an account value contract's surrenders and cash
// values into cf from its cash value projection: the cash value, the
// surrenders (full surrenders, partial withdrawals and the account value
// paid at maturity, which is +0 for a product without a maturity age), the
// surrender charges kept, the cash value per policy at the month-end and in
// force then (staying × it), and the cash value at the start of each month
// (the month before's month-end value; the opening value in month 0).
func (e *Engine) writeSurrenders(cf *CashFlows, res *CashValueResult) {
	f := &res.AccountValue.Flows
	cf.mark(grpCashValues | grpUL)
	for t := 0; t < e.n; t++ {
		cf.CashValue[t], cf.CashValueEOM[t] = res.Paid[t], res.PaidEnd[t]
		cf.CashValueBOM[t] = cashValueBOM(res, t)
		cf.Surrenders[t] = res.SurrenderPaid[t] + f.Total.PartialWithdrawals[t] + f.Total.MaturityAV[t]
		cf.fullSurrenders[t] = res.SurrenderPaid[t]
		cf.SurrenderCharges[t], cf.MVA[t] = res.SurrenderCharges[t], res.SurrenderMVA[t]
		if res.WithdrawalMVA != nil {
			cf.Surrenders[t] += res.WithdrawalMVA[t]
			cf.PartialWithdrawals[t] += res.WithdrawalMVA[t]
			cf.MVA[t] += res.WithdrawalMVA[t]
		}
		cf.CashValueInForce[t] = f.staying(t) * res.PaidEnd[t]
	}
	e.setDeathCash(cf, res)
}

// writeMaturities writes the contracts maturing (MaturityCount) and their
// account value paid at maturity (Maturities, a maturity benefit, which
// writeSurrenders puts in Surrenders) into cf: UL's, IUL's, and an FDA's or
// FIA's with a maturity age.
func writeMaturities(cf *CashFlows, f *AccountValueFlows) {
	cf.mark(grpExits)
	copy(cf.MaturityCount, f.Maturities)
	copy(cf.Maturities, f.Total.MaturityAV)
}

// writeMinimumAtExits floors every exit of a deferred annuity with a
// guaranteed minimum cash value at that minimum per policy at τ (the
// minimum cash value module's value then, res.Values; 0 while a GLWB pays,
// clearGLWBCashValues), as a surrender is (SPEC_41, FDA E5–E7):
//
//	death           max(death benefit, minimum)
//	annuitization   max(account value at τ, minimum)
//	maturity        max(account value at τ + term credit, minimum)
//	zero AV         the minimum: an exhausted contract is paid it and
//	                leaves, rather than lapsing with nothing
//	surrender       the cash value paid, at least the minimum, as before
//
// The top-up over what the account value pays enters the account at τ for
// the contracts leaving (MCVTopUp, in the roll-forward), so the account
// value released by each exit (DeathAV, SurrenderAV, MaturityAV,
// AnnuitizationAV, LapseAV) is what it is paid out of: the death benefits,
// annuitization benefits and maturities paid rise by their top-ups, a zero
// account value's is paid as a surrender (Surrenders), and a surrender's
// takes what was a negative surrender charge (the minimum over the account
// value), so SurrenderCharges stays at or above 0 for it. A no-op without a
// minimum cash value. Written after writeSurrenders and writeMaturities.
func writeMinimumAtExits(cf *CashFlows, res *CashValueResult) {
	mcv, ok := res.Values[fdaMinimum]
	if !ok {
		return
	}
	f := &res.AccountValue.Flows
	cf.mark(grpMinimum)
	for t := range cf.MCVTopUp {
		m := mcv[t]
		top := func(n, paid float64) float64 { // n exits, each paid paid from its account value
			if !(n > 0) || !(m > paid) {
				return 0
			}
			return n * (m - paid)
		}
		death := top(f.Deaths[t], f.DeathBenefit[t])
		ann := top(f.Annuitizations[t], f.Total.AVAtTiming[t])
		mat := 0.0
		if n := f.Maturities[t]; n > 0 {
			mat = top(n, f.Total.MaturityAV[t]/n)
		}
		zero := 0.0
		if n := f.ZeroAVLapses[t]; n > 0 {
			zero = top(n, f.Total.LapseAV[t]/n)
		}
		surr := max(-cf.SurrenderCharges[t], 0)
		if death > 0 {
			cf.DeathBenefit[t] = max(cf.DeathBenefit[t], m)
		}
		cf.DeathBenefits[t] += death
		cf.DeathAV[t] += death
		cf.AnnuitizationAV[t] += ann
		cf.MaturityAV[t] += mat
		cf.Maturities[t] += mat
		cf.LapseAV[t] += zero
		cf.Surrenders[t] += mat + zero
		cf.fullSurrenders[t] += zero
		cf.SurrenderAV[t] += surr
		cf.SurrenderCharges[t] += surr
		cf.MCVTopUp[t] = death + ann + mat + zero + surr
	}
}

// cashValueBOM is an account value contract's cash value per policy at the
// start of month t, before its premium: the opening value in month 0, else
// the value at the end of the month before.
func cashValueBOM(res *CashValueResult, t int) float64 {
	if t == 0 {
		return res.Opening
	}
	return res.PaidEnd[t-1]
}

// deferredTerms are a deferred annuity's terms for projectDeferred: its
// contract terms (the policy's), from the block at key, and its death
// benefit option (FDA and FIA: level, the account value).
type deferredTerms struct {
	terms *assumptions.PolicyContractTerms
	key   string
	db    DeathBenefitOption
}

// projectDeferred projects a deferred annuity (FDA or FIA) on its account
// value and cash value bases, from the account values per policy at the
// projection start, into cf, on its terms d. The result shares cf's working
// arrays until the next contract.
func (e *Engine) projectDeferred(mp ModelPoint, pb *assumptions.PolicyBasis, d deferredTerms,
	avb AccountValueBasis, cvb CashValueBasis, values map[string]float64, cf *CashFlows) (Summary, CashValueResult, error) {
	terms, key := d.terms, d.key
	if err := checkStartedMinimum(&mp, terms.MinimumCashValue.PremiumPct); err != nil {
		return Summary{}, CashValueResult{}, err
	}
	if mp.Premium != nil { // the premium block's load and bonus on a single premium, and its pattern over one pay year
		p := *mp.Premium
		p.SingleCharges, p.OnePayYear = true, true
		mp.Premium = &p
	}
	c := CashValueContract{AccountValueContract: AccountValueContract{ModelPoint: mp, AccountValues: values, DBOption: d.db}}
	switch {
	case terms.PremiumType == assumptions.FlexiblePremium:
		c.RebuildFromPremiums = true
	case mp.PaidMonths > 0: // the single premium was paid before the projection start
		c.InitialPremium = mp.PremiumsPaidBefore()
	}
	if mp.AccountValue.MinimumCashValue != nil {
		if terms.MinimumCashValue.PremiumPct == 0 {
			return Summary{}, CashValueResult{}, fmt.Errorf("%s: minimum_cash_value is given, but the basis has no %s.contract.minimum_cash_value", mp.ID, key)
		}
		c.StartValues = map[string]float64{fdaMinimum: *mp.AccountValue.MinimumCashValue}
	}
	res, err := e.runAV(c, avb, cvb, pb, cf)
	if err != nil {
		return Summary{}, CashValueResult{}, err
	}
	if e.rollAt > 0 { // a rolled snapshot's minimum cash value at the start of month rollAt, before the rider clears the cash values
		if err := writeRolledMinimum(cf, terms); err != nil {
			return Summary{}, CashValueResult{}, err
		}
	}
	clearGLWBCashValues(avb.LivingBenefit, &res) // no cash value while the rider pays
	e.writeSurrenders(cf, &res)
	if avb.MaturityAge > 0 {
		writeMaturities(cf, &res.AccountValue.Flows)
	}
	if productPaysMinimumAtExits(e.cfg.Product) {
		writeMinimumAtExits(cf, &res)
		e.setDeathCash(cf, &res) // on the death benefits the minimum tops up
	}
	writeGLWB(avb.LivingBenefit, cf, &res.AccountValue) // the rider's payments after exhaustion, and results
	if e.rollAt > 0 {
		writeRolledGLWB(avb.LivingBenefit, cf)
	}
	sum := avSummary(pb, &res)
	if res.Opening > 0 { // at least the minimum, unless cleared: a record the rider pays from the start has none
		sum.OpeningMinimumCashValue = mp.PolicyCount * cf.cvs.opening.valueOf(fdaMinimum)
	}
	if m := &terms.MinimumCashValue; m.PresentValueTest != nil || m.MaturityIncome != nil {
		if err := model805Results(&c, pb, terms, avb.Timing, &sum); err != nil {
			return Summary{}, CashValueResult{}, err
		}
	}
	return sum, res, nil
}
