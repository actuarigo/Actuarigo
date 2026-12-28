package projection

// Account value (AV) contracts: universal life and deferred annuities, whose
// benefits are paid from policyholder accounts. Fixed deferred annuities
// (fda.go) are projected with it in a run; it can also be called directly
// with Engine.ProjectAccountValue.
//
// Accounts. A policy holds one or more accounts, each with its own crediting:
//   - fixed: a declared rate, by policy year (FixedRate) or reset each
//     guarantee period, specified or from an interest rate scenario
//     (CreditingRate, in crediting.go);
//   - indexed, any number: an index credit (fiacredit.go: cap, participation,
//     spread, trigger or a specified credit), credited only on crediting
//     anniversaries;
//   - separate: the fund return, net of fund fees (FundReturn);
//   - shadow, any number: notional accounts with their own charges, used to
//     test a secondary guarantee (see Shadow accounts below).
//
// The policy's account value is the sum of its fixed, indexed and separate
// accounts (AccountValueFlows.Total). Shadow accounts are not part of it: the
// policyholder cannot surrender, withdraw or die with them.
//
// Each account rolls forward each month, per policy in force at the start of
// the month, from AV = its value then:
//
//	in:  premiums       the premium when due, from the premium module
//	                    (premium.go), less its front-end load, plus its
//	                    premium bonus, split by each account's
//	                    PremiumAllocation
//	     interest       credited on AV for the whole month, and on every flow
//	                    below from when it happens to the month-end
//	out: partial withdrawals, fees and COI (below)
//	     death benefits, surrenders and annuitizations: the account value of
//	                    the policies that die, surrender or annuitize
//
// Every flow happens at the same point in the month: Timing (τ), the share
// of the month gone when it happens. τ = 0.5, the default, spreads every
// flow evenly through the month. With i the account's monthly credited rate
// (0 for an account credited only on crediting anniversaries; see Crediting
// frequency below):
//
//	av(τ)   = AV × (1 + i)^τ + premium − load + bonus − withdrawal − fees − COI
//	AV(end) = av(τ) × (1 + i)^(1 − τ)          per surviving policy
//
// Charges. Each account's own asset fee (AssetFee × AV / 12, for example a
// separate account M&E charge) comes out of that account. Policy-level
// deductions are set on the policy's account value, AV = the sum of the
// accounts at the start of the month, and taken from the accounts in
// proportion to their values at τ (before these deductions):
//
//	partial withdrawals = AV × annual rate / 12, at most the cash value at
//	                      the start of the month less the loan balance
//	                      then (withdrawalcap.go)
//	fees                = AV × (M&E + rider fee) / 12 + per-policy fee / 12
//	                      + face × per 1,000 of face monthly(policy year) / 1,000
//	                        (face: the current face, or with Per1000On the face
//	                        at issue, or the greater)
//	COI                 = net amount at risk × annual COI rate / 12
//	                        (with a COITable, on its RateBasis: the annual
//	                        rate ÷ 12, a table of monthly rates as given, or
//	                        an annual rate converted at a constant force)
//
// COI is on the net amount at risk at the start of the month, from the death
// benefit module (deathbenefit.go): with no corridor or NAR discount, level,
// max(face − AV, 0); increasing, face. NAROn takes it (and its corridor) on
// the value at τ after the month's net premium instead (each account's
// AV × (1 + i)^τ plus its premium less load plus bonus), or on that value
// less the month's per-policy fee, per-1,000 charge, M&E fee and withdrawal
// (floored at 0), before COI, against the face after the withdrawal when
// withdrawals reduce a level face (DeathBenefitBasis.WithdrawalsReduceFace). PctOfAVOn likewise takes the M&E and rider
// fees on the value after the premium, or after the premium, the per-policy
// fee, the per-1,000 charge and COI (floored at 0); with NAROn after the
// charges, the M&E fee is then not among the charges the NAR is taken after. The annual COI rate per 1,000 is by
// attained age (COIPer1000), or, with a COITable, by issue age and policy
// year in the select period and attained age after (as a mortality table
// is read), times its scalar; COIPer1000's rate is charged ÷ 12, a
// COITable's on its RateBasis (COITable.monthly). The per-1,000 charge is
// on the face at the start of the month, or, with Per1000On, on InitialFace
// or the greater of the two.
//
// Maturity. With a MaturityAge, the policies still in force in the last
// month before the anniversary at that attained age mature at τ of that
// month, after its deaths, surrenders and annuitizations, and are paid
// their account value av(τ) (MaturityAV), with an indexed account's term
// credit (av(τ) × the term rate, in its Interest) when its term ends at that
// anniversary, less a guarantee deficit at τ, never below 0: the deficit is
// repaid from what they are paid (in DeficitRepaid), as a surrender's cash
// value is net of it. A contract at or past its
// maturity age at the projection start is an error.
//
// Decrements. Deaths, surrenders and annuitizations leave at τ and take every
// account's av(τ). Deaths come first, at the monthly q of the engine's
// mortality basis; then surrenders, at the monthly premium-paying lapse rate
// of the engine's lapse basis (with its dynamic lapse factor, when it has
// one, on the fixed accounts' credited rate, dynamicLapse); then annuitizations, at
// AccountValueBasis.Annuitization. Surrenders release the whole account value
// (SurrenderAV). Surrender charges and the cash value paid are in the cash
// value module (cashvalue.go), which runs on this projection.
//
// Exhaustion. Deductions are taken in full while the policy's av(τ) stays
// above 0. When they would take it to 0 or below, the withdrawal, fees and
// COI are cut in proportion so every account is exactly 0, and the account
// value is exhausted. The policies left after that month's deaths, surrenders
// and annuitizations then lapse at τ with nothing paid (ZeroAVLapses),
// unless the basis has a Guarantee that keeps them in force (a shadow account
// secondary guarantee), or a LivingBenefit rider keeps them (a GLWB, which
// keeps only its share withdrawing: livingbenefit.go); those stay in force at
// a zero account value, paying what charges they can. With a Deficit, the
// charges they cannot pay are carried outside the accounts (see
// GuaranteeDeficit). A MonthlyGuarantee is tested after the month's policy
// loan, on the balance at τ.
//
// Default and grace (AccountValueBasis.Default, UL's lapse_trigger and
// grace_period_months; nil is the rule above). A policy is in default in a
// month when its account value is exhausted, or, with a SurrenderCharge,
// when its net cash value at τ after the month's deductions (av(τ) less the
// surrender charge, less the loan balance) is 0 or below. One that a
// guarantee keeps in force is not in default. A policy in default stays in
// force for GraceMonths more months, then lapses at τ with nothing paid
// (ZeroAVLapses), whatever its account value; with GraceMonths 0 it lapses
// in the month of default. In the grace period the fees and COI the account
// value cannot cover accrue as arrears per policy, with no interest; they
// are deducted with the next month's charges (in Fees and COI), so a
// premium that covers them and leaves the policy out of default cures it.
// Deaths at τ in a month in default pay the death benefit less the arrears
// then. GraceInForce is the policies in grace at the month-end, and
// GraceArrears their arrears.
//
// Shadow accounts are credited at their own rate and receive their share of
// each premium less a premium load. They are charged their own fees, and COI
// on their own net amount at risk (face − shadow value for level, face for
// increasing, with no corridor), and reduced by the same partial withdrawals
// as the policy.
// They may go negative: ShadowAccountGuarantee keeps a contract in force
// while a named shadow account is at or above 0. ShadowCharges can split the
// premium load at a target premium, set a negative balance's own rate, and
// measure the NAR on max(S, 0).
//
// ---- Policy loans (loans.go) ----
// Policy loans. AccountValueBasis.Loans (a LoanModel, nil for no loans) is
// called at τ each month, after the deductions and before the decrements.
// The balance per policy accrues at the charged rate to τ. If it has
// reached the gross value (LoanModel.Gross: the account value at τ, before
// surrender charges, a guarantee deficit, an MVA or a low cash value
// factor) and the model lapses overloaned policies, every policy that does
// not die that month surrenders (an overloan lapse), after its grace period
// where one applies, even when a secondary guarantee would keep it in force
// at a zero account value (whatever the guarantee's loans setting: the
// guarantee then keeps none in force that month). Otherwise the
// policy takes the new loan (LoanModel.Utilization, at most what the earning
// accounts hold), less any repayment (none is modeled: NoRepaymentLoans).
// The new loan moves from the fixed, indexed and separate accounts, in
// proportion to their values at τ, into the collateral account (an Account
// of kind CollateralAccount, if the basis has one), which takes no premium,
// fee or deduction and is credited its own rate; with it the sweep: the
// shortfall of the collateral at τ below the balance then (the interest
// charged beyond what the collateral was credited), as far as the earning
// accounts hold it after the new loan, so the collateral equals the
// balance at τ whenever they cover it. It is not rebalanced or
// converted, and is part of the policy's account value (so of the death
// benefit, the net amount at risk and the cash value, all gross of the
// loan). Without a collateral account (a participating loan) the new loan
// moves nothing: the loaned value stays in the earning accounts, credited
// at their rates, and the loan is a balance only. Each death, surrender,
// maturity, annuitization or lapse from exhaustion settles the balance
// accrued from the contract step to the exit timing. The module reports
// that balance as LoanNetting, and the benefit columns stay gross. The
// product caps netting at each exit's benefit (writeAVLoans, loans.go).
// A policy whose earning accounts are
// exhausted with a balance outstanding, and that no guarantee keeps in
// force, surrenders (at its gross cash value, less the balance) rather than
// lapsing with nothing: it is counted as an overloan lapse. The balance then
// accrues from τ to the month-end for the policies that stay.
// ---- end Policy loans ----
//
// Crediting frequency. Fixed, separate and shadow accounts credit monthly.
// An indexed account credits only on its crediting anniversaries, every
// Account.CreditingMonths months from issue, or from Account.CreditingStart
// (12 for an annual term, 36 for a 3-year term): it earns nothing in between, and at the end of the policy
// month that completes a term its month-end value is credited the term rate.
// Policies that leave before then forfeit the credit; policies maturing in
// that month are paid it at τ (av(τ) × the term rate).
// Simplification (settled): the anniversary credit is the term rate on the
// account's value at the anniversary. An indexed account is one account on
// one term clock, not index segments (one per premium or transfer, each
// with its own start date): a premium paid during a term earns the whole
// term's credit. Exact for a single premium contract; an approximation for
// flexible premium FIAs and IUL (the old manual, FIA). The segment base and hedging
// are not modeled.
//
// Account value bonus. AccountValueBasis.AVBonus (UL's and IUL's
// account_value_bonus_pct_by_policy_year; empty for none) is an annual rate
// by policy year credited monthly as interest on the fixed, indexed and
// separate accounts (not the collateral or shadow accounts): each grows by
// (1 + bonus)^(1/12) a month on top of its own rate, to τ and from τ, so a
// bonus on an index strategy accrues between its crediting anniversaries.
// It is part of each account's Interest (and of an indexed account's, so
// not of its index credits); AccountFlows.AVBonus reports the part of it the
// bonus adds (the interest less that at the accounts' own rates on the same
// values, so the cross terms are the bonus's).
//
// Rebalancing. Accounts are not rebalanced: each keeps what it is credited
// and allocated. AccountValueBasis.Rebalancer is a hook for rebalancing at
// month-end; transfers between accounts are reported in Transfers.
//
// ---- ISWL hook (interest-sensitive whole life, iswl.go) ----
// Conversion. AccountValueBasis.Conversion (a FundConversion, nil for every
// product but iswl), at each month-end the contract stays in force, after
// any rebalancing, takes value out of the fixed, indexed and separate
// accounts (in proportion to their values, reported as a negative
// transfer): an ISWL's excess interest, converted into increased sum
// assured outside the module. nil changes nothing.
// ---- end ISWL hook ----
//
// What the company pays, all at τ and discounted at v^((t+τ)/12): death
// benefits (from the death benefit module on av(τ), the policy's account
// value: with no corridor or GMDB, level max(face, av(τ)); increasing,
// face + av(τ)), partial withdrawals, the account value released on
// surrender, and annuitizations (av(τ), moved to payout). It also pays
// commissions and expenses, from the expenses module (expenses.go), at τ: on
// the premiums, the policies in force at the start of the month and their
// account value AV then. They are the company's own costs, not deductions
// from the account value.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// contractTiming is when in the month the contract's own steps happen:
// the monthiversary (0) with ContractAtMonthiversary, else Timing.
func (b *AccountValueBasis) contractTiming() float64 {
	if b.ContractAtMonthiversary {
		return 0
	}
	return b.Timing
}

// DefaultAVTiming spreads every account value flow evenly through the month.
const DefaultAVTiming = 0.5

// AccountKind is the kind of a policyholder account.
type AccountKind string

const (
	FixedAccount    AccountKind = "fixed"
	IndexedAccount  AccountKind = "indexed"
	ShadowAccount   AccountKind = "shadow"
	SeparateAccount AccountKind = "separate"
	// CollateralAccount holds the loaned part of the account value (policy
	// loans): see Policy loans at the top of this file.
	CollateralAccount AccountKind = "collateral"
)

// Crediting gives an account's credited rate in each projection month: the
// annual effective rate for an account credited monthly, or the rate for the
// whole term for one credited on crediting anniversaries.
type Crediting interface {
	Rates(CreditingContext) ([]float64, error)
}

// ratesByPolicyYear is a Crediting's monthly path from a rate by policy year.
func ratesByPolicyYear(ctx CreditingContext, rate func(policyYear int) float64) []float64 {
	out := make([]float64, ctx.Months)
	for t := range out {
		out[t] = rate((ctx.DurationMonths+t)/12 + 1)
	}
	return out
}

// FixedRate is a declared rate by policy year; the last rate repeats.
type FixedRate struct{ ByPolicyYear assumptions.RepeatingVector }

func (f FixedRate) Rate(policyYear, _ int) float64 {
	return f.ByPolicyYear.At(policyYear)
}

func (f FixedRate) Rates(ctx CreditingContext) ([]float64, error) {
	return ratesByPolicyYear(ctx, func(py int) float64 { return f.Rate(py, 0) }), nil
}

// FundReturn is a separate account's annual return by policy year, net of
// fund fees (the last repeats). It may be negative.
type FundReturn struct{ ByPolicyYear assumptions.RepeatingVector }

func (f FundReturn) Rate(policyYear, _ int) float64 {
	return f.ByPolicyYear.At(policyYear)
}

