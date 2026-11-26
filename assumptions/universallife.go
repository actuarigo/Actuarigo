package assumptions

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// UniversalLife holds the contract terms of a current-assumption universal
// life (UL) policy: a face with one fixed account, credited like an FDA's
// (account_value.crediting), and charged monthly for its cover and
// expenses. Only product ul takes it. In YAML:
//
//	universal_life:
//	  crediting: { ... }                            # as account_value.crediting
//	  coi:
//	    table: ../tables/coi_male_nonsmoker.csv     # select & ultimate, per 1,000 a year
//	    scalar: 1.00
//	    rate_basis: annual_divided_by_12            # optional; or monthly_per_1000, annual_constant_force
//	    guaranteed_table: ../tables/ul_max_coi.csv  # optional; the contract's maximum COI rates
//	    guaranteed_rate_basis: monthly_per_1000     # optional; default rate_basis
//	  nar_discount_rate: 0.00
//	  nar_on: start_of_month                        # optional (blank start_of_month); start_of_month | after_premium | after_premium_and_charges
//	  pct_of_av_on: start_of_month                  # optional; start_of_month | after_premium | after_premium_and_coi
//	  charges:
//	    premium_load_by_policy_year: [0.06]           # or the load split at the target premium:
//	    # premium_load_up_to_target_by_policy_year: [0.1125]
//	    # premium_load_excess_by_policy_year: [0.0725]
//	    per_premium_charge: 0.00                    # optional; a flat amount per premium paid
//	    policy_fee_monthly: 10.00
//	    per_1000_face_monthly_by_policy_year: [0.08, 0.08, 0.00]
//	    per_1000_on: current_face                   # optional; or initial_face, greater_of
//	    pct_of_av_annual: 0.00
//	    guaranteed:                                 # optional, and each key in it: the contract's maximums
//	      premium_load_by_policy_year: [0.10]       # or the split parts, with a split current load
//	      per_premium_charge: 2.00
//	      policy_fee_monthly: 15.00
//	      per_1000_face_monthly_by_policy_year: [0.10]
//	      pct_of_av_annual: 0.005
//	  surrender_charge_per_1000:
//	    table: ../tables/ul_sc_per_1000.csv         # issue_age, policy_year, rate
//	  surrender_charge_grading: annual              # optional; or monthly
//	  partial_withdrawal_by_policy_year: []
//	  account_value_bonus_pct_by_policy_year: []    # optional; annual, on the whole account value, credited monthly
//	  premium_persistency_by_policy_year: [1.0]     # optional; left out or [], every premium paid
//	  premium_stop_age: 100                         # optional; 0 or left out means none
//	  corridor: gpt                                 # gpt, none, or a CSV of age, factor
//	  maturity_age: 121                             # optional; 0 or left out means the COI table's end
//	  lapse_trigger: account_value                  # optional; or net_cash_value
//	  net_cash_value_trigger_from_policy_year: 1    # optional; with net_cash_value, the account value's test before this year
//	  grace_period_months: 0                        # optional; whole months (a 61-day grace is 2)
//	  commissions_on_premium:
//	    up_to_target_by_policy_year: [0.90, 0.05]
//	    excess_by_policy_year: [0.03]
//
// The crediting rules, COI table and scalar, charges, surrender charge
// table, partial withdrawals, premium persistency and commissions can vary
// by policy like any other assumption; the rest is one value for the line.
// Rates by policy year repeat their last value, and an empty list is none.
//
// A rate that reads a tenor reads the projection's interest rate scenario
// file (projection.scenarios.interest), and the run picks the scenarios
// (projection.scenarios.run). The block's own interest_scenarios and
// scenario keys are deprecated: read, with a warning, only when the basis is
// not loaded with the projection's files; with them, ignored with a warning,
// and a file other than the projection's is an error (loadInterestScenarios,
// accountvalue.go).
//
// Guaranteed maximums (coi.guaranteed_table, charges.guaranteed) cap the
// charges: each charge taken is the lesser of the current one (after its
// scalar, additive, rules and any sensitivity) and its maximum, the COI on
// the month's net amount at risk, the others as rates per policy (see
// GuaranteedCharges). A charge without a maximum is not capped.
//
// Secondary guarantees (secondary_guarantees) are described in
// secondaryguarantee.go. Policy loans are the top-level policy_loans block
// (loans.go); a universal_life block with a policy_loans key is an error
// saying so (notYetSupported). Not set here yet: death benefit option C.
type UniversalLife struct {
	// InterestRates is the interest rate scenario file a crediting rate with
	// a tenor reads; nil when the block names none. Scenario is numbered
	// from 1.
	InterestRates *scenarios.InterestRates
	Scenario      int
	// Timing is the deprecated universal_life.timing as the file gives it, nil when
	// it leaves it out. Every product now pays every flow at the run's
	// cash_flow_timing (projection.yaml); the key is accepted for one
	// release when it equals that setting (projection.NewEngine).
	Timing    *float64
	Crediting Varying[AVCrediting]
	// COITable holds the cost of insurance rates, annual per 1,000 of net
	// amount at risk, by issue age and policy year (select) and attained age
	// (ultimate); COIScalar multiplies them.
	COITable  Varying[*SelectUltimateTable]
	COIScalar Varying[float64]
	// COIRateBasis is what the table's rates are (coi.rate_basis): annual,
	// divided by 12 for the month (the default); monthly, as filed
	// contracts state them; or annual, converted at a constant force. The
	// scalar applies to the rate as the table gives it.
	COIRateBasis COIRateBasis
	// COIAdditive is added to the COI rate after the scalar, annual per 1 of
	// net amount at risk on every rate basis (÷ 12 on a monthly table):
	// mortality's addition to the rate. 0 when the file leaves it out. The
	// total rate is floored at 0.
	COIAdditive Varying[float64]
	// COIRating multiplies the COI rate after the scalar and the additive
	// (coi.rating; 1 when the file leaves it out), and COIFlatExtra is
	// added after it, annual per 1,000 of net amount at risk (coi.flat_extra;
	// 0), on each table's own rate basis as the additive is: a policy's
	// table rating and flat extra, often read from the in-force file. The
	// scalar and the additive are the current scale only; the rating and the
	// flat extra apply to the current, the guaranteed maximum and the shadow
	// account COI rates alike.
	COIRating, COIFlatExtra Varying[float64]
	// GuaranteedCOITable is the contract's maximum COI rates
	// (coi.guaranteed_table), read as COITable is, with no scalar or
	// additive; the zero Varying (IsSet false) when the file leaves it out:
	// no maximum. GuaranteedCOIRateBasis is what its rates are
	// (coi.guaranteed_rate_basis; COIRateBasis by default).
	GuaranteedCOITable     Varying[*SelectUltimateTable]
	GuaranteedCOIRateBasis COIRateBasis
	// NARDiscountRate discounts the death benefit for a month in the net
	// amount at risk (annual effective); resolved per policy as
	// PolicyUniversalLife.NARDiscountRate.
	NARDiscountRate Varying[float64]
	// NAROn is the account value the net amount at risk (and the corridor
	// in it) is taken on, and PctOfAVOn the value the % of account value
	// charge is taken on; both default to the start of the month (nar_on,
	// pct_of_av_on).
	NAROn     NARBase
	PctOfAVOn PctOfAVBase
	// Monthly charges deducted from the account value: a share of each
	// premium by policy year (the premium load), a fee per policy, a charge
	// per 1,000 of face by policy year, and an annual share of the account
	// value.
	PremiumLoad Varying[[]float64]
	// HasLoadSplit says the premium load is split at the record's target
	// premium: PremiumLoadUpToTarget on the premiums paid per policy in the
	// policy year up to it, PremiumLoadExcess on the rest, in place of
	// PremiumLoad (none then). PerPremiumCharge is a flat amount kept from
	// each premium paid, with the load (0 when the file leaves it out).
	HasLoadSplit          bool
	PremiumLoadUpToTarget Varying[[]float64]
	PremiumLoadExcess     Varying[[]float64]
	PerPremiumCharge      Varying[float64]
	PolicyFeeMonthly      Varying[float64]
	Per1000FaceMonthly    Varying[[]float64]
	PctOfAVAnnual         Varying[float64]
	// Per1000On is the face the charge per 1,000 is on (charges.per_1000_on):
	// the current face (the default), the face at issue, or the greater.
	Per1000On Per1000Base
	// Guaranteed are the contract's maximum charges (charges.guaranteed).
	Guaranteed GuaranteedCharges
	// SurrenderCharge is the surrender charge per 1,000 of face, by issue
	// age and policy year (0 after the table's last year).
	SurrenderCharge Varying[*SurrenderChargeTable]
	// SurrenderChargeGrading is how the surrender charge moves within a
	// policy year (surrender_charge_grading): annual, the year's rate all
	// year (the default), or monthly, linear between the year's rate and
	// the next year's.
	SurrenderChargeGrading SCGrading
	// PartialWithdrawal is the annual share of the account value withdrawn,
	// by policy year.
	PartialWithdrawal Varying[[]float64]
	// AVBonus is an annual rate credited on the account value by policy
	// year (account_value_bonus_pct_by_policy_year; the last repeats, empty
	// is none), monthly as interest, pro rata over the earning accounts.
	AVBonus Varying[[]float64]
	// PremiumPersistency is the share of each due planned premium paid, by
	// policy year: an expected value, not a decrement. Left out, [1]; an
	// empty list is every premium paid too.
	PremiumPersistency Varying[[]float64]
	// PremiumStopAge stops planned premiums at the anniversary at this
	// attained age (as well as after pay_years); 0 means no stop age. A
	// whole age, resolved per policy as PolicyUniversalLife.PremiumStopAge.
	PremiumStopAge Varying[float64]
	Corridor       Corridor
	// MaturityAge is the attained age at which the contract matures and pays
	// its account value; 0 means the end of the COI table (see
	// PolicyUniversalLife.MaturityAge). A whole age, resolved per policy.
	MaturityAge Varying[float64]
	// LapseTrigger is what running out puts a policy in default: its
	// account value (the default), or its net cash value (account value
	// less surrender charge and loans). GracePeriodMonths is the whole
	// months a policy in default stays in force before it lapses (0, the
	// default: it lapses in the month of default).
	// NetCashValueTriggerFromPolicyYear is the first policy year the
	// net_cash_value trigger tests the net cash value; before it the
	// account value is tested (1, the default: from issue). Both are whole
	// numbers, resolved per policy as PolicyUniversalLife's fields.
	LapseTrigger                      LapseTrigger
	GracePeriodMonths                 Varying[float64]
	NetCashValueTriggerFromPolicyYear Varying[float64]
	// Commissions on premium paid, by policy year: up to the record's
	// target premium in the policy year, and on the excess.
	CommissionUpToTarget Varying[[]float64]
	CommissionExcess     Varying[[]float64]
	// SecondaryGuarantees are the no-lapse guarantees
	// (secondary_guarantees, secondaryguarantee.go); none means none. A
	// policy whose account value is exhausted stays in force while any of
	// them whose duration has not ended passes its funding test.
	// DeprecatedSecondaryGuarantee says the file gave one with the singular
	// secondary_guarantee key (accepted for one release).
	SecondaryGuarantees          []SecondaryGuarantee
	DeprecatedSecondaryGuarantee bool
	// SGTestFrequency is how often the guarantees are tested (monthly, or
	// annual on policy anniversaries).
	SGTestFrequency SGTestFrequency
	// LapseWhenGuaranteedZeroAV replaces the base lapse rate by policy year
	// in months a policy is in force only because a guarantee passed (its
	// account value exhausted); HasZeroAVLapse is false when the block
	// leaves it out, and the base rate applies then and for a policy whose
	// rates are []. LapseScalarWhileGuaranteed multiplies
	// the base rate while a guarantee passes and the account value is above
	// 0 (1 when left out).
	LapseWhenGuaranteedZeroAV  Varying[[]float64]
	HasZeroAVLapse             bool
	LapseScalarWhileGuaranteed Varying[float64]
	// ZeroAVCharges is what happens to the charges an exhausted account
	// value cannot cover while a guarantee holds the policy: waived (the
	// default), or carried in a deficit growing at DeficitInterestRate
	// (resolved per policy as PolicyUniversalLife.DeficitInterestRate).
	ZeroAVCharges       SGZeroAVCharges
	DeficitInterestRate Varying[float64]
}

