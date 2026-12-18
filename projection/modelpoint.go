package projection

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ModelPoint is one group of identical policies.
type ModelPoint struct {
	// SourceRow is the original logical CSV data-record ordinal, after the
	// header/skip rows, before blank-row rejection or filtering. It matches
	// rolled streams to source cells when IDs repeat, and is not a grouping
	// key. A future Parquet reader must preserve it, not renumber cached rows.
	SourceRow int
	ID        string
	PlanCode  string
	Sex       assumptions.Sex
	IssueAge  int
	IssueDate time.Time
	UWClass   assumptions.UWClass      // underwriting class; "" if not given
	Smoker    assumptions.SmokerStatus // smoker status; "" if not given
	Cohort    string                   // free-text grouping (e.g. an issue-year block) assumptions can vary by
	// Attrs are the in-force attributes the layout declares (attributes:),
	// by name, as text; nil when it declares none.
	Attrs map[string]string
	// NumberAttrs are the attributes the layout declares kind: number (the
	// layout's list, shared); nil when there are none.
	NumberAttrs []string
	Face        float64 // death benefit per policy in force on the valuation date (FaceAt)
	FaceGrowth  float64 // annual effective growth in the face (see FacePattern)
	PolicyCount float64

	// Premiums. Single pay has PremiumMode Single and PayYears 1.
	PremiumMode  PremiumMode
	PayYears     int
	ModalPremium float64 // premium per payment, per policy
	// PremiumByPolicyYear, when set, is the record's own premium per
	// payment by policy year (the last repeats), replacing ModalPremium (its
	// first entry) and the pattern's scale: see premium.go.
	PremiumByPolicyYear assumptions.RepeatingVector
	// Premium is the premium module's pattern (see premium.go); nil pays
	// ModalPremium. The engine fills it in from the liability basis'
	// premium block when it is nil. Single premium and paid-up policies
	// ignore it.
	Premium *PremiumPattern
	// art is the premium module's post-level-term phase (ART premiums after
	// the level term); nil without one. The engine sets it from the
	// liability basis' post_level_term block (see plt.go).
	art *artPremiums
	// rateFace is the face per policy a rate_per_1000 premium is priced on
	// when the record gives no PremiumFace: the face at issue
	// (setRatePremium, premium.go).
	rateFace float64

	// The product-specific terms: only the line's product reads its own
	// (products.go), and the others stay at their zero values.
	Traditional   TraditionalTerms
	Annuity       AnnuityTerms
	AccountValue  AccountValueTerms
	UniversalLife UniversalLifeTerms
	FIA           FIATerms
	ISWL          ISWLTerms // iswl.go

	// Treaty names the reinsurance treaties the record is ceded under, for
	// treaties that apply only to the records naming them
	// (applies_to_treaty_field); ";"-separated, "" for none.
	Treaty string
	// Block is the in-force file's block column (reserved, VB01_2c), "" when
	// unmapped or blank; the runner checks it against the line's block.
	Block string
	// Participating holds a participating whole life or preneed policy's
	// dividend option and dividend values (dividends.go); only a line with a
	// dividends block reads them.
	Participating ParTerms
	// Riders are the riders the record attaches and its secondary life
	// (riders.go); only a line whose product takes riders reads them.
	Riders RiderTerms
	// Loans holds a policy's loan at the valuation date (loans.go); only a
	// line with a policy_loans block reads it.
	Loans LoanTerms
	// CommissionPaid is the commission paid per policy before the
	// valuation date on the chargeback base (expenses.go); nil rebuilds it
	// from the premiums paid since issue. Only a line with commission
	// chargebacks reads it.
	CommissionPaid *float64
	// PremiumsPaid is the total of the base policy's premiums paid per
	// policy from issue through the valuation date, gross: no rider
	// premiums, no loan offset, no interest (the in-force premiums_paid);
	// nil rebuilds it from the premium and the payments due since issue
	// (PremiumsPaidBefore). It changes how much was paid, never when the
	// next premium falls due (PaidMonths). Only a record in force gives it.
	PremiumsPaid *float64
	// PremiumFace is the face per policy a rate_per_1000 premium is priced
	// on (premium_face: a rolled snapshot's record whose face has changed,
	// VB01_4d); nil prices it on the face at issue.
	PremiumFace *float64

	// Records is the number of in-force records the model point stands for
	// when records were grouped (group.go); 0 or 1 is one record.
	Records int

	// DurationMonths is months since issue at the projection start. It is
	// derived from IssueDate when IssueDate is set, counted from the
	// effective issue date (EffectiveIssueDate: the 1st of the issue month);
	// otherwise it is used as given. A new issue in projection month m
	// (NewIssue) has −m. It positions projection month 1: policy month
	// DurationMonths + t is projection month t + 1.
	DurationMonths int
	// PaidMonths is the policy months that began on or before the valuation
	// date (ValuationPaidMonths): whatever fell due in them (a premium, a
	// month's charges, an annuity payment, an anniversary) is in the record,
	// and the projection projects what falls due from policy month
	// PaidMonths on (PremiumProjected). It is DurationMonths at a month-end
	// valuation and one more at a mid-month one; at least 1 for a dated
	// in-force record (issued on or before the valuation date). A new issue
	// and an undated record have DurationMonths (a new sale pays its first
	// premium in month 0). Set with DurationMonths (Engine.prepare).
	PaidMonths int
	// NewIssue marks a policy issued in the projection (new business): its
	// IssueDate is the first day of projection month −DurationMonths. Only
	// an engine that allows future issues (SetAllowFutureIssue) projects
	// one; set from the issue date.
	NewIssue bool
	// blankZero is set when the in-force record left its face (0, no
	// death benefit) or a payout annuity's payment (0, it pays nothing)
	// blank: validateProduct and validateAnnuity take the 0 (a 0 given is
	// refused).
	blankZero bool
	// defaultSingle marks a deferred annuity whose reader supplied the
	// blank premium mode. An explicitly incompatible mode still errors.
	defaultSingle bool
}