func (f FundReturn) Rates(ctx CreditingContext) ([]float64, error) {
	return ratesByPolicyYear(ctx, func(py int) float64 { return f.Rate(py, 0) }), nil
}

// ShadowCharges are a shadow account's own charges.
type ShadowCharges struct {
	PremiumLoad float64    // share of each premium allocated to the shadow account
	PctOfAV     float64    // annual share of the shadow account
	PolicyFee   float64    // per policy per year
	COIPer1000  RatesByAge // annual, on the shadow net amount at risk
	// PremiumLoadByPolicyYear, when not empty, replaces PremiumLoad by
	// policy year (the last repeats).
	PremiumLoadByPolicyYear assumptions.RepeatingVector
	// COITable, when set, gives the COI rate in place of COIPer1000, as the
	// policy's COITable does.
	COITable *COITable
	// Per1000Face is a monthly charge per 1,000 of face by policy year (the
	// last repeats; empty means none), on the face at the start of the month.
	Per1000Face assumptions.RepeatingVector
	// InterestBonus is added to the account's credited rate from policy year
	// InterestBonusFromYear (0: none).
	InterestBonusFromYear int
	InterestBonus         float64
	// LoadSplit, when set, is the premium load split at a target premium:
	// UpToTarget on the premiums paid in the policy year up to Target, Excess
	// on the rest, as commissions are (targetSplit, expenses.go), in place of
	// PremiumLoad and PremiumLoadByPolicyYear.
	LoadSplit *TargetCommissions
	// NegativeRate, when set, is the annual rate the account grows at while
	// it is negative, in place of its credited rate: to τ on a negative
	// opening value, and from τ on a negative value at τ.
	NegativeRate *float64
	// Stops stops the account at policy month StopMonth (its guarantee's
	// end): from that month it is no longer rolled forward, charged or
	// read, and its value is 0.
	Stops     bool
	StopMonth int
	// PolicyNAR measures the net amount at risk as the policy's is, with
	// the shadow account in place of the account value: on the base the
	// basis' NAROn names and with the death benefit's corridor (an ISWL's
	// guaranteed fund). False: on the shadow account at the start of the
	// month with a corridor of 1 (a ULSG shadow account).
	PolicyNAR bool
}

// Account is one policyholder account.
type Account struct {
	Name string
	Kind AccountKind
	// PremiumAllocation is the share of each premium the account receives.
	// Over the fixed, indexed and separate accounts it sums to 1; a shadow
	// account's is set on its own (usually 1).
	PremiumAllocation float64
	Crediting         Crediting
	// CreditingMonths is how often the account is credited, in months from
	// issue. 0 (or 1) credits monthly, which fixed, separate and shadow
	// accounts must. An indexed account must set its term: 12 for annual,
	// 36 for a 3-year term.
	CreditingMonths int
	// CreditingStart is a policy month at which one of an indexed account's
	// terms starts; its terms run every CreditingMonths from it. 0 counts
	// them from issue.
	CreditingStart int
	// AssetFee is an annual share of this account charged to it, such as a
	// separate account M&E charge. Not used for shadow accounts.
	AssetFee float64
	// Shadow holds a shadow account's charges; nil for other kinds.
	Shadow *ShadowCharges
}

// RatesByAge are annual rates by consecutive attained age from StartAge.
type RatesByAge struct {
	StartAge int
	Rates    []float64
}

// Rate returns the rate at an attained age; ok is false outside the scale.
func (r RatesByAge) Rate(attainedAge int) (rate float64, ok bool) {
	i := attainedAge - r.StartAge
	if i < 0 || i >= len(r.Rates) {
		return 0, false
	}
	return r.Rates[i], true
}

// AccountValueBasis holds the account value assumptions for one policy.
// Vectors by policy year hold policy years 1, 2, ...; the last value repeats.
type AccountValueBasis struct {
	Accounts []Account
	// PartialWithdrawal is the annual share of the policy's account value
	// withdrawn, by policy year. Empty means none.
	PartialWithdrawal assumptions.RepeatingVector
	// PartialWithdrawalIndex is where the policy's months fall in
	// PartialWithdrawal (the list's resolver; AtMonth).
	PartialWithdrawalIndex assumptions.ListIndex
	MEFee                  float64 // mortality and expense fee, annual share of the policy's AV
	RiderFee               float64 // rider fees, annual share of the policy's AV
	PolicyFee              float64 // per policy per year
	// COIPer1000 is the annual cost of insurance per 1,000 of net amount at
	// risk, by attained age. It may be empty when no contract has a net
	// amount at risk (no face).
	COIPer1000 RatesByAge
	// COITable, when set, gives the COI rate in place of COIPer1000: by issue
	// age and policy year, select and ultimate. Shadow accounts keep their own.
	COITable *COITable
	// Per1000FaceMonthly is a monthly charge per 1,000 of face, by policy
	// year. Empty means none. Per1000On is the face it is on: "" (or
	// current_face) the face at the start of the month, initial_face
	// InitialFace, greater_of the greater of the two.
	Per1000FaceMonthly assumptions.RepeatingVector
	Per1000On          assumptions.Per1000Base
	InitialFace        float64
	// MaturityAge is the attained age at whose anniversary the contract
	// matures and pays its account value; 0 means none.
	MaturityAge int
	// AVBonus is an annual rate credited monthly on the earning accounts,
	// by policy year (the last repeats); empty means none. See Account
	// value bonus at the top of this file.
	AVBonus      assumptions.RepeatingVector
	AVBonusIndex assumptions.ListIndex // where the policy's months fall in AVBonus
	// TargetCommissions, when set, splits the commissions on premium at a
	// target premium, in place of the basis' % of premium rates.
	TargetCommissions *TargetCommissions
	// ChargeCaps, when set, are the policy's guaranteed maximum charges (a
	// UL's or IUL's, ulcaps.go), which the charges above (and the COI
	// table's Guaranteed, and the premium pattern's loads) are already
	// capped at: the month loop reports what each maximum charges and when
	// a charge was cut. nil: none.
	ChargeCaps *ChargeCaps
	// Loans is the policy loan model; nil means no loans (a hook: see
	// LoanModel).
	Loans LoanModel
	// Annuitization is the annual rate at which contracts annuitize, by
	// policy year, like a lapse rate. The zero value means none.
	Annuitization assumptions.ExperienceLapse
	// Guarantee keeps contracts in force when their account value is
	// exhausted; nil means none, and they lapse.
	Guarantee AccountValueGuarantee
	// GuaranteeLapse, with a MonthlyGuarantee, sets the surrender rate in
	// the months a guarantee passes (ulsg.go); nil keeps the lapse basis'.
	GuaranteeLapse *GuaranteeLapse
	// Deficit, with a Guarantee, carries the charges it waives in a deficit
	// (GuaranteeDeficit); nil waives them.
	Deficit *GuaranteeDeficit
	// LivingBenefit is a guaranteed living benefit rider (a GLWB); nil means
	// none (a hook: see livingbenefit.go).
	LivingBenefit LivingBenefit
	// glwbPool is which account value pool of a partially utilized GLWB cell
	// this projection is (glwbpools.go); nil for a contract projected as one.
	glwbPool *glwbPool
	// withdrawalCap is the cap on the partial withdrawals by month, at the
	// cash value at the start of the month (withdrawalcap.go): set by
	// projectCashValue; nil for none.
	withdrawalCap *withdrawalCap
	// Rebalancer moves value between the fixed, indexed and separate
	// accounts at month-end; nil means no rebalancing.
	Rebalancer Rebalancer
	// Timing is the share of the month gone when every flow happens, in
	// [0, 1]. DefaultAVTiming (0.5) spreads them evenly. FDA and UL lines
	// set it to the run's cash_flow_timing.
	Timing float64
	// ContractAtMonthiversary puts the contract's own steps at the start of
	// the month (the monthiversary): the premium is credited and the
	// deductions taken then, and interest is credited on what is left for
	// the whole month; the exits (deaths, surrenders, annuitizations,
	// maturities) stay at Timing, paid on the account value grown from the
	// monthiversary to Timing, and every flow is still discounted at
	// Timing. UL, IUL and ISWL set it. False keeps every step at Timing
	// (FDA, FIA).
	ContractAtMonthiversary bool
	// InterestRates and Scenario (numbered from 1) are the interest rate
	// scenario a CreditingRate reads; nil when none does.
	InterestRates *scenarios.InterestRates
	Scenario      int
	// EarnedPath is the earned rate a CreditingRate with MethodEarned, or
	// an FIA's or IUL's earned_rate: portfolio, reads at each time index
	// (Engine.SetEarnedPath); nil when the run gives none.
	EarnedPath EarnedPaths
	// DeathBenefit holds the corridor, NAR discount and GMDB; the zero value
	// has none.
	DeathBenefit DeathBenefitBasis
	// NAROn and PctOfAVOn are the values the net amount at risk and the
	// M&E and rider fees are taken on (see Charges at the top of this
	// file); "" is the start of the month.
	NAROn     assumptions.NARBase
	PctOfAVOn assumptions.PctOfAVBase
	// Default is when a policy is in default and how long it stays in
	// force then (see Default and grace at the top of this file); nil is
	// in default when the account value is exhausted, lapsing that month.
	Default *DefaultRule

	// ---- ISWL hook (interest-sensitive whole life, iswl.go) ----
	// Conversion takes value out of the accounts at month-ends (see
	// Conversion at the top of this file); nil means none.
	Conversion FundConversion
	// ---- end ISWL hook ----
}

// DefaultRule is when a policy is in default and its grace period.
type DefaultRule struct {
	// SurrenderCharge, when set, is the surrender charge per policy in a
	// policy month: the policy is then also in default when its net cash
	// value at τ is 0 or below. nil: only when the account value is
	// exhausted. The net cash value is the account value less the
	// surrender charge, the loan balance and any guarantee deficit.
	SurrenderCharge func(policyMonth int) float64
	// NetCashValueFrom is the first policy month (0 = the issue month) the
	// net cash value is tested in; before it only an exhausted account
	// value puts a policy in default (net_cash_value_trigger_from_policy_year).
	NetCashValueFrom int
	// GraceMonths is how many months a policy in default stays in force
	// before it lapses (0: it lapses in the month of default).
	GraceMonths int
}

// LoanModel is policy loans, called at τ in each policy month (0 = the
// issue month) while the contract is in force. Amounts are per policy;
// rates are annual effective. See Policy loans at the top of this file for
// what the module does with them; NoRepaymentLoans (loans.go) is the one
// the YAML builds.
type LoanModel interface {
	// Available is the value loans are a share of, and that caps the
	// balance, given the policy's account value at τ.
	Available(policyMonth int, av float64) float64
	// Gross is the value the overloan test holds the balance against, given
	// the policy's account value at τ: the value before surrender charges, a
	// guarantee deficit, an MVA or a low cash value factor, so that a
	// balance under it never lapses the policy for those alone.
	Gross(policyMonth int, av float64) float64
	// Utilization is the new loan taken, given the available value at τ and
	// the loan balance then (accrued, before this month's loan).
	Utilization(policyMonth int, available, balance float64) float64
	// ChargedRate is the loan interest rate charged on the balance.
	ChargedRate(policyMonth int) float64
	// CreditedRate is the rate credited on the loaned (collateral) part of
	// the account value, when the basis has no collateral account (one that
	// has credits its own rate).
	CreditedRate(policyMonth int) float64
	// Repayment is the loan repaid, given the balance after the new loan.
	Repayment(policyMonth int, balance float64) float64
	// OverloanLapse reports whether a policy whose balance has reached the
	// available value lapses.
	OverloanLapse() bool
}

// COITable is an annual cost of insurance rate per 1,000 of net amount at
// risk from a select and ultimate table (by issue age and policy year, then
// attained age), times Scalar.
type COITable struct {
	Table  *assumptions.SelectUltimateTable
	Scalar float64
	// Additive is added to the rate after the scalar, annual per 1 of net
	// amount at risk on every rate basis (coi.additive): × 1,000 to an
	// annual table's rate, × 1,000 ÷ 12 to a monthly one's.
	Additive float64
	// RateBasis is what the table's rates are: "" (or
	// annual_divided_by_12) annual, the month's being the rate ÷ 12;
	// monthly_per_1000 monthly; annual_constant_force annual, the month's
	// being 1,000 × (1 − (1 − rate / 1,000)^(1/12)). The scalar applies to
	// the rate as the table gives it.
	RateBasis assumptions.COIRateBasis
	// Rating multiplies the rate after the scalar and the addition (a UL's
	// coi.rating; 0 is unrated, as 1), and FlatExtra is added after it,
	// annual per 1,000 of net amount at risk (coi.flat_extra): ÷ 12 to a
	// monthly table's rate, as the additive. A policy's rating, so a UL sets
	// them on its current, guaranteed and shadow account tables alike.
	Rating, FlatExtra float64
	// Guaranteed, when set, is the contract's maximum COI table (a UL's
	// coi.guaranteed_table; scalar 1, additive 0, the policy's rating and
	// flat extra, its own rate basis): the COI charged each month is at
	// most its COI on the same net amount at risk (capped). nil: no
	// maximum. monthly does not read it.
	Guaranteed *COITable
}

// newCOITable is a COI table from a table times scalar, plus additive, on
// rate basis basis, rated by rating (0 unrated) and flat extra flatExtra:
// the one constructor of a UL's current and guaranteed tables, a shadow
// account's and ISWL's.
func newCOITable(table *assumptions.SelectUltimateTable, scalar, additive float64, basis assumptions.COIRateBasis, rating, flatExtra float64) *COITable {
	return &COITable{Table: table, Scalar: scalar, Additive: additive, RateBasis: basis, Rating: rating, FlatExtra: flatExtra}
}

// Rate is the COI rate per 1,000 for an issue age in a 1-based policy year,
// on the table's RateBasis (monthly for monthly_per_1000, else annual): the
// table's rate × the scalar, plus the addition to the rate, × the rating,
// plus the flat extra, never below 0.
func (c *COITable) Rate(issueAge, policyYear int) float64 {
	add, flat := c.Additive*1000, c.FlatExtra
	if c.RateBasis == assumptions.COIMonthlyPer1000 {
		add /= 12
		flat /= 12
	}
	r := c.Table.Qx(issueAge, policyYear)*c.Scalar + add
	if c.Rating != 0 {
		r *= c.Rating
	}
	return math.Max(r+flat, 0)
}