// GuaranteedCharges are a UL contract's maximum charges
// (charges.guaranteed): each the maximum of the current charge of the same
// name, in its unit and shape. A key the file leaves out is the zero
// Varying (IsSet false): no maximum for that charge; [] is a maximum of 0.
// PremiumLoad caps the premium load, or both parts of a load split at
// target; PremiumLoadUpToTarget and PremiumLoadExcess, given together and
// only with a split current load, cap its parts one each.
type GuaranteedCharges struct {
	PremiumLoad           Varying[[]float64]
	PremiumLoadUpToTarget Varying[[]float64]
	PremiumLoadExcess     Varying[[]float64]
	PerPremiumCharge      Varying[float64]
	PolicyFeeMonthly      Varying[float64]
	Per1000FaceMonthly    Varying[[]float64]
	PctOfAVAnnual         Varying[float64]
}

// Any reports whether any maximum charge is given.
func (g *GuaranteedCharges) Any() bool {
	return g.PremiumLoad.IsSet() || g.PremiumLoadUpToTarget.IsSet() || g.PerPremiumCharge.IsSet() || g.PolicyFeeMonthly.IsSet() ||
		g.Per1000FaceMonthly.IsSet() || g.PctOfAVAnnual.IsSet()
}

// ChargeMaximum is a set of a UL policy's charges that have a guaranteed
// maximum (PolicyGuaranteedCharges.Set).
type ChargeMaximum uint8

const (
	MaxCOI              ChargeMaximum = 1 << iota // coi.guaranteed_table
	MaxPremiumLoad                                // premium_load_by_policy_year (or the split parts)
	MaxPerPremiumCharge                           // per_premium_charge
	MaxPolicyFee                                  // policy_fee_monthly
	MaxPer1000                                    // per_1000_face_monthly_by_policy_year
	MaxPctOfAV                                    // pct_of_av_annual
)

// PolicyGuaranteedCharges are the maximum charges resolved for one policy:
// Set says which are given; a charge not in it has none. With MaxPremiumLoad,
// Split says the maximum is split at target (PremiumLoadUpToTarget and
// PremiumLoadExcess), else PremiumLoad caps the whole load.
type PolicyGuaranteedCharges struct {
	Set                                      ChargeMaximum
	Split                                    bool
	PremiumLoad                              RepeatingVector
	PremiumLoadUpToTarget, PremiumLoadExcess RepeatingVector
	PerPremiumCharge                         float64
	PolicyFeeMonthly                         float64
	Per1000FaceMonthly                       RepeatingVector
	PctOfAVAnnual                            float64
}

// Per1000Base is the face a UL charge per 1,000 of face is on.
type Per1000Base string

const (
	Per1000OnCurrentFace Per1000Base = "current_face" // the face at the start of the month (the default)
	Per1000OnInitialFace Per1000Base = "initial_face" // the face at issue
	Per1000OnGreaterOf   Per1000Base = "greater_of"   // the greater of the two
)

// SCGrading is how a surrender charge per 1,000 moves within a policy year.
type SCGrading string

const (
	SCGradingAnnual  SCGrading = "annual"  // the year's rate all year (the default)
	SCGradingMonthly SCGrading = "monthly" // linear in the policy month to the next year's rate
)

// LapseTrigger is the value whose running out puts a UL policy in default.
type LapseTrigger string

const (
	LapseOnAccountValue LapseTrigger = "account_value"  // exhausted (the default)
	LapseOnNetCashValue LapseTrigger = "net_cash_value" // 0 or below at τ after the month's deductions
)