// TraditionalTerms are a traditional life policy's terms (preneed, whole
// life and term).
type TraditionalTerms struct {
	// Return of premium: the premiums paid accumulated at ROPInterest. Paid
	// on death in policy years 1..ROPYears in place of the face (ROPOnDeath,
	// see DeathBenefit), or, × ROPPct, to the policies in force at the end
	// of cover, the face being paid on death (ROPAtExpiry, see
	// ropExpiryAmount). "" is the product's default (productROPPaidOn).
	ROP bool
	// Graded death benefit: GradedPcts[y-1] of the face is paid in policy
	// year y.
	Graded bool
	// coverEndDefaulted distinguishes the loader's projection default
	// from an identical age stated in the contract data.
	coverEndDefaulted bool
	ROPYears          int
	ROPInterest       float64
	ROPPaidOn         ROPPaidOn
	ROPPct            float64 // share of the accumulated premiums returned at expiry; 0 (blank) is 1

	// ETI is set on a record whose policies are on extended term insurance
	// at the valuation date (eti_amount, eti_expiry_month, eti_endowment;
	// eti.go): the rolled snapshot's; nil otherwise.
	ETI *ETIStatus

	GradedPcts []float64 // with Graded

	// Insurance period. Cover ends at the earlier of CoverageYears after issue
	// and the policy anniversary at which the attained age (issue age + years
	// since issue) reaches CoverageToAge. 0 means no limit; with neither set
	// the policy is whole life. See CoverageMonths.
	CoverageYears int
	CoverageToAge int

	// Post-level term (term only): when PLTToAge is set, a term policy renews
	// when its level term (CoverageMonths) ends, on ART premiums from the
	// basis, until the anniversary at attained age PLTToAge. 0 means no
	// post-level term. ModalPremium stays the level premium.
	PLTToAge int

	// FacePattern shapes how the face changes (see deathbenefit.go); nil
	// grows it monthly, compound, at FaceGrowth. The engine fills it in from
	// the liability basis' death_benefit when it is nil.
	FacePattern *FacePattern
	// MaturityAge is the attained age at whose anniversary a whole life or
	// preneed policy still in force is paid its face and leaves; 0 for
	// none. The engine fills it in from the liability basis' maturity_age.
	MaturityAge int

	// Limit is a preneed or whole life policy's death benefit limit in its
	// first policy months (limiteddeathbenefit.go), and AccidentalShare
	// the share of deaths that are accidental by attained age when the
	// limit pays them the full face; nil without. The engine fills them in
	// from the liability basis' limited_death_benefit and
	// accidental_death_share: the nonforfeiture basis reads them.
	Limit           *assumptions.LimitedDeathBenefit
	AccidentalShare assumptions.AccidentalDeathShare

	// FaceChangeYear is the policy year (2 or later) a change in the face
	// took effect, at that anniversary, and FaceBeforeChange the face
	// before it (the in-force face_change_policy_year and
	// face_before_change); 0 for none. Only a US nonforfeiture basis with
	// benefit_change: allowance reads them (reserves/us_snfl_change.go).
	FaceChangeYear   int
	FaceBeforeChange float64

	// Endowment is an endowment policy's maturity and survival benefits
	// (endowment.go); nil for other products. The engine fills it in from
	// the liability basis' endowment block: the nonforfeiture basis reads
	// it.
	Endowment *assumptions.PolicyEndowment
}

// AnnuityTerms are a payout annuity's (SPIA) terms (see annuity.go and
// annuityschedule.go). The single premium is ModalPremium with PremiumMode
// Single. Every member is comparable, so records group on them as they are,
// and an option's default is its zero value.
// Structured settlements use one record per benefit stream. Policy IDs may
// repeat; each record carries its own terms and is projected independently.
type AnnuityTerms struct {
	BenefitType    AnnuityBenefitType // blank/annuity: recurring; lump_sum: one payment
	DeferralMonths int                // from issue to the first payment, when DeferralGiven
	RatedYears     int                // primary rate-up in whole years before grade-off; 0 = unrated

	Form           AnnuityForm
	Payment        float64     // per contract: the first payment (later ones rise with COLA), or today's under PaymentBasis current
	Frequency      PremiumMode // annual, semiannual, quarterly or monthly
	CertainYears   int         // certain period (certain and certain_temporary)
	TemporaryYears int         // life-contingent years after the certain period (certain_temporary), or from the first payment (temporary)

	// A second life: Joint when joint_issue_age is given. The payment is
	// Payment while both live and SurvivorPct × Payment after the first death
	// (ReduceOn any death) or the primary's (primary death).
	Joint         bool
	DeferralGiven bool // distinguishes an explicit zero from the usual timing default
	JointSex      assumptions.Sex
	JointIssueAge int
	SurvivorPct   float64 // in [0, 1]; the reader sets 1 for a joint record that leaves it blank
	ReduceOn      ReduceOn
	// Status is who is alive at the valuation date ("" = every life).
	Status AnnuitantStatus
	// Timing is when in its interval a payment falls due: an annuity
	// immediate ("") one interval after issue, an annuity due on it.
	Timing PaymentTiming
	// FirstPaymentDate is the date of the first payment, snapped to the 1st
	// of its month when the record loads; zero is one interval after issue
	// (annuity immediate) or the issue date (annuity due).
	FirstPaymentDate time.Time
	COLARate         float64  // annual cost-of-living increase
	COLAType         COLAType // "" = compound
	Refund           RefundType
	// DeferralDeathBenefit is paid on a death before the first payment;
	// ROPInterest (in-force rop_interest) accumulates its premium.
	DeferralDeathBenefit DeferralDeathBenefit
	ROPInterest          float64
	// PaymentsToDate is the payments made per contract before the valuation
	// date, given (PaymentsToDateGiven) only with a refund: needed where the
	// schedule cannot rebuild them (a refund on a joint annuity whose
	// survivor payment is reduced, with a life already dead at the valuation
	// date, or any refund under PaymentBasis current), and it replaces the
	// schedule's sum wherever it is given.
	PaymentsToDate      float64
	PaymentsToDateGiven bool
	// PaymentBasis says what Payment is: the payment at the first payment
	// date ("", original) or the payment being paid at the valuation date
	// (current), after its COLA increases and any survivor reduction; the
	// schedule rebuilds the original from it (annuityschedule.go).
	PaymentBasis PaymentBasis
	// Impairment is the impaired-life valuation mortality a US statutory
	// payout reserve applies ("" = a standard life; the projection does not
	// read it): IX-A with UnderwrittenLE, the medical directors' average life
	// expectancy in years at issue, or IX-C with MedicalLEReduction, the
	// medically supported reduction in life expectancy (given:
	// MedicalLEReductionGiven).
	Impairment              ImpairmentBasis
	UnderwrittenLE          float64
	MedicalLEReduction      float64
	MedicalLEReductionGiven bool
	// LumpSums are the record's scheduled lump-sum payments (in-force
	// lump_sums), by policy month, ascending; nil for none
	// (annuityschedule.go). A pointer keeps AnnuityTerms comparable: a
	// record with lump sums groups only with itself (groupKey).
	LumpSums *LumpSchedule
}