// monthly is the month's COI on a net amount at risk nar for an issue age
// in a 1-based policy year, on the table's RateBasis.
func (c *COITable) monthly(nar float64, issueAge, policyYear int) float64 {
	r := c.Rate(issueAge, policyYear)
	switch c.RateBasis {
	case assumptions.COIMonthlyPer1000:
		return nar * r / 1000
	case assumptions.COIAnnualConstantForce:
		return nar * (1 - math.Pow(1-math.Min(r/1000, 1), 1.0/12))
	}
	return nar * r / 1000 / 12
}

// capped is the month's COI on a net amount at risk nar for an issue age in
// a 1-based policy year, at most the guaranteed table's on the same nar:
// the COI charged, the guaranteed COI, and whether the current COI was cut
// to it (strictly above it). With Guaranteed set.
func (c *COITable) capped(nar float64, issueAge, policyYear int) (charged, guaranteed float64, cut bool) {
	current, guaranteed := c.monthly(nar, issueAge, policyYear), c.Guaranteed.monthly(nar, issueAge, policyYear)
	if current > guaranteed {
		return guaranteed, guaranteed, true
	}
	return current, guaranteed, false
}

// Rebalancer moves value between accounts at month-end. fixedFirst (IUL's
// charge_source fixed_first, iul.go) implements it; with no Rebalancer each
// account keeps its own value.
type Rebalancer interface {
	// Rebalance may change the per-policy month-end values of the fixed,
	// indexed and separate accounts (in basis order, shadow accounts left
	// out), keeping their sum but for the credits it reports in month's
	// Credit. month is how the module ran each of them this month, in the
	// same order.
	Rebalance(policyMonth int, values []float64, month []RebalanceAccount)
}

// RebalanceAccount is a real account's month as the account value module
// ran it, per policy: its value at the start of the month, the premium
// that reached it at τ (after the front-end load and bonus and any
// guarantee deficit's repayment), and its growth from the start of the
// month to τ and from τ to the month-end (with any account value bonus;
// 1 and 1 for an account credited on anniversaries without one); and Loan,
// what policy loans moved from it to the collateral account at τ (the new
// loan and the interest swept, in proportion to its value then; 0 without
// standard loans). Rate is the term's credited rate when the account is
// credited at this month-end (an index term ending), else 0. Credit is the
// rebalancer's answer: the credit it added to the account on value it moved
// to it (Rate on that value), on top of the moved value; the module adds it
// to the account's credit.
type RebalanceAccount struct {
	Start, In, GrowTo, GrowAfter, Loan float64
	Rate, Credit                       float64
}

// GuaranteeState is what a guarantee sees when a contract's account value
// is exhausted (and, for a MonthlyGuarantee, every month). Amounts are per
// policy, at τ; the cumulative ones run from the projection start.
type GuaranteeState struct {
	PolicyMonth int // 0 = the issue month
	// Shadow is each shadow account per policy at τ. The map is the
	// buffer's, reused for the next month and policy: valid only during
	// the call it is passed to (Test, KeepsInForce, KeptShare); copy what
	// must be kept.
	Shadow map[string]float64
	// The premium paid and the partial withdrawal taken this month, and
	// their sums from the projection start to this month's.
	Premium, Withdrawal                           float64
	CumulativePremiumsPaid, CumulativeWithdrawals float64
	// Exhausted is whether the month's deductions exhaust the account value.
	Exhausted bool
	// Debt is the policy loan balance per policy at τ, after the month's new
	// loan and the interest capitalized to τ; 0 without policy loans.
	Debt float64
}

// AccountValueGuarantee keeps a contract in force when its account value is
// exhausted.
type AccountValueGuarantee interface {
	Name() string
	KeepsInForce(s GuaranteeState) bool
}

// MonthlyGuarantee is an AccountValueGuarantee tested every month, whatever
// the account value, so that it can accumulate its own test and keep a
// history (a secondary guarantee, ulsg.go). Test is called at τ each month,
// after the shadow accounts and before the decrements; KeepsInForce then
// gives the month's result, and Passing whether a guarantee passed it.
type MonthlyGuarantee interface {
	AccountValueGuarantee
	Test(s GuaranteeState)
	Passing() bool
}

// ShadowAccountGuarantee is a universal life secondary (no-lapse)
// guarantee: it keeps a contract in force while the named shadow account
// (less the loan balance, with SubtractDebt) is at or above 0 at τ, and the
// policy month is below 12 × ToPolicyYear (0 = for life).
type ShadowAccountGuarantee struct {
	Account      string
	ToPolicyYear int
	SubtractDebt bool
}

func (g ShadowAccountGuarantee) Name() string { return "shadow account guarantee (" + g.Account + ")" }
func (g ShadowAccountGuarantee) KeepsInForce(s GuaranteeState) bool {
	v := s.Shadow[g.Account]
	if g.SubtractDebt {
		v -= s.Debt
	}
	return v >= 0 && (g.ToPolicyYear <= 0 || s.PolicyMonth < 12*g.ToPolicyYear)
}

// GuaranteeDeficit carries the charges an exhausted account value cannot
// cover while a guarantee holds the policy outside the accounts (a UL
// secondary guarantee's zero_av_charges: deficit, ulsg.go). Per policy, D
// grows at Rate (annual effective) from τ to τ; each premium net of its
// front-end load repays it before the rest reaches the accounts; the cash
// value is net of it (cashvalue.go), and so is the value a new loan is a
// share of; and when the last guarantee is lost, the account value pays it
// off at τ, or, when it cannot, the policies lapse with nothing paid.
type GuaranteeDeficit struct {
	Rate    float64
	Opening float64 // per policy at the projection start
}

// Validate checks the basis.
func (b AccountValueBasis) Validate() error {
	var errs []error
	names := map[string]bool{}
	alloc, real, collateral := 0.0, 0, 0
	for i, a := range b.Accounts {
		label := func() string { return fmt.Sprintf("account %d (%s)", i+1, a.Name) }
		check := func(validate func(string, float64) error, suffix string, value float64) {
			if validate("", value) != nil { // the label only for a failure
				errs = append(errs, validate(label()+suffix, value))
			}
		}
		switch {
		case a.Name == "":
			errs = append(errs, fmt.Errorf("account %d: give it a name", i+1))
		case names[a.Name]:
			errs = append(errs, fmt.Errorf("%s: duplicate account name", label()))
		}
		names[a.Name] = true
		if a.Crediting == nil {
			errs = append(errs, fmt.Errorf("%s: no crediting", label()))
		}
		check(yamlx.Unit, " premium allocation", a.PremiumAllocation)
		switch {
		case a.CreditingMonths < 0:
			errs = append(errs, yamlx.NonNegativeInt(label()+": crediting months", a.CreditingMonths))
		case a.Kind == IndexedAccount && a.CreditingMonths <= 1:
			errs = append(errs, fmt.Errorf("%s: an indexed account credits on crediting anniversaries; set its term in crediting months (12 for annual)", label()))
		case a.Kind != IndexedAccount && a.CreditingMonths > 1:
			errs = append(errs, fmt.Errorf("%s: a %s account credits monthly", label(), a.Kind))
		case a.CreditingStart < 0 || (a.CreditingStart > 0 && a.CreditingStart >= a.CreditingMonths):
			errs = append(errs, fmt.Errorf("%s: crediting start %d must be in [0, crediting months)", label(), a.CreditingStart))
		}
		switch a.Kind {
		case FixedAccount, IndexedAccount, SeparateAccount:
			real++
			alloc += a.PremiumAllocation
			check(yamlx.Unit, " asset fee", a.AssetFee)
			if a.Shadow != nil {
				errs = append(errs, fmt.Errorf("%s: only a shadow account takes shadow charges", label()))
			}
		case CollateralAccount:
			collateral++
			if a.PremiumAllocation != 0 || a.AssetFee != 0 || a.Shadow != nil {
				errs = append(errs, fmt.Errorf("%s: a collateral account takes no premium, asset fee or shadow charges", label()))
			}
		case ShadowAccount:
			if a.Shadow == nil {
				errs = append(errs, fmt.Errorf("%s: a shadow account needs its shadow charges", label()))
			} else {
				check(yamlx.Unit, " premium load", a.Shadow.PremiumLoad)
				check(yamlx.Unit, " fee", a.Shadow.PctOfAV)
				check(yamlx.NonNegative, ": policy fee", a.Shadow.PolicyFee)
				if r := a.Shadow.NegativeRate; r != nil {
					check(yamlx.AboveMinusOne, ": negative balance rate", *r)
				}
				if c := a.Shadow.LoadSplit; c != nil {
					if err := c.Validate(); err != nil {
						errs = append(errs, fmt.Errorf("%s: premium load split at target: %w", label(), err))
					}
				}
			}
			if a.AssetFee != 0 {
				errs = append(errs, fmt.Errorf("%s: a shadow account's fees are its shadow charges, not an asset fee", label()))
			}
		default:
			errs = append(errs, yamlx.ChoiceError(label()+": kind", string(a.Kind), "fixed", "indexed", "shadow", "separate", "collateral"))
		}
		if c, ok := a.Crediting.(CreditingRate); ok {
			if err := c.Validate(); err != nil {
				errs = append(errs, fmt.Errorf("%s: crediting rate: %w", label(), err))
			}
		}
	}
	if collateral > 1 || (collateral > 0 && b.Loans == nil) {
		errs = append(errs, errors.New("a collateral account goes with policy loans (Loans), one at most"))
	}
	if real == 0 {
		errs = append(errs, errors.New("give at least one fixed, indexed or separate account"))
	} else if math.Abs(alloc-1) > 1e-9 {
		errs = append(errs, fmt.Errorf("premium allocations of the fixed, indexed and separate accounts sum to %v, not 1", alloc))
	}
	if g, ok := b.Guarantee.(ShadowAccountGuarantee); ok {
		found := false
		for _, a := range b.Accounts {
			found = found || (a.Name == g.Account && a.Kind == ShadowAccount)
		}
		if !found {
			errs = append(errs, fmt.Errorf("guarantee: no shadow account %q", g.Account))
		}
	}
	if d := b.Deficit; d != nil {
		if _, ok := b.Guarantee.(interface{ LostThisMonth() bool }); !ok {
			errs = append(errs, errors.New("a guarantee deficit goes with a monthly-tested guarantee (MultiGuarantee)"))
		}
		errs = yamlx.AppendErrs(errs,
			yamlx.AboveMinusOne("guarantee deficit: rate", d.Rate),
			yamlx.NonNegative("guarantee deficit: opening", d.Opening))
	}
	errs = yamlx.AppendErrs(errs,
		yamlx.Units("partial withdrawal", b.PartialWithdrawal),
		yamlx.Unit("M&E fee", b.MEFee),
		yamlx.Unit("rider fee", b.RiderFee),
		yamlx.NonNegative("policy fee", b.PolicyFee))
	for i, x := range b.COIPer1000.Rates {
		if yamlx.NonNegative("", x) != nil {
			errs = append(errs, yamlx.NonNegative(fmt.Sprintf("COI per 1,000 at age %d", b.COIPer1000.StartAge+i), x))
		}
	}
	if c := b.COITable; c != nil {
		if c.Table == nil {
			errs = append(errs, errors.New("COI table: give a table"))
		}
		if g := c.Guaranteed; g != nil && g.Table == nil {
			errs = append(errs, errors.New("guaranteed COI table: give a table"))
		}
		errs = yamlx.AppendErrs(errs, yamlx.NonNegative("COI table: scalar", c.Scalar))
		switch c.RateBasis {
		case "", assumptions.COIAnnualDividedBy12, assumptions.COIMonthlyPer1000, assumptions.COIAnnualConstantForce:
		default:
			errs = append(errs, yamlx.ChoiceError("COI rate basis", string(c.RateBasis), string(assumptions.COIAnnualDividedBy12), string(assumptions.COIMonthlyPer1000), string(assumptions.COIAnnualConstantForce)))
		}
	}
	for i, x := range b.Per1000FaceMonthly {
		if yamlx.NonNegative("", x) != nil {
			errs = append(errs, yamlx.NonNegative(fmt.Sprintf("charge per 1,000 of face in policy year %d", i+1), x))
		}
	}
	errs = yamlx.AppendErrs(errs, yamlx.NonNegativeInt("maturity age", b.MaturityAge))
	switch b.Per1000On {
	case "", assumptions.Per1000OnCurrentFace, assumptions.Per1000OnInitialFace, assumptions.Per1000OnGreaterOf:
	default:
		errs = append(errs, yamlx.ChoiceError("charge per 1,000 on", string(b.Per1000On), string(assumptions.Per1000OnCurrentFace), string(assumptions.Per1000OnInitialFace), string(assumptions.Per1000OnGreaterOf)))
	}
	errs = yamlx.AppendErrs(errs, yamlx.NonNegative("initial face", b.InitialFace))
	if c := b.TargetCommissions; c != nil {
		if err := c.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("target commissions: %w", err))
		}
	}
	errs = yamlx.AppendErrs(errs, yamlx.Unit("timing", b.Timing))
	if err := b.DeathBenefit.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("death benefit: %w", err))
	}
	if d := b.Default; d != nil {
		errs = yamlx.AppendErrs(errs, yamlx.NonNegativeInt("grace period months", d.GraceMonths))
	}
	switch b.NAROn {
	case "", assumptions.NAROnStartOfMonth, assumptions.NAROnAfterPremium, assumptions.NAROnAfterPremiumAndCharges:
	default:
		errs = append(errs, yamlx.ChoiceError("NAR on", string(b.NAROn), string(assumptions.NAROnStartOfMonth), string(assumptions.NAROnAfterPremium), string(assumptions.NAROnAfterPremiumAndCharges)))
	}
	switch b.PctOfAVOn {
	case "", assumptions.PctOfAVOnStartOfMonth, assumptions.PctOfAVOnAfterPremium, assumptions.PctOfAVOnAfterPremiumAndCOI:
	default:
		errs = append(errs, yamlx.ChoiceError("% of AV charge on", string(b.PctOfAVOn), string(assumptions.PctOfAVOnStartOfMonth), string(assumptions.PctOfAVOnAfterPremium), string(assumptions.PctOfAVOnAfterPremiumAndCOI)))
	}
	return errors.Join(errs...)
}

