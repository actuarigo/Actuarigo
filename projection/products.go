package projection

// Products: the one table of what each product type takes. A line of
// business has one product type (projection.yaml), and that type alone
// decides how its policies are projected (projectTraditional for preneed,
// whole life, term and endowment; projectAnnuity for SPIA; projectFDA,
// projectFIA, projectUL, projectISWL and projectIUL for the account value
// products) and which product-specific assumption blocks and in-force
// fields it takes. The table is checked in two places only:
//   - CheckBasis, when a line loads: the assumption blocks against the
//     line's product;
//   - ModelPoint.CheckProduct, per record as the in-force file is read: the
//     fields against the product.
//
// Everything not in the table (mortality, expenses, the premium fields...)
// applies to every product.

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// productFeatures is what one product type takes beyond what every product
// takes.
type productFeatures struct {
	// repeatPolicyIDs permits independent benefit records for one policy.
	repeatPolicyIDs bool
	// legacyPayoutBasis marks payout streams needing their own legacy reserve basis.
	legacyPayoutBasis bool
	// statutoryOptionCInspection exposes the projection's option C refusal
	// to statutory in-force enumeration.
	statutoryOptionCInspection bool
	// blocks are the product-specific assumption blocks and keys it takes,
	// by their YAML key; a key it does not take must be left out (or, for a
	// required key, at its "none" value: [] or 0).
	blocks []string
	// required are the blocks it always has: one its file leaves out
	// loads as the block with every key blank (ProductBlocks,
	// assumptions.LoadOptions.Blocks).
	required []string
	// fields are the product-specific in-force fields it takes; any other
	// must be blank (or 0, or N for a switch).
	fields []string
	// reinsuranceForms are the reinsurance treaty forms it takes (the
	// line's reinsurance file, checked by CheckReinsurance).
	reinsuranceForms []string
	// specifiedFace is set for an account value product whose death
	// benefit is built on a specified face, which an excess of retention
	// can be held on (productTakesExcessOfRetention).
	specifiedFace bool
	// retentionFace is set when a treaty can measure its layer on a face amount.
	retentionFace bool
	// avNotStatutory labels an account_value or cash_value reserve on the
	// product's line "(not a statutory reserve)": UL and IUL, whose
	// statutory reserve is not the account value (USL02_1 1h).
	avNotStatutory bool
	// variableDeathBenefit is set for a product whose death benefit can
	// differ from the face whatever the record (UL and IUL: the option,
	// the corridor × the account value, a GMDB; ISWL: the increased sum
	// assured and the fund floor), so a YRT excess of retention given no
	// retention_basis holds it constant (productDeathBenefitVaries).
	variableDeathBenefit bool
	// strategies is set for a product whose records' index strategies are
	// checked against the basis as they are read (checkBasis): the block
	// holding the strategies. FIA's only; IUL's records are checked by
	// checkIULBasis.
	strategies *strategyBlock
	// fundConversion is set for a product whose fund's excess interest buys
	// increased sum assured (ISWL, iswl.go): it writes the ISWL columns and
	// the increased sum assured in the PUA columns (productConvertsFund).
	fundConversion bool
	// durationGrouping is set for an account value product whose
	// projection depends on a record's duration, not its issue date, so
	// records group by duration whatever the line's nonforfeiture basis
	// (productGroupsByDuration). Not ISWL.
	durationGrouping bool
	// acceleratedCI is set for a product that takes an accelerated critical
	// illness rider (productTakesAcceleratedCI).
	acceleratedCI bool
	// ropAtExpiry is set for a product whose return of premium is paid at
	// the end of cover by default (a record's rop_paid_on blank):
	// productROPPaidOn.
	ropAtExpiry bool
	// minimumAtExits is set for a deferred annuity every exit of which pays
	// at least its guaranteed minimum cash value (a basis with
	// minimum_cash_value): death, annuitization, maturity and a zero
	// account value, as a surrender does (writeMinimumAtExits, fda.go;
	// productPaysMinimumAtExits). FDA's and FIA's (decided 2026-10-25).
	minimumAtExits bool
	// paidStandsIn is set for a single premium product that needs
	// modal_premium, for which a record's premiums_paid stands in once the
	// premium is paid: a layout may map either, and a record in force
	// giving premiums_paid may leave modal_premium blank (SPIA; FDA and FIA
	// do not need modal_premium). productPaidStandsIn.
	paidStandsIn bool
	// blankCoverEnd is set for a product whose record leaving its cover end
	// blank runs to age 121 (term, endowment: InforceReader.blankCoverEnd).
	blankCoverEnd bool
	// blanks are this product's own blank meanings for in-force fields,
	// as text (FieldDefault), where they differ from needBlanks: a payout
	// annuity's premium is single, its payments annual.
	blanks map[string]string
	// needs are the in-force fields a layout for this product must map (a
	// column or a constant), beyond everyProductNeeds
	// (InforceLayout.CheckProduct), and a record must not leave blank
	// (InforceReader's needs check), in the order the record check reports
	// them.
	needs []string
	// needsOneOf are groups of in-force fields of which a layout must map
	// at least one (InforceLayout.CheckProduct), with what a record giving
	// none would be: term's cover end.
	needsOneOf []oneOfNeed
	// defaults are the engine-form text an in-force field takes for this
	// product when the layout does not map it or its cell is blank, where
	// that differs from the catalog's: it goes through the same
	// conversion as a cell.
	defaults map[string]string
	// notOffered are in-force fields the layout wizard does not offer for
	// the product, though a layout written by hand may map them (a flexible
	// premium FDA's pay_years).
	notOffered []string
	// fixedBy are in-force fields an assumption value fixes at the
	// product's defaults (defaults), so the product page does not ask for
	// them: a single premium deferred annuity's records must be single
	// premium, paid in 1 year (checkPremiumType, fda.go).
	fixedBy []FixedBy
	// limitedDeathBenefit is set for a product whose death benefit limit is
	// a term of the plan, set in its inputs (limited_death_benefit), not
	// per record: the record fields that graded or returned premiums
	// (oldLimitFields) are refused with a message saying so (preneed and
	// whole life; SPEC_L2).
	limitedDeathBenefit bool
	// underwritten is set for a life product whose policies are
	// underwritten: its records may carry a smoker status and an
	// underwriting class, which the product page and the layout wizard
	// always list (never required). Term, whole life, preneed (often
	// simplified issue, but its files and tables can still carry class),
	// endowment, UL, IUL and ISWL; not the annuities. Underwritten.
	underwritten bool
	// rolledBy is the spec that brings the rolled snapshot (rolled.go) to
	// the product, "" once it has it: its lines are refused until then
	// (RolledSupport).
	rolledBy string
	// statLife is set for a product a us_stat valuation basis values as
	// traditional life: its bands take a nonforfeiture rate and a guarantee
	// duration (preneed, whole life, term, endowment; ProductStatLife).
	statLife bool
	// statUL is set for a product a us_stat valuation basis values as
	// universal life (Model 585 and Model 830 §7, AG 38): its bands take
	// the life options with no nonforfeiture rate, the AG 38 options and
	// Model 830's but model_830 (UL, and ISWL and IUL on Model 585, UC2a
	// and UC2b; ProductStatUniversalLife).
	statUL bool
	// statDeferred is set for a product us_stat has no method for by
	// decision, not in its series (none since UC2a and UC2b gave ISWL and
	// IUL theirs; ProductStatDeferred).
	statDeferred bool
	// model830 is set for a product Model 830 (XXX) values, whose us_stat
	// bands take every Model 830 option (term; ProductValuedByModel830).
	model830 bool
	// tabularCost is set for a product whose us_stat band may set
	// deficiency_net_premium: tabular_cost: yearly renewable and other
	// attained-age term (term; ProductTakesTabularCost).
	tabularCost bool
	// vm20Category is the VM-20 reserving category of the product's
	// vm20_npr band (VM20Term, VM20AllOther, VM20ULSG), "" for a product
	// a vm20_npr band is not for (ProductVM20Category).
	vm20Category string
	// vm20IndexedSG routes covered indexed contracts to the ULSG NPR.
	vm20IndexedSG bool
	// noCashValues is set for a product that never has cash values, so a
	// cash_value reserve is refused on its line (SPIA: a payout annuity
	// cannot be surrendered; ProductHasCashValues).
	noCashValues bool
	// label is the product's name in a message (RolledSupport's refusal):
	// its upper-case short name for the account value products, "" for the
	// YAML name.
	label string
}

// FixedBy is a set of in-force fields fixed at a product's defaults while
// an assumption key's value is anything but Unless (blank included).
type FixedBy struct {
	Key    string   // the dotted assumption key
	Unless string   // the value that frees them
	Fields []string // in catalog order
	Why    string   // in words: "single premium"
}

// FieldsFixedBy lists the in-force fields a product's assumption values
// can fix (fixedBy); nil for most products.
func FieldsFixedBy(product string) []FixedBy {
	return slices.Clone(products[product].fixedBy)
}

// strategyBlock is the assumption block holding a product's index
// strategies: its key, and its strategies in a basis (false when the basis
// has no such block).
type strategyBlock struct {
	key string
	of  func(b *assumptions.Basis) *assumptions.FixedIndexedAnnuity // nil: the basis has no such block
}

// fiaStrategies is the fixed_indexed_annuity block's strategies (and its
// default premium allocation).
var fiaStrategies = &strategyBlock{key: blockFIA, of: func(b *assumptions.Basis) *assumptions.FixedIndexedAnnuity {
	return b.FixedIndexedAnnuity
}}

