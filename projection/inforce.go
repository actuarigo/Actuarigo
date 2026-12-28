package projection

// In-force file reading. The layout of the file — delimited or fixed width,
// which column holds which field, code tables, scaling and date formats — is
// described in a YAML layout file (see config/inforce/), so a new admin
// extract needs a new layout, not new code. The layout and its reader are
// internal/layout's, shared with the other record files; this file holds
// the in-force catalog and builds model points from its fields.

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
)

type fieldKind = layout.Kind

const (
	kindText   = layout.Text
	kindInt    = layout.Integer
	kindNumber = layout.Number
	kindDate   = layout.Date
	kindSwitch = layout.Switch
	kindList   = layout.List
)

// Field numbers, in the order of inforceFields.
const (
	fID = iota
	fPlan
	fSex
	fAge
	fDate
	fFace
	fGrowth
	fCount
	fMode
	fPay
	fPrem
	fROP
	fROPYears
	fROPInt
	fGraded
	fPcts
	fCovYears
	fCovAge
	fClass
	fSmoker
	fCohort
	fPLTAge
	fAnnForm
	fAnnPay
	fPaymentBasis
	fAnnFreq
	fCertYears
	fTempYears
	fAV
	fMinCV
	fCredRate
	fDBOption
	fTargetPrem
	fSCFace
	fInitialFace
	fJointSex
	fJointAge
	fSurvivorPct
	fReduceOn
	fAnnStatus
	fPayTiming
	fFirstPay
	fCOLARate
	fCOLAType
	fRefund
	fDeferralDB
	fPaidToDate
	fTreaty
	fStrategies
	fStratValues
	fStratRates
	fTermElapsed
	fStratToDate
	fDivOption
	fPUAFace
	fDivAcc
	fPremCredit
	fSGStatus
	fShadowValues
	fSGPaid
	fSGDue
	fSGSpecified
	fSGDeficit
	fPremPattern
	fStratAlloc
	fGLWBBase
	fGLWBStarted
	fGLWBStartAge
	fGLWBRider
	fGuaranteedFund
	fIncreasedFace
	fRiders
	fRiderAmounts
	fRiderLifeSex
	fRiderLifeAge
	fPremSchedule
	fLoanBalance
	fLoanRate
	fCommissionPaid
	fROPPaidOn
	fROPPct
	fPremiumsPaid
	fFaceChangeYear
	fFaceBeforeChange
	fImpairment
	fUnderwrittenLE
	fMedicalLEReduction
	fLumpSums
	fBlock
	fETIAmount
	fETIExpiry
	fETIEndowment
	fPremCreditHeld
	fGLWBRollUpYears
	fLoanCollateral
	fSGLost
	fSGFailed
	fGraceMonths
	fGraceFees
	fGraceCOI
	fGLWBAmount
	fGLWBUtilized
	fGLWBRollUpBase
	fPremiumFace
	fAvgSum
	fAvgMonths
	fAvgStart
	fGLWBWPolicies
	fGLWBWValues
	fGLWBWBase
	fGLWBWAmount
	fGLWBWRollUpBase
	fGLWBWMinimum
	fBenefitType
	fDeferralMonths
	fRatedYears
	nFields
)

// record holds one record's fields as text, indexed by field number.
type record [nFields]string

// fieldDef is one model point field the engine understands.
type fieldDef struct {
	name     string
	label    string // the field's name on the page
	kind     fieldKind
	required bool
	dflt     string // used when an optional field is not in the layout
	help     string
	section  string // sectionDetails or sectionValues: where the product page lists it
	num      int    // field number (position in inforceFields)
	blank    yamlx.BlankDefault
}

// The product page's two in-force sections (FieldSection): Policy details,
// fixed at issue or about the policy itself, and Policy values, balances
// and states at the valuation date.
const (
	sectionDetails = "details"
	sectionValues  = "values"
)

// FieldSection is the product page's section for an in-force field:
// "details" (Policy details) or "values" (Policy values); "" for a name
// that is not a field.
func FieldSection(name string) string {
	if i := fieldNumber(name); i >= 0 {
		return inforceFields[i].section
	}
	return ""
}

// identityFields are the in-force fields that say which policy a record
// is and who it insures, fixed at issue (IdentityField): the product
// page's In-force file page maps them; every other field is mapped on the
// input page that reads it.
var identityFields = []string{"id", "issue_date", "plan_code", "sex", "issue_age", "smoker", "uw_class", "joint_sex", "joint_issue_age"}

// IdentityField reports whether an in-force field is part of a record's
// identity (identityFields), in the order the page lists them: its place,
// or -1 for a field that is not.
func IdentityField(name string) int { return slices.Index(identityFields, name) }