// AccountValueTerms are an account value contract's in-force values (an FDA,
// see fda.go; Value and CreditedRate also a UL): the account value per
// policy at the projection start, and
// the guaranteed minimum cash value per policy then (nil rebuilds it from
// the premium at issue). CreditedRate is the current declared rate, for the
// rest of the guarantee period in progress (nil uses the basis' crediting
// rules); a market value adjustment compares it with the market rate.
type AccountValueTerms struct {
	Value            float64
	MinimumCashValue *float64
	CreditedRate     *float64
	// GLWB is a GLWB rider's in-force values (glwb.go), on an FDA or FIA
	// line whose basis has a glwb block.
	GLWB GLWBTerms
	// FundByDepositYear is the policy's fund by deposit year, from the
	// line's fund by deposit year file (depositfund.go), its shares summing
	// to 1; nil: the whole fund from the issue year. A pointer, so that the
	// model point stays in its allocation size class.
	FundByDepositYear *DepositYears
}

// GLWBTerms are a GLWB rider's in-force values: the benefit base per
// policy at the projection start (nil = the account value), whether
// lifetime withdrawals had started by then, and the attained age at the
// first withdrawal (nil = the attained age at the projection start; only
// when started). Rider is the design the policy holds (glwb_rider), read
// when the basis lists designs: "" (or none) for none.
type GLWBTerms struct {
	BenefitBase        *float64
	WithdrawalsStarted bool
	StartAge           *int
	Rider              string
	// RollUpYears is the roll-up anniversaries already credited when the
	// roll-up counts its years from the valuation date (glwb_roll_up_years:
	// a rolled snapshot's record, VB01_4d); 0 for none.
	RollUpYears int
	// GuaranteedAmount is the annual guaranteed amount per policy once
	// withdrawals have started (glwb_guaranteed_amount); nil: the
	// withdrawal percentage at StartAge on the benefit base. Utilized is
	// the share of the cell already started, the record holding the rest
	// (glwb_utilization_reached; 0: none). Both a rolled snapshot's record.
	GuaranteedAmount *float64
	Utilized         float64
	// RollUpBase is the base per policy a simple roll-up runs on
	// (glwb_roll_up_base, a rolled snapshot's record); nil: rebuilt.
	RollUpBase *float64
	// Withdrawing is a partially utilized cell's withdrawing pool, carried
	// on the record of its policies not withdrawing (glwb_withdrawing_*: a
	// rolled snapshot's record whose cell has more starters after the
	// month rolled to, VB01_13c); nil: none. The cell's projection starts
	// its withdrawing pool from it, and later starters join it, pooled
	// (projectGLWBCell, glwbpools.go).
	Withdrawing *GLWBPoolTerms
}

// GLWBPoolTerms are a withdrawing pool's values carried on a record
// (GLWBTerms.Withdrawing): its policies (glwb_withdrawing_policies), and
// per policy of the pool each real account's value in the record's
// account order (glwb_withdrawing_values: an FDA's one, an FIA's one per
// strategy), the benefit base (glwb_withdrawing_base), the annual
// guaranteed amount (glwb_withdrawing_amount), a simple roll-up's base
// (glwb_withdrawing_roll_up_base; nil: the benefit base) and the
// guaranteed minimum cash value (glwb_withdrawing_minimum_cash_value; nil:
// rebuilt, as the record's own).
type GLWBPoolTerms struct {
	Policies         float64
	Values           []float64
	Base, Amount     float64
	RollUpBase       *float64
	MinimumCashValue *float64
}