// Product-specific assumption blocks and keys.
const (
	blockRatedGradeOff   = "mortality.rated_age_grade_off"
	blockLapse           = "lapse"
	blockLapseOnDueDate  = "lapse.on_due_date" // traditional products: lapses before the premium due
	blockPaidUpLapse     = "paid_up_lapse"     // extended term policies' surrenders (eti.go)
	blockMaturityAge     = "maturity_age"      // whole life and preneed: the face paid at an age; FDA and FIA: the account value
	blockETIElection     = "eti_election"      // extended term insurance (eti.go): a lapse in the premium period takes it (1) or the cash value (0)
	blockETIAmount       = "eti_amount"
	blockETIMortality    = "eti_mortality_scalar"
	blockCashValues      = "cash_values"
	blockDeathBenefit    = "death_benefit"
	blockLimitedDB       = "limited_death_benefit"  // preneed and whole life: the death benefit limit by policy month (limiteddeathbenefit.go)
	blockAccidentalShare = "accidental_death_share" // with it: the share of deaths that are accidental, for accidental_deaths: full_face
	blockPostLevelTerm   = "post_level_term"
	blockPremium         = "premium"
	blockPremiumLoad     = "premium.front_end_load_by_policy_year"
	blockPremiumBonus    = "premium.bonus_by_policy_year"
	blockPremiumRate     = "premium.rate_table" // type rate_per_1000: a level premium from face (traditional products)
	blockPremiumFee      = "premium.policy_fee_annual"
	blockPremiumModal    = "premium.modal_factors"
	blockAccountValue    = "account_value"
	blockDynamicLapse    = "lapse.dynamic"
	blockGuaranteeLapse  = "lapse.when_guaranteed_zero_av_by_policy_year" // universal life secondary guarantees
	blockGuaranteeScalar = "lapse.scalar_while_guaranteed"
	// The bases an expense or commission item is charged on that not every
	// product has (assumptions/costitems.go): an item's base is taken as a
	// key of its list (TakesBase). Per policy and premium are every
	// product's.
	blockExpenseOnFace    = "expenses.charged_on.per_1000_face"
	blockExpenseOnAV      = "expenses.charged_on.account_value"
	blockExpenseOnTarget  = "expenses.charged_on.premium_up_to_target"
	blockExpenseOnExcess  = "expenses.charged_on.premium_excess_of_target"
	blockExpenseOnIndexed = "expenses.charged_on.indexed_account_value"
	blockExpenseOnFixed   = "expenses.charged_on.fixed_account_value"
	blockCommOnFace       = "commissions.charged_on.per_1000_face"
	blockCommOnPremium    = "commissions.charged_on.premium"
	blockCommOnAV         = "commissions.charged_on.account_value"
	blockCommOnTarget     = "commissions.charged_on.premium_up_to_target"
	blockCommOnExcess     = "commissions.charged_on.premium_excess_of_target"
	blockCommOnIndexed    = "commissions.charged_on.indexed_account_value"
	blockCommOnFixed      = "commissions.charged_on.fixed_account_value"
	blockChargebacks      = "commissions.chargebacks" // every product: all pay commissions
	blockUniversalLife    = "universal_life"
	blockDividends        = "dividends"
	blockFIA              = "fixed_indexed_annuity"
	blockISWL             = "interest_sensitive_whole_life"
	blockIUL              = "indexed_universal_life"
	blockEndowment        = "endowment"
	blockRiders           = "riders"
	blockPolicyLoans      = "policy_loans"
	blockLoanCollateral   = "policy_loans.credited_rate_on_collateral" // account value products only
	blockLoanFrom         = "policy_loans.collateral_from"             // products whose loans' collateral comes from index strategies (IUL)
	fieldFace             = "face"
	fieldFaceGrowth       = "face_growth"
	fieldROP              = "rop"
	fieldGraded           = "graded"
	fieldCoverageYears    = "coverage_years"
	fieldCoverageToAge    = "coverage_to_age"
	fieldPLTToAge         = "plt_to_age"
	fieldAnnuityForm      = "annuity_form"
	fieldAnnuityPayment   = "annuity_payment"
	fieldPaymentBasis     = "payment_basis"
	fieldAnnuityFreq      = "annuity_frequency"
	fieldCertainYears     = "certain_years"
	fieldTemporaryYears   = "temporary_years"
	fieldAccountValue     = "account_value"
	fieldMinimumCV        = "minimum_cash_value"
	fieldCreditedRate     = "credited_rate"
	fieldDBOption         = "db_option"
	fieldTargetPremium    = "target_premium"
	fieldSCFace           = "surrender_charge_face"
	fieldInitialFace      = "initial_face"
	fieldDividendOption   = "dividend_option"
	fieldPUAFace          = "pua_face"
	fieldDivAccumulations = "dividend_accumulations"
	fieldPremiumCredit    = "premium_credit"
	fieldJointSex         = "joint_sex"
	fieldJointIssueAge    = "joint_issue_age"
	fieldSurvivorPct      = "survivor_pct"
	fieldReduceOn         = "reduce_on"
	fieldAnnuitantStatus  = "annuitant_status"
	fieldPaymentTiming    = "payment_timing"
	fieldFirstPaymentDate = "first_payment_date"
	fieldCOLARate         = "cola_rate"
	fieldCOLAType         = "cola_type"
	fieldRefundType       = "refund_type"
	fieldDeferralDB       = "deferral_death_benefit"
	fieldROPInterest      = "rop_interest" // a payout annuity's, for its deferral death benefit
	fieldPaymentsToDate   = "payments_to_date"
	fieldImpairment       = "impairment_basis"
	fieldUnderwrittenLE   = "underwritten_life_expectancy"
	fieldMedicalLE        = "medical_le_reduction"
	fieldLumpSums         = "lump_sums"
	fieldBenefitType      = "benefit_type"
	fieldDeferralMonths   = "deferral_months"
	fieldRatedYears       = "rated_years"
	fieldStrategies       = "strategies"
	fieldStrategyValues   = "strategy_values"
	fieldStrategyRates    = "strategy_current_rates"
	fieldTermElapsed      = "term_months_elapsed"
	fieldStratToDate      = "strategy_term_returns_to_date"
	fieldAvgSum           = "strategy_average_sum"
	fieldAvgMonths        = "strategy_average_months"
	fieldAvgStart         = "strategy_average_start"
	fieldSGStatus         = "sg_status"
	fieldShadowValues     = "shadow_account_value"
	fieldSGPaid           = "sg_premiums_paid"
	fieldSGDue            = "sg_minimum_due"
	fieldSGSpecified      = "sg_specified_premium"
	fieldSGDeficit        = "sg_deficit"
	fieldSGLost           = "sg_lost_guarantees"
	fieldSGFailed         = "sg_failed_last_test"
	fieldGraceMonths      = "grace_months_in_default"
	fieldGraceFees        = "grace_arrears_fees"
	fieldGraceCOI         = "grace_arrears_coi"
	fieldPremiumPattern   = "premium_pattern"
	fieldGuaranteedFund   = "guaranteed_fund"
	fieldIncreasedFace    = "increased_face"
	fieldStrategyAlloc    = "strategy_premium_allocation"
	fieldGLWBBase         = "glwb_benefit_base"
	fieldGLWBStarted      = "glwb_withdrawals_started"
	fieldGLWBStartAge     = "glwb_start_age"
	fieldGLWBRider        = "glwb_rider"
	fieldGLWBRollUpYears  = "glwb_roll_up_years"
	fieldGLWBAmount       = "glwb_guaranteed_amount"
	fieldGLWBUtilized     = "glwb_utilization_reached"
	fieldGLWBRollUpBase   = "glwb_roll_up_base"
	// A withdrawing pool carried on a record (GLWBPoolTerms, VB01_13c).
	fieldGLWBWPolicies    = "glwb_withdrawing_policies"
	fieldGLWBWValues      = "glwb_withdrawing_values"
	fieldGLWBWBase        = "glwb_withdrawing_base"
	fieldGLWBWAmount      = "glwb_withdrawing_amount"
	fieldGLWBWRollUpBase  = "glwb_withdrawing_roll_up_base"
	fieldGLWBWMinimum     = "glwb_withdrawing_minimum_cash_value"
	fieldRiders           = "riders"
	fieldRiderAmounts     = "rider_amounts"
	fieldRiderLifeSex     = "rider_life_sex"
	fieldRiderLifeAge     = "rider_life_issue_age"
	fieldPremiumSchedule  = "modal_premium_by_policy_year" // every product with periodic premiums
	fieldLoanBalance      = "loan_balance"
	fieldLoanRate         = "loan_rate"
	fieldLoanCollateral   = "loan_collateral"
	fieldPolicyCount      = "policy_count"
	fieldPremiumMode      = "premium_mode"
	fieldPayYears         = "pay_years"
	fieldModalPremium     = "modal_premium"
	fieldPremiumsPaid     = "premiums_paid"
	fieldFaceChangeYear   = "face_change_policy_year" // a change in benefits, for the SNFL basis
	fieldFaceBeforeChange = "face_before_change"
)

