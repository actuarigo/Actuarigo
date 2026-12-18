package projection

// Premiums: when premiums fall due, how much each one is, and, for an
// account value contract, the front-end load taken from it and the bonus
// credited on top. Every product reads its premiums from this module.
//
// Due dates. Premiums fall due at the start of policy months 0, k, 2k, ...
// (k = 12, 6, 3 or 1 for annual, semiannual, quarterly, monthly) while the
// policy month is below pay_years × 12 (PremiumDue). Single pay has one
// premium, at issue.
//
// Who the module applies to. A policy pays periodic premiums when its mode is
// annual, semiannual, quarterly or monthly and pay_years is above 1
// (PeriodicPremiums), or 1 on a flexible premium deferred annuity (FDA,
// FIA: PremiumPattern.OnePayYear). Single premium and paid-up policies
// ignore the module completely: a single premium is the record's
// modal_premium, at issue, with no load or bonus (but a single premium FDA
// or FIA takes the load and bonus, PremiumPattern.SingleCharges), and a
// paid-up policy (no premium mode, past its premium-paying period, or
// reduced paid-up) pays 0.
//
// Amount, per policy per payment, by PremiumPattern.Type:
//
//	fixed_amount (default)  modal_premium
//	fixed_pct               pct(policy year) × base ÷ payments a year
//	rate_per_1000           (rate(policy year) × face at issue ÷ 1,000 + fee) × modal factor
//
// A rate_per_1000 premium (traditional products) is set once per policy
// (setRatePremium), from the policy's row of the basis' rate table (its
// issue age's, by policy year, the last repeating), the annual policy fee
// and the mode's factor (modal_factors; none given: 1 ÷ payments a year,
// a division). The face is the face at issue (the record's face moved
// back along its face pattern, faceAtIssue), or the record's premium_face
// when it gives one: a face that grows, or a face schedule, does not
// change the premium. It
// replaces the record's modal_premium, which is not read: the year-1
// premium becomes the model point's ModalPremium, so everything that
// reads the premium (persistency, commissions, expenses, the rebuilds
// before the start, ROP, nonforfeiture, riders, the policy summary) reads
// it as a fixed_amount one, and a later year's, when the rates step, is
// read in modalPremiumIn. The scale by policy year multiplies it as it
// multiplies a fixed_amount premium. A single premium is the policy year 1
// rate × face ÷ 1,000 + fee, with a factor of 1. Post-level term: the
// rates set the level term's premiums; the ART phase is its own.
//
// Modified premiums. A fixed_amount premium can change by policy year, two
// ways (modalPremiumIn):
//
//	modal_premium × scale(policy year)   ScaleByPolicyYear, from the basis (varies by plan)
//	schedule(policy year)                the record's modal_premium_by_policy_year
//
// both by policy year with the last repeating; the record's schedule, the
// contract's own, replaces modal_premium (its first entry) and ignores the
// scale. A scale of 0 is a premium holiday year: the premium is due but 0.
// The amount then goes through persistency like any other, and everything
// downstream (ROP, commissions, expenses, premium tax, rebuilt premiums before
// the projection start) sees the year's amount. Periodic premiums only. Not
// with fixed_pct or ART premiums, which are patterns of their own, nor with a
// UL paying its guarantee's minimum (AnnualAmount). A step brings no lapse
// shock of its own: put one in lapse_skew_by_policy_year. A nonforfeiture
// basis assumes a level premium (the SNFL's adjusted premium) unless it
// takes modified premiums (TakesModifiedPremiums: the SNFL's
// premium_pattern: uniform_percentage), so otherwise a traditional policy
// whose cash value is its minimum must be level (checkModifiedNonforfeiture).
//
// where base (PctOf) is the face at the start of the month, or the account
// value per policy at the start of the month, before that month's premium (so
// a contract with no account value pays nothing on a % of account value
// basis). pct runs by policy year and the last rate repeats.
//
// Front-end load and premium bonus, account value contracts only, on each
// premium P:
//
//	load  = P × front_end_load(policy year)   kept by the company
//	bonus = P × bonus(policy year)            credited by the company
//
// The accounts receive P − load + bonus, split by each account's
// PremiumAllocation. The premium the company receives (CashFlows.Premiums),
// and so the commissions, expenses, minimum cash value and return of premium
// on it, is the gross P. Neither is a cash flow when the premium is paid: the
// load is never credited, and the bonus is paid out of the account value
// later. Bonuses are not recaptured on surrender. Shadow accounts take the
// gross premium, less their own premium load.
//
// Universal life. A PremiumPattern applies to any account value contract
// (Engine.ProjectAccountValue), not just an FDA, so a universal life product
// takes its premium, load and bonus from here. Its premium is the planned
// premium (modal_premium), and two more settings shape it:
//
//	paid = premium × Persistency(policy year)   an expected value, not a decrement
//	no premium falls due from the anniversary at attained age StopAge
//
// The load, bonus, commissions and expenses are on the premium paid. A
// commission or load split at a target premium splits the premium each
// payer pays (the planned premium), and then scales by Persistency. A
// front-end load split at the target premium is PremiumPattern.LoadSplit
// (one rate on the premiums paid in the policy year up to the target,
// another on the rest), and PerPremiumCharge a flat amount kept from each
// premium paid.
//
// Post-level term. A policy with plt_to_age (see plt.go) has a second
// phase from the end of its level term, whatever PremiumPattern.Type says
// (the type sets the level term's premiums only). Its premiums fall due on
// every mode date from the end of the level term, and each one is
//
//	(ART(attained age) ÷ 1,000 × face + fee) × modal factor
//
// with ART the post_level_term block's annual rate per 1,000 of face, fee
// its art_policy_fee_annual (default 0) and the modal factor the mode's
// art_modal_factors (default 1 ÷ payments a year: the even split, computed
// as a division). At each anniversary in this phase the module gives the
// premium jump ratio (premiumJump). Under jump_ratio_basis: gross_annual
// (the default) it is the annual premium in the year starting there ÷ the
// one in the year before, both as paid: at the first, the first ART
// premium (with its fee, after the mode's factor) × payments a year ÷ the
// last level annual premium (levelAnnualPremium: modal premium × payments a
// year); after that, the ART annual premium ÷ last year's. Under
// per_1000_excluding_fee, the SOA studies' definition, the first is
// ART(x) ÷ ((level annual premium − level fee) × 1,000 ÷ face),
// the level annual premium on the annual mode (modal premium ÷ the mode's
// factor), and the later ones ART(x) ÷ ART(x − 1). The lapse module turns a
// jump ratio into a shock lapse (assumptions.LapseSchedule.Shock).

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// PremiumMode is how often premiums are paid.
type PremiumMode string