// COIRateBasis is what a COI table's rates per 1,000 are.
type COIRateBasis string

const (
	// COIAnnualDividedBy12 is annual rates; the month's is the rate ÷ 12.
	COIAnnualDividedBy12 COIRateBasis = "annual_divided_by_12"
	// COIMonthlyPer1000 is monthly rates, used as they are.
	COIMonthlyPer1000 COIRateBasis = "monthly_per_1000"
	// COIAnnualConstantForce is annual rates; the month's is
	// 1,000 × (1 − (1 − rate / 1,000)^(1/12)).
	COIAnnualConstantForce COIRateBasis = "annual_constant_force"
)

// NARBase is the account value the net amount at risk is taken on, per
// policy at τ.
type NARBase string

const (
	// NAROnStartOfMonth is the account value at the start of the month,
	// before the month's premium (the default).
	NAROnStartOfMonth NARBase = "start_of_month"
	// NAROnAfterPremium is the start value plus the month's net premium.
	NAROnAfterPremium NARBase = "after_premium"
	// NAROnAfterPremiumAndCharges is also less the month's policy fee,
	// per-1,000 charge, % of account value charge and withdrawal, before
	// COI.
	NAROnAfterPremiumAndCharges NARBase = "after_premium_and_charges"
)

// PctOfAVBase is the value the % of account value charge
// (charges.pct_of_av_annual / 12) is taken on, per policy at τ.
type PctOfAVBase string

const (
	PctOfAVOnStartOfMonth PctOfAVBase = "start_of_month" // the default
	PctOfAVOnAfterPremium PctOfAVBase = "after_premium"
	// PctOfAVOnAfterPremiumAndCOI is after the premium, policy fee,
	// per-1,000 charge and COI.
	PctOfAVOnAfterPremiumAndCOI PctOfAVBase = "after_premium_and_coi"
)

// notYetSupported lists universal_life keys for features that are hooks
// only, with the error a file that sets one gets.
var notYetSupported = map[string]string{
	"policy_loans": "policy loans are the policy_loans block at the top level of the file, not a universal_life key",
}

// CorridorKind is where a UL corridor's factors come from.
type CorridorKind string

const (
	// CorridorGPT is the guideline premium test corridor of IRC §7702(d)
	// (projection.GPTCorridor).
	CorridorGPT CorridorKind = "gpt"
	// CorridorNone is no corridor: the death benefit is at least the
	// account value.
	CorridorNone CorridorKind = "none"
	// CorridorTable reads the factors by attained age from a CSV file.
	CorridorTable CorridorKind = "table"
)

// Corridor is the least death benefit as a multiple of the account value,
// by attained age. A CorridorTable has Factors for consecutive attained ages
// from StartAge, read from the standard table Table (standardtable.go:
// attained_age and rate, its field declaring the index; an age outside
// the rows takes the nearest row's factor). A table with key columns (any
// in-force field) has a corridor per combination, read through For.
type Corridor struct {
	Kind     CorridorKind
	Table    string
	key      string // the input naming the table (<block>.corridor), for its errors
	StartAge int
	Factors  []float64
	keyed    *stdKeyed[Corridor] // nil without key columns
	grid     *stdGrid            // a table needing the policy's clock
}

// rename names an IUL's corridor after its block (rekeyAll).
func (c *Corridor) rename(f func(string) string) { c.key = f(c.key) }

// For is the corridor a policy reads: its combination's of a table with
// key columns (no corridor, the blank meaning, for a policy matching
// none), else the corridor itself.
func (c Corridor) For(p Policy) (Corridor, error) {
	if c.keyed != nil {
		c = c.keyed.of(p)
	}
	if c.grid != nil {
		a := c.grid.bindAnnual(p, 0)
		c.StartAge = p.IssueAge
		c.Factors = make([]float64, maxPolicyYears)
		for i := range c.Factors {
			c.Factors[i], _ = a.at(i + 1)
		}
	}
	return c, nil
}

func (c Corridor) standardTables() []stdTabled { return keyedTables(c.keyed) }

// corridorSpec is how a corridor table is read (universalLifeFile's
// corridor field declares its index).
var corridorSpec = stdSpecOf(reflect.TypeFor[universalLifeFile](), "corridor", stdSpec{what: "corridor table", units: yamlx.TableUnitMultiple, lo: 1, hi: math.Inf(1), flat: flatByAge})

// SurrenderChargeTable is a surrender charge per 1,000 of face by issue
// age and policy year, read from a standard table (standardtable.go: the
// indexes and the rules past them its field declares, scTableFile):
//
//	issue_age,policy_year,rate
//	35,1,12.5
//	35,2,11.0
//
// Key columns (any in-force field) give a table per combination, read
// through For.
type SurrenderChargeTable struct {
	Name        string
	MinIssueAge int
	grid        *stdGrid
	annual      *stdAnnual
	keyed       *stdKeyed[*SurrenderChargeTable] // nil without key columns
}

// For is the table a policy reads: its combination's of a table with key
// columns (no charge, the blank meaning, for a policy matching none), else
// the table itself. A nil table stays nil.
func (t *SurrenderChargeTable) For(p Policy) (*SurrenderChargeTable, error) {
	if t == nil {
		return nil, nil
	}
	if t.keyed != nil {
		t = t.keyed.of(p)
	}
	if t.grid.alternative {
		bound := *t
		annual := t.grid.bindAnnual(p, 0)
		bound.annual = &annual
		return &bound, nil
	}
	return t, nil
}

func (t *SurrenderChargeTable) standardTables() []stdTabled { return keyedTables(t.keyed) }

// Per1000 is the charge per 1,000 of face for an issue age in a 1-based
// policy year, by the rules its field declares (scTableFile): 0 after the
// table's last year; ok is false when the table has no row for the issue
// age.
func (t *SurrenderChargeTable) Per1000(issueAge, policyYear int) (rate float64, ok bool) {
	if t.annual != nil {
		v, outside := t.annual.at(policyYear)
		return v, outside < 0
	}
	v, out := t.grid.at(issueAge, policyYear)
	return v, out < 0
}

// scTableFile is surrender_charge_per_1000 (UL, IUL and ISWL): a table by
// issue age and policy year; a policy whose issue age is outside the rows
// stops the run (the cash value's check), a policy year past the rows
// has no charge.
type scTableFile struct {
	Table *Varying[tableRef] `yaml:"table" indexes:"issue_age,policy_year" index_scope:"policy" outside:"issue_age:stop,policy_year:zero"`
}

// scSpec is how a surrender charge per 1,000 table is read.
var scSpec = stdSpecOf(reflect.TypeFor[scTableFile](), "table", stdSpec{what: "surrender charge per 1,000 table", units: yamlx.TableUnitPerThousand, lo: 0, hi: 1000, flat: flatByYear})

// flatByYear are a flat rate's ranges for a table by issue age and policy
// year: issue ages 0 to flatLastAge, every policy year one can reach.
var flatByYear = map[string][2]int{IndexIssueAge: {0, flatLastAge}, IndexPolicyYear: {1, flatLastAge + 1}}

// flatByAge are a flat rate's ranges for a table by one age.
var flatByAge = map[string][2]int{IndexAttainedAge: {0, flatLastAge}, IndexIssueAge: {0, flatLastAge}}

// noSurrenderCharge is a surrender charge per 1,000 table left blank: no
// charge at any issue age (0 to 120) or policy year.
func noSurrenderCharge() *SurrenderChargeTable {
	g := &stdGrid{ax: [2]stdAxis{{kind: IndexIssueAge, n: 121, rule: outsideStop}, {kind: IndexPolicyYear, rule: outsideZero}}, cells: make([]float64, 121)}
	return &SurrenderChargeTable{Name: "surrender charge per 1,000 (blank: none)", grid: g}
}