var (
	// commissionsOnPremium are the commission items on premium; every
	// product but UL and IUL takes them (theirs split at the target premium:
	// targetCommissions).
	commissionsOnPremium = []string{blockCommOnPremium}
	// The bases of products with a face, with a target premium (both lists:
	// UL and IUL), and with indexed and fixed strategies (FIA and IUL).
	faceBases         = []string{blockExpenseOnFace, blockCommOnFace}
	targetBases       = []string{blockExpenseOnTarget, blockExpenseOnExcess, blockCommOnTarget, blockCommOnExcess}
	strategyBases     = []string{blockExpenseOnIndexed, blockExpenseOnFixed, blockCommOnIndexed, blockCommOnFixed}
	traditionalBlocks = append(append([]string{blockLapse, blockLapseOnDueDate, blockPaidUpLapse, blockETIElection, blockETIAmount, blockETIMortality,
		blockCashValues, blockDeathBenefit, blockPremium, blockPremiumRate, blockPremiumFee, blockPremiumModal}, faceBases...), commissionsOnPremium...)
	traditionalFields = []string{fieldFace, fieldFaceGrowth, fieldROP, fieldGraded, fieldCoverageYears, fieldCoverageToAge, fieldPremiumSchedule, fieldFaceChangeYear, fieldFaceBeforeChange}
	// Every product can be coinsured or modco'd; YRT cedes mortality, so
	// only a product with a death benefit beyond its account value takes it.
	allReinsurance = []string{string(reinsurance.Coinsurance), string(reinsurance.Modco), string(reinsurance.YRT)}
	cededOnly      = []string{string(reinsurance.Coinsurance), string(reinsurance.Modco)}
	// A whole life or preneed line can be participating (dividends.go), and
	// can have policy loans (loans.go).
	parBlocks = append(slices.Clone(traditionalBlocks), blockDividends, blockPolicyLoans)
	parFields = append(slices.Clone(traditionalFields), fieldDividendOption, fieldPUAFace, fieldDivAccumulations, fieldPremiumCredit, fieldPremiumCreditHeld, loanFields[0], loanFields[1])
	// limitedFields are whole life's and preneed's: parFields less the
	// per-record return of premium and grading (their death benefit limit
	// is in the inputs, limited_death_benefit).
	limitedFields = slices.DeleteFunc(withRiders(append(slices.Clone(parFields), etiFields...), riderFields...), func(k string) bool { return k == fieldROP || k == fieldGraded })
	// etiFields are a record on extended term insurance (eti.go): the
	// products that take an ETI election (not endowment).
	etiFields = []string{fieldETIAmount, fieldETIExpiry, fieldETIEndowment}
	// Policy loans (loans.go) on the products with a cash or account value
	// to borrow against: not term, not annuities.
	loanFields = []string{fieldLoanBalance, fieldLoanRate}
	// An endowment takes the traditional blocks (participating too) but
	// extended term: no ETI election, so no paid-up lapses either.
	endowmentBlocks = append(slices.DeleteFunc(slices.Clone(parBlocks), func(k string) bool {
		return slices.Contains([]string{blockPaidUpLapse, blockETIElection, blockETIAmount, blockETIMortality}, k)
	}), blockEndowment)
	// Life products take riders (riders.go): the riders list and the
	// fields that attach them. Annuities take none (a GLWB is theirs).
	riderFields = []string{fieldRiders, fieldRiderAmounts, fieldRiderLifeSex, fieldRiderLifeAge}
	// premiumFields are the in-force premium fields a product with periodic
	// premiums needs, and lifeNeeds a life product's: its face too.
	premiumFields = []string{fieldPolicyCount, fieldPremiumMode, fieldPayYears, fieldModalPremium}
	lifeNeeds     = append([]string{fieldFace}, premiumFields...)
	// A single premium deferred annuity's extract has one row per contract
	// and no premium mode or paying period: its records are 1 policy,
	// single premium, paid in 1 year, unless the layout says otherwise (a
	// flexible premium line maps them). pay_years is not offered.
	deferredAnnuityDefaults = map[string]string{fieldPolicyCount: "1", fieldPremiumMode: string(Single), fieldPayYears: "1"}
)

// singlePremium is a deferred annuity's premium mode and paying period,
// fixed while its block's premium_type is not flexible.
func singlePremium(block string) FixedBy {
	return FixedBy{Key: block + ".premium_type", Unless: string(assumptions.FlexiblePremium), Fields: []string{fieldPremiumMode, fieldPayYears}, Why: "single premium"}
}

// everyProductNeeds are the in-force fields every product needs: a record
// leaving one blank, or a layout not mapping it, runs at its blank meaning
// (needBlanks, InforceReader.blankIdentity): no in-force field is required.
var everyProductNeeds = []string{"sex", "issue_age", "issue_date"}

// withRiders is a product's blocks or fields with the riders' added.
func withRiders(xs []string, riders ...string) []string {
	return append(slices.Clone(xs), riders...)
}

