package projection

// Guaranteed lifetime withdrawal benefit (GLWB) rider on a fixed deferred
// annuity (fda.go) or a fixed indexed annuity (fia.go): the LivingBenefit
// hook (livingbenefit.go), built from the basis' glwb block
// (assumptions/glwb.go) and the record's glwb_ fields.
//
// Utilization is an expected value, not a decrement: a cell (model point)
// is a mix of contracts that have started their lifetime withdrawals, a
// share u, and contracts that have not, 1 − u. u is the basis' cumulative
// utilization at the attained age (or policy year), or 1 for a record whose
// withdrawals had started by the valuation date. A cell whose u is strictly
// between 0 and 1 in some month is projected as two account value pools,
// not withdrawing and withdrawing, each a contract with this rider at u = 0
// or u = 1, the month's starters moving from one to the other
// (glwbpools.go); what follows is the rider on one pool, or on a cell whose
// u is only ever 0 or 1 (where the arithmetic for a u in between is the
// rider's own, unused by the projection). The rider keeps, per policy of the
// cell:
//
//	B   the benefit base of a contract not yet withdrawing (and R, its
//	    simple roll-up base)
//	S   the benefit base of the withdrawing share, summed over the share
//	    (S ÷ u per withdrawing contract)
//	A   the guaranteed annual amount of the withdrawing share, summed: each
//	    month's new starters, a share Δu, lock the withdrawal percentage at
//	    their attained age on B: S += Δu × B, A += Δu × pct(age) × B, pct
//	    withdrawal_pct_by_age at the age, or withdrawal_pct_table at the age
//	    and the years waited (whole policy years from issue; for a record
//	    withdrawing at the valuation date, glwb_start_age − issue age)
//
// The cell's benefit base is (1 − u) × B + S. Each month, in this order:
//   - at a policy anniversary (the start of a policy month that is a whole
//     number of years from issue) after the valuation date, the first day of
//     the projection included: the record's benefit base is the one at the
//     valuation date, after the anniversaries that began on or before it (a
//     policy month below PaidMonths) and before one on the projection start:
//     the roll-up, then the ratchet.
//     Roll-up, at roll_up.rate for the first roll_up.years anniversaries
//     counted from issue or from the valuation date: compound B × (1 +
//     rate), or simple B + rate × R, where R is the base the roll-up runs on
//     (the premiums, reset to the base on a ratchet; at the valuation date
//     rebuilt as B ÷ (1 + rate × the roll-up years elapsed: the
//     anniversaries that began on or before it, min(years, ⌊(PaidMonths −
//     1) ÷ 12⌋)) when counted from issue); or credited_interest_multiple,
//     B × (1 + rate + multiplier × i), i the policy year's credited rate
//     (Credited: the month's credited rates since the last anniversary,
//     compounded, at least 0).
//     The withdrawing share rolls up too (S and A by the same factor)
//     unless until_first_withdrawal. Before it, with income_increase
//     credited_interest, A × (1 + multiplier × i) (multiplier 1 for other
//     roll-ups). Ratchet (annual): B = max(B, AV); with
//     ratchet_after_withdrawals, when AV is above S ÷ u, S and A scale up
//     by AV ÷ (S ÷ u), as if every withdrawing contract had the same base
//     (an approximation: their bases differ by when they started); A by the
//     larger of that and the income increase, never both;
//   - premiums add to every base (B, R, S, and A at the share's own
//     percentage), × (1 + benefit_base_bonus_pct) in the first
//     benefit_base_bonus_months policy months;
//   - new starters, as above, none before income_available (the policy
//     years and attained age it names);
//   - the rider's withdrawal, A × efficiency ÷ 12, taken from the account
//     value at τ with the basis' partial withdrawal, and the fee, fee_pct ×
//     the cell's benefit base ÷ 12 (fee_base account_value: × the account
//     value after the month's premium), with its fees (none once the
//     account value is 0, nor from policy year fee_years + 1); with
//     fee_timing annual, the year's fee × 12 in the last month of each
//     policy year instead;
//   - excess withdrawals: the basis' partial withdrawal is an excess for a
//     contract not yet withdrawing, and beyond the unused part of the
//     guaranteed amount (A ÷ u × (1 − efficiency) ÷ 12) for one that is. Pro
//     rata reduces each base and A by the excess's share of the account
//     value then; dollar for dollar takes the excess off the base and scales
//     A with it.
//
// Dynamic lapse: the surrender rate × lapse_factor_by_moneyness at the
// moneyness (the cell's benefit base ÷ AV, both at the start of the month,
// before the month's premium and an anniversary's roll-up or ratchet; 1 in
// the issue month), capped at 1; 1 without a table. At a zero AV with a positive base the factor is the table's last
// point's (the most in the money); with no base either it is 1. The
// Moneyness column is the point the factor is read at. Contracts withdrawing
// at a zero account value never surrender.
//
// Exhaustion (of a pool: a withdrawing pool keeps all its contracts, u = 1;
// a not-withdrawing one lapses them): in the first month the account value
// after the month's premium, the rider's withdrawal and the charges is 0 or
// below, the
// withdrawing share u of the contracts left after that month's deaths,
// surrenders and annuitizations stays in force at a zero account value
// (GLWB is a PartialGuarantee); the rest lapse with nothing paid, as a zero
// account value contract without a rider would. From then on every contract
// in force is withdrawing: per contract, the guaranteed amount is A ÷ u. In
// that month the company pays the part of the rider's withdrawal the account
// value could not (the withdrawal × the policies in force at the start of
// the month, less what the account paid). In every later month the contract
// is in the paying state: a continuing roll-up still applies at eligible
// anniversaries (no credited interest, ratchet or credited income increase).
// The company pays the guaranteed amount × efficiency
// ÷ 12 per contract in force at the start of the month, at τ, for life,
// through CashFlows.AnnuityPayments; no premium is paid (and so no
// commission or premium expense), the fee stops, there are no surrenders,
// partial withdrawals or annuitizations, and the cash value, the minimum cash
// value's included, is 0. A record withdrawing (glwb_withdrawals_started Y)
// at a zero account value at the valuation date is in the paying state from
// the first projection month, with no cash value at the valuation date.
// Mortality continues; the rider pays no death benefit, and on death the
// account value is paid as without it. A month's payments are the company's
// (the PVs, reserves on cash flows, reinsurance and statements take them as
// annuity payments).
//
// A basis whose glwb block is a list of designs gives each record the design
// its glwb_rider names (glwbDesign), or none; its results carry the design's
// name, and a group's aggregate keeps each design's beside its total
// (GLWBAggregate.ByDesign).
//
// Not modeled: joint lives (lives: joint is rejected), spousal
// continuation, step-up elections, an income doubler, a benefit base paid
// on death, rider reserves (VM-21/22) and hedging.

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// GLWBFlows are a GLWB rider's results by projection month. Amounts are for
// all policies of the model point unless they say per policy.
type GLWBFlows struct {
	// BenefitBase is the cell's benefit base per policy, after the month's
	// events; GuaranteedAmount the annual guaranteed amount per withdrawing
	// contract; Utilization the share withdrawing; Moneyness the point the
	// lapse factor is read at: the benefit base ÷ the account value at the
	// start of the month (after the premium in the issue month), the
	// table's last point at a zero account value (0 without a table or a
	// base, and while the company pays).
	BenefitBase, GuaranteedAmount, Utilization, Moneyness []float64
	// Withdrawals are the rider's withdrawals taken from the account value,
	// Fees its fee on the benefit base taken, Payments what the company pays
	// once the account value is exhausted (CashFlows.AnnuityPayments).
	Withdrawals, Fees, Payments []float64
	// ZeroAV is the policies the rider keeps in force at a zero account
	// value at the month-end; BaseEOM the benefit base of the policies in
	// force at the month-end.
	ZeroAV, BaseEOM []float64
	// AVNotWithdrawing and AVWithdrawing are the account value at the
	// month-end of the contracts not yet withdrawing and of those that are
	// (the cell's two pools, glwbpools.go), all policies: memo columns of
	// the detail file, not aggregated.
	AVNotWithdrawing, AVWithdrawing []float64
	// PVPayments is Payments discounted at τ to the projection start.
	PVPayments float64
	// ExhaustedMonth is the projection month the account value ran out (1
	// for the first), 0 when it does not; KeptShare the share of the
	// contracts left then that stayed in force (the share withdrawing).
	ExhaustedMonth int
	KeptShare      float64
	// Design is the design the contract holds, from a list of designs, and
	// DesignOrder its place in the list; "" for one block.
	Design      string
	DesignOrder int
}