// check checks a withdrawing pool carried on a record (glwb_withdrawing_*):
// on a record whose withdrawals have not started and whose cell has
// started (glwb_utilization_reached above 0), with policies above 0 and
// values, bases and amounts at least 0.
func (w *GLWBPoolTerms) check(id string, g GLWBTerms) error {
	fields := []string{"glwb_withdrawing_policies", "glwb_withdrawing_values", "glwb_withdrawing_base", "glwb_withdrawing_amount"}
	switch {
	case g.WithdrawalsStarted || !(g.Utilized > 0):
		return fieldErr(fmt.Errorf("%s: glwb_withdrawing_* is a cell's withdrawing pool, carried on the record of its policies not withdrawing: it needs glwb_withdrawals_started N and glwb_utilization_reached above 0", id),
			append(fields, "glwb_withdrawals_started", "glwb_utilization_reached")...)
	case !(w.Policies > 0) || len(w.Values) == 0 || !(w.Base >= 0) || !(w.Amount >= 0):
		return fieldErr(fmt.Errorf("%s: glwb_withdrawing_policies above 0, glwb_withdrawing_values, glwb_withdrawing_base and glwb_withdrawing_amount at least 0 are given together", id), fields...)
	case w.RollUpBase != nil && *w.RollUpBase < 0:
		return fieldErr(fmt.Errorf("%s: glwb_withdrawing_roll_up_base %v is below 0", id, *w.RollUpBase), "glwb_withdrawing_roll_up_base")
	case w.MinimumCashValue != nil && *w.MinimumCashValue < 0:
		return fieldErr(fmt.Errorf("%s: glwb_withdrawing_minimum_cash_value %v is below 0", id, *w.MinimumCashValue), "glwb_withdrawing_minimum_cash_value")
	}
	for _, v := range w.Values {
		if v < 0 {
			return fieldErr(fmt.Errorf("%s: glwb_withdrawing_values has %v, below 0", id, v), "glwb_withdrawing_values")
		}
	}
	return nil
}

// set reports whether a record gives any GLWB value.
func (g GLWBTerms) set() bool {
	return g.BenefitBase != nil || g.WithdrawalsStarted || g.StartAge != nil || g.Rider != "" || g.RollUpYears != 0 || g.GuaranteedAmount != nil || g.Utilized != 0 || g.RollUpBase != nil || g.Withdrawing != nil
}

// values reports whether a record gives a GLWB value other than its
// design.
func (g GLWBTerms) values() bool {
	return g.BenefitBase != nil || g.WithdrawalsStarted || g.StartAge != nil || g.RollUpYears != 0 || g.GuaranteedAmount != nil || g.Utilized != 0 || g.RollUpBase != nil || g.Withdrawing != nil
}

// UniversalLifeTerms are a universal life policy's terms, beyond its face,
// planned premium (ModalPremium) and account value (AccountValueTerms).
// DBOption is the death benefit option (level or increasing; return of
// premium is not yet supported). TargetPremium is the annual target premium
// per policy that commissions split premiums at (0: all premium is excess).
// SurrenderChargeFace is the face per policy the surrender charge per 1,000
// applies to; nil uses Face. InitialFace is the face per policy at issue, for
// a charge per 1,000 on it (charges.per_1000_on); nil uses Face.
type UniversalLifeTerms struct {
	DBOption            DeathBenefitOption
	TargetPremium       float64
	SurrenderChargeFace *float64
	InitialFace         *float64

	// Secondary guarantees (ulsg.go), on a line whose basis has them.
	// SGStatus is active ("") or lost before the valuation date.
	// ShadowAccountValues holds each shadow account guarantee's value per
	// policy at the valuation date, in guarantee order; SGPremiumsPaid and
	// SGMinimumDue the premium-based guarantees' two accumulations, one for
	// all or one per guarantee in order. A nil list, or a nil entry, is
	// rebuilt from issue. SGSpecifiedPremium is the annual specified premium
	// for a specified_premium guarantee whose basis gives none. SGDeficit is
	// the deficit at the valuation date, for a basis with zero_av_charges:
	// deficit (nil: 0).
	// PremiumPattern is planned ("": the planned premium) or minimum.
	SGStatus SGStatus
	// Grace is a policy's default state at the valuation date (a rolled
	// snapshot's record, VB01_4d): zero for a policy not in default.
	Grace GraceTerms
	// SGLostGuarantees are the guarantees lost before the valuation date,
	// by their names in the basis, while others hold (sg_lost_guarantees:
	// a rolled snapshot's record, VB01_4d); nil for none.
	SGLostGuarantees []string
	// SGFailedLastTest are the annually tested guarantees that failed their
	// last anniversary test and may pass again (catch-up), by name: the
	// failure holds to the next anniversary (sg_failed_last_test: a rolled
	// snapshot's record, VB01_4d); nil for none.
	SGFailedLastTest    []string
	ShadowAccountValues []*float64
	SGPremiumsPaid      []*float64
	SGMinimumDue        []*float64
	SGSpecifiedPremium  *float64
	SGDeficit           *float64
	PremiumPattern      ULPremiumPattern
}

// SGStatus is a policy's secondary guarantee status at the valuation date.
type SGStatus string

const (
	SGActive SGStatus = ""     // the guarantees are tested
	SGLost   SGStatus = "lost" // lost before the valuation date: no test is run
)

// ULPremiumPattern is what a universal life policy pays.
type ULPremiumPattern string

const (
	PayPlanned ULPremiumPattern = ""        // the planned premium (modal_premium)
	PayMinimum ULPremiumPattern = "minimum" // the first premium-based guarantee's minimum or specified premium
)

// HasSecondaryGuaranteeFields reports whether the record sets any secondary
// guarantee field, which only a line with secondary guarantees takes.
func (u *UniversalLifeTerms) HasSecondaryGuaranteeFields() bool {
	return u.SGStatus != SGActive || u.ShadowAccountValues != nil || u.SGPremiumsPaid != nil || u.SGMinimumDue != nil ||
		u.SGSpecifiedPremium != nil || u.SGDeficit != nil || u.PremiumPattern != PayPlanned || u.SGLostGuarantees != nil || u.SGFailedLastTest != nil
}