// products is the feature table, by product type. Every product also takes
// commission chargebacks (blockChargebacks), added in init.
var products = map[string]productFeatures{
	// Whole life and preneed may mature at an age (maturity_age).
	// Their death benefit limit is a term of the plan (limited_death_benefit), not
	// the record's: no rop or graded fields.
	ProductPreneed:   {retentionFace: true, blocks: withRiders(parBlocks, blockRiders, blockMaturityAge, blockLimitedDB, blockAccidentalShare), fields: limitedFields, reinsuranceForms: allReinsurance, acceleratedCI: true, needs: lifeNeeds, underwritten: true, limitedDeathBenefit: true, statLife: true},
	ProductWholeLife: {retentionFace: true, blocks: withRiders(parBlocks, blockRiders, blockMaturityAge, blockLimitedDB, blockAccidentalShare), fields: limitedFields, reinsuranceForms: allReinsurance, acceleratedCI: true, needs: lifeNeeds, underwritten: true, limitedDeathBenefit: true, statLife: true, vm20Category: VM20AllOther},
	ProductTerm: {
		retentionFace:    true,
		blocks:           append(slices.Clone(traditionalBlocks), blockPostLevelTerm, blockRiders),
		fields:           append(slices.Clone(traditionalFields), append(append([]string{fieldPLTToAge}, etiFields...), riderFields...)...),
		reinsuranceForms: allReinsurance,
		acceleratedCI:    true,
		// An ordinary return-of-premium term: the face on death, the
		// premiums back at the end of the term.
		ropAtExpiry:  true,
		needs:        lifeNeeds,
		underwritten: true,
		needsOneOf:   []oneOfNeed{{fields: []string{fieldCoverageYears, fieldCoverageToAge}, why: "a term record with no cover end runs to age 121"}},
		// Blank: no end before the mortality table's (to age 121).
		blankCoverEnd: true,
		statLife:      true,
		model830:      true,
		tabularCost:   true,
		vm20Category:  VM20Term,
	},
	// A payout annuity cannot be surrendered and has no death benefit.
	ProductSPIA: {
		repeatPolicyIDs:   true,
		legacyPayoutBasis: true,
		blocks:            append(slices.Clone(commissionsOnPremium), blockRatedGradeOff),
		fields: []string{fieldAnnuityForm, fieldAnnuityPayment, fieldPaymentBasis, fieldAnnuityFreq, fieldCertainYears, fieldTemporaryYears,
			fieldJointSex, fieldJointIssueAge, fieldSurvivorPct, fieldReduceOn, fieldAnnuitantStatus, fieldPaymentTiming,
			fieldFirstPaymentDate, fieldCOLARate, fieldCOLAType, fieldRefundType, fieldDeferralDB, fieldROPInterest, fieldPaymentsToDate,
			fieldImpairment, fieldUnderwrittenLE, fieldMedicalLE, fieldLumpSums, fieldBenefitType, fieldDeferralMonths, fieldRatedYears},
		reinsuranceForms: cededOnly,
		// Its single premium is modal_premium (or, in force, premiums_paid);
		// it has no face.
		needs:        append(slices.Clone(premiumFields), fieldAnnuityForm, fieldAnnuityPayment),
		paidStandsIn: true,
		noCashValues: true,
		// Bought by one premium, paid in one year; paid annually when the
		// frequency is blank.
		blanks: map[string]string{fieldPremiumMode: string(Single), fieldPayYears: "1", fieldAnnuityFreq: string(Annual)},
	},
	// A fixed deferred annuity pays its account value on death and its cash
	// value (set in account_value) on surrender; it has no reduced paid-up.
	// It may mature at an age (maturity_age), paying its account value.
	// Every exit pays at least its guaranteed minimum cash value.
	ProductFDA: {
		label:    "FDA",
		blocks:   append([]string{blockLapse, blockPremium, blockPremiumLoad, blockPremiumBonus, blockAccountValue, blockDynamicLapse, blockExpenseOnAV, blockCommOnAV, blockMaturityAge}, commissionsOnPremium...),
		required: []string{blockAccountValue},
		// The GLWB fields are only for a line whose basis has a glwb block
		// (checked when the rider is built, glwb.go); as for FIA.
		fields: []string{fieldAccountValue, fieldMinimumCV, fieldCreditedRate, fieldGLWBBase, fieldGLWBStarted, fieldGLWBStartAge, fieldGLWBRider, fieldGLWBRollUpYears, fieldGLWBAmount, fieldGLWBUtilized, fieldGLWBRollUpBase, fieldGLWBWPolicies, fieldGLWBWValues, fieldGLWBWBase, fieldGLWBWAmount, fieldGLWBWRollUpBase, fieldGLWBWMinimum, fieldPremiumSchedule},
		// No YRT: its death benefit is the account value (FIA would take
		// it once it has a death benefit of its own).
		reinsuranceForms: cededOnly,
		durationGrouping: true,
		minimumAtExits:   true,
		needs:            []string{fieldAccountValue},
		defaults:         deferredAnnuityDefaults,
		notOffered:       []string{fieldPayYears},
		fixedBy:          []FixedBy{singlePremium(blockAccountValue)},
	},
	// Universal life: a face with an account value, charged for its cover.
	// Its commission items on premium are split at the record's target
	// premium (premium_up_to_target, premium_excess_of_target), and
	// its premium load is universal_life.charges.premium_load_by_policy_year
	// (so not the premium block's front-end load).
	ProductUL: {
		statutoryOptionCInspection: true,
		label:                      "UL",
		blocks: slices.Concat([]string{blockLapse, blockPremium, blockPremiumBonus, blockUniversalLife, blockDynamicLapse, blockExpenseOnAV, blockCommOnAV}, faceBases, targetBases,
			[]string{blockRiders, blockPolicyLoans, blockLoanCollateral, blockGuaranteeLapse, blockGuaranteeScalar}),
		required: []string{blockUniversalLife},
		// The secondary guarantee fields are only for a line whose basis
		// has universal_life.secondary_guarantees (checked by projectUL).
		fields: withRiders([]string{fieldFace, fieldAccountValue, fieldCreditedRate, fieldDBOption, fieldTargetPremium, fieldSCFace, fieldInitialFace,
			fieldSGStatus, fieldShadowValues, fieldSGPaid, fieldSGDue, fieldSGSpecified, fieldSGDeficit, fieldPremiumPattern, fieldSGLost, fieldSGFailed, fieldGraceMonths, fieldGraceFees, fieldGraceCOI, fieldPremiumSchedule, fieldLoanBalance, fieldLoanRate, fieldLoanCollateral}, riderFields...),
		reinsuranceForms:     allReinsurance,
		specifiedFace:        true,
		retentionFace:        true,
		avNotStatutory:       true,
		variableDeathBenefit: true,
		durationGrouping:     true,
		needs:                append(slices.Clone(lifeNeeds), fieldDBOption),
		underwritten:         true,
		statUL:               true,
		vm20Category:         VM20ULSG,
	},
	// A fixed indexed annuity is an FDA whose account value is spread over
	// index strategies (fia.go), each its own account: its record gives
	// the value in each strategy, and its basis how each strategy credits.
	// As FDA, it may mature at an age (maturity_age).
	ProductFIA: {
		label:    "FIA",
		blocks:   slices.Concat([]string{blockLapse, blockPremium, blockPremiumLoad, blockPremiumBonus, blockFIA, blockDynamicLapse, blockExpenseOnAV, blockCommOnAV, blockMaturityAge}, commissionsOnPremium, strategyBases),
		required: []string{blockFIA},
		fields: []string{fieldAccountValue, fieldMinimumCV, fieldStrategies, fieldStrategyValues, fieldStrategyRates, fieldTermElapsed, fieldStratToDate, fieldAvgSum, fieldAvgMonths, fieldAvgStart,
			fieldStrategyAlloc, fieldGLWBBase, fieldGLWBStarted, fieldGLWBStartAge, fieldGLWBRider, fieldGLWBRollUpYears, fieldGLWBAmount, fieldGLWBUtilized, fieldGLWBRollUpBase, fieldGLWBWPolicies, fieldGLWBWValues, fieldGLWBWBase, fieldGLWBWAmount, fieldGLWBWRollUpBase, fieldGLWBWMinimum, fieldPremiumSchedule},
		// As FDA: no YRT, its death benefit being the account value.
		reinsuranceForms: cededOnly,
		strategies:       fiaStrategies,
		durationGrouping: true,
		minimumAtExits:   true,
		// Strategies first: a record holding none is told so, as before
		// account_value was needed (blank takes the strategy values' sum).
		needs:      []string{fieldStrategies, fieldAccountValue},
		defaults:   deferredAnnuityDefaults,
		notOffered: []string{fieldPayYears},
		fixedBy:    []FixedBy{singlePremium(blockFIA)},
	},
	// Indexed universal life (iul.go): universal life whose account value
	// is spread over index strategies. UL's blocks with
	// indexed_universal_life in place of universal_life; UL's fields but
	// credited_rate (a fixed strategy's current rate is its
	// strategy_current_rates entry), FIA's strategy fields and the premium
	// allocation.
	ProductIUL: {
		label: "IUL",
		blocks: slices.Concat([]string{blockLapse, blockPremium, blockPremiumBonus, blockIUL, blockDynamicLapse, blockExpenseOnAV, blockCommOnAV}, faceBases, targetBases, strategyBases,
			[]string{blockRiders, blockPolicyLoans, blockLoanCollateral, blockLoanFrom, blockGuaranteeLapse, blockGuaranteeScalar}),
		required: []string{blockIUL},
		fields: withRiders([]string{fieldFace, fieldAccountValue, fieldDBOption, fieldTargetPremium, fieldSCFace, fieldInitialFace,
			fieldSGStatus, fieldShadowValues, fieldSGPaid, fieldSGDue, fieldSGSpecified, fieldSGDeficit, fieldPremiumPattern, fieldSGLost, fieldSGFailed, fieldGraceMonths, fieldGraceFees, fieldGraceCOI,
			fieldStrategies, fieldStrategyValues, fieldStrategyRates, fieldTermElapsed, fieldStratToDate, fieldAvgSum, fieldAvgMonths, fieldAvgStart, fieldStrategyAlloc, fieldPremiumSchedule, fieldLoanBalance, fieldLoanRate, fieldLoanCollateral}, riderFields...),
		reinsuranceForms:     allReinsurance,
		specifiedFace:        true,
		retentionFace:        true,
		avNotStatutory:       true,
		variableDeathBenefit: true,
		durationGrouping:     true,
		needs:                append(slices.Clone(lifeNeeds), fieldDBOption),
		underwritten:         true,
		statUL:               true,
		vm20Category:         VM20AllOther,
		vm20IndexedSG:        true,
	},
	// An endowment is traditional life that pays a maturity benefit to the
	// policies in force at the end of its term, and survival benefits on
	// the way (endowment.go). Reduced paid-up and post-level term are not
	// supported, so it takes neither.
	ProductEndowment: {retentionFace: true, blocks: withRiders(endowmentBlocks, blockRiders), required: []string{blockEndowment}, fields: withRiders(parFields, riderFields...), reinsuranceForms: allReinsurance, acceleratedCI: true, needs: lifeNeeds, underwritten: true,
		blankCoverEnd: true, statLife: true, vm20Category: VM20AllOther},
	// Interest-sensitive whole life: a base sum assured with a policy fund
	// (account_value), whose excess interest buys increased sum assured
	// (iswl.go). Its premium load is
	// interest_sensitive_whole_life.premium_load_by_policy_year (so not the
	// premium block's front-end load), and it takes no dividends.
	ProductISWL: {
		label:                "ISWL",
		blocks:               slices.Concat([]string{blockLapse, blockPremium, blockISWL, blockExpenseOnAV, blockCommOnAV}, faceBases, []string{blockPolicyLoans, blockLoanCollateral}, commissionsOnPremium, []string{blockRiders}),
		required:             []string{blockISWL},
		fields:               withRiders([]string{fieldFace, fieldAccountValue, fieldGuaranteedFund, fieldIncreasedFace, fieldCreditedRate, fieldDBOption, fieldPremiumSchedule, fieldLoanBalance, fieldLoanRate, fieldLoanCollateral}, riderFields...),
		reinsuranceForms:     allReinsurance,
		specifiedFace:        true,
		retentionFace:        true,
		variableDeathBenefit: true,
		fundConversion:       true,
		needs:                lifeNeeds,
		underwritten:         true,
		statUL:               true,
		vm20Category:         VM20AllOther,
	},
}

// featureFields are the product-specific in-force fields read only when
// the line's basis sets an assumption key (or a key under it): a record's
// glwb_benefit_base means nothing to a line with no glwb block. A field
// listed under no key is read whatever the basis sets. Keys are the
// feature table's blocks or keys, or keys under one (KeyBlock). Each row
// is confirmed against the engine by TestFeatureFieldsRead: a record
// setting the field on a line without the key is rejected.
var featureFields = map[string][]string{
	"account_value.contract.glwb":         {fieldGLWBBase, fieldGLWBStarted, fieldGLWBStartAge, fieldGLWBRider, fieldGLWBRollUpYears, fieldGLWBAmount, fieldGLWBUtilized, fieldGLWBRollUpBase, fieldGLWBWPolicies, fieldGLWBWValues, fieldGLWBWBase, fieldGLWBWAmount, fieldGLWBWRollUpBase, fieldGLWBWMinimum},
	"fixed_indexed_annuity.contract.glwb": {fieldGLWBBase, fieldGLWBStarted, fieldGLWBStartAge, fieldGLWBRider, fieldGLWBRollUpYears, fieldGLWBAmount, fieldGLWBUtilized, fieldGLWBRollUpBase, fieldGLWBWPolicies, fieldGLWBWValues, fieldGLWBWBase, fieldGLWBWAmount, fieldGLWBWRollUpBase, fieldGLWBWMinimum},
	// Only under the minimum cash value: a record giving it with GLWB on
	// and no minimum cash value is refused (projectDeferred, fda.go).
	"account_value.contract.minimum_cash_value":         {fieldMinimumCV},
	"fixed_indexed_annuity.contract.minimum_cash_value": {fieldMinimumCV},
	// SecondaryGuaranteeFields, premium_pattern included (ulChecks).
	"universal_life.secondary_guarantees":         SecondaryGuaranteeFields,
	"indexed_universal_life.secondary_guarantees": SecondaryGuaranteeFields,
	blockDividends:     {fieldDividendOption, fieldPUAFace, fieldDivAccumulations, fieldPremiumCredit, fieldPremiumCreditHeld},
	blockPolicyLoans:   loanFields,
	blockRiders:        riderFields,
	blockPostLevelTerm: {fieldPLTToAge},
}