// glwbFlowCols are GLWBFlows' monthly columns.
var glwbFlowCols = colSet[GLWBFlows]{
	{"BenefitBase", func(g *GLWBFlows) *[]float64 { return &g.BenefitBase }, nil},
	{"GuaranteedAmount", func(g *GLWBFlows) *[]float64 { return &g.GuaranteedAmount }, nil},
	{"Utilization", func(g *GLWBFlows) *[]float64 { return &g.Utilization }, nil},
	{"Moneyness", func(g *GLWBFlows) *[]float64 { return &g.Moneyness }, nil},
	{"Withdrawals", func(g *GLWBFlows) *[]float64 { return &g.Withdrawals }, nil},
	{"Fees", func(g *GLWBFlows) *[]float64 { return &g.Fees }, nil},
	{"Payments", func(g *GLWBFlows) *[]float64 { return &g.Payments }, nil},
	{"ZeroAV", func(g *GLWBFlows) *[]float64 { return &g.ZeroAV }, nil},
	{"BaseEOM", func(g *GLWBFlows) *[]float64 { return &g.BaseEOM }, nil},
	{"AVNotWithdrawing", func(g *GLWBFlows) *[]float64 { return &g.AVNotWithdrawing }, nil},
	{"AVWithdrawing", func(g *GLWBFlows) *[]float64 { return &g.AVWithdrawing }, nil},
}

func newGLWBFlows(n int) *GLWBFlows {
	f := &GLWBFlows{}
	glwbFlowCols.alloc(f, n)
	return f
}

func (f *GLWBFlows) clone() *GLWBFlows { return cloneFlows(f, glwbFlowCols) }