// GraceTerms are a UL or IUL policy's default state at the valuation date,
// for a basis with a grace period (graceStep): the months in default so far
// (grace_months_in_default; nil: not in default) and the policy fees and
// COI per policy left unpaid and carried to the next month
// (grace_arrears_fees, grace_arrears_coi).
type GraceTerms struct {
	MonthsInDefault         *int
	ArrearsFees, ArrearsCOI float64
}

// set reports whether a record gives any default state.
func (g GraceTerms) set() bool {
	return g.MonthsInDefault != nil || g.ArrearsFees != 0 || g.ArrearsCOI != 0
}

// SecondaryGuaranteeFields are the in-force fields HasSecondaryGuaranteeFields
// reads, by their layout names.
var SecondaryGuaranteeFields = []string{fieldSGStatus, fieldShadowValues, fieldSGPaid, fieldSGDue, fieldSGSpecified, fieldSGDeficit, fieldPremiumPattern, fieldSGLost, fieldSGFailed}

// clearSecondaryGuaranteeFields sets the secondary guarantee fields to
// their blank values: an active guarantee state no basis reads, and the
// planned premium.
func (u *UniversalLifeTerms) clearSecondaryGuaranteeFields() {
	u.SGStatus, u.ShadowAccountValues, u.SGPremiumsPaid, u.SGMinimumDue = SGActive, nil, nil, nil
	u.SGSpecifiedPremium, u.SGDeficit, u.PremiumPattern, u.SGLostGuarantees, u.SGFailedLastTest = nil, nil, PayPlanned, nil, nil
}

// TableKey is the policy's key into a keyed table (sex, smoker, class).
func (mp *ModelPoint) TableKey() assumptions.TableKey {
	return assumptions.TableKey{Sex: mp.Sex, Smoker: mp.Smoker, UWClass: mp.UWClass}
}

// Policy returns the attributes assumptions vary by.
func (mp *ModelPoint) Policy() assumptions.Policy {
	return assumptions.Policy{Sex: mp.Sex, IssueAge: mp.IssueAge, PlanCode: mp.PlanCode,
		UWClass: mp.UWClass, Smoker: mp.Smoker, Cohort: mp.Cohort, Attrs: mp.Attrs, Numbers: mp.NumberAttrs,
		Clock: assumptions.PolicyClock{Duration: mp.DurationMonths}, LevelMonths: max(mp.CoverageMonths(), 0)}
}

// keyed runs a yamlx check on v under the key "id: name", building the key
// only when the check fails: a check's verdict does not depend on its key,
// so a record that passes allocates no message.
func keyed[T any](check func(string, T) error, id, name string, v T) error {
	if check("", v) == nil {
		return nil
	}
	return check(id+": "+name, v)
}

// keyedOpt is keyed on an optional in-force value: nil passes.
func keyedOpt[T any](check func(string, T) error, id, name string, v *T) error {
	if v == nil {
		return nil
	}
	return keyed(check, id, name, *v)
}