// AccountValueContract is a model point with accounts.
type AccountValueContract struct {
	ModelPoint
	// AccountValues is each account's value per policy at the projection
	// start, by account name; an account left out starts at 0.
	AccountValues map[string]float64
	DBOption      DeathBenefitOption // level, increasing or return_of_premium
	// PremiumsPaid is the premiums paid per policy before the projection
	// start, less partial withdrawals, which the return of premium option
	// pays on top of the face. nil rebuilds it from the model point's
	// premiums since issue, with no withdrawals. runAV sets it from the
	// record's premiums_paid (ModelPoint.PremiumsPaid), withdrawals before
	// the start taken as none.
	PremiumsPaid *float64
	// GMDBBase is the GMDB benefit base per policy at the projection start.
	// nil rebuilds it from the premiums since issue, rolled up, with no
	// withdrawals or ratchets.
	GMDBBase *float64
}

// AccountFlows is one account's monthly roll-forward, for all policies of
// the model point:
//
//	AVEnd = AVStart + Premiums − FrontEndLoads + Bonuses + Interest
//	        − PartialWithdrawals − Fees − COI
//	        − DeathAV − SurrenderAV − AnnuitizationAV − MaturityAV − LapseAV
//	        + Transfers − DeficitRepaid
type AccountFlows struct {
	Name string
	Kind AccountKind // "" for the policy total
	// CreditedRate is the annual rate for an account credited monthly; for
	// one credited on crediting anniversaries, the term rate in the month it
	// is credited and 0 in other months. The policy total leaves it 0.
	CreditedRate []float64
	// declared is the declared rate of the guarantee period in progress in
	// each projection month, and at the end of the last (one more entry),
	// for an account credited at a declared rate (CreditingRate); nil for
	// any other. A market value adjustment compares it with the market rate
	// (MarketValueAdjusted).
	declared []float64

	AVStart  []float64
	Premiums []float64 // gross: what the company receives
	// FrontEndLoads are kept from the premiums, and Bonuses credited on
	// them (premium.go); a shadow account's premium load is in its Fees.
	FrontEndLoads []float64
	Bonuses       []float64
	Interest      []float64
	// AVBonus is the part of Interest the account value bonus adds
	// (AccountValueBasis.AVBonus; 0 without one).
	AVBonus            []float64
	PartialWithdrawals []float64
	Fees               []float64 // asset fees, the account's share of policy fees, and a shadow account's charges
	COI                []float64
	DeathAV            []float64 // account value released on death
	SurrenderAV        []float64 // account value released on surrender
	AnnuitizationAV    []float64 // account value moved to payout annuities
	MaturityAV         []float64 // account value paid on maturity
	// LapseAV is what a shadow account held when its contract lapsed with an
	// exhausted account value; it is notional, so nothing is paid. The fixed,
	// indexed and separate accounts are 0 then.
	LapseAV   []float64
	Transfers []float64 // in from rebalancing (0 with no Rebalancer), less any ISWL conversion (Conversion)
	// DeficitRepaid is what the account pays toward a guarantee deficit
	// (AccountValueBasis.Deficit): from its share of the premiums, and when
	// the last guarantee is lost.
	DeficitRepaid []float64
	AVEnd         []float64
	// AVAtTiming is the value per policy at τ, after the month's deductions:
	// what each death, surrender or annuitization takes. Unlike the other
	// flows it is per policy, not for all policies.
	AVAtTiming []float64
	// AVAtEnd is the value per policy at the month-end, of the policies
	// staying (AVEnd ÷ them; 0 when none stay): what the cash value at the
	// month-end is valued on. Per policy, as AVAtTiming.
	AVAtEnd []float64
}

// accountTotalCols are AccountFlows' monthly amounts: what addTo adds into the policy total. CreditedRate, a rate, is not added up (the total leaves it 0); accountCols has it too.
var accountTotalCols = colSet[AccountFlows]{
	{"AVStart", func(a *AccountFlows) *[]float64 { return &a.AVStart }, nil},
	{"Premiums", func(a *AccountFlows) *[]float64 { return &a.Premiums }, nil},
	{"FrontEndLoads", func(a *AccountFlows) *[]float64 { return &a.FrontEndLoads }, nil},
	{"Bonuses", func(a *AccountFlows) *[]float64 { return &a.Bonuses }, nil},
	{"Interest", func(a *AccountFlows) *[]float64 { return &a.Interest }, nil},
	{"AVBonus", func(a *AccountFlows) *[]float64 { return &a.AVBonus }, nil},
	{"PartialWithdrawals", func(a *AccountFlows) *[]float64 { return &a.PartialWithdrawals }, nil},
	{"Fees", func(a *AccountFlows) *[]float64 { return &a.Fees }, nil},
	{"COI", func(a *AccountFlows) *[]float64 { return &a.COI }, nil},
	{"DeathAV", func(a *AccountFlows) *[]float64 { return &a.DeathAV }, nil},
	{"SurrenderAV", func(a *AccountFlows) *[]float64 { return &a.SurrenderAV }, nil},
	{"AnnuitizationAV", func(a *AccountFlows) *[]float64 { return &a.AnnuitizationAV }, nil},
	{"MaturityAV", func(a *AccountFlows) *[]float64 { return &a.MaturityAV }, nil},
	{"LapseAV", func(a *AccountFlows) *[]float64 { return &a.LapseAV }, nil},
	{"Transfers", func(a *AccountFlows) *[]float64 { return &a.Transfers }, nil},
	{"DeficitRepaid", func(a *AccountFlows) *[]float64 { return &a.DeficitRepaid }, nil},
	{"AVEnd", func(a *AccountFlows) *[]float64 { return &a.AVEnd }, nil},
	{"AVAtTiming", func(a *AccountFlows) *[]float64 { return &a.AVAtTiming }, nil},
	{"AVAtEnd", func(a *AccountFlows) *[]float64 { return &a.AVAtEnd }, nil},
}

// accountCols are every monthly column of AccountFlows.
var accountCols = append(colSet[AccountFlows]{
	{"CreditedRate", func(a *AccountFlows) *[]float64 { return &a.CreditedRate }, nil},
}, accountTotalCols...)

func newAccountFlows(name string, kind AccountKind, n int) AccountFlows {
	a := AccountFlows{Name: name, Kind: kind}
	accountCols.allocBlock(&a, n) // one allocation an account
	return a
}

// addTo adds month t of a into the policy total: every amount
// (accountTotalCols), but not CreditedRate, a rate, which the total leaves
// 0.
func (a *AccountFlows) addTo(tot *AccountFlows, t int) {
	accountTotalCols.addAt(tot, a, t)
}

// AccountValueFlows holds one value per projection month, for all policies
// of the model point.
type AccountValueFlows struct {
	PolicyYear []int
	InForce    []float64 // start of month
	Deaths     []float64
	Surrenders []float64 // policies surrendering
	// The mortality and surrender rates used, from the mortality and lapse
	// modules: the table rate and improvement factor, the annual q, the base
	// surrender rate for the policy year and the annual rate (after scalars
	// and additives), and the monthly rates.
	QxTable, ImproveFactor, QxAnnual, QxMonthly []float64
	WxBase, WxAnnual, WxMonthly                 []float64
	Annuitizations                              []float64 // policies annuitizing
	ZeroAVLapses                                []float64 // policies lapsing with an exhausted account value
	// DefaultLapses are the zero-AV lapses before policy loans turn those
	// with a balance into surrenders (loanStep.exits): ZeroAVLapses without
	// loans. A secondary guarantee's guarantee_lapses read them (sgFlows).
	DefaultLapses []float64
	Maturities    []float64 // policies maturing

	// Accounts holds each account's roll-forward, in basis order (shadow
	// accounts included). Total is the policy's account value: the sum of
	// the fixed, indexed and separate accounts. With only one of those and
	// no shadow accounts, Total shares that account's arrays (but for
	// CreditedRate, which it leaves 0), so read it, do not change it.
	Accounts []AccountFlows
	Total    AccountFlows
	oneAcct  bool // Total shares Accounts[0]'s arrays

	Face            []float64 // per policy, start of month
	NetAmountAtRisk []float64 // per policy, start of month
	// PolicyFees and Per1000Charges are the parts of the policy's Fees that
	// are the per-policy fee and the charge per 1,000 of face.
	PolicyFees     []float64
	Per1000Charges []float64
	// With guaranteed maximum charges (AccountValueBasis.ChargeCaps; 0
	// without): what each maximum would have charged on the month's bases,
	// all policies (the COI, the policy fees, the charges per 1,000, the %
	// of account value charge and the front-end loads), and the policies in
	// force at the start of the month with a charge cut to its maximum
	// (capStep, ulcaps.go).
	COIMax, PolicyFeesMax, Per1000Max, MEFeesMax, FrontEndLoadsMax, CappedInForce []float64
	DeathBenefit                                                                  []float64 // per policy, at τ
	// DeathBenefitBOM is the death benefit per policy at the start of the
	// month, before its premium and withdrawal (the YRT net amount at
	// risk's, reinsurance.go).
	DeathBenefitBOM []float64
	// CorridorBinding is 1 when the corridor sets the death benefit at τ (the
	// corridor × av(τ) is above the option's death benefit), and 0 otherwise.
	CorridorBinding []float64
	// Policy loans, all policies (0 with no LoanModel): the balance at the
	// start of the month, new loans and repayments at τ, the interest
	// charged on the balance and credited on the collateral over the month,
	// the balance settled by the policies leaving at τ (LoanNetting), the
	// policies lapsing overloaned (inside Surrenders), and the balance at
	// the month-end.
	NewLoans, LoanRepayments, LoanInterestCharged, LoanInterestCredited, LoanBalance []float64
	LoanBalanceBOM, LoanNetting, OverloanLapses                                      []float64
	GMDBBase                                                                         []float64 // per policy, at τ (0 with no GMDB)
	DeathBenefits                                                                    []float64 // paid: account value plus any amount at risk
	// GMDBClaims is the part of DeathBenefits the GMDB adds above the
	// option's death benefit.
	GMDBClaims []float64
	// In the months a guarantee keeps the contracts in force with an
	// exhausted account value: GuaranteeCost is the fees and COI that could
	// not be deducted (the deduction less what the account value covered),
	// all policies in force at the start of the month, and GuaranteeCostCOI
	// its COI part; GuaranteedZeroAV is the policies staying in force then.
	// 0 in every other month.
	GuaranteeCost, GuaranteeCostCOI, GuaranteedZeroAV []float64
	// With a Default rule (0 without): the policies in grace at the
	// month-end, and their arrears (all policies).
	GraceInForce, GraceArrears []float64
	// With a guarantee deficit (AccountValueBasis.Deficit; 0 without): the
	// deficit per policy at τ, after the month's repayment and the charges
	// added to it; per policy at the month-end, of the policies staying
	// (DeficitAtEnd), and for all of them (DeficitEOM); and what was repaid
	// (from premiums, and paid off when the last guarantee is lost).
	Deficit, DeficitAtEnd, DeficitEOM, DeficitRepaid []float64
	// Commissions and expenses the company pays (expenses.go), all at τ.
	ExpenseFlows
	Discount []float64 // v^((t+τ)/12)

	faces []float64 // working space: the face pattern, without withdrawals
	// written is the feature column groups the last policy projected into
	// these arrays wrote (avGroups): the written-set flags.
	written avGroup
	steps   *avSteps // working space: the feature steps, reused
}

// avSteps holds the account value loop's feature steps for one policy.
// Reused per buffer (so per worker); each field is nil when its feature is
// off for this policy. Built once per policy by avSteps.set from the basis
// (one if per feature, in the loop's code order; which products may have
// which feature stays in the feature table, products.go). Each step's
// methods do nothing (or return their input unchanged, exactly) on a nil
// step, so the loop calls them unconditionally, at the places the
// feature acts.
type avSteps struct {
	loans      *loanStep          // the collateral account, the loan at τ, overloan, netting (loans.go)
	pool       *poolStep          // a GLWB cell's pool: the starters moving between the pools (glwbpools.go)
	glwb       *glwbStep          // a living benefit rider: the LivingBenefit hook (livingbenefit.go)
	shadow     *shadowStep        // shadow accounts (ulsg.go)
	guarantee  *guaranteeStep     // a guarantee at a zero account value: MonthlyGuarantee, keptShare, its cost (ulsg.go)
	deficit    *deficitStep       // a guarantee deficit (ulsg.go)
	grace      *graceStep         // default and grace (ul.go); nil: an exhausted account value lapses that month
	bonus      *bonusStep         // the account value bonus (ul.go)
	ul         *ulStep            // the charge bases and maturity, chosen once (ul.go); never nil
	dynamic    *dynamicLapse      // dynamic lapse, from the lapse module (below)
	rebalance  *rebalanceStep     // the Rebalancer between the real accounts (iul.go)
	conversion *conversionStep    // the ISWL conversion (iswl.go)
	caps       *capStep           // guaranteed maximum charges (ulcaps.go)
	pwCap      *withdrawalCapStep // partial withdrawals at most the cash value (withdrawalcap.go)
	// rateClamped is set when the floor or ceiling moved an input rate set
	// at the projection start (CreditingContext.Clamped), for the run's
	// warning (AccountValueResult.RateClamped).
	rateClamped bool

	store struct { // the steps themselves, pointed at when on
		loans      loanStep
		pool       poolStep
		glwb       glwbStep
		shadow     shadowStep
		guarantee  guaranteeStep
		deficit    deficitStep
		grace      graceStep
		bonus      bonusStep
		ul         ulStep
		dynamic    dynamicLapse
		rebalance  rebalanceStep
		conversion conversionStep
		caps       capStep
		pwCap      withdrawalCapStep
		// expense holds the items' inflation indexes not the line's, their
		// steps and their columns (expenseBasis.start).
		expense expenseStore
	}
}

// dynamicLapse is dynamic lapse (the lapse module's DynamicLapse) in the
// account value month loop: each month's surrender rate from the declared
// (credited) rate of the fixed accounts and the market rate. With more
// than one fixed account (an FIA's or IUL's fixed strategies) the declared
// rate is their average weighted by their values at the start of the
// month (by their premium allocations while those are all 0, equally when
// those are too), taken in name order, so the result does not depend on
// the order the record lists them in. Nil without: lapse then takes the
// schedule's rate.
type dynamicLapse struct {
	fixed    []int // the fixed accounts, indexes into the month loop's accounts, by name
	market   []float64
	credited float64 // the month's declared rate, set by lapse
}