// GLWB is a guaranteed lifetime withdrawal benefit rider on one contract
// (see the top of this file). Build it with newGLWB.
type GLWB struct {
	g                     *assumptions.PolicyGLWB
	design                string  // the design's name, in a list of designs; "" for one block
	designAt              int     // its place in the list
	feeUntil              int     // the policy month the fee stops (fee_years); past any month for life
	issueAge, start, n    int     // start: the policy month at the projection start
	paid                  int     // the record's PaidMonths: an anniversary in a month before it is in the record
	riderFeeAV, policyFee float64 // the basis' other fees, to split the fees taken
	// The record's opening values.
	base0    float64
	started  bool
	startAge int
	// paysFromStart: the record withdraws at a zero account value at the
	// valuation date, so the company pays from the first projection month.
	paysFromStart bool

	// State per policy of the cell (see the top of this file).
	glwbBase
	anniversaries int     // anniversaries since the projection start
	yearGrowth    float64 // 1 + the rate credited since the last anniversary (or the projection start)
	exhausted     bool    // the account value has run out (the share not withdrawing lapsed)
	exhaustedAt   int     // the policy month it ran out in
	keptAt        float64 // the share kept in force then
	fee, gw       float64 // this month's fee per policy, and guaranteed withdrawal per withdrawing contract (before its excess)
	// pool is which pool of a partially utilized cell the rider is
	// (glwbpools.go); nil for a cell projected as one. uMoved is the
	// not-withdrawing pool's utilization its starters have reached.
	pool   *glwbPool
	uMoved float64
	// uBefore is uMoved before the current month's starters (starting).
	uBefore float64

	// rollUpYears0 is the record's roll-up anniversaries already credited
	// (glwb_roll_up_years), where a roll-up counting from the valuation
	// date starts its count. rollAt is the month a rolled snapshot asks
	// the rider's state at the start of (Engine.ForRoll; 0 without), and
	// rolled that state (rolled_av.go).
	rollUpYears0 int
	amount0      *float64 // the record's guaranteed amount per policy (glwb_guaranteed_amount); nil: pct × base
	utilized0    float64  // the share of the cell already started (glwb_utilization_reached)
	rollUpBase0  *float64 // the simple roll-up's base per policy (glwb_roll_up_base); nil: rebuilt
	rollAt       int
	rolled       GLWBRolled

	// Per policy, by projection month: the rider's and the basis'
	// withdrawals, the rider's fee and the basis' other policy fees (all
	// before any cut at exhaustion), and the company's payment.
	riderW, basisW, fees, otherFees, pay []float64
	runsOut                              []bool // the account value runs out in the month
	flows                                *GLWBFlows
	valuation                            []GLWBValuationPoint
}

// glwbBase is a GLWB rider's state per policy of a cell (see the top of
// this file), and its rules: the opening state, an anniversary's roll-up and
// ratchet, new starters and excess withdrawals. The projection's rider
// (GLWB) and a reserve's rider on one contract's guarantees (GLWBGuarantee,
// glwbguarantee.go) both run on it.
type glwbBase struct {
	b, r     float64 // not yet withdrawing: base and simple roll-up base
	u        float64 // share withdrawing
	s, a, sr float64 // withdrawing share: base, guaranteed annual amount, roll-up base (summed over the share)
}

// newGLWB builds the rider for a contract from its basis' glwb block
// (nil: no rider, and then the record may not give glwb_ values); n is the
// engine's months. avb is the contract's account value basis, its other
// fees. It returns a nil LivingBenefit for no rider.
func newGLWB(mp *ModelPoint, g *assumptions.PolicyGLWB, terms *assumptions.ContractTerms, key string, avb *AccountValueBasis, n int) (LivingBenefit, error) {
	return newGLWBFor(mp, mp.Policy(), g, terms, key, avb, n)
}

// newGLWBFor is newGLWB with the record's policy as the engine resolves it
// (Engine.policyOf, its clock's start set), for a design of a list of them.
func newGLWBFor(mp *ModelPoint, pol assumptions.Policy, g *assumptions.PolicyGLWB, terms *assumptions.ContractTerms, key string, avb *AccountValueBasis, n int) (LivingBenefit, error) {
	t := mp.AccountValue.GLWB
	design, r0 := "", 0
	if len(terms.GLWBDesigns) > 0 { // a list of designs: the one the record's glwb_rider names
		d, err := glwbDesign(mp, terms, key)
		if d == nil || err != nil {
			return nil, err
		}
		if g, err = d.For(pol); err != nil {
			return nil, fmt.Errorf("%s: %s.contract.glwb %s: %w", mp.ID, key, d.Name, err)
		}
		design = d.Name
		for i, x := range terms.GLWBDesigns {
			if x == d {
				r0 = i
			}
		}
	}
	if g == nil {
		if t.set() {
			return nil, fmt.Errorf("%s: glwb_benefit_base, glwb_withdrawals_started, glwb_start_age, glwb_rider and glwb_roll_up_years are for a GLWB rider, and the basis has no %s.contract.glwb", mp.ID, key)
		}
		return nil, nil
	}
	if err := checkRollUpYears(mp, g); err != nil {
		return nil, err
	}
	r := &GLWB{g: g, design: design, designAt: r0, feeUntil: math.MaxInt, issueAge: mp.IssueAge, start: mp.DurationMonths, paid: mp.PaidMonths, n: n, riderFeeAV: avb.RiderFee, policyFee: avb.PolicyFee,
		base0: mp.AccountValue.Value, started: t.WithdrawalsStarted, startAge: mp.IssueAge + mp.DurationMonths/12, rollUpYears0: t.RollUpYears,
		amount0: t.GuaranteedAmount, utilized0: t.Utilized, rollUpBase0: t.RollUpBase}
	if t.BenefitBase != nil {
		r.base0 = *t.BenefitBase
	}
	r.feeUntil = glwbFeeUntil(g)
	r.paysFromStart = r.started && mp.DurationMonths > 0 && mp.AccountValue.Value <= 0
	if t.StartAge != nil {
		if r.startAge = *t.StartAge; r.startAge > mp.IssueAge+mp.DurationMonths/12 {
			return nil, fmt.Errorf("%s: glwb_start_age %d is above the attained age %d at the valuation date", mp.ID, r.startAge, mp.IssueAge+mp.DurationMonths/12)
		}
	}
	if r.started {
		switch {
		case r.startAge < g.IncomeMinAge:
			return nil, fmt.Errorf("%s: glwb_withdrawals_started Y from age %d, below the basis' %s.contract.glwb.income_available.min_age %d", mp.ID, r.startAge, key, g.IncomeMinAge)
		case mp.DurationMonths < g.IncomeAfterYears*12:
			return nil, fmt.Errorf("%s: glwb_withdrawals_started Y %d months after issue, before the basis' %s.contract.glwb.income_available.after_policy_years %d", mp.ID, mp.DurationMonths, key, g.IncomeAfterYears)
		}
	}
	r.riderW, r.basisW, r.fees, r.otherFees, r.pay = make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	r.runsOut = make([]bool, n)
	return r, nil
}

