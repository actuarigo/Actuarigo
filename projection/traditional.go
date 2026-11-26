package projection

// Traditional life: preneed, whole life, term and endowment. Single or
// multi-pay, growing face, with optional return of premium (ROP), graded
// death benefits, extended term and post-level term. An endowment's
// maturity and survival benefits are in endowment.go.
//
// Conventions, for projection month t = 0, 1, ..., H-1:
//   - The projection starts the day after the valuation date. Month t runs from
//     start + t months to the day before start + t+1 months.
//   - Duration at the start is the number of whole months from the issue date to
//     the projection start; policy years and select durations count from there.
//   - InForce[t] is the number of policies in force at the start of month t.
//   - Face[t] is the face at the start of month t, from the death benefit
//     module (ModelPoint.FaceAt; see deathbenefit.go). By default it is the face
//     at projection start × (1 + g)^(t/12), with g = the model point's
//     face_growth; the line's death_benefit block can make growth simple or
//     annual, stop or cap it, or set a face schedule by policy year.
//   - Annual q = table rate × mortality scalar × improvement factor + additive,
//     kept within [0, 1]. It becomes a monthly rate by a constant force,
//     1 − (1 − q)^(1/12), or under UDD as (q/12) / (1 − j·q/12) in month j
//     (0-11) of the policy year (mortality.monthly_conversion).
//   - Annual w = lapse rate for the policy year × lapse scalar + lapse
//     additive, kept within [0, 1], with separate rates, scalars and
//     additives for premium-paying and paid-up policies. It becomes monthly
//     like q (lapse_monthly_conversion).
//     The improvement factor is (1 − rate)^(year − base year), where year is the
//     calendar year of month t (generational) or of the valuation date (static).
//   - Premiums are from the premium module (premium.go): they fall due at the
//     start of policy months 0, k, 2k, ... (k = 12, 6, 3 or 1 for annual,
//     semiannual, quarterly, monthly) while the policy month is below
//     pay_years × 12, and are the modal premium or a % of face. Single pay
//     has one premium, at issue: the record's. Premiums
//     are paid by the policies in force at the start of the month, and
//     received at τ (cash_flow_timing).
//   - ROP amount = premiums paid to date, each accumulated at rop_interest
//     (annual effective, compounded monthly) to mid-month. Premiums paid before
//     the valuation date are included: rebuilt from the premium module, or
//     the record's premiums_paid, which scales the rebuilt accumulation by
//     premiums_paid ÷ the premiums rebuilt (the total does not time them).
//   - The death benefit per policy is set by ModelPoint.DeathBenefit (full face,
//     graded face, ROP, or the greater of graded face and ROP). ROP is the
//     death benefit only when it is paid on death (rop_paid_on death, the
//     default but on term); paid at expiry (term's default), the policies in
//     force at the end of cover receive the premiums paid accumulated to
//     the end of its last month × rop_pct, through Maturities (inside
//     Surrenders), and are still counted as Expiries.
//     Deaths happen first, then lapses.
//   - Lapses happen after deaths and are paid at τ the cash surrender value:
//     the cash value basis' Paid value (see cashvalue.go) when one is set, or
//     else the nonforfeiture basis' minimum (zero if neither is set), taken
//     linearly between its values at the start and the end of the month,
//     (1 − τ) × CV(start) + τ × CV(end). In a month whose premium is due,
//     CV(start) is the value just after it (the lapses have paid it: the
//     nonforfeiture minimum's CashValueAfterPremium; a % of face value is
//     the same either side). CashValue holds CV(end).
//     During the premium-paying period, with eti_election, the lapses
//     instead take extended term insurance (eti.go).
//   - lapse.on_due_date: before_premium: in a month whose premium falls due,
//     that month's lapses (those electing ETI too) leave before paying it:
//     premiums are (lives − lapses) × modal (the dying still pay), and the
//     commissions and premium expenses and tax follow, as do the riders'
//     premiums and claim costs (riders.go), the commission chargeback base
//     (expenses.go) and a participating policy's premium credit
//     (dividends.go); lapses are paid CV(start), the value before that
//     premium, in place of the τ blend. Other months are unchanged.
//   - Term cover (coverage_years and/or coverage_to_age) ends at the end of
//     policy month CoverageMonths − 1. The policies still in force then, after
//     that month's deaths and lapses, are counted as Expiries and leave with
//     no benefit (but a return of premium paid at expiry). An endowment's
//     instead mature: they are paid the maturity benefit (Maturities) and
//     leave, and none is counted as an expiry; none lapses in that month
//     (endowment.go).
//   - Maturity age (whole life and preneed, maturity_age): the policies in
//     force at the end of the month before the anniversary at that age
//     are paid the face (the face pattern's that month) as
//     Maturities, inside Surrenders, and leave; none lapses in that month,
//     as an endowment's maturity month. A participating policy's are paid
//     every dividend value with it (parPolicy.mature, endowment.go).
//   - Post-level term (PLTToAge set): instead of expiring, the policy renews
//     on ART premiums ((rate per 1,000 at the attained age × face + the ART
//     policy fee) × the mode's modal factor, premium.go) until the
//     anniversary at PLTToAge. At the end of
//     the level term, after that month's deaths and lapses, a share
//     min(max, factor × jump ratio) shock-lapses (or the table's, read from
//     no shock at ratio 1), at a jump ratio above 1 only; the jump ratio is
//     the first ART annual premium over the level annual premium. Under
//     jump_ratio_lapse: every_jump, each later ART anniversary shock-lapses
//     the same way, with jump ratio = this year's ART rate ÷ last year's; none
//     turns shock lapses off. Persisters' mortality is deteriorated by
//     conservation of deaths (assumptions.DeterioratedQ), from the first jump's
//     shock only. Base lapses continue by policy year. Reserves and cash values cover the
//     level term only, so they are zero in the post-level-term period. The
//     ART premiums and jump ratio come from the premium module (premium.go)
//     and the shock lapse rate from the lapse module (assumptions.ShockLapse).
//   - Commissions and expenses are from the expenses module (expenses.go):
//     maintenance per policy in force at the start of month t (extended
//     term too); commissions, acquisition, premium expense and premium tax
//     on the premium.
//   - Every cash flow (premiums, death benefits, surrenders, commissions and
//     expenses) is paid at τ of its month and discounted at v^((t+τ)/12).
//     The ROP amount is accumulated to mid-month whatever τ, so death
//     benefit amounts do not depend on it.