const (
	Single     PremiumMode = "single"
	Annual     PremiumMode = "annual"
	Semiannual PremiumMode = "semiannual"
	Quarterly  PremiumMode = "quarterly"
	Monthly    PremiumMode = "monthly"
)

// premiumModes are the premium modes, as written.
var premiumModes = []string{string(Single), string(Annual), string(Semiannual), string(Quarterly), string(Monthly)}

// ParsePremiumMode accepts single, annual, semiannual, quarterly or monthly.
func ParsePremiumMode(s string) (PremiumMode, error) {
	m, err := yamlx.Choice("premium_mode", s, premiumModes...)
	return PremiumMode(m), err
}

// MonthsBetweenPayments is the number of months between premium due dates.
func (m PremiumMode) MonthsBetweenPayments() int {
	switch m {
	case Monthly:
		return 1
	case Quarterly:
		return 3
	case Semiannual:
		return 6
	}
	return 12 // annual; single pay has one payment, at issue
}

// PaymentsPerYear is the number of premiums due in a policy year.
func (m PremiumMode) PaymentsPerYear() int { return 12 / m.MonthsBetweenPayments() }

// PremiumDue reports whether a premium falls due at the start of the given
// policy month (0 = the issue month). After the level term of a post-level
// term policy, an ART premium falls due on every mode date until its cover
// ends (EndMonths).
func (mp *ModelPoint) PremiumDue(policyMonth int) bool {
	if mp.onART(policyMonth) {
		return policyMonth < mp.art.end && policyMonth%mp.PremiumMode.MonthsBetweenPayments() == 0
	}
	if policyMonth < 0 || policyMonth >= mp.PayYears*12 {
		return false
	}
	if p := mp.premiumPattern(); p != nil && p.StopAge > 0 && mp.IssueAge+policyMonth/12 >= p.StopAge {
		return false
	}
	return policyMonth%mp.PremiumMode.MonthsBetweenPayments() == 0
}

// PremiumProjected reports whether the premium due at the start of policy
// month m is a projected cash flow: due, and not paid before the start
// (PaidMonths). PremiumDue still says whether a premium falls due at all,
// which the rebuilds of the premiums paid before the start read.
func (mp *ModelPoint) PremiumProjected(m int) bool { return m >= mp.PaidMonths && mp.PremiumDue(m) }

// PremiumsPaidBefore is the premiums per policy paid before the projection
// start: the record's premiums_paid (PremiumsPaid), when it gives it, else
// the premiums due in the policy months that began on or before the
// valuation date (below PaidMonths), from the premium module, taken as paid
// on schedule (rebuiltPremiumsPaid). The uses of what was paid before the
// start read it: an account value contract's return of premium death
// benefit, a single premium deferred annuity's premium (its minimum cash
// value); a traditional return of premium and reduced paid-up on premiums
// paid read the record's total where it gives one (traditional.go, rpu.go).
func (mp *ModelPoint) PremiumsPaidBefore() float64 {
	if mp.PremiumsPaid != nil {
		return *mp.PremiumsPaid
	}
	return mp.rebuiltPremiumsPaid()
}

// rebuiltPremiumsPaid is PremiumsPaidBefore rebuilt from the premium
// module: the premiums due in the policy months below PaidMonths.
func (mp *ModelPoint) rebuiltPremiumsPaid() float64 {
	paid := 0.0
	for m := 0; m < mp.PaidMonths; m++ {
		paid += mp.PremiumAt(m, 0)
	}
	return paid
}

// projectedPremiumOn is premiumOn as a projected cash flow: 0 for a
// premium paid before the start (PremiumProjected). A % of account value
// premium is not a premium on a due date, so it is projected from the
// account value at the start whatever the month; a flexible premium (UL,
// ISWL) "paid before the start" is the planned premium of the policy month
// in progress. premiumOn is called either way, for a pattern that keeps
// state month by month (minimumPayer).
func (mp *ModelPoint) projectedPremiumOn(policyMonth int, face, av float64) float64 {
	return mp.projectedPlannedPremiumOn(policyMonth, face, av) * mp.premiumShare(policyMonth)
}

// projectedPlannedPremiumOn is projectedPremiumOn before persistency: the
// premium each payer pays (plannedPremiumOn).
func (mp *ModelPoint) projectedPlannedPremiumOn(policyMonth int, face, av float64) float64 {
	prem := mp.plannedPremiumOn(policyMonth, face, av)
	if policyMonth < mp.PaidMonths && !mp.premiumsOnAV() {
		return 0
	}
	return prem
}

// PeriodicPremiums reports whether the policy pays premiums by a mode over
// more than one year, and so whether the premium module applies to it.
// Single premium and paid-up policies do not.
func (mp *ModelPoint) PeriodicPremiums() bool {
	return mp.PremiumMode != "" && mp.PremiumMode != Single && mp.PayYears > 1
}

// PremiumType is how the premium module sets a premium.
type PremiumType string

const (
	FixedAmountPremium PremiumType = "fixed_amount"  // the model point's ModalPremium
	FixedPctPremium    PremiumType = "fixed_pct"     // a share of the face or account value
	RatePer1000Premium PremiumType = "rate_per_1000" // a rate per 1,000 of the face at issue, plus a fee, by the mode's factor
)

// PremiumBase is what a fixed_pct premium is a share of.
type PremiumBase string

const (
	PremiumOnFace         PremiumBase = "face"
	PremiumOnAccountValue PremiumBase = "account_value"
)