// checkRollUpYears refuses a record's roll-up anniversaries already
// credited (glwb_roll_up_years) above the roll-up's term, for a roll-up
// counting from the valuation date: more increases than the rider has.
func checkRollUpYears(mp *ModelPoint, g *assumptions.PolicyGLWB) error {
	ru, n := g.RollUp, mp.AccountValue.GLWB.RollUpYears
	if ru.From == assumptions.RollUpFromValuation && ru.Years > 0 && n > ru.Years {
		return fieldErr(fmt.Errorf("%s: glwb_roll_up_years %d is more roll-up anniversaries than the rider has: its roll-up runs %d years from the valuation date", mp.ID, n, ru.Years), "glwb_roll_up_years")
	}
	return nil
}

// ignoresRollUpYears reports whether the rider counts its roll-up from
// issue, so the record's glwb_roll_up_years, given, is not read: the
// contract's policy years decide the roll-up (the run log's note).
func (r *GLWB) ignoresRollUpYears() bool {
	return r != nil && r.rollUpYears0 != 0 && r.g.RollUp.From == assumptions.RollUpFromIssue
}

// noteIgnoredRollUpYears marks the summary of record mp whose rider does
// not read its glwb_roll_up_years (GLWB.ignoresRollUpYears).
func noteIgnoredRollUpYears(lb LivingBenefit, mp *ModelPoint, sum *Summary) {
	if g, ok := lb.(*GLWB); ok && g.ignoresRollUpYears() {
		sum.GLWBRollUpYearsIgnored = mp.PolicyCount
	}
}

// glwbDesign is the design a record's glwb_rider names, from a list of
// designs: nil for a blank glwb_rider or none (then the record may give no
// other glwb_ value), an error for a name no design has.
func glwbDesign(mp *ModelPoint, terms *assumptions.ContractTerms, key string) (*assumptions.GLWB, error) {
	t := mp.AccountValue.GLWB
	name := t.Rider
	if name == "" || strings.EqualFold(name, assumptions.GLWBNone) {
		if t.values() {
			return nil, fieldErr(fmt.Errorf("%s: glwb_rider is blank (no income rider), and the record gives glwb_benefit_base, glwb_withdrawals_started or glwb_start_age", mp.ID),
				"glwb_rider", "glwb_benefit_base", "glwb_withdrawals_started", "glwb_start_age")
		}
		return nil, nil
	}
	if d := terms.GLWBDesign(name); d != nil {
		return d, nil
	}
	names := make([]string, len(terms.GLWBDesigns))
	for i, d := range terms.GLWBDesigns {
		names[i] = d.Name
	}
	return nil, fieldErr(fmt.Errorf("%s: glwb_rider %q is not a design of %s.contract.glwb (%s); match the code to one, or to none, in the layout's code table", mp.ID, name, key, strings.Join(names, ", ")), "glwb_rider")
}

// reset sets the opening state, in the first projection month.
func (r *GLWB) reset() {
	r.glwbBase.open(r.g, r.base0, r.paid, r.rollUpBase0, r.started, r.startAge, r.issueAge, r.amount0)
	r.anniversaries, r.exhausted, r.exhaustedAt, r.keptAt, r.fee = r.rollUpYears0, false, -1, 0, 0
	r.rolled = GLWBRolled{}
	r.yearGrowth = 1
	r.flows = newGLWBFlows(r.n)
	r.flows.Design, r.flows.DesignOrder = r.design, r.designAt
	if r.paysFromStart { // exhausted before the projection start: every contract is kept
		r.exhausted, r.exhaustedAt, r.keptAt, r.flows.KeptShare = true, r.start-1, 1, 1
	}
	for _, x := range [][]float64{r.riderW, r.basisW, r.fees, r.otherFees, r.pay} {
		clear(x)
	}
	clear(r.runsOut)
}

// open is the record's opening state: base0 its benefit base per policy,
// paid its PaidMonths, rollUpBase0 its simple roll-up's base (nil: rebuilt),
// started whether its withdrawals have started (from startAge, issued at
// issueAge), amount0 its guaranteed amount (nil: the percentage on the
// base).
func (st *glwbBase) open(g *assumptions.PolicyGLWB, base0 float64, paid int, rollUpBase0 *float64, started bool, startAge, issueAge int, amount0 *float64) {
	r := st
	ru := g.RollUp
	r.b, r.r, r.u, r.s, r.a, r.sr = base0, base0, 0, 0, 0, 0
	if ru.Rate > 0 && ru.Type == assumptions.RollUpSimple && ru.From == assumptions.RollUpFromIssue {
		r.r = base0 / (1 + ru.Rate*float64(min(ru.Years, max(paid-1, 0)/12))) // the anniversaries in the record
	}
	if b := rollUpBase0; b != nil { // the record's own (glwb_roll_up_base)
		r.r = *b
	}
	if started {
		r.u, r.s, r.sr, r.a = 1, r.b, r.r, g.Withdrawal(startAge, startAge-issueAge)*r.b // waited: from issue to the start age
		if a := amount0; a != nil {
			r.a = *a
		}
	}
}