// noCOITable is a COI table left blank: no cost of insurance at any age.
func noCOITable() *SelectUltimateTable {
	return &SelectUltimateTable{Name: "COI table (blank: no charge)", ult: make([]float64, 121)}
}

// loadCOITables reads a block's COI table paths (named name, relative to
// base); left out, or a blank path, is no COI (noCOITable).
func loadCOITables(paths Varying[string], base, name string) (Varying[*SelectUltimateTable], error) {
	if !paths.IsSet() {
		return Flat(noCOITable()).Named(name), nil
	}
	return mapVarying(paths, blankAs(cached(base, LoadCOITableCSV), noCOITable))
}

// MaxIssueAge is the last issue age the table has a row for.
func (t *SurrenderChargeTable) MaxIssueAge() int { return t.grid.ax[0].last() }

// PolicyUniversalLife is the universal life basis resolved for one policy.
type PolicyUniversalLife struct {
	*UniversalLife
	Crediting   AVCrediting
	COITable    *SelectUltimateTable
	COIScalar   float64
	COIAdditive float64 // annual, per 1 of NAR
	// COIRating and COIFlatExtra (annual, per 1,000 of NAR) rate every COI
	// table of the policy: current, guaranteed and shadow.
	COIRating, COIFlatExtra float64
	// GuaranteedCOITable is the maximum COI table (nil: none), and
	// Guaranteed the maximum charges; Guaranteed.Set has MaxCOI with the
	// table.
	GuaranteedCOITable                       *SelectUltimateTable
	Guaranteed                               PolicyGuaranteedCharges
	PremiumLoad                              RepeatingVector
	PremiumLoadUpToTarget, PremiumLoadExcess RepeatingVector // with HasLoadSplit
	PerPremiumCharge                         float64
	PolicyFeeMonthly                         float64
	Per1000FaceMonthly                       RepeatingVector
	PctOfAVAnnual                            float64
	SurrenderCharge                          *SurrenderChargeTable
	PartialWithdrawal                        RepeatingVector
	AVBonus                                  RepeatingVector // empty: none
	PremiumPersistency                       RepeatingVector
	// Where the policy's months fall in PartialWithdrawal, AVBonus and
	// PremiumPersistency (read with AtMonth).
	PartialWithdrawalIndex, AVBonusIndex, PremiumPersistencyIndex ListIndex
	CommissionUpToTarget                                          RepeatingVector
	CommissionExcess                                              RepeatingVector
	// Corridor is the policy's block of a keyed corridor table, else the
	// basis' corridor; it stands in for UniversalLife.Corridor.
	Corridor Corridor
	// The secondary guarantees, in basis order, and their lapse inputs:
	// LapseWhenGuaranteedZeroAV empty means the base rate.
	SecondaryGuarantees        []PolicySecondaryGuarantee
	LapseWhenGuaranteedZeroAV  RepeatingVector
	LapseScalarWhileGuaranteed float64
	// The basis' scalar keys resolved for the policy; each stands in for
	// the UniversalLife field of the same name (the maturity age is read
	// through MaturityAge).
	NARDiscountRate                   float64
	PremiumStopAge                    int // 0: none
	GracePeriodMonths                 int
	NetCashValueTriggerFromPolicyYear int
	DeficitInterestRate               float64
	maturityAge                       int // 0: the COI table's end
}

// For resolves the varying terms for a policy.
func (u *UniversalLife) For(p Policy) (*PolicyUniversalLife, error) {
	out := &PolicyUniversalLife{UniversalLife: u}
	var errs [12]error
	out.Crediting, errs[0] = u.Crediting.For(p)
	out.COITable, errs[1] = u.COITable.For(p)
	if errs[1] == nil {
		out.COITable, errs[1] = out.COITable.ForPolicy(u.COITable.Key(), p)
	}
	out.COIScalar, errs[2] = u.COIScalar.For(p)
	var errAdd error
	if out.COIAdditive, errAdd = u.COIAdditive.For(p); errAdd != nil {
		return nil, errAdd
	}
	out.COIRating, out.COIFlatExtra = 1, 0
	if u.COIRating.IsSet() { // a basis built in Go may leave them out
		if out.COIRating, errAdd = u.COIRating.For(p); errAdd != nil {
			return nil, errAdd
		}
	}
	if u.COIFlatExtra.IsSet() {
		if out.COIFlatExtra, errAdd = u.COIFlatExtra.For(p); errAdd != nil {
			return nil, errAdd
		}
	}
	out.PremiumLoad, errs[3] = u.PremiumLoad.For(p)
	out.PolicyFeeMonthly, errs[4] = u.PolicyFeeMonthly.For(p)
	out.Per1000FaceMonthly, errs[5] = u.Per1000FaceMonthly.For(p)
	out.PctOfAVAnnual, errs[6] = u.PctOfAVAnnual.For(p)
	out.SurrenderCharge, errs[7] = u.SurrenderCharge.For(p)
	if errs[7] == nil {
		out.SurrenderCharge, errs[7] = out.SurrenderCharge.For(p)
	}
	out.PartialWithdrawal, errs[8] = u.PartialWithdrawal.For(p)
	out.PremiumPersistency, errs[9] = u.PremiumPersistency.For(p)
	out.PartialWithdrawalIndex, out.PremiumPersistencyIndex = ListIndexFor(u.PartialWithdrawal, p), ListIndexFor(u.PremiumPersistency, p)
	out.CommissionUpToTarget, errs[10] = u.CommissionUpToTarget.For(p)
	out.CommissionExcess, errs[11] = u.CommissionExcess.For(p)
	var errLoad [3]error
	if u.HasLoadSplit {
		out.PremiumLoadUpToTarget, errLoad[0] = u.PremiumLoadUpToTarget.For(p)
		out.PremiumLoadExcess, errLoad[1] = u.PremiumLoadExcess.For(p)
	}
	out.PerPremiumCharge, errLoad[2] = u.PerPremiumCharge.For(p)
	var errBonus, errCorridor error
	out.AVBonus, errBonus = u.AVBonus.For(p)
	out.AVBonusIndex = ListIndexFor(u.AVBonus, p)
	out.Corridor, errCorridor = u.Corridor.For(p)
	if err := errors.Join(append(errLoad[:], errBonus, errCorridor)...); err != nil {
		return nil, err
	}
	if err := errors.Join(append(errs[:], u.resolveSecondaryGuarantees(p, out))...); err != nil {
		return nil, err
	}
	if err := u.resolveScalars(p, out); err != nil {
		return nil, err
	}
	if err := u.resolveGuaranteed(p, out); err != nil {
		return nil, err
	}
	return out, nil
}

// resolveScalars resolves the basis' single-number keys for a policy into
// out: the rates as they are, the whole numbers (checked whole by
// validate, Validate) as ints. A key a basis built in Go leaves unset is
// its default (NetCashValueTriggerFromPolicyYear 1, the others 0).
func (u *UniversalLife) resolveScalars(p Policy, out *PolicyUniversalLife) error {
	var errs [6]error
	out.NARDiscountRate, errs[0] = u.NARDiscountRate.For(p)
	out.DeficitInterestRate, errs[1] = u.DeficitInterestRate.For(p)
	whole := func(v Varying[float64], def int, dst *int, i int) {
		*dst = def
		if v.IsSet() {
			var x float64
			x, errs[i] = v.For(p)
			*dst = int(x)
		}
	}
	whole(u.PremiumStopAge, 0, &out.PremiumStopAge, 2)
	whole(u.GracePeriodMonths, 0, &out.GracePeriodMonths, 3)
	whole(u.NetCashValueTriggerFromPolicyYear, 1, &out.NetCashValueTriggerFromPolicyYear, 4)
	whole(u.MaturityAge, 0, &out.maturityAge, 5)
	return errors.Join(errs[:]...)
}