// Validate checks a model point is projectable.
func (mp *ModelPoint) Validate() error {
	id := mp.ID
	av, ul := &mp.AccountValue, &mp.UniversalLife
	switch {
	case mp.IssueAge < 0:
		return fieldErr(fmt.Errorf("%s: negative issue age", mp.ID), "issue_age")
	case mp.DurationMonths < 0:
		return fieldErr(fmt.Errorf("%s: negative duration", mp.ID), "issue_date")
	case !(mp.PolicyCount >= 0) || math.IsInf(mp.PolicyCount, 0): // NaN too: a model point built in Go skips the parse
		return fieldErr(yamlx.NonNegative(id+": policy_count", mp.PolicyCount), "policy_count")
	}
	// Each check's key is built only for its error (keyed).
	if err := keyed(yamlx.AboveMinusOne, id, "face growth", mp.FaceGrowth); err != nil {
		return fieldErr(err, "face_growth")
	}
	if err := keyed(yamlx.NonNegativeInt, id, "coverage_years", mp.Traditional.CoverageYears); err != nil {
		return fieldErr(err, "coverage_years")
	}
	if err := keyed(yamlx.NonNegativeInt, id, "coverage_to_age", mp.Traditional.CoverageToAge); err != nil {
		return fieldErr(err, "coverage_to_age")
	}
	if err := keyedOpt(yamlx.NonNegative, id, "premiums_paid", mp.PremiumsPaid); err != nil {
		return fieldErr(err, "premiums_paid")
	}
	if err := keyedOpt(yamlx.NonNegative, id, "premium_face", mp.PremiumFace); err != nil {
		return fieldErr(err, "premium_face")
	}
	if g := &mp.UniversalLife.Grace; g.MonthsInDefault != nil && *g.MonthsInDefault < 0 {
		return fieldErr(fmt.Errorf("%s: grace_months_in_default %d is below 0", mp.ID, *g.MonthsInDefault), fieldGraceMonths)
	} else if !(g.ArrearsFees >= 0) {
		return fieldErr(yamlx.NonNegative(id+": grace_arrears_fees", g.ArrearsFees), fieldGraceFees)
	} else if !(g.ArrearsCOI >= 0) {
		return fieldErr(yamlx.NonNegative(id+": grace_arrears_coi", g.ArrearsCOI), fieldGraceCOI)
	}
	if mp.Traditional.CoverageToAge > 0 && mp.Traditional.CoverageToAge <= mp.IssueAge {
		return fieldErr(fmt.Errorf("%s: coverage_to_age %d must exceed the issue age %d", mp.ID, mp.Traditional.CoverageToAge, mp.IssueAge), "coverage_to_age", "issue_age")
	}
	if err := keyed(yamlx.NonNegative, id, "account_value", av.Value); err != nil {
		return fieldErr(err, "account_value")
	}
	if err := keyedOpt(yamlx.NonNegative, id, "minimum_cash_value", av.MinimumCashValue); err != nil {
		return fieldErr(err, "minimum_cash_value")
	}
	if err := keyedOpt(yamlx.AboveMinusOne, id, "credited_rate", av.CreditedRate); err != nil {
		return fieldErr(err, "credited_rate")
	}
	if err := keyedOpt(yamlx.NonNegative, id, "glwb_benefit_base", av.GLWB.BenefitBase); err != nil {
		return fieldErr(err, "glwb_benefit_base")
	}
	switch {
	case av.GLWB.StartAge != nil && !av.GLWB.WithdrawalsStarted:
		return fieldErr(fmt.Errorf("%s: glwb_start_age is the age withdrawals started at, so it needs glwb_withdrawals_started Y", mp.ID), "glwb_start_age", "glwb_withdrawals_started")
	case av.GLWB.GuaranteedAmount != nil && (!av.GLWB.WithdrawalsStarted || *av.GLWB.GuaranteedAmount < 0):
		return fieldErr(fmt.Errorf("%s: glwb_guaranteed_amount is the amount of withdrawals started: it needs glwb_withdrawals_started Y and is at least 0", mp.ID), "glwb_guaranteed_amount", "glwb_withdrawals_started")
	case av.GLWB.Utilized != 0 && (av.GLWB.WithdrawalsStarted || av.GLWB.Utilized < 0 || av.GLWB.Utilized >= 1):
		return fieldErr(fmt.Errorf("%s: glwb_utilization_reached %v must be at least 0 and below 1, on a record whose withdrawals have not started", mp.ID, av.GLWB.Utilized), "glwb_utilization_reached", "glwb_withdrawals_started")
	case av.GLWB.RollUpBase != nil && *av.GLWB.RollUpBase < 0:
		return fieldErr(fmt.Errorf("%s: glwb_roll_up_base %v is below 0", mp.ID, *av.GLWB.RollUpBase), "glwb_roll_up_base")
	case av.GLWB.RollUpYears < 0:
		return fieldErr(fmt.Errorf("%s: glwb_roll_up_years %d is below 0", mp.ID, av.GLWB.RollUpYears), "glwb_roll_up_years")
	case av.GLWB.Withdrawing != nil:
		if err := av.GLWB.Withdrawing.check(mp.ID, av.GLWB); err != nil {
			return err
		}
	case av.GLWB.StartAge != nil && (*av.GLWB.StartAge < mp.IssueAge):
		return fieldErr(fmt.Errorf("%s: glwb_start_age %d is below the issue age %d", mp.ID, *av.GLWB.StartAge, mp.IssueAge), "glwb_start_age", "issue_age")
	}
	if err := keyed(yamlx.NonNegative, id, "target_premium", ul.TargetPremium); err != nil {
		return fieldErr(err, "target_premium")
	}
	if err := keyedOpt(yamlx.NonNegative, id, "surrender_charge_face", ul.SurrenderChargeFace); err != nil {
		return fieldErr(err, "surrender_charge_face")
	}
	if err := keyedOpt(yamlx.NonNegative, id, "initial_face", ul.InitialFace); err != nil {
		return fieldErr(err, "initial_face")
	}
	if err := keyedOpt(yamlx.NonNegative, id, "sg_specified_premium", ul.SGSpecifiedPremium); err != nil {
		return fieldErr(err, "sg_specified_premium")
	}
	if err := keyedOpt(yamlx.NonNegative, id, "sg_deficit", ul.SGDeficit); err != nil {
		return fieldErr(err, "sg_deficit")
	}
	if err := mp.Participating.validate(mp.ID); err != nil {
		return err
	}
	if err := mp.Traditional.ETI.validate(mp); err != nil {
		return err
	}
	if err := mp.validatePremiumSchedule(); err != nil {
		return err
	}
	if cm := mp.CoverageMonths(); cm >= 0 && mp.PayYears*12 > cm {
		return fieldErr(fmt.Errorf("%s: pay_years %d runs past the end of cover (%d years)", mp.ID, mp.PayYears, cm/12), append([]string{"pay_years"}, mp.coverageFields()...)...)
	}
	return mp.validateBenefits()
}

// checkPayYears refuses a traditional policy's paying period running past
// its maturity age (the record's, or else the basis'), as past the end of
// cover (validate).
func (mp *ModelPoint) checkPayYears() error {
	if mm := mp.MaturityMonths(); mm >= 0 && mp.PayYears*12 > mm {
		return fieldErr(fmt.Errorf("%s: pay_years %d runs past maturity_age %d (%d years from issue)", mp.ID, mp.PayYears, mp.Traditional.MaturityAge, mm/12), "pay_years")
	}
	return nil
}

// checkPremiumFace refuses premium_face where nothing would read it, never
// ignoring it: on an account value product (its premium is not priced on
// the face) and on a record whose premium (mp.Premium, set from the basis)
// is not rate_per_1000.
func (mp *ModelPoint) checkPremiumFace(product string) error {
	switch {
	case mp.PremiumFace == nil:
		return nil
	case productTakesAccountValue(product):
		return fieldErr(fmt.Errorf("%s: premium_face is the face a rate_per_1000 premium is priced on; product %s has an account value and prices no premium on its face: leave it blank", mp.ID, product), "premium_face")
	case mp.Premium == nil || mp.Premium.Type != RatePer1000Premium:
		return fieldErr(fmt.Errorf("%s: premium_face is the face a rate_per_1000 premium is priced on; this record's premium is not rate_per_1000: leave it blank", mp.ID), "premium_face")
	}
	return nil
}