// utilization is the cumulative share withdrawing in a policy month.
func (r *GLWB) utilization(dur int) float64 {
	if r.started {
		return 1
	}
	if !r.incomeAvailable(dur) {
		return 0
	}
	if r.g.ByPolicyYear {
		return r.g.UtilizationByPolicyYear.AtMonth(r.g.UtilizationIndex, dur)
	}
	return assumptions.StepAt(r.g.UtilizationByAge, float64(r.issueAge+dur/12))
}

// incomeAvailable reports whether lifetime withdrawals may start in a
// policy month (income_available).
func (r *GLWB) incomeAvailable(dur int) bool {
	return dur >= r.g.IncomeAfterYears*12 && r.issueAge+dur/12 >= r.g.IncomeMinAge
}

// Credited takes the month's credited rate into the policy year's.
func (r *GLWB) Credited(dur int, rate float64) {
	r.yearGrowth *= 1 + rate
	if r.valuation != nil {
		r.valuation[dur-r.start].Rider = GLWBGuarantee{
			g: r.g, st: r.glwbBase, issueAge: r.issueAge, paid: r.paid, feeUntil: r.feeUntil,
			anniversaries: r.anniversaries, yearGrowth: r.yearGrowth, exhausted: r.exhausted,
		}
	}
}

// base is the cell's benefit base per policy.
func (r *glwbBase) base() float64 { return (1-r.u)*r.b + r.s }

// scaleShare scales the withdrawing share's base and guaranteed amount.
func (r *glwbBase) scaleShare(k float64) { r.s, r.a, r.sr = r.s*k, r.a*k, r.sr*k }

func (r *GLWB) Name() string { return "glwb" }

// KeepsInForce reports whether any exhausted contract stays in force.
func (r *GLWB) KeepsInForce(s GuaranteeState) bool { return r.KeptShare(s) > 0 }

// KeptShare is the share of the exhausted contracts kept in force: the
// share withdrawing in the month the account value runs out, and all of
// them later (every one left is withdrawing); none when nobody was.
func (r *GLWB) KeptShare(s GuaranteeState) float64 {
	switch {
	case s.PolicyMonth == r.exhaustedAt:
		return r.keptAt
	case r.exhausted:
		return 1
	}
	return 0
}

// rollUp applies the anniversary factors to the bases and guaranteed amount.
func (st *glwbBase) rollUp(g *assumptions.PolicyGLWB, years int, credited float64) {
	r, ru := st, g.RollUp
	if (ru.Rate > 0 || ru.Type == assumptions.RollUpCreditedInterest) && years <= ru.Years {
		k, ks := 1+ru.Rate, 1+ru.Rate
		switch ru.Type {
		case assumptions.RollUpCreditedInterest:
			k = 1 + ru.Rate + ru.Multiplier*credited
			ks = k
		case assumptions.RollUpSimple:
			k = 1
			if r.b > 0 {
				k = 1 + ru.Rate*r.r/r.b
			}
			ks = 1
			if r.s > 0 {
				ks = 1 + ru.Rate*r.sr/r.s
			}
		}
		r.b *= k
		if !ru.UntilFirstWithdrawal {
			r.s, r.a = r.s*ks, r.a*ks
		}
	}
}

// rollUp shares the base-state calculation with the funded anniversary.
func (r *GLWB) rollUp(years int, credited float64) {
	r.glwbBase.rollUp(r.g, years, credited)
}

// Observe runs the month's events (see the top of this file).
func (r *GLWB) Observe(dur int, av, premium, withdrawal float64) {
	t := dur - r.start
	if t == 0 {
		r.reset()
	}
	if t == r.rollAt && t > 0 { // a rolled snapshot's state at the start of month t (rolled_av.go)
		r.snapshot(t, dur)
	}
	g, ru := r.g, r.g.RollUp
	r.fee, r.gw = 0, 0
	if r.Paying(dur) {
		if !ru.UntilFirstWithdrawal && ru.Rate > 0 && dur%12 == 0 && dur > 0 && dur >= r.paid {
			r.anniversaries++
			years := dur / 12
			if ru.From == assumptions.RollUpFromValuation {
				years = r.anniversaries
			}
			// An empty account credits no interest. Only the contractual
			// roll-up continues; neither the ratchet nor income increase runs.
			r.rollUp(years, 0)
			r.yearGrowth = 1
		}
		r.pay[t] = r.a * g.Efficiency / 12
	} else {
		avYear := r.pool.anniversaryAV(t, av)        // the pool's own before the month's starters join it
		if dur%12 == 0 && dur > 0 && dur >= r.paid { // a policy anniversary after the valuation date
			r.anniversaries++
			years := dur / 12
			if ru.From == assumptions.RollUpFromValuation {
				years = r.anniversaries
			}
			credited := math.Max(0, r.yearGrowth-1) // the policy year's credited rate, never below 0
			r.yearGrowth = 1
			r.anniversary(g, years, credited, avYear)
		}
		if premium > 0 {
			p := premium
			if g.BaseBonus > 0 && dur < g.BaseBonusMonths { // the benefit base's premium bonus
				p = premium * (1 + g.BaseBonus)
			}
			if r.s > 0 {
				r.a *= (r.s + r.u*p) / r.s
			}
			r.b, r.r, r.s, r.sr = r.b+p, r.r+p, r.s+r.u*p, r.sr+r.u*p
		}
		if r.pool != nil { // a pool of the cell: the starters move between the pools
			r.pool.starters(r, t, dur)
		} else if u := r.utilization(dur); !r.exhausted && u > r.u { // new starters
			r.startShare(g, u, r.issueAge+dur/12, dur/12)
		}
		r.riderW[t] = r.a * g.Efficiency / 12
		if r.u > 0 {
			r.gw = r.a / r.u / 12
		}
		if av+premium > 0 && dur < r.feeUntil {
			r.fee = r.monthFee(g, dur, av+premium)
		}
		r.excess(g, av+premium, withdrawal, r.riderW[t])
	}
	r.basisW[t], r.fees[t], r.otherFees[t] = withdrawal, r.fee, av*r.riderFeeAV/12+r.policyFee/12
	f := r.flows
	f.BenefitBase[t], f.Utilization[t] = r.base(), r.u
	if r.u > 0 {
		f.GuaranteedAmount[t] = r.a / r.u
	}
}