// resolveGuaranteed resolves the maximum COI table and charges for a policy
// into out (whose COI table is resolved), checking the table has a row for
// the issue age and reaches the maturity age.
func (u *UniversalLife) resolveGuaranteed(p Policy, out *PolicyUniversalLife) error {
	g, pg := &u.Guaranteed, &out.Guaranteed
	if !u.GuaranteedCOITable.IsSet() && !g.Any() {
		return nil
	}
	var errs [8]error
	if u.GuaranteedCOITable.IsSet() {
		key := u.GuaranteedCOITable.key()
		t, err := u.GuaranteedCOITable.For(p)
		if err == nil {
			t, err = t.ForPolicy(key, p)
		}
		switch {
		case err != nil:
			errs[0] = err
		case t == nil:
		default:
			out.GuaranteedCOITable, pg.Set = t, pg.Set|MaxCOI
			if _, err := t.QxStrict(p.IssueAge, 1); err != nil {
				errs[0] = fmt.Errorf("%s: %s: %w", key, t.Name, err)
			} else if m := out.MaturityAge(); m > 0 && t.LastAge() < m-1 {
				errs[0] = fmt.Errorf("%s: %s ends at age %d, before the maturity age %d (its rates must reach age %d); give a table to the maturity age, or a lower universal_life.maturity_age", key, t.Name, t.LastAge(), m, m-1)
			}
		}
	}
	vec := func(v Varying[[]float64], bit ChargeMaximum, dst *RepeatingVector, i int) {
		if v.IsSet() {
			*dst, errs[i] = v.For(p)
			pg.Set |= bit
		}
	}
	num := func(v Varying[float64], bit ChargeMaximum, dst *float64, i int) {
		if v.IsSet() {
			*dst, errs[i] = v.For(p)
			pg.Set |= bit
		}
	}
	vec(g.PremiumLoad, MaxPremiumLoad, &pg.PremiumLoad, 1)
	if g.PremiumLoadUpToTarget.IsSet() {
		pg.Split = true
		vec(g.PremiumLoadUpToTarget, MaxPremiumLoad, &pg.PremiumLoadUpToTarget, 2)
		vec(g.PremiumLoadExcess, MaxPremiumLoad, &pg.PremiumLoadExcess, 3)
	}
	num(g.PerPremiumCharge, MaxPerPremiumCharge, &pg.PerPremiumCharge, 4)
	num(g.PolicyFeeMonthly, MaxPolicyFee, &pg.PolicyFeeMonthly, 5)
	vec(g.Per1000FaceMonthly, MaxPer1000, &pg.Per1000FaceMonthly, 6)
	num(g.PctOfAVAnnual, MaxPctOfAV, &pg.PctOfAVAnnual, 7)
	return errors.Join(errs[:]...)
}

// MaturityAge is the attained age at which the policy matures: the basis'
// maturity_age, or else the age after the COI table's last, so every rate
// in the table is charged.
func (u *PolicyUniversalLife) MaturityAge() int {
	if u.maturityAge > 0 || u.COITable == nil {
		return u.maturityAge
	}
	return u.COITable.LastAge() + 1
}

type universalLifeFile struct {
	InterestScenarios *string                 `yaml:"interest_scenarios"`                                                  // optional
	Scenario          *int                    `yaml:"scenario" blank:"1" blankclass:"feature"`                             // optional; default 1
	Timing            *float64                `yaml:"timing" deprecated:"cash_flow_timing" blank:"0" blankclass:"feature"` // accepted for one release; cash_flow_timing in projection.yaml
	Crediting         *Varying[creditingFile] `yaml:"crediting"`
	COI               *ulCOIFile              `yaml:"coi"`
	NARDiscountRate   *Varying[float64]       `yaml:"nar_discount_rate" blank:"0" blankclass:"rate"`
	NAROn             *string                 `yaml:"nar_on"`       // optional; blank start_of_month
	PctOfAVOn         *string                 `yaml:"pct_of_av_on"` // optional; default start_of_month
	Charges           *ulChargesFile          `yaml:"charges"`
	SurrenderCharge   *scTableFile            `yaml:"surrender_charge_per_1000"`
	SCGrading         *string                 `yaml:"surrender_charge_grading"`                                                        // optional; default annual
	PartialWithdrawal *Varying[[]float64]     `yaml:"partial_withdrawal_by_policy_year" read:"monthly" blank:"0" blankclass:"feature"` // optional; default none
	// PartialWithdrawalTable is the shares from a table file
	// (ratetable.go), in place of PartialWithdrawal.
	PartialWithdrawalTable *rateTableFile      `yaml:"partial_withdrawal_table" form:"block" read:"monthly"`
	AVBonus                *Varying[[]float64] `yaml:"account_value_bonus_pct_by_policy_year" read:"monthly" blank:"0" blankclass:"additive"`                                           // optional; default none
	PremiumPersistency     *Varying[[]float64] `yaml:"premium_persistency_by_policy_year" read:"monthly" blank:"1" blankclass:"multiplicative" blankhelp:"all scheduled premiums paid"` // optional; default [1], every premium paid
	PremiumStopAge         *Varying[float64]   `yaml:"premium_stop_age" blank:"0" blankclass:"feature"`                                                                                 // optional; default none
	Corridor               *tableRef           `yaml:"corridor" indexes:"attained_age" index_scope:"policy"`                                                                            // gpt, none, or a table by attained age (holding the nearest row outside it)
	MaturityAge            *Varying[float64]   `yaml:"maturity_age" blank:"COI table end" blankclass:"feature"`                                                                         // optional; default the COI table's end
	LapseTrigger           *string             `yaml:"lapse_trigger"`                                                                                                                   // optional; default account_value
	GracePeriodMonths      *Varying[float64]   `yaml:"grace_period_months" blank:"0" blankclass:"feature"`                                                                              // optional; default 0
	NCVTriggerFromYear     *Varying[float64]   `yaml:"net_cash_value_trigger_from_policy_year" blank:"1" blankclass:"feature"`                                                          // optional; default 1
	CommissionsOnPremium   *ulCommissionsFile  `yaml:"commissions_on_premium"`
	SecondaryGuarantees    []sgFile            `yaml:"secondary_guarantees"`                                  // optional
	SecondaryGuarantee     *sgFile             `yaml:"secondary_guarantee" deprecated:"secondary_guarantees"` // accepted for one release
	SGTestFrequency        *string             `yaml:"test_frequency"`                                        // optional; default monthly
	ZeroAVLapse            *Varying[[]float64] `yaml:"-"`                                                     // lapse.when_guaranteed_zero_av_by_policy_year (LoadBasis)
	LapseScalarWhileHeld   *Varying[float64]   `yaml:"-"`                                                     // lapse.scalar_while_guaranteed (LoadBasis)
	ZeroAVCharges          *string             `yaml:"zero_av_charges"`                                       // optional; default waive
	DeficitInterestRate    *Varying[float64]   `yaml:"deficit_interest_rate" blank:"0" blankclass:"rate"`     // optional, with deficit; default 0
}

// UnmarshalYAML rejects the keys of features that are hooks only, with a
// clear error, then decodes the block strictly.
func (f *universalLifeFile) UnmarshalYAML(unmarshal func(any) error) error {
	var keys map[string]any
	if err := unmarshal(&keys); err == nil {
		var errs []error
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			if msg, ok := notYetSupported[k]; ok {
				errs = append(errs, fmt.Errorf("universal_life.%s: %s", k, msg))
			}
		}
		if err := errors.Join(errs...); err != nil {
			return err
		}
	}
	type plain universalLifeFile
	return unmarshal((*plain)(f))
}

