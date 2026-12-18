package projection

// Payout annuities (SPIA, and deferred income annuities: a first payment
// long after issue), projected for every policy of a line with product spia.
// The payment schedule — when each payment falls due, its amount with COLA,
// the certain and installment refund periods, the payments made to date — is
// in annuityschedule.go; this file projects the lives against it.
//
// Conventions, for policy month m (0 = the issue month):
//   - States. Contracts are in force at the start of each month in one of five
//     states: both lives alive (joint only), primary only, secondary only
//     (joint only), none alive in the certain period (the certain-only
//     group), and none alive in the installment refund period. A single-life
//     record uses the same states with no second life: its annuitant is the
//     primary, and the both and secondary states stay empty.
//   - Deaths. The lives are independent. Each life's mortality is the line's
//     basis for that life's sex and issue age, with the record's class, smoker
//     status, plan and cohort, from the mortality module (q₁ primary, q₂
//     secondary, monthly). In a month: both → primary only q₂(1−q₁), both →
//     secondary only q₁(1−q₂), both → none q₁q₂, primary only → none q₁,
//     secondary only → none q₂. Deaths are counted per life; Deaths is their
//     sum.
//   - Mortality applies only while a life-contingent payment is still ahead
//     (never for certain; to the last payment for certain_temporary and
//     temporary; always for life). Elsewhere q is 0 and no deaths are counted.
//   - Payments. One falls due on the 1st of a policy month when the schedule
//     says (annuity immediate or due; see annuityschedule.go), paid to the
//     contracts in force at the start of the month, before its deaths, at τ
//     (cash_flow_timing) of the month. In the certain period and the
//     installment refund period every contract is paid the full payment,
//     whoever has died. Otherwise the full payment while both live, and
//     survivor_pct × the payment in a single-survivor state, except the
//     primary alone under reduce_on primary_death, who keeps the full payment.
//     A survivor state that pays nothing (survivor_pct 0) is not entered: the
//     death ends the contract's life-contingent payments.
//   - The death that ends the life-contingent payments (the last life's, or
//     one leaving a survivor who would be paid nothing):
//     in the deferral (the first payment still ahead of it: before the first
//     payment month) with deferral_death_benefit return_of_premium,
//     pays modal_premium (premiums_paid, when the record gives it)
//     accumulated at rop_interest to the cash flow timing, and the
//     contract ends; otherwise, with a certain payment
//     still to come, moves the contract to the certain-only group, paid to
//     the end of the certain period; with an installment refund payment still
//     to come, to the refund group, paid to the end of the refund period
//     (the last payment the remainder of the premium); with a cash refund,
//     pays max(0, premium − payments made to date) as a lump sum, and
//     the contract ends. A return of premium ends the contract, so a
//     deferred annuity can have one before its first payment and a certain
//     period after it; mortality then applies in the deferral even for
//     certain. A refund on a joint annuity with a reduced survivor payment
//     follows its contracts by cohort (refundLedger), each with its own
//     payments made to date. A refund whose payments_to_date are at or above
//     the premium has none left (RefundExhausted): the contract is projected
//     with no refund. Deferral and cash refund benefits are death benefits
//     (DeathBenefits, at τ). Each group expires after its last payment, and
//     every contract after the form's last payment (Expiries).
//   - annuitant_status starts each contract in its state at the valuation
//     date: both_alive (joint default), primary_only, secondary_only, alive
//     (single-life default) or deceased (no life left: the certain-only or
//     refund group, whichever is still paying).
//   - There are no lapses: a SPIA cannot be surrendered, and a basis that
//     gives one a lapse rate is an error (products.go).
//   - The single premium (modal_premium, premium_mode single) is received in
//     the issue month if that is in the projection, with its commission,
//     acquisition expense and premium tax (expenses.go). Maintenance expenses
//     are per contract in force (a life alive, or in the certain-only or
//     refund group).
//   - There is no nonforfeiture basis and no cash value. The reserves are
//     pv_cash_flows, or the US statutory payout reserve (method us_stat,
//     reserves/us_stat_payout.go: the PV of the guaranteed payments on a
//     valuation basis, by annuitant state); cash_value is refused.