import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
)

// tradSteps holds the traditional month loop's feature steps for one
// policy, as avSteps does the account value loop's (accountvalue.go):
// reused per buffer (so per worker), each nil when its feature is off for
// the policy, with methods that do nothing (or return their input
// unchanged, exactly) on a nil step, called where the feature acts.
type tradSteps struct {
	plt   *pltPolicy          // post-level term: deterioration, the shock lapse at a premium jump (plt.go)
	ci    *ciStep             // accelerated critical illness: a third decrement, the residual group (riders.go)
	eti   *etiPolicy          // extended term elections and policies (eti.go)
	loans *tradLoans          // policy loans (loans.go)
	paid  *tradPremiumHistory // base premium history captured only on a roll
	// before is lapses before a due premium (lapse.on_due_date:
	// before_premium); nil when lapses are at τ.
	before *lapseBeforePremium
	// udd is the mortality's monthly conversion under UDD, whose monthly
	// rate changes every month (chosen once per policy; monthQ).
	udd   bool
	par   *parPolicy       // participating: dividends, options, PUAs, bonuses (dividends.go)
	endow *endowmentPolicy // an endowment's survival and maturity benefits (endowment.go)
	// matMonths is the policy month at whose start a maturity age's
	// policies have matured (MaturityMonths); −1 without.
	matMonths int
	// limit is the limited death benefit (limiteddeathbenefit.go): the
	// death benefit, the grading factor and the extended term policies'
	// death benefits in its periods.
	limit *limitStep

	store struct { // the steps themselves, pointed at when on
		ci     ciStep
		before lapseBeforePremium
		limit  limitStep
		paid   tradPremiumHistory
		// inflation is the expense inflation index of a policy whose
		// expenses.inflation is not the line's (Engine.inflationIndex).
		inflation []float64
	}
}

// tradPremiumHistory follows the base premium paid by each original policy
// that persists. Aggregate premiums also include riders and residual groups,
// and before-premium lapsers pay nothing; neither changes a survivor's history.
type tradPremiumHistory struct {
	paid   float64
	rollAt int
}

func (p *tradPremiumHistory) month(cf *CashFlows, t int, due bool, modal float64) {
	if p == nil {
		return
	}
	if t == p.rollAt {
		cf.RolledPremiumsPaid, cf.RolledPremiumsMonth = p.paid, t
	}
	if due {
		p.paid += modal
	}
}

// monthQ is the mortality's monthly rate in month j of the policy year, in
// a month that does not rebuild the rates: qm as it is, or under UDD the
// annual q made monthly for the month.
func (st *tradSteps) monthQ(m *assumptions.ExperienceMortality, qm, q float64, j int) float64 {
	if !st.udd {
		return qm
	}
	return m.MonthlyQ(q, j)
}

// lapseBeforePremium is lapses before a due premium (lapse.on_due_date:
// before_premium), a step of tradSteps: in a month whose premium falls due,
// the lapses (those electing ETI too) leave before paying it, at the
// values at the start of the month.
type lapseBeforePremium struct {
	cashValues []float64 // per policy at the start of each month (cashValuesStart); nil without
}

// values are the cash value and value at τ the month's lapses take, and
// whether they leave before the premium: in a month whose premium is due,
// the values at the start of the month (cv and cvTau otherwise).
func (b *lapseBeforePremium) values(due bool, t int, cv, cvTau float64) (float64, float64, bool) {
	if b == nil || !due {
		return cv, cvTau, false
	}
	cv, cvTau = 0, 0
	if b.cashValues != nil {
		cv, cvTau = b.cashValues[t], b.cashValues[t]
	}
	return cv, cvTau, true
}