// loadSplit checks a charge set's premium load, its keys at pre in the
// block (charges, charges.guaranteed, or the block itself for ""): the
// whole load (premium_load_by_policy_year) or the split at target
// (premium_load_up_to_target_by_policy_year and
// premium_load_excess_by_policy_year, both), not both. With emptyIsNone a
// whole load of [] (for every rule) beside the split is none, as the key
// left out; without, any whole load is refused there. It reports whether the
// load is split (both parts, and no whole load refused).
func loadSplit(b *block, pre string, whole, upTo, excess *Varying[[]float64], emptyIsNone bool) bool {
	at := func(k string) string {
		if pre == "" {
			return k
		}
		return pre + "." + k
	}
	switch up, ex := upTo != nil, excess != nil; {
	case up != ex:
		b.addf("%s and premium_load_excess_by_policy_year: give both or neither", at("premium_load_up_to_target_by_policy_year"))
		return false
	case !up:
		return false
	}
	if whole != nil && (!emptyIsNone || slices.ContainsFunc(whole.Values(), func(xs []float64) bool { return len(xs) > 0 })) {
		const msg = "give premium_load_by_policy_year or the load split at target (premium_load_up_to_target_by_policy_year and premium_load_excess_by_policy_year), not both"
		if pre == "" {
			b.errorf("%s", msg)
		} else {
			b.addf("%s: %s", pre, msg)
		}
		return false
	}
	return true
}

// build checks the block; table and interest scenario paths are relative to
// the YAML file at base.
func (f *universalLifeFile) build(src *scenarioSource, base string) (*UniversalLife, error) {
	const key = "universal_life"
	u := &UniversalLife{Scenario: 1}
	b := &block{key: key}
	u.Scenario = yamlx.DeclaredValue(f, "Scenario", f.Scenario, u.Scenario)
	u.Timing = f.Timing
	if f.Crediting == nil { // blank: every key of it blank
		f.Crediting = &Varying[creditingFile]{}
		*f.Crediting = Flat(creditingFile{})
	}
	{
		var err error
		u.Crediting, err = buildCrediting(*f.Crediting, key)
		b.add(err)
	}
	var coiPaths, maxCOIPaths Varying[string]
	if f.COI == nil { // blank: every key of it blank
		f.COI = &ulCOIFile{}
	}
	{
		if f.COI.Table != nil {
			coiPaths = tablePaths(f.COI.Table).Named(b.at("coi.table"))
		}
		u.COIScalar = orNone(b, f.COI.Scalar, "coi.scalar", 1) // blank: 1 × the table
		u.COIAdditive = optional(b, f.COI.Additive, "coi.additive", 0).Named(b.at("coi.additive"))
		u.COIRating = optional(b, f.COI.Rating, "coi.rating", 1).Named(b.at("coi.rating"))
		u.COIFlatExtra = optional(b, f.COI.FlatExtra, "coi.flat_extra", 0).Named(b.at("coi.flat_extra"))
		u.COIRateBasis = choice(b, f.COI.RateBasis, "coi.rate_basis", COIAnnualDividedBy12, COIAnnualDividedBy12, COIMonthlyPer1000, COIAnnualConstantForce)
		maxCOIPaths = given(b, tablePaths(f.COI.GuaranteedTable), "coi.guaranteed_table")
		if f.COI.GuaranteedRateBasis != nil && f.COI.GuaranteedTable == nil {
			b.addf("coi.guaranteed_rate_basis is the guaranteed COI table's rate basis: give coi.guaranteed_table, or leave the rate basis out")
		}
		u.GuaranteedCOIRateBasis = choice(b, f.COI.GuaranteedRateBasis, "coi.guaranteed_rate_basis", u.COIRateBasis, COIAnnualDividedBy12, COIMonthlyPer1000, COIAnnualConstantForce)
	}
	u.NARDiscountRate = optional(b, f.NARDiscountRate, "nar_discount_rate", 0).Named(b.at("nar_discount_rate")) // blank: 0
	u.NAROn = choice(b, f.NAROn, "nar_on", NAROnStartOfMonth, NAROnStartOfMonth, NAROnAfterPremium, NAROnAfterPremiumAndCharges)
	u.PctOfAVOn = choice(b, f.PctOfAVOn, "pct_of_av_on", PctOfAVOnStartOfMonth, PctOfAVOnStartOfMonth, PctOfAVOnAfterPremium, PctOfAVOnAfterPremiumAndCOI)
	if f.Charges == nil { // blank: every key of it blank
		f.Charges = &ulChargesFile{}
	}
	if c := f.Charges; c != nil {
		// The load split at target, in place of premium_load_by_policy_year
		// (which may then be left out, or [] for none).
		if u.HasLoadSplit = loadSplit(b, "charges", c.PremiumLoad, c.LoadUpToTarget, c.LoadExcess, true); u.HasLoadSplit {
			u.PremiumLoadUpToTarget = orNone(b, c.LoadUpToTarget, "charges.premium_load_up_to_target_by_policy_year", []float64{})
			u.PremiumLoadExcess = orNone(b, c.LoadExcess, "charges.premium_load_excess_by_policy_year", []float64{})
			u.PremiumLoad = Flat([]float64{}).Named(b.at("charges.premium_load_by_policy_year"))
		} else {
			u.PremiumLoad = orNone(b, c.PremiumLoad, "charges.premium_load_by_policy_year", []float64{})
		}
		u.PerPremiumCharge = optional(b, c.PerPremiumCharge, "charges.per_premium_charge", 0).Named(b.at("charges.per_premium_charge"))
		u.PolicyFeeMonthly = orNone(b, c.PolicyFeeMonthly, "charges.policy_fee_monthly", 0)
		u.Per1000FaceMonthly = orNone(b, c.Per1000FaceMonthly, "charges.per_1000_face_monthly_by_policy_year", []float64{})
		u.PctOfAVAnnual = orNone(b, c.PctOfAVAnnual, "charges.pct_of_av_annual", 0)
		u.Per1000On = choice(b, c.Per1000On, "charges.per_1000_on", Per1000OnCurrentFace, Per1000OnCurrentFace, Per1000OnInitialFace, Per1000OnGreaterOf)
		if g := c.Guaranteed; g != nil {
			const at = "charges.guaranteed."
			m := &u.Guaranteed
			m.PremiumLoad = given(b, g.PremiumLoad, at+"premium_load_by_policy_year")
			// A maximum whole load is refused beside the split, even []: here
			// [] is a maximum of 0, not none.
			switch split := loadSplit(b, "charges.guaranteed", g.PremiumLoad, g.LoadUpToTarget, g.LoadExcess, false); {
			case split && !u.HasLoadSplit:
				b.addf("%s", at+"premium_load_up_to_target_by_policy_year and premium_load_excess_by_policy_year cap a load split at target, and charges.premium_load_by_policy_year is not split; give charges.guaranteed.premium_load_by_policy_year")
			case split:
				m.PremiumLoadUpToTarget = given(b, g.LoadUpToTarget, at+"premium_load_up_to_target_by_policy_year")
				m.PremiumLoadExcess = given(b, g.LoadExcess, at+"premium_load_excess_by_policy_year")
			}
			m.PerPremiumCharge = given(b, g.PerPremiumCharge, at+"per_premium_charge")
			m.PolicyFeeMonthly = given(b, g.PolicyFeeMonthly, at+"policy_fee_monthly")
			m.Per1000FaceMonthly = given(b, g.Per1000FaceMonthly, at+"per_1000_face_monthly_by_policy_year")
			m.PctOfAVAnnual = given(b, g.PctOfAVAnnual, at+"pct_of_av_annual")
		}
	}
	var scPaths Varying[string]
	if f.SurrenderCharge != nil && f.SurrenderCharge.Table != nil {
		scPaths = tablePaths(f.SurrenderCharge.Table).Named(b.at("surrender_charge_per_1000.table"))
	}
	// Left out: no withdrawals, and every planned premium paid ([1]; an
	// empty persistency, for every policy or in one rule, is every premium
	// paid too, premiumShare in projection). An explicit [0] is none paid.
	u.PartialWithdrawal = optional(b, f.PartialWithdrawal, "partial_withdrawal_by_policy_year", []float64{})
	u.PremiumPersistency = optional(b, f.PremiumPersistency, "premium_persistency_by_policy_year", []float64{1})
	if f.AVBonus != nil { // [] for every policy is none, as the key left out
		u.AVBonus = orNone(b, f.AVBonus, "account_value_bonus_pct_by_policy_year", []float64{})
		if !u.AVBonus.ReadsInforce() && !slices.ContainsFunc(u.AVBonus.Values(), func(x []float64) bool { return len(x) > 0 }) {
			u.AVBonus = Varying[[]float64]{}
		}
	}
	u.PremiumStopAge = optional(b, f.PremiumStopAge, "premium_stop_age", 0).Named(b.at("premium_stop_age"))
	u.MaturityAge = optional(b, f.MaturityAge, "maturity_age", 0).Named(b.at("maturity_age"))
	u.SurrenderChargeGrading = choice(b, f.SCGrading, "surrender_charge_grading", SCGradingAnnual, SCGradingAnnual, SCGradingMonthly)
	u.LapseTrigger = choice(b, f.LapseTrigger, "lapse_trigger", LapseOnAccountValue, LapseOnAccountValue, LapseOnNetCashValue)
	u.GracePeriodMonths = optional(b, f.GracePeriodMonths, "grace_period_months", 0).Named(b.at("grace_period_months"))
	u.NetCashValueTriggerFromPolicyYear = optional(b, f.NCVTriggerFromYear, "net_cash_value_trigger_from_policy_year", 1).Named(b.at("net_cash_value_trigger_from_policy_year"))
	{ // blank: none
		c := f.CommissionsOnPremium
		if c == nil {
			c = &ulCommissionsFile{}
		}
		u.CommissionUpToTarget = orNone(b, c.UpToTarget, "commissions_on_premium.up_to_target_by_policy_year", []float64{})
		u.CommissionExcess = orNone(b, c.Excess, "commissions_on_premium.excess_by_policy_year", []float64{})
	}
	if err := errors.Join(b.errs...); err != nil {
		return nil, err
	}

	// Each table file is read once, however many rules use it.
	var err error
	if u.COITable, err = loadCOITables(coiPaths, base, b.at("coi.table")); err != nil {
		return nil, fmt.Errorf("%s.coi.table: %w", key, err)
	}
	if maxCOIPaths.IsSet() { // a blank table: no maximum
		if u.GuaranteedCOITable, err = mapVarying(maxCOIPaths, blankNone(cached(base, LoadCOITableCSV))); err != nil {
			return nil, fmt.Errorf("%s.coi.guaranteed_table: %w", key, err)
		}
	}
	if !scPaths.IsSet() { // blank: no surrender charge
		u.SurrenderCharge = Flat(noSurrenderCharge()).Named(b.at("surrender_charge_per_1000.table"))
	} else if u.SurrenderCharge, err = mapVarying(scPaths, blankAs(cached(base, LoadSurrenderChargeCSV), noSurrenderCharge)); err != nil {
		return nil, fmt.Errorf("%s.surrender_charge_per_1000.table: %w", key, err)
	}
	corridor := ""
	if f.Corridor != nil {
		corridor = strings.TrimSpace(string(*f.Corridor))
	}
	switch c := corridor; CorridorKind(strings.ToLower(c)) {
	case CorridorGPT, CorridorNone:
		u.Corridor.Kind = CorridorKind(strings.ToLower(c))
	default:
		if c == "" { // blank: no corridor
			u.Corridor.Kind = CorridorNone
			break
		}
		if u.Corridor, err = LoadCorridorCSV(TablePath(base, c)); err != nil {
			return nil, fmt.Errorf("%s.corridor: %w", key, err)
		}
		u.Corridor.key = key + ".corridor"
	}
	if u.InterestRates, err = loadInterestScenarios(src, base, key, f.InterestScenarios, f.Scenario, &u.Scenario); err != nil {
		return nil, err
	}
	if err := u.buildSecondaryGuarantees(sgBlock{Guarantees: f.SecondaryGuarantees, Singular: f.SecondaryGuarantee,
		TestFrequency: f.SGTestFrequency, ZeroAVLapse: f.ZeroAVLapse, ScalarWhileHeld: f.LapseScalarWhileHeld,
		ZeroAVCharges: f.ZeroAVCharges, DeficitRate: f.DeficitInterestRate}, base); err != nil {
		return nil, err
	}
	return u, u.validate()
}