// newDynamicLapse is dynamic lapse on the fixed accounts of accts against
// the market rates; nil without fixed accounts.
func newDynamicLapse(fixed []int, market []float64, accts []accountState) dynamicLapse {
	slices.SortFunc(fixed, func(a, b int) int { return strings.Compare(accts[a].acct.Name, accts[b].acct.Name) })
	return dynamicLapse{fixed: fixed, market: market}
}

// rate is the declared rate in projection month t: the one fixed
// account's, or the fixed accounts' weighted average.
func (d *dynamicLapse) rate(t int, accts []accountState) float64 {
	if len(d.fixed) == 1 {
		return accts[d.fixed[0]].rates[t]
	}
	for _, weight := range [...]func(s *accountState) float64{
		func(s *accountState) float64 { return math.Max(s.av, 0) },
		func(s *accountState) float64 { return s.acct.PremiumAllocation },
	} {
		var sum, w float64
		for _, k := range d.fixed {
			s := &accts[k]
			x := weight(s)
			sum, w = sum+x*s.rates[t], w+x
		}
		if w > 0 {
			return sum / w
		}
	}
	sum := 0.0
	for _, k := range d.fixed {
		sum += accts[k].rates[t]
	}
	return sum / float64(len(d.fixed))
}

// lapse is the month's annual and monthly surrender rates in projection
// month t (policy month dur), on the accounts at the start of the month.
func (d *dynamicLapse) lapse(ls *assumptions.LapseSchedule, t, dur int, accts []accountState) (assumptions.LapseRate, float64) {
	if d == nil {
		return ls.Month(dur)
	}
	d.credited = d.rate(t, accts)
	return ls.Dynamic(dur, d.credited, d.market[t])
}

// written is the feature groups of AccountValueFlows the policy's steps
// write: a step owns its group.
func (st *avSteps) written() avGroup {
	var g avGroup
	if st.loans != nil {
		g |= avLoans
	}
	if st.guarantee != nil {
		g |= avGuarantee
	}
	if st.deficit != nil {
		g |= avDeficit
	}
	if st.grace != nil {
		g |= avGrace
	}
	if st.bonus != nil {
		g |= avBonus
	}
	if st.caps != nil {
		g |= avCaps
	}
	return g
}

// coiAt is the COI per policy for the month on a net amount at risk, from
// a scale of rates per 1,000 by attained age (the policy's id for an error).
func coiAt(id string, scale RatesByAge, nar float64, attained int) (float64, error) {
	if nar <= 0 {
		return 0, nil
	}
	if notFinite(nar) {
		return 0, notFiniteOperand("net_amount_at_risk", nar, -1, 0) // an overflow, not the table: the month loop names the month (atMonth)
	}
	r, ok := scale.Rate(attained)
	if !ok {
		return 0, fmt.Errorf("%s: no COI rate at attained age %d", id, attained)
	}
	return nar * r / 1000 / 12, nil
}

// contractTableLastAge bounds the attained ages that contract value and
// charge tables must cover. It preserves their tabulated-age coverage
// when a held mortality column keeps the policy alive beyond that age.
// No mortality table means no limit.
func contractTableLastAge(pb *assumptions.PolicyBasis, issueAge int) int {
	if pb.Mortality.Table == nil {
		return math.MaxInt
	}
	return min(pb.Mortality.LastAttainableAge(issueAge), pb.Mortality.Table.LastAge())
}

// accountEnd is an account's value at the month-end: as credited, or, for
// a real account of a contract staying in force, as the rebalancer and the
// conversion left it (ends).
func (st *avSteps) accountEnd(s *accountState, ends []float64, stay float64) float64 {
	if s.pos >= 0 && (st.rebalance != nil || st.conversion != nil) && stay > 0 {
		return ends[s.pos]
	}
	return s.end
}

// set readies the steps for a policy on basis b with accounts accts.
func (st *avSteps) set(b *AccountValueBasis, pb *assumptions.PolicyBasis, mp *ModelPoint, accts []accountState, collIdx, matureAt int) {
	st.caps = nil
	if b.ChargeCaps != nil {
		st.store.caps.start(b.ChargeCaps, mp)
		st.caps = &st.store.caps
	}
	st.store.ul.start(b, mp.ID, mp.IssueAge, matureAt, st.caps)
	st.ul = &st.store.ul
	st.loans = nil
	if b.Loans != nil {
		st.store.loans.start(b.Loans, accts, collIdx, b.contractTiming(), b.Timing, mp.Loans.Balance)
		st.loans = &st.store.loans
	}
	st.glwb = nil
	if b.LivingBenefit != nil {
		st.store.glwb.start(b.LivingBenefit)
		st.glwb = &st.store.glwb
	}
	st.pool = nil
	if b.glwbPool != nil {
		st.store.pool = poolStep{pool: b.glwbPool, rider: b.LivingBenefit.(*GLWB)}
		st.pool = &st.store.pool
	}
	st.shadow = nil
	for k := range accts {
		if accts[k].shadow {
			st.store.shadow.start(contractTableLastAge(pb, mp.IssueAge))
			st.shadow = &st.store.shadow
			break
		}
	}
	st.guarantee = nil
	if b.Guarantee != nil || b.LivingBenefit != nil {
		st.store.guarantee.start(b, st.shadow.states())
		st.guarantee = &st.store.guarantee
	}
	st.deficit = nil
	if b.Deficit != nil {
		st.store.deficit.start(b.Deficit, b.Guarantee, b.contractTiming())
		st.deficit = &st.store.deficit
	}
	st.grace = nil
	if b.Default != nil {
		st.store.grace.start(b.Default, mp.UniversalLife.Grace)
		st.grace = &st.store.grace
	}
	st.bonus = nil
	if len(b.AVBonus) > 0 {
		st.store.bonus = bonusStep{rates: b.AVBonus, index: b.AVBonusIndex}
		st.bonus = &st.store.bonus
	}
	st.rebalance = nil
	if b.Rebalancer != nil {
		st.store.rebalance = rebalanceStep{r: b.Rebalancer, month: st.store.rebalance.month[:0]}
		st.rebalance = &st.store.rebalance
	}
	st.conversion = nil
	if b.Conversion != nil {
		st.store.conversion.start(b.Conversion)
		st.conversion = &st.store.conversion
	}
	st.pwCap = nil
	if b.withdrawalCap != nil {
		st.store.pwCap = withdrawalCapStep{c: b.withdrawalCap}
		st.pwCap = &st.store.pwCap
	}
}

// avGroup is a group of AccountValueFlows' columns that only one in-month
// feature writes, a bit in AccountValueFlows.written. A policy without the
// feature leaves its columns +0: accountValueFlows clears them when the
// buffer passes from a policy with it to one without.
type avGroup uint8

const (
	avLoans     avGroup = 1 << iota // policy loans
	avGuarantee                     // a guarantee or living benefit keeping contracts in force at a zero account value
	avDeficit                       // a guarantee deficit (also each account's DeficitRepaid)
	avGrace                         // a default rule (grace)
	avBonus                         // an account value bonus (each account's AVBonus)
	avCaps                          // guaranteed maximum charges
)

// avGroupCols are each avGroup's columns of AccountValueFlows, and of each
// account (accountGroupCols).
var avGroupCols = [...]struct {
	group avGroup
	cols  colSet[AccountValueFlows]
}{
	{avLoans, colSet[AccountValueFlows]{
		{"NewLoans", func(a *AccountValueFlows) *[]float64 { return &a.NewLoans }, nil},
		{"LoanRepayments", func(a *AccountValueFlows) *[]float64 { return &a.LoanRepayments }, nil},
		{"LoanInterestCharged", func(a *AccountValueFlows) *[]float64 { return &a.LoanInterestCharged }, nil},
		{"LoanInterestCredited", func(a *AccountValueFlows) *[]float64 { return &a.LoanInterestCredited }, nil},
		{"LoanBalance", func(a *AccountValueFlows) *[]float64 { return &a.LoanBalance }, nil},
		{"LoanBalanceBOM", func(a *AccountValueFlows) *[]float64 { return &a.LoanBalanceBOM }, nil},
		{"LoanNetting", func(a *AccountValueFlows) *[]float64 { return &a.LoanNetting }, nil},
		{"OverloanLapses", func(a *AccountValueFlows) *[]float64 { return &a.OverloanLapses }, nil},
	}},
	{avGuarantee, colSet[AccountValueFlows]{
		{"GuaranteeCost", func(a *AccountValueFlows) *[]float64 { return &a.GuaranteeCost }, nil},
		{"GuaranteeCostCOI", func(a *AccountValueFlows) *[]float64 { return &a.GuaranteeCostCOI }, nil},
		{"GuaranteedZeroAV", func(a *AccountValueFlows) *[]float64 { return &a.GuaranteedZeroAV }, nil},
	}},
	{avDeficit, colSet[AccountValueFlows]{
		{"Deficit", func(a *AccountValueFlows) *[]float64 { return &a.Deficit }, nil},
		{"DeficitAtEnd", func(a *AccountValueFlows) *[]float64 { return &a.DeficitAtEnd }, nil},
		{"DeficitEOM", func(a *AccountValueFlows) *[]float64 { return &a.DeficitEOM }, nil},
		{"DeficitRepaid", func(a *AccountValueFlows) *[]float64 { return &a.DeficitRepaid }, nil},
	}},
	{avGrace, colSet[AccountValueFlows]{
		{"GraceInForce", func(a *AccountValueFlows) *[]float64 { return &a.GraceInForce }, nil},
		{"GraceArrears", func(a *AccountValueFlows) *[]float64 { return &a.GraceArrears }, nil},
	}},
	{avCaps, colSet[AccountValueFlows]{
		{"COIMax", func(a *AccountValueFlows) *[]float64 { return &a.COIMax }, nil},
		{"PolicyFeesMax", func(a *AccountValueFlows) *[]float64 { return &a.PolicyFeesMax }, nil},
		{"Per1000Max", func(a *AccountValueFlows) *[]float64 { return &a.Per1000Max }, nil},
		{"MEFeesMax", func(a *AccountValueFlows) *[]float64 { return &a.MEFeesMax }, nil},
		{"FrontEndLoadsMax", func(a *AccountValueFlows) *[]float64 { return &a.FrontEndLoadsMax }, nil},
		{"CappedInForce", func(a *AccountValueFlows) *[]float64 { return &a.CappedInForce }, nil},
	}},
}

// accountGroupCols are each account's columns that only one feature writes.
var accountGroupCols = [...]struct {
	group avGroup
	cols  colSet[AccountFlows]
}{
	{avDeficit, colSet[AccountFlows]{{"DeficitRepaid", func(a *AccountFlows) *[]float64 { return &a.DeficitRepaid }, nil}}},
	{avBonus, colSet[AccountFlows]{{"AVBonus", func(a *AccountFlows) *[]float64 { return &a.AVBonus }, nil}}},
}

// fillUnwritten sets, in verify mode (SetVerifyWrittenSets), every column
// the month loop writes in every month to NaN: every column but the
// feature groups' and the policy total (added up). checkFilled then finds
// any month left unwritten.
func (f *AccountValueFlows) fillUnwritten() {
	for _, c := range f.monthlyCols() {
		fillNaN(c.xs)
	}
}

// checkFilled reports a column of fillUnwritten's left NaN.
func (f *AccountValueFlows) checkFilled() error {
	for _, c := range f.monthlyCols() {
		if t := firstNaN(c.xs); t >= 0 {
			return fmt.Errorf("account value column %s is not written in month %d", c.name, t)
		}
	}
	return nil
}

// monthlyCols are the float columns the account value month loop writes in
// every month: AccountValueFlows' and each account's, but the feature
// groups' (written only with the feature) and the policy total's.
func (f *AccountValueFlows) monthlyCols() []namedCol {
	var out []namedCol
	for _, c := range avBaseCols {
		if c.ops != nil {
			if x, ok := c.ops.field(f).(*ExpenseFlows); ok {
				for _, ec := range expenseCols {
					out = append(out, namedCol{c.name + "." + ec.name, *ec.get(x)})
				}
			}
			continue
		}
		out = append(out, namedCol{c.name, *c.get(f)})
	}
	for k := range f.Accounts {
		a := &f.Accounts[k]
		inAcct := map[*[]float64]bool{}
		for _, g := range accountGroupCols {
			for _, c := range g.cols {
				inAcct[c.get(a)] = true
			}
		}
		for _, c := range accountCols {
			if !inAcct[c.get(a)] {
				out = append(out, namedCol{a.Name + "." + c.name, *c.get(a)})
			}
		}
	}
	return out
}

// clearGroups zeroes the columns of groups g, the policy total's too.
func (f *AccountValueFlows) clearGroups(g avGroup) {
	for i := range avGroupCols {
		if c := &avGroupCols[i]; g&c.group != 0 {
			c.cols.clear(f)
		}
	}
	for i := range accountGroupCols {
		if c := &accountGroupCols[i]; g&c.group != 0 {
			for k := range f.Accounts {
				c.cols.clear(&f.Accounts[k])
			}
			c.cols.clear(&f.Total)
		}
	}
}

// staying is the policies staying in force at the end of month t: those in
// force at its start less the deaths, surrenders, annuitizations, zero-AV
// lapses and maturities, subtracted one at a time in that order. Every
// account value wrapper reads it. A product without one of the exits has
// it at +0 throughout (no annuitization decrement for UL, IUL and ISWL, no
// maturity age for FDA, FIA and ISWL; TestStayingLeftOutExits), and
// x − (+0) == x exactly, so it is the same number as the shorter
// subtractions each wrapper had before.
func (f *AccountValueFlows) staying(t int) float64 {
	return f.InForce[t] - f.Deaths[t] - f.Surrenders[t] - f.Annuitizations[t] - f.ZeroAVLapses[t] - f.Maturities[t]
}