// matures reports whether the policies mature at the end of policy month
// dur: an endowment's, or a maturity age's.
func (st *tradSteps) matures(dur int) bool {
	return st.endow != nil && st.endow.matures(dur) || dur+1 == st.matMonths
}

// expires reports whether a participating policy's cover expires at the
// end of policy month dur (a term's end, not an endowment's or a maturity).
func (st *tradSteps) expires(dur, endMonths int, matures bool) bool {
	return dur+1 == endMonths && st.endow == nil && !matures
}

// parMonth is the participating policy's month (parPolicy.step), its month
// built only for a participating policy: zeros otherwise.
func (st *tradSteps) parMonth(cf *CashFlows, mp *ModelPoint, t, dur, policyYear, endMonths int, face, lives, deaths, lapses float64,
	due, before bool, modal float64, matures bool) (parAdd, float64, error) {
	if st.par == nil {
		return parAdd{}, 0, nil
	}
	return st.par.step(cf, mp, parMonth{t: t, dur: dur, policyYear: policyYear, face: face, lives: lives, deaths: deaths, lapses: lapses,
		due: due, before: before, modal: modal,
		grade: st.grade(mp, dur, policyYear), expires: st.expires(dur, endMonths, matures)},
		matures, lives-deaths-lapses)
}

// deathBenefits are the death benefit per policy in policy month dur (of
// policy year policyYear) on the month's face, mid-month and at the start
// of the month: a limited death benefit's (limitStep), else the base's,
// from the return of premium amounts then (ModelPoint.DeathBenefit), or an
// endowment's death face (endowmentPolicy.deathBenefit).
func (st *tradSteps) deathBenefits(mp *ModelPoint, dur, policyYear int, face, rop, ropStart float64) (float64, float64) {
	if st.limit != nil {
		return st.limit.benefits(dur, face)
	}
	return st.endow.deathBenefit(mp, policyYear, face, rop), st.endow.deathBenefit(mp, policyYear, face, ropStart)
}

// grade is the share of the face paid on death in policy month dur (of
// policy year policyYear): a limited death benefit's period's face_share,
// else ModelPoint.GradeFactor. The grade_factor column, and what a
// participating policy's attached bonus paid on death is graded by.
func (st *tradSteps) grade(mp *ModelPoint, dur, policyYear int) float64 {
	if st.limit != nil {
		return st.limit.grade(dur)
	}
	return mp.GradeFactor(policyYear)
}

// matureAtAge pays a maturity age's face, in month t, to every policy
// still in force: the lives policies (and the residual group on its
// residual face), with a participating policy's dividend values
// (parMaturity), through Maturities, inside Surrenders. Their cover ends.
func (st *tradSteps) matureAtAge(cf *CashFlows, t int, face, lives, parMaturity float64) {
	paid, count := st.ci.endowed(lives)
	m := paid*face + parMaturity
	cf.MaturityCount[t] = count
	cf.Maturities[t] += m
	cf.Surrenders[t] += m
	st.ci.end()
}

// prepareTraditionalContract resolves contract terms before either projection
// or inspection of the cash surrender schedule from issue.
func (e *Engine) prepareTraditionalContract(mp *ModelPoint, pb *assumptions.PolicyBasis) error {
	if mp.Traditional.FacePattern == nil && pb.DeathBenefit != nil {
		mp.Traditional.FacePattern = e.specFace[pb.DeathBenefit]
		// The basis' face pattern against the record: projectCashFlows
		// checked the record without it.
		if err := mp.validateTraditional(); err != nil {
			return err
		}
	}
	if mp.Traditional.MaturityAge == 0 {
		mp.Traditional.MaturityAge = pb.MaturityAge
	}
	// The limited death benefit (limiteddeathbenefit.go), before the
	// nonforfeiture basis reads it.
	mp.Traditional.Limit, mp.Traditional.AccidentalShare = pb.LimitedDeathBenefit, pb.AccidentalDeathShare
	if productTakesEndowment(e.cfg.Product) {
		mp.Traditional.Endowment = pb.Endowment // the endowment's benefits, for the nonforfeiture basis
	}
	if mp.Traditional.Limit != nil && (mp.Traditional.ROP || mp.Traditional.Graded) {
		return fmt.Errorf("%s: the death benefit limit is set in the product's inputs (limited_death_benefit), so the record's rop and graded must be off", mp.ID)
	}
	if a := mp.Traditional.MaturityAge; a > 0 && mp.IssueAge+mp.DurationMonths/12 >= a {
		return fmt.Errorf("%s: attained age %d at the valuation date is at or past maturity_age %d", mp.ID, mp.IssueAge+mp.DurationMonths/12, a)
	}
	if err := mp.resolveROP(e.cfg.Product); err != nil { // on death or at expiry (deathbenefit.go)
		return err
	}
	if err := mp.checkPayYears(); err != nil {
		return err
	}
	endMonths := mp.EndMonths()
	if endMonths >= 0 && mp.DurationMonths >= endMonths {
		return fmt.Errorf("%s: cover ended %s", mp.ID, endedBefore(mp.DurationMonths-endMonths))
	}
	return nil
}