// anniversary is a policy anniversary's roll-up, income increase and
// ratchet: years the roll-up years it counts, credited the policy year's
// credited rate (at least 0), avYear the account value it ratchets to.
func (st *glwbBase) anniversary(g *assumptions.PolicyGLWB, years int, credited, avYear float64) {
	r := st
	income := 1.0 // the income increase on the withdrawing share's amount
	if g.IncomeIncrease == assumptions.IncomeIncreaseCredited && r.u > 0 {
		income = 1 + g.CreditedMultiplier()*credited
		r.a *= income
	}
	r.rollUp(g, years, credited)
	if g.Ratchet == assumptions.RatchetAnnual {
		if avYear > r.b {
			r.b, r.r = avYear, avYear
		}
		if g.RatchetAfterWithdrawals && r.u > 0 && r.s > 0 && avYear > r.s/r.u {
			if k := avYear * r.u / r.s; income == 1 {
				r.scaleShare(k)
			} else { // the income rises by the larger of the increase and the ratchet, never both
				r.s, r.a = r.s*k, r.a*math.Max(1, k/income)
			}
			r.sr = r.s
		}
	}
}

// monthFee is the rider's fee per policy in policy month dur, on an account
// value av after the month's premium (a fee on the account value), while
// the fee is charged.
func (st *glwbBase) monthFee(g *assumptions.PolicyGLWB, dur int, av float64) float64 {
	on := st.base()
	if g.FeeOnAV { // on the account value after the month's premium
		on = av
	}
	switch {
	case !g.FeeAnnual:
		return g.FeePct * on / 12
	case (dur+1)%12 == 0: // the year's fee, in its last month
		return g.FeePct * on
	}
	return 0
}

// glwbFeeUntil is the policy month a rider's fee stops (fee_years); past
// any month for life.
func glwbFeeUntil(g *assumptions.PolicyGLWB) int {
	if g.FeeYears > 0 {
		return g.FeeYears * 12
	}
	return math.MaxInt
}

// startShare moves the starters up to a cumulative share u withdrawing, at
// attained age age after waited policy years.
func (st *glwbBase) startShare(g *assumptions.PolicyGLWB, u float64, age, waited int) {
	r := st
	du := u - r.u
	r.s, r.sr = r.s+du*r.b, r.sr+du*r.r
	r.a += du * g.Withdrawal(age, waited) * r.b
	r.u = u
}

// excess reduces the bases by the basis' withdrawal beyond the guaranteed
// amount, from an account value av (with the month's premium) of which the
// rider takes taken.
func (st *glwbBase) excess(g *assumptions.PolicyGLWB, av, withdrawal, taken float64) {
	r := st
	if withdrawal <= 0 || av <= 0 {
		return
	}
	// Per withdrawing contract: what it may take and does not, and so its
	// excess.
	var e, guaranteed float64
	if r.u > 0 {
		guaranteed = r.a / r.u / 12
		e = math.Max(0, withdrawal-guaranteed*(1-g.Efficiency))
	}
	switch g.ExcessTreatment {
	case assumptions.ExcessDollarForDollar:
		if r.b > 0 {
			nb := math.Max(0, r.b-withdrawal)
			r.r *= nb / r.b
			r.b = nb
		}
		if r.u > 0 && r.s > 0 && e > 0 {
			per := r.s / r.u
			r.scaleShare(math.Max(0, per-e) / per)
		}
	default: // pro rata
		k := math.Min(1, withdrawal/av)
		r.b, r.r = r.b*(1-k), r.r*(1-k)
		if left := av - guaranteed*g.Efficiency; r.u > 0 && e > 0 && left > 0 {
			r.scaleShare(1 - math.Min(1, e/left))
		}
	}
}

func (r *GLWB) BenefitBase(int) float64 { return r.base() }

// StartBase is the benefit base per policy at the start of policy month
// dur, asked before the month's Observe: before its premium and an
// anniversary's roll-up or ratchet. In the first projection month it is the
// record's base (Observe resets the rider then); in a withdrawing pool, the
// month's starters' base at the start of the month joins at their share of
// its policies.
func (r *GLWB) StartBase(dur int) float64 {
	t := dur - r.start
	b := r.base()
	if t == 0 { // reset gives base0 whether withdrawals have started or not
		b = r.base0
	}
	return r.pool.startBase(t, b)
}