// avBaseCols are the AccountValueFlows columns the month loop writes in
// every month (monthlyCols): all of avFlowCols but the feature groups'.
var avBaseCols = colSet[AccountValueFlows]{
	{"InForce", func(a *AccountValueFlows) *[]float64 { return &a.InForce }, nil},
	{"Deaths", func(a *AccountValueFlows) *[]float64 { return &a.Deaths }, nil},
	{"Surrenders", func(a *AccountValueFlows) *[]float64 { return &a.Surrenders }, nil},
	{"QxTable", func(a *AccountValueFlows) *[]float64 { return &a.QxTable }, nil},
	{"ImproveFactor", func(a *AccountValueFlows) *[]float64 { return &a.ImproveFactor }, nil},
	{"QxAnnual", func(a *AccountValueFlows) *[]float64 { return &a.QxAnnual }, nil},
	{"QxMonthly", func(a *AccountValueFlows) *[]float64 { return &a.QxMonthly }, nil},
	{"WxBase", func(a *AccountValueFlows) *[]float64 { return &a.WxBase }, nil},
	{"WxAnnual", func(a *AccountValueFlows) *[]float64 { return &a.WxAnnual }, nil},
	{"WxMonthly", func(a *AccountValueFlows) *[]float64 { return &a.WxMonthly }, nil},
	{"Annuitizations", func(a *AccountValueFlows) *[]float64 { return &a.Annuitizations }, nil},
	{"ZeroAVLapses", func(a *AccountValueFlows) *[]float64 { return &a.ZeroAVLapses }, nil},
	{"DefaultLapses", func(a *AccountValueFlows) *[]float64 { return &a.DefaultLapses }, nil},
	{"Maturities", func(a *AccountValueFlows) *[]float64 { return &a.Maturities }, nil},
	{"Face", func(a *AccountValueFlows) *[]float64 { return &a.Face }, nil},
	{"NetAmountAtRisk", func(a *AccountValueFlows) *[]float64 { return &a.NetAmountAtRisk }, nil},
	{"PolicyFees", func(a *AccountValueFlows) *[]float64 { return &a.PolicyFees }, nil},
	{"Per1000Charges", func(a *AccountValueFlows) *[]float64 { return &a.Per1000Charges }, nil},
	{"DeathBenefit", func(a *AccountValueFlows) *[]float64 { return &a.DeathBenefit }, nil},
	{"DeathBenefitBOM", func(a *AccountValueFlows) *[]float64 { return &a.DeathBenefitBOM }, nil},
	{"CorridorBinding", func(a *AccountValueFlows) *[]float64 { return &a.CorridorBinding }, nil},
	{"GMDBBase", func(a *AccountValueFlows) *[]float64 { return &a.GMDBBase }, nil},
	{"DeathBenefits", func(a *AccountValueFlows) *[]float64 { return &a.DeathBenefits }, nil},
	{"GMDBClaims", func(a *AccountValueFlows) *[]float64 { return &a.GMDBClaims }, nil},
	{"Discount", func(a *AccountValueFlows) *[]float64 { return &a.Discount }, nil},
	embed("ExpenseFlows", func(a *AccountValueFlows) *ExpenseFlows { return &a.ExpenseFlows }, expenseCols),
	sliceCol("PolicyYear", func(a *AccountValueFlows) *[]int { return &a.PolicyYear }),
}

// avFlowCols are AccountValueFlows' monthly columns, but the accounts' and
// the total's (accountCols): the base columns, then each feature group's.
var avFlowCols = func() colSet[AccountValueFlows] {
	all := slices.Clone(avBaseCols)
	for _, g := range avGroupCols {
		all = append(all, g.cols...)
	}
	return all
}()

// accountValueFlows returns the arrays a projection writes: buf's, reused,
// when buf is sized for the engine and has the basis' accounts, or else new
// ones (kept in buf when there is one). Every month of every array is
// written, except the total's, which is added up and so is cleared here.
func (e *Engine) accountValueFlows(b *AccountValueBasis, buf *AccountValueFlows) AccountValueFlows {
	// One account and no shadow accounts: the total is that account, so it
	// shares its arrays rather than adding it up month by month.
	oneAcct := len(b.Accounts) == 1 && b.Accounts[0].Kind != ShadowAccount
	if buf != nil && len(buf.InForce) == e.n && len(buf.Accounts) == len(b.Accounts) && buf.oneAcct == oneAcct {
		for k := range buf.Accounts {
			buf.Accounts[k].Name, buf.Accounts[k].Kind = b.Accounts[k].Name, b.Accounts[k].Kind
		}
		if !oneAcct {
			accountCols.clear(&buf.Total)
		}
		if buf.steps == nil {
			buf.steps = &avSteps{}
		}
		return *buf
	}
	cf := AccountValueFlows{Total: newAccountFlows("total", "", e.n), faces: make([]float64, e.n+1), steps: &avSteps{}}
	avFlowCols.allocBlock(&cf, e.n)
	for k := range b.Accounts {
		cf.Accounts = append(cf.Accounts, newAccountFlows(b.Accounts[k].Name, b.Accounts[k].Kind, e.n))
	}
	if oneAcct {
		cr := cf.Total.CreditedRate
		cf.Total = cf.Accounts[0]
		cf.Total.Name, cf.Total.Kind, cf.Total.CreditedRate, cf.oneAcct = "total", "", cr, true
	}
	if buf != nil {
		*buf = cf
	}
	return cf
}

// Account returns the named account's flows.
func (f *AccountValueFlows) Account(name string) (*AccountFlows, bool) {
	for i := range f.Accounts {
		if f.Accounts[i].Name == name {
			return &f.Accounts[i], true
		}
	}
	return nil, false
}

// AccountValuePVs are discounted to the projection start, for the policy's
// account value (shadow accounts excluded).
type AccountValuePVs struct {
	Premiums, PartialWithdrawals, DeathBenefits, SurrenderAV, Annuitizations float64
	Maturities                                                               float64
	Fees, COI, GMDBClaims                                                    float64
	Expenses, Commissions                                                    float64 // the company's, at τ
	CommissionChargebacks                                                    float64 // at τ (expenses.go)
}

// AccountValueResult is the projection of one account value contract.
type AccountValueResult struct {
	Contract   AccountValueContract // as projected, with DurationMonths filled in
	Flows      AccountValueFlows
	PV         AccountValuePVs
	EndInForce float64
	EndAV      float64 // the policy's account value after the last month
	// EarlyNCVLapses is the policies lapsed by the net cash value trigger
	// (DefaultRule.SurrenderCharge) in their first 12 policy months with an
	// account value above 0 (graceStep); 0 without the trigger.
	EarlyNCVLapses float64
	// Capped is the charges cut to their guaranteed maximums (capStep), for
	// the run's warning; nil when none were.
	Capped *CapTally
	// RateClamped: the floor or ceiling moved an input crediting rate set at
	// the projection start (CreditingContext.Clamped), for the run's warning.
	RateClamped bool
}

// accountState is one account's per-policy working values.
type accountState struct {
	acct                      *Account
	shadow                    bool
	collateral                bool      // a CollateralAccount (policy loans)
	loanIn                    float64   // per policy: the new loan and the sweep moved into it at τ (negative: out of it)
	pos                       int       // index among the real accounts (for the rebalancer), or -1
	rates                     []float64 // by projection month, from the account's Crediting
	rate                      float64   // annual rate, or the term rate for anniversary crediting
	term                      int       // crediting months; 1 = monthly
	start                     int       // a policy month a term starts at (CreditingStart)
	credit                    float64   // per policy: anniversary credit this month
	matCredit                 float64   // per policy: the anniversary credit paid to the policies maturing at τ this month
	av                        float64   // per policy, start of month
	iMonth, growTo, growAfter float64
	// gap grows a real account's value from the contract's steps to the
	// exits (ContractAtMonthiversary); 1 otherwise.
	gap float64
	// With an account value bonus: the month's bonus rate (annual), and the
	// account's own monthly rate and growth from τ without it.
	bonus, ownMonth, ownAfter  float64
	pre, avTau, end            float64 // per policy: at τ before policy deductions; at τ; month-end
	in                         float64 // per policy: the premium reaching the account at τ (net of load, bonus and deficit repayment)
	prem, fees, coi, pw, share float64 // per policy
	repaid                     float64 // per policy: paid toward a guarantee deficit this month
	matRepaid                  float64 // per maturing policy: paid toward a guarantee deficit at maturity this month
	// A shadow account's premium load split at target (nil for none), and,
	// with a negative balance rate, that rate's growth factors to and from τ.
	split           *targetSplit
	negTo, negAfter float64
}

// creditsAt reports whether an account credited on crediting anniversaries
// has one at the end of policy month dur.
func (s *accountState) creditsAt(dur int) bool { return mod(dur+1-s.start, s.term) == 0 }

// ProjectAccountValue projects an account value contract. Mortality and
// surrender rates come from the engine's liability basis (mortality and
// lapse_by_policy_year, with their scalars and additives); the account
// assumptions from b.
func (e *Engine) ProjectAccountValue(c AccountValueContract, b AccountValueBasis) (AccountValueResult, error) {
	return e.projectAccountValue(c, b, nil, nil, nil)
}