// PremiumPattern is a policy's premium module assumptions. The zero value,
// like a nil pattern, pays the model point's ModalPremium with no load or
// bonus.
type PremiumPattern struct {
	Type PremiumType // "" is FixedAmountPremium
	// PctOf and PctByPolicyYear set a fixed_pct premium: the annual premium
	// as a share of PctOf, by policy year (the last repeats).
	PctOf           PremiumBase
	PctByPolicyYear assumptions.RepeatingVector
	// PctIndex, FrontEndLoadIndex, BonusIndex and PersistencyIndex are
	// where the policy's months fall in PctByPolicyYear, FrontEndLoad,
	// Bonus and Persistency (the lists' resolvers; AtMonth): zero, by
	// policy year, unless a table reads them by calendar or projection
	// year.
	PctIndex, FrontEndLoadIndex, BonusIndex, PersistencyIndex assumptions.ListIndex
	// FrontEndLoad and Bonus are shares of each premium by policy year (the
	// last repeats; empty means none), for account value contracts only.
	FrontEndLoad assumptions.RepeatingVector
	Bonus        assumptions.RepeatingVector
	// LoadSplit, when set, adds a front-end load split at a target premium
	// (a UL's premium load at target): UpToTarget on the premiums paid per
	// policy in the policy year up to Target, Excess on the rest, as
	// commissions are split (targetSplit, expenses.go). PerPremiumCharge is
	// a flat amount kept with the load from each premium paid (scaled by
	// Persistency, as the premium is). Both are taken through premiumLoads.
	LoadSplit        *TargetCommissions
	PerPremiumCharge float64
	// Persistency is the share of each due premium paid, by policy year (the
	// last repeats); empty pays it all.
	Persistency assumptions.RepeatingVector
	// StopAge stops premiums from the policy anniversary at that attained
	// age; 0 means no stop age (they still stop after pay_years).
	StopAge int
	// AnnualAmount, when set, replaces a fixed_amount premium: the annual
	// premium per policy for a 1-based policy year, paid by the mode, or all
	// of it at each anniversary with AnnualInAdvance (a UL policy paying its
	// secondary guarantee's minimum premium, ulsg.go). It is paid exactly:
	// Persistency does not scale it.
	AnnualAmount    func(policyYear int) float64
	AnnualInAdvance bool
	// minimum, when set, replaces a fixed_amount premium as AnnualAmount
	// does, the guarantee it pays chosen month by month (a UL policy with
	// premium_pattern: minimum, minimumPayer in ulsg.go).
	minimum *minimumPayer
	// SingleCharges applies FrontEndLoad and Bonus to a single premium too
	// (an ISWL's premium load, iswl.go; a single premium FDA or FIA's load
	// and bonus, fda.go); false, the default, leaves a single premium
	// uncharged, as the rest of the pattern ignores it.
	SingleCharges bool
	// OnePayYear applies the pattern to premiums by a mode over one pay
	// year too (a flexible premium FDA or FIA with pay_years 1), as to any
	// other pay period; false, the default, leaves them out of the module.
	OnePayYear bool
	// ScaleByPolicyYear multiplies a fixed_amount premium's ModalPremium by
	// policy year (the last repeats; empty is level). A record's
	// ModelPoint.PremiumByPolicyYear replaces it.
	ScaleByPolicyYear assumptions.RepeatingVector
	// RatePer1000, PolicyFee and ModalFactors set a rate_per_1000 premium:
	// the annual premium per 1,000 of the face at issue by policy year (the
	// last repeats), the annual policy fee added to it, and the share of
	// the annual premium paid on each due date by mode (none: the even
	// split).
	RatePer1000  assumptions.RepeatingVector
	PolicyFee    float64
	ModalFactors assumptions.ModalFactors
}

// Validate checks the pattern on its own.
func (p *PremiumPattern) Validate() error {
	var errs []error // nil entries are fine: errors.Join drops them
	switch p.Type {
	case "", FixedAmountPremium:
		if len(p.PctByPolicyYear) > 0 {
			errs = append(errs, errors.New("a % by policy year applies to a fixed_pct premium only"))
		}
	case FixedPctPremium:
		if p.PctOf != PremiumOnFace && p.PctOf != PremiumOnAccountValue {
			errs = append(errs, fmt.Errorf("a fixed_pct premium is a share of face or account_value, not %q", p.PctOf))
		}
		if len(p.PctByPolicyYear) == 0 {
			errs = append(errs, errors.New("a fixed_pct premium needs its % by policy year"))
		}
	case RatePer1000Premium:
		if len(p.RatePer1000) == 0 {
			errs = append(errs, errors.New("a rate_per_1000 premium needs its rates by policy year"))
		}
		if len(p.PctByPolicyYear) > 0 {
			errs = append(errs, errors.New("a % by policy year applies to a fixed_pct premium only"))
		}
		errs = append(errs, yamlx.NonNegatives("premium rate per 1,000", p.RatePer1000), yamlx.NonNegative("premium policy fee", p.PolicyFee))
	default:
		errs = append(errs, yamlx.ChoiceError("premium type", string(p.Type), string(FixedAmountPremium), string(FixedPctPremium), string(RatePer1000Premium)))
	}
	errs = append(errs,
		yamlx.Units("premium % by policy year", p.PctByPolicyYear),
		yamlx.Units("front-end load", p.FrontEndLoad),
		yamlx.Units("premium bonus", p.Bonus),
		yamlx.Units("premium persistency", p.Persistency),
		yamlx.NonNegatives("premium scale by policy year", p.ScaleByPolicyYear))
	if p.Type == FixedPctPremium && !assumptions.LevelScale(p.ScaleByPolicyYear) {
		errs = append(errs, errors.New("a fixed_pct premium takes no premium scale by policy year"))
	}
	errs = append(errs, yamlx.NonNegativeInt("premium stop age", p.StopAge))
	return errors.Join(errs...)
}

// exact reports whether the pattern pays an exact annual amount
// (AnnualAmount, or a minimum payer's), with no persistency.
func (p *PremiumPattern) exact() bool { return p.AnnualAmount != nil || p.minimum != nil }

// hasCharges reports whether the pattern has a front-end load or bonus.
func (p *PremiumPattern) hasCharges() bool {
	if p.LoadSplit != nil || p.PerPremiumCharge != 0 {
		return true
	}
	for _, xs := range [][]float64{p.FrontEndLoad, p.Bonus} {
		for _, x := range xs {
			if x != 0 {
				return true
			}
		}
	}
	return false
}

// premiumPatternFromBasis builds the pattern for a liability basis' premium
// block, resolved for one policy.
func premiumPatternFromBasis(p *assumptions.PolicyPremium) *PremiumPattern {
	return &PremiumPattern{Type: PremiumType(p.Type), PctOf: PremiumBase(p.PctOf), PctByPolicyYear: p.PctByPolicyYear,
		FrontEndLoad: p.FrontEndLoad, Bonus: p.Bonus, ScaleByPolicyYear: p.ScaleByPolicyYear,
		PctIndex: p.PctIndex, FrontEndLoadIndex: p.FrontEndLoadIndex, BonusIndex: p.BonusIndex,
		RatePer1000: p.RatePer1000, PolicyFee: p.PolicyFee, ModalFactors: p.ModalFactors}
}