// projectTraditional projects a traditional life policy into cf.
// mp.DurationMonths is set and its inputs are validated (projectCashFlows).
func (e *Engine) projectTraditional(mp ModelPoint, pb *assumptions.PolicyBasis, cf *CashFlows) (Summary, error) {
	if err := e.prepareTraditionalContract(&mp, pb); err != nil {
		return Summary{}, err
	}
	levelMonths, endMonths := mp.CoverageMonths(), mp.EndMonths()
	matMonths := mp.MaturityMonths() // -1 without a maturity age
	if endMonths >= 0 && matMonths > endMonths {
		matMonths = -1 // cover ends first
	}
	sum := basisSummary(pb)
	var plt *pltPolicy
	if mp.HasPLT() {
		var err error
		if plt, err = newPLTPolicy(&mp, pb, e.valYear, e.calYearOf(mp.DurationMonths), e.newlySelect(&mp)); err != nil {
			return Summary{}, err
		}
		sum.PLTJumpRatio, sum.PLTShockLapse = plt.jumpRatio, plt.shock
	}
	exp := newExpenseBasis(pb)
	cf.reset(e.n, grpCore|grpDecrements|grpTraditional|grpROP|grpFace|grpCashValues)
	cf.mark(grpExits) // expiries, maturities: in some months
	cf.Product, cf.Timing = e.cfg.Product, uniformTiming(e.tau)
	if err := exp.chargebacks(&mp, pb, &cf.ExpenseFlows); err != nil {
		return Summary{}, err
	}
	hasNF := e.nonforf != nil
	cf.nf.WantETI, cf.nf.ETI = pb.ETIElection > 0, nil // extended term values only for a policy electing ETI
	cf.nf.CashValueAfterPremium = nil                  // the basis sets it (AfterPremium), or gives none
	if hasNF {
		if err := e.nonforf.PolicyValues(&mp, &cf.nf); err != nil {
			return Summary{}, err
		}
		sum.AdjustedPremium = cf.nf.AdjustedPremium
	}
	// Cash values per policy, 0 = valuation date, t+1 = end of month t;
	// cashValuesAP[t] just after the premium due at the start of month t
	// (the nonforfeiture minimum's CashValueAfterPremium; cashValuesStart
	// when the basis has no value that moves with the premium).
	cvb := e.cashValues
	if cvb == nil && pb.CashValues != nil {
		cvb = e.specCV[pb.CashValues]
	}
	// cashValuesStart[t] just after the start of month t, which differs
	// from cashValues at an anniversary only for a basis stepping there
	// (stepsAtAnniversary): the start of the τ blend.
	var cashValues, cashValuesAP, cashValuesStart []float64
	switch {
	case cvb != nil:
		var err error
		if cashValues, err = e.traditionalCashValues(&mp, cvb, hasNF, false, false, cf); err != nil {
			return Summary{}, fmt.Errorf("%s: %w", mp.ID, err)
		}
		cashValuesStart = cashValues
		if cvb.stepsAtAnniversary() {
			if cashValuesStart, err = e.traditionalCashValues(&mp, cvb, hasNF, false, true, cf); err != nil {
				return Summary{}, fmt.Errorf("%s: %w", mp.ID, err)
			}
		}
		cashValuesAP = cashValuesStart
		if hasNF && cf.nf.CashValueAfterPremium != nil && containsNonforfeiture(cvb.Paid) {
			if cashValuesAP, err = e.traditionalCashValues(&mp, cvb, hasNF, true, false, cf); err != nil {
				return Summary{}, fmt.Errorf("%s: %w", mp.ID, err)
			}
		}
	case hasNF:
		// No cash_values block: the nonforfeiture minimum, as
		// cash_values: nonforfeiture_minimum takes it, 0 from the end of a
		// term's cover on (endOfCover).
		cashValues, cashValuesAP = endOfCover(&mp, cf.nf.CashValue), cf.nf.CashValueAfterPremium
		cashValuesStart = cashValues
		if cashValuesAP == nil {
			cashValuesAP = cashValues
		} else {
			cashValuesAP = endOfCover(&mp, cashValuesAP)
		}
	}
	if cashValues != nil {
		sum.OpeningCashValue = mp.PolicyCount * cashValues[0]
	}
	// Participating: dividends, options and paid-up additions (dividends.go).
	var par *parPolicy
	switch {
	case pb.Dividends != nil:
		reuse(&cf.Par, e.n, parFlowCols)
		// The last month in force: the horizon's, or the month before
		// cover ends or the policy matures, whichever is first.
		last := mp.DurationMonths + e.n - 1
		if endMonths >= 0 {
			last = min(last, endMonths-1)
		}
		if matMonths >= 0 {
			last = min(last, matMonths-1)
		}
		ends := endMonths >= 0 && last+1 == endMonths || matMonths >= 0 && last+1 == matMonths
		var err error
		if par, err = e.newParPolicy(&mp, pb.Dividends, mp.DurationMonths, last, ends, cf.Par); err != nil {
			return Summary{}, err
		}
		if err := e.setInterest(par, &mp, cashValues); err != nil {
			return Summary{}, err
		}
		par.setOpeningCashValue(&sum, &mp)
		mp.Participating.DividendOption = par.option // the option used, for the policy summary
	case mp.Participating.set():
		return Summary{}, fmt.Errorf("%s: dividend_option, pua_face, dividend_accumulations and premium_credit need a line with a dividends block", mp.ID)
	}
	// Endowment: maturity and survival benefits (endowment.go).
	var endow *endowmentPolicy
	if productTakesEndowment(e.cfg.Product) {
		reuse(&cf.Endowment, e.n, endowmentFlowCols)
		var err error
		if endow, err = e.newEndowmentPolicy(&mp, pb.Endowment, cf.Endowment); err != nil {
			return Summary{}, err
		}
		sum.Endowment = pb.Endowment
	}
	single := !mp.PeriodicPremiums()
	loans, err := e.newTraditionalLoans(&mp, pb.PolicyLoans, cashValues, cashValuesStart, par, cf) // policy loans (loans.go); nil without
	if err != nil {
		return Summary{}, err
	}
	eti, err := e.newETIPolicy(&mp, pb, cf) // extended term insurance (eti.go); nil without
	if err != nil {
		return Summary{}, err
	}
	if eti == nil {
		cf.ETI = nil
	}
	// The month loop's feature steps, each nil when off (tradSteps).
	if cf.steps == nil {
		cf.steps = &tradSteps{}
	}
	steps := cf.steps
	inflation := e.inflationIndex(pb.ExpenseInflation, &steps.store.inflation)
	steps.par, steps.endow, steps.matMonths = par, endow, matMonths
	steps.plt, steps.loans, steps.eti = plt, loans, eti
	if plt != nil {
		cf.mark(grpPLT)
	}
	steps.before = nil
	if pb.LapseBeforePremium {
		// The start of the month, the policy year starting: at an
		// anniversary, a basis stepping there (stepsAtAnniversary) holds
		// the new year's value.
		steps.store.before = lapseBeforePremium{cashValues: cashValuesStart}
		steps.before = &steps.store.before
	}
	steps.udd = pb.Mortality.Monthly == assumptions.UDD
	steps.limit = nil
	if mp.Traditional.Limit != nil {
		steps.store.limit.start(&mp)
		steps.limit = &steps.store.limit
	}
	steps.ci = nil // accelerated CI (riders.go): a third decrement, the claimants continuing on the residual face or leaving
	if cf.Riders != nil && cf.Riders.policy.ci != nil {
		steps.store.ci.start(cf.Riders.policy.ci, cf.Riders)
		steps.ci = &steps.store.ci
	}
	steps.paid = nil
	if e.rollAt > 0 {
		steps.store.paid = tradPremiumHistory{paid: mp.PremiumsPaidBefore(), rollAt: e.rollAt}
		steps.paid = &steps.store.paid
	}

	lives := eti.baseLives(&mp) // none on a record on extended term (eti.go)
	mp.Faces(mp.DurationMonths, cf.Face)
	// Every flow is paid at τ: the engine's discount factors, copied (the
	// columns are the buffer's own, written by others too), with those at
	// the start and the end of each month.
	copy(cf.Discount, e.disc)
	for t := range cf.DiscountBOM {
		e.writeDiscounts(cf, t)
	}

	// ROP: rebuild premiums paid before the projection start, with interest.
	// ropAcc is the accumulated value at the start of a policy month, after
	// that month's premium. The premium of the policy month in progress at
	// the start, paid before it or not, is added in month 0 (modal).
	// A record's premiums_paid (PremiumsPaid) is the premiums paid before
	// the start, which the total does not time: the rebuilt accumulation,
	// with the premium of the month in progress when it was paid before the
	// start (PaidMonths), is scaled by premiums_paid ÷ the premiums rebuilt
	// (rebuiltPremiumsPaid), exact without rop_interest. With no premium
	// rebuilt, premiums_paid is the accumulation at the start, with no
	// interest before it.
	ropGrowth := math.Pow(1+mp.Traditional.ROPInterest, 1.0/12)
	ropMid := math.Sqrt(ropGrowth)
	ropAcc := 0.0
	ropFirst := 1.0 // the scale on month 0's premium
	if mp.Traditional.ROP {
		for m := 0; m < mp.DurationMonths; m++ {
			ropAcc *= ropGrowth
			ropAcc += mp.PremiumAt(m, 0)
		}
		if paid := mp.PremiumsPaid; paid != nil {
			if rebuilt := mp.rebuiltPremiumsPaid(); rebuilt > 0 {
				scale := *paid / rebuilt
				ropAcc *= scale
				if mp.PaidMonths > mp.DurationMonths { // the month in progress was paid before the start
					ropFirst = scale
				}
			} else {
				ropAcc = *paid
			}
		}
	}
	var rate assumptions.MortalityRate
	var lapse assumptions.LapseRate
	var qm, wm, wpu float64
	deterioration, artRate := 1.0, 0.0
	lastPY, lastCY := -1, -1
	lapseSched, paidUpSched := pb.Lapse.Schedule(), pb.PaidUpLapse.Schedule() // rates by month, from the lapse module (paid_up_lapse: extended term's)
	mortSched := pb.Mortality.Schedule(mp.IssueAge, e.valYear)                // and from the mortality module

	for t := 0; t < e.n; t++ {
		dur := mp.DurationMonths + t
		policyYear := dur/12 + 1
		calYear := e.calYear[t]
		face := cf.Face[t]
		// Rates change at policy anniversaries, and at calendar year ends
		// under generational improvement.
		if policyYear != lastPY || calYear != lastCY {
			// The mortality module's rate; post-level term then deteriorates
			// it for the persisters.
			rate, qm = mortSched.Month(dur, calYear)
			rate, qm, deterioration = steps.plt.rates(rate, qm, dur, calYear, levelMonths, &pb.Mortality)
			artRate = mp.artRate(dur) // 0 before the post-level term
			lastPY, lastCY = policyYear, calYear
		} else {
			qm = steps.monthQ(&pb.Mortality, qm, rate.Q, dur%12) // UDD's rate changes every month
		}
		lapse, wm = lapseSched.Month(dur)
		_, wpu = paidUpSched.Month(dur)
		matures := steps.matures(dur) // an endowment's, or a maturity age's
		if matures {
			wm, wpu = 0, 0 // no lapses in a maturity month: those policies mature
		}
		// The premium module's premium: ART premiums after the level term.
		// due is false for a premium paid before the projection start
		// (PremiumProjected); modal is the premium falling due either way.
		due, modal := mp.PremiumProjected(dur), mp.premiumOn(dur, face, 0)
		steps.paid.month(cf, t, due, modal)
		// Cash values at the end of the month, the value held at the
		// month-end, and at τ, when surrenders are paid: linear between the
		// start of the month (after its premium, when one is due and the
		// lapses pay it) and its end.
		cashValue, cashValueTau := 0.0, 0.0
		cashValueBOM := 0.0
		if cashValues != nil {
			cashValue, cashValueBOM = cashValues[t+1], cashValues[t]
			start := cashValuesStart[t]
			if due && steps.before == nil {
				start = cashValuesAP[t]
			}
			cashValueTau = (1-e.tau)*start + e.tau*cashValue
		}
		// Lapses before a due premium (lapse.on_due_date: before_premium)
		// take the values at the start of the month, before it.
		lapseCV, lapseCVTau, beforePremium := steps.before.values(due, t, cashValue, cashValueTau)
		wm = steps.loans.month(t, wm, matures, lapseCVTau, steps.par) // policy loans: 1 when overloaned
		deaths := lives * qm
		// Accelerated CI (riders.go): its claims after deaths, before lapses
		// (0 without: the lapse and shock formulas then subtract +0, exact).
		ciLives := steps.ci.claimants(pb, lives, qm, dur, mp.IssueAge, policyYear)
		lapses := (lives - deaths - ciLives) * wm
		// Post-level term (plt.go): the shock lapse ahead of an ART premium
		// jump at the next anniversary; 0 without (kept as a term below).
		jumpRatio, shock := steps.plt.shockLapse(&mp, &lapseSched, dur, lives-deaths-ciLives-lapses)
		netCV := lapseCV - steps.loans.endBalance() // policy loans: what extended term buys with

		// Extended term insurance (eti.go): this month's ETI policies, then
		// the lapses electing it, bought at the values the lapses take.
		em := steps.eti.month(t, dur, &pb.Mortality, face, rate.Q, qm, wpu, e.tau)
		etiElect := steps.eti.electing(dur, mp.PayYears, single, beforePremium, lapses, pb.ETIElection, netCV, face, steps.loans.endBalance())
		steps.eti.elected(t, etiElect)
		surrenders := (lapses-etiElect)*lapseCVTau + em.surrenders

		ropAmount, ropStart := 0.0, 0.0
		if mp.Traditional.ROP {
			ropAcc *= ropGrowth
			ropStart = ropAcc // the premiums accumulated to the start, before any projected premium
			ropAcc += ropFirst * modal
			if dur < mp.PaidMonths { // the opening policy month's premium was already paid at valuation
				ropStart = ropAcc
			}
			ropFirst = 1
			ropAmount = ropAcc * ropMid // to mid-month
		}
		// The premiums paid to date, for a limited death benefit; then the
		// month's death benefit (a limited one, an endowment's death face).
		steps.limit.month(t, modal)
		benefit, benefitStart := steps.deathBenefits(&mp, dur, policyYear, face, ropAmount, ropStart)
		premiums := 0.0
		switch {
		case beforePremium:
			premiums = (lives - lapses) * modal // this month's lapses leave before paying it
		case due:
			premiums = lives * modal
		}
		maintained := lives + em.inForce
		maintained, premiums = steps.ci.maintained(maintained, premiums, due, modal) // the residual group
		// The lapses leaving before the due premium.
		leftBefore := 0.0
		if beforePremium {
			leftBefore = lapses
			cf.Riders.lapsedBefore(t, lapses) // rider premiums are on the payers (riders.go)
		}
		var x expenseMonth
		exp.month(&expenseBase{policyMonth: dur, newSale: mp.PaidMonths == 0, policyYear: policyYear, inForce: lives, maintained: maintained,
			premiums: premiums, planned: premiums, share: 1, face: face, inflation: inflation[t], deaths: deaths, lapses: lapses + shock, beforePremium: leftBefore}, &x)
		if exp.chargeback != nil {
			cf.Riders.chargebackExits(t, lives-leftBefore, &x) // rider commissions are charged back on them (riders.go)
		}

		cf.PeriodStart[t] = e.periodStart[t]
		cf.PolicyYear[t] = policyYear
		cf.AttainedAge[t] = mp.IssueAge + policyYear - 1
		cf.QxTable[t] = rate.Table
		cf.ImproveFactor[t] = rate.Improvement
		cf.QxAnnual[t] = rate.Q
		cf.QxMonthly[t] = qm
		cf.Deterioration[t] = deterioration
		cf.WxBase[t] = lapse.Base
		cf.WxAnnual[t] = lapse.W
		cf.WxMonthly[t] = wm
		steps.plt.write(cf, t, jumpRatio, shock)
		cf.ARTRate[t] = artRate
		cf.InForce[t] = lives
		cf.Deaths[t] = deaths
		cf.Lapses[t] = lapses + shock
		cf.CIClaimants[t] = ciLives
		cf.GradeFactor[t] = steps.grade(&mp, dur, policyYear)
		cf.ROPAmount[t] = steps.limit.premiumsPaid(ropAmount)
		cf.DeathBenefit[t], cf.DeathBenefitBOM[t] = benefit, benefitStart
		cf.PremiumDue[t] = due
		cf.Premiums[t] = premiums
		cf.CashValue[t] = cashValue
		cf.CashValueBOM[t] = cashValueBOM
		cf.Surrenders[t] = surrenders
		cf.fullSurrenders[t] = surrenders
		// Extended term's: × the face share in a limited period.
		cf.DeathBenefits[t] = deaths*benefit + steps.limit.paidUp(dur, em.deathBenefits)
		steps.ci.month(cf, t, ciLives, benefit) // after the base's, before par's
		// Participating (dividends.go): after the base's death benefits and
		// CI's; pa and parMaturity are 0 without (kept as terms below).
		pa, parMaturity, err := steps.parMonth(cf, &mp, t, dur, policyYear, endMonths, face, lives, deaths, lapses, due, beforePremium, modal, matures)
		if err != nil {
			return Summary{}, err
		}
		cf.ExpenseFlows.set(t, &x)

		lives -= deaths + lapses
		lives = steps.ci.leave(lives, ciLives) // between the base's subtractions
		lives -= shock

		// An endowment pays survival benefits to the policies in force at
		// their anniversaries, and its maturity benefit to those in force
		// at the end of the term, through Maturities (endowment.go).
		left := lives // before cover ends
		if l, ok := steps.endow.monthEnd(cf, steps.ci, t, dur, face, lives, parMaturity); ok {
			lives = l
		} else if matures { // a maturity age: the face to every policy still in force
			steps.matureAtAge(cf, t, face, lives, parMaturity)
			lives = 0
		} else if dur+1 == endMonths {
			cf.Expiries[t] = lives + steps.ci.residual()
			if mp.ROPAtExpiry() { // the premiums back, accumulated to the month-end, through Maturities
				rop := steps.ci.expired(lives) * mp.ROPExpiryAmount(ropAcc*ropGrowth)
				cf.Maturities[t] += rop
				cf.Surrenders[t] += rop
			}
			lives = 0
			steps.ci.end()
		}

		steps.eti.mature(cf, t, em.maturities) // ETI pure endowments, paid at the end of their cover
		cvif := lives*cashValue + pa.cashValueInForce + steps.eti.cashValueInForce(dur)
		cf.CashValueInForce[t] = steps.ci.cashValueInForce(cvif, cashValue)
		steps.loanMonthEnd(&mp, t, dur, endMonths, face, ropAcc*ropGrowth, tradExits{lives: cf.InForce[t], stay: lives, elect: etiElect,
			lapses: cf.Lapses[t], deaths: deaths, cashLapses: lapses - etiElect, ended: left - lives, death: benefit, lapse: lapseCVTau})
		if cf.mayStop && steps.stopped(lives, t, e.n, e.rollAt) { // nothing in force: the rest of the horizon is none (endTraditional)
			endTraditional(cf, &mp, e, steps, t+1)
			break
		}
	}
	copy(cf.CashValueEOM, cf.CashValue) // the month-end value: what a surrender is paid
	loans.finish(cf)
	if e.lapsesAtHorizon() { // lapse_at_horizon (horizon.go): what the cash value in force leaves out
		last := e.n - 1
		terminal, puaCV, perPolicy, settle := par.horizon(last, mp.DurationMonths+last, cf.Face[last], lives)
		cf.horizon.terminal, cf.horizon.puaCV, cf.horizon.cash, cf.horizon.held = terminal, puaCV, settle.cash, settle.held
		if settle.perPolicy != 0 { // the month's dividend, paid in cash, is out of the policy's value
			cf.CashValue[last] -= settle.perPolicy
			cf.CashValueEOM[last] = cf.CashValue[last]
		}
		// The loan balance is on the original policies, lives × their value,
		// and on an accelerated CI rider's residual group, its cash value.
		cf.horizon.cover, cf.horizon.covered = steps.ci.cashValueInForce(lives*(cf.CashValue[last]+perPolicy), cf.CashValue[last]), true
	}
	sum.ModelPoint, sum.EndInForce, sum.EndETIInForce = mp, lives+steps.ci.residual(), eti.inForce()
	sum.ETIEndowmentAboveFace = eti.endowmentAboveFace()
	sum.ETIEndowmentCapped, sum.ETIEndowmentUnused = eti.endowmentCapped()
	return sum, nil
}