// projectAccountValue is ProjectAccountValue writing into buf's arrays (see
// accountValueFlows); the result shares them, so it is valid only until buf
// is used again. buf may be nil. With out, a cleared CashFlows sized for the
// engine, it also writes the columns of out that every account value product
// shares (see copyShared); the product's projection writes the rest.
//
// pb is the policy's basis when the caller has prepared the model point
// and resolved it (every product's projection, through runAV); nil
// prepares and resolves it here (ProjectAccountValue).
func (e *Engine) projectAccountValue(c AccountValueContract, b AccountValueBasis, pb *assumptions.PolicyBasis, buf *AccountValueFlows, out *CashFlows) (AccountValueResult, error) {
	mp := &c.ModelPoint
	if pb == nil {
		if err := e.prepare(mp); err != nil {
			return AccountValueResult{}, err
		}
	}
	if err := b.Validate(); err != nil {
		return AccountValueResult{}, fmt.Errorf("%s: account value basis: %w", mp.ID, err)
	}
	if err := c.validate(b); err != nil {
		return AccountValueResult{}, err
	}
	var err error
	if pb == nil {
		resolved, err := e.basis.For(e.policyOf(mp))
		if err != nil {
			return AccountValueResult{}, fmt.Errorf("%s: %w", mp.ID, err)
		}
		pb = &resolved
	}
	if mp.Premium == nil && pb.Premium != nil {
		mp.Premium = premiumPatternFromBasis(pb.Premium)
	}
	if err := c.validatePremium(b); err != nil {
		return AccountValueResult{}, err
	}
	loads := newPremiumLoads(mp) // the front-end load and bonus each month

	exp := newExpenseBasis(pb)
	if c := b.TargetCommissions; c != nil {
		exp.splitAtTarget(*c, mp.DurationMonths, paidInPolicyYear(mp))
	}
	matureAt := -1 // the policy month at whose end the contract has matured
	if b.MaturityAge > 0 {
		if matureAt = (b.MaturityAge - mp.IssueAge) * 12; mp.DurationMonths >= matureAt {
			return AccountValueResult{}, fmt.Errorf("%s: attained age %d at the projection start is at or past the maturity age %d", mp.ID, mp.IssueAge+mp.DurationMonths/12, b.MaturityAge)
		}
	}
	cf := e.accountValueFlows(&b, buf)
	if err := exp.chargebacks(mp, pb, &cf.ExpenseFlows); err != nil {
		return AccountValueResult{}, err
	}
	accts := make([]accountState, len(b.Accounts))
	var realIdx []int // fixed, indexed and separate accounts
	collIdx := -1     // the collateral account, or -1
	for k := range b.Accounts {
		a := &b.Accounts[k]
		accts[k] = accountState{acct: a, shadow: a.Kind == ShadowAccount, collateral: a.Kind == CollateralAccount, av: c.AccountValues[a.Name], pos: -1, term: max(a.CreditingMonths, 1), start: a.CreditingStart}
		if accts[k].collateral { // policy loans: outside the real accounts (no premium, deduction, rebalancing or conversion)
			collIdx = k
			continue
		}
		if !accts[k].shadow {
			accts[k].pos = len(realIdx)
			realIdx = append(realIdx, k)
		}
	}
	ends := make([]float64, len(realIdx)) // for the rebalancer
	steps := cf.steps
	steps.set(&b, pb, mp, accts, collIdx, matureAt)
	var itemCols *ExpenseFlows // the item columns, written straight into out's, and their steps in out's working space
	var itemBuf *[]itemStep
	if out != nil {
		itemCols, itemBuf = &out.ExpenseFlows, &out.items
	}
	exp.start(e, mp, &steps.store.expense, itemCols, itemBuf, false)
	exp.items.strategies(accts, realIdx)
	steps.grace.rollFrom(mp.DurationMonths, e.rollAt) // a rolled snapshot's default state (rolled_av.go)
	// The feature groups this policy writes are its steps': clear those
	// the last policy wrote and this one does not.
	want := steps.written()
	cf.clearGroups(cf.written &^ want)
	cf.written = want
	if buf != nil {
		buf.written = want
	}
	if verifyWritten.Load() {
		cf.fillUnwritten() // every column a projection writes in every month: NaN until it does
	}
	steps.rateClamped = false
	ctx := CreditingContext{DurationMonths: mp.DurationMonths, Months: e.n, Rates: b.InterestRates, Scenario: b.Scenario, EarnedPath: b.EarnedPath, Clamped: &steps.rateClamped}
	for k := range accts {
		s := &accts[k]
		actx := ctx
		_, declares := s.acct.Crediting.(CreditingRate)
		if declares { // and the rate a period starting at the end of the last month declares (AccountFlows.declared)
			actx.Months++
		}
		if s.rates, err = s.acct.Crediting.Rates(actx); err != nil {
			return AccountValueResult{}, fmt.Errorf("%s: account %s: %w", mp.ID, s.acct.Name, err)
		}
		cf.Accounts[k].declared = nil
		if declares {
			cf.Accounts[k].declared = s.rates
		}
		if sc := s.acct.Shadow; s.shadow && sc.InterestBonus != 0 && sc.InterestBonusFromYear > 0 {
			for t := range s.rates {
				if (mp.DurationMonths+t)/12+1 >= sc.InterestBonusFromYear {
					s.rates[t] += sc.InterestBonus
				}
			}
		}
		for t, r := range s.rates {
			if r <= -1 || math.IsNaN(r) || math.IsInf(r, 0) { // yamlx.AboveMinusOne's test, before building its key: this runs every month
				if s.term > 1 { // a term's credit (month t ends the term), read at the policy year the term starts in
					start := max(mp.DurationMonths+t+1-s.term, 0)
					return AccountValueResult{}, yamlx.AboveMinusOne(fmt.Sprintf("%s: account %s credited rate for the term starting in policy year %d", mp.ID, s.acct.Name, start/12+1), r)
				}
				return AccountValueResult{}, yamlx.AboveMinusOne(fmt.Sprintf("%s: account %s credited rate in policy year %d", mp.ID, s.acct.Name, (mp.DurationMonths+t)/12+1), r)
			}
		}
		s.rate = math.NaN() // so month 0 sets the monthly rate
	}

	tau := b.contractTiming() // the contract's steps; the exits and the discount at b.Timing
	exitGap := b.Timing - tau // from the contract's steps to the exits, in months
	for k := range accts {    // a shadow account's load split and negative balance rate
		s := &accts[k]
		if !s.shadow {
			continue
		}
		if sc := s.acct.Shadow; sc.LoadSplit != nil {
			s.split = newTargetSplit(*sc.LoadSplit, mp.DurationMonths, paidInPolicyYear(mp)*s.acct.PremiumAllocation)
		}
		s.negTo, s.negAfter = negativeRateGrowth(s.acct.Shadow.NegativeRate, tau)
	}
	dbs := newDeathBenefitState(&c, &b.DeathBenefit, tau)
	faces := cf.faces // the face pattern, without withdrawals
	mp.Faces(mp.DurationMonths, faces)
	vTau := math.Pow(1+e.basis.DiscountRate, -b.Timing/12)
	lives := mp.PolicyCount
	var qm, wm, am, pwRate float64
	var lapse assumptions.LapseRate
	// Dynamic lapse (in the lapse module) compares the fixed accounts'
	// declared rate with the market rate (dynamicLapse).
	steps.dynamic = nil
	if d := pb.Lapse.Dynamic; d != nil {
		fixed := steps.store.dynamic.fixed[:0]
		for k := range accts {
			if accts[k].acct.Kind == FixedAccount {
				fixed = append(fixed, k)
			}
		}
		if len(fixed) == 0 {
			return AccountValueResult{}, fmt.Errorf("%s: dynamic lapse compares a fixed account's credited rate, and the basis has no fixed account", mp.ID)
		}
		market, err := d.MarketRates(b.InterestRates, b.Scenario, e.n)
		if err != nil {
			return AccountValueResult{}, fmt.Errorf("%s: %w", mp.ID, err)
		}
		steps.store.dynamic = newDynamicLapse(fixed, market, accts)
		steps.dynamic = &steps.store.dynamic
	}
	lapseSched, annSched := pb.Lapse.Schedule(), b.Annuitization.Schedule() // rates by month, from the lapse module
	mortSched := pb.Mortality.Schedule(mp.IssueAge, e.valYear)              // and from the mortality module
	var mort assumptions.MortalityRate
	lastPY, lastCY := -1, -1

	for t := 0; t < e.n; t++ {
		dur := mp.DurationMonths + t
		// A GLWB cell's pool (glwbpools.go): the month's starters leave the
		// not-withdrawing pool, or join the withdrawing one with their
		// account value, before anything reads the policies or their values.
		lives = steps.pool.start(t, dur, lives, accts, realIdx)
		if t > 0 && t == e.rollAt && steps.loans != nil {
			steps.loans.rolledBalance = steps.loans.startBalance()
		}
		policyYear := dur/12 + 1
		calYear := e.calYear[t]
		attained := mp.IssueAge + policyYear - 1
		if policyYear != lastPY || calYear != lastCY {
			lastPY, lastCY = policyYear, calYear
		}
		pwRate = b.PartialWithdrawal.AtMonth(b.PartialWithdrawalIndex, dur) / 12 // policy year dur/12 + 1, or the row a table's index gives
		mort, qm = mortSched.Month(dur, calYear)
		lapse, wm = steps.dynamic.lapse(&lapseSched, t, dur, accts) // dynamic lapse, when on
		_, am = annSched.Month(dur)
		bonus := steps.bonus.rate(dur) // the account value bonus, annual (0 without)
		for k := range accts {
			s := &accts[k]
			bn := bonus
			if s.shadow || s.collateral {
				bn = 0
			}
			if r := s.rates[t]; r != s.rate || bn != s.bonus {
				s.rate, s.iMonth, s.bonus = r, math.Pow(1+r, 1.0/12)-1, bn
				if s.term > 1 { // credited only on crediting anniversaries
					s.iMonth = 0
				}
				steps.bonus.onTop(s, tau) // the bonus on top of the account's own rate
				s.growTo, s.growAfter = math.Pow(1+s.iMonth, tau), math.Pow(1+s.iMonth, 1-tau)
				s.gap = 1
				if exitGap != 0 && !s.shadow { // a real account's value at the exits
					s.gap = math.Pow(1+s.iMonth, exitGap)
				}
			}
		}
		corridor := b.DeathBenefit.CorridorAt(attained)

		// The policy's account value and its deductions, per policy.
		avStart := 0.0
		for _, k := range realIdx {
			avStart += accts[k].av
		}
		avStart = steps.loans.addCollateral(avStart) // policy loans: the policy's account value includes the collateral
		face := dbs.face
		// The premium each payer pays, gross, from the premium module (none
		// paid before the start; none while a living benefit rider pays), and
		// the share of policies paying it: the premium per policy is their
		// product.
		planned, share := steps.glwb.premium(dur, mp.projectedPlannedPremiumOn(dur, face, avStart)), mp.premiumShare(dur)
		premium := planned * share
		loadRate, bonusRate := loads.charges(dur, planned, share)
		steps.caps.premium(dur, planned, share) // guaranteed maximums: the month's loads and policy fee
		charged := loadRate != 0 || bonusRate != 0
		withdrawal := steps.pwCap.cap(t, avStart*pwRate, steps.loans.startBalance()) // at most the net cash value at the start of the month; before a rider's own
		// A living benefit rider is told the month first, then adds its
		// withdrawal and its lapse and annuitization behavior.
		withdrawal, wm, am = steps.glwb.observe(dur, avStart, premium, premium*(1-loadRate+bonusRate), withdrawal, wm, am)
		perPolicyFee, per1000 := b.PolicyFee/12, steps.ul.per1000(face, policyYear)
		living := steps.glwb.fee(dur) // after observe

		// Each account at τ: credited, allocated its premium less the
		// front-end load plus the bonus, less its own asset fee; then the
		// policy deductions in proportion.
		// A guarantee deficit at τ is repaid first from the premium net of
		// its front-end load, in proportion to each account's share of it.
		steps.deficit.toTau(premium, charged, loadRate, bonusRate, accts, realIdx)
		sumPre, afterPremium, assetFees := 0.0, 0.0, 0.0 // afterPremium: before asset fees, for NAROn and PctOfAVOn
		for _, k := range realIdx {
			s := &accts[k]
			s.prem = premium * s.acct.PremiumAllocation
			in := s.prem
			if charged {
				in = s.prem * (1 - loadRate + bonusRate)
			}
			in = steps.deficit.repay(s, in) // a guarantee deficit's repayment first
			s.in = in
			s.pre = s.av*s.growTo + in
			afterPremium += s.pre
			s.fees = math.Min(s.av*s.acct.AssetFee/12, math.Max(s.pre, 0))
			s.pre -= s.fees
			assetFees += s.fees
			sumPre += s.pre
		}
		afterPremium = steps.loans.collateralToTau(afterPremium) // policy loans: the collateral is part of the policy's account value
		// The M&E and rider fees, the net amount at risk and COI, on the
		// values NAROn and PctOfAVOn name.
		meFee, nar, coi, err := steps.ul.charges(dbs, corridor, avStart, afterPremium, perPolicyFee, per1000, withdrawal, living, attained, policyYear)
		if err != nil {
			return AccountValueResult{}, atMonth(err, t)
		}
		policyFees := meFee + perPolicyFee + per1000 + living
		policyFees, coi = steps.grace.charges(policyFees, coi) // a grace period's arrears, deducted with the month's charges
		arrearsFees := policyFees - (meFee + perPolicyFee + per1000 + living)
		deduct := withdrawal + policyFees + coi
		exhausted := deduct >= sumPre
		steps.glwb.exhaust(dur, exhausted) // a rider is told once, in the month the account value runs out
		uncutFees, uncutCOI := policyFees, coi
		if exhausted && deduct > 0 { // cut so every account ends at exactly 0
			cut := math.Max(sumPre, 0) / deduct
			withdrawal, policyFees, coi, deduct = withdrawal*cut, policyFees*cut, coi*cut, deduct*cut
			perPolicyFee, per1000 = perPolicyFee*cut, per1000*cut
			meFee, living, arrearsFees = meFee*cut, living*cut, arrearsFees*cut
		}
		avTau := 0.0
		for _, k := range realIdx {
			s := &accts[k]
			s.share = 0
			if sumPre > 0 {
				s.share = s.pre / sumPre
			}
			s.pw, s.coi = withdrawal*s.share, coi*s.share
			s.fees += policyFees * s.share
			s.avTau = s.pre - deduct*s.share
			if exhausted {
				s.avTau = 0
			}
			avTau += s.avTau
		}
		avTau = steps.loans.collateralAtTau(avTau) // policy loans: the collateral grows to τ untouched

		// Shadow accounts (ulsg.go): their own premium load, fees and COI,
		// and the policy's withdrawals, to τ. They may go negative.
		if err := steps.shadow.toTau(mp.ID, accts, dbs, steps.ul, corridor, lives, premium, planned, share, withdrawal, face, mp.IssueAge, dur, policyYear, attained); err != nil {
			return AccountValueResult{}, err
		}
		steps.guarantee.add(premium, withdrawal)

		// Policy loans (loans.go): the loan at τ, on the value at τ less a
		// guarantee deficit. Before the guarantee test, which reads the
		// balance at τ, and the overloan lapse that overrides it.
		steps.loans.month(dur, steps.deficit.lendOn(avTau), avTau, accts, realIdx) // a guarantee deficit comes off the value loans are a share of, not the overloan test's
		atTau := steps.loans.debt()                                                // per policy, 0 without loans
		// A monthly guarantee is tested, on the loan at τ; its surrender rate
		// while it passes. After the loan, before the overloan rates. No test
		// once the contract has gone.
		lapse, wm = steps.guarantee.test(t, dur, lives, premium, withdrawal, exhausted, atTau, lapse, wm, steps.dynamic)
		steps.guarantee.overloan(steps.loans.overloaned())           // an overloaned policy leaves, whatever its guarantee: none is held in force
		wm, am = steps.loans.overloanRates(wm, am, steps.grace, dur) // policy loans: every policy that does not die surrenders, after the guarantee's rate, unless in a grace period
		// A guarantee deficit when the last guarantee is lost: the earning
		// accounts pay it off at τ, in proportion, when they can; when they
		// cannot, the policies left lapse (below).
		avTau = steps.deficit.payOff(avTau, accts, realIdx)
		deaths := lives * qm
		surrenders := (lives - deaths) * wm
		annuitizations := (lives - deaths - surrenders) * am
		exits := deaths + surrenders + annuitizations
		// The exhausted or defaulted policies: lapsing that month, or in
		// default after a grace period (ul.go), unless a guarantee holds
		// them. Before the deficit's lapse.
		zeroLapses, held := steps.grace.exits(steps.guarantee, dur, premium, withdrawal, exhausted, atTau, lives, lives-exits, avTau,
			steps.deficit.lendOn(avTau), uncutFees, policyFees, uncutCOI, coi)
		// The deficit: its lapse, and the charges waived while held. After
		// default and grace; before the loans' surrenders.
		zeroLapses, held = steps.deficit.exits(zeroLapses, held, lives-exits, uncutFees-policyFees+uncutCOI-coi)
		// Policy loans: the overloaned surrender; zero-AV lapses with a
		// balance surrender instead, settling it. After default, grace and the
		// deficit lapse; before maturities.
		var overloaned float64
		defaultLapses := zeroLapses // before the loans' surrenders
		surrenders, exits, zeroLapses, overloaned = steps.loans.exits(surrenders, exits, zeroLapses)
		maturities := steps.ul.maturities(dur, lives-exits-zeroLapses)
		dbStart := dbs.atStart(avStart, corridor) // before atTiming moves the face, premiums paid and GMDB base
		avExit := avTau                           // the account value at the exits
		if exitGap != 0 {
			for _, k := range realIdx {
				avExit += accts[k].avTau * (accts[k].gap - 1)
			}
			avExit += steps.loans.collateralExitGap()
		}
		db, gmdbPart := dbs.atTiming(dur, premium, withdrawal, avExit, corridor)
		db = steps.grace.deathBenefit(db) // a death in grace pays the death benefit less the arrears
		var x expenseMonth
		exp.month(&expenseBase{policyMonth: dur, newSale: mp.PaidMonths == 0, policyYear: policyYear, inForce: lives, maintained: lives,
			premiums: lives * premium, planned: lives * planned, share: share, face: face, av: lives * avStart, month: t,
			deaths: deaths, lapses: surrenders + zeroLapses}, &x)
		if out != nil && exp.chargeback != nil {
			out.Riders.chargebackExits(t, lives, &x) // rider commissions are charged back on them (riders.go)
		}

		// Month-end values, then any rebalancing between the real accounts.
		for k := range accts {
			s := &accts[k]
			s.end, s.credit, s.matCredit = s.avTau*steps.shadow.growAfter(s), 0, 0
			if s.term > 1 && s.creditsAt(dur) { // a crediting anniversary
				s.credit = s.end * s.rate
				s.end += s.credit
				if maturities > 0 { // the term ends as the contract matures: the maturing policies are paid its credit at τ
					s.matCredit = s.avTau * s.rate
				}
			}
		}
		steps.deficit.mature(maturities, accts)  // the maturing policies repay a guarantee deficit from what they are paid
		steps.glwb.credited(dur, accts, realIdx) // the month's credited rate, for a rider growing with it; before rebalancing
		// Rebalancing between the real accounts (iul.go), then the conversion.
		if err := steps.rebalance.monthEnd(mp.ID, dur, lives-exits-zeroLapses-maturities, accts, realIdx, ends); err != nil {
			return AccountValueResult{}, err
		}
		// The ISWL conversion (iswl.go): value out of the accounts, after the
		// rebalancer (it reads the rebalanced values), on the fund with its
		// collateral.
		steps.conversion.monthEnd(dur, lives-exits-zeroLapses-maturities, accts, realIdx, ends, steps.rebalance != nil, steps.loans.collateralEnd())

		cf.PolicyYear[t] = policyYear
		cf.InForce[t] = lives
		cf.Deaths[t] = deaths
		cf.Surrenders[t] = surrenders
		cf.QxTable[t], cf.ImproveFactor[t], cf.QxAnnual[t], cf.QxMonthly[t] = mort.Table, mort.Improvement, mort.Q, qm
		cf.WxBase[t], cf.WxAnnual[t], cf.WxMonthly[t] = lapse.Base, lapse.W, wm
		cf.Annuitizations[t] = annuitizations
		cf.ZeroAVLapses[t] = zeroLapses
		cf.DefaultLapses[t] = defaultLapses
		cf.Maturities[t] = maturities
		cf.Face[t] = face
		cf.NetAmountAtRisk[t] = nar
		cf.PolicyFees[t] = lives * perPolicyFee
		cf.Per1000Charges[t] = lives * per1000
		cf.DeathBenefit[t], cf.DeathBenefitBOM[t] = db, dbStart
		cf.CorridorBinding[t] = 0
		if dbs.corridorBinds(avExit, corridor) {
			cf.CorridorBinding[t] = 1
		}
		cf.GMDBBase[t] = dbs.gmdb
		cf.DeathBenefits[t] = deaths * db
		cf.GMDBClaims[t] = deaths * gmdbPart
		steps.guarantee.write(&cf, t, held, lives, uncutFees-policyFees+uncutCOI-coi, uncutCOI-coi, lives-exits-zeroLapses-maturities)
		steps.grace.write(&cf, t, zeroLapses, lives-exits-maturities)
		steps.caps.write(&cf, t, policyYear, lives)
		cf.ExpenseFlows.set(t, &x)
		cf.Discount[t] = e.discBOM[t] * vTau
		stay := lives - exits - zeroLapses - maturities
		for k := range accts {
			s, f := &accts[k], &cf.Accounts[k]
			f.CreditedRate[t] = s.rate
			if s.term > 1 && !s.creditsAt(dur) {
				f.CreditedRate[t] = 0
			}
			f.AVStart[t] = lives * s.av
			f.Premiums[t] = lives * s.prem
			f.FrontEndLoads[t], f.Bonuses[t] = 0, 0
			if charged && !s.shadow { // a shadow account has its own premium load
				f.FrontEndLoads[t], f.Bonuses[t] = lives*s.prem*loadRate, lives*s.prem*bonusRate
			}
			f.PartialWithdrawals[t] = lives * s.pw
			f.Fees[t] = lives * s.fees
			f.COI[t] = lives * s.coi
			atExit := s.avTau * s.gap // the value at the exits (s.avTau at the contract's steps)
			f.DeathAV[t] = deaths * atExit
			f.SurrenderAV[t] = surrenders * atExit
			f.AnnuitizationAV[t] = annuitizations * atExit
			f.MaturityAV[t] = maturities * (atExit + s.matCredit - s.matRepaid)
			f.LapseAV[t] = zeroLapses * atExit
			f.AVAtTiming[t] = atExit
			// Interest on the opening value for the month, and on the net of
			// every flow from τ to the month-end.
			net := s.avTau - s.av*s.growTo // per policy, at τ
			f.Interest[t] = lives*s.av*s.iMonth + (lives*net-(exits+zeroLapses+maturities)*s.avTau)*(s.growAfter-1) + stay*s.credit
			if s.gap != 1 { // the leavers' value grown from the contract's steps to the exits
				f.Interest[t] += (exits + zeroLapses + maturities) * s.avTau * (s.gap - 1)
			}
			if s.matCredit != 0 {
				f.Interest[t] += maturities * s.matCredit
			}
			steps.bonus.write(f, t, s, lives, net, exits+zeroLapses+maturities, exitGap) // the bonus's part of the interest
			steps.shadow.interest(f, t, s, lives, stay)                                  // a shadow account at a negative balance rate
			steps.deficit.writeAccount(f, t, lives, maturities, s)
			s.av = steps.accountEnd(s, ends, stay) // as credited, or rebalanced and converted
			if stay <= 0 {
				s.av = 0 // the contract has gone; its shadow accounts go with it
			}
			f.Transfers[t] = stay*(s.av-s.end) + lives*s.loanIn // policy loans: the new loan's and the sweep's move at τ
			s.loanIn = 0
			f.AVEnd[t], f.AVAtEnd[t] = stay*s.av, s.av
			if !s.shadow && !cf.oneAcct {
				f.addTo(&cf.Total, t)
			}
		}

		steps.loans.write(&cf, t, dur, lives, stay, overloaned)  // after the accounts: the collateral's interest
		steps.deficit.write(&cf, t, lives, stay, accts, realIdx) // the deficit at τ, and its growth to the month-end for the policies staying
		avEnd := 0.0
		for _, k := range realIdx {
			avEnd += accts[k].av
		}
		avEnd = steps.loans.addCollateral(avEnd)
		dbs.monthEnd(dur, faces[t], faces[t+1], avEnd)
		if out != nil {
			// Whether a premium falls due, as the rider says this month; the
			// shared columns are copied whole after the loop (copyShared).
			out.PremiumDue[t] = steps.glwb.due(dur, mp.PremiumProjected(dur) || mp.premiumsOnAV() && mp.PremiumDue(dur))
			e.writeDiscounts(out, t)
			// The rest of the policy's fees, each as deducted (after any cut
			// when the account value runs out): the M&E and rider fees (a
			// share of the account value, split by their rates), the
			// accounts' own asset fees, a living benefit rider's fee and a
			// grace period's fee arrears. With the policy fees and the
			// charges per 1,000 they are the accounts' fees.
			me := meFee
			if r := steps.ul.meRate; r != 0 {
				me = meFee * b.MEFee / r
			}
			out.MEFees[t], out.RiderFees[t] = lives*me, lives*(meFee-me)
			out.AssetFees[t], out.LivingBenefitFees[t], out.ArrearsFees[t] = lives*assetFees, lives*living, lives*arrearsFees
		}

		lives = stay
		if out != nil && out.mayStop && steps.stopped(lives, t, e.n, e.rollAt) { // nothing in force: the rest of the horizon is none (avstop.go)
			e.endAccountValue(&cf, out, steps, mp, t+1, vTau)
			break
		}
	}
	if out != nil {
		// The shared columns and the expense and commission columns, whole,
		// once the loop (and endAccountValue's cleared months) has written
		// every month: nothing reads out's in the loop. Every pass and pool
		// projects through here.
		cf.copyShared(out, e.periodStart, mp.IssueAge, e.n)
		expenseCols.copyAll(&out.ExpenseFlows, &cf.ExpenseFlows)
	}
	if verifyWritten.Load() {
		if err := cf.checkFilled(); err != nil {
			return AccountValueResult{}, fmt.Errorf("%s: %w", mp.ID, err)
		}
	}
	res := AccountValueResult{Contract: c, Flows: cf, PV: cf.presentValues(), EndInForce: lives, EarlyNCVLapses: steps.grace.earlyNCVLapses(),
		Capped: steps.caps.tally(mp.IssueAge), RateClamped: steps.rateClamped}
	if e.n > 0 {
		res.EndAV = cf.Total.AVEnd[e.n-1]
	}
	return res, nil
}