// InforceFields lists the model point fields a layout can map, in order.
var inforceFields = []fieldDef{
	{"id", "Policy number", kindText, false, "", "Policy identifier; payout benefit streams may share it. Otherwise unique. Not mapped: R and the data row number (R1 for the first).", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"plan_code", "Plan code", kindText, false, "", "Plan code of the policy. The statements are grouped by it. Blank: no plan code.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"sex", "Sex", kindText, false, "", "Sex of the insured: M or F. A code in the file is matched in step 4. Blank: male.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"issue_age", "Issue age", kindInt, false, "", "Age of the insured at issue, in years. Blank: 0.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"issue_date", "Issue date", kindDate, false, "", "Date the policy was issued. Durations count from the 1st of its month; a policy issued on the valuation date is in force, its first premium paid. Blank: 2000-01-01.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"face", "Face amount", kindNumber, false, "", "Death benefit per policy at the valuation date. Blank: 0, no death benefit.", sectionDetails, 0, yamlx.BlankDefault{Value: "0, no death benefit", Class: "feature"}},
	{"face_growth", "Face growth rate", kindNumber, false, "0", "Annual rate the face amount grows by. Blank: 0.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "rate"}},
	{"policy_count", "Policies per record", kindNumber, false, "", "Number of policies the record stands for. Blank: 1, on a deferred annuity too.", sectionDetails, 0, yamlx.BlankDefault{Value: "1", Class: "multiplicative"}},
	{"premium_mode", "Premium mode", kindText, false, "", "How often premiums are paid: single, annual, semiannual, quarterly or monthly; a code is matched in step 4. Blank: annual; single on a payout or deferred annuity.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"pay_years", "Premium-paying years", kindInt, false, "", "Years premiums are paid for; a single premium's is 1. Blank: the whole cover, to the term's end, maturity or age 121; 1 on a deferred annuity.", sectionDetails, 0, yamlx.BlankDefault{Value: "the whole cover, to the term's end, maturity or age 121; 1 on a deferred annuity", Class: "feature"}},
	{"modal_premium", "Premium", kindNumber, false, "", "Premium per payment, per policy (a single premium contract's one premium). Life products and payout annuities need it. Blank: 0.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"rop", "Return of premium", kindSwitch, false, "N", "Y when the policy returns its premiums, on death or at expiry. Blank: N.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"rop_years", "Return of premium years", kindInt, false, "", "Policy years in which premiums are returned, from issue. Read when the policy returns its premiums.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"rop_interest", "Return of premium interest", kindNumber, false, "", "Annual interest credited on the premiums returned. On a payout annuity, credited on the premium returned on death before the first payment.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "rate"}},
	{"graded", "Graded death benefit", kindSwitch, false, "N", "Y when the death benefit is graded in the first policy years. Blank: N.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"graded_pcts", "Graded percentages", kindList, false, "", "Share of the face amount paid on death in policy years 1, 2, …, separated by |. Read when the death benefit is graded.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"coverage_years", "Coverage years", kindInt, false, "", "Years of cover from issue. Blank: no limit.", sectionDetails, 0, yamlx.BlankDefault{Value: "no limit", Class: "feature"}},
	{"coverage_to_age", "Coverage to age", kindInt, false, "", "Cover ends at the policy anniversary at this attained age. Blank: no limit.", sectionDetails, 0, yamlx.BlankDefault{Value: "no limit", Class: "feature"}},
	{"uw_class", "Underwriting class", kindText, false, "", "Substandard, standard, standard plus, preferred or super preferred; residual standard reads as standard. A code in the file is matched in step 4. Blank: no class.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"smoker", "Smoker status", kindText, false, "", "Smoker or nonsmoker. A code in the file is matched in step 4. Blank: no smoker status.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"cohort", "Cohort", kindText, false, "", "A label the assumptions can vary by. Blank: no cohort.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"plt_to_age", "Post-level term to age", kindInt, false, "", "After the level term, cover renews on annual renewable term premiums to the anniversary at this attained age. Blank: no post-level term.", sectionDetails, 0, yamlx.BlankDefault{Value: "no post-level term", Class: "feature"}},
	{"annuity_form", "Annuity form", kindText, false, "", "Certain, certain and temporary, life or temporary. A code in the file is matched in step 4. Blank: life.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"annuity_payment", "Annuity payment", kindNumber, false, "", "The first payment, before any cost-of-living increase or survivor reduction, or today's payment under Payment basis current. Blank: 0, the annuity pays nothing.", sectionDetails, 0, yamlx.BlankDefault{Value: "0, the annuity pays nothing", Class: "feature"}},
	{"payment_basis", "Payment basis", kindText, false, "", "Original: the payment at the first payment date. Current: the payment being paid at the valuation date, after increases and any survivor reduction. Blank: original.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"annuity_frequency", "Payment frequency", kindText, false, "", "How often the annuity is paid: annual, semiannual, quarterly or monthly. A code in the file is matched in step 4. Blank: annual.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"certain_years", "Certain years", kindInt, false, "", "Years the payments are certain, on the certain and the certain and temporary forms.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"temporary_years", "Temporary years", kindInt, false, "", "Years of life-contingent payments: after the certain period on the certain and temporary form, from the first payment on the temporary form.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"account_value", "Account value", kindNumber, false, "", "Account value per policy at the valuation date. Blank: 0, or the sum of the strategy values.", sectionValues, 0, yamlx.BlankDefault{Value: "0, or the sum of the strategy values", Class: "feature"}},
	{"minimum_cash_value", "Minimum cash value", kindNumber, false, "", "Guaranteed minimum cash value per policy at the valuation date. Read once lifetime withdrawals have started. Blank: rebuilt from the premiums since issue, with no withdrawals.", sectionValues, 0, yamlx.BlankDefault{Value: "rebuilt from the premiums since issue, with no withdrawals", Class: "feature"}},
	{"credited_rate", "Credited rate", kindNumber, false, "", "Annual rate declared for the rest of the guarantee period in progress. Blank: from the crediting rules in the assumptions.", sectionValues, 0, yamlx.BlankDefault{Value: "the product's declared rate or guaranteed rate, then scenario, then 0", Class: "rate"}},
	{"db_option", "Death benefit option", kindText, false, "", "A, level, or B, increasing; on interest-sensitive whole life, B is the fund plus the sum assured. A code in the file is matched in step 4. Blank: A.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"target_premium", "Target premium", kindNumber, false, "", "Annual target premium per policy, for commissions. Blank: 0, all premium is excess.", sectionDetails, 0, yamlx.BlankDefault{Value: "0, all premium is excess", Class: "feature"}},
	{"surrender_charge_face", "Surrender charge face", kindNumber, false, "", "Face amount per policy the surrender charge per 1,000 applies to. Blank: the face amount.", sectionDetails, 0, yamlx.BlankDefault{Value: "the face amount", Class: "feature"}},
	{"initial_face", "Face at issue", kindNumber, false, "", "Face amount per policy at issue, for charges per 1,000 of the face at issue. Blank: the face at the valuation date.", sectionDetails, 0, yamlx.BlankDefault{Value: "the face at the valuation date", Class: "feature"}},
	{"joint_sex", "Joint life sex", kindText, false, "", "Sex of the second life: M or F, needed with the joint life issue age. A code in the file is matched in step 4.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"joint_issue_age", "Joint life issue age", kindInt, false, "", "Age of the second life at issue, for a joint annuity. Blank: single life.", sectionDetails, 0, yamlx.BlankDefault{Value: "single life", Class: "feature"}},
	{"survivor_pct", "Survivor share", kindNumber, false, "", "Share of the payment paid after the death that reduces it, 0 to 1. Blank: 1 on a joint annuity.", sectionDetails, 0, yamlx.BlankDefault{Value: "1", Class: "multiplicative"}},
	{"reduce_on", "Reducing death", kindText, false, "", "The death that reduces a joint payment: any death, or the primary death for a contingent annuitant. Blank: any death.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"annuitant_status", "Annuitant status", kindText, false, "", "Who is alive at the valuation date: both, the primary only, the secondary only, the one life, or no one. Blank: both, or the one life.", sectionValues, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"payment_timing", "Payment timing", kindText, false, "", "Immediate: the first payment one period after issue. Due: on the issue date. Blank: immediate.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"first_payment_date", "First payment date", kindDate, false, "", "Date of the first annuity payment, read as the 1st of its month. Blank: one period after issue for an annuity immediate, the issue date for an annuity due.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"cola_rate", "Cost-of-living increase", kindNumber, false, "", "Annual increase in the payment on each anniversary of the first payment. Blank: 0.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "rate"}},
	{"cola_type", "Cost-of-living increase type", kindText, false, "", "Compound or simple cost-of-living increases. Blank: compound.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"refund_type", "Refund type", kindText, false, "", "None, cash refund or installment refund. Blank: none.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"deferral_death_benefit", "Death before first payment", kindText, false, "", "Paid on death before the first payment: none, or return of premium, the premium accumulated at the return of premium interest. Blank: none.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"payments_to_date", "Payments to date", kindNumber, false, "", "Payments per policy before the valuation date, with a refund; reaching the premium ends it. Read under Payment basis current or after a reducing first death. Blank: from the schedule.", sectionValues, 0, yamlx.BlankDefault{Value: "from the schedule", Class: "feature"}},
	{"treaty", "Treaties", kindText, false, "", "The treaties this policy is ceded under, by name, separated by ;. Blank: none.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"strategies", "Index strategies", kindList, false, "", "The index strategies held, by the names in the assumptions, separated by |. Blank: all the account value in a fixed account (the assumptions' fixed strategy, else one crediting 0).", sectionValues, 0, yamlx.BlankDefault{Value: "all the account value in a fixed account (the assumptions' fixed strategy, else one crediting 0)", Class: "rate"}},
	{"strategy_values", "Strategy values", kindList, false, "", "Account value per policy in each strategy at the valuation date, in strategy order. They sum to the account value.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "rate"}},
	{"strategy_current_rates", "Strategy current rates", kindList, false, "", "Each strategy's cap, participation rate, spread, trigger rate, declared rate or credit for the term in progress, in strategy order. Blank: from the assumptions.", sectionValues, 0, yamlx.BlankDefault{Value: "each strategy's declared value, then scenario, then 0", Class: "rate"}},
	{"term_months_elapsed", "Months into the term", kindInt, false, "", "Months of the crediting term in progress already run at the valuation date, taken modulo each strategy's term. Blank: counted from the issue date.", sectionValues, 0, yamlx.BlankDefault{Value: "counted from the issue date", Class: "feature"}},
	{"strategy_term_returns_to_date", "Index returns to date", kindList, false, "", "Each strategy's index return from the start of the term in progress to the valuation date, in its own measure, in strategy order. Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "rate"}},
	{"dividend_option", "Dividend option", kindText, false, "", "Cash, paid-up additions, premium reduction or accumulate. A code in the file is matched in step 4. Blank: paid-up additions.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"pua_face", "Paid-up additions face", kindNumber, false, "", "Face amount of paid-up additions per policy at the valuation date. Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"dividend_accumulations", "Dividend accumulations", kindNumber, false, "", "Dividends left to accumulate, per policy, at the valuation date. Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"premium_credit", "Premium credit", kindNumber, false, "", "Premium credit per policy left from the last dividend under premium reduction, for the premiums still due in the policy year. Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"sg_status", "Secondary guarantee status", kindText, false, "", "Active, or lost before the valuation date: no test is then run. Under annual testing, active means it passed its last anniversary test and holds to the next. Blank: active.", sectionValues, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"shadow_account_value", "Shadow account values", kindList, false, "", "Each shadow account value per policy at the valuation date, one column per shadow account, in guarantee order (legacy: one cell, | between). May be negative. Blank: rebuilt.", sectionValues, 0, yamlx.BlankDefault{Value: "rebuilt", Class: "feature"}},
	{"sg_premiums_paid", "Guarantee premiums paid", kindList, false, "", "Premiums paid less withdrawals per policy, accumulated to the valuation date: one column per premium-based guarantee in guarantee order, or one for all (legacy: | between). Blank: rebuilt.", sectionValues, 0, yamlx.BlankDefault{Value: "rebuilt", Class: "feature"}},
	{"sg_minimum_due", "Guarantee premiums due", kindList, false, "", "Minimum or specified premiums due per policy, accumulated to the valuation date: one column per premium-based guarantee in guarantee order, or one for all (legacy: | between). Blank: rebuilt.", sectionValues, 0, yamlx.BlankDefault{Value: "rebuilt", Class: "feature"}},
	{"sg_specified_premium", "Specified premium", kindNumber, false, "", "Annual specified premium per policy, for a specified premium guarantee whose assumptions give none.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"sg_deficit", "Guarantee deficit", kindNumber, false, "", "Charges carried per policy while a guarantee held the policy at a zero account value, at the valuation date. Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"premium_pattern", "Premium pattern", kindText, false, "", "Planned: the planned premium. Minimum: the minimum or specified premium of the longest-lasting premium-based guarantee still in force, none once all have ended. Blank: planned.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"strategy_premium_allocation", "Premium split by strategy", kindList, false, "", "Share of each new premium going to each strategy, in strategy order, summing to 1. Blank: the strategy values' shares, else the default split in the assumptions.", sectionValues, 0, yamlx.BlankDefault{Value: "the strategy values' shares, else the default split in the assumptions", Class: "rate"}},
	{"glwb_benefit_base", "GLWB benefit base", kindNumber, false, "", "Benefit base per policy at the valuation date. Blank: the account value.", sectionValues, 0, yamlx.BlankDefault{Value: "the account value", Class: "feature"}},
	{"glwb_withdrawals_started", "GLWB withdrawals started", kindSwitch, false, "N", "Y when lifetime withdrawals had started by the valuation date: the policy then withdraws in full. Blank: N, the utilization in the assumptions.", sectionValues, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"glwb_start_age", "GLWB start age", kindInt, false, "", "Attained age at the first withdrawal, which sets the withdrawal percentage, once withdrawals have started. Blank: the attained age at the valuation date.", sectionValues, 0, yamlx.BlankDefault{Value: "the attained age at the valuation date", Class: "feature"}},
	{"glwb_rider", "Income rider", kindText, false, "", "The income rider (GLWB design) the policy holds, by its name in the assumptions. Read only when they list several designs. Blank: none.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"guaranteed_fund", "Guaranteed fund", kindNumber, false, "", "Fund per policy at the valuation date, rolled at the guaranteed rate. Blank: the account value.", sectionValues, 0, yamlx.BlankDefault{Value: "the account value", Class: "feature"}},
	{"increased_face", "Increased sum assured", kindNumber, false, "", "Sum assured per policy bought with excess interest, at the valuation date. Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"riders", "Riders", kindList, false, "", "Riders attached, by the names in the assumptions: one column per rider, or code and amount pairs. Legacy: one cell, separated by |, each a name or name=amount. Blank: none.", sectionDetails, 0, yamlx.BlankDefault{Value: "none", Class: "feature"}},
	{"rider_amounts", "Rider amounts", kindList, false, "", "Each rider's amount, in rider order: its face, the share of face accelerated, or a fixed claim benefit. 0 or Y: no amount; N: not held. Blank: no amount.", sectionDetails, 0, yamlx.BlankDefault{Value: "no amount", Class: "feature"}},
	{"rider_life_sex", "Rider life sex", kindText, false, "", "Sex of the secondary life on a term rider: M or F. A code in the file is matched in step 4.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"rider_life_issue_age", "Rider life issue age", kindInt, false, "", "Age at issue of the secondary life on a term rider. Blank: no secondary life.", sectionDetails, 0, yamlx.BlankDefault{Value: "no secondary life", Class: "feature"}},
	{"modal_premium_by_policy_year", "Premium by policy year", kindList, false, "", "Premium per payment in policy years 1, 2, …: a column per year (legacy: one column, separated by |); the last repeats. Blank: the premium, scaled by the assumptions.", sectionDetails, 0, yamlx.BlankDefault{Value: "the premium, scaled by the assumptions", Class: "feature"}},
	{"loan_balance", "Loan balance", kindNumber, false, "", "Loan balance per policy at the valuation date, with interest added. On an account value product the loan sits inside the account value. Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"loan_rate", "Loan rate", kindNumber, false, "", "Annual effective loan rate charged on this policy. Blank: the charged rate in the assumptions, or 0% when that is blank too.", sectionDetails, 0, yamlx.BlankDefault{Value: "the product's loan rate, then 0", Class: "rate"}},
	{"commission_paid", "Commission paid", kindNumber, false, "", "Commission paid per policy before the valuation date, on the chargeback base in the assumptions. Blank: rebuilt from the premiums paid since issue.", sectionValues, 0, yamlx.BlankDefault{Value: "rebuilt from the premiums paid since issue", Class: "feature"}},
	{"rop_paid_on", "Return of premium paid on", kindText, false, "", "Death: the premiums replace the death benefit in the return of premium years. Expiry: they go to policies in force when cover ends. Blank: expiry on term, death elsewhere.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"rop_pct", "Return of premium share", kindNumber, false, "", "Share of the accumulated premiums returned at expiry. Blank: 1.", sectionDetails, 0, yamlx.BlankDefault{Value: "1", Class: "feature"}},
	{"premiums_paid", "Premiums paid to date", kindNumber, false, "", "Total of the base policy's premiums paid per policy, from issue through the valuation date. Blank: rebuilt from the premium and the payments due since issue.", sectionValues, 0, yamlx.BlankDefault{Value: "rebuilt from the premium and the payments due since issue", Class: "feature"}},
	{"face_change_policy_year", "Face change policy year", kindInt, false, "", "Policy year, 2 or later, in which the face amount changed, at its anniversary. The face is the new face. Read by the US nonforfeiture change-in-benefit option. Blank: no change.", sectionDetails, 0, yamlx.BlankDefault{Value: "no change", Class: "feature"}},
	{"face_before_change", "Face before the change", kindNumber, false, "", "Face amount per policy before the change in face amount. Given with the face change policy year. Blank: no change.", sectionDetails, 0, yamlx.BlankDefault{Value: "no change", Class: "feature"}},
	{"impairment_basis", "Impairment basis", kindText, false, "", "Impaired-life mortality for the US statutory payout reserve: IX-A, a structured settlement's injured party, or IX-C, a medically underwritten annuity. Blank: a standard life.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"underwritten_life_expectancy", "Underwritten life expectancy", kindNumber, false, "", "Life expectancy in years at issue the medical directors or underwriters gave the injured party, their average. Read with impairment basis IX-A.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"medical_le_reduction", "Medical life expectancy reduction", kindNumber, false, "", "Medically supported reduction in life expectancy at issue, a decimal from 0 up to 1 (0.40 for 40%). Read with impairment basis IX-C.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"lump_sums", "Lump sums", kindText, false, "", "Lump sums per contract as policy month:amount, separated by ; (60:40000;120:40000). Guaranteed; add :life for one paid only to a living annuitant. Blank: none.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"block", "Block", kindText, false, "", "Reserved tag, checked not used: every record must name the block its line is in, since a line is in one block. Blank: not checked.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"eti_amount", "Extended term amount", kindNumber, false, "", "Death benefit per policy at the valuation date of a record whose policies are on extended term insurance (the rolled snapshot writes it). Blank: not on extended term.", sectionValues, 0, yamlx.BlankDefault{Value: "not on extended term", Class: "feature"}},
	{"eti_expiry_month", "Extended term expiry month", kindInt, false, "", "Policy month (months since issue) at whose start the extended term cover ends. Read with the extended term amount.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"eti_endowment", "Extended term endowment", kindNumber, false, "", "Pure endowment per policy paid at the end of the extended term cover, bought by a cash value above the term's cost. Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"premium_credit_held", "Premium credit held", kindNumber, false, "", "Premium credit of policies gone that is held to the next anniversary and paid then, per policy in force (the rolled snapshot writes it). Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"glwb_roll_up_years", "GLWB roll-up years used", kindInt, false, "", "Roll-up anniversaries already credited when the GLWB roll-up counts its years from the valuation date (the rolled snapshot writes it). Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"loan_collateral", "Loan collateral", kindNumber, false, "", "Collateral per policy of a standard loan at the valuation date, inside the account value and credited at the collateral rate (the rolled snapshot writes it). Blank: the loan balance.", sectionValues, 0, yamlx.BlankDefault{Value: "the loan balance", Class: "feature"}},
	{"sg_lost_guarantees", "Guarantees lost", kindList, false, "", "The secondary guarantees lost before the valuation date, by their names in the assumptions, while others hold (the rolled snapshot writes it). Blank: none.", sectionValues, 0, yamlx.BlankDefault{Value: "none", Class: "feature"}},
	{"sg_failed_last_test", "Guarantees failing", kindList, false, "", "Annually tested secondary guarantees that failed their last anniversary test and may pass again, by name (the rolled snapshot writes it). Blank: none.", sectionValues, 0, yamlx.BlankDefault{Value: "none", Class: "feature"}},
	{"grace_months_in_default", "Months in default", kindInt, false, "", "Months the policy has been in default at the valuation date, within its grace period (the rolled snapshot writes it). Blank: not in default.", sectionValues, 0, yamlx.BlankDefault{Value: "not in default", Class: "feature"}},
	{"grace_arrears_fees", "Fees in arrears", kindNumber, false, "", "Policy fees per policy left unpaid in default and carried to the next month (the rolled snapshot writes it). Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"grace_arrears_coi", "COI in arrears", kindNumber, false, "", "Cost of insurance per policy left unpaid in default and carried to the next month (the rolled snapshot writes it). Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"glwb_guaranteed_amount", "GLWB guaranteed amount", kindNumber, false, "", "Annual guaranteed withdrawal per policy once withdrawals have started (the rolled snapshot writes it). Blank: the withdrawal percentage at the start age on the benefit base.", sectionValues, 0, yamlx.BlankDefault{Value: "the withdrawal percentage at the start age on the benefit base", Class: "feature"}},
	{"glwb_utilization_reached", "GLWB utilization reached", kindNumber, false, "", "Share of the cell's policies whose withdrawals have started, the record holding those not started (the rolled snapshot writes it). Blank: 0.", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"glwb_roll_up_base", "GLWB roll-up base", kindNumber, false, "", "Base per policy a simple GLWB roll-up runs on (the rolled snapshot writes it). Blank: rebuilt from the benefit base.", sectionValues, 0, yamlx.BlankDefault{Value: "rebuilt from the benefit base", Class: "feature"}},
	{"premium_face", "Premium face", kindNumber, false, "", "Face per policy a rate per 1,000 premium is priced on (the rolled snapshot writes it once the face has changed). Blank: the face.", sectionValues, 0, yamlx.BlankDefault{Value: "the face", Class: "feature"}},
	{"strategy_average_sum", "Average so far", kindList, false, "", "Each monthly average strategy's levels so far in its term, summed, ÷ the level at the valuation date, in strategy order (the rolled snapshot writes it). Blank: none.", sectionValues, 0, yamlx.BlankDefault{Value: "none", Class: "rate"}},
	{"strategy_average_months", "Months averaged", kindList, false, "", "Each monthly average strategy's months averaged so far in its term, in strategy order (the rolled snapshot writes it). Blank: none.", sectionValues, 0, yamlx.BlankDefault{Value: "none", Class: "rate"}},
	{"strategy_average_start", "Average start level", kindList, false, "", "Each monthly average strategy's level at its term's start ÷ the level at the valuation date, in strategy order (the rolled snapshot writes it). Blank: none.", sectionValues, 0, yamlx.BlankDefault{Value: "none", Class: "rate"}},
	{"glwb_withdrawing_policies", "GLWB withdrawing policies", kindNumber, false, "", "Policies whose withdrawals have started, carried on the record of those not started while more are to start (the rolled snapshot writes it). Blank: none.", sectionValues, 0, yamlx.BlankDefault{Value: "none", Class: "feature"}},
	{"glwb_withdrawing_values", "GLWB withdrawing values", kindList, false, "", "Account value per withdrawing policy in each account, in the record's account order: one, or one per strategy. With the withdrawing policies (the rolled snapshot writes it).", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"glwb_withdrawing_base", "GLWB withdrawing base", kindNumber, false, "", "Benefit base per withdrawing policy, with the withdrawing policies (the rolled snapshot writes it).", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"glwb_withdrawing_amount", "GLWB withdrawing amount", kindNumber, false, "", "Annual guaranteed withdrawal per withdrawing policy, with the withdrawing policies (the rolled snapshot writes it).", sectionValues, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"glwb_withdrawing_roll_up_base", "GLWB withdrawing roll-up base", kindNumber, false, "", "Base per withdrawing policy a simple GLWB roll-up runs on, with the withdrawing policies (the rolled snapshot writes it). Blank: the withdrawing base.", sectionValues, 0, yamlx.BlankDefault{Value: "the withdrawing base", Class: "feature"}},
	{"glwb_withdrawing_minimum_cash_value", "GLWB withdrawing minimum cash value", kindNumber, false, "", "Guaranteed minimum cash value per withdrawing policy, with the withdrawing policies (the rolled snapshot writes it). Blank: rebuilt.", sectionValues, 0, yamlx.BlankDefault{Value: "rebuilt", Class: "feature"}},
	{"benefit_type", "Benefit type", kindText, false, "", "Recurring annuity payments or one lump sum. Each benefit stream is a separate record; payout benefit streams may share a policy number.", sectionDetails, 0, yamlx.BlankDefault{Value: "", Class: ""}},
	{"deferral_months", "Deferral months", kindInt, false, "", "Months from issue to the first payment, including a lump sum. Use this or first payment date. An explicit zero pays at issue.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "feature"}},
	{"rated_years", "Rated years", kindInt, false, "", "Years added to the primary annuitant's true age for experience mortality. Grade-off uses true attained age; lookup ages round down without interpolation. Blank: 0.", sectionDetails, 0, yamlx.BlankDefault{Value: "0", Class: "rate"}},
}

// inforceCatalog is inforceFields as a layout catalog (init).
var inforceCatalog = &layout.Catalog{
	Name:           "in-force field",
	Records:        "in-force",
	CheckAttribute: assumptions.CheckAttributeName,
	KindExamples: map[layout.Kind]string{
		layout.Date: "issue_date, first_payment_date",
		layout.List: "graded_pcts, strategies, strategy_values, strategy_current_rates, strategy_term_returns_to_date",
	},
	Retired: map[string]string{fieldMVAReferenceRate: MVAReferenceRateRetired},
	Aligned: [][]string{{fieldStrategies, fieldStrategyValues, fieldStrategyRates, fieldStratToDate, fieldStrategyAlloc, fieldAvgSum, fieldAvgMonths, fieldAvgStart}, {fieldRiders, fieldRiderAmounts}},
}

// fieldMVAReferenceRate is the retired in-force field a market value
// adjustment once read its starting rate from.
const fieldMVAReferenceRate = "mva_reference_rate"

// MVAReferenceRateRetired is the error for a layout that maps
// mva_reference_rate.
const MVAReferenceRateRetired = "mva_reference_rate is no longer used: the MVA compares the crediting rate of the guarantee period (credited_rate) with the market rate. Map the admin's declared rate to credited_rate."

// inforceAliases are the headers, beyond the field's own name, that
// suggest a column holds a field (normalized: upper case, letters and
// digits): the GUI's layout wizard suggests columns by them.
var inforceAliases = map[string][]string{
	"id":                {"POLICY", "POLICYNO", "POLICYNUMBER", "POLNO", "POLNUM", "POLICYID", "CONTRACT", "CONTRACTNO", "CERTNO", "MPID"},
	"plan_code":         {"PLAN", "PLANCD", "PLANCODE", "PRODUCT", "PRODCD"},
	"sex":               {"SEX", "GENDER", "INSDSEX", "SEXCD", "INSUREDSEX"},
	"issue_age":         {"AGE", "ISSAGE", "ISSUEAGE", "AGEATISSUE", "INSDAGE"},
	"issue_date":        {"ISSDT", "ISSUEDATE", "ISSUEDT", "ISSDATE", "EFFDT", "EFFDATE", "EFFECTIVEDATE"},
	"face":              {"FACE", "FACEAMT", "FACEAMOUNT", "SUMASSURED", "SUMINSURED", "BENEFIT", "CURFACE", "CURFACEAMT", "DEATHBENEFIT", "DB"},
	"face_growth":       {"GROWTH", "GROWTHPCT", "GROWTHRATE", "FACEGROWTH", "GRW", "GRWBP"},
	"policy_count":      {"COUNT", "CNT", "POLCNT", "POLICYCOUNT", "NUMPOL", "POLICIES", "UNITS"},
	"premium_mode":      {"MODE", "PREMMODE", "PREMIUMMODE", "MD", "BILLMODE", "PAYMODE"},
	"pay_years":         {"PAYYRS", "PAYYEARS", "PY", "PREMYRS", "PAYPERIOD"},
	"modal_premium":     {"PREM", "PREMIUM", "MODALPREM", "MODALPREMIUM", "MODPREM"},
	"rop":               {"ROPIND", "ROPFLAG", "ROP"},
	"rop_years":         {"ROPYRS", "ROPYEARS", "RY"},
	"rop_interest":      {"ROPINT", "ROPINTPCT", "ROPRATE", "RI"},
	"graded":            {"GRADED", "GRADEDIND", "GRADEDFLAG", "GRADEDSCHED"},
	"graded_pcts":       {"GRADEDPCTS", "GRADEDSCHED", "GRADEDSCHEDULE"},
	"uw_class":          {"CLASS", "UWCLASS", "RISKCLASS", "UNDERWRITINGCLASS"},
	"smoker":            {"SMOKER", "SMOKERIND", "TOBACCO", "SMKR"},
	"account_value":     {"AV", "ACCTVAL", "ACCOUNTVALUE", "FUNDVALUE", "FUND"},
	"credited_rate":     {"CREDRATE", "CREDITEDRATE", "CURRATE"},
	"annuity_payment":   {"PAYMENT", "ANNPMT", "BENEFITAMT"},
	"annuity_frequency": {"FREQ", "FREQUENCY", "PMTFREQ"},
	"loan_balance":      {"LOAN", "LOANBAL", "LOANBALANCE", "LOANAMT"},
	"loan_rate":         {"LOANRATE", "LOANINT"},
	"target_premium":    {"TARGET", "TARGETPREM", "TGTPREM"},
	"db_option":         {"DBOPT", "DBOPTION"},
	"dividend_option":   {"DIVOPT", "DIVOPTION"},
	// The feature fields: the wizard offers them only while their feature
	// is on, and says when a column matching one suggests a feature that
	// is off.
	"glwb_benefit_base":        {"BENBASE", "BENEFITBASE", "GLWBBASE", "GLWBBB", "INCOMEBASE"},
	"glwb_withdrawals_started": {"GLWBSTARTED", "WDSTARTED", "INCOMESTARTED", "LIFETIMEWD"},
	"glwb_start_age":           {"GLWBSTARTAGE", "WDSTARTAGE", "INCOMESTARTAGE"},
	"glwb_rider":               {"GLWBRIDER", "INCOMERIDER", "GLWBCODE", "GLWBPLAN"},
	"minimum_cash_value":       {"MCV", "MINCV", "MINCASHVALUE", "NFCV"},
	"premiums_paid":            {"PREMPAID", "PREMIUMSPAID", "PREMPAIDITD", "TOTPREMPAID", "CUMPREM"},
}

// inforceFallbacks are headers, normalized as inforceAliases', that suggest
// a field only when no column is headed with its name or an alias: a
// payout annuity's single premium is its premium.
var inforceFallbacks = map[string][]string{
	"modal_premium": {"SINGLEPREMIUM"},
}

// init numbers the catalog and builds the layout catalog from it;
// TestInforceFieldNumbers checks the numbers and the f* constants are in
// step.
func init() {
	choices := fieldChoices()
	inforceCatalog.Fields = make([]layout.Field, len(inforceFields))
	for i := range inforceFields {
		f := &inforceFields[i]
		f.num = i
		c := layout.Field{Name: f.name, Label: f.label, Kind: f.kind, Required: f.required, Default: f.dflt, Blank: f.blank, Help: f.help, Choices: choices[f.name], Aliases: inforceAliases[f.name], Fallbacks: inforceFallbacks[f.name]}
		if f.kind == kindSwitch {
			c.Choices = []string{"Y", "N"}
		}
		inforceCatalog.Fields[i] = c
	}
}

// InforceCatalog is the in-force fields a layout can map, as a layout
// catalog (the GUI's layout wizard reads it).
func InforceCatalog() *layout.Catalog { return inforceCatalog }

// FieldNames returns the names a layout can map.
func FieldNames() []string { return inforceCatalog.FieldNames() }

// CatalogField describes one in-force field a layout can map, for the
// GUI's File formats page and layout wizard.
type CatalogField struct {
	Name     string
	Label    string
	Help     string
	Required bool
	Default  string // the value of an optional field the layout leaves out ("" = blank)
	// Kind is how the reader reads it: text, integer, number, date,
	// switch (Y or N) or list.
	Kind string
	// Choices are the values a text field with fixed choices reads, as the
	// engine writes them (a code table maps a file's codes to them); nil
	// for a free field. TestCatalogChoices reads a record per value.
	Choices []string
	// Section is the product page's section for it (FieldSection).
	Section string
}

// The fixed choices of the text fields read with parseChoice, as written,
// the default (read as "") first.
var (
	reduceOns             = []string{"any_death", string(ReduceOnPrimaryDeath)}
	paymentTimings        = []string{"immediate", string(PaymentDue)}
	colaTypes             = []string{"compound", string(COLASimple)}
	refundTypes           = []string{"none", string(RefundCash), string(RefundInstallment)}
	paymentBases          = []string{"original", string(PaymentCurrent)}
	deferralDeathBenefits = []string{"none", string(DeferralReturnOfPremium)}
	sgStatuses            = []string{"active", string(SGLost)}
	premiumPatterns       = []string{"planned", string(PayMinimum)}
)

// fieldChoices are the catalog fields with fixed choices and the values
// the reader takes for each (the ones it parses with yamlx.Choice share the
// parser's list; the others' parsers also take aliases, left out here).
func fieldChoices() map[string][]string {
	sexes := []string{"M", "F"}
	classes := make([]string, len(assumptions.UWClasses))
	for i, c := range assumptions.UWClasses {
		classes[i] = string(c)
	}
	return map[string][]string{
		"sex":                    sexes,
		"joint_sex":              sexes,
		"rider_life_sex":         sexes,
		"premium_mode":           premiumModes,
		"uw_class":               classes,
		"smoker":                 {string(assumptions.Smoker), string(assumptions.Nonsmoker)},
		"annuity_form":           annuityForms,
		"benefit_type":           annuityBenefitTypes,
		"annuity_frequency":      annuityFrequencies,
		"db_option":              {"A", "B"},
		"reduce_on":              reduceOns,
		"annuitant_status":       annuitantStatuses,
		"payment_timing":         paymentTimings,
		"cola_type":              colaTypes,
		"refund_type":            refundTypes,
		"payment_basis":          paymentBases,
		"deferral_death_benefit": deferralDeathBenefits,
		"impairment_basis":       impairmentBases,
		"dividend_option":        dividendOptions,
		"sg_status":              sgStatuses,
		"premium_pattern":        premiumPatterns,
	}
}

// ChoiceOf is the choice of a coded in-force field (one with fixed
// choices: sex, smoker, premium_mode, dividend_option ...) the engine
// reads a file's value v as, written as the catalog's Choices write it,
// and whether the engine reads v at all: v is a choice (without regard to
// case) or one of the engine's own aliases for one (MALE, NS, standard+,
// level, arrears). The GUI's coded field rows tell matched codes from
// codes to match by it. False for a blank v or a field with no choices.
func ChoiceOf(field, v string) (string, bool) {
	i := fieldNumber(field)
	v = strings.TrimSpace(v)
	if i < 0 || v == "" {
		return "", false
	}
	choices := inforceCatalog.Fields[i].Choices
	find := func(s string) (string, bool) {
		for _, c := range choices {
			if strings.EqualFold(c, s) {
				return c, true
			}
		}
		return "", false
	}
	if c, ok := find(v); ok {
		return c, true
	}
	switch field {
	case "sex", "joint_sex", "rider_life_sex":
		if s, err := assumptions.ParseSex(v); err == nil {
			return find(map[assumptions.Sex]string{assumptions.Male: "M", assumptions.Female: "F"}[s])
		}
	case "uw_class":
		if c, err := assumptions.ParseUWClass(v); err == nil {
			return find(string(c))
		}
	case "smoker":
		if c, err := assumptions.ParseSmokerStatus(v); err == nil {
			return find(string(c))
		}
	case "db_option":
		switch o, _ := ParseDBOption(v); o {
		case DBLevel:
			return "A", true
		case DBIncreasing:
			return "B", true
		}
	case "payment_timing":
		if t, ok := OldPaymentTiming(v); ok {
			return find(t)
		}
	}
	return "", false
}

// Catalog lists the in-force fields a layout can map, in order.
func Catalog() []CatalogField {
	out := make([]CatalogField, len(inforceCatalog.Fields))
	for i, f := range inforceCatalog.Fields {
		out[i] = CatalogField{Name: f.Name, Label: f.Label, Help: f.Help, Required: f.Required, Default: f.Default, Kind: f.Kind.String(), Choices: f.Choices, Section: inforceFields[i].section}
	}
	return out
}

// FieldMapping is where and how a layout reads one field, as the layout
// gives it.
type FieldMapping = layout.FieldMapping

// InforceLayout describes an in-force file: a layout on the in-force
// catalog.
type InforceLayout struct {
	*layout.Layout
}

// ForBasis is the layout a line on basis b reads its in-force file with:
// l itself, or, when the basis names every policy's dividend option
// (dividends.option other than inforce), a copy that does not read the
// records' dividend_option, so a code in it is neither looked up nor
// checked.
func (l *InforceLayout) ForBasis(b *assumptions.Basis) *InforceLayout {
	if b == nil || b.Dividends == nil || b.Dividends.Option == "" || b.Dividends.Option == assumptions.DividendOptionInforce || !l.Maps(fieldDividendOption) {
		return l
	}
	return &InforceLayout{l.Without(fieldDividendOption)}
}

// BuiltinStandardLayout is the reserved name of the built-in standard
// layout (StandardLayout), which is not a path.
const BuiltinStandardLayout = "builtin:standard"

// StandardLayout is the built-in standard layout: a comma-delimited file
// with a header row whose columns are named as the catalog's fields
// (dates YYYY-MM-DD, lists separated by |), with no code tables or scales.
// It is built from the catalog, so a new field is in it. Every field is
// optional by column: a reader of a cells file (ReadCells) leaves out the
// fields whose column the file does not have, as if unmapped.
func StandardLayout() *InforceLayout {
	l, err := layout.Parse([]byte(StandardLayoutYAML()), BuiltinStandardLayout, inforceCatalog)
	if err != nil {
		panic("the built-in standard layout does not parse: " + err.Error()) // the catalog's own fields
	}
	return &InforceLayout{l}
}

// StandardLayoutYAML is the built-in standard layout's text, for a file
// that reads as it (the rolled snapshot's layout, internal/runner/rolled.go).
func StandardLayoutYAML() string {
	var b strings.Builder
	b.WriteString("name: Actuarigo standard (built-in)\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n")
	for _, f := range inforceFields {
		fmt.Fprintf(&b, "  %s: {column: %s", f.name, f.name)
		if f.kind == kindDate {
			b.WriteString(", date_format: YYYY-MM-DD")
		}
		b.WriteString("}\n")
	}
	return b.String()
}

// Standard reports whether the layout is the built-in standard layout.
func (l *InforceLayout) Standard() bool { return l.SourceFile == BuiltinStandardLayout }

// LoadInforceLayout reads and checks a layout YAML, or gives the built-in
// standard layout for its reserved name (BuiltinStandardLayout). Unknown
// keys, unknown fields, missing required fields and inconsistent settings
// are errors.
func LoadInforceLayout(path string) (*InforceLayout, error) {
	if path == BuiltinStandardLayout {
		return StandardLayout(), nil
	}
	l, err := layout.Load(path, inforceCatalog)
	if err != nil {
		return nil, err
	}
	return &InforceLayout{l}, nil
}

// ParseInforceLayout is LoadInforceLayout on a layout's bytes (the GUI's
// layout wizard parses the YAML it builds with it): source names the
// layout in errors and is its SourceFile.
func ParseInforceLayout(raw []byte, source string) (*InforceLayout, error) {
	l, err := layout.Parse(raw, source, inforceCatalog)
	if err != nil {
		return nil, err
	}
	return &InforceLayout{l}, nil
}

// LayoutFileShape is a layout file's YAML shape, as the other loaders'
// FileShape: the GUI's wizard test checks it handles every key.
func LayoutFileShape() any { return layout.FileShape() }

// InforceReader streams model points from an in-force file.
type InforceReader struct {
	allowDuplicateIDs bool
	uniqueIDsFor      string
	configErr         error
	// Reject, when set, receives each row that fails after the header (at
	// the CSV level, in conversion, in the field rules, against the line's
	// product, or as a duplicate id): its line number, the row as read, the
	// reason and the fields it is about (Rejection). Next then skips the row
	// and goes on. Nil stops at the first bad row, with an error naming its
	// line.
	Reject func(r Rejection)
	// Observe, when set, sees every row the layout reads (rejected ones
	// too), converted by the layout, before the row is built or checked
	// (layout.Reader.Observe); it does not change what Next returns. The
	// GUI's in-force summary counts a file's values with it.
	Observe func(row *layout.Row)

	r      *layout.Reader
	layout *InforceLayout // the layout read (SetProduct checks it maps what the product needs)
	mp     ModelPoint     // the row last accepted
	// col and cur are accept's record and model point, reused row to row.
	col     record
	cur     ModelPoint
	product string // checked against each record when set
	// needs are the field numbers of the fields the product needs beyond
	// every product's (needs, in order), and defaults its defaults
	// (SetProduct).
	needs     []int
	defaults  []fieldDefault
	valuation time.Time          // the run's valuation date, for the duration checks (SetValuationDate); zero for none
	basis     *assumptions.Basis // the line's basis, checked against each record when set (SetBasis)
	// givesMode is set when the basis gives each policy's premium mode
	// (premium.mode, basisMode).
	givesMode                   bool
	inspectUnsupportedULOptionC bool
	// attrs are the in-force attributes the line's basis and treaties use
	// (SetBasis, SetTreaties), resolved for each record so that a bad value
	// is the record's error.
	attrs assumptions.Attributes
	// misses tallies the records a rate table in the basis has no row for
	// (nil when it reads none): each runs at the key's blank meaning (TB
	// D10), and the run log has one note per table (TableMissNotes).
	misses *assumptions.TableMisses
	// feeTreaties are the line's treaties whose recapture fee some records
	// may not use (SetTreaties); feeUnused counts them (TableMissNotes).
	feeTreaties []*reinsurance.Treaty
	feeUnused   []int
	// line and block are the line and its block, set by SetBlock; a record
	// naming another block stops the load (blockErr).
	line, block string
	blockErr    error
	// project, when set, projects each record alone (SetProjectionCheck).
	project func(mp ModelPoint) error
	// unit, when set, refuses a record with no reporting unit (SetUnitCheck).
	unit func(mp *ModelPoint) error
	// filter, when set, passes over each record it returns false for, once
	// built and before any check (SetFilter).
	filter func(mp *ModelPoint) bool
	// cells is set for a cells file (cells.go): a record names the
	// strategies its premiums go to with their values blank.
	cells bool
	// ignoreSG blanks each record's secondary guarantee fields
	// (IgnoreSecondaryGuaranteeFields); ignoredSG counts the records that
	// had some.
	ignoreSG  bool
	ignoredSG int
	// ignorePLT blanks each record's post-level term to age
	// (IgnorePostLevelTermAge).
	ignorePLT bool
	// oldTimings counts the records giving payment_timing a deprecated
	// value (arrears, advance: OldPaymentTiming).
	oldTimings int
	// faceChanges counts the records accepted with the change fields
	// (face_change_policy_year, face_before_change: FaceChanges).
	faceChanges int
	// blanks counts, by field number, the records that leave a field their
	// product needs blank and so take its blank meaning (BlankFields).
	blanks map[int]int
	// keep applies the line's keep_records (SetKeep); nil keeps every row.
	keep *keeper
	// pair is set when the layout reads a strategy list from several
	// columns or as a constant list: each record's strategy lists are
	// paired (pairStrategies); pairRider the same for the riders
	// (pairRiders). lists are the field numbers of the list fields so
	// read: one whose entries are all blank is blank.
	pair, pairRider, riderPerItem bool
	lists                         []int
	// derived are the fields the layout gives by rules or a table in
	// place of a column (UI03, layout.Derived): each record's value is
	// read for its policy before the record is built (derive); nil for
	// none, the path every shipped layout takes.
	derived *assumptions.DerivedFields
	// fund is the line's fund by deposit year (SetFundByDepositYear), nil
	// for none; fundBlank and fundScaled count the records accepted with
	// no shares in it and with shares scaled to sum to 1.
	fund                  *FundByDepositYear
	fundBlank, fundScaled int
}

// newDerived reads the layout's derived fields' rules and tables (a table
// relative to the layout's file) through the shared step
// (assumptions.DerivedFields). A rule on an attribute the layout does not
// declare is an error.
func newDerived(l *InforceLayout) (*assumptions.DerivedFields, error) {
	ds := l.Derived()
	if len(ds) == 0 {
		return nil, nil
	}
	attrs := l.Attributes()
	specs := make([]assumptions.DerivedSpec, len(ds))
	for i, d := range ds {
		num := fieldNumber(d.Field)
		kind := inforceFields[num].kind
		specs[i] = assumptions.DerivedSpec{Num: num, Field: d.Field, Spec: d.Spec, Text: kind == kindText || kind == kindSwitch, Date: kind == kindDate}
	}
	known := func(a string) bool { return fieldNumber(a) >= 0 || slices.Contains(attrs, a) }
	return assumptions.NewDerivedFields(specs, l.SourceFile, known, "an in-force field or an attribute the format declares")
}

// derive fills in the record's derived fields, each read for the policy
// the record's identity fields and attributes make. A field the policy
// does not resolve (no rule matches, no row) is the record's error.
func (ir *InforceReader) derive(col *record, row *layout.Row) error {
	p := assumptions.Policy{PlanCode: col[fPlan], Cohort: col[fCohort], Attrs: row.Attributes(), Numbers: ir.layout.NumberAttributes()}
	p.Sex, _ = assumptions.ParseSex(col[fSex]) // a bad one is the record's error when it is built
	if col[fClass] != "" {
		p.UWClass, _ = assumptions.ParseUWClass(col[fClass])
	}
	if col[fSmoker] != "" {
		p.Smoker, _ = assumptions.ParseSmokerStatus(col[fSmoker])
	}
	if x, err := yamlx.ParseFinite(col[fAge]); err == nil {
		p.IssueAge = int(x)
	}
	if name, err := ir.derived.Fill(col[:], p); err != nil {
		id := col[fID]
		if id == "" {
			id = "record"
		}
		return fieldErr(fmt.Errorf("%s: %w", id, err), name)
	}
	return nil
}

// OnRecord calls f with each row's fields in the engine's text form (list
// fields separated by |), after conversion and before the record is
// checked: the GUI's in-force summary reads the values a file holds.
func (ir *InforceReader) OnRecord(f func(get func(field string) string)) { ir.r.OnRecord(f) }

// OnRow calls f with each delimited row as read, before conversion: the
// GUI's in-force summary counts the columns no field reads.
func (ir *InforceReader) OnRow(f func(row []string)) { ir.r.OnRow(f) }

// ReadStats counts the rows an InforceReader has read after the header:
// Read is every row (blank fixed-width lines aside), Accepted those
// returned as model points, Rejected those passed to Reject.
type ReadStats = layout.ReadStats

// Stats counts the rows read so far; complete once Next has returned io.EOF.
func (ir *InforceReader) Stats() ReadStats { return ir.r.Stats() }

// IgnoredEntry is a file value a list field's ignore names (a rider code
// the projection does not read), and the entries holding it dropped from
// the records accepted.
type IgnoredEntry = layout.IgnoredEntry

// Ignored are the list entries the layout's ignore lists dropped from the
// records accepted so far, by field and file value; nil for none. Complete
// once Next has returned io.EOF.
func (ir *InforceReader) Ignored() []IgnoredEntry { return ir.r.Ignored() }

// AbsentColumn is a column the layout names that the in-force file lacks:
// read from the column headed with the field's name, or blank
// (layout.ReaderOptions.AbsentColumns).
type AbsentColumn = layout.AbsentColumn

// Absent are the columns the layout names that the file lacks, each read
// from the column headed with its field's name or blank; nil for none.
func (ir *InforceReader) Absent() []AbsentColumn { return ir.r.Absent() }

// openInforce is the layout reader every in-force read opens: a column the
// layout names that the file lacks reads the column headed with the
// field's name, else blank, so a format kept for another quarter's file
// still reads it (by design: choosing a file never rewrites its
// format, and an input with no column reads blank).
func openInforce(r io.Reader, l *layout.Layout) (*layout.Reader, error) {
	return layout.NewReaderWithOptions(r, l, layout.ReaderOptions{AbsentColumns: true})
}

// NewInforceReader prepares to read a file in the given layout.
func NewInforceReader(r io.Reader, l *InforceLayout) (*InforceReader, error) {
	return newInforceReader(r, l, true)
}

// newInforceReader is NewInforceReader; with absentColumns false a column
// the layout names that the file lacks refuses the file, as a sales plan's
// cells file is read (ReadCells): its columns are the plan's own, never a
// file chosen for a format kept from another.
func newInforceReader(r io.Reader, l *InforceLayout, absentColumns bool) (*InforceReader, error) {
	if l.Catalog() != inforceCatalog {
		return nil, fmt.Errorf("layout %q (%s) is not an in-force layout", l.Name, l.SourceFile)
	}
	lr, err := layout.NewReaderWithOptions(r, l.Layout, layout.ReaderOptions{AbsentColumns: absentColumns})
	if err != nil {
		return nil, err
	}
	if l.Maps("id") {
		lr.SetKey(fID)
	}
	lr.NameRows(fID, "R")
	ir := &InforceReader{r: lr, layout: l}
	if ir.derived, err = newDerived(l); err != nil {
		return nil, err
	}
	for _, m := range l.Mappings() {
		if m.Multi() {
			i := fieldNumber(m.Field)
			ir.lists = append(ir.lists, i)
			ir.pair = ir.pair || slices.Contains(strategyFields[:], i)
			ir.pairRider = ir.pairRider || i == fRiders || i == fRiderAmounts
			ir.riderPerItem = ir.riderPerItem || (i == fRiders && m.List != nil)
		}
	}
	// One amount column per rider only when rider_amounts is mapped: a
	// constant list of riders with no amounts is every record holding them
	// with no amount (pairRiders).
	ir.riderPerItem = ir.riderPerItem && l.Maps("rider_amounts")
	lr.Accept = ir.accept
	return ir, nil
}

// SetProduct checks every record read from now on against a line's
// product type: the product-specific fields it sets (CheckProduct), the
// fields the product needs (blank is a row error, checkNeeds) and the
// inputs only that product reads; a field the record leaves blank that the
// product has a default for (FieldDefault) takes it. A layout that does not
// map a field the product needs is an error here, before any row is read,
// unless the basis set before (SetBasis) gives it (basisGives: a
// rate_per_1000 premium's modal_premium).
func (ir *InforceReader) SetProduct(product string) error {
	if err := checkProductType(product); err != nil {
		return err
	}
	// A field the product needs and the layout does not map is blank in
	// every record: it runs at its blank meaning (FieldDefault, checkNeeds).
	ir.product = product
	ir.setNeeds()
	ir.defaults = nil
	for _, f := range inforceFields {
		if v, ok := FieldDefault(product, f.name); ok {
			ir.defaults = append(ir.defaults, fieldDefault{f.num, v})
		}
	}
	return nil
}

// SetAllowDuplicateIDs opts an in-force payout reader into settlement streams.
// Product support alone never disables duplicate protection.
func (ir *InforceReader) SetAllowDuplicateIDs(allow bool) error {
	if allow && !ProductSupportsRepeatedIDs(ir.product) {
		return fmt.Errorf("allow_duplicate_ids is only supported on payout annuities")
	}
	ir.allowDuplicateIDs = allow
	if allow && ir.uniqueIDsFor != "" {
		ir.configErr = fmt.Errorf("allow_duplicate_ids is not supported with %s; give each benefit stream a unique ID", ir.uniqueIDsFor)
	}
	return ir.configErr
}

// RequireUniqueIDs refuses the opt-in rather than permitting an ID-keyed
// consumer to lose or double count benefit streams. This is a configuration
// error returned by Next even with reject_rows, before any row is delivered.
func (ir *InforceReader) RequireUniqueIDs(consumer string) {
	ir.uniqueIDsFor = consumer
	if ir.allowDuplicateIDs {
		ir.configErr = fmt.Errorf("allow_duplicate_ids is not supported with %s; give each benefit stream a unique ID", consumer)
	}
}

// setNeeds sets the field numbers of the fields the product needs beyond
// every product's, on the basis (productNeeds).
func (ir *InforceReader) setNeeds() {
	ir.needs = nil
	for _, name := range productNeeds(ir.product, ir.basis) {
		ir.needs = append(ir.needs, fieldNumber(name))
	}
}

// fieldDefault is a product's default for one in-force field, by its
// field number.
type fieldDefault struct {
	num   int
	value string
}

// fieldNumber is an in-force field's number (its position in
// inforceFields).
func fieldNumber(name string) int {
	return slices.IndexFunc(inforceFields, func(f fieldDef) bool { return f.name == name })
}

// blankNeeds marks the fields the product needs (ir.needs, bit k for the
// k-th) that a record leaves blank, before the product's defaults. An
// account_value left blank with strategy_values given is not blank: it is
// their sum (FIATerms.fillAccountValue).
func (ir *InforceReader) blankNeeds(col *record) uint64 {
	var blank uint64
	for k, i := range ir.needs {
		if col[i] == "" && (i != fAV || col[fStratValues] == "") {
			blank |= 1 << k
		}
	}
	return blank
}

// checkNeeds gives a record's fields its product needs that it leaves
// blank (blankNeeds) their blank meaning, and counts them for the run log
// (BlankFields): no record is refused for a blank (the project rules, "Nothing is
// required"). Most took it as text (FieldDefault); the premium mode and
// paying years are set before validation. A blank account_value is
// not counted for a contract not yet funded at the valuation date (one
// issued after it, a new business cell), nor a blank modal_premium that a
// single premium's premiums_paid stands in for.
func (ir *InforceReader) checkNeeds(mp *ModelPoint, blank uint64) error {
	if blank == 0 {
		return nil
	}
	for k, i := range ir.needs {
		if blank&(1<<k) == 0 {
			continue
		}
		switch {
		case i == fAV && (ir.cells || ir.valuation.IsZero() || mp.IssueDate.After(ir.valuation)):
			continue
		case i == fPrem && mp.PremiumsPaid != nil && mp.PremiumMode == Single && productPaidStandsIn(ir.product) && ir.inForce(mp):
			continue // the premium paid is premiums_paid (annuityPremium)
		case i == fFace || i == fAnnPay: // blank: 0, no death benefit or no payment (validateProduct, validateAnnuity take it)
			mp.blankZero = true
		case i == fStrategies:
			ir.blankStrategies(mp)
		case !HasBlankMeaning(ir.product, inforceFields[i].name):
			// No blank meaning (an FIA's strategies, which hold its
			// account value): the record cannot be projected.
			return needsError(mp.ID, ir.product, inforceFields[i].name)
		}
		ir.countBlank(i)
	}
	return nil
}

// blankCoverEnd is a term's or an endowment's blank cover end (neither
// coverage_years nor coverage_to_age given): to age 121, the end of any
// mortality table, counted for the run log (BlankFields). A record giving
// a post-level term age (plt_to_age) keeps its blank level term, which the
// post-level term check refuses: the two contradict.
func (ir *InforceReader) blankCoverEnd(mp *ModelPoint) {
	if productBlankCoverEnd(ir.product) && mp.CoverageMonths() < 0 && mp.Traditional.PLTToAge == 0 {
		mp.Traditional.CoverageToAge = blankCoverAge
		mp.Traditional.coverEndDefaulted = true
		ir.countBlank(fCovAge)
	}
}

// blankCoverAge is the cover end a term or endowment record leaving it
// blank runs to (blankCoverEnd).
const blankCoverAge = 121

// blankPremiumText gives a record's blank premium mode and paying years,
// where the product needs them (blank, blankNeeds' bits), their blank
// meaning as text: annual (a payout annuity's single); a single premium is
// paid in 1 year. It reports whether the paying years
// of a periodic premium were blank: set on the record (blankPayYears).
func (ir *InforceReader) blankPremiumText(col *record, blank uint64) (yearsBlank bool) {
	modeBlank, payBlank := false, false
	for k, i := range ir.needs {
		if blank&(1<<k) != 0 {
			modeBlank = modeBlank || i == fMode
			payBlank = payBlank || i == fPay
		}
	}
	if !modeBlank && !payBlank {
		return false
	}
	if modeBlank {
		col[fMode] = ir.blankModeText()
	}
	if payBlank {
		col[fPay] = "1" // a single premium's; a periodic premium's is set on the record
		return col[fMode] != string(Single)
	}
	return false
}

// identityBlanks are the fields every product needs (everyProductNeeds),
// which a record leaving blank, or a layout not mapping, takes at their
// blank meaning (needBlanks): male, issue age 0, issued on 2000-01-01.
var identityBlanks = [...]int{fSex, fAge, fDate}

// blankIdentity gives a record's blank sex, issue age and issue date their
// blank meaning (needBlanks), whatever the product: no record is refused
// for them (decided 2026-11-05). It marks those it gave (bit
// k for identityBlanks[k]), for countIdentity.
func blankIdentity(col *record) (blank uint8) {
	for k, i := range identityBlanks {
		if col[i] == "" {
			col[i] = needBlanks[inforceFields[i].name].text
			blank |= 1 << k
		}
	}
	return blank
}

// countIdentity counts a record's blank identity fields (blankIdentity)
// for the run log (BlankFields). A new business cell's issue date is the
// plan's, never counted.
func (ir *InforceReader) countIdentity(blank uint8) {
	for k, i := range identityBlanks {
		if blank&(1<<k) != 0 && (i != fDate || !ir.cells) {
			ir.countBlank(i)
		}
	}
}

// blankStrategies is an FIA record's blank strategies: all its account
// value, and every premium, in a fixed bucket (decided
// 2026-11-05): the basis' first fixed strategy, else a fixed account
// crediting the blank declared rate, 0 (assumptions.FixedHome,
// BlankFixed). Never refused.
func (ir *InforceReader) blankStrategies(mp *ModelPoint) {
	home := assumptions.BlankFixedName // no basis: a blank block's, which has no strategy
	if sb := products[ir.product].strategies; sb != nil && ir.basis != nil {
		if f := sb.of(ir.basis); f != nil {
			home = f.FixedHome()
		}
	}
	mp.FIA.Strategies, mp.FIA.Values = []string{home}, []float64{mp.AccountValue.Value}
	if mp.FIA.PremiumAllocation == nil {
		mp.FIA.PremiumAllocation = []float64{1}
	}
}

// countBlank counts a record taking field i's blank meaning.
func (ir *InforceReader) countBlank(i int) {
	if ir.blanks == nil {
		ir.blanks = map[int]int{}
	}
	ir.blanks[i]++
}

// blankPayYears is a periodic premium's blank paying years: the whole
// cover (to the end of its term or maturity age, else to age 121).
func (ir *InforceReader) blankPayYears(mp *ModelPoint) {
	months := mp.CoverageMonths()
	maturity := mp.Traditional.MaturityAge
	if maturity == 0 && ir.basis != nil {
		if a, err := ir.basis.MaturityAge.For(mp.Policy()); err == nil {
			maturity = int(a)
		}
	}
	if mm := (maturity - mp.IssueAge) * 12; maturity > 0 && (months < 0 || mm < months) {
		months = mm
	}
	if months < 0 {
		months = (121 - mp.IssueAge) * 12
	}
	mp.PayYears = max(1, months/12)
}

// blankRefundYears is the term of cover for a return paid only at expiry.
// A return paid on death uses its own explicitly supplied period.
func blankRefundYears(mp *ModelPoint) {
	months := mp.CoverageMonths()
	if months < 0 && mp.Traditional.PLTToAge == 0 {
		months = (blankCoverAge - mp.IssueAge) * 12
	}
	mp.Traditional.ROPYears = months / 12
}

// BlankField is a field the records of a line left blank, and how many.
type BlankField struct {
	Label string // the field's name on the page
	Blank string // its blank meaning, in words
	N     int
}

// BlankFields lists the fields the product needs that records left blank,
// the identity fields first (identityBlanks), then in the product's needs
// order: the run log's one warning per field.
func (ir *InforceReader) BlankFields() []BlankField {
	var out []BlankField
	for _, i := range identityBlanks {
		if n := ir.blanks[i]; n > 0 {
			out = append(out, BlankField{Label: inforceFields[i].label, Blank: needBlanks[inforceFields[i].name].words, N: n})
		}
	}
	for _, i := range ir.needs {
		if n := ir.blanks[i]; n > 0 {
			out = append(out, BlankField{Label: inforceFields[i].label, Blank: NeedBlankWords(ir.product, inforceFields[i].name), N: n})
		}
	}
	// A blank premium read (checkBlankPremium) for a product that does not
	// need it, and a blank cover end (blankCoverEnd).
	for _, x := range []struct {
		i     int
		words string
	}{{fPrem, "0"}, {fCovAge, "121 (no end before the mortality table's)"}} {
		if n := ir.blanks[x.i]; n > 0 && !slices.Contains(ir.needs, x.i) {
			out = append(out, BlankField{Label: "Coverage end", Blank: x.words, N: n})
			if x.i != fCovAge {
				out[len(out)-1].Label = inforceFields[x.i].label
			}
		}
	}
	return out
}

// inForce reports whether a record is in force at the valuation date as
// far as the reader can tell: not a new business cell, and not issued after
// the valuation date (when it has one).
func (ir *InforceReader) inForce(mp *ModelPoint) bool {
	return !ir.cells && (ir.valuation.IsZero() || !mp.IssueDate.After(ir.valuation))
}

// checkPremiumsPaid refuses premiums_paid on a record the reader can tell
// is a new sale (a new business cell, or issued after the valuation date):
// it has paid nothing before the projection start (Engine.prepare checks
// the rest).
func (ir *InforceReader) checkPremiumsPaid(mp *ModelPoint) error {
	if mp.PremiumsPaid == nil || ir.inForce(mp) {
		return nil
	}
	return fieldErr(fmt.Errorf("%s: premiums_paid is given, but the record is a new sale (a new business cell, or issued after the valuation date), which has paid nothing before the projection start: leave it blank", mp.ID), "premiums_paid", "issue_date")
}

// checkBlankPremium checks a record that leaves modal_premium blank (0, for
// a product that does not need it: FDA, FIA) where the engine would read a
// premium from it: a new business cell's premium is the sale; and for a
// contract in force (issued on or before the valuation date), the minimum
// cash value (when the basis has one) and the commission paid (with
// chargebacks) are rebuilt from it unless the record gives them.
//
// A blank premium there is 0 (a cell sells nothing; the minimum cash value
// and the commission paid are rebuilt from a premium of 0): the record is
// counted for the run log's warning (BlankFields), never refused.
func (ir *InforceReader) checkBlankPremium(mp *ModelPoint) error {
	if ir.cells {
		ir.countBlank(fPrem)
		return nil
	}
	if ir.valuation.IsZero() || mp.IssueDate.After(ir.valuation) || ir.basis == nil {
		return nil
	}
	// A single premium's minimum cash value is built from premiums_paid,
	// when given (fda.go); a flexible premium's needs each premium's month.
	if t := deferredContractTerms(ir.basis); t != nil && mp.AccountValue.MinimumCashValue == nil &&
		(mp.PremiumsPaid == nil || t.PremiumType == assumptions.FlexiblePremium) && minimumPct(t, mp) > 0 {
		ir.countBlank(fPrem)
		return nil
	}
	if ir.basis.Chargebacks != nil && mp.CommissionPaid == nil {
		ir.countBlank(fPrem)
	}
	return nil
}

// minimumPct is the record's minimum cash value share of premiums on the
// contract terms t; 0 when it cannot be resolved (the projection reports
// why).
func minimumPct(t *assumptions.ContractTerms, mp *ModelPoint) float64 {
	pct, _ := t.MinimumCashValue.PremiumPct.For(mp.Policy())
	return pct
}

// SetBasis checks every record read from now on against the line's
// liability basis, for what a record names in it (an FIA's strategies), so
// that a bad record is a row error (rejected with reject_rows) rather than
// a failure when it is projected. Call it before SetProduct when the basis
// may give a field the product needs (basisGives), so that the layout need
// not map it; the records' needs follow the basis either way.
func (ir *InforceReader) SetBasis(b *assumptions.Basis) {
	ir.basis = b
	ir.givesMode = b != nil && b.Premium.GivesMode()
	ir.attrs = ir.attrs.Join(assumptions.AttributeUsesOf(b))
	ir.misses = ir.attrs.TableMisses()
	if ir.product != "" {
		ir.setNeeds()
	}
}

// SetValuationDate sets the run's valuation date, so that every record read
// from now on is checked as the engine will see it: one issued on or
// before it is in force (its account value needed where the product needs
// it, its blank premium checked by checkBlankPremium), one issued after it
// is not yet funded. Call it after SetProduct.
func (ir *InforceReader) SetValuationDate(d time.Time) { ir.valuation = d }

// SetProjectionCheck projects every record read from now on alone on the
// line's engine, as set up for the run, and drops the result: a record the
// projection refuses (cover ended at the valuation date, a survival benefit
// past the term, a negative loan balance...) is then a row error, rejected
// with reject_rows, rather than the run's failure when its batch (or the
// model point it is grouped into) is projected. It doubles the projection's
// work, so the runner sets it with reject_rows only. Call it last.
func (ir *InforceReader) SetProjectionCheck(e *Engine) {
	cf := e.NewCashFlows()
	ir.project = func(mp ModelPoint) error {
		_, err := e.ProjectInto(mp, cf)
		return err
	}
}

// InspectUnsupportedULOptionC lets statutory record enumeration inspect
// option C for coverage and counts. All other record checks still apply.
func (ir *InforceReader) InspectUnsupportedULOptionC() {
	ir.inspectUnsupportedULOptionC = true
}

// SetFilter passes over every record read from now on that keep returns
// false for, once the row has converted and before the record is checked
// (product, basis, block, unit, projection): a scoped run's records
// (VB01_5a). A record passed over is neither accepted nor rejected; Stats
// counts it in Filtered. A row that does not convert cannot be scoped, so
// it is rejected as without a filter.
func (ir *InforceReader) SetFilter(keep func(mp *ModelPoint) bool) {
	ir.filter = keep
	if keep != nil {
		ir.RequireUniqueIDs("scope filters")
	}
}

// IgnoreSecondaryGuaranteeFields blanks the secondary guarantee fields
// (SecondaryGuaranteeFields) of every record read from now on: for a line
// projected on a basis without the guarantees its in-force file was
// extracted for (a guarantees-off sensitivity). IgnoredSecondaryGuarantees
// counts the records that had some.
func (ir *InforceReader) IgnoreSecondaryGuaranteeFields() { ir.ignoreSG = true }

// IgnorePostLevelTermAge blanks the post-level term to age (plt_to_age)
// of every record read from now on, as if the file did not give it: for a
// line projected on a basis with post-level term switched off (a
// sensitivity), whose policies then end with their level term.
func (ir *InforceReader) IgnorePostLevelTermAge() { ir.ignorePLT = true }

// TableMissNotes are the run log's notes on the records a rate table in
// the basis had no row for, one per table (complete once Next has returned
// io.EOF): each such record ran at the key's blank meaning (TB D10).
// A treaty's recapture fee not used for some records, whose recapture year
// is blank, is one more note.
func (ir *InforceReader) TableMissNotes() []string {
	out := ir.misses.Notes()
	for i, n := range ir.feeUnused {
		if n > 0 {
			records := "records have"
			if n == 1 {
				records = "record has"
			}
			out = append(out, fmt.Sprintf("treaty %s: %d %s a recapture fee and no recapture: the fee is not used for them", ir.feeTreaties[i].Name, n, records))
		}
	}
	return out
}

// IgnoredSecondaryGuarantees is the number of records read so far whose
// secondary guarantee fields were blanked.
func (ir *InforceReader) IgnoredSecondaryGuarantees() int { return ir.ignoredSG }

// OldPaymentTimings is the number of records read so far giving
// payment_timing a deprecated value (arrears or advance), read as its new
// one (immediate or due): the run warns of them.
func (ir *InforceReader) OldPaymentTimings() int { return ir.oldTimings }

// FaceChanges is the number of records accepted so far that mark a change
// in the face (face_change_policy_year, face_before_change): the run says
// how many a line values from issue (no nonforfeiture basis, or one
// without benefit_change: allowance).
func (ir *InforceReader) FaceChanges() int { return ir.faceChanges }

// SetTreaties checks every record read from now on against the line's
// reinsurance treaties' rules on in-force attributes (as SetBasis does the
// basis').
func (ir *InforceReader) SetTreaties(ts *reinsurance.Treaties) {
	if ts != nil {
		ir.attrs = ir.attrs.Join(assumptions.AttributeUsesOf(ts))
		for _, t := range ts.Treaties {
			if t.FeeUnusedForSome() {
				ir.feeTreaties = append(ir.feeTreaties, t)
			}
		}
		ir.feeUnused = make([]int, len(ir.feeTreaties))
	}
}

// SetBlock sets the block the line is in (VB01_2c, decision D7: a block is
// per line). A record whose block column names another block stops the
// load, whether or not rows are rejected; a record with no block is not
// checked.
func (ir *InforceReader) SetBlock(line, block string) {
	ir.line, ir.block = line, block
}

// SetKeep applies a line's keep_records to every row read from now on,
// before the row is built or checked: a row a rule leaves out is not
// accepted, rejected or checked (Stats' LeftOut; KeepTally by rule). Each
// rule's field must be a catalog field the layout maps or an attribute it
// declares. No rules keeps every row.
func (ir *InforceReader) SetKeep(line string, rules []KeepRule) error {
	if len(rules) == 0 {
		ir.keep, ir.r.Keep = nil, nil
		return nil
	}
	k, err := newKeeper(line, rules, ir.layout)
	if err != nil {
		return err
	}
	ir.keep, ir.r.Keep = k, k.keep
	return nil
}

// KeepTally is what the line's keep_records did with the rows read so far
// (complete once Next has returned io.EOF); nil without rules.
func (ir *InforceReader) KeepTally() *KeepTally {
	if ir.keep == nil {
		return nil
	}
	return ir.keep.tally
}

// Next returns the next model point, or io.EOF after the last one. With
// Reject set, a bad row goes to Reject and Next reads on.
func (ir *InforceReader) Next() (ModelPoint, error) {
	if ir.configErr != nil {
		return ModelPoint{}, ir.configErr
	}
	ir.r.Reject, ir.r.Observe = ir.Reject, ir.Observe
	if err := ir.r.Next(); err == nil && ir.blockErr != nil {
		return ModelPoint{}, ir.blockErr
	} else if err != nil {
		return ModelPoint{}, err
	}
	return ir.mp, nil
}

// MaxRowErrors is how many bad rows an in-force error lists; the rest
// are counted.
const MaxRowErrors = layout.MaxRowErrors

// basisMode sets a record's premium mode from the basis' premium.mode, in
// place of its in-force premium_mode (not read), once per policy: the
// mode then goes through the checks a record's own does. own is true for a
// policy it gives none (no rule, a blank one, a table with no row), which
// keeps the record's own mode.
func (ir *InforceReader) basisMode(mp *ModelPoint) (own bool, err error) {
	m, err := ir.basis.Premium.Mode.For(mp.Policy())
	if err == nil && m == "" {
		return true, nil
	}
	if err == nil {
		mp.PremiumMode, err = ParsePremiumMode(m)
	}
	if err != nil {
		return false, fieldErr(fmt.Errorf("%s: premium.mode: %w", mp.ID, err), "premium_mode")
	}
	return false, nil
}

// blankModeText is a blank premium mode's: annual, or the product's own
// default (a payout annuity's single).
func (ir *InforceReader) blankModeText() string {
	if v, ok := FieldDefault(ir.product, fieldPremiumMode); ok {
		return v
	}
	return string(Annual)
}

// blankMode is what a record's blank premium mode means beyond its default:
// a deferred annuity's single premium is one payment at issue, whatever its
// pay years, and an endowment with one year of cover pays its annual premium
// once.
func (ir *InforceReader) blankMode(mp *ModelPoint, yearsBlank bool) {
	mp.defaultSingle = mp.PremiumMode == Single && productTakesAccountValue(ir.product)
	if mp.defaultSingle && mp.PayYears > 1 {
		// The blank mode means one payment at issue, regardless of a
		// longer duration entered for periodic payments.
		mp.PayYears = 1
	}
	if productTakesEndowment(ir.product) && mp.PayYears == 1 {
		cover := mp.CoverageMonths()
		if cover == 12 || yearsBlank || cover < 0 && mp.IssueAge == blankCoverAge-1 {
			mp.PremiumMode = Single
		}
	}
}

// accept builds a row's model point and checks it: its error rejects the
// row.
func (ir *InforceReader) accept(row *layout.Row) error {
	col := &ir.col // reused: a record per row would be allocated
	clear(col[copy(col[:], row.Fields):])
	if ir.pair {
		if err := pairStrategies(col); err != nil {
			return err
		}
	}
	if ir.pairRider {
		if err := pairRiders(col, ir.riderPerItem); err != nil {
			return err
		}
	}
	for _, i := range ir.lists {
		if strings.Trim(col[i], "| ") == "" {
			col[i] = ""
		}
	}
	if ir.derived != nil {
		if err := ir.derive(col, row); err != nil {
			return err
		}
	}
	identity := blankIdentity(col)
	blank, premiumBlank := ir.blankNeeds(col), col[fPrem] == ""
	modeBlank := col[fMode] == ""
	yearsBlank := ir.blankPremiumText(col, blank)
	for _, d := range ir.defaults {
		if col[d.num] == "" {
			col[d.num] = d.value
		}
	}
	givesMode, ownMode := ir.givesMode, col[fMode]
	if givesMode {
		if ownMode == "" {
			ownMode = ir.blankModeText()
		}
		col[fMode] = string(Annual) // premium.mode sets it (basisMode)
	}
	mp := &ir.cur // reused, as col
	var err error
	paidOn := strings.TrimSpace(col[fROPPaidOn])
	expiryRefund := productROPPaidOn(ir.product) == ROPAtExpiry && (paidOn == "" || strings.EqualFold(paidOn, string(ROPAtExpiry)))
	*mp, err = parseModelPoint(col, expiryRefund)
	if err == nil {
		mp.Attrs, mp.NumberAttrs = row.Attributes(), ir.layout.NumberAttributes()
		if yearsBlank {
			ir.blankPayYears(mp)
		}
		if modeBlank && !givesMode {
			ir.blankMode(mp, yearsBlank)
		}
		if expiryRefund && mp.Traditional.ROP && col[fROPYears] == "" {
			blankRefundYears(mp)
		}
		err = mp.Validate()
	}
	if err == nil {
		if ir.filter != nil && !ir.filter(mp) {
			return layout.Filtered // out of the run's scope: not checked, accepted or rejected
		}
		ir.countIdentity(identity)
		if ir.block != "" && mp.Block != "" && mp.Block != ir.block && ir.blockErr == nil {
			ir.blockErr = fmt.Errorf("record %s says block %s but line %s is in block %s: a line is in one block; split the file into two lines", mp.ID, mp.Block, ir.line, ir.block)
		}
		if givesMode {
			var own bool
			if own, err = ir.basisMode(mp); own {
				if mp.PremiumMode, err = ParsePremiumMode(ownMode); err != nil {
					err = fieldErr(fmt.Errorf("%s: %w", mp.ID, err), "premium_mode")
				} else {
					if modeBlank {
						ir.blankMode(mp, yearsBlank)
					}
					err = mp.Validate()
				}
			}
		}
	}
	if _, old := OldPaymentTiming(col[fPayTiming]); err == nil && old {
		ir.oldTimings++
	}
	if err == nil && ir.cells && len(mp.FIA.Strategies) > 0 && len(mp.FIA.Values) == 0 {
		// A cell is a policy at issue: the strategies it names hold
		// nothing yet, and its premiums go by its allocation.
		mp.FIA.Values = make([]float64, len(mp.FIA.Strategies))
	}
	if err == nil && ir.ignorePLT && mp.Traditional.PLTToAge > 0 {
		// As if the file did not give it: cover ends with the level term,
		// and a policy past its level term at the valuation date is no
		// longer in force.
		mp.Traditional.PLTToAge = 0
		if level := mp.CoverageMonths(); level >= 0 && !ir.valuation.IsZero() && ValuationDuration(mp.IssueDate, ir.valuation) >= level {
			return layout.Filtered
		}
	}
	if err == nil && ir.ignoreSG && mp.UniversalLife.HasSecondaryGuaranteeFields() {
		mp.UniversalLife.clearSecondaryGuaranteeFields()
		ir.ignoredSG++
	}
	if err == nil && ir.product != "" {
		if err = mp.CheckProduct(ir.product); err == nil {
			ir.blankCoverEnd(mp)
			if err = ir.checkNeeds(mp, blank); err == nil {
				err = mp.validateProduct(ir.product)
				if err != nil && ir.inspectUnsupportedULOptionC {
					var refused unsupportedULOptionC
					if errors.As(err, &refused) {
						err = nil
					}
				}
			}
			if err == nil {
				err = ir.checkPremiumsPaid(mp)
			}
		}
	}
	if err == nil && ir.basis != nil {
		err = mp.checkBasis(ir.product, ir.basis)
	}
	if err == nil && ir.basis != nil && mp.Annuity.RatedYears > 0 {
		m, merr := ir.basis.MortalityFor(mp.Policy())
		if merr == nil {
			err = mp.checkRatedMortality(&m)
		}
	}
	if err == nil && ir.basis != nil { // the basis' UL block, a UL or IUL line's
		err = mp.checkULBasis(ir.basis)
	}
	if err == nil && ir.basis != nil {
		// Only the tables are resolved, not the whole basis; a table that
		// does not resolve is left to the projection, as it reports it.
		var buf [4]*assumptions.SelectUltimateTable
		err = checkTablesHaveAge(mp.ID, mp.IssueAge, ir.basis.IssueAgeTablesFor(mp.Policy(), buf[:0]))
		if err == nil {
			err = mp.checkPremiumRates(ir.basis)
		}
		if err == nil {
			err = mp.checkJumpAge(ir.basis)
		}
		if err == nil {
			err = mp.checkSecondaryLife(ir.basis)
		}
	}
	if err == nil && ir.basis != nil && ir.product == ProductIUL {
		err = mp.checkIULBasis(ir.basis)
	}
	if err == nil && premiumBlank && ir.product != "" && !NeedsField(ir.product, fieldModalPremium) && !basisGives(ir.basis, fieldModalPremium) {
		err = ir.checkBlankPremium(mp)
	}
	if err == nil && ir.misses != nil {
		ir.misses.Add(mp.Policy(), mp.ID) // run at the blank meaning, counted for the run log (TB D10)
	}
	if err == nil && len(ir.attrs.Uses) > 0 {
		if names, aerr := ir.attrs.CheckNamed(mp.Policy()); aerr != nil {
			err = fieldErr(fmt.Errorf("%s: %w", mp.ID, aerr), names...)
		}
	}
	if err != nil {
		return err
	}
	if mp.Traditional.FaceChangeYear > 0 {
		ir.faceChanges++
	}
	for i, t := range ir.feeTreaties {
		if t.TakesTreatyField(mp.Treaty) && t.FeeUnusedFor(mp.Policy()) {
			ir.feeUnused[i]++
		}
	}
	if !ir.allowDuplicateIDs {
		if err := ir.r.Unique(); err != nil {
			return err
		}
	}
	if ir.unit != nil {
		if err := ir.unit(mp); err != nil {
			return err
		}
	}
	if ir.project != nil {
		if err := ir.project(*mp); err != nil {
			return err
		}
	}
	if ProductSupportsRepeatedIDs(ir.product) {
		mp.SourceRow = ir.r.DataRow()
	}
	if ir.fund != nil {
		d := ir.fund.Of(mp.ID)
		if err := d.checkDates(mp, ir.valuation); err != nil {
			return err
		}
		mp.AccountValue.FundByDepositYear = d
		switch {
		case d == nil:
			ir.fundBlank++
		case d.Scaled:
			ir.fundScaled++
		}
	}
	ir.mp = *mp
	return nil
}

// SetFundByDepositYear gives each record its policy's shares of the fund by
// deposit year from f (nil: none, every record's whole fund from its issue
// year).
func (ir *InforceReader) SetFundByDepositYear(f *FundByDepositYear) { ir.fund = f }

// FundByDepositYearCounts are, with a fund by deposit year set, the records
// accepted with no shares in it (their whole fund from the issue year) and
// with shares that did not sum to 1 (scaled to 1), for the run log.
func (ir *InforceReader) FundByDepositYearCounts() (blank, scaled int) {
	return ir.fundBlank, ir.fundScaled
}

// ReadInforce reads a whole file of a product's records into memory (for
// small files and tests).
func ReadInforce(r io.Reader, l *InforceLayout, product string) ([]ModelPoint, error) {
	ir, err := NewInforceReader(r, l)
	if err != nil {
		return nil, err
	}
	if err := ir.SetProduct(product); err != nil {
		return nil, err
	}
	var mps []ModelPoint
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			return mps, nil
		}
		if err != nil {
			return nil, err
		}
		mps = append(mps, mp)
	}
}

// The ranges a record's issue ages and dates must be in: the oldest age of
// a shipped table is 120, and a date outside 1900–2200 is a typo (a year
// of 20226), which would otherwise size the projection's month arithmetic.
const maxIssueAge = 120

var minInforceDate, maxInforceDate = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2200, 12, 31, 0, 0, 0, 0, time.UTC)

// checkIssueAge is an issue age's range check.
func checkIssueAge(age int) error {
	if age < 0 || age > maxIssueAge {
		return fmt.Errorf("%d is outside 0 to %d (the oldest table age)", age, maxIssueAge)
	}
	return nil
}

// checkIssueAgeTables checks that each table pb reads at the issue age
// (PolicyBasis.IssueAgeTables) has a row for age: an issue age off a
// table's end would otherwise read its last row. Attained ages past a table
// keep its last rate (Qx).
func checkIssueAgeTables(id string, age int, pb *assumptions.PolicyBasis) error {
	var buf [4]*assumptions.SelectUltimateTable
	return checkTablesHaveAge(id, age, pb.IssueAgeTables(buf[:0]))
}

// checkTablesHaveAge is checkIssueAgeTables on tables already resolved.
func checkTablesHaveAge(id string, age int, tables []*assumptions.SelectUltimateTable) error {
	for _, t := range tables {
		if _, err := t.QxStrict(age, 1); err != nil {
			return fieldErr(fmt.Errorf("%s: %s: %w", id, t.Name, err), "issue_age")
		}
	}
	return nil
}

// checkPremiumRates checks a record against a rate_per_1000 premium's
// table, as checkTablesHaveAge checks the mortality tables: the table the
// record's rules pick must have rates for its sex, smoker and class and a
// row for its issue age.
func (mp *ModelPoint) checkPremiumRates(b *assumptions.Basis) error {
	p := b.Premium
	if p == nil || p.Type != assumptions.RatePer1000 {
		return nil
	}
	t, err := p.RateTable.For(mp.Policy())
	if err != nil {
		return nil // a rule matching no policy is left to the projection, as it reports it
	}
	if _, err := t.Rates("premium.rate_table", mp.Policy()); err != nil {
		if g := tableGap(err, mp.ID); g != nil { // names the input, then the policy
			return fieldErr(g, "issue_age")
		}
		return fieldErr(fmt.Errorf("%s: premium.%w", mp.ID, err), "issue_age")
	}
	return nil
}

// checkInforceDate is an in-force date's range check.
func checkInforceDate(d time.Time) error {
	if d.Before(minInforceDate) || d.After(maxInforceDate) {
		return fmt.Errorf("%s is outside %s to %s", d.Format(yamlx.DateLayout), minInforceDate.Format(yamlx.DateLayout), maxInforceDate.Format(yamlx.DateLayout))
	}
	return nil
}

// fieldReader reads a record's standard text values into numbers, flags
// and lists, collecting each field's error.
type fieldReader struct {
	col  *record
	errs fieldErrs
}

// fail is field i's error; also are the other fields it is about.
func (r *fieldReader) fail(i int, err error, also ...int) {
	name := inforceFields[i].name
	r.errs.Add(fmt.Sprintf("%s: %v", name, err), name)
	for _, j := range also {
		r.errs.Name(inforceFields[j].name)
	}
}

// num is field i as a number; blank is 0 when blankOK.
func (r *fieldReader) num(i int, blankOK bool) float64 {
	if r.col[i] == "" && blankOK {
		return 0
	}
	v, err := yamlx.ParseFinite(r.col[i])
	if err != nil {
		r.fail(i, fmt.Errorf("%q is not a %s", r.col[i], yamlx.Number(err)))
	}
	return v
}

// optNum is field i as a number, nil when blank.
func (r *fieldReader) optNum(i int) *float64 {
	if r.col[i] == "" {
		return nil
	}
	v := r.num(i, false)
	return &v
}

// integer is field i as a whole number; blank is 0 when blankOK.
func (r *fieldReader) integer(i int, blankOK bool) int {
	v, _ := r.wholeNumber(i, blankOK)
	return v
}

// wholeNumber is integer, and whether field i is one (blank counts when
// blankOK).
func (r *fieldReader) wholeNumber(i int, blankOK bool) (int, bool) {
	if r.col[i] == "" && blankOK {
		return 0, true
	}
	v, err := strconv.Atoi(r.col[i])
	if err != nil {
		r.fail(i, fmt.Errorf("%q is not a whole number", r.col[i]))
		return v, false
	}
	return v, true
}

// optInt is field i as a whole number, nil when blank.
func (r *fieldReader) optInt(i int) *int {
	if r.col[i] == "" {
		return nil
	}
	v := r.integer(i, false)
	return &v
}

// numList is field i as a list of numbers separated by |, nil when the
// field is blank or in error; with allowBlank an entry may be blank (nil).
func (r *fieldReader) numList(i int, allowBlank bool) []*float64 {
	if strings.TrimSpace(r.col[i]) == "" {
		return nil
	}
	parts := strings.Split(r.col[i], "|")
	vals, out := make([]float64, len(parts)), make([]*float64, len(parts))
	name := inforceFields[i].name
	for k, p := range parts {
		if p = strings.TrimSpace(p); p == "" && allowBlank {
			continue
		}
		v, err := yamlx.ParseFinite(p)
		switch {
		case errors.Is(err, yamlx.ErrNotFinite):
			r.errs.Add(fmt.Sprintf("%s entry %d is not a finite number", name, k+1), name)
			return nil
		case err != nil:
			r.errs.Add(fmt.Sprintf("%s must be a list of numbers separated by |", name), name)
			return nil
		}
		vals[k] = v
		out[k] = &vals[k]
	}
	return out
}

// readGLWBPool is a withdrawing pool carried on the record
// (glwb_withdrawing_*, GLWBPoolTerms), nil when none of its fields is
// given; its policies, values, base and amount are given together.
func readGLWBPool(r *fieldReader) *GLWBPoolTerms {
	given := false
	for _, i := range []int{fGLWBWPolicies, fGLWBWValues, fGLWBWBase, fGLWBWAmount, fGLWBWRollUpBase, fGLWBWMinimum} {
		given = given || strings.TrimSpace(r.col[i]) != ""
	}
	if !given {
		return nil
	}
	for _, i := range []int{fGLWBWPolicies, fGLWBWValues, fGLWBWBase, fGLWBWAmount} {
		if strings.TrimSpace(r.col[i]) == "" {
			r.fail(i, errors.New("is blank: glwb_withdrawing_policies, glwb_withdrawing_values, glwb_withdrawing_base and glwb_withdrawing_amount are given together"))
			return nil
		}
	}
	w := &GLWBPoolTerms{Values: listValues(r.numList(fGLWBWValues, false)), RollUpBase: r.optNum(fGLWBWRollUpBase), MinimumCashValue: r.optNum(fGLWBWMinimum)}
	w.Policies, w.Base, w.Amount = r.num(fGLWBWPolicies, false), r.num(fGLWBWBase, false), r.num(fGLWBWAmount, false)
	return w
}

// listValues are a list's numbers (numList without blank entries).
func listValues(list []*float64) []float64 {
	if list == nil {
		return nil
	}
	out := make([]float64, len(list))
	for k, v := range list {
		out[k] = *v
	}
	return out
}

// yesNo is field i as a flag. Not yamlx.Choice: a flag takes several
// spellings each way (Y/yes/true/1). A blank switch is off.
func (r *fieldReader) yesNo(i int) bool {
	if r.col[i] == "" {
		return false
	}
	v, err := yamlx.ParseYesNo(r.col[i])
	if err != nil {
		r.fail(i, err)
	}
	return v
}

// PlanCodeTotalWarning is the run log's warning for a line with a plan
// coded TotalLabel (res holds the line's groups by plan code), or "" for a
// line without one. ledger says the line has a ledger, whose row
// TotalLabel is the total.
func PlanCodeTotalWarning(line string, res RunResult, ledger bool) string {
	if res.Groups[TotalLabel] == nil {
		return ""
	}
	w := fmt.Sprintf("warning     Line %q: plan code %q is also the label of the projection's total. Both appear as %q in the output files; the total is always the last row. "+
		"To tell them apart, rename the plan with a values table in the in-force layout.", line, TotalLabel, TotalLabel)
	if ledger {
		w += fmt.Sprintf(" The ledger's row %q is the total, not the plan.", TotalLabel)
	}
	return w
}

// parseModelPoint applies the field rules to standard text values. The
// reader sets defaults that need the parsed fields before validation.
func parseModelPoint(col *record, expiryRefund bool) (ModelPoint, error) {
	r := &fieldReader{col: col}
	fail, num, integer, yesNo := r.fail, r.num, r.integer, r.yesNo

	mp := ModelPoint{ID: col[fID], PlanCode: col[fPlan], Cohort: col[fCohort], Treaty: col[fTreaty], Block: col[fBlock]}
	if mp.ID == "" {
		r.errs.Add("id is required", "id")
	}
	if strings.ContainsFunc(mp.PlanCode, unicode.IsControl) {
		// No plan code can then be the total's key (TotalGroup).
		fail(fPlan, fmt.Errorf("%q has a control character", mp.PlanCode))
	}
	var err error
	// Not yamlx.Choice: ParseSex takes M/F as well as male/female.
	if mp.Sex, err = assumptions.ParseSex(col[fSex]); err != nil {
		fail(fSex, err)
	}
	if col[fClass] != "" {
		if mp.UWClass, err = assumptions.ParseUWClass(col[fClass]); err != nil {
			fail(fClass, err)
		}
	}
	if col[fSmoker] != "" {
		if mp.Smoker, err = assumptions.ParseSmokerStatus(col[fSmoker]); err != nil {
			fail(fSmoker, err)
		}
	}
	mp.IssueAge = integer(fAge, false)
	if err := checkIssueAge(mp.IssueAge); err != nil {
		fail(fAge, err)
	}
	if mp.IssueDate, err = yamlx.ParseDate(col[fDate]); err != nil {
		fail(fDate, err)
	} else if err := checkInforceDate(mp.IssueDate); err != nil {
		fail(fDate, err)
	}
	mp.Face = num(fFace, true)
	mp.FaceGrowth = num(fGrowth, true)
	mp.PolicyCount = num(fCount, false)
	if mp.PremiumMode, err = ParsePremiumMode(col[fMode]); err != nil {
		fail(fMode, err)
	}
	mp.PayYears = integer(fPay, false)
	mp.ModalPremium = num(fPrem, true)
	mp.Traditional.ROP = yesNo(fROP)
	blankRefund := !mp.Traditional.ROP || expiryRefund
	mp.Traditional.ROPYears = integer(fROPYears, blankRefund)
	mp.Traditional.ROPInterest = num(fROPInt, blankRefund)
	if col[fROPPaidOn] != "" {
		v, err := yamlx.Choice("rop_paid_on", col[fROPPaidOn], string(ROPOnDeath), string(ROPAtExpiry))
		if err != nil {
			fail(fROPPaidOn, err)
		}
		mp.Traditional.ROPPaidOn = ROPPaidOn(v)
	}
	if col[fROPPct] != "" {
		// Positive here: 0 in the model point is the blank's 1.
		if v, err := yamlx.ParseFinite(col[fROPPct]); err != nil {
			num(fROPPct, false) // its error
		} else if v <= 0 {
			fail(fROPPct, fmt.Errorf("%q must be positive (blank = 1)", col[fROPPct]))
		} else {
			mp.Traditional.ROPPct = v
		}
	}
	mp.Traditional.Graded = yesNo(fGraded)
	mp.Traditional.GradedPcts = listValues(r.numList(fPcts, false))
	mp.Traditional.CoverageYears = integer(fCovYears, true)
	mp.Traditional.CoverageToAge = integer(fCovAge, true)
	mp.Traditional.PLTToAge = integer(fPLTAge, true)
	if col[fAnnForm] != "" {
		if mp.Annuity.Form, err = ParseAnnuityForm(col[fAnnForm]); err != nil {
			fail(fAnnForm, err)
		}
	}
	mp.Annuity.Payment = num(fAnnPay, true)
	if col[fAnnFreq] != "" {
		if mp.Annuity.Frequency, err = ParseAnnuityFrequency(col[fAnnFreq]); err != nil {
			fail(fAnnFreq, err)
		}
	}
	mp.Annuity.CertainYears = integer(fCertYears, true)
	mp.Annuity.TemporaryYears = integer(fTempYears, true)
	readAnnuityOptions(r, &mp)
	mp.AccountValue.Value = num(fAV, true)
	mp.AccountValue.MinimumCashValue = r.optNum(fMinCV)
	mp.AccountValue.CreditedRate = r.optNum(fCredRate)
	mp.AccountValue.GLWB.BenefitBase = r.optNum(fGLWBBase)
	mp.AccountValue.GLWB.WithdrawalsStarted = yesNo(fGLWBStarted)
	mp.AccountValue.GLWB.StartAge = r.optInt(fGLWBStartAge)
	mp.AccountValue.GLWB.GuaranteedAmount = r.optNum(fGLWBAmount)
	mp.AccountValue.GLWB.RollUpBase = r.optNum(fGLWBRollUpBase)
	if u := r.optNum(fGLWBUtilized); u != nil {
		mp.AccountValue.GLWB.Utilized = *u
	}
	if y := r.optInt(fGLWBRollUpYears); y != nil {
		mp.AccountValue.GLWB.RollUpYears = *y
	}
	mp.AccountValue.GLWB.Rider = strings.TrimSpace(col[fGLWBRider])
	mp.AccountValue.GLWB.Withdrawing = readGLWBPool(r)
	if col[fDBOption] != "" {
		if mp.UniversalLife.DBOption, err = ParseDBOption(col[fDBOption]); err != nil {
			fail(fDBOption, err)
		}
	}
	mp.UniversalLife.TargetPremium = num(fTargetPrem, true)
	mp.UniversalLife.SurrenderChargeFace = r.optNum(fSCFace)
	mp.UniversalLife.InitialFace = r.optNum(fInitialFace)
	if col[fStrategies] != "" {
		for _, name := range strings.Split(col[fStrategies], "|") {
			mp.FIA.Strategies = append(mp.FIA.Strategies, strings.TrimSpace(name))
		}
	}
	mp.FIA.Values = listValues(r.numList(fStratValues, false))
	mp.FIA.CurrentRates = r.numList(fStratRates, true)
	mp.FIA.ReturnsToDate = r.numList(fStratToDate, true)
	mp.FIA.AverageSum = r.numList(fAvgSum, true)
	mp.FIA.AverageMonths = r.numList(fAvgMonths, true)
	mp.FIA.AverageStart = r.numList(fAvgStart, true)
	mp.FIA.TermMonthsElapsed = r.optInt(fTermElapsed)
	if col[fDivOption] != "" {
		if mp.Participating.DividendOption, err = ParseDividendOption(col[fDivOption]); err != nil {
			fail(fDivOption, err)
		}
	}
	mp.Participating.PUAFace = num(fPUAFace, true)
	mp.Participating.DividendAccumulations = num(fDivAcc, true)
	mp.Participating.PremiumCredit = num(fPremCredit, true)
	readSecondaryGuarantee(r, &mp.UniversalLife)
	mp.FIA.PremiumAllocation = listValues(r.numList(fStratAlloc, false))
	mp.ISWL.GuaranteedFund = r.optNum(fGuaranteedFund)
	mp.ISWL.IncreasedFace = num(fIncreasedFace, true)
	readRiders(r, &mp.Riders)
	mp.PremiumByPolicyYear = listValues(r.numList(fPremSchedule, false))
	mp.Loans.Balance = num(fLoanBalance, true)
	mp.Loans.Rate = r.optNum(fLoanRate)
	mp.Loans.Collateral = r.optNum(fLoanCollateral)
	mp.CommissionPaid = r.optNum(fCommissionPaid)
	mp.PremiumsPaid = r.optNum(fPremiumsPaid)
	mp.Traditional.FaceChangeYear = r.integer(fFaceChangeYear, true)
	if v := r.optNum(fFaceBeforeChange); v != nil {
		mp.Traditional.FaceBeforeChange = *v
	}
	mp.PremiumFace = r.optNum(fPremiumFace)
	mp.Participating.PremiumCreditHeld = num(fPremCreditHeld, true)
	if col[fETIAmount] != "" || col[fETIExpiry] != "" || col[fETIEndowment] != "" {
		mp.Traditional.ETI = &ETIStatus{Amount: num(fETIAmount, true), Endowment: num(fETIEndowment, true)}
		if e := r.optInt(fETIExpiry); e != nil {
			mp.Traditional.ETI.ExpiryMonth = *e
		}
	}
	if !r.errs.Empty() {
		return ModelPoint{}, r.errs.Joined(mp.ID + ": ")
	}
	if err := mp.FIA.fillAccountValue(&mp); err != nil {
		return ModelPoint{}, err
	}
	return mp, nil
}

// readAnnuityOptions reads a payout annuity's second life and options (see
// annuity.go). Blank fields take their defaults: survivor_pct 1 on a joint
// annuity. rop_interest goes with an annuity record's terms (the deferral
// death benefit's interest) rather than traditional ROP's.
func readAnnuityOptions(r *fieldReader, mp *ModelPoint) {
	col, fail := r.col, r.fail
	a := &mp.Annuity
	var err error
	switch strings.ToLower(strings.TrimSpace(col[fBenefitType])) {
	case "", "annuity":
	case "lump_sum":
		a.BenefitType = BenefitLumpSum
	default:
		fail(fBenefitType, yamlx.ChoiceError("benefit_type", col[fBenefitType], annuityBenefitTypes...))
	}
	if v := r.optInt(fDeferralMonths); v != nil {
		a.DeferralMonths, a.DeferralGiven = *v, true
	}
	a.RatedYears = r.integer(fRatedYears, true)
	if a.BenefitType == BenefitLumpSum && a.Frequency == "" {
		a.Frequency = Monthly // irrelevant to a single payment; gives the usual default first month
	}
	if col[fJointAge] != "" {
		a.Joint = true
		var ok bool
		if a.JointIssueAge, ok = r.wholeNumber(fJointAge, false); ok {
			if err := checkIssueAge(a.JointIssueAge); err != nil {
				fail(fJointAge, err)
			}
		}
		if col[fJointSex] == "" {
			fail(fJointSex, errors.New("a joint annuity (joint_issue_age given) needs joint_sex"), fJointAge)
		}
	}
	if col[fJointSex] != "" {
		if !a.Joint {
			fail(fJointSex, errors.New("needs joint_issue_age"), fJointAge)
		} else if a.JointSex, err = assumptions.ParseSex(col[fJointSex]); err != nil {
			fail(fJointSex, err)
		}
	}
	number := func(i int) float64 { return r.num(i, false) }
	switch {
	case col[fSurvivorPct] != "":
		a.SurvivorPct = number(fSurvivorPct)
	case a.Joint:
		a.SurvivorPct = 1
	}
	if a.ReduceOn, err = parseChoice[ReduceOn]("reduce_on", col[fReduceOn], reduceOns...); err != nil {
		fail(fReduceOn, err)
	}
	if col[fReduceOn] != "" && !a.Joint {
		fail(fReduceOn, errors.New("needs a second life (joint_issue_age)"), fJointAge)
	}
	if v := col[fAnnStatus]; v != "" {
		if a.Status, err = parseAnnuitantStatus(v); err != nil {
			fail(fAnnStatus, err)
		}
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "alive":
			if a.Joint {
				fail(fAnnStatus, errors.New("alive is for a single life; a joint annuity is both_alive, primary_only, secondary_only or deceased"), fJointAge)
			}
		case "both_alive":
			if !a.Joint {
				fail(fAnnStatus, errors.New("both_alive needs a second life (joint_issue_age); a single life is alive or deceased"), fJointAge)
			}
		}
	}
	if a.Timing, err = parsePaymentTiming(col[fPayTiming]); err != nil {
		fail(fPayTiming, err)
	}
	if col[fFirstPay] != "" {
		if a.FirstPaymentDate, err = yamlx.ParseDate(col[fFirstPay]); err != nil {
			fail(fFirstPay, err)
		} else if err := checkInforceDate(a.FirstPaymentDate); err != nil {
			fail(fFirstPay, err)
		}
		a.FirstPaymentDate = monthStart(a.FirstPaymentDate) // payments are counted in whole policy months
	}
	if col[fCOLARate] != "" {
		a.COLARate = number(fCOLARate)
	}
	if a.COLAType, err = parseChoice[COLAType]("cola_type", col[fCOLAType], colaTypes...); err != nil {
		fail(fCOLAType, err)
	}
	if a.Refund, err = parseChoice[RefundType]("refund_type", col[fRefund], refundTypes...); err != nil {
		fail(fRefund, err)
	}
	if a.DeferralDeathBenefit, err = parseChoice[DeferralDeathBenefit]("deferral_death_benefit", col[fDeferralDB], deferralDeathBenefits...); err != nil {
		fail(fDeferralDB, err)
	}
	if col[fPaidToDate] != "" {
		a.PaymentsToDate, a.PaymentsToDateGiven = number(fPaidToDate), true
	}
	if a.Impairment, err = parseChoice[ImpairmentBasis]("impairment_basis", col[fImpairment], impairmentBases...); err != nil {
		fail(fImpairment, err)
	}
	if col[fUnderwrittenLE] != "" {
		a.UnderwrittenLE = number(fUnderwrittenLE)
	}
	if col[fMedicalLEReduction] != "" {
		a.MedicalLEReduction, a.MedicalLEReductionGiven = number(fMedicalLEReduction), true
	}
	if col[fLumpSums] != "" {
		if a.LumpSums, err = ParseLumpSums(col[fLumpSums]); err != nil {
			fail(fLumpSums, err)
		}
	}
	if a.PaymentBasis, err = parseChoice[PaymentBasis]("payment_basis", col[fPaymentBasis], paymentBases...); err != nil {
		fail(fPaymentBasis, err)
	}
	if a.Form != "" {
		a.ROPInterest, mp.Traditional.ROPInterest = mp.Traditional.ROPInterest, 0
	}
}

// readSecondaryGuarantee reads a universal life policy's secondary guarantee
// fields (ulsg.go).
func readSecondaryGuarantee(r *fieldReader, ul *UniversalLifeTerms) {
	col, fail := r.col, r.fail
	var err error
	if ul.SGStatus, err = parseChoice[SGStatus]("sg_status", col[fSGStatus], sgStatuses...); err != nil {
		fail(fSGStatus, err)
	}
	if ul.PremiumPattern, err = parseChoice[ULPremiumPattern]("premium_pattern", col[fPremPattern], premiumPatterns...); err != nil {
		fail(fPremPattern, err)
	}
	ul.ShadowAccountValues = r.numList(fShadowValues, true)
	ul.SGPremiumsPaid = r.numList(fSGPaid, true)
	ul.SGMinimumDue = r.numList(fSGDue, true)
	ul.SGSpecifiedPremium = r.optNum(fSGSpecified)
	ul.SGDeficit = r.optNum(fSGDeficit)
	if v := strings.TrimSpace(col[fSGLost]); v != "" {
		for _, name := range strings.Split(v, "|") {
			ul.SGLostGuarantees = append(ul.SGLostGuarantees, strings.TrimSpace(name))
		}
	}
	ul.Grace.MonthsInDefault = r.optInt(fGraceMonths)
	if v := r.optNum(fGraceFees); v != nil {
		ul.Grace.ArrearsFees = *v
	}
	if v := r.optNum(fGraceCOI); v != nil {
		ul.Grace.ArrearsCOI = *v
	}
	if v := strings.TrimSpace(col[fSGFailed]); v != "" {
		for _, name := range strings.Split(v, "|") {
			ul.SGFailedLastTest = append(ul.SGFailedLastTest, strings.TrimSpace(name))
		}
	}
}

// readRiders reads the riders a record attaches (riders.go) and the
// secondary life (both of its fields, or neither). The riders are names,
// separated by |, with their amounts in rider_amounts, entry by entry
// (heldRiders); or, the legacy form, NAME or NAME=amount in riders alone.
// A record giving both forms is refused.
func readRiders(fr *fieldReader, r *RiderTerms) {
	col, fail := fr.col, fr.fail
	if v := strings.TrimSpace(col[fRiders]); v != "" {
		items, err := heldRiders(v, col[fRiderAmounts])
		if err != nil {
			fail(fRiders, err, fRiderAmounts)
			return
		}
		for _, item := range items {
			a := RiderAttachment{Name: item.name}
			amount, hasAmount := item.amount, item.amount != ""
			if !item.paired {
				var name string
				name, amount, hasAmount = strings.Cut(item.name, "=")
				a.Name = strings.TrimSpace(name)
			}
			if a.Name == "" {
				fail(fRiders, fmt.Errorf("%q has a blank rider name", v))
				return
			}
			if slices.ContainsFunc(r.Attached, func(o RiderAttachment) bool { return o.Name == a.Name }) {
				fail(fRiders, fmt.Errorf("rider %s is attached twice", a.Name))
				return
			}
			if hasAmount {
				x, err := yamlx.ParseFinite(strings.TrimSpace(amount))
				if err != nil {
					fail(fRiders, fmt.Errorf("%s: amount %q is not a %s", a.Name, amount, yamlx.Number(err)))
					return
				}
				if err := yamlx.NonNegative(a.Name+": amount", x); err != nil {
					fail(fRiders, err)
					return
				}
				a.Amount = &x
			}
			r.Attached = append(r.Attached, a)
		}
	} else if col[fRiderAmounts] != "" && slices.ContainsFunc(strings.Split(col[fRiderAmounts], "|"), func(v string) bool { a, _ := riderAmount(v); return a != "" }) { // a blank one gives no amount
		fail(fRiderAmounts, errors.New("rider_amounts gives an amount and riders names no rider"), fRiders)
	}
	sex, age := strings.TrimSpace(col[fRiderLifeSex]), strings.TrimSpace(col[fRiderLifeAge])
	switch {
	case sex == "" && age == "":
	case age == "":
		fail(fRiderLifeSex, errors.New("needs rider_life_issue_age"), fRiderLifeAge)
	case sex == "":
		fail(fRiderLifeAge, errors.New("a secondary life (rider_life_issue_age given) needs rider_life_sex"), fRiderLifeSex)
	default:
		l := &SecondaryLife{}
		var err error
		if l.Sex, err = assumptions.ParseSex(sex); err != nil {
			fail(fRiderLifeSex, err)
		}
		var ok bool
		if l.IssueAge, ok = fr.wholeNumber(fRiderLifeAge, false); ok {
			if err := yamlx.NonNegativeInt("rider_life_issue_age", l.IssueAge); err != nil {
				fail(fRiderLifeAge, err)
			} else if err := checkIssueAge(l.IssueAge); err != nil {
				fail(fRiderLifeAge, err)
			}
		}
		r.Life = l
	}
}