// FieldKeys lists the assumption keys an in-force field is read under
// (featureFields), sorted; nil for a field read whatever the basis sets.
func FieldKeys(field string) []string {
	var out []string
	for k, fs := range featureFields {
		if slices.Contains(fs, field) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// OffersFieldWith reports whether the layout wizard offers an in-force
// field for a product's layout given the features on: OffersField, and,
// for a field read only under some keys (FieldKeys), on(k) for at least
// one of them the product takes. on is the caller's "feature on" rule, so
// the engine need not know a key's none-value.
func OffersFieldWith(product, field string, on func(key string) bool) bool {
	if !OffersField(product, field) {
		return false
	}
	keys := FieldKeys(field)
	if keys == nil {
		return true
	}
	return slices.ContainsFunc(keys, func(k string) bool { return TakesKey(product, k) && on(k) })
}

func init() {
	for k, f := range products {
		f.blocks = append(slices.Clone(f.blocks), blockChargebacks)
		products[k] = f
	}
}

// ProductSupportsRepeatedIDs reports whether a line can opt in to repeated IDs.
// Such records remain independent benefit streams.
func ProductSupportsRepeatedIDs(product string) bool { return products[product].repeatPolicyIDs }

// ProductAllowsStatutoryOptionCInspection reports whether a statutory close
// can inspect records that the product refuses for death benefit option C.
func ProductAllowsStatutoryOptionCInspection(product string) bool {
	return products[product].statutoryOptionCInspection
}

// ProductTakes reports whether a product takes a product-specific in-force
// field (by its name in the layout, such as rop or account_value).
func ProductTakes(product, field string) bool {
	return slices.Contains(products[product].fields, field)
}

// productTakesAccountValue reports whether a product's policies have an
// account value (the in-force field account_value).
func productTakesAccountValue(product string) bool {
	return slices.Contains(products[product].fields, fieldAccountValue)
}

// ProductTakesAccountValue reports whether a product's policies have an
// account value: productTakesAccountValue, for the runner and the reserves.
func ProductTakesAccountValue(product string) bool { return productTakesAccountValue(product) }

// Underwritten reports whether a product's policies are underwritten (the
// feature table's underwritten): term, whole life, preneed, endowment, UL,
// IUL and ISWL. Their smoker status and class are always listed as inputs;
// no product needs either.
func Underwritten(product string) bool { return products[product].underwritten }

// ProductTakesStrategies reports whether a product's policies hold index
// strategies (the in-force field strategies): FIA and IUL.
func ProductTakesStrategies(product string) bool {
	return slices.Contains(products[product].fields, fieldStrategies)
}

// ProductTakesIndexedULOptionPricing reports whether the product prices index credit in its net premium reserve.
func ProductTakesIndexedULOptionPricing(product string) bool {
	return ProductStatUniversalLife(product) && ProductTakesStrategies(product)
}

// productTakesUniversalLife reports whether a product's policies are
// universal life contracts, indexed or not, or interest-sensitive whole
// life (the universal life columns): the products with a specified face.
func productTakesUniversalLife(product string) bool { return products[product].specifiedFace }

// ProductAVReserveNotStatutory reports whether an account_value or
// cash_value reserve on a line of product is labeled "(not a statutory
// reserve)" (UL and IUL; reserves.Basis.ForProduct).
func ProductAVReserveNotStatutory(product string) bool { return products[product].avNotStatutory }

// ProductHasCashValues reports whether a product can have cash values:
// every product but SPIA, on whose line a cash_value reserve is refused
// (reserves.Basis.CheckLine).
func ProductHasCashValues(product string) bool { return !products[product].noCashValues }

// ProductStatLife reports whether a us_stat valuation basis values the
// product as traditional life, its bands taking a nonforfeiture rate and a
// guarantee duration: preneed, whole life, term and endowment (the
// reserves' us_stat_basis.go).
func ProductStatLife(product string) bool { return products[product].statLife }

// ProductStatUniversalLife reports whether a us_stat valuation basis
// values the product as universal life: UL (the reserves' us_stat_ul.go,
// us_stat_ag38.go), ISWL and IUL (us_stat_iswl.go, us_stat_iul.go).
func ProductStatUniversalLife(product string) bool { return products[product].statUL }

// ProductStatDeferred reports whether us_stat has no method for the
// product by decision, not in its series: none today (ISWL and IUL were,
// until UC2a and UC2b; the reserves' us_stat.go).
func ProductStatDeferred(product string) bool { return products[product].statDeferred }

// ProductValuedByModel830 reports whether Model 830 (XXX) values the
// product, its us_stat bands taking every Model 830 option: term (the
// reserves' us_stat_xxx.go).
func ProductValuedByModel830(product string) bool { return products[product].model830 }

// ProductTakesTabularCost reports whether a us_stat band of the product
// may set deficiency_net_premium: tabular_cost: term (the reserves'
// us_stat_life_adjust.go).
func ProductTakesTabularCost(product string) bool { return products[product].tabularCost }

// The VM-20 reserving categories of a product's vm20_npr band
// (ProductVM20Category).
const (
	VM20Term     = "term"      // 3.B.4
	VM20AllOther = "all_other" // 3.B.6
	VM20ULSG     = "ulsg"      // 3.B.5
)

// ProductVM20Category is the VM-20 reserving category of the product's
// vm20_npr band: VM20Term (term), VM20AllOther (whole life, endowment),
// VM20ULSG (UL); "" for a product a vm20_npr band is not for (the
// reserves' us_stat_vm20_npr.go).
func ProductVM20Category(product string) string { return products[product].vm20Category }

// productTakesCommissionsOnPremium reports whether a product's commissions
// on premium are the basis' rates (the commissions block's): every product
// but UL and IUL, whose commissions split at the target premium.
func productTakesCommissionsOnPremium(product string) bool {
	return slices.Contains(products[product].blocks, blockCommOnPremium)
}

// productConvertsFund reports whether a product converts its fund's excess
// interest into increased sum assured (ISWL).
func productConvertsFund(product string) bool { return products[product].fundConversion }

// ProductUsesLegacyPayoutBasis reports whether the product's legacy
// statutory valuation uses an available payout reserve basis.
func ProductUsesLegacyPayoutBasis(product string) bool { return products[product].legacyPayoutBasis }

// productGroupsByDuration reports whether a product's records group by
// duration rather than issue date whatever the line's nonforfeiture basis.
func productGroupsByDuration(product string) bool { return products[product].durationGrouping }

// productPaysMinimumAtExits reports whether every exit of a product's
// contracts pays at least the guaranteed minimum cash value (FDA, FIA).
func productPaysMinimumAtExits(product string) bool { return products[product].minimumAtExits }

// productPaidStandsIn reports whether a record's premiums_paid stands in
// for the product's needed modal_premium once the premium is paid (SPIA).
func productPaidStandsIn(product string) bool { return products[product].paidStandsIn }

// productTakesAcceleratedCI reports whether a product takes an accelerated
// critical illness rider.
func productTakesAcceleratedCI(product string) bool { return products[product].acceleratedCI }

// productTakesEndowment reports whether a product's policies mature with
// an endowment (endowment.go): the products that require the endowment
// block.
func productTakesEndowment(product string) bool {
	return slices.Contains(products[product].required, blockEndowment)
}

// productTakesExcessOfRetention reports whether a reinsurance excess of
// retention can be held on the product's face: traditional life or a
// specified-face account value product (UL, IUL, ISWL), never an annuity.
func productTakesExcessOfRetention(product string) bool {
	return products[product].retentionFace
}

// TakesExcessOfRetention reports whether a reinsurance excess of retention
// (or a layer limit) can be held on the product's face:
// productTakesExcessOfRetention, for the GUI's reinsurance view.
func TakesExcessOfRetention(product string) bool { return productTakesExcessOfRetention(product) }

// productDeathBenefitVaries reports whether a product's death benefit can
// differ from its face whatever the record (UL, IUL, ISWL).
func productDeathBenefitVaries(product string) bool { return products[product].variableDeathBenefit }

// DeathBenefitVaries reports whether a product's death benefit can differ
// from its face whatever the record: productDeathBenefitVaries, for the
// GUI's reinsurance view (a YRT band's default retention basis).
func DeathBenefitVaries(product string) bool { return productDeathBenefitVaries(product) }

// productROPPaidOn is when a product's return of premium is paid when the
// record does not say (rop_paid_on blank): at the end of cover for a
// product that sets ropAtExpiry (term), on death otherwise (preneed's).
func productROPPaidOn(product string) ROPPaidOn {
	if products[product].ropAtExpiry {
		return ROPAtExpiry
	}
	return ROPOnDeath
}

// checkProductType checks a product type is known.
func checkProductType(product string) error {
	if _, ok := products[product]; !ok {
		return yamlx.ChoiceError("product", product, ProductTypes...)
	}
	return nil
}

// article is "a" or "an" before a product type's id or a block's key, as
// it is read (an FDA, a UL, an endowment block).
func article(word string) string {
	switch {
	case word == ProductFDA || word == ProductFIA:
		return "an"
	case word == ProductUL || strings.HasPrefix(word, "universal"):
		return "a"
	case word != "" && strings.ContainsRune("aeiou", rune(word[0])):
		return "an"
	}
	return "a"
}

// CheckBasis checks a line's liability assumptions against its product
// type: every product-specific block it sets must be one the product takes,
// and it must set the blocks the product requires.
func CheckBasis(product string, b *assumptions.Basis) error {
	if err := checkProductType(product); err != nil {
		return err
	}
	f := products[product]
	var errs []error
	errs = append(errs, b.MortalityRatedAgeGradeOff.Validate())
	for _, k := range basisBlocks(b) {
		switch {
		case slices.Contains(f.blocks, k):
		case k == blockPremiumRate && slices.Contains(f.blocks, blockPremium):
			errs = append(errs, fmt.Errorf("premium.type rate_per_1000 sets a level premium from face; %s's premium is the record's (use fixed_amount)", product))
		case k == blockPremiumRate || k == blockPremiumFee || k == blockPremiumModal: // said once, above (or the premium block itself is refused)
		case costItemOn(b, k) != nil:
			errs = append(errs, baseError(product, k, costItemOn(b, k)))
		default:
			errs = append(errs, fmt.Errorf("%s %s product does not use the %s block; remove it from the assumptions file", article(product), product, k))
		}
	}
	if slices.Contains(f.blocks, blockPolicyLoans) {
		errs = append(errs, checkLoanBasis(product, b.PolicyLoans))
	}
	// A payout annuity has no lapses: deaths only (expenses.go).
	if product == ProductSPIA && b.Chargebacks != nil && b.Chargebacks.AnyLapse() {
		errs = append(errs, fmt.Errorf("a payout annuity has no lapses: leave Chargeback on lapse empty"))
	}
	return errors.Join(errs...)
}

// CheckReinsurance checks a reinsurance treaty form against a line's
// product type, as CheckBasis checks its assumption blocks.
func CheckReinsurance(product, form string) error {
	if err := checkProductType(product); err != nil {
		return err
	}
	if !slices.Contains(products[product].reinsuranceForms, form) {
		return fmt.Errorf("product %s does not take %s reinsurance", product, form)
	}
	return nil
}

// ReinsuranceForms lists the reinsurance treaty forms a product takes, as
// CheckReinsurance checks them (nil for an unknown product).
func ReinsuranceForms(product string) []string {
	return slices.Clone(products[product].reinsuranceForms)
}

// basisBlocks lists the product-specific blocks and keys a basis sets, in
// the order of the constants above. A required key at its "none" value ([]
// or 0) is not set.
func basisBlocks(b *assumptions.Basis) []string {
	var out []string
	add := func(k string, set bool) {
		if set {
			out = append(out, k)
		}
	}
	add(blockRatedGradeOff, b.MortalityRatedAgeGradeOff != nil)
	anyList := func(v assumptions.Varying[[]float64]) bool {
		for _, x := range v.Values() {
			if slices.ContainsFunc(x, func(r float64) bool { return r != 0 }) {
				return true
			}
		}
		return false
	}
	anyRate := func(v assumptions.Varying[float64]) bool {
		return v.ReadsInforce() || slices.ContainsFunc(v.Values(), func(r float64) bool { return r != 0 })
	}
	add(blockLapse, anyList(b.LapseByPolicyYear) || anyRate(b.LapseAdditive))
	add(blockLapseOnDueDate, b.LapseBeforePremium)
	add(blockPaidUpLapse, anyList(b.PaidUpLapseByPolicyYear))
	add(blockMaturityAge, anyRate(b.MaturityAge))
	add(blockETIElection, anyRate(b.ETIElection))
	add(blockETIAmount, b.ETIAmount == assumptions.ETIFace)
	add(blockETIMortality, slices.ContainsFunc(b.ETIMortalityScalar.Values(), func(x float64) bool { return x != 1 }))
	add(blockCashValues, len(b.CashValues.Values()) > 0)
	add(blockDeathBenefit, len(b.DeathBenefit.Values()) > 0)
	add(blockLimitedDB, len(b.LimitedDeathBenefit.Values()) > 0)
	add(blockAccidentalShare, len(b.AccidentalDeathShare.Values()) > 0)
	add(blockPostLevelTerm, b.PostLevelTerm != nil)
	add(blockPremium, b.Premium != nil)
	add(blockPremiumLoad, b.Premium != nil && anyList(b.Premium.FrontEndLoad))
	add(blockPremiumBonus, b.Premium != nil && anyList(b.Premium.Bonus))
	add(blockPremiumRate, b.Premium != nil && b.Premium.Type == assumptions.RatePer1000)
	add(blockPremiumFee, b.Premium != nil && anyRate(b.Premium.PolicyFee))
	add(blockPremiumModal, b.Premium != nil && slices.ContainsFunc(b.Premium.ModalFactors.Values(), func(m assumptions.ModalFactors) bool { return m != assumptions.ModalFactors{} }))
	add(blockAccountValue, b.AccountValue != nil)
	add(blockDynamicLapse, len(b.DynamicLapse.Values()) > 0)
	for _, k := range slices.Concat([]string{blockExpenseOnAV, blockCommOnPremium, blockCommOnAV}, faceBases, targetBases, strategyBases) {
		add(k, costItemOn(b, k) != nil)
	}
	add(blockUniversalLife, b.UniversalLife != nil)
	add(blockDividends, b.Dividends != nil)
	add(blockFIA, b.FixedIndexedAnnuity != nil)
	add(blockIUL, b.IndexedUniversalLife != nil)
	add(blockEndowment, b.Endowment != nil)
	add(blockISWL, b.ISWL != nil)
	add(blockRiders, len(b.Riders) > 0)
	add(blockPolicyLoans, b.PolicyLoans != nil)
	add(blockLoanCollateral, b.PolicyLoans != nil && b.PolicyLoans.HasCredited())
	add(blockLoanFrom, b.PolicyLoans != nil && b.PolicyLoans.CollateralFrom != "")
	add(blockChargebacks, b.Chargebacks != nil)
	return out
}

// FeatureBlocks lists the product-specific assumption blocks and keys of the
// feature table, by their YAML key (a dotted key for one inside a block).
func FeatureBlocks() []string {
	var out []string
	for _, p := range ProductTypes {
		for _, k := range products[p].blocks {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

// ProductsTaking lists the product types, in ProductTypes order, whose
// feature table entry takes an assumption block or key (one of
// FeatureBlocks).
func ProductsTaking(block string) []string {
	var out []string
	for _, p := range ProductTypes {
		if slices.Contains(products[p].blocks, block) {
			out = append(out, p)
		}
	}
	return out
}

// keyBlocks are the keys that go with a block of the table they are not
// under; every other key belongs to the longest block it is, or is under
// (KeyBlock).
var keyBlocks = map[string]string{
	// Account value products only, as the collateral rate.
	"policy_loans.type": blockLoanCollateral,
	"policy_loans.credited_rate_on_collateral_by_policy_year": blockLoanCollateral,
	// Reduced paid-up's keys, which the loader accepts only at their none
	// values (assumptions.NoReducedPaidUp), go with extended term: the
	// products that had reduced paid-up.
	"rpu_election":          blockETIElection,
	"rpu_basis":             blockETIElection,
	"rpu_min_premium_years": blockETIElection,
}

// KeyBlock is the feature table block or key a dotted assumption key
// belongs to: the longest one it is, or is under (account_value.policy_fee
// under account_value); else the block it goes with (keyBlocks); else ""
// (every product takes it).
func KeyBlock(key string) string {
	best := ""
	for _, b := range FeatureBlocks() {
		if (key == b || strings.HasPrefix(key, b+".")) && len(b) > len(best) {
			best = b
		}
	}
	if best == "" {
		best = keyBlocks[key]
	}
	return best
}

// TakesKey reports whether a product takes a dotted assumption key: a key
// outside every block of the table (KeyBlock "") is every product's.
func TakesKey(product, key string) bool {
	b := KeyBlock(key)
	return b == "" || slices.Contains(products[product].blocks, b)
}

// CheckProduct checks an in-force layout against a product type: every
// product-specific field it reads from the file (not a constant) must be one
// the product takes, and it must map the fields the product needs
// (checkNeeds).
func (l *InforceLayout) CheckProduct(product string) error {
	if err := checkProductType(product); err != nil {
		return err
	}
	var bad []string
	var errs []error
	for _, m := range l.Mappings() {
		if m.Constant != nil {
			continue
		}
		if isOldLimitField(product, m.Field) {
			errs = append(errs, fmt.Errorf("layout %q: %w", l.Name, oldLimitError(m.Field, product)))
			continue
		}
		if k := layoutProductField(m.Field, product); !TakesLayoutField(product, m.Field) && !slices.Contains(bad, k) {
			bad = append(bad, k)
		}
	}
	if len(bad) > 0 {
		errs = append(errs, fmt.Errorf("layout %q: product %s does not take %s", l.Name, product, strings.Join(bad, ", ")))
	}
	return errors.Join(errs...)
}

// TakesLayoutField reports whether a layout for a product's line may read
// an in-force field from the file: a field no product owns, or a
// product-specific field the product takes (CheckProduct).
func TakesLayoutField(product, field string) bool {
	k := layoutProductField(field, product)
	for _, p := range ProductTypes {
		if slices.Contains(products[p].fields, k) {
			return slices.Contains(products[product].fields, k)
		}
	}
	return true
}

// NeedsField reports whether a product's layout must map an in-force field
// and its records give it: every product's fields (everyProductNeeds) and
// the product's own (needs), on any basis (a basis may give one of the
// product's own: basisGives).
func NeedsField(product, field string) bool {
	return slices.Contains(everyProductNeeds, field) || slices.Contains(products[product].needs, field)
}

// basisGives reports whether a line's basis gives an in-force field its
// product needs, so a layout need not map it and a record may leave it
// blank: a rate_per_1000 premium is the rate table's, not the record's
// modal_premium, and a premium.mode is each policy's premium_mode. False
// for a nil basis.
func basisGives(b *assumptions.Basis, field string) bool {
	switch {
	case b == nil || b.Premium == nil:
		return false
	case field == fieldModalPremium:
		return b.Premium.Type == assumptions.RatePer1000
	case field == fieldPremiumMode:
		return b.Premium.GivesMode() // premium.mode (InforceReader.basisMode)
	}
	return false
}

// productNeeds is the product's own needs (needs) on a line's basis b (nil:
// any), less the fields b gives (basisGives).
func productNeeds(product string, b *assumptions.Basis) []string {
	need := products[product].needs
	if !slices.ContainsFunc(need, func(f string) bool { return basisGives(b, f) }) {
		return need
	}
	return slices.DeleteFunc(slices.Clone(need), func(f string) bool { return basisGives(b, f) })
}

// FieldDefault is the engine-form text an in-force field takes for a
// product when the layout does not map it or its cell is blank, where the
// product declares one (defaults), else a field the product needs at its
// blank meaning (needBlanks); false where it takes the catalog's.
func FieldDefault(product, field string) (string, bool) {
	if v, ok := products[product].defaults[field]; ok {
		return v, true
	}
	if v, ok := products[product].blanks[field]; ok {
		return v, true
	}
	if v, ok := needBlanks[field]; ok && v.text != "" && NeedsField(product, field) {
		return v.text, true
	}
	return "", false
}

// needBlanks are the blank meanings of the in-force fields a product needs
// (NeedsField): the text a blank cell, or a field the layout does not map,
// takes (text; "" where the record's own blank already means it), and the
// words the run log and the docs say it in. The premium mode and paying
// years are set on the record (InforceReader.blankPremiumText,
// blankPayYears), as are a payout annuity's payment (blankZero) and an
// FIA's strategies (blankStrategies). A product's own defaults (defaults)
// come first. Listed in
// pending note UI02_blank_values.
var needBlanks = map[string]struct{ text, words string }{
	"sex":               {"M", "male"},
	"issue_age":         {"0", "0"},
	"issue_date":        {"2000-01-01", "2000-01-01"},
	fieldFace:           {"0", "0, no death benefit"},
	fieldPolicyCount:    {"1", "1 policy"},
	fieldModalPremium:   {"0", "0"},
	fieldPremiumMode:    {"", "annual (a payout annuity: single)"},
	fieldPayYears:       {"", "premiums for the whole cover (to the end of the term or maturity age, else to age 121); a single premium once"},
	fieldDBOption:       {"A", "A, level"},
	fieldAccountValue:   {"", "0, or the sum of the strategy values"},
	fieldAnnuityForm:    {"life", "life"},
	fieldAnnuityPayment: {"", "0, the annuity pays nothing"},
	fieldStrategies:     {"", "all the account value in a fixed account (the basis' fixed strategy, else one crediting 0)"},
}

// NeedBlankWords is a needed in-force field's blank meaning for a product,
// in words: its product default's, else needBlanks'.
func NeedBlankWords(product, field string) string {
	if v, ok := products[product].defaults[field]; ok {
		return v
	}
	if v, ok := products[product].blanks[field]; ok {
		return v
	}
	return needBlanks[field].words
}

// NeededFields lists the in-force fields a product's layout must map
// (NeedsField), in catalog order.
func NeededFields(product string) []string {
	var out []string
	for _, f := range inforceFields {
		if NeedsField(product, f.name) {
			out = append(out, f.name)
		}
	}
	return out
}

// oneOfNeed is a group of in-force fields a product's layout must map one
// of, and what a record giving none would be.
type oneOfNeed struct {
	fields []string
	why    string
}

// NeededOneOf lists the groups of in-force fields of which a product's
// layout must map at least one (needsOneOf): term's coverage_years or
// coverage_to_age.
func NeededOneOf(product string) [][]string {
	var out [][]string
	for _, g := range products[product].needsOneOf {
		out = append(out, slices.Clone(g.fields))
	}
	return out
}

// OffersField reports whether the layout wizard offers an in-force field
// for a product's layout: one it may read from the file
// (TakesLayoutField) and the product does not leave out (notOffered).
func OffersField(product, field string) bool {
	return TakesLayoutField(product, field) && !slices.Contains(products[product].notOffered, field)
}

// MissingNeeds lists the fields a product needs that a layout does not map
// and that have no blank meaning (HasBlankMeaning), in catalog order, on
// the line's basis b (nil: any basis), less those b gives: the fields whose
// records the reader refuses (a life product's face). A field with a blank
// meaning runs at it when not mapped, and a cover end left out runs to age
// 121 (UI02_2a): neither is missing.
func (l *InforceLayout) MissingNeeds(product string, b *assumptions.Basis) []string {
	var out []string
	for _, k := range NeededFields(product) {
		if l.lacks(product, b, k) && !HasBlankMeaning(product, k) {
			out = append(out, k)
		}
	}
	return out
}

// HasBlankMeaning reports whether an in-force field a product needs runs
// at a blank meaning when a record leaves it blank (FieldDefault,
// needBlanks), rather than the record being refused.
func HasBlankMeaning(product, field string) bool {
	if _, ok := products[product].defaults[field]; ok {
		return true
	}
	if _, ok := products[product].blanks[field]; ok {
		return true
	}
	_, ok := needBlanks[field]
	return ok
}

// lacks reports whether a layout leaves out field k, which product needs:
// not mapped, not given by the line's basis b (basisGives), and not stood
// in for (a SPIA's modal_premium by premiums_paid, productPaidStandsIn).
func (l *InforceLayout) lacks(product string, b *assumptions.Basis, k string) bool {
	standsIn := k == fieldModalPremium && productPaidStandsIn(product) && l.Maps(fieldPremiumsPaid)
	return !l.Maps(k) && !basisGives(b, k) && !standsIn
}

// needText is what a record leaving a needed field blank is told beyond
// "product P needs F", and the other fields the error is about: an
// option's choices, a field that comes with it.
var needText = map[string]struct {
	hint string
	also []string
}{
	fieldDBOption:   {hint: " (A or B)"},
	fieldStrategies: {hint: " (and strategy_values)", also: []string{fieldStrategyValues}},
}

// needsError is the error for a record of product leaving a field it needs
// blank.
func needsError(id, product, field string) error {
	t := needText[field]
	return fieldErr(fmt.Errorf("%s: product %s needs %s%s", id, product, field, t.hint), append([]string{field}, t.also...)...)
}

// layoutProductField is the product-specific field (as productFields names
// them) an in-force field belongs to, for a product: rop_interest is a payout
// annuity's own field, and traditional ROP's otherwise.
func layoutProductField(name, product string) string {
	switch name {
	case "rop_interest":
		if slices.Contains(products[product].fields, fieldROPInterest) {
			return fieldROPInterest
		}
		return fieldROP
	case "rop_years", "rop_paid_on", "rop_pct":
		return fieldROP
	case "graded_pcts":
		return fieldGraded
	}
	return name
}

// CheckProduct checks a record's product-specific fields against its line's
// product type: every one it sets must be one the product takes. The fields
// it needs are checked on the record's text, as it is read (the in-force
// reader's needs check: blank and 0 differ on account_value).
func (mp *ModelPoint) CheckProduct(product string) error {
	if err := checkProductType(product); err != nil {
		return err
	}
	f := products[product]
	var bad []string
	var buf [16]string // the record's product fields, on the stack
	for _, k := range mp.productFields(buf[:0]) {
		if !slices.Contains(f.fields, k) && !(f.limitedDeathBenefit && (k == fieldROP || k == fieldGraded)) {
			bad = append(bad, k)
		}
	}
	var errs []error
	if f.limitedDeathBenefit {
		for _, k := range mp.oldLimitFields() {
			errs = append(errs, fieldErr(fmt.Errorf("%s: %w", mp.ID, oldLimitError(k, product)), k))
		}
	}
	if len(bad) > 0 {
		errs = append(errs, fieldErr(fmt.Errorf("%s: product %s does not take %s", mp.ID, product, strings.Join(bad, ", ")), bad...))
	}
	return errors.Join(errs...)
}

// isOldLimitField reports whether an in-force field is one of the record
// fields that graded or returned premiums, on a product whose death
// benefit limit is in its inputs (limitedDeathBenefit).
func isOldLimitField(product, field string) bool {
	if !products[product].limitedDeathBenefit {
		return false
	}
	k := layoutProductField(field, product)
	return k == fieldROP || k == fieldGraded
}

// oldLimitError is the refusal of such a field (isOldLimitField).
func oldLimitError(field, product string) error {
	return fmt.Errorf("%s is not an in-force field on %s: the death benefit limit is set in the product's inputs (limited_death_benefit)", field, product)
}

// oldLimitFields lists the record fields that grade or return premiums
// a record sets (not blank, 0 or N), by their in-force names.
func (mp *ModelPoint) oldLimitFields() []string {
	t := &mp.Traditional
	var out []string
	for _, f := range []struct {
		name string
		set  bool
	}{{"rop", t.ROP}, {"rop_years", t.ROPYears != 0}, {"rop_interest", t.ROPInterest != 0}, {"rop_paid_on", t.ROPPaidOn != ""}, {"rop_pct", t.ROPPct != 0},
		{"graded", t.Graded}, {"graded_pcts", len(t.GradedPcts) > 0}} {
		if f.set {
			out = append(out, f.name)
		}
	}
	return out
}

// productFields appends to dst the product-specific fields a record sets:
// not blank, 0 or N.
func (mp *ModelPoint) productFields(dst []string) []string {
	out := dst
	add := func(k string, set bool) {
		if set {
			out = append(out, k)
		}
	}
	add(fieldFace, mp.Face != 0)
	add(fieldFaceGrowth, mp.FaceGrowth != 0)
	add(fieldROP, mp.Traditional.ROP || mp.Traditional.ROPYears != 0 || mp.Traditional.ROPInterest != 0 || mp.Traditional.ROPPaidOn != "" || mp.Traditional.ROPPct != 0)
	add(fieldGraded, mp.Traditional.Graded || len(mp.Traditional.GradedPcts) > 0)
	add(fieldCoverageYears, mp.Traditional.CoverageYears != 0)
	add(fieldCoverageToAge, mp.Traditional.CoverageToAge != 0)
	add(fieldFaceChangeYear, mp.Traditional.FaceChangeYear != 0)
	add(fieldFaceBeforeChange, mp.Traditional.FaceBeforeChange != 0)
	add(fieldPLTToAge, mp.Traditional.PLTToAge != 0)
	add(fieldAnnuityForm, mp.Annuity.Form != "")
	add(fieldAnnuityPayment, mp.Annuity.Payment != 0)
	add(fieldPaymentBasis, mp.Annuity.PaymentBasis != PaymentOriginal)
	add(fieldAnnuityFreq, mp.Annuity.Frequency != "")
	add(fieldCertainYears, mp.Annuity.CertainYears != 0)
	add(fieldTemporaryYears, mp.Annuity.TemporaryYears != 0)
	add(fieldAccountValue, mp.AccountValue.Value != 0)
	add(fieldMinimumCV, mp.AccountValue.MinimumCashValue != nil)
	add(fieldCreditedRate, mp.AccountValue.CreditedRate != nil)
	add(fieldDBOption, mp.UniversalLife.DBOption != "")
	add(fieldTargetPremium, mp.UniversalLife.TargetPremium != 0)
	add(fieldSCFace, mp.UniversalLife.SurrenderChargeFace != nil)
	add(fieldInitialFace, mp.UniversalLife.InitialFace != nil)
	u := &mp.UniversalLife
	add(fieldSGStatus, u.SGStatus != SGActive)
	add(fieldShadowValues, u.ShadowAccountValues != nil)
	add(fieldSGPaid, u.SGPremiumsPaid != nil)
	add(fieldSGDue, u.SGMinimumDue != nil)
	add(fieldSGSpecified, u.SGSpecifiedPremium != nil)
	add(fieldSGDeficit, u.SGDeficit != nil)
	add(fieldSGLost, u.SGLostGuarantees != nil)
	add(fieldSGFailed, u.SGFailedLastTest != nil)
	add(fieldGraceMonths, u.Grace.MonthsInDefault != nil)
	add(fieldGraceFees, u.Grace.ArrearsFees != 0)
	add(fieldGraceCOI, u.Grace.ArrearsCOI != 0)
	add(fieldPremiumPattern, u.PremiumPattern != PayPlanned)
	add(fieldDividendOption, mp.Participating.DividendOption != "")
	add(fieldPUAFace, mp.Participating.PUAFace != 0)
	add(fieldDivAccumulations, mp.Participating.DividendAccumulations != 0)
	add(fieldPremiumCredit, mp.Participating.PremiumCredit != 0)
	add(fieldPremiumCreditHeld, mp.Participating.PremiumCreditHeld != 0)
	add(fieldETIAmount, mp.Traditional.ETI != nil)
	add(fieldETIExpiry, mp.Traditional.ETI != nil)
	add(fieldETIEndowment, mp.Traditional.ETI != nil && mp.Traditional.ETI.Endowment != 0)
	a := &mp.Annuity
	add(fieldJointSex, a.Joint)
	add(fieldJointIssueAge, a.Joint)
	add(fieldSurvivorPct, a.SurvivorPct != 0)
	add(fieldReduceOn, a.ReduceOn != ReduceOnAnyDeath)
	add(fieldAnnuitantStatus, a.Status != StatusAllAlive)
	add(fieldPaymentTiming, a.Timing != PaymentImmediate)
	add(fieldFirstPaymentDate, !a.FirstPaymentDate.IsZero())
	add(fieldCOLARate, a.COLARate != 0)
	add(fieldCOLAType, a.COLAType != COLACompound)
	add(fieldRefundType, a.Refund != RefundNone)
	add(fieldDeferralDB, a.DeferralDeathBenefit != DeferralNone)
	add(fieldROPInterest, a.ROPInterest != 0)
	add(fieldPaymentsToDate, a.PaymentsToDateGiven)
	add(fieldImpairment, a.Impairment != ImpairmentNone)
	add(fieldUnderwrittenLE, a.UnderwrittenLE != 0)
	add(fieldMedicalLE, a.MedicalLEReductionGiven)
	add(fieldLumpSums, a.HasLumpSums())
	add(fieldBenefitType, a.BenefitType != BenefitAnnuity)
	add(fieldDeferralMonths, a.DeferralGiven)
	add(fieldRatedYears, a.RatedYears != 0)
	add(fieldStrategies, len(mp.FIA.Strategies) > 0)
	add(fieldStrategyValues, len(mp.FIA.Values) > 0)
	add(fieldStrategyRates, len(mp.FIA.CurrentRates) > 0)
	add(fieldTermElapsed, mp.FIA.TermMonthsElapsed != nil)
	add(fieldStratToDate, len(mp.FIA.ReturnsToDate) > 0)
	add(fieldAvgSum, len(mp.FIA.AverageSum) > 0)
	add(fieldAvgMonths, len(mp.FIA.AverageMonths) > 0)
	add(fieldAvgStart, len(mp.FIA.AverageStart) > 0)
	add(fieldStrategyAlloc, len(mp.FIA.PremiumAllocation) > 0)
	g := &mp.AccountValue.GLWB
	add(fieldGLWBBase, g.BenefitBase != nil)
	add(fieldGLWBStarted, g.WithdrawalsStarted)
	add(fieldGLWBStartAge, g.StartAge != nil)
	add(fieldGLWBRider, g.Rider != "")
	add(fieldGLWBRollUpYears, g.RollUpYears != 0)
	add(fieldGLWBAmount, g.GuaranteedAmount != nil)
	add(fieldGLWBUtilized, g.Utilized != 0)
	add(fieldGLWBRollUpBase, g.RollUpBase != nil)
	w := g.Withdrawing
	add(fieldGLWBWPolicies, w != nil)
	add(fieldGLWBWValues, w != nil)
	add(fieldGLWBWBase, w != nil)
	add(fieldGLWBWAmount, w != nil)
	add(fieldGLWBWRollUpBase, w != nil && w.RollUpBase != nil)
	add(fieldGLWBWMinimum, w != nil && w.MinimumCashValue != nil)
	add(fieldGuaranteedFund, mp.ISWL.GuaranteedFund != nil)
	add(fieldIncreasedFace, mp.ISWL.IncreasedFace != 0)
	add(fieldRiders, len(mp.Riders.Attached) > 0)
	add(fieldRiderLifeSex, mp.Riders.Life != nil)
	add(fieldRiderLifeAge, mp.Riders.Life != nil)
	add(fieldPremiumSchedule, len(mp.PremiumByPolicyYear) > 0)
	add(fieldLoanBalance, mp.Loans.Balance != 0)
	add(fieldLoanRate, mp.Loans.Rate != nil)
	add(fieldLoanCollateral, mp.Loans.Collateral != nil)
	return out
}

// The in-force fields the rolled snapshot (rolled.go) writes for states a
// base record reaches only in its projection: policies on extended term
// insurance, and a premium credit held for policies gone.
const (
	fieldPremiumCreditHeld = "premium_credit_held"
	fieldETIAmount         = "eti_amount"
	fieldETIExpiry         = "eti_expiry_month"
	fieldETIEndowment      = "eti_endowment"
)

// ProductBlocks are the assumption blocks a product always has: the loader
// reads one its file leaves out as the block with every key blank
// (assumptions.LoadOptions.Blocks). Nil for an unknown product.
func ProductBlocks(product string) []string {
	return slices.Clone(products[product].required)
}

// productBlankCoverEnd reports whether a product's record leaving its
// cover end blank runs to age 121 (blankCoverEnd).
func productBlankCoverEnd(product string) bool { return products[product].blankCoverEnd }

// ProductVM20IndexedSG reports whether an indexed secondary guarantee uses VM-20 3.B.5.
func ProductVM20IndexedSG(product string) bool { return products[product].vm20IndexedSG }

// costItemOn is the first expense or commission item of b charged on the
// base a base block names (blockExpenseOnAV, ...), nil for none.
func costItemOn(b *assumptions.Basis, block string) *assumptions.CostItem {
	list, base, ok := strings.Cut(block, ".charged_on.")
	if !ok {
		return nil
	}
	items := b.ExpenseItems
	if list == "commissions" {
		items = b.CommissionItems
	}
	for i := range items {
		if string(items[i].On) == base {
			return &items[i]
		}
	}
	return nil
}

// baseError is the error for an item charged on a base its product has
// not, in plain words: "a fda product has no face: the expense item
// Acquisition per 1,000 of face cannot be charged on it".
func baseError(product, block string, it *assumptions.CostItem) error {
	what := "expense"
	if strings.HasPrefix(block, "commissions.") {
		what = "commission"
	}
	p := article(product) + " " + product + " product"
	switch block {
	case blockCommOnPremium:
		return fmt.Errorf("%s splits its commissions on premium at the target premium: charge the commission item %s on premium up to target or in excess of target", p, it.Name)
	case blockCommOnTarget, blockCommOnExcess, blockExpenseOnTarget, blockExpenseOnExcess:
		return fmt.Errorf("%s has no target premium: the %s item %s cannot be charged on %s", p, what, it.Name, assumptions.BaseLabel(it.On))
	case blockExpenseOnFace, blockCommOnFace:
		return fmt.Errorf("%s has no face: the %s item %s cannot be charged per 1,000 of face", p, what, it.Name)
	case blockExpenseOnIndexed, blockExpenseOnFixed, blockCommOnIndexed, blockCommOnFixed:
		return fmt.Errorf("%s has no index strategies: the %s item %s cannot be charged on %s", p, what, it.Name, assumptions.BaseLabel(it.On))
	}
	return fmt.Errorf("%s has no account value: the %s item %s cannot be charged on account value", p, what, it.Name)
}

// TakesBase reports whether a product takes a base for an item of a list
// (expenses or commissions): every product takes per policy, and premium
// on an expense; the rest as the feature table says.
func TakesBase(product, list string, base assumptions.CostBase) bool {
	return TakesKey(product, list+".charged_on."+string(base))
}