// copyShared writes months 0..n-1 of the CashFlows columns every account
// value product shares, whole columns once the month loop is done: the
// dates, policy years and attained ages, the decrements and the rates used,
// the death benefit, premiums, the discount factor (v^((t+τ)/12)), and the
// first account's credited rate and the policy's account value roll-forward
// (but the fees the loop writes beside it). Whether a premium falls due, the
// other discount columns and those fees are written in the loop; the expense
// columns are copied whole beside these (projectAccountValue). In place, no
// allocation.
func (f *AccountValueFlows) copyShared(cf *CashFlows, periodStart []time.Time, issueAge, n int) {
	tot, first := &f.Total, &f.Accounts[0]
	copy(cf.PeriodStart[:n], periodStart[:n])
	copy(cf.PolicyYear[:n], f.PolicyYear[:n])
	ages, py, det, grade := cf.AttainedAge[:n], f.PolicyYear[:n], cf.Deterioration[:n], cf.GradeFactor[:n]
	lapses, surr, zero := cf.Lapses[:n], f.Surrenders[:n], f.ZeroAVLapses[:n]
	for t := range n {
		ages[t] = issueAge + py[t] - 1
		det[t], grade[t] = 1, 1
		lapses[t] = surr[t] + zero[t]
	}
	for _, c := range [...]struct{ dst, src []float64 }{
		{cf.QxTable, f.QxTable}, {cf.ImproveFactor, f.ImproveFactor}, {cf.QxAnnual, f.QxAnnual}, {cf.QxMonthly, f.QxMonthly},
		{cf.WxBase, f.WxBase}, {cf.WxAnnual, f.WxAnnual}, {cf.WxMonthly, f.WxMonthly},
		{cf.InForce, f.InForce}, {cf.Deaths, f.Deaths},
		{cf.DeathBenefit, f.DeathBenefit}, {cf.DeathBenefitBOM, f.DeathBenefitBOM},
		{cf.Premiums, tot.Premiums}, {cf.AVPremiums, tot.Premiums}, // one source, two columns
		{cf.FrontEndLoads, tot.FrontEndLoads}, {cf.PremiumBonuses, tot.Bonuses},
		{cf.DeathBenefits, f.DeathBenefits}, {cf.Discount, f.Discount},
		{cf.CreditedRate, first.CreditedRate}, {cf.AccountValueBOM, tot.AVStart}, {cf.InterestCredited, tot.Interest},
		{cf.PartialWithdrawals, tot.PartialWithdrawals}, {cf.AVPartialWithdrawals, tot.PartialWithdrawals}, // one source, two columns
		{cf.Annuitizations, f.Annuitizations}, {cf.AnnuitizationAV, tot.AnnuitizationAV}, {cf.AccountValue, tot.AVEnd},
		{cf.COICharges, tot.COI}, {cf.PolicyFees, f.PolicyFees}, {cf.Per1000Charges, f.Per1000Charges},
		{cf.AVDeficitRepaid, tot.DeficitRepaid},
		{cf.DeathAV, tot.DeathAV}, {cf.SurrenderAV, tot.SurrenderAV}, {cf.MaturityAV, tot.MaturityAV}, {cf.LapseAV, tot.LapseAV},
		{cf.AVTransfers, tot.Transfers},
	} {
		copy(c.dst[:n], c.src[:n])
	}
	cf.Chargebacks = f.Chargebacks
}

// presentValues discounts the policy's account value flows to the
// projection start, at τ, once the projection is done.
func (f *AccountValueFlows) presentValues() AccountValuePVs {
	var pv AccountValuePVs
	tot := &f.Total
	for t, d := range f.Discount {
		pv.Premiums += tot.Premiums[t] * d
		pv.PartialWithdrawals += tot.PartialWithdrawals[t] * d
		pv.DeathBenefits += f.DeathBenefits[t] * d
		pv.SurrenderAV += tot.SurrenderAV[t] * d
		pv.Annuitizations += tot.AnnuitizationAV[t] * d
		pv.Maturities += tot.MaturityAV[t] * d
		pv.Fees += tot.Fees[t] * d
		pv.COI += tot.COI[t] * d
		pv.GMDBClaims += f.GMDBClaims[t] * d
		pv.Expenses += f.Expenses[t] * d
		pv.Commissions += f.Commissions[t] * d
		pv.CommissionChargebacks += f.CommissionChargebacks[t] * d
	}
	return pv
}

// validate checks the contract. Features of the traditional life engine
// that an account value contract does not use are errors, not ignored.
func (c AccountValueContract) validate(b AccountValueBasis) error {
	mp := c.ModelPoint
	switch {
	case mp.IssueAge < 0:
		return fmt.Errorf("%s: negative issue age", mp.ID)
	case mp.DurationMonths < 0:
		return fmt.Errorf("%s: negative duration", mp.ID)
	case mp.PolicyCount < 0:
		return fmt.Errorf("%s: negative policy count", mp.ID)
	case mp.Face < 0:
		return fmt.Errorf("%s: negative face", mp.ID)
	case mp.ModalPremium < 0:
		return fmt.Errorf("%s: negative premium", mp.ID)
	case c.DBOption != DBLevel && c.DBOption != DBIncreasing && c.DBOption != DBReturnOfPremium:
		return yamlx.ChoiceError(mp.ID+": death benefit option", string(c.DBOption), string(DBLevel), string(DBIncreasing), string(DBReturnOfPremium))
	}
	if err := yamlx.AboveMinusOne(mp.ID+": face growth", mp.FaceGrowth); err != nil {
		return err
	}
	if c.PremiumsPaid != nil {
		if err := yamlx.NonNegative(mp.ID+": premiums paid", *c.PremiumsPaid); err != nil {
			return err
		}
	}
	if c.GMDBBase != nil {
		if err := yamlx.NonNegative(mp.ID+": GMDB base", *c.GMDBBase); err != nil {
			return err
		}
		if b.DeathBenefit.GMDB == nil {
			return fmt.Errorf("%s: a GMDB base needs a GMDB in the basis", mp.ID)
		}
	}
	if err := mp.validateFace(); err != nil {
		return err
	}
	kinds := map[string]AccountKind{}
	for _, a := range b.Accounts {
		kinds[a.Name] = a.Kind
	}
	for name, v := range c.AccountValues {
		kind, ok := kinds[name]
		switch {
		case !ok:
			return fmt.Errorf("%s: account value for %q, which the basis has no account for", mp.ID, name)
		case v < 0 && kind != ShadowAccount:
			return fmt.Errorf("%s: account %s has a negative value", mp.ID, name)
		}
	}
	return nil
}

// validatePremium checks the contract's premium pattern: valid and, for a
// % of account value premium, not needed before the
// projection start, when the account value is not known.
func (c AccountValueContract) validatePremium(b AccountValueBasis) error {
	mp := &c.ModelPoint
	p := mp.premiumPattern()
	if p == nil {
		return nil
	}
	if err := p.Validate(); err != nil {
		return fmt.Errorf("%s: premium: %w", mp.ID, err)
	}
	if mp.premiumsOnAV() && mp.DurationMonths > 0 {
		switch {
		case c.DBOption == DBReturnOfPremium && c.PremiumsPaid == nil && mp.PremiumsPaid == nil:
			return fmt.Errorf("%s: premiums are a %% of account value, so premiums paid before the projection start cannot be rebuilt; give PremiumsPaid", mp.ID)
		case b.DeathBenefit.GMDB != nil && c.GMDBBase == nil:
			return fmt.Errorf("%s: premiums are a %% of account value, so the GMDB base cannot be rebuilt; give GMDBBase", mp.ID)
		}
	}
	return nil
}