// validateProduct checks the inputs only a product's own projection reads,
// for a model point of that product (its fields are checked against the
// product by CheckProduct).
func (mp *ModelPoint) validateProduct(product string) error {
	// A face of 0 the record gives is refused; one it leaves blank is 0,
	// no death benefit (its blank meaning, UI02_2a).
	if NeedsField(product, fieldFace) && !(mp.Face > 0) && !(mp.Face == 0 && mp.blankZero) {
		return fieldErr(fmt.Errorf("%s: face %v must be above 0 for product %s", mp.ID, mp.Face, product), "face")
	}
	switch product {
	case ProductTerm:
		if err := mp.validateTraditional(); err != nil {
			return err
		}
		return nil // no cover end: the in-force reader's blank, to age 121 (blankCoverEnd)
	case ProductWholeLife:
		if f := mp.coverageFields(); len(f) > 0 {
			return fieldErr(fmt.Errorf("%s: product whole_life has no cover end: %s is for term and endowment records", mp.ID, strings.Join(f, " and ")), f...)
		}
		return mp.validateTraditional()
	case ProductSPIA:
		return mp.validateAnnuity()
	case ProductFDA:
		return nil // checked with the account value contract
	case ProductFIA:
		return mp.validateFIA(ProductFIA)
	case ProductUL:
		return mp.validateUL()
	case ProductISWL:
		return mp.validateISWL()
	case ProductIUL:
		return mp.validateIUL()
	default:
		return mp.validateTraditional()
	}
}

type unsupportedULOptionC struct{ id string }

func (e unsupportedULOptionC) Error() string {
	return fmt.Sprintf("%s: death benefit option C is not yet supported for product ul", e.id)
}

// validateUL checks a universal life policy's death benefit option. Option
// C (return of premium) is a hook: the account value module has it, but a
// UL line cannot use it yet.
func (mp *ModelPoint) validateUL() error {
	switch mp.UniversalLife.DBOption {
	case "":
		return needsError(mp.ID, ProductUL, fieldDBOption)
	case DBReturnOfPremium:
		return fieldErr(unsupportedULOptionC{id: mp.ID}, "db_option")
	}
	return nil
}

// validateTraditional checks a traditional life policy's face pattern,
// post-level term and premium module inputs, and refuses one year of
// premiums on a periodic mode.
func (mp *ModelPoint) validateTraditional() error {
	if err := mp.validateFace(); err != nil {
		return err
	}
	if err := mp.validateFaceChange(); err != nil {
		return err
	}
	if err := mp.validatePLT(); err != nil {
		return err
	}
	if mp.PremiumMode != "" && mp.PremiumMode != Single && mp.PayYears == 1 {
		return fieldErr(fmt.Errorf("%s: premium_mode %s with pay_years 1 is one year of premiums, which the engine does not project on a traditional policy (the premium block, reduced paid-up and extended term are off, and the nonforfeiture basis values it as single premium): for a single premium set premium_mode single, otherwise give pay_years above 1", mp.ID, mp.PremiumMode), "pay_years", "premium_mode")
	}
	return mp.validatePremium()
}

// validateFaceChange checks face_change_policy_year and face_before_change:
// both or neither, the year 2 or later, the face before positive.
func (mp *ModelPoint) validateFaceChange() error {
	y, f := mp.Traditional.FaceChangeYear, mp.Traditional.FaceBeforeChange
	switch {
	case y == 0 && f == 0:
		return nil
	case y == 0 || f == 0:
		return fieldErr(fmt.Errorf("%s: face_change_policy_year and face_before_change go together: give both or neither", mp.ID), "face_change_policy_year", "face_before_change")
	case y < 2:
		return fieldErr(fmt.Errorf("%s: face_change_policy_year %d must be 2 or later (the policy year the new face starts)", mp.ID, y), "face_change_policy_year")
	case f < 0:
		return fieldErr(fmt.Errorf("%s: face_before_change %v must be positive", mp.ID, f), "face_before_change")
	}
	return nil
}

// CoverageMonths is the insurance period in months from issue, or -1 for
// whole life (no coverage_years or coverage_to_age).
func (mp *ModelPoint) CoverageMonths() int {
	m := -1
	if mp.Traditional.CoverageYears > 0 {
		m = mp.Traditional.CoverageYears * 12
	}
	if mp.Traditional.CoverageToAge > 0 {
		if toAge := (mp.Traditional.CoverageToAge - mp.IssueAge) * 12; m < 0 || toAge < m {
			m = toAge
		}
	}
	return m
}

// DeclaredCoverageMonths is CoverageMonths excluding the loader's inferred
// age limit. It is -1 when the record did not declare an insurance period.
func (mp *ModelPoint) DeclaredCoverageMonths() int {
	if mp.Traditional.coverEndDefaulted && mp.Traditional.CoverageYears == 0 && mp.Traditional.CoverageToAge == blankCoverAge {
		return -1
	}
	return mp.CoverageMonths()
}

// MaturityMonths is the policy month, from issue, at whose start a policy
// with a maturity age matures (the anniversary at MaturityAge), or -1 for
// none.
func (mp *ModelPoint) MaturityMonths() int {
	if mp.Traditional.MaturityAge <= 0 {
		return -1
	}
	return (mp.Traditional.MaturityAge - mp.IssueAge) * 12
}