// setRatePremium sets a rate_per_1000 premium, once per policy, in place of
// the record's: the model point's ModalPremium becomes the policy year 1
// premium per payment, (rate × face ÷ 1,000 + fee) × the mode's factor
// (ratePayment); a later year's, when the rates step by policy year, is
// read in modalPremiumIn (steppedRates). A single premium is the policy
// year 1 rate × face ÷ 1,000 + fee. Nothing for another type or a policy
// with no premium mode (paid up).
//
// The face is the face at issue (faceAtIssue, on the record's face pattern
// or, when it has none, face, the basis'), or premium_face when the record
// gives it: a face that grows, or a face schedule, does not change the
// premium.
func (mp *ModelPoint) setRatePremium(face *FacePattern) {
	p := mp.Premium
	if p == nil || p.Type != RatePer1000Premium || mp.PremiumMode == "" || len(p.RatePer1000) == 0 {
		return
	}
	if mp.Traditional.FacePattern != nil {
		face = mp.Traditional.FacePattern
	}
	mp.rateFace = mp.faceAtIssue(face)
	mp.ModalPremium = mp.ratePayment(p, 1)
}

// faceAtIssue is the face per policy at issue (policy month 0) on the face
// pattern p: Face, in force in faceMonth, moved back along the pattern, as
// FaceAt moves it. Face itself when faceMonth is issue or the face is
// level.
func (mp *ModelPoint) faceAtIssue(p *FacePattern) float64 {
	at := mp.faceMonth()
	if at == 0 {
		return mp.Face
	}
	now := p.Multiple(mp.FaceGrowth, at)
	if now <= 0 {
		return 0
	}
	issue := p.Multiple(mp.FaceGrowth, 0)
	if issue == now {
		return mp.Face
	}
	return mp.Face * issue / now
}

// steppedRates reports whether the pattern is a rate_per_1000 premium
// whose rates change by policy year.
func (p *PremiumPattern) steppedRates() bool {
	return p.Type == RatePer1000Premium && len(p.RatePer1000) > 1 && assumptions.Stepped(p.RatePer1000)
}

// ratePayment is a rate_per_1000 premium per payment in a 1-based policy
// year, before the scale: the annual premium (rateAnnual) times the mode's
// factor, or ÷ payments a year when none is given (1 for a single
// premium).
func (mp *ModelPoint) ratePayment(p *PremiumPattern, policyYear int) float64 {
	face := mp.rateFace                // the face at issue (setRatePremium)
	if f := mp.PremiumFace; f != nil { // the face it was priced on (premium_face)
		face = *f
	}
	annual := rateAnnual(p.RatePer1000, p.PolicyFee, face, policyYear)
	if mp.PremiumMode == Single {
		return annual
	}
	ppy := mp.PremiumMode.PaymentsPerYear()
	if f, ok := p.ModalFactors.Factor(ppy); ok {
		return annual * f
	}
	return annual / float64(ppy)
}

// premiumPattern is the pattern that applies to the policy: nil for a single
// premium or paid-up policy, or one with no pattern.
func (mp *ModelPoint) premiumPattern() *PremiumPattern {
	if mp.Premium == nil || !mp.patterned() {
		return nil
	}
	return mp.Premium
}

// patterned reports whether the policy's premiums go through its pattern:
// periodic premiums, or, with OnePayYear, a mode over one pay year.
func (mp *ModelPoint) patterned() bool {
	return mp.PeriodicPremiums() || mp.Premium != nil && mp.Premium.OnePayYear && mp.PremiumMode != "" && mp.PremiumMode != Single && mp.PayYears == 1
}

// premiumsOnAV reports whether the policy's premiums are a share of its
// account value, so premiums before the projection start cannot be rebuilt.
func (mp *ModelPoint) premiumsOnAV() bool {
	p := mp.premiumPattern()
	return p != nil && p.Type == FixedPctPremium && p.PctOf == PremiumOnAccountValue
}

// PremiumAt is the premium per policy due at the start of a policy month (0
// when none is due), from the premium module. av is the account value per
// policy at the start of the month, which only a % of account value premium
// reads; the face, which a % of face or an ART premium reads, comes from
// FaceAt.
func (mp *ModelPoint) PremiumAt(policyMonth int, av float64) float64 {
	return mp.premiumOn(policyMonth, mp.premiumFaceAt(policyMonth), av)
}

// plannedPremiumAt is PremiumAt before persistency: the premium each payer
// pays (plannedPremiumOn).
func (mp *ModelPoint) plannedPremiumAt(policyMonth int, av float64) float64 {
	return mp.plannedPremiumOn(policyMonth, mp.premiumFaceAt(policyMonth), av)
}

// premiumFaceAt is the face a premium due at the start of a policy month
// reads (a % of face or an ART premium), 0 for any other.
func (mp *ModelPoint) premiumFaceAt(policyMonth int) float64 {
	if p := mp.premiumPattern(); mp.PremiumDue(policyMonth) && (mp.onART(policyMonth) || p != nil && p.Type == FixedPctPremium && p.PctOf == PremiumOnFace) {
		return mp.FaceAt(policyMonth)
	}
	return 0
}