func (u *UniversalLife) validate() error {
	const key = "universal_life"
	errs := validateFixedAccount(key, key+".crediting", u.InterestRates, u.Scenario, &u.Crediting, nil)
	if t := u.Timing; t != nil {
		errs = append(errs, checkTiming(key, *t))
	}
	errs = append(errs, NonNegative(&u.COIScalar, key+".coi.scalar")...)
	errs = append(errs, u.COIAdditive.Validate(func(a float64) error {
		if math.IsNaN(a) || math.IsInf(a, 0) {
			return fmt.Errorf("%s.coi.additive = %v must be a number", key, a)
		}
		return nil
	})...)
	errs = append(errs, Check(&u.COIRating, key+".coi.rating", yamlx.Positive)...)
	errs = append(errs, NonNegative(&u.COIFlatExtra, key+".coi.flat_extra")...)
	errs = append(errs, Check(&u.NARDiscountRate, key+".nar_discount_rate", yamlx.AboveMinusOne)...)
	errs = append(errs, NonNegative(&u.PolicyFeeMonthly, key+".charges.policy_fee_monthly")...)
	errs = append(errs, InRange(&u.PctOfAVAnnual, key+".charges.pct_of_av_annual", 0, 1)...)
	errs = append(errs, NonNegative(&u.PerPremiumCharge, key+".charges.per_premium_charge")...)
	g := &u.Guaranteed
	errs = append(errs, NonNegative(&g.PolicyFeeMonthly, key+".charges.guaranteed.policy_fee_monthly")...)
	errs = append(errs, InRange(&g.PctOfAVAnnual, key+".charges.guaranteed.pct_of_av_annual", 0, 1)...)
	errs = append(errs, NonNegative(&g.PerPremiumCharge, key+".charges.guaranteed.per_premium_charge")...)
	// Every rate by policy year is in [lo, hi].
	for _, c := range []struct {
		v      Varying[[]float64]
		name   string
		lo, hi float64
		hint   string
	}{
		{u.PremiumLoad, "charges.premium_load_by_policy_year", 0, 1, ""},
		{u.PremiumLoadUpToTarget, "charges.premium_load_up_to_target_by_policy_year", 0, 1, ""},
		{u.PremiumLoadExcess, "charges.premium_load_excess_by_policy_year", 0, 1, ""},
		{u.Per1000FaceMonthly, "charges.per_1000_face_monthly_by_policy_year", 0, 1000, "a monthly charge per 1,000 of face"},
		{g.PremiumLoad, "charges.guaranteed.premium_load_by_policy_year", 0, 1, ""},
		{g.PremiumLoadUpToTarget, "charges.guaranteed.premium_load_up_to_target_by_policy_year", 0, 1, ""},
		{g.PremiumLoadExcess, "charges.guaranteed.premium_load_excess_by_policy_year", 0, 1, ""},
		{g.Per1000FaceMonthly, "charges.guaranteed.per_1000_face_monthly_by_policy_year", 0, 1000, "a monthly charge per 1,000 of face"},
		{u.PartialWithdrawal, "partial_withdrawal_by_policy_year", 0, 1, ""},
		{u.AVBonus, "account_value_bonus_pct_by_policy_year", 0, 1, "an annual rate: 0.0025 = 25 bp"},
		{u.PremiumPersistency, "premium_persistency_by_policy_year", 0, 1, ""},
		{u.CommissionUpToTarget, "commissions_on_premium.up_to_target_by_policy_year", 0, 2, "use a decimal: 0.9 = 90%"},
		{u.CommissionExcess, "commissions_on_premium.excess_by_policy_year", 0, 2, "use a decimal: 0.9 = 90%"},
	} {
		for _, xs := range c.v.Values() {
			errs = append(errs, yamlx.Hint(yamlx.Withins(key+"."+c.name, xs, c.lo, c.hi), c.hint))
		}
	}
	errs = append(errs, WholeNumber(&u.PremiumStopAge, key+".premium_stop_age", yamlx.NonNegativeInt, "0 means none")...)
	errs = append(errs, WholeNumber(&u.GracePeriodMonths, key+".grace_period_months", yamlx.NonNegativeInt, "0 means none")...)
	errs = append(errs, WholeNumber(&u.NetCashValueTriggerFromPolicyYear, key+".net_cash_value_trigger_from_policy_year", yamlx.PositiveInt, "1 means from issue")...)
	errs = append(errs, WholeNumber(&u.MaturityAge, key+".maturity_age", yamlx.NonNegativeInt, "0 means the COI table's end")...)
	return errors.Join(errs...)
}