// coverageFields are the in-force fields that set the cover's end
// (CoverageMonths): those of coverage_years and coverage_to_age given.
func (mp *ModelPoint) coverageFields() []string {
	var out []string
	if mp.Traditional.CoverageYears > 0 {
		out = append(out, "coverage_years")
	}
	if mp.Traditional.CoverageToAge > 0 {
		out = append(out, "coverage_to_age")
	}
	return out
}

// WholeLife reports whether cover lasts for life.
func (mp *ModelPoint) WholeLife() bool { return mp.CoverageMonths() < 0 }

// EffectiveIssueDate is the date an in-force record's policy months count
// from: the 1st of its issue month (the snap), so that its monthiversaries
// fall on the 1st, as the projection months do after a month-end valuation.
// The valuation date is taken as its last moment, so a record issued on it
// is in force and snapped like any other; a record issued after it (a new
// issue) keeps its date, and the zero date stays zero. Every duration read
// from an issue date (ValuationDuration, ValuationPaidMonths) counts from
// it; only the US SNFL valuation band lookup reads the real issue date.
func EffectiveIssueDate(issue, valuation time.Time) time.Time {
	if issue.IsZero() || issue.After(valuation) {
		return issue
	}
	return monthStart(issue)
}

// monthStart is the 1st of d's month.
func monthStart(d time.Time) time.Time {
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, d.Location())
}

// EffectiveIssueDate is the model point's effective issue date
// (EffectiveIssueDate) once the engine has prepared it: the 1st of the issue
// month for a record in force at the valuation date (issued on or before
// it: PaidMonths above 0), the issue date for a new issue, zero for an
// undated record.
func (mp *ModelPoint) EffectiveIssueDate() time.Time {
	if mp.IssueDate.IsZero() || mp.PaidMonths <= 0 || mp.NewIssue {
		return mp.IssueDate
	}
	return monthStart(mp.IssueDate)
}

// ValuationDuration is the months a policy issued on issue has completed at
// the projection start, the day after the valuation date, counted from its
// effective issue date (EffectiveIssueDate): its DurationMonths
// (Engine.prepare). It positions projection month 1 only; the values and
// counts in the record are keyed on ValuationPaidMonths.
func ValuationDuration(issue, valuation time.Time) int {
	return CompletedMonths(EffectiveIssueDate(issue, valuation), Config{ValuationDate: valuation}.ProjectionStart())
}

// ValuationPaidMonths is the policy months of a policy issued on issue
// that began on or before the valuation date, counted from its effective
// issue date (EffectiveIssueDate): its PaidMonths (Engine.prepare; the
// in-force reader's check). The in-force record is as at the valuation
// date: whatever fell due in those months (premiums, charges, payments,
// anniversaries) is in it, and whatever falls due later, the projection
// start included, is projected. It is ValuationDuration at a month-end
// valuation, and one more at a mid-month one (the policy month in progress
// at the projection start began on or before the valuation date). A policy
// issued on the valuation date has 1 (the valuation date is its last
// moment: the first policy month's premium is paid); one issued after it
// has 0 (a new issue, paying its first premium in its issue month).
func ValuationPaidMonths(issue, valuation time.Time) int {
	if issue.After(valuation) {
		return 0
	}
	return CompletedMonths(EffectiveIssueDate(issue, valuation), valuation) + 1
}

// ValuationMonths are the record's months since issue and policy months
// paid at the projection start of valuation, as the engine works them out
// for an in-force record (Engine.prepare): from its issue date
// (ValuationDuration, ValuationPaidMonths), else its duration as given.
func ValuationMonths(mp *ModelPoint, valuation time.Time) (duration, paid int) {
	if mp.IssueDate.IsZero() {
		return mp.DurationMonths, mp.DurationMonths
	}
	return ValuationDuration(mp.IssueDate, valuation), ValuationPaidMonths(mp.IssueDate, valuation)
}

// PremiumsPaidAt is the premiums the record's policies paid before the
// projection start of valuation (PremiumsPaidBefore times its policy
// count), the record set up as the engine sets it (ValuationMonths) when
// it has not been yet.
func PremiumsPaidAt(mp *ModelPoint, valuation time.Time) float64 {
	if mp.PremiumsPaid == nil && mp.PaidMonths == 0 && !mp.IssueDate.IsZero() {
		p := *mp
		p.DurationMonths, p.PaidMonths = ValuationMonths(&p, valuation)
		return p.PremiumsPaidBefore() * p.PolicyCount
	}
	return mp.PremiumsPaidBefore() * mp.PolicyCount
}

// checkNewSaleAV checks a record of product with paidMonths (its
// PaidMonths): an account value product's new sale (paidMonths 0: a new
// issue, or an undated record at duration 0) pays its first premium in
// month 0, so it must not also open with an account value (or strategy
// values), which would credit both. A dated in-force record (issued on or
// before the valuation date) has paid its premium and loads with its
// account value. The engine checks it in prepare: a new issue in its issue
// month, an undated record as given.
func (mp *ModelPoint) checkNewSaleAV(product string, paidMonths int) error {
	if paidMonths != 0 || !productTakesAccountValue(product) {
		return nil
	}
	strategies := slices.ContainsFunc(mp.FIA.Values, func(v float64) bool { return v != 0 })
	loaded := mp.AccountValue.Value != 0 || strategies
	if !loaded || mp.PremiumAt(0, mp.AccountValue.Value) == 0 {
		return nil
	}
	fields := []string{"issue_date", "account_value"}
	if strategies {
		fields = append(fields, "strategy_values")
	}
	return fieldErr(fmt.Errorf("%s: a new sale (a new issue, or an undated record at duration 0), so its first premium is paid in its first month and its opening account value must be 0. "+
		"Set the account value (or strategy values) to 0; the engine credits the premium", mp.ID), fields...)
}