// GuaranteedWithdrawal is the month's guaranteed amount per withdrawing
// contract, as it stood before the month's excess withdrawal: 0 at a zero
// account value, when the company pays it instead.
func (r *GLWB) GuaranteedWithdrawal(int) float64 { return r.gw }

// Utilization is the share withdrawing × the efficiency.
func (r *GLWB) Utilization(int) float64 { return r.u * r.g.Efficiency }

func (r *GLWB) Fee(int) float64 { return r.fee }

// LapseFactor is the basis' factor at the moneyness: at its last point (the
// most in the money) for +Inf, a zero account value with a positive base; 1
// without a table or for NaN (no base yet). It records the point read in
// the month's Moneyness (0 when none is).
func (r *GLWB) LapseFactor(dur int, moneyness float64) float64 {
	steps, at, factor := r.g.LapseFactor, 0.0, 1.0
	switch {
	case math.IsNaN(moneyness) || len(steps) == 0 && math.IsInf(moneyness, 1):
	case len(steps) == 0:
		at = moneyness
	case math.IsInf(moneyness, 1):
		last := steps[len(steps)-1]
		at, factor = last.At, last.Value
	default:
		at, factor = moneyness, assumptions.StepAt(steps, moneyness)
	}
	if t := dur - r.start; r.flows != nil && t >= 0 && t < r.n {
		r.flows.Moneyness[t] = at
	}
	return factor
}

// Paying reports whether the company pays this month: the account value ran
// out in an earlier month, or, for a record withdrawing at a zero account
// value, before the projection start. Known before the month's Observe.
func (r *GLWB) Paying(dur int) bool {
	if dur == r.start {
		return r.paysFromStart
	}
	return r.exhausted && dur > r.exhaustedAt
}

// OnExhaustion keeps the withdrawing share: from now on every contract in
// force withdraws, at the share's guaranteed amount per contract.
func (r *GLWB) OnExhaustion(dur int) {
	t := dur - r.start
	r.exhaustedAt, r.keptAt, r.runsOut[t] = dur, 1, true
	if r.exhausted {
		return
	}
	if r.u == 0 { // nobody withdrawing: every contract lapses
		r.keptAt, r.flows.ExhaustedMonth = 0, t+1
		return
	}
	r.exhausted, r.keptAt = true, r.u
	r.scaleShare(1 / r.u)
	r.u = 1
	r.flows.BenefitBase[t], r.flows.GuaranteedAmount[t], r.flows.Utilization[t] = r.s, r.a, 1
	r.flows.ExhaustedMonth, r.flows.KeptShare = t+1, r.keptAt
}

// scheduledAccountWithdrawal is the discretionary share of the account
// withdrawal. Account deductions are prorated between the two requests.
func (r *GLWB) scheduledAccountWithdrawal(t int, paid float64) float64 {
	if w := r.riderW[t] + r.basisW[t]; w > 0 && r.riderW[t] > 0 {
		return paid * (r.basisW[t] / w)
	}
	return paid
}

// flowsInto writes the rider's results from the account value projection, and
// its payments into cf.AnnuityPayments.
func (r *GLWB) flowsInto(cf *CashFlows, av *AccountValueResult) {
	f, out := &av.Flows, r.flows
	disc := cf.discountAt(cf.Timing.AnnuityPayments)
	cf.mark(grpAnnuity)
	for t := range r.n {
		lives := f.InForce[t]
		if w := r.riderW[t] + r.basisW[t]; w > 0 && r.riderW[t] > 0 {
			out.Withdrawals[t] = f.Total.PartialWithdrawals[t] * r.riderW[t] / w
		}
		if r.fees[t] > 0 { // the fees taken, split in proportion (no asset fees on a deferred annuity)
			out.Fees[t] = f.Total.Fees[t] * r.fees[t] / (r.fees[t] + r.otherFees[t])
		}
		out.Payments[t] = lives * r.pay[t]
		if r.runsOut[t] { // the guaranteed withdrawal the account value could not pay, the company pays
			out.Payments[t] = math.Max(0, lives*r.riderW[t]-out.Withdrawals[t])
		}
		cf.AnnuityPayments[t] = out.Payments[t]
		out.ZeroAV[t] = f.GuaranteedZeroAV[t]
		out.BaseEOM[t] = f.staying(t) * out.BenefitBase[t]
		withdrawing := out.Utilization[t] == 1 // a cell projected as one is all withdrawing or none (glwbpools.go)
		if r.pool != nil {
			withdrawing = r.pool.withdrawing
		}
		if withdrawing {
			out.AVWithdrawing[t] = f.Total.AVEnd[t]
		} else {
			out.AVNotWithdrawing[t] = f.Total.AVEnd[t]
		}
		out.PVPayments += out.Payments[t] * disc[t]
	}
	cf.GLWB = out
}

// clearCashValues sets a contract's cash values to 0 in the months the rider
// pays it, the minimum cash value's included (an exhausted contract has no
// cash value, and its minimum stops accruing), and at the valuation date for
// a record paying from the start.
func (r *GLWB) clearCashValues(res *CashValueResult) {
	for t := range r.n {
		if !r.Paying(r.start + t) {
			continue
		}
		res.Paid[t], res.PaidEnd[t] = 0, 0
		if res.PaidBeforeMVA != nil {
			res.PaidBeforeMVA[t] = 0
		}
		for _, v := range res.Values {
			v[t] = 0
		}
	}
	if r.paysFromStart {
		res.Opening = 0
	}
}