import (
	"fmt"
	"maps"
	"math"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// AnnuityBenefitType distinguishes a recurring stream from a single payment.
type AnnuityBenefitType string

const (
	BenefitAnnuity AnnuityBenefitType = ""
	BenefitLumpSum AnnuityBenefitType = "lump_sum"
)

var annuityBenefitTypes = []string{"annuity", "lump_sum"}

// AnnuityForm is the payout form of an annuity.
type AnnuityForm string

const (
	// AnnuityCertain pays for CertainYears whether or not the annuitant lives.
	AnnuityCertain AnnuityForm = "certain"
	// AnnuityCertainTemporary pays for CertainYears whether or not the
	// annuitant lives, then for up to TemporaryYears more while they live.
	AnnuityCertainTemporary AnnuityForm = "certain_temporary"
	// AnnuityLife pays while the annuitant lives; with CertainYears, for
	// that period whether or not they live, then while they live (life
	// with a period certain: what certain_temporary pays with temporary
	// years reaching the mortality table's end).
	AnnuityLife AnnuityForm = "life"
	// AnnuityTemporary pays for up to TemporaryYears while the annuitant
	// lives, with no certain period.
	AnnuityTemporary AnnuityForm = "temporary"
)

// annuityForms are the payout annuity forms, as written.
var annuityForms = []string{string(AnnuityCertain), string(AnnuityCertainTemporary), string(AnnuityLife), string(AnnuityTemporary)}

// ParseAnnuityForm accepts certain, certain_temporary, life or temporary.
func ParseAnnuityForm(s string) (AnnuityForm, error) {
	f, err := yamlx.Choice("annuity_form", s, annuityForms...)
	return AnnuityForm(f), err
}

// annuityFrequencies are the payment frequencies of a payout annuity.
var annuityFrequencies = []string{string(Annual), string(Semiannual), string(Quarterly), string(Monthly)}

// ParseAnnuityFrequency accepts annual, semiannual, quarterly or monthly.
func ParseAnnuityFrequency(s string) (PremiumMode, error) {
	m, err := yamlx.Choice("annuity_frequency", s, annuityFrequencies...)
	return PremiumMode(m), err
}

// ReduceOn is the death that reduces a joint annuity's payment to
// survivor_pct: any death ("", joint and survivor) or the primary's
// (a contingent annuitant).
type ReduceOn string

const (
	ReduceOnAnyDeath     ReduceOn = ""
	ReduceOnPrimaryDeath ReduceOn = "primary_death"
)

// AnnuitantStatus is who is alive at the valuation date.
type AnnuitantStatus string

const (
	StatusAllAlive      AnnuitantStatus = "" // both_alive (joint) or alive (single life)
	StatusPrimaryOnly   AnnuitantStatus = "primary_only"
	StatusSecondaryOnly AnnuitantStatus = "secondary_only"
	StatusDeceased      AnnuitantStatus = "deceased"
)

// PaymentTiming is when in its interval a payment falls due: an annuity
// immediate's at its end (the first one interval after issue), an annuity
// due's at its start (the first at issue).
type PaymentTiming string

const (
	PaymentImmediate PaymentTiming = "" // annuity immediate: payment_timing immediate
	PaymentDue       PaymentTiming = "due"
)

// oldPaymentTimings are payment_timing's deprecated values and the values
// that replaced them: they still load, and the in-force reader counts the
// records giving them (OldPaymentTimings) for the run's warning; actuarigo
// upgrade rewrites them in a layout.
var oldPaymentTimings = map[string]string{"arrears": "immediate", "advance": "due"}

// DeprecatedPaymentTimings are payment_timing's deprecated values and the
// values that replaced them (arrears: immediate, advance: due), for
// actuarigo upgrade.
func DeprecatedPaymentTimings() map[string]string { return maps.Clone(oldPaymentTimings) }

// OldPaymentTiming is the value replacing a deprecated payment_timing value
// (arrears: immediate, advance: due), and whether s is one (any case,
// spaces around it).
func OldPaymentTiming(s string) (string, bool) {
	v, ok := oldPaymentTimings[strings.ToLower(strings.TrimSpace(s))]
	return v, ok
}

// parsePaymentTiming reads payment_timing: immediate (the default, as a
// blank) or due, or their deprecated values arrears and advance.
func parsePaymentTiming(s string) (PaymentTiming, error) {
	if v, ok := OldPaymentTiming(s); ok {
		s = v
	}
	return parseChoice[PaymentTiming]("payment_timing", s, paymentTimings...)
}

// COLAType is how the cost-of-living increase builds up.
type COLAType string

const (
	COLACompound COLAType = ""
	COLASimple   COLAType = "simple"
)

// RefundType is a refund feature, paid on the death that ends the payments.
type RefundType string

const (
	RefundNone        RefundType = ""
	RefundCash        RefundType = "cash_refund"
	RefundInstallment RefundType = "installment_refund"
)

// PaymentBasis is what annuity_payment is: the payment at the first payment
// date, or the payment being paid at the valuation date.
type PaymentBasis string

const (
	PaymentOriginal PaymentBasis = ""
	PaymentCurrent  PaymentBasis = "current"
)

// DeferralDeathBenefit is the benefit on a death before the first payment.
type DeferralDeathBenefit string

const (
	DeferralNone            DeferralDeathBenefit = ""
	DeferralReturnOfPremium DeferralDeathBenefit = "return_of_premium"
)

// ImpairmentBasis is the impaired-life valuation mortality of a payout
// annuity's primary life: the US statutory payout reserve's (reserves/
// us_stat_ag9.go). The projection does not read it.
type ImpairmentBasis string

const (
	ImpairmentNone ImpairmentBasis = ""
	ImpairmentIXA  ImpairmentBasis = "ix_a" // AG IX-A: a structured settlement's injured party
	ImpairmentIXC  ImpairmentBasis = "ix_c" // AG IX-C: a medically underwritten SPIA
)

// impairmentBases are impairment_basis' values, as written; the first, a
// blank's, is none.
var impairmentBases = []string{"none", string(ImpairmentIXA), string(ImpairmentIXC)}

// parseChoice reads one of the given values of an in-force field (case
// insensitive); the first is the default and, like a blank, reads as "".
func parseChoice[T ~string](field, s string, values ...string) (T, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	v, err := yamlx.Choice(field, s, values...)
	if err != nil || v == values[0] {
		return "", err
	}
	return T(v), nil
}

// annuitantStatuses are annuitant_status' values, as written.
var annuitantStatuses = []string{"both_alive", string(StatusPrimaryOnly), string(StatusSecondaryOnly), "alive", string(StatusDeceased)}

// parseAnnuitantStatus reads annuitant_status: both_alive and alive are the
// default ("").
func parseAnnuitantStatus(s string) (AnnuitantStatus, error) {
	v, err := yamlx.Choice("annuitant_status", s, annuitantStatuses...)
	if err != nil || v == "both_alive" || v == "alive" {
		return StatusAllAlive, err
	}
	return AnnuitantStatus(v), nil
}

// StatusLabel is annuitant_status as written in the outputs.
func (a *AnnuityTerms) StatusLabel() string {
	switch {
	case a.Status != StatusAllAlive:
		return string(a.Status)
	case a.Joint:
		return "both_alive"
	}
	return "alive"
}

// TimingLabel is payment_timing as written in the outputs.
func (a *AnnuityTerms) TimingLabel() string {
	if a.Timing == PaymentDue {
		return string(PaymentDue)
	}
	return "immediate"
}

// RefundLabel is refund_type as written in the outputs.
func (a *AnnuityTerms) RefundLabel() string {
	if a.Refund == RefundNone {
		return "none"
	}
	return string(a.Refund)
}

// survivorFactors are the shares of the payment paid with only the primary
// alive and with only the secondary alive, outside the certain and refund
// periods.
func (a *AnnuityTerms) survivorFactors() (primary, secondary float64) {
	if !a.Joint || a.ReduceOn == ReduceOnPrimaryDeath {
		return 1, a.SurvivorPct
	}
	return a.SurvivorPct, a.SurvivorPct
}

// SurvivorFactors are the shares of the full payment paid while only the
// primary, or only the secondary, is alive (survivorFactors): what a reserve
// method values the single-survivor states at.
func (a *AnnuityTerms) SurvivorFactors() (primary, secondary float64) { return a.survivorFactors() }

// ReducedRefund reports whether the projection follows the annuity's
// contracts by cohort (reducedRefund).
func (a *AnnuityTerms) ReducedRefund() bool { return a.reducedRefund() }

// reducedRefund reports whether the annuity has a refund and a survivor
// state paid a reduced (but not zero) payment, so that the payments made to
// date depend on when the first death was: its contracts are followed by
// cohort (refundLedger).
func (a *AnnuityTerms) reducedRefund() bool {
	if a.Refund == RefundNone || !a.Joint {
		return false
	}
	fP, fS := a.survivorFactors()
	return (fP > 0 && fP < 1) || (fS > 0 && fS < 1)
}

// needsPaymentsToDate reports whether the record must give payments_to_date:
// a reduced refund (reducedRefund) with a life dead at the valuation date,
// or any refund under payment_basis current (the schedule before the
// valuation date cannot be rebuilt from an inferred original payment).
func (a *AnnuityTerms) needsPaymentsToDate() bool {
	return (a.reducedRefund() && a.Status != StatusAllAlive) || (a.Refund != RefundNone && a.PaymentBasis == PaymentCurrent)
}

// RefundExhausted reports whether the record's refund has nothing left: a
// cash or installment refund whose payments_to_date are at or above the
// single premium. The contract is then a plain life annuity from the
// projection start (projectAnnuity drops the refund); the load report
// counts these records.
func (mp *ModelPoint) RefundExhausted() bool {
	a := &mp.Annuity
	return a.Refund != RefundNone && a.PaymentsToDateGiven && a.PaymentsToDate >= mp.annuityPremium()
}

// annuityPremium is the single premium a payout annuity's refunds and its
// death benefit before the first payment are measured against: the
// record's premiums_paid when it gives it (only a record in force does,
// Engine.prepare), else modal_premium.
func (mp *ModelPoint) annuityPremium() float64 {
	if mp.PremiumsPaid != nil {
		return *mp.PremiumsPaid
	}
	return mp.ModalPremium
}

// AnnuityPremium is the single premium a payout annuity's refunds and its
// deferral death benefit return (annuityPremium).
func (mp *ModelPoint) AnnuityPremium() float64 { return mp.annuityPremium() }

// SecondPolicy is the second life's attributes: its own sex and issue age,
// with the record's plan, class, smoker status and cohort.
func (mp *ModelPoint) SecondPolicy() assumptions.Policy {
	p := mp.Policy()
	p.Sex, p.IssueAge = mp.Annuity.JointSex, mp.Annuity.JointIssueAge
	return p
}

// secondPolicy is the second life's attributes for its assumptions: its own
// sex and issue age, with the record's plan, class, smoker status and cohort.
func (mp *ModelPoint) secondPolicy() assumptions.Policy { return mp.SecondPolicy() }

// validateAnnuity checks a payout annuity's inputs, one rule per message.
func (mp *ModelPoint) validateAnnuity() error {
	a := &mp.Annuity
	years := func(err error) error { return fieldErr(err, "annuity_form", "certain_years", "temporary_years") }
	if err := mp.checkSettlementTerms(); err != nil {
		return err
	}
	// The terms become payment counts (paymentCount): bound them first, so a
	// malformed term cannot wrap to a shorter guarantee on any form.
	switch {
	case a.CertainYears > yamlx.MaxHorizonYears:
		return years(yamlx.OverLimit(mp.ID+": certain_years", a.CertainYears, yamlx.MaxHorizonYears, "a certain period runs within the longest horizon"))
	case a.TemporaryYears > yamlx.MaxHorizonYears:
		return years(yamlx.OverLimit(mp.ID+": temporary_years", a.TemporaryYears, yamlx.MaxHorizonYears, "a temporary period runs within the longest horizon"))
	case a.CertainYears+a.TemporaryYears > yamlx.MaxHorizonYears:
		return years(yamlx.OverLimit(mp.ID+": certain_years + temporary_years", a.CertainYears+a.TemporaryYears, yamlx.MaxHorizonYears, "the certain and temporary periods together run within the longest horizon"))
	}
	switch a.Form {
	case "":
		return needsError(mp.ID, ProductSPIA, fieldAnnuityForm)
	case AnnuityCertain:
		if (a.BenefitType != BenefitLumpSum && a.CertainYears < 1) || a.TemporaryYears != 0 {
			return years(fmt.Errorf("%s: a certain annuity needs certain_years of at least 1 and no temporary_years", mp.ID))
		}
	case AnnuityCertainTemporary:
		if a.CertainYears < 1 || a.TemporaryYears < 1 {
			return years(fmt.Errorf("%s: a certain_temporary annuity needs certain_years and temporary_years of at least 1", mp.ID))
		}
	case AnnuityLife: // with certain_years: life with a period certain (F-9)
		if a.CertainYears < 0 || a.TemporaryYears != 0 {
			return years(fmt.Errorf("%s: a life annuity takes no temporary_years, and its certain_years (a period certain) cannot be negative", mp.ID))
		}
	case AnnuityTemporary:
		if a.CertainYears != 0 || a.TemporaryYears < 1 {
			return fieldErr(fmt.Errorf("%s: a temporary annuity needs temporary_years of at least 1 and no certain_years", mp.ID), "annuity_form", "temporary_years", "certain_years")
		}
	default:
		return fieldErr(yamlx.ChoiceError(mp.ID+": annuity_form", string(a.Form), string(AnnuityCertain), string(AnnuityCertainTemporary), string(AnnuityLife), string(AnnuityTemporary)), "annuity_form")
	}
	var payment error
	if a.Payment != 0 || !mp.blankZero { // blank: 0, the annuity pays nothing (UI02_2a)
		payment = yamlx.Positive(mp.ID+": annuity_payment", a.Payment)
	}
	jointAge := yamlx.NonNegativeInt(mp.ID+": joint_issue_age", a.JointIssueAge)
	survivor := yamlx.Unit(mp.ID+": survivor_pct", a.SurvivorPct)
	cola := yamlx.AboveMinusOne(mp.ID+": cola_rate", a.COLARate)
	simpleCOLA := yamlx.NonNegative(mp.ID+": simple cola_rate", a.COLARate)
	paidToDate := yamlx.NonNegative(mp.ID+": payments_to_date", a.PaymentsToDate)
	ropInterest := yamlx.AboveMinusOne(mp.ID+": rop_interest", a.ROPInterest)
	switch {
	case a.Frequency != Annual && a.Frequency != Semiannual && a.Frequency != Quarterly && a.Frequency != Monthly:
		return fieldErr(yamlx.ChoiceError(mp.ID+": annuity_frequency", string(a.Frequency), annuityFrequencies...), "annuity_frequency")
	case payment != nil:
		return fieldErr(payment, "annuity_payment")
	case mp.PremiumMode != Single:
		return fieldErr(fmt.Errorf("%s: an immediate annuity is single premium (premium_mode single, pay_years 1)", mp.ID), "premium_mode")
	case a.Joint && a.Form == AnnuityCertain:
		return fieldErr(fmt.Errorf("%s: a certain annuity takes no second life (joint_issue_age): no payment depends on either life", mp.ID), "annuity_form", "joint_issue_age")
	case a.Joint && jointAge != nil:
		return fieldErr(jointAge, "joint_issue_age")
	case !a.Joint && a.SurvivorPct != 0:
		return fieldErr(fmt.Errorf("%s: survivor_pct needs a second life (joint_issue_age)", mp.ID), "survivor_pct", "joint_issue_age")
	case !a.Joint && a.ReduceOn != ReduceOnAnyDeath:
		return fieldErr(fmt.Errorf("%s: reduce_on needs a second life (joint_issue_age)", mp.ID), "reduce_on", "joint_issue_age")
	case survivor != nil:
		return fieldErr(survivor, "survivor_pct")
	case !a.Joint && (a.Status == StatusPrimaryOnly || a.Status == StatusSecondaryOnly):
		return fieldErr(fmt.Errorf("%s: annuitant_status %s needs a second life (joint_issue_age); a single life is alive or deceased", mp.ID, a.Status), "annuitant_status", "joint_issue_age")
	case cola != nil:
		return fieldErr(cola, "cola_rate")
	case a.COLAType == COLASimple && simpleCOLA != nil:
		return fieldErr(simpleCOLA, "cola_type", "cola_rate")
	case a.Refund != RefundNone && a.CertainYears != 0:
		return fieldErr(fmt.Errorf("%s: refund_type %s with certain_years: choose one guarantee", mp.ID, a.Refund), "refund_type", "certain_years")
	case a.PaymentsToDateGiven && a.Refund == RefundNone:
		return fieldErr(fmt.Errorf("%s: payments_to_date is read only with a refund_type", mp.ID), "payments_to_date", "refund_type")
	case !a.PaymentsToDateGiven && a.reducedRefund() && a.Status != StatusAllAlive:
		return fieldErr(fmt.Errorf("%s: a refund on a joint annuity with a reduced survivor payment, annuitant_status %s, needs payments_to_date (the payments made depend on when the first death was)", mp.ID, a.Status), "annuitant_status", "payments_to_date")
	case !a.PaymentsToDateGiven && a.needsPaymentsToDate():
		return fieldErr(fmt.Errorf("%s: a refund under payment_basis current needs payments_to_date (the payments made cannot be rebuilt from today's payment)", mp.ID), "payment_basis", "refund_type", "payments_to_date")
	case paidToDate != nil:
		return fieldErr(paidToDate, "payments_to_date")
	case a.DeferralDeathBenefit == DeferralNone && a.ROPInterest != 0:
		return fieldErr(fmt.Errorf("%s: rop_interest needs deferral_death_benefit return_of_premium", mp.ID), "rop_interest", "deferral_death_benefit")
	case ropInterest != nil:
		return fieldErr(ropInterest, "rop_interest")
	}
	if err := a.checkImpairment(mp.ID); err != nil {
		return err
	}
	if err := a.checkLumpSums(mp.ID); err != nil {
		return err
	}
	_, err := mp.firstPaymentMonth()
	return err
}

// checkLumpSums checks lump_sums against the form: a single life, no refund
// and no deferral death benefit (the states that would follow them are not
// projected), and no life-contingent lump sum on a certain annuity.
func (a *AnnuityTerms) checkLumpSums(id string) error {
	if !a.HasLumpSums() {
		return nil
	}
	switch {
	case a.Joint:
		return fieldErr(fmt.Errorf("%s: lump_sums are for a single life, not a joint annuity", id), "lump_sums", "joint_issue_age")
	case a.Refund != RefundNone:
		return fieldErr(fmt.Errorf("%s: lump_sums with refund_type %s: a refund with lump sums is not projected", id, a.Refund), "lump_sums", "refund_type")
	case a.DeferralDeathBenefit != DeferralNone:
		return fieldErr(fmt.Errorf("%s: lump_sums with a deferral death benefit are not projected", id), "lump_sums", "deferral_death_benefit")
	}
	if a.Form == AnnuityCertain {
		for _, l := range a.lumpSums() {
			if l.Life {
				return fieldErr(fmt.Errorf("%s: lump sum in policy month %d is life-contingent (:life), and a certain annuity follows no life", id, l.Month), "lump_sums", "annuity_form")
			}
		}
	}
	return nil
}

// checkImpairment checks the impaired-life fields: impairment_basis ix_a
// with a positive underwritten_life_expectancy, ix_c with a
// medical_le_reduction in [0, 1), and neither field without its basis.
func (a *AnnuityTerms) checkImpairment(id string) error {
	var le error
	if a.UnderwrittenLE != 0 {
		le = yamlx.Positive(id+": underwritten_life_expectancy", a.UnderwrittenLE)
	}
	switch {
	case a.Impairment != ImpairmentNone && a.Impairment != ImpairmentIXA && a.Impairment != ImpairmentIXC:
		return fieldErr(yamlx.ChoiceError(id+": impairment_basis", string(a.Impairment), impairmentBases...), "impairment_basis")
	case a.Impairment == ImpairmentIXA && a.UnderwrittenLE == 0:
		return fieldErr(fmt.Errorf("%s: impairment_basis ix_a needs underwritten_life_expectancy (the medical directors' average life expectancy at issue, in years)", id), "impairment_basis", "underwritten_life_expectancy")
	case a.UnderwrittenLE != 0 && a.Impairment != ImpairmentIXA:
		return fieldErr(fmt.Errorf("%s: underwritten_life_expectancy is read only with impairment_basis ix_a", id), "underwritten_life_expectancy", "impairment_basis")
	case le != nil:
		return fieldErr(le, "underwritten_life_expectancy")
	case a.Impairment == ImpairmentIXC && !a.MedicalLEReductionGiven:
		return fieldErr(fmt.Errorf("%s: impairment_basis ix_c needs medical_le_reduction (the medically supported reduction in life expectancy, a decimal)", id), "impairment_basis", "medical_le_reduction")
	case a.MedicalLEReductionGiven && a.Impairment != ImpairmentIXC:
		return fieldErr(fmt.Errorf("%s: medical_le_reduction is read only with impairment_basis ix_c", id), "medical_le_reduction", "impairment_basis")
	case a.MedicalLEReductionGiven && !(a.MedicalLEReduction >= 0 && a.MedicalLEReduction < 1):
		return fieldErr(fmt.Errorf("%s: medical_le_reduction = %v is outside [0, 1) (a decimal: 0.40 for 40%%)", id, a.MedicalLEReduction), "medical_le_reduction")
	}
	return nil
}

// AnnuityFlows are a payout annuity's own columns, one value per projection
// month (see the top of this file). The states are at the start of the
// month; a single-life record's annuitant is the primary.
type AnnuityFlows struct {
	RatedAgeGradeOff *assumptions.RatedAgeGradeOff // experience grade-off, for the detail output
	Joint            bool                          // the record has a second life
	BothAlive        []float64                     // contracts with both lives alive
	PrimaryOnly      []float64                     // contracts with only the primary alive (every live single-life contract)
	SecondaryOnly    []float64                     // contracts with only the secondary alive
	RefundInForce    []float64                     // contracts with no life left, paid installment refund
	PrimaryDeaths    []float64
	SecondaryDeaths  []float64
	SecondaryQx      []float64 // the secondary's annual q (0 when mortality does not apply)
	SecondaryQxMonth []float64 // and monthly
	// SurvivorPayments are the payments to contracts in a single-survivor
	// state of a joint record, and RefundPayments those to the refund group
	// (both included in AnnuityPayments).
	SurvivorPayments []float64
	RefundPayments   []float64
	// RefundLumpSums (cash refund) and DeferralDeathBenefits (return of
	// premium in the deferral) are paid on death, in DeathBenefits.
	RefundLumpSums        []float64
	DeferralDeathBenefits []float64
	// PaymentAmount is the full payment per contract after COLA, in the
	// months a payment falls due (0 otherwise).
	PaymentAmount []float64
	// ContractsEnded are the contracts whose last paying life dies in the
	// month and that leave with nothing more to pay (those moving to the
	// certain-only or refund groups stay): the exits of the contracts in
	// force, CashFlows.InForce + CertainInForce + RefundInForce, but for
	// the expiries.
	ContractsEnded []float64
}

// annuityFlowCols are AnnuityFlows' monthly columns, by output name, in output order (AnnuityFlowColumns, Values).
var annuityFlowCols = colSet[AnnuityFlows]{
	{"both_alive_bom", func(a *AnnuityFlows) *[]float64 { return &a.BothAlive }, nil},
	{"primary_only_bom", func(a *AnnuityFlows) *[]float64 { return &a.PrimaryOnly }, nil},
	{"secondary_only_bom", func(a *AnnuityFlows) *[]float64 { return &a.SecondaryOnly }, nil},
	{"refund_inforce_bom", func(a *AnnuityFlows) *[]float64 { return &a.RefundInForce }, nil},
	{"primary_deaths", func(a *AnnuityFlows) *[]float64 { return &a.PrimaryDeaths }, nil},
	{"secondary_deaths", func(a *AnnuityFlows) *[]float64 { return &a.SecondaryDeaths }, nil},
	{"secondary_qx_annual", func(a *AnnuityFlows) *[]float64 { return &a.SecondaryQx }, nil},
	{"secondary_qx_monthly", func(a *AnnuityFlows) *[]float64 { return &a.SecondaryQxMonth }, nil},
	{"survivor_payments", func(a *AnnuityFlows) *[]float64 { return &a.SurvivorPayments }, nil},
	{"refund_payments", func(a *AnnuityFlows) *[]float64 { return &a.RefundPayments }, nil},
	{"refund_lump_sums", func(a *AnnuityFlows) *[]float64 { return &a.RefundLumpSums }, nil},
	{"deferral_death_benefits", func(a *AnnuityFlows) *[]float64 { return &a.DeferralDeathBenefits }, nil},
	{"payment_amount", func(a *AnnuityFlows) *[]float64 { return &a.PaymentAmount }, nil},
	{"contracts_ended_on_death", func(a *AnnuityFlows) *[]float64 { return &a.ContractsEnded }, nil},
}

// AnnuityFlowColumns names AnnuityFlows' columns, in the order of Values.
var AnnuityFlowColumns = annuityFlowCols.names()

// Values is month t's columns, in the order of AnnuityFlowColumns; zeros for
// a nil AnnuityFlows (another product).
func (f *AnnuityFlows) Values(t int) []float64 {
	out := make([]float64, len(AnnuityFlowColumns))
	if f != nil {
		for i, c := range annuityFlowCols {
			out[i] = (*c.get(f))[t]
		}
	}
	return out
}

// clone is a deep copy (nil stays nil).
func (f *AnnuityFlows) clone() *AnnuityFlows { return cloneFlows(f, annuityFlowCols) }

// annuityScratch is a CashFlows buffer's working space for payout annuities.
type annuityScratch struct {
	flows    *AnnuityFlows
	schedule PaymentSchedule
	// expense holds the items' inflation indexes not the line's, their
	// steps and their columns (expenseBasis.start).
	expense expenseStore
}

// annuityFlows returns cf's payout annuity columns, zeroed, and sets
// cf.Annuity to them.
func (cf *CashFlows) annuityFlows() (*AnnuityFlows, *PaymentSchedule) {
	n := cf.Len()
	if cf.ann == nil {
		cf.ann = &annuityScratch{}
	}
	f := reuse(&cf.ann.flows, n, annuityFlowCols)
	f.Joint = false
	annuityFlowCols.clear(f)
	cf.Annuity = f
	return f, &cf.ann.schedule
}

// AnnuityAggregate totals the payout annuity columns of a group, for the
// aggregate cash flows.
type AnnuityAggregate struct {
	BothAlive       []float64 // joint contracts with both lives alive, start of month
	SurvivorInForce []float64 // joint contracts with one life alive, start of month
	RefundInForce   []float64 // contracts paid installment refund, start of month
	PrimaryDeaths   []float64
	SecondaryDeaths []float64
	// SurvivorPayments and RefundPayments are included in AnnuityPayments.
	SurvivorPayments []float64
	RefundPayments   []float64
	// DeathBenefits are the deferral return of premium and cash refunds,
	// included in DeathBenefits.
	DeathBenefits []float64
	// ContractsEnded are AnnuityFlows'.
	ContractsEnded []float64
}

// annuityAggCols are AnnuityAggregate's monthly columns, by output name, in output order (AnnuityAggregateColumns, Values).
var annuityAggCols = colSet[AnnuityAggregate]{
	{"both_alive_bom", func(a *AnnuityAggregate) *[]float64 { return &a.BothAlive }, nil},
	{"survivor_inforce_bom", func(a *AnnuityAggregate) *[]float64 { return &a.SurvivorInForce }, nil},
	{"refund_inforce_bom", func(a *AnnuityAggregate) *[]float64 { return &a.RefundInForce }, nil},
	{"primary_deaths", func(a *AnnuityAggregate) *[]float64 { return &a.PrimaryDeaths }, nil},
	{"secondary_deaths", func(a *AnnuityAggregate) *[]float64 { return &a.SecondaryDeaths }, nil},
	{"survivor_payments", func(a *AnnuityAggregate) *[]float64 { return &a.SurvivorPayments }, nil},
	{"refund_payments", func(a *AnnuityAggregate) *[]float64 { return &a.RefundPayments }, nil},
	{"annuity_death_benefits", func(a *AnnuityAggregate) *[]float64 { return &a.DeathBenefits }, nil},
	{"contracts_ended_on_death", func(a *AnnuityAggregate) *[]float64 { return &a.ContractsEnded }, nil},
}

// AnnuityAggregateColumns names AnnuityAggregate's columns, in the order of
// Values.
var AnnuityAggregateColumns = annuityAggCols.names()

// Values is month t's columns, in the order of AnnuityAggregateColumns;
// zeros for a nil AnnuityAggregate (no payout annuity).
func (a *AnnuityAggregate) Values(t int) []float64 {
	out := make([]float64, len(AnnuityAggregateColumns))
	if a != nil {
		for i, c := range annuityAggCols {
			out[i] = (*c.get(a))[t]
		}
	}
	return out
}

func newAnnuityAggregate(n int) *AnnuityAggregate {
	a := &AnnuityAggregate{}
	annuityAggCols.alloc(a, n)
	return a
}

// addPolicy adds one policy's annuity columns (nil for another product) for
// n months, allocating the aggregate on the first; it returns the aggregate.
func (a *AnnuityAggregate) addPolicy(f *AnnuityFlows, n int) *AnnuityAggregate {
	if f == nil {
		return a
	}
	if a == nil {
		a = newAnnuityAggregate(n)
	}
	// By hand: the joint gate, and the pre-sums (one rounding each, as
	// against two adds).
	for t := 0; t < n; t++ {
		if f.Joint {
			a.BothAlive[t] += f.BothAlive[t]
			a.SurvivorInForce[t] += f.PrimaryOnly[t] + f.SecondaryOnly[t]
		}
		a.RefundInForce[t] += f.RefundInForce[t]
		a.PrimaryDeaths[t] += f.PrimaryDeaths[t]
		a.SecondaryDeaths[t] += f.SecondaryDeaths[t]
		a.SurvivorPayments[t] += f.SurvivorPayments[t]
		a.RefundPayments[t] += f.RefundPayments[t]
		a.DeathBenefits[t] += f.DeferralDeathBenefits[t] + f.RefundLumpSums[t]
		a.ContractsEnded[t] += f.ContractsEnded[t]
	}
	return a
}

// merge adds another aggregate's annuity totals (nil for none) for n months;
// it returns the aggregate.
func (a *AnnuityAggregate) merge(o *AnnuityAggregate, n int) *AnnuityAggregate {
	if o == nil {
		return a
	}
	if a == nil {
		a = newAnnuityAggregate(n)
	}
	annuityAggCols.add(a, o)
	return a
}

// annuityStates are the contracts in force in each state (see the top of
// this file).
type annuityStates struct {
	both, primary, secondary float64 // lives alive
	certain, refund          float64 // no life alive
}

// alive is the contracts with a life alive.
func (s *annuityStates) alive() float64 { return s.both + s.primary + s.secondary }

// refundLedger follows the contracts of a joint annuity with a refund and a
// reduced survivor payment (AnnuityTerms.reducedRefund) by cohort, because
// the payments made to date, which the refund returns the rest of, depend
// on when the first death was: each survivor cohort entered its state in
// one month and carries its own payments made to date, and each refund
// cohort its own premium left to repay. A contract whose life-contingent
// payments end pays a cash refund of the premium less its payments made to
// date, or moves to a refund cohort paid the full scheduled payment until
// the premium is repaid (the last payment the remainder), and no longer than
// the form pays. In the deferral, a return of premium takes precedence (the
// engine pays it on ended).
type refundLedger struct {
	fP, fS    float64 // the survivor shares (survivorFactors)
	premium   float64
	cash      bool // a cash refund, else an installment refund
	rop       bool // a return of premium in the deferral
	last      int  // the form's last payment month
	both      float64
	primary   []survivorCohort
	secondary []survivorCohort
	refund    []refundCohort
}

type survivorCohort struct{ count, paid float64 } // paid: per contract, to the start of the month
type refundCohort struct{ count, left float64 }   // left: premium per contract still to repay

// states totals the cohorts.
func (l *refundLedger) states() annuityStates {
	st := annuityStates{both: l.both}
	for _, c := range l.primary {
		st.primary += c.count
	}
	for _, c := range l.secondary {
		st.secondary += c.count
	}
	for _, c := range l.refund {
		st.refund += c.count
	}
	return st
}

// ledgerMonth is one month of a refundLedger.
type ledgerMonth struct {
	deaths1, deaths2               float64
	ended                          float64 // contracts whose life-contingent payments ended
	lumpSums                       float64 // cash refunds
	payments, survivor, refundPaid float64
	expiries                       float64
	exits                          float64 // the contracts ended on death that leave (to no refund cohort)
}

// pay pays the month's payment, if due, to the contracts in force now.
func (l *refundLedger) pay(amount float64, m *ledgerMonth) {
	m.payments += l.both * amount
	for i := range l.primary {
		p := l.fP * amount
		l.primary[i].paid += p
		m.survivor += l.primary[i].count * p
	}
	for i := range l.secondary {
		p := l.fS * amount
		l.secondary[i].paid += p
		m.survivor += l.secondary[i].count * p
	}
	for i := range l.refund {
		p := math.Min(amount, l.refund[i].left)
		l.refund[i].left -= p
		m.refundPaid += l.refund[i].count * p
	}
	m.payments += m.survivor + m.refundPaid
}

// month projects projection month t (policy month dur) with the lives'
// monthly rates q1 and q2.
func (l *refundLedger) month(sch *PaymentSchedule, t, dur int, q1, q2 float64) ledgerMonth {
	var m ledgerMonth
	due, amount := sch.Due[t], sch.Amount[t]
	bothPaid := sch.PaidBefore[t] // a contract with both alive has had every scheduled payment
	// The month's payment, at its start, before its deaths.
	if due {
		l.pay(amount, &m)
		bothPaid += amount
	}
	deferral := sch.Ahead(sch.FirstMonth, dur)
	end := func(count, paid float64) {
		if count == 0 {
			return
		}
		m.ended += count
		switch {
		case l.cash:
			m.lumpSums += count * math.Max(0, l.premium-paid)
			m.exits += count
		case l.premium > paid:
			l.refund = append(l.refund, refundCohort{count, l.premium - paid})
		default:
			m.exits += count
		}
	}
	// Deaths: from both alive, then in each survivor cohort.
	toSecondary, toPrimary, bothDie := l.both*q1*(1-q2), l.both*q2*(1-q1), l.both*q1*q2
	m.deaths1, m.deaths2 = l.both*q1, l.both*q2
	l.both -= toSecondary + toPrimary + bothDie
	var ended []survivorCohort
	ended = append(ended, survivorCohort{bothDie, bothPaid})
	for i := range l.primary {
		d := l.primary[i].count * q1
		m.deaths1 += d
		l.primary[i].count -= d
		ended = append(ended, survivorCohort{d, l.primary[i].paid})
	}
	for i := range l.secondary {
		d := l.secondary[i].count * q2
		m.deaths2 += d
		l.secondary[i].count -= d
		ended = append(ended, survivorCohort{d, l.secondary[i].paid})
	}
	if toPrimary > 0 {
		if l.fP > 0 {
			l.primary = append(l.primary, survivorCohort{toPrimary, bothPaid})
		} else {
			ended = append(ended, survivorCohort{toPrimary, bothPaid})
		}
	}
	if toSecondary > 0 {
		if l.fS > 0 {
			l.secondary = append(l.secondary, survivorCohort{toSecondary, bothPaid})
		} else {
			ended = append(ended, survivorCohort{toSecondary, bothPaid})
		}
	}
	for _, c := range ended {
		if deferral && l.rop {
			m.ended += c.count // the engine pays the return of premium
			m.exits += c.count
			continue
		}
		end(c.count, c.paid)
	}
	// Refund cohorts end with the premium repaid; everything with the
	// form's last payment.
	kept := l.refund[:0]
	for _, c := range l.refund {
		if c.left > 0 && dur < l.last {
			kept = append(kept, c)
		} else {
			m.expiries += c.count
		}
	}
	l.refund = kept
	if dur == l.last {
		st := l.states()
		m.expiries += st.alive()
		l.both, l.primary, l.secondary = 0, nil, nil
	}
	return m
}

// projectAnnuity projects a payout annuity into cf. mp.DurationMonths is set
// and its inputs are validated (projectCashFlows).
func (e *Engine) projectAnnuity(mp ModelPoint, pb *assumptions.PolicyBasis, cf *CashFlows) (Summary, error) {
	cf.reset(e.n, grpCore|grpAnnuity)
	cf.mark(grpROP | grpExits) // in some months
	cf.Product, cf.Timing = e.cfg.Product, uniformTiming(e.tau)
	af, sch := cf.annuityFlows()
	af.RatedAgeGradeOff = pb.Mortality.RatedAgeGradeOff
	a := &mp.Annuity
	record := *a // the record's terms, in the summary
	if mp.RefundExhausted() {
		// No refund left: a plain life annuity from the projection start.
		a.Refund, a.PaymentsToDate, a.PaymentsToDateGiven = RefundNone, 0, false
	}
	dur := mp.DurationMonths
	premium := mp.annuityPremium() // what refunds and the deferral death benefit return
	if err := sch.build(&mp, dur, mp.PaidMonths, e.n); err != nil {
		return Summary{}, err
	}
	lastCertain, lastRefund, last := sch.LastCertainMonth(), sch.LastRefundMonth(), sch.LastMonth()
	// The certain-only group's and the contract's last months, with any
	// lump sums (annuityschedule.go): the certain period's and the form's
	// last payment without them.
	certainEnd, end := sch.CertainGroupEnd(), sch.End()
	lastLife := sch.LifeEnd(a.Form) // the last life-contingent payment or lump sum
	fP, fS := a.survivorFactors()
	pPays, sPays := fP > 0, fS > 0

	// The states at the projection start.
	var st annuityStates
	status := a.Status
	if (status == StatusSecondaryOnly && !sPays) || (status == StatusPrimaryOnly && !pPays) {
		status = StatusDeceased // the survivor is paid nothing
	}
	ropDeferral := a.DeferralDeathBenefit == DeferralReturnOfPremium
	var led *refundLedger
	if a.reducedRefund() {
		led = &refundLedger{fP: fP, fS: fS, premium: premium, cash: a.Refund == RefundCash, rop: ropDeferral, last: last}
		switch {
		case status == StatusPrimaryOnly:
			led.primary = []survivorCohort{{mp.PolicyCount, a.PaymentsToDate}}
		case status == StatusSecondaryOnly:
			led.secondary = []survivorCohort{{mp.PolicyCount, a.PaymentsToDate}}
		case status == StatusDeceased && a.Refund == RefundInstallment && premium > a.PaymentsToDate && last >= dur:
			led.refund = []refundCohort{{mp.PolicyCount, premium - a.PaymentsToDate}}
		case status == StatusDeceased:
			return Summary{}, fmt.Errorf("%s: annuitant_status deceased, and no installment refund payment is left at the projection start", mp.ID)
		default:
			led.both = mp.PolicyCount
		}
		lastRefund = -1 // the ledger follows each refund cohort
		st = led.states()
	}
	switch {
	case led != nil:
	case status == StatusDeceased:
		switch {
		case certainEnd >= dur:
			st.certain = mp.PolicyCount
		case lastRefund >= dur:
			st.refund = mp.PolicyCount
		default:
			return Summary{}, fmt.Errorf("%s: annuitant_status deceased, and no certain or installment refund payment is left at the projection start", mp.ID)
		}
	case status == StatusPrimaryOnly:
		st.primary = mp.PolicyCount
	case status == StatusSecondaryOnly:
		st.secondary = mp.PolicyCount
	default:
		if a.Joint {
			st.both = mp.PolicyCount
		} else {
			st.primary = mp.PolicyCount
		}
	}
	if status != StatusDeceased && end < dur {
		return Summary{}, fmt.Errorf("%s: payments ended %s", mp.ID, endedBefore(dur-end-1))
	}
	af.Joint = a.Joint

	var pb2 assumptions.PolicyBasis
	if a.Joint {
		var err error
		if pb2, err = e.basis.For(mp.secondPolicy()); err != nil {
			return Summary{}, fmt.Errorf("%s: second life: %w", mp.ID, err)
		}
		if err := checkIssueAgeTables(mp.ID+": second life", a.JointIssueAge, &pb2); err != nil {
			return Summary{}, err
		}
	}
	exp := newExpenseBasis(pb)
	exp.start(e, &mp, &cf.ann.expense, &cf.ExpenseFlows, nil, false)
	if err := exp.chargebacks(&mp, pb, &cf.ExpenseFlows); err != nil {
		return Summary{}, err
	}
	var rate, rate2 assumptions.MortalityRate
	qm, q2 := 0.0, 0.0
	mortSched := pb.Mortality.RatedSchedule(mp.IssueAge, a.RatedYears, e.valYear) // rates by month, from the mortality module
	mortSched2 := pb2.Mortality.Schedule(a.JointIssueAge, e.valYear)
	ropGrowth := 1 + a.ROPInterest

	for t := 0; t < e.n; t++ {
		dur := mp.DurationMonths + t
		policyYear := dur/12 + 1
		calYear := e.calYear[t]
		rate, qm, rate2, q2 = assumptions.MortalityRate{}, 0, assumptions.MortalityRate{}, 0
		if sch.Ahead(lastLife, dur) || (ropDeferral && sch.Ahead(sch.FirstMonth, dur)) {
			rate, qm = mortSched.Month(dur, calYear)
			if a.Joint {
				rate2, q2 = mortSched2.Month(dur, calYear)
			}
		}
		bom := st
		inForce := st.alive()

		// Deaths, per life, and the contracts whose life-contingent
		// payments they end.
		// exits are those of them that leave, with no certain or refund
		// payment left to them.
		var deaths1, deaths2, ended, exits float64
		due := sch.Due[t]
		payments, survivor, refundPaid := 0.0, 0.0, 0.0
		deathBenefit := 0.0 // per contract ended
		if led != nil {
			m := led.month(sch, t, dur, qm, q2)
			deaths1, deaths2, payments, survivor, refundPaid = m.deaths1, m.deaths2, m.payments, m.survivor, m.refundPaid
			ended, exits = m.ended, m.exits
			if sch.Ahead(sch.FirstMonth, dur) && ropDeferral {
				deathBenefit = premium * math.Pow(ropGrowth, (float64(dur)+e.tau)/12) // to the cash flow timing, when it is paid (F-10)
				cf.ROPAmount[t] = deathBenefit
				af.DeferralDeathBenefits[t] = m.ended * deathBenefit
			} else {
				af.RefundLumpSums[t] = m.lumpSums
				if m.ended > 0 {
					deathBenefit = m.lumpSums / m.ended // the average
				}
			}
			cf.Expiries[t] += m.expiries
			if due {
				af.PaymentAmount[t] = sch.Amount[t]
			}
			st = led.states()
		} else if a.Joint {
			toSecondary, toPrimary, bothDie := st.both*qm*(1-q2), st.both*q2*(1-qm), st.both*qm*q2
			primaryDies, secondaryDies := st.primary*qm, st.secondary*q2
			deaths1, deaths2 = st.both*qm+primaryDies, st.both*q2+secondaryDies
			st.both -= toSecondary + toPrimary + bothDie
			st.primary -= primaryDies
			st.secondary -= secondaryDies
			ended = bothDie + primaryDies + secondaryDies
			if pPays {
				st.primary += toPrimary
			} else {
				ended += toPrimary
			}
			if sPays {
				st.secondary += toSecondary
			} else {
				ended += toSecondary
			}
		} else {
			deaths1 = st.primary * qm
			st.primary -= deaths1
			ended = deaths1
		}
		if led == nil {
			exits = ended
		}
		switch {
		case led != nil:
		case sch.Ahead(sch.FirstMonth, dur) && ropDeferral:
			deathBenefit = premium * math.Pow(ropGrowth, (float64(dur)+e.tau)/12) // to the cash flow timing, when it is paid (F-10)
			cf.ROPAmount[t] = deathBenefit
			af.DeferralDeathBenefits[t] = ended * deathBenefit
		case sch.Ahead(certainEnd, dur):
			// Annuitants who die in the certain period are paid to its end
			// (and the guaranteed lump sums).
			st.certain += ended
			exits = 0
		case sch.Ahead(lastRefund, dur):
			st.refund += ended
			exits = 0
		case a.Refund == RefundCash && sch.Ahead(lastLife, dur):
			paid := sch.PaidBefore[t] + sch.Amount[t] // the month's paid at its start, before the death
			deathBenefit = math.Max(0, premium-paid)
			af.RefundLumpSums[t] = ended * deathBenefit
		}

		// Payments, to the contracts in force at the start of the month.
		if due && led == nil {
			pay := &bom
			amount := sch.Amount[t]
			if dur <= lastCertain || dur <= lastRefund {
				payments = (pay.alive() + pay.certain) * amount
				if a.Joint {
					survivor = (pay.primary + pay.secondary) * amount
				}
				if pay.refund != 0 {
					refundAmount := amount
					if dur == lastRefund {
						refundAmount = sch.RefundRemainder
					}
					refundPaid = pay.refund * refundAmount
					payments += refundPaid
				}
			} else if dur <= last {
				payments = (pay.both + pay.primary*fP + pay.secondary*fS) * amount
				if a.Joint {
					survivor = (pay.primary*fP + pay.secondary*fS) * amount
				}
			}
			af.PaymentAmount[t] = amount
		}
		// Lump sums, to the contracts in force at the start of the month: a
		// guaranteed one to every contract, a life-contingent one to the
		// living (validateAnnuity: a single life, no refund).
		if lc, ll := sch.Lump(t); lc != 0 || ll != 0 {
			payments += (bom.alive()+bom.certain)*lc + bom.alive()*ll
		}
		premiums := 0.0 // the single premium, at issue, unless paid before the projection start
		if mp.PremiumProjected(dur) {
			premiums = inForce * mp.PremiumAt(dur, 0)
		}
		var x expenseMonth
		exp.month(&expenseBase{policyMonth: dur, newSale: mp.PaidMonths == 0, policyYear: policyYear, inForce: inForce, maintained: inForce + bom.certain + bom.refund,
			premiums: premiums, planned: premiums, share: 1, month: t, deaths: ended}, &x)

		cf.PeriodStart[t] = e.periodStart[t]
		cf.PolicyYear[t] = policyYear
		cf.AttainedAge[t] = mp.IssueAge + policyYear - 1
		cf.QxTable[t] = rate.Table
		cf.ImproveFactor[t] = rate.Improvement
		cf.QxAnnual[t] = rate.Q
		cf.QxMonthly[t] = qm
		cf.Deterioration[t] = 1
		cf.InForce[t] = inForce
		cf.CertainInForce[t] = bom.certain
		cf.Deaths[t] = deaths1 + deaths2
		cf.DeathBenefit[t], cf.DeathBenefitBOM[t] = deathBenefit, deathBenefit
		cf.DeathBenefits[t] = af.DeferralDeathBenefits[t] + af.RefundLumpSums[t]
		cf.PremiumDue[t] = mp.PremiumDue(dur)
		cf.Premiums[t] = premiums
		cf.AnnuityDue[t] = due
		cf.AnnuityPayments[t] = payments
		cf.ExpenseFlows.set(t, &x)
		cf.Discount[t] = e.disc[t]
		e.writeDiscounts(cf, t)

		af.BothAlive[t], af.PrimaryOnly[t], af.SecondaryOnly[t], af.RefundInForce[t] = bom.both, bom.primary, bom.secondary, bom.refund
		af.PrimaryDeaths[t], af.SecondaryDeaths[t], af.ContractsEnded[t] = deaths1, deaths2, exits
		af.SecondaryQx[t], af.SecondaryQxMonth[t] = rate2.Q, q2
		af.SurvivorPayments[t], af.RefundPayments[t] = survivor, refundPaid

		// The certain-only and refund groups end with their last payment,
		// and every contract with the form's last payment.
		if dur == certainEnd {
			cf.Expiries[t] += st.certain
			st.certain = 0
		}
		if dur == lastRefund {
			cf.Expiries[t] += st.refund
			st.refund = 0
		}
		if dur == end && led == nil {
			cf.Expiries[t] += st.alive()
			st.both, st.primary, st.secondary = 0, 0, 0
		}
	}
	sum := basisSummary(pb)
	sum.ModelPoint, sum.EndInForce = mp, st.alive()+st.certain+st.refund
	sum.ModelPoint.Annuity = record
	return sum, nil
}