// FirstYearPremium is the premiums per policy due in the 12 policy months
// from policy month paidMonths (the record's PaidMonths: the first premium
// projected; from issue for one issued after the projection start), from
// the premium module as the projection takes them: the line's premium
// pattern (b's, when the record has none of its own) with its scale by
// policy year, fixed_pct and rate_per_1000, on the basis' face pattern (as
// projectTraditional resolves it) moved from the record's face at
// durationMonths (its months since issue at the projection start) and the
// record's account value; a post-level term record on the basis' ART
// premiums once its level term ends, none after its cover ends. A record b
// has no basis for is ModalPremium × payments a year while premiums are
// due.
func FirstYearPremium(mp *ModelPoint, b *assumptions.Basis, durationMonths, paidMonths int) float64 {
	from := max(paidMonths, 0)
	defer func(d, paid int, p *PremiumPattern, art *artPremiums, face *FacePattern, prem, rateFace float64) {
		mp.DurationMonths, mp.PaidMonths, mp.Premium, mp.art, mp.Traditional.FacePattern, mp.ModalPremium, mp.rateFace = d, paid, p, art, face, prem, rateFace
	}(mp.DurationMonths, mp.PaidMonths, mp.Premium, mp.art, mp.Traditional.FacePattern, mp.ModalPremium, mp.rateFace) // the record is left as read
	mp.DurationMonths, mp.PaidMonths = max(durationMonths, 0), from
	if b != nil {
		pb, err := b.For(mp.Policy())
		if err != nil {
			if from >= mp.PayYears*12 {
				return 0
			}
			return mp.ModalPremium * float64(mp.PremiumMode.PaymentsPerYear())
		}
		if mp.Premium == nil && pb.Premium != nil {
			mp.Premium = premiumPatternFromBasis(pb.Premium)
		}
		if mp.Traditional.FacePattern == nil && pb.DeathBenefit != nil {
			if p, err := facePatternFromSpec(pb.DeathBenefit); err == nil {
				mp.Traditional.FacePattern = p
			}
		}
		mp.setRatePremium(nil)
		if mp.Traditional.PLTToAge > 0 && pb.PLT != nil && mp.art == nil {
			mp.setARTPremiums(*pb.PLT)
		}
	}
	sum := 0.0
	for m := from; m < from+12; m++ {
		sum += mp.PremiumAt(m, mp.AccountValue.Value)
	}
	return sum
}

// premiumOn is PremiumAt with the face at the start of the month given: the
// premium each payer pays (plannedPremiumOn) times the share of policies
// paying it (premiumShare), an expected value per policy.
func (mp *ModelPoint) premiumOn(policyMonth int, face, av float64) float64 {
	return mp.plannedPremiumOn(policyMonth, face, av) * mp.premiumShare(policyMonth)
}

// premiumShare is the share of policies paying the premium due in a policy
// month: the pattern's Persistency in its policy year, or 1 for a premium
// paid exactly (an exact pattern's, an ART premium) or without one.
func (mp *ModelPoint) premiumShare(policyMonth int) float64 {
	p := mp.premiumPattern()
	if p == nil || len(p.Persistency) == 0 || p.exact() && p.Type != FixedPctPremium || mp.onART(policyMonth) {
		return 1
	}
	return p.Persistency.AtMonth(p.PersistencyIndex, policyMonth)
}

// plannedPremiumOn is the premium per payer due in a policy month, with the
// face at the start of the month given: premiumOn before persistency. A
// commission or load split at a target premium splits it (targetSplit).
func (mp *ModelPoint) plannedPremiumOn(policyMonth int, face, av float64) float64 {
	if !mp.PremiumDue(policyMonth) {
		return 0
	}
	if mp.onART(policyMonth) {
		return mp.artPayment(policyMonth, face)
	}
	p := mp.premiumPattern()
	if p == nil {
		return mp.modalPremiumIn(policyMonth/12 + 1)
	}
	if p.minimum != nil && p.Type != FixedPctPremium { // exact: no persistency
		return p.minimum.premium(policyMonth, mp.PremiumMode.PaymentsPerYear())
	}
	if p.AnnualAmount != nil && p.Type != FixedPctPremium { // exact: no persistency
		if p.AnnualInAdvance {
			if policyMonth%12 != 0 {
				return 0
			}
			return p.AnnualAmount(policyMonth/12 + 1)
		}
		return p.AnnualAmount(policyMonth/12+1) / float64(mp.PremiumMode.PaymentsPerYear())
	}
	prem := mp.modalPremiumIn(policyMonth/12 + 1)
	if p.Type == FixedPctPremium {
		base := face
		if p.PctOf == PremiumOnAccountValue {
			base = av
		}
		prem = p.PctByPolicyYear.AtMonth(p.PctIndex, policyMonth) * base / float64(mp.PremiumMode.PaymentsPerYear())
	}
	return prem
}

// rateAnnual is a rate_per_1000 annual premium in a 1-based policy year:
// rate × face ÷ 1,000 + fee.
func rateAnnual(rates assumptions.RepeatingVector, fee, face float64, policyYear int) float64 {
	return rates.At(policyYear)*face/1000 + fee
}

// RateAnnualPremium is a new business cell's annual premium on a
// rate_per_1000 basis (p, the cell's premium block): the policy year 1
// annual premium, rate × face ÷ 1,000 + fee, times the annual mode's factor
// (1 when none is given) and the policy year 1 scale; a single premium is
// the policy year 1 rate × face ÷ 1,000 + fee. 0 for another type.
func RateAnnualPremium(mp *ModelPoint, p *assumptions.PolicyPremium) float64 {
	if p == nil || p.Type != assumptions.RatePer1000 {
		return 0
	}
	annual := rateAnnual(p.RatePer1000, p.PolicyFee, mp.Face, 1)
	if mp.PremiumMode == Single {
		return annual
	}
	if f, ok := p.ModalFactors.Factor(1); ok {
		annual *= f
	}
	if len(p.ScaleByPolicyYear) > 0 {
		annual *= p.ScaleByPolicyYear.At(1)
	}
	return annual
}

// modalPremiumIn is a fixed_amount (or rate_per_1000) premium per payment
// in a 1-based policy year, before persistency: the record's schedule, else
// ModalPremium (the year's ratePayment, for rates stepping by policy year)
// × the pattern's scale. A single premium is ModalPremium.
func (mp *ModelPoint) modalPremiumIn(policyYear int) float64 {
	if s := mp.PremiumByPolicyYear; len(s) > 0 && mp.PeriodicPremiums() {
		return s.At(policyYear)
	}
	p := mp.premiumPattern()
	if p == nil {
		return mp.ModalPremium
	}
	prem := mp.ModalPremium
	if policyYear > 1 && p.steppedRates() {
		prem = mp.ratePayment(p, policyYear)
	}
	if len(p.ScaleByPolicyYear) > 0 {
		return prem * p.ScaleByPolicyYear.At(policyYear)
	}
	return prem
}

// Premium pattern names, for the policy summary.
const (
	PatternLevel     = "level"     // modal_premium every year
	PatternScaled    = "scaled"    // modal_premium × the basis' scale by policy year
	PatternScheduled = "scheduled" // the record's modal_premium_by_policy_year
	PatternRates     = "rates"     // a rate_per_1000 premium whose rates step by policy year
)