// maxWholeNumber bounds a whole-number assumption, so its conversion to
// int is exact.
const maxWholeNumber = 1 << 31

// WholeNumber checks a whole-number assumption held as a number (an age, a
// count of months or years) on every value it takes, a value read from the
// in-force file too (Validate): "<key> = <x> must be a whole number", else
// check on it as an int, its error with hint (yamlx.Hint).
func WholeNumber(v *Varying[float64], key string, check func(string, int) error, hint string) []error {
	return v.Validate(func(x float64) error {
		if math.IsNaN(x) || math.IsInf(x, 0) || x != math.Trunc(x) || math.Abs(x) >= maxWholeNumber {
			return fmt.Errorf("%s = %v must be a whole number", key, x)
		}
		return yamlx.Hint(check(key, int(x)), hint)
	})
}

// LoadSurrenderChargeCSV reads a surrender charge per 1,000 table (see
// SurrenderChargeTable): charges from 0 to 1,000.
func LoadSurrenderChargeCSV(path string) (*SurrenderChargeTable, error) {
	st, err := readStandard(path, scSpec)
	if err != nil {
		return nil, err
	}
	path = st.tab.file // the file, its between read
	return standardOf(st, func(g *stdGrid) (*SurrenderChargeTable, error) {
		return &SurrenderChargeTable{Name: path, MinIssueAge: g.ax[0].first, grid: g}, nil
	}, noSurrenderCharge(), func(k *stdKeyed[*SurrenderChargeTable]) *SurrenderChargeTable {
		return &SurrenderChargeTable{Name: path, keyed: k}
	})
}

// LoadCorridorCSV reads a corridor table (see Corridor): factors of at
// least 1 by attained age.
func LoadCorridorCSV(path string) (Corridor, error) {
	st, err := readStandard(path, corridorSpec)
	if err != nil {
		return Corridor{}, err
	}
	path = st.tab.file // the file, its between read
	return standardOf(st, func(g *stdGrid) (Corridor, error) {
		if g.alternative {
			return Corridor{Kind: CorridorTable, Table: path, grid: g}, nil
		}
		return Corridor{Kind: CorridorTable, Table: path, StartAge: g.ax[0].first, Factors: g.cells}, nil
	}, Corridor{Kind: CorridorNone}, func(k *stdKeyed[Corridor]) Corridor {
		return Corridor{Kind: CorridorTable, Table: path, keyed: k}
	})
}

// ReadPremiumPersistency reads a universal life block's share of the
// planned premium paid by policy year (premium_persistency_by_policy_year,
// a varying list, the only key), as the loader does: left out, [1] (every
// planned premium paid; empty is the same); each share in [0, 1]. For the
// GUI's read-back.
func ReadPremiumPersistency(raw []byte) (Varying[[]float64], error) {
	var f struct {
		Persistency *Varying[[]float64] `yaml:"premium_persistency_by_policy_year" blank:"1" blankclass:"multiplicative" blankhelp:"all scheduled premiums paid"`
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := yamlx.Decode(raw, &f); err != nil {
			return Varying[[]float64]{}, err
		}
	}
	b := &block{}
	v := optional(b, f.Persistency, "premium_persistency_by_policy_year", []float64{1})
	for _, xs := range v.Values() {
		b.add(yamlx.Withins("premium_persistency_by_policy_year", xs, 0, 1))
	}
	return v, errors.Join(b.errs...)
}

// ulCOIFile is the universal_life block's coi key.
type ulCOIFile struct {
	Table     *Varying[tableRef] `yaml:"table"`
	Scalar    *Varying[float64]  `yaml:"scalar" blank:"1" blankclass:"multiplicative"`
	Additive  *Varying[float64]  `yaml:"additive" blank:"0" blankclass:"additive"` // optional; default 0
	RateBasis *string            `yaml:"rate_basis"`                               // optional; default annual_divided_by_12
	// The policy's table rating and flat extra, on every COI table.
	Rating    *Varying[float64] `yaml:"rating" blank:"1" blankclass:"multiplicative"` // optional; default 1
	FlatExtra *Varying[float64] `yaml:"flat_extra" blank:"0" blankclass:"feature"`    // optional; default 0
	// The contract's maximum COI rates, and what they are.
	GuaranteedTable     *Varying[tableRef] `yaml:"guaranteed_table"`      // optional; default none
	GuaranteedRateBasis *string            `yaml:"guaranteed_rate_basis"` // optional, with guaranteed_table; default rate_basis
}

// ulChargesFile is the universal_life block's charges key.
type ulChargesFile struct {
	PremiumLoad        *Varying[[]float64] `yaml:"premium_load_by_policy_year" blank:"0" blankclass:"additive"`
	LoadUpToTarget     *Varying[[]float64] `yaml:"premium_load_up_to_target_by_policy_year" blank:"0" blankclass:"additive"` // optional, with excess, in place of premium_load_by_policy_year
	LoadExcess         *Varying[[]float64] `yaml:"premium_load_excess_by_policy_year" blank:"0" blankclass:"additive"`
	PerPremiumCharge   *Varying[float64]   `yaml:"per_premium_charge" blank:"0" blankclass:"feature"` // optional; default 0
	PolicyFeeMonthly   *Varying[float64]   `yaml:"policy_fee_monthly" blank:"0" blankclass:"additive"`
	Per1000FaceMonthly *Varying[[]float64] `yaml:"per_1000_face_monthly_by_policy_year" blank:"0" blankclass:"feature"`
	PctOfAVAnnual      *Varying[float64]   `yaml:"pct_of_av_annual" blank:"0" blankclass:"additive"`
	Per1000On          *string             `yaml:"per_1000_on"` // optional; default current_face
	Guaranteed         *struct {
		PremiumLoad        *Varying[[]float64] `yaml:"premium_load_by_policy_year" blank:"0" blankclass:"additive"`              // optional; or the split parts
		LoadUpToTarget     *Varying[[]float64] `yaml:"premium_load_up_to_target_by_policy_year" blank:"0" blankclass:"additive"` // optional, with excess and a split current load
		LoadExcess         *Varying[[]float64] `yaml:"premium_load_excess_by_policy_year" blank:"0" blankclass:"additive"`
		PerPremiumCharge   *Varying[float64]   `yaml:"per_premium_charge" blank:"0" blankclass:"feature"`                   // optional
		PolicyFeeMonthly   *Varying[float64]   `yaml:"policy_fee_monthly" blank:"0" blankclass:"additive"`                  // optional
		Per1000FaceMonthly *Varying[[]float64] `yaml:"per_1000_face_monthly_by_policy_year" blank:"0" blankclass:"feature"` // optional
		PctOfAVAnnual      *Varying[float64]   `yaml:"pct_of_av_annual" blank:"0" blankclass:"additive"`                    // optional
	} `yaml:"guaranteed"` // optional; default no maximums
}

// ulCommissionsFile is the universal_life block's commissions_on_premium key.
type ulCommissionsFile struct {
	UpToTarget *Varying[[]float64] `yaml:"up_to_target_by_policy_year" blank:"0" blankclass:"feature"`
	Excess     *Varying[[]float64] `yaml:"excess_by_policy_year" blank:"0" blankclass:"feature"`
}