// clearGLWBCashValues clears a deferred annuity's cash values while its
// GLWB pays, when it has one.
func clearGLWBCashValues(lb LivingBenefit, res *CashValueResult) {
	if r, ok := lb.(*GLWB); ok {
		r.clearCashValues(res)
	}
}

// writeGLWB writes a deferred annuity's rider results, when it has a GLWB.
func writeGLWB(lb LivingBenefit, cf *CashFlows, av *AccountValueResult) {
	if r, ok := lb.(*GLWB); ok {
		r.flowsInto(cf, av)
	}
}

// GLWBValuationPool holds the per-policy state of one projected pool before
// it is merged into the cell. The reserve basis reads it during projection.
type GLWBValuationPool struct {
	Opening GLWBValuationPoint
	End     []GLWBValuationPoint
}

// GLWBValuationPoint holds one month-end's rider and funds. Opening only
// carries the values needed to price an explicitly seeded pool.
type GLWBValuationPoint struct {
	Rider                    GLWBGuarantee
	Lives, AV, Minimum, Cash float64
	Strategies               []float64
}

func (r *GLWB) valuationPool(mp *ModelPoint, sum *Summary, cf *CashFlows) GLWBValuationPool {
	pool := GLWBValuationPool{End: r.valuation, Opening: GLWBValuationPoint{
		Lives: mp.PolicyCount, AV: mp.AccountValue.Value, Strategies: mp.FIA.Values,
	}}
	if mp.PolicyCount > 0 {
		pool.Opening.Cash = sum.OpeningCashValue / mp.PolicyCount
		pool.Opening.Minimum = sum.OpeningMinimumCashValue / mp.PolicyCount
	}
	minimum := cf.MinimumCashValueEOM()
	for t := range pool.End {
		x := &pool.End[t]
		x.Lives = staying(cf, t)
		if x.Lives <= 0 {
			continue
		}
		x.AV, x.Cash = cf.AccountValue[t]/x.Lives, cf.CashValueEOM[t]
		if len(minimum) > t {
			x.Minimum = minimum[t]
		}
		if r.pool != nil && cf.FIA != nil && len(cf.FIA.Strategies) > 1 {
			x.Strategies = make([]float64, len(cf.FIA.Strategies))
			for i, strategy := range cf.FIA.Strategies {
				x.Strategies[i] = strategy.AV[t]
			}
		}
	}
	return pool
}

// GLWBAggregate is the GLWB results of a group of policies, by month.
type GLWBAggregate struct {
	Withdrawals, Fees, Payments, BaseEOM, ZeroAV []float64
	PVPayments                                   float64
	// ByDesign are the results of each design the group's policies hold,
	// when their line lists designs: in the list's order (by DesignOrder,
	// then name, for groups of several lines); nil for one block. Design
	// and DesignOrder name a design's results.
	ByDesign    []*GLWBAggregate
	Design      string
	DesignOrder int
}

// design is the group's results for a design, by name, made on its first
// policy or merge, in the list's order (DesignOrder, then name).
func (a *GLWBAggregate) design(name string, order, n int) *GLWBAggregate {
	for _, d := range a.ByDesign {
		if d.Design == name {
			return d
		}
	}
	d := &GLWBAggregate{Design: name, DesignOrder: order}
	glwbAggCols.alloc(d, n)
	i := slices.IndexFunc(a.ByDesign, func(x *GLWBAggregate) bool {
		return cmp.Or(cmp.Compare(x.DesignOrder, order), strings.Compare(x.Design, name)) > 0
	})
	if i < 0 {
		i = len(a.ByDesign)
	}
	a.ByDesign = slices.Insert(a.ByDesign, i, d)
	return d
}

// glwbAggCols are GLWBAggregate's monthly columns.
var glwbAggCols = colSet[GLWBAggregate]{
	{"Withdrawals", func(g *GLWBAggregate) *[]float64 { return &g.Withdrawals }, nil},
	{"Fees", func(g *GLWBAggregate) *[]float64 { return &g.Fees }, nil},
	{"Payments", func(g *GLWBAggregate) *[]float64 { return &g.Payments }, nil},
	{"BaseEOM", func(g *GLWBAggregate) *[]float64 { return &g.BaseEOM }, nil},
	{"ZeroAV", func(g *GLWBAggregate) *[]float64 { return &g.ZeroAV }, nil},
}

// glwbPairs add a policy's GLWB columns into the group's.
var glwbPairs = pairsByName(glwbAggCols, glwbFlowCols)

// addGLWB adds a policy's GLWB results (none without a rider).
func (a *Aggregate) addGLWB(f *GLWBFlows) {
	if f == nil {
		return
	}
	glwbPairs.add(orNew(&a.GLWB, a.Len(), glwbAggCols), f)
	a.GLWB.PVPayments += f.PVPayments
	if f.Design != "" {
		d := a.GLWB.design(f.Design, f.DesignOrder, a.Len())
		glwbPairs.add(d, f)
		d.PVPayments += f.PVPayments
	}
}

// mergeGLWB adds another aggregate's GLWB results.
func (a *Aggregate) mergeGLWB(o *GLWBAggregate) {
	if o == nil {
		return
	}
	glwbAggCols.add(orNew(&a.GLWB, a.Len(), glwbAggCols), o)
	a.GLWB.PVPayments += o.PVPayments
	for _, od := range o.ByDesign {
		d := a.GLWB.design(od.Design, od.DesignOrder, a.Len())
		glwbAggCols.add(d, od)
		d.PVPayments += od.PVPayments
	}
}