// PremiumPatternName is how the policy's periodic premium runs by policy
// year: PatternScheduled, PatternScaled, PatternRates or PatternLevel (also
// for a single premium, a % premium, ART premiums or a UL paying its
// minimum premium, none of which is scaled).
func (mp *ModelPoint) PremiumPatternName() string {
	if !mp.patterned() {
		return PatternLevel
	}
	if len(mp.PremiumByPolicyYear) > 0 {
		return PatternScheduled
	}
	p := mp.premiumPattern()
	if p != nil && !p.exact() && p.Type != FixedPctPremium && !assumptions.LevelScale(p.ScaleByPolicyYear) {
		return PatternScaled
	}
	if p != nil && p.steppedRates() {
		return PatternRates
	}
	return PatternLevel
}

// levelPremiumNonforfeiture lists the products whose cash values can come
// from the engine's nonforfeiture basis (projectTraditional).
var levelPremiumNonforfeiture = []string{ProductPreneed, ProductWholeLife, ProductTerm, ProductEndowment}

// ModifiedPremiumBasis is a nonforfeiture basis that may take modified
// premiums (the SNFL basis with premium_pattern: uniform_percentage).
type ModifiedPremiumBasis interface {
	TakesModifiedPremiums() bool
}

// TakesModifiedPremiums reports whether a nonforfeiture basis takes
// modified premiums; false for one that does not say.
func TakesModifiedPremiums(nf NonforfeitureBasis) bool {
	m, ok := nf.(ModifiedPremiumBasis)
	return ok && m.TakesModifiedPremiums()
}

// errModifiedNonforfeiture is the refusal of a modified premium on a level
// premium nonforfeiture basis.
const errModifiedNonforfeiture = "the SNFL nonforfeiture basis does not take modified premiums unless it sets premium_pattern: uniform_percentage; set it there, give the line cash_values rules without nonforfeiture_minimum, or nonforfeiture: none"

// CheckModifiedPremiums checks a line's basis, when the line has a
// nonforfeiture basis, as it loads: a premium scale that is not level (or a
// fixed_pct of face, or a rate table, stepping by policy year) is an
// error when every policy's cash value is the nonforfeiture minimum (or
// includes it). Records with their own schedule, and rules that differ by
// policy, are checked per policy as they are projected.
func CheckModifiedPremiums(product string, b *assumptions.Basis) error {
	if b.Premium == nil || !b.Premium.Modified() && !b.Premium.SteppedPct() && !b.Premium.SteppedRates() || !slices.Contains(levelPremiumNonforfeiture, product) {
		return nil
	}
	rules := b.CashValues.Values()
	for _, r := range rules {
		if !specUsesMinimum(r) {
			return nil
		}
	}
	if b.Premium.SteppedRates() { // a rate_per_1000 premium stepping by policy year
		return fmt.Errorf("premium.rate_table: %s", errModifiedNonforfeiture)
	}
	if !b.Premium.Modified() { // a fixed_pct of face stepping by policy year
		return fmt.Errorf("premium.pct_by_policy_year: %s", errModifiedNonforfeiture)
	}
	return fmt.Errorf("premium.scale_by_policy_year: %s", errModifiedNonforfeiture)
}

// modifiedPremium reports whether the policy's premium is modified for the
// nonforfeiture basis: not level by its pattern, or a fixed_pct of face
// stepping by policy year.
func (mp *ModelPoint) modifiedPremium() bool {
	if mp.PremiumPatternName() != PatternLevel {
		return true
	}
	p := mp.premiumPattern()
	return mp.patterned() && p != nil && p.Type == FixedPctPremium && p.PctOf == PremiumOnFace && assumptions.Stepped(p.PctByPolicyYear)
}

// checkModifiedNonforfeiture refuses a policy with a modified premium whose
// cash value is (or includes) the minimum from the engine's nonforfeiture
// basis.
func (e *Engine) checkModifiedNonforfeiture(mp *ModelPoint, pb *assumptions.PolicyBasis) error {
	if e.nonforf == nil || !mp.modifiedPremium() || !slices.Contains(levelPremiumNonforfeiture, e.cfg.Product) || TakesModifiedPremiums(e.nonforf) {
		return nil
	}
	cvb := e.cashValues
	if cvb == nil && pb.CashValues != nil {
		cvb = e.specCV[pb.CashValues]
	}
	if cvb != nil && !usesMinimum(cvb.Paid) {
		return nil
	}
	if mp.PremiumPatternName() == PatternLevel { // a fixed_pct of face stepping by policy year
		return fmt.Errorf("%s: premium pct_by_policy_year steps: %s", mp.ID, errModifiedNonforfeiture)
	}
	return fmt.Errorf("%s: premium %s: %s", mp.ID, mp.PremiumPatternName(), errModifiedNonforfeiture)
}

// specUsesMinimum reports whether a cash value rule is, or is made of, the
// nonforfeiture minimum; no rule (nil) is the minimum.
func specUsesMinimum(s *assumptions.CashValueSpec) bool {
	if s == nil || s.Kind == assumptions.CVNonforfeitureMinimum {
		return true
	}
	return slices.ContainsFunc(s.Of, func(p *assumptions.CashValueSpec) bool { return p != nil && specUsesMinimum(p) })
}

// usesMinimum is specUsesMinimum for a built cash value.
func usesMinimum(cv CashValue) bool {
	if _, ok := cv.(NonforfeitureMinimum); ok {
		return true
	}
	if g, ok := cv.(cashValueGroup); ok {
		return slices.ContainsFunc(g.Parts(), usesMinimum)
	}
	return false
}

// artPremiums is the premium module's post-level-term phase: ART premiums
// from the end of the level term.
type artPremiums struct {
	from  int                  // policy month the ART premiums start: the end of the level term
	end   int                  // policy month all cover ends (EndMonths): no ART premium from it
	scale assumptions.ARTScale // annual ART premium per 1,000 of face by attained age
	fee   float64              // annual policy fee on the ART premium
	// levelFee is the policy fee in the level premium, which the study jump
	// ratio takes out.
	levelFee float64
	factors  assumptions.ModalFactors
	basis    assumptions.JumpRatioBasis
	// plt is the policy's resolved post-level basis, the guaranteed scale
	// in it (read by the statutory reserve, PostLevelScales).
	plt assumptions.PolicyPLT
}