// stopped says the traditional loop can stop at the end of month t, with
// months left: exactly no policy in force (lives 0 after a maturity age,
// the term's expiry or the last age of the mortality table, where q is 1),
// none on extended term, no accelerated CI residual group, no premium
// credit held for the next anniversary, and past the month a rolled
// snapshot asks (rollAt; 0 without).
func (st *tradSteps) stopped(lives float64, t, n, rollAt int) bool {
	return lives == 0 && t+1 < n && t >= rollAt && st.ci.residual() == 0 && st.eti.inForce() == 0 && !st.par.holds()
}

// endTraditional writes months from..n-1 of a traditional projection that
// stopped with nothing in force: each month's dates, policy year, attained
// age and whether a premium falls due, as the month loop would; every
// other column it writes in full 0, the steps' too (the buffer's columns
// hold the last policy's). Face and the discount factors are written
// before the loop.
func endTraditional(cf *CashFlows, mp *ModelPoint, e *Engine, st *tradSteps, from int) {
	for t := from; t < e.n; t++ {
		dur := mp.DurationMonths + t
		cf.PeriodStart[t] = e.periodStart[t]
		cf.PolicyYear[t] = dur/12 + 1
		cf.AttainedAge[t] = mp.IssueAge + dur/12
		cf.PremiumDue[t] = mp.PremiumProjected(dur)
	}
	for _, xs := range [...][]float64{cf.QxTable, cf.ImproveFactor, cf.QxAnnual, cf.QxMonthly, cf.Deterioration,
		cf.InForce, cf.Deaths, cf.DeathBenefit, cf.DeathBenefitBOM, cf.Premiums, cf.DeathBenefits,
		cf.WxBase, cf.WxAnnual, cf.WxMonthly, cf.Lapses, cf.GradeFactor, cf.ARTRate, cf.ROPAmount,
		cf.CashValue, cf.CashValueBOM, cf.CashValueInForce, cf.Surrenders, cf.fullSurrenders} {
		clear(xs[from:])
	}
	expenseCols.clearFrom(&cf.ExpenseFlows, from)
	if st.par != nil {
		parFlowCols.clearFrom(cf.Par, from)
	}
	if st.endow != nil {
		endowmentFlowCols.clearFrom(cf.Endowment, from)
	}
	if st.eti != nil {
		etiFlowCols.clearFrom(cf.ETI, from)
	}
	if st.plt != nil {
		clear(cf.JumpRatio[from:])
		clear(cf.ShockLapses[from:])
	}
	if st.ci != nil {
		o := st.ci.out
		for _, xs := range [...][]float64{o.CIIncidence, o.CIClaims, o.ResidualInForce, o.ResidualDeathBenefits} {
			clear(xs[from:])
		}
	}
}

// endedBefore says when something ended, n whole months before the
// projection start: at the valuation date for 0.
func endedBefore(n int) string {
	switch {
	case n < 1:
		return "at the valuation date"
	case n == 1:
		return "1 month before the projection start"
	}
	return fmt.Sprintf("%d months before the projection start", n)
}