// setARTPremiums starts ART premiums, on the post-level-term basis plt, at
// the end of the level term.
func (mp *ModelPoint) setARTPremiums(plt assumptions.PolicyPLT) {
	mp.art = &artPremiums{from: mp.CoverageMonths(), end: mp.EndMonths(), scale: plt.ART, fee: plt.ARTFee, levelFee: plt.LevelFee,
		factors: plt.ModalFactors, basis: plt.JumpBasis, plt: plt}
}

// PostLevelScales is a post-level term policy's resolved post-level basis
// (the current ART scale and fee the projection charges, and the
// guaranteed scale, PolicyPLT.HasGuaranteed), for the statutory reserve
// (us_stat, Model 830); ok is false for a policy with no post-level phase
// set up by a projection.
func (mp *ModelPoint) PostLevelScales() (plt assumptions.PolicyPLT, ok bool) {
	if mp.art == nil {
		return assumptions.PolicyPLT{}, false
	}
	return mp.art.plt, true
}

// onART reports whether a policy month is in the post-level-term phase.
func (mp *ModelPoint) onART(policyMonth int) bool {
	return mp.art != nil && policyMonth >= mp.art.from
}

// artRate is the annual ART premium per 1,000 of face at the attained age
// in the policy year of a policy month, or 0 before the post-level term
// and from the end of its cover.
func (mp *ModelPoint) artRate(policyMonth int) float64 {
	if !mp.onART(policyMonth) || policyMonth >= mp.art.end {
		return 0
	}
	rate, _ := mp.art.scale.Rate(mp.IssueAge + policyMonth/12)
	return rate
}

// artAnnual is the annual ART premium for a face in the policy year of a
// policy month: ART(x) ÷ 1,000 × face + fee.
func (mp *ModelPoint) artAnnual(policyMonth int, face float64) float64 {
	return mp.artRate(policyMonth)/1000*face + mp.art.fee
}

// artPayment is one ART premium: the annual premium × the mode's factor,
// or ÷ payments a year when no factor is given.
func (mp *ModelPoint) artPayment(policyMonth int, face float64) float64 {
	ppy := mp.PremiumMode.PaymentsPerYear()
	if f, ok := mp.art.factors.Factor(ppy); ok {
		return mp.artAnnual(policyMonth, face) * f
	}
	return mp.artAnnual(policyMonth, face) / float64(ppy)
}

// artAnnualPaid is the first jump's ART premium under gross_annual: the
// annual ART premium for the face as the policyholder pays it, the ART
// payment (after the mode's factor, with the fee) × payments a year, on the
// footing of levelAnnualPremium. With no factor for the mode (the even
// split) that is the annual ART premium itself.
func (mp *ModelPoint) artAnnualPaid(policyMonth int) float64 {
	ppy := mp.PremiumMode.PaymentsPerYear()
	if f, ok := mp.art.factors.Factor(ppy); ok {
		return mp.artAnnual(policyMonth, mp.Face) * f * float64(ppy)
	}
	return mp.artRate(policyMonth)/1000*mp.Face + mp.art.fee
}

// levelAnnualPremium is the annual premium in the last year of the level
// term: the last level premium × payments a year. It is what the first ART
// premium jumps from.
func (mp *ModelPoint) levelAnnualPremium() float64 {
	last := mp.CoverageMonths() - mp.PremiumMode.MonthsBetweenPayments()
	return mp.PremiumAt(last, 0) * float64(mp.PremiumMode.PaymentsPerYear())
}

// levelAnnualOnAnnualMode is the level annual premium the study jump ratio
// uses: the last level premium ÷ the mode's factor (art_modal_factors), so
// the mode does not move the ratio; with no factor for the mode, the last
// level premium × payments a year.
func (mp *ModelPoint) levelAnnualOnAnnualMode() float64 {
	if f, ok := mp.art.factors.Factor(mp.PremiumMode.PaymentsPerYear()); ok {
		last := mp.CoverageMonths() - mp.PremiumMode.MonthsBetweenPayments()
		return mp.PremiumAt(last, 0) / f
	}
	return mp.levelAnnualPremium()
}

// premiumJump is the premium jump ratio at the policy anniversary at the
// start of policy month m, and whether it is the first jump, from the level
// premium to ART. Only the post-level-term phase has jumps: the ratio is 0
// at any other month, and at the end of cover. With x the attained age at
// m, under gross_annual
//
//	first jump:  (ART(x) ÷ 1,000 × face + fee) × factor × payments a year ÷ levelAnnualPremium
//	later jumps: (ART(x) ÷ 1,000 × face + fee) ÷ (ART(x − 1) ÷ 1,000 × face + fee)
//
// both premiums as the policyholder pays them, annualized after the modal
// factors (art_modal_factors; with none for the mode, factor × payments a
// year is 1) and with the policy fees (artAnnualPaid); in the later jumps
// the factor cancels, and with no fee the ratio is ART(x) ÷ ART(x − 1),
// the level face canceling. Under
// per_1000_excluding_fee
//
//	first jump:  ART(x) ÷ ((levelAnnualOnAnnualMode − level fee) × 1,000 ÷ face)
//	later jumps: ART(x) ÷ ART(x − 1)
//
// +Inf from a zero premium.
func (mp *ModelPoint) premiumJump(m int) (ratio float64, first bool) {
	a := mp.art
	if a == nil || m < a.from || m >= mp.EndMonths() || (m-a.from)%12 != 0 {
		return 0, false
	}
	now := mp.artRate(m)
	study := a.basis == assumptions.PerThousandExFee
	if m == a.from {
		if study {
			return now / ((mp.levelAnnualOnAnnualMode() - a.levelFee) * 1000 / mp.Face), true
		}
		return mp.artAnnualPaid(m) / mp.levelAnnualPremium(), true
	}
	prev := mp.artRate(m - 12)
	if a.fee != 0 && !study {
		now, prev = mp.artAnnual(m, mp.Face), mp.artAnnual(m-12, mp.Face)
	}
	switch {
	case prev > 0:
		ratio = now / prev
	case now > 0:
		ratio = math.Inf(1)
	}
	return ratio, false
}

// premiumLoads is a policy's front-end load and bonus rates month by month:
// premiumCharges, plus the load split at target and the charge per premium
// (PremiumPattern.LoadSplit, PerPremiumCharge) as a share of the month's
// premium. It keeps the premiums paid in the policy year for the split, so
// it is called once a month, in order, from the projection start.
type premiumLoads struct {
	mp    *ModelPoint
	split *targetSplit // nil without a LoadSplit
	// alt, when set, is the pattern whose loads these are in place of the
	// model point's, on the model point's premiums: a UL's current or
	// maximum loads (capStep, ulcaps.go). Its premiums come from mp's.
	alt *PremiumPattern
}

// newPremiumLoads is premiumLoads for a policy at its projection start,
// rebuilding the premiums paid in the policy year in progress before then.
func newPremiumLoads(mp *ModelPoint) *premiumLoads {
	l := &premiumLoads{mp: mp}
	if p := mp.premiumPattern(); p != nil && p.LoadSplit != nil {
		l.split = newTargetSplit(*p.LoadSplit, mp.DurationMonths, paidInPolicyYear(mp))
	}
	return l
}

// newPremiumLoadsOn is premiumLoads on another pattern's loads, alt (its
// FrontEndLoad, LoadSplit and PerPremiumCharge, with the model point's
// Persistency): what those loads take from the model point's premiums.
// For a model point whose premiums go through its pattern (a UL's).
func newPremiumLoadsOn(mp *ModelPoint, alt *PremiumPattern) *premiumLoads {
	l := &premiumLoads{mp: mp, alt: alt}
	if alt.LoadSplit != nil {
		l.split = newTargetSplit(*alt.LoadSplit, mp.DurationMonths, paidInPolicyYear(mp))
	}
	return l
}

// charges returns the load and bonus rates on the premium per policy paid
// in policy month dur: planned, the premium each payer pays, times share,
// the share of policies paying it (premiumShare). A load split at target
// splits each payer's premium.
func (l *premiumLoads) charges(dur int, planned, share float64) (load, bonus float64) {
	policyYear := dur/12 + 1
	var p *PremiumPattern
	if l.alt != nil {
		p = l.alt
		load, bonus = p.FrontEndLoad.AtMonth(p.FrontEndLoadIndex, dur), p.Bonus.AtMonth(p.BonusIndex, dur)
	} else {
		load, bonus = l.mp.premiumCharges(dur)
		p = l.mp.premiumPattern()
	}
	premium := planned * share
	if p == nil || premium <= 0 {
		return load, bonus
	}
	if l.split != nil {
		load += l.split.rate(policyYear, planned, share)
	}
	if c := p.PerPremiumCharge; c > 0 {
		load += p.perPremium(c, dur, premium) / premium
	}
	return load, bonus
}

// perPremium is a charge per premium c on the premium per policy paid in a
// policy year (in policy month dur), premium: c on each policy paying
// (the premium's persistency, for a pattern at expected values), at most
// the premium.
func (p *PremiumPattern) perPremium(c float64, dur int, premium float64) float64 {
	paid := 1.0 // the share of policies paying: the premium's persistency
	if len(p.Persistency) > 0 && !p.exact() {
		paid = p.Persistency.AtMonth(p.PersistencyIndex, dur)
	}
	return math.Min(c*paid, premium)
}

// premiumCharges returns the front-end load and premium bonus rates, as
// shares of each premium, in policy month dur (policy year dur/12 + 1).
func (mp *ModelPoint) premiumCharges(dur int) (load, bonus float64) {
	p := mp.premiumPattern()
	if p == nil && mp.Premium != nil && mp.Premium.SingleCharges {
		p = mp.Premium
	}
	if p == nil {
		return 0, 0
	}
	return p.FrontEndLoad.AtMonth(p.FrontEndLoadIndex, dur), p.Bonus.AtMonth(p.BonusIndex, dur)
}

// validatePremium checks the premium pattern for a contract with no account
// value (traditional life): a % of face premium only, and no load or bonus.
func (mp *ModelPoint) validatePremium() error {
	p := mp.premiumPattern()
	if p == nil {
		return nil
	}
	if err := p.Validate(); err != nil {
		return fmt.Errorf("%s: premium: %w", mp.ID, err)
	}
	switch {
	case p.Type == FixedPctPremium && p.PctOf == PremiumOnAccountValue:
		return fieldErr(fmt.Errorf("%s: a %% of account value premium needs an account value contract", mp.ID), "modal_premium")
	case p.hasCharges():
		return fieldErr(fmt.Errorf("%s: a front-end load or premium bonus needs an account value contract", mp.ID), "modal_premium")
	}
	return nil
}

// validatePremiumSchedule checks a record's premium by policy year
// (modal_premium_by_policy_year): no negatives, periodic premiums only, a
// first entry equal to modal_premium (within 0.01, so an extract carrying
// both stays consistent), a fixed_amount premium type (checked first), and
// not with another pattern of its own (ART
// premiums after a level term, or a UL paying its guarantee's minimum).
func (mp *ModelPoint) validatePremiumSchedule() error {
	s := mp.PremiumByPolicyYear
	if len(s) == 0 {
		return nil
	}
	const key = "modal_premium_by_policy_year"
	if err := yamlx.NonNegatives(mp.ID+": "+key, s); err != nil {
		return fieldErr(err, key)
	}
	// The premium type first: with another type the modal premium is that
	// type's, so a first entry that differs from it says nothing.
	if p := mp.premiumPattern(); p != nil && p.Type != "" && p.Type != FixedAmountPremium {
		return fieldErr(fmt.Errorf("%s: %s replaces a fixed_amount premium; the basis' premium type is %s", mp.ID, key, p.Type), key)
	}
	switch {
	case !mp.PeriodicPremiums():
		return fieldErr(fmt.Errorf("%s: %s applies to periodic premiums only; a single premium (or pay_years 1) is modal_premium, at issue", mp.ID, key), key, "premium_mode", "pay_years")
	case math.Abs(s[0]-mp.ModalPremium) > 0.01:
		return fieldErr(fmt.Errorf("%s: %s starts at %v, but modal_premium is %v; the first entry is the year-1 premium and must equal it", mp.ID, key, s[0], mp.ModalPremium), key, "modal_premium")
	case mp.Traditional.PLTToAge != 0:
		return fieldErr(fmt.Errorf("%s: %s cannot go with plt_to_age: post-level term premiums (ART) are already a pattern of their own", mp.ID, key), key, "plt_to_age")
	case mp.UniversalLife.PremiumPattern == PayMinimum:
		return fieldErr(fmt.Errorf("%s: %s cannot go with premium_pattern minimum, which pays the guarantee's minimum premium instead", mp.ID, key), key, "premium_pattern")
	}
	return nil
}
