package projection

// Universal life secondary guarantees (ULSG, no-lapse guarantees): a UL
// policy whose account value is exhausted stays in force, at a zero account
// value, while any of its guarantees whose duration has not ended passes its
// funding test. The basis' universal_life.secondary_guarantees
// (assumptions/secondaryguarantee.go) are built into a MultiGuarantee here,
// which the account value module (accountvalue.go) tests every month at τ,
// after the month's premium, deductions and shadow accounts and before its
// decrements.
//
// The tests, per policy, at τ in policy month m:
//   - shadow_account: the guarantee's shadow account S ≥ 0. S is an account
//     of the policy (a ShadowAccount named after the guarantee), credited at
//     its own rate (by policy year, or a rate source; plus interest_bonus
//     from interest_bonus_from_year), taking each premium less its premium
//     load, and charged its policy fee, its charge per 1,000 of face,
//     pct_of_av_annual / 12 of max(S, 0), and COI on its own net amount at
//     risk (the death benefit on max(S, 0), with no corridor, less max(S,
//     0)) from its COI table or its rates by attained age. The policy's
//     withdrawals reduce it dollar for dollar. It may go negative; then it
//     pays COI on the death benefit only and grows at its own rate (or its
//     negative balance rate). It stops, at 0, from its guarantee's end and
//     once the contract has gone; rates by attained age are read at most to
//     the policy's last attainable age (shadowStep).
//   - cumulative_premium: P ≥ D, with
//     P(m) = P(m−1) × (1 + i)^(1/12) + premium(m) − withdrawal(m)
//     D(m) = D(m−1) × (1 + i)^(1/12) + due(m)
//     where i is interest_rate (0 by default), the withdrawal counts only
//     with withdrawals_reduce_premiums_paid, and due(m) is the annual
//     minimum premium for the policy year / 12 (accrual monthly) or all of
//     it in the anniversary month (accrual annual), to the guarantee's own
//     end (to_policy_year, to_age, or for life), whether or not premiums
//     are still payable: a policy whose premiums stop (pay_years,
//     premium_stop_age) fails once the minimum due overtakes the premiums
//     paid, and keeps or loses the guarantee by its catch-up rule. From the
//     guarantee's end no minimum falls due (the accumulations still grow at
//     i). The minimum is an
//     amount per policy, or a rate per 1,000 of the face at the valuation
//     date by issue age and policy year. The test passes to within 1e-9 of
//     D (so paying exactly the minimum passes).
//   - specified_premium: cumulative_premium on the flat specified premium
//     (the record's sg_specified_premium when it gives one, else the
//     basis' specified_premium_annual), accrued monthly, with no interest.
//
// Openings at the valuation date: the guarantee's own (opening_value,
// premiums_paid, minimum_due, per policy), else the record's
// shadow_account_value, sg_premiums_paid and sg_minimum_due; a blank one
// is rebuilt from issue,
// assuming every planned premium (the premium module's, with persistency;
// the minimum, exactly, for a record paying the minimum) was paid and
// nothing withdrawn, with the face at the valuation date and, for a shadow
// account credited from a rate source, its rate at time 0 of the basis'
// scenario (UniversalLife.Scenario: scenario 1 of the projection's interest
// rate scenarios) for every month before it, so the
// opening is the same in every scenario of a multi-scenario run.
//
// Tiers, durations and catch-up. A guarantee counts in policy months below
// 12 × to_policy_year, below the anniversary at to_age, or for life. With
// catch_up: allowed (the default) a failed test can pass again later; with
// not_allowed the guarantee is lost for good the first month its test
// fails, whatever the account value. With test_frequency: annual the tests
// are judged only in anniversary months, and each result holds for the
// policy year (the accumulations still run monthly); before the first
// anniversary in the projection every guarantee passes. A record with
// sg_status lost runs no test, and no test runs once the contract has gone
// (no policy in force at the start of the month). When every guarantee has
// failed for good or ended, the policy is an ordinary UL from then on (it
// lapses when its account value is exhausted). Guarantee lapses are the
// zero-AV lapses (inside the lapses) in months at least one guarantee had
// not ended or failed for good at the start of the month (a failing one
// with catch-up included) but none holds the policy; a lapse when the last
// guarantee ends is an ordinary lapse.
//
// While a guarantee keeps a policy in force at a zero account value, its
// death benefit is the option's on an account value of 0 (the face under
// option A), it has no cash value, and the charges the account value could
// not cover are the guarantee cost (fees and COI, uncut less cut; the
// withdrawal the account could not pay is not a cost). Shadow accounts keep
// being charged.
//
// Lapses. In months a guarantee passes (judged at τ, after the month's
// deductions and shadow accounts), with the account value exhausted,
// the surrender rate is lapse_when_guaranteed_zero_av_by_policy_year (when
// given; exactly that annual rate, made monthly as the base rate is, with no
// scalar, additive or dynamic factor), and with an account value above 0 the
// base rate with its scalar times lapse_scalar_while_guaranteed. The
// schedules are built here (GuaranteeLapse); the roll-forward picks one
// each month, as only it knows the month's state.
//
// premium_pattern: minimum pays exactly the minimum (or specified) premium
// for the policy year of the premium-based guarantee still alive that lasts
// longest in place of the planned premium, the next one when it ends or is
// lost, and nothing with none alive (minimumPayer). Shadow account
// guarantees are skipped (they have no premium).
//
// Policy loans (a line with policy_loans): each guarantee's loans key
// (SGMember.Loans) tests the shadow account or the premiums paid less the
// loan balance at τ (subtract: ShadowAccountGuarantee.SubtractDebt,
// CumulativePremiumGuarantee.SubtractDebt), loses the guarantee for good the
// first month a loan is outstanding (void, in MultiGuarantee.Test), or
// leaves loans out (ignore).
//
// zero_av_charges: deficit carries the charges the guarantee cost waives in
// a deficit (GuaranteeDeficit, accountvalue.go), opened by the record's
// sg_deficit; MultiGuarantee.LostThisMonth tells the roll-forward when to
// settle it.
//
// A shadow account's premium load may split at the record's target premium
// (ShadowCharges.LoadSplit, the commissions' targetSplit) and a negative
// value may grow at its own rate (NegativeRate); rebuildShadow applies each
// the same way, and the NAR on max(S, 0).
//
// The us_stat reserve basis values supported AG38 designs separately.
// Not modeled here: VM-20 reserves, premium timing within a grace
// period, catch-up windows or interest on a shortfall, rider-based
// guarantees, and the review's other carrier conventions (the old manual, Secondary
// guarantees).

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// RateSourceCrediting credits an account at a rate source: a specified rate
// or a tenor of the interest rate scenario the projection runs on.
type RateSourceCrediting struct{ Source scenarios.RateSource }

func (r RateSourceCrediting) Rates(ctx CreditingContext) ([]float64, error) {
	return r.Source.Path(ctx.Rates, ctx.Scenario, ctx.Months)
}

// SGTest is one secondary guarantee's funding test. Check is called every
// month at τ, in order, so a test can accumulate its own values; it reports
// whether the test passes this month, whatever its duration.
type SGTest interface {
	Name() string
	Check(s GuaranteeState) bool
}

// Check is the shadow account test: the account at or above 0 at τ (and,
// with a ToPolicyYear, within it).
func (g ShadowAccountGuarantee) Check(s GuaranteeState) bool { return g.KeepsInForce(s) }

// sgTolerance is how far below the minimum due the premiums paid can be and
// still pass, relative to the minimum due (at least 1): rounding only.
const sgTolerance = 1e-9

// CumulativePremiumGuarantee is the minimum premium test: the premiums paid
// less withdrawals (when WithdrawalsReducePaid), accumulated at
// InterestRate, at least the minimum premiums due, accumulated likewise.
// Minimum gives the annual minimum premium per policy in a 1-based policy
// year; it accrues 1/12 a month, or all at each anniversary
// (AnnualAccrual), in the policy months Accrues allows (nil: every month):
// to the guarantee's end, not to the end of premiums (sgAccrues).
// OpeningPaid and OpeningDue are the accumulations at the projection start,
// Timing the share of the month gone at τ.
//
// Used alone as an AccountValueGuarantee it is a MonthlyGuarantee with no
// duration and catch-up allowed.
type CumulativePremiumGuarantee struct {
	Label                   string
	Minimum                 func(policyYear int) float64
	Accrues                 func(policyMonth int) bool
	AnnualAccrual           bool
	InterestRate            float64
	WithdrawalsReducePaid   bool
	OpeningPaid, OpeningDue float64
	Timing                  float64
	// SubtractDebt tests the premiums paid less the loan balance at τ (the
	// balance itself, not accumulated at InterestRate) against the minimum
	// due.
	SubtractDebt bool

	cumulativeState
}

// cumulativeState is a CumulativePremiumGuarantee's running values, built
// up month by month over one projection; reset clears them all.
type cumulativeState struct {
	started   bool
	paid, due float64 // at τ of the month last checked
	grow      float64
	passed    bool
}

// reset readies the test for a new projection of the policy: the next
// Check starts again from the openings.
func (g *CumulativePremiumGuarantee) reset() { g.cumulativeState = cumulativeState{} }

func (g *CumulativePremiumGuarantee) Name() string {
	return "cumulative premium guarantee (" + g.Label + ")"
}

// Check accumulates the month and tests it.
func (g *CumulativePremiumGuarantee) Check(s GuaranteeState) bool {
	if !g.started {
		g.started = true
		g.grow = math.Pow(1+g.InterestRate, 1.0/12)
		g.paid = g.OpeningPaid * math.Pow(1+g.InterestRate, g.Timing/12)
		g.due = g.OpeningDue * math.Pow(1+g.InterestRate, g.Timing/12)
	} else if g.InterestRate != 0 {
		g.paid *= g.grow
		g.due *= g.grow
	}
	g.paid += s.Premium
	if g.WithdrawalsReducePaid {
		g.paid -= s.Withdrawal
	}
	g.due += sgDue(g.Minimum, g.Accrues, g.AnnualAccrual, s.PolicyMonth)
	paid := g.paid
	if g.SubtractDebt {
		paid -= s.Debt
	}
	g.passed = paid >= g.due-sgTolerance*math.Max(1, math.Abs(g.due))
	return g.passed
}

// sgDue is the minimum premium falling due in a policy month: none outside
// the months the minimum accrues in (accrues, nil for always; sgAccrues).
func sgDue(minimum func(int) float64, accrues func(int) bool, annual bool, policyMonth int) float64 {
	if accrues != nil && !accrues(policyMonth) {
		return 0
	}
	py := policyMonth/12 + 1
	if annual {
		if policyMonth%12 == 0 {
			return minimum(py)
		}
		return 0
	}
	return minimum(py) / 12
}

// Values are the premiums paid and the minimum due per policy at τ of the
// month last checked.
func (g *CumulativePremiumGuarantee) Values() (paid, due float64) { return g.paid, g.due }

func (g *CumulativePremiumGuarantee) Test(s GuaranteeState)            { g.Check(s) }
func (g *CumulativePremiumGuarantee) Passing() bool                    { return g.passed }
func (g *CumulativePremiumGuarantee) KeepsInForce(GuaranteeState) bool { return g.passed }

// SpecifiedPremiumGuarantee is the specified premium test: a cumulative
// premium test on a flat annual premium, accrued monthly, with no interest
// and withdrawals reducing the premiums paid.
type SpecifiedPremiumGuarantee struct{ CumulativePremiumGuarantee }

func (g *SpecifiedPremiumGuarantee) Name() string {
	return "specified premium guarantee (" + g.Label + ")"
}

// premiumTest is a test with premiums paid and due (cumulative and
// specified premium).
type premiumTest interface {
	Values() (paid, due float64)
}

// SGMember is one guarantee of a MultiGuarantee: its test, its duration
// (EndMonth, the policy month it ends at; -1 for life), whether a failed
// test can pass again (CatchUp), and how its test treats policy loans
// (Loans: with void, the guarantee is lost for good the first month a loan
// is outstanding at τ; subtract is the test's own, SubtractDebt).
type SGMember struct {
	Test     SGTest
	Kind     assumptions.SGKind
	EndMonth int
	CatchUp  bool
	Loans    assumptions.SGLoans
}

// MultiGuarantee is a policy's secondary guarantees (tiers): it keeps the
// contract in force when any member whose duration has not ended passes its
// test (see the top of this file). It is a MonthlyGuarantee, built for one
// policy: it records each month's results in History, and reset clears it
// for a new projection of the policy.
type MultiGuarantee struct {
	Members []SGMember
	// Annual judges the tests only in anniversary months.
	Annual bool
	// Lost is a guarantee lost before the projection start: no test runs.
	Lost bool
	// LostMembers, when set, marks the members lost before the projection
	// start (sg_lost_guarantees) while others hold: failed for good from
	// the first month.
	LostMembers []bool
	// FailedMembers, when set, marks annually tested members that failed
	// their last anniversary test before the projection start
	// (sg_failed_last_test): the failure holds to the next anniversary.
	FailedMembers []bool

	last, dead []bool // the result holding for an annual test; failed for good
	passing    bool
	History    SGHistory

	// rollMonth is the policy month a rolled snapshot asks the members'
	// state at the start of (0 without, Engine.ForRoll), and rolled that
	// state (rolled_av.go).
	rollMonth int
	rolled    SGRolled
}

// SGHistory is a MultiGuarantee's results, one entry per month tested.
type SGHistory struct {
	// Passing[i][t] is 1 when member i's test passes in month t (within its
	// duration and not lost), else 0.
	Passing [][]float64
	// Paid and Due are a premium-based member's accumulations per policy at
	// τ (0 for a shadow account member).
	Paid, Due [][]float64
	// Holding is the first member passing in month t; with none, -1 while
	// a member had not ended or failed for good at the start of the month
	// (before its test: a guarantee that could still hold the policy, a
	// failing one with catch-up included), else holdingNone.
	Holding []int
	// LostAt is the month the last guarantee was lost (every member failed
	// for good or ended), -1 when never. A record lost (sg_status lost) or
	// with every member ended or voided at the start loses it in the first
	// month tested (0).
	LostAt    int
	Exhausted []bool
	// Debt is the loan balance per policy at τ the tests saw.
	Debt []float64
}

func (g *MultiGuarantee) Name() string {
	names := make([]string, len(g.Members))
	for i, m := range g.Members {
		names[i] = m.Test.Name()
	}
	return "secondary guarantees (" + strings.Join(names, ", ") + ")"
}

// Test runs every member's test for the month (see SGMember).
func (g *MultiGuarantee) Test(s GuaranteeState) {
	h := &g.History
	if g.last == nil {
		g.begin(0)
	}
	if g.rollMonth > 0 && s.PolicyMonth == g.rollMonth { // a rolled snapshot's state, before the month's tests
		g.snapshot()
	}
	first := len(h.Holding) == 0
	// In the first month tested nothing was lost before it, so a record
	// lost or ended at the start loses its last guarantee in that month
	// (LostAt 0): a deficit it carries settles then.
	wasLost := !first && (g.Lost || g.allGone(s.PolicyMonth-1))
	g.passing = false
	holding := -1
	if g.Lost || g.allGone(s.PolicyMonth) {
		holding = holdingNone
	}
	for i, m := range g.Members {
		ok := m.Test.Check(s) // always, so the test accumulates
		if m.Loans == assumptions.SGLoansVoid && s.Debt > 0 {
			g.dead[i] = true // a loan voids it for good
		}
		if g.Annual {
			if s.PolicyMonth%12 == 0 {
				g.last[i] = ok
			}
			ok = g.last[i]
		}
		active := !g.Lost && !g.dead[i] && (m.EndMonth < 0 || s.PolicyMonth < m.EndMonth)
		if active && !ok && !m.CatchUp {
			g.dead[i] = true
		}
		pass := active && ok
		var x, paid, due float64
		if pass {
			x = 1
			g.passing = true
			if holding < 0 {
				holding = i
			}
		}
		if pt, isPT := m.Test.(premiumTest); isPT {
			paid, due = pt.Values()
		}
		h.Passing[i] = append(h.Passing[i], x)
		h.Paid[i] = append(h.Paid[i], paid)
		h.Due[i] = append(h.Due[i], due)
	}
	if !wasLost && (g.Lost || g.allGone(s.PolicyMonth)) {
		h.LostAt = len(h.Holding)
	}
	h.Holding = append(h.Holding, holding)
	h.Exhausted = append(h.Exhausted, s.Exhausted)
	h.Debt = append(h.Debt, s.Debt)
}

// begin sets the guarantee as it stands before the first month tested:
// nothing failed, no history. Reserve the known projection horizon on
// first use. Resets reuse the arrays, and standalone tests can grow them.
func (g *MultiGuarantee) begin(months int) {
	n := len(g.Members)
	if g.last == nil {
		g.last, g.dead = make([]bool, n), make([]bool, n)
		g.History.Passing, g.History.Paid, g.History.Due = make([][]float64, n), make([][]float64, n), make([][]float64, n)
		if months > 0 {
			h := &g.History
			for i := range h.Passing {
				h.Passing[i] = make([]float64, 0, months)
				h.Paid[i] = make([]float64, 0, months)
				h.Due[i] = make([]float64, 0, months)
			}
			h.Holding = make([]int, 0, months)
			h.Exhausted = make([]bool, 0, months)
			h.Debt = make([]float64, 0, months)
		}
	}
	for i := range g.last {
		g.last[i], g.dead[i] = g.FailedMembers == nil || !g.FailedMembers[i], g.LostMembers != nil && g.LostMembers[i]
	}
	h := &g.History
	for i := range h.Passing {
		h.Passing[i], h.Paid[i], h.Due[i] = h.Passing[i][:0], h.Paid[i][:0], h.Due[i][:0]
	}
	h.Holding, h.Exhausted, h.Debt, h.LostAt = h.Holding[:0], h.Exhausted[:0], h.Debt[:0], -1
	g.passing = false
	g.rolled = SGRolled{}
}

// reset readies the guarantee for a new projection of the policy (each
// withdrawal-cap pass, projectCashValue): every member's test starts again
// from its openings, and the results and history of the last projection
// are cleared.
func (g *MultiGuarantee) reset() {
	for _, m := range g.Members {
		resetGuarantee(m.Test)
	}
	g.begin(0)
}

// guaranteeResetter is a guarantee, or a member's test, that builds up
// state over a projection.
type guaranteeResetter interface{ reset() }

// resetGuarantee readies a guarantee or test (any value; nil does nothing)
// for a new projection of the policy, when it keeps state.
func resetGuarantee(g any) {
	if r, ok := g.(guaranteeResetter); ok {
		r.reset()
	}
}

// holdingNone is SGHistory.Holding in a month no member could hold the
// policy.
const holdingNone = -2

// LostThisMonth reports whether the month last tested lost the last
// guarantee.
func (g *MultiGuarantee) LostThisMonth() bool {
	return g.History.LostAt >= 0 && g.History.LostAt == len(g.History.Holding)-1
}

// allGone reports whether every member has failed for good or ended by a
// policy month.
func (g *MultiGuarantee) allGone(policyMonth int) bool {
	for i, m := range g.Members {
		if !g.dead[i] && (m.EndMonth < 0 || policyMonth < m.EndMonth) {
			return false
		}
	}
	return true
}

// lost reports whether member i is lost: every member, when the record's
// guarantees were lost before the projection; else member i once its test
// has failed for good or a loan has voided it.
func (g *MultiGuarantee) lost(i int) bool {
	return g.Lost || g.dead != nil && g.dead[i]
}

func (g *MultiGuarantee) Passing() bool                    { return g.passing }
func (g *MultiGuarantee) KeepsInForce(GuaranteeState) bool { return g.passing }

// GuaranteeLapse is the surrender rate in the months a secondary guarantee
// passes: zero is the schedule with the account value exhausted (the base
// rate when no rate replaces it), held the one with an account value above
// 0.
type GuaranteeLapse struct {
	zero, held assumptions.LapseSchedule
}

// newGuaranteeLapse builds the lapse override from the policy's lapse basis:
// nil when it changes nothing (no zero-AV rate, and a scalar of 1).
func newGuaranteeLapse(base assumptions.ExperienceLapse, zeroAV []float64, scalar float64) *GuaranteeLapse {
	if len(zeroAV) == 0 && scalar == 1 {
		return nil
	}
	zero, held := base, base
	if len(zeroAV) > 0 {
		zero.ByPolicyYear, zero.Scalar, zero.Additive, zero.Dynamic = zeroAV, 1, 0, nil
	}
	held.Scalar *= scalar
	return &GuaranteeLapse{zero: zero.Schedule(), held: held.Schedule()}
}

// month is the annual and monthly surrender rate in a policy month a
// guarantee passes; credited and market are the dynamic lapse's rates (nil
// without dynamic lapse).
func (g *GuaranteeLapse) month(policyMonth int, zeroAV bool, credited, market *float64) (assumptions.LapseRate, float64) {
	s := &g.held
	if zeroAV {
		s = &g.zero
	}
	if credited != nil {
		return s.Dynamic(policyMonth, *credited, *market)
	}
	return s.Month(policyMonth)
}

// SGFlows is a UL policy's secondary guarantee results (CashFlows.SG).
// Counts and amounts are for all the policies, but the per-policy columns.
type SGFlows struct {
	Guarantees []SGGuaranteeFlows // in basis order
	// GuaranteedZeroAV is the policies kept in force by a guarantee with an
	// exhausted account value; GuaranteeCost the charges not deducted from
	// them (GuaranteeCostCOI and GuaranteeCostFees its parts); and
	// GuaranteeLapses the zero-AV lapses (DefaultLapses: ZeroAVLapses with
	// those a loan balance turns into surrenders, inside the lapses) in months a guarantee has not ended or failed for good at the start of
	// the month but none holds the policy.
	GuaranteedZeroAV, GuaranteeCost, GuaranteeCostCOI, GuaranteeCostFees, GuaranteeLapses []float64
	// Holding is the guarantee keeping the policy in force in month t (the
	// first passing; "" for none), and Exhausted 1 when the month's
	// deductions exhaust the account value.
	Holding         []string
	Exhausted       []float64
	PVGuaranteeCost float64
	// PVDeficitRepaid is the PV of DeficitRepaid: the guarantee cost later
	// repaid (0 without a deficit).
	PVDeficitRepaid float64
	// HasDeficit is set with zero_av_charges: deficit. GuaranteeDeficit is
	// the deficit at the month-end (all policies), DeficitRepaid what was
	// repaid in the month (all policies), and Deficit the deficit per policy
	// at τ (all 0 without one).
	HasDeficit                               bool
	GuaranteeDeficit, DeficitRepaid, Deficit []float64
}

// sgFlowCols are SGFlows' monthly columns (each of Guarantees has sgGuaranteeCols).
var sgFlowCols = colSet[SGFlows]{
	{"GuaranteedZeroAV", func(s *SGFlows) *[]float64 { return &s.GuaranteedZeroAV }, nil},
	{"GuaranteeCost", func(s *SGFlows) *[]float64 { return &s.GuaranteeCost }, nil},
	{"GuaranteeCostCOI", func(s *SGFlows) *[]float64 { return &s.GuaranteeCostCOI }, nil},
	{"GuaranteeCostFees", func(s *SGFlows) *[]float64 { return &s.GuaranteeCostFees }, nil},
	{"GuaranteeLapses", func(s *SGFlows) *[]float64 { return &s.GuaranteeLapses }, nil},
	{"Exhausted", func(s *SGFlows) *[]float64 { return &s.Exhausted }, nil},
	{"GuaranteeDeficit", func(s *SGFlows) *[]float64 { return &s.GuaranteeDeficit }, nil},
	{"DeficitRepaid", func(s *SGFlows) *[]float64 { return &s.DeficitRepaid }, nil},
	{"Deficit", func(s *SGFlows) *[]float64 { return &s.Deficit }, nil},
	sliceCol("Holding", func(s *SGFlows) *[]string { return &s.Holding }),
}

// SGGuaranteeFlows is one guarantee's monthly results.
type SGGuaranteeFlows struct {
	Name string
	Kind assumptions.SGKind
	// Pass is 1 when the test passes, and Passing the policies in force at
	// the start of the month then.
	Pass, Passing []float64
	// A shadow account's value per policy at τ (ShadowAtTiming) and for all
	// policies at the month-end (Shadow), and its charges (all policies).
	ShadowAtTiming, Shadow, ShadowCOI, ShadowFees, ShadowInterest []float64
	// A premium-based test's accumulations per policy at τ.
	PremiumsPaid, MinimumDue []float64
	// Loans is how the test treats policy loans, and Debt the loan balance
	// per policy at τ the test saw.
	Loans assumptions.SGLoans
	Debt  []float64
}

// sgGuaranteeCols are one guarantee's monthly columns.
var sgGuaranteeCols = colSet[SGGuaranteeFlows]{
	{"Pass", func(s *SGGuaranteeFlows) *[]float64 { return &s.Pass }, nil},
	{"Passing", func(s *SGGuaranteeFlows) *[]float64 { return &s.Passing }, nil},
	{"ShadowAtTiming", func(s *SGGuaranteeFlows) *[]float64 { return &s.ShadowAtTiming }, nil},
	{"Shadow", func(s *SGGuaranteeFlows) *[]float64 { return &s.Shadow }, nil},
	{"ShadowCOI", func(s *SGGuaranteeFlows) *[]float64 { return &s.ShadowCOI }, nil},
	{"ShadowFees", func(s *SGGuaranteeFlows) *[]float64 { return &s.ShadowFees }, nil},
	{"ShadowInterest", func(s *SGGuaranteeFlows) *[]float64 { return &s.ShadowInterest }, nil},
	{"PremiumsPaid", func(s *SGGuaranteeFlows) *[]float64 { return &s.PremiumsPaid }, nil},
	{"MinimumDue", func(s *SGGuaranteeFlows) *[]float64 { return &s.MinimumDue }, nil},
	{"Debt", func(s *SGGuaranteeFlows) *[]float64 { return &s.Debt }, nil},
}

// SGSummary is what the policy summary keeps of a UL policy's secondary
// guarantees.
type SGSummary struct {
	Status                    SGStatus
	OpeningFunding            float64            // prefunding per policy for a single-guarantee statutory valuation
	OpeningFundingByGuarantee []SGOpeningFunding // prefunding per policy in basis order for multiple guarantees
	HasOpeningFunding         bool
	OpeningShadow             []float64 // each shadow account guarantee's, in order
	PVGuaranteeCost           float64
	PVDeficitRepaid           float64 // SGFlows'; PVGuaranteeCost less it is the cost net of repayment
	// FirstZeroAVMonth is the first projection month (from 1) whose
	// deductions exhaust the account value; 0 when none does.
	FirstZeroAVMonth int
}

// SGOpeningFunding is one guarantee's opening funding per policy, when the
// projection provides it.
type SGOpeningFunding struct {
	Value float64
	Valid bool
}

func (f *SGFlows) clone() *SGFlows {
	if f == nil {
		return nil
	}
	out := &SGFlows{PVGuaranteeCost: f.PVGuaranteeCost, PVDeficitRepaid: f.PVDeficitRepaid, HasDeficit: f.HasDeficit}
	sgFlowCols.clone(out, f)
	for i := range f.Guarantees {
		g := &f.Guarantees[i]
		c := SGGuaranteeFlows{Name: g.Name, Kind: g.Kind, Loans: g.Loans}
		sgGuaranteeCols.clone(&c, g)
		out.Guarantees = append(out.Guarantees, c)
	}
	return out
}

// sgOpening picks a record's opening value for the k-th guarantee of a
// kind from its list: one value for every guarantee, or one each; nil to
// rebuild.
func sgOpening(xs []*float64, k int) *float64 {
	switch {
	case len(xs) == 1:
		return xs[0]
	case k < len(xs):
		return xs[k]
	}
	return nil
}

// ulGuarantees adds a UL policy's secondary guarantees to its account value
// basis: a shadow account per shadow account guarantee, the MultiGuarantee
// and the lapse override. It returns the shadow accounts' values at the
// projection start, by account name. mp's premium pattern is already set.
func ulGuarantees(ul *assumptions.PolicyUniversalLife, mp *ModelPoint, lapse assumptions.ExperienceLapse, avb *AccountValueBasis, lastAge int) (map[string]float64, error) {
	terms := &mp.UniversalLife
	var nShadow, nPrem int
	for _, g := range ul.SecondaryGuarantees {
		if g.Kind == assumptions.SGShadowAccount {
			nShadow++
		} else {
			nPrem++
		}
	}
	for _, c := range []struct {
		name string
		xs   []*float64
		want int
		one  bool
	}{{"shadow_account_value", terms.ShadowAccountValues, nShadow, false}, {"sg_premiums_paid", terms.SGPremiumsPaid, nPrem, true},
		{"sg_minimum_due", terms.SGMinimumDue, nPrem, true}} {
		if c.xs != nil && len(c.xs) != c.want && !(c.one && len(c.xs) == 1) {
			return nil, fmt.Errorf("%s: %s has %d values; the basis has %d such guarantees", mp.ID, c.name, len(c.xs), c.want)
		}
	}
	mg := &MultiGuarantee{Annual: ul.SGTestFrequency == assumptions.SGTestAnnual, Lost: terms.SGStatus == SGLost}
	if p := mp.Premium; p != nil && p.minimum != nil { // a minimum payer stops paying a guarantee it has lost
		p.minimum.lost = mg.lost
	}
	opening := map[string]float64{}
	tau := avb.contractTiming() // the contract's steps (USL02_1 Phase 2)
	var errs []error
	iShadow, iPrem := 0, 0
	pol := mp.Policy() // the guarantees' own openings are read for it
	for _, g := range ul.SecondaryGuarantees {
		end := sgEndMonth(g, mp)
		m := SGMember{Kind: g.Kind, EndMonth: end, CatchUp: g.CatchUp, Loans: g.Loans}
		subtract := g.Loans == assumptions.SGLoansSubtract
		switch g.Kind {
		case assumptions.SGShadowAccount:
			acct := shadowAccount(g, mp, ul.COIRating, ul.COIFlatExtra, ul.COIRateBasis)
			if end >= 0 { // the account stops with its guarantee
				acct.Shadow.Stops, acct.Shadow.StopMonth = true, end
			}
			avb.Accounts = append(avb.Accounts, acct)
			m.Test = ShadowAccountGuarantee{Account: g.Name, SubtractDebt: subtract}
			own, err := g.OpeningValue.Given(pol)
			if err != nil {
				errs = append(errs, err)
			}
			if own != nil { // the guarantee's own opening wins over the record's
				opening[g.Name] = *own
			} else if v := sgOpening(terms.ShadowAccountValues, iShadow); v != nil && len(terms.ShadowAccountValues) == nShadow {
				opening[g.Name] = *v
			} else {
				v, err := rebuildShadow(acct, mp, avb, ul.Scenario, lastAge)
				errs = append(errs, err)
				opening[g.Name] = v
			}
			iShadow++
		default:
			minimum, err := sgMinimum(g, mp)
			if err != nil {
				errs = append(errs, err)
				break
			}
			cp := CumulativePremiumGuarantee{Label: g.Name, Minimum: minimum, Accrues: sgAccrues(end), WithdrawalsReducePaid: true, Timing: tau, SubtractDebt: subtract}
			if g.Kind == assumptions.SGCumulativePremium {
				cp.AnnualAccrual, cp.InterestRate, cp.WithdrawalsReducePaid = g.Accrual == assumptions.SGAccrueAnnual, g.InterestRate, g.WithdrawalsReducePremiumsPaid
			}
			cp.OpeningPaid, cp.OpeningDue = rebuildCumulative(mp, minimum, cp.Accrues, cp.AnnualAccrual, cp.InterestRate, tau)
			if v := sgOpening(terms.SGPremiumsPaid, iPrem); v != nil {
				cp.OpeningPaid = *v
			}
			if v := sgOpening(terms.SGMinimumDue, iPrem); v != nil {
				cp.OpeningDue = *v
			}
			paid, errPaid := g.PremiumsPaid.Given(pol)
			due, errDue := g.MinimumDue.Given(pol)
			if errPaid != nil || errDue != nil {
				errs = append(errs, errPaid, errDue)
			}
			if paid != nil { // the guarantee's own openings win over the record's
				cp.OpeningPaid = *paid
			}
			if due != nil {
				cp.OpeningDue = *due
			}
			if g.Kind == assumptions.SGSpecifiedPremium {
				m.Test = &SpecifiedPremiumGuarantee{cp}
			} else {
				m.Test = &cp
			}
			iPrem++
		}
		mg.Members = append(mg.Members, m)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	for _, c := range []struct {
		field string
		names []string
		to    *[]bool
	}{{"sg_lost_guarantees", terms.SGLostGuarantees, &mg.LostMembers}, {"sg_failed_last_test", terms.SGFailedLastTest, &mg.FailedMembers}} {
		if c.names == nil { // members lost, or failing their last annual test, before the start
			continue
		}
		*c.to = make([]bool, len(ul.SecondaryGuarantees))
		for _, name := range c.names {
			i := slices.IndexFunc(ul.SecondaryGuarantees, func(g assumptions.PolicySecondaryGuarantee) bool { return g.Name == name })
			if i < 0 {
				return nil, fieldErr(fmt.Errorf("%s: %s names %q, which is not one of the basis' secondary guarantees", mp.ID, c.field, name), c.field)
			}
			(*c.to)[i] = true
		}
	}
	avb.Guarantee = mg
	avb.GuaranteeLapse = newGuaranteeLapse(lapse, ul.LapseWhenGuaranteedZeroAV, ul.LapseScalarWhileGuaranteed)
	deficit := ul.ZeroAVCharges == assumptions.SGDeficit
	switch {
	case deficit:
		avb.Deficit = &GuaranteeDeficit{Rate: ul.DeficitInterestRate}
		if d := terms.SGDeficit; d != nil {
			avb.Deficit.Opening = *d
		}
	case terms.SGDeficit != nil:
		return nil, fmt.Errorf("%s: sg_deficit is for a line whose basis has secondary guarantees with zero_av_charges: deficit; this one waives the charges", mp.ID)
	}
	return opening, nil
}

// sgEndMonth is the policy month a guarantee ends at: 12 × to_policy_year,
// the anniversary at to_age, or -1 for life; 0 when its end is read per
// policy and gives this one none (assumptions.SecondaryGuarantee.EndMonth).
func sgEndMonth(g assumptions.PolicySecondaryGuarantee, mp *ModelPoint) int {
	return g.EndMonth(mp.IssueAge) // at or past to_age at issue, or no end for this policy: ended from the start
}

// shadowAccount is a shadow account guarantee's account, named after it,
// for the policy mp (its target premium, for a load split at target), its
// COI rated by the policy's rating and flat extra (coi.rating and
// coi.flat_extra, annual per 1,000): a COI table as the policy's, on the
// guarantee's coi.rate_basis, or the policy's (basis) when it gives none;
// rates by attained age (annual per 1,000) as rate × rating + flat extra.
func shadowAccount(g assumptions.PolicySecondaryGuarantee, mp *ModelPoint, rating, flatExtra float64, basis assumptions.COIRateBasis) Account {
	var cr Crediting = FixedRate{ByPolicyYear: g.CreditedRate.ByPolicyYear}
	if s := g.CreditedRate.Source; s != nil {
		cr = RateSourceCrediting{Source: *s}
	}
	sc := &ShadowCharges{PolicyFee: g.PolicyFeeMonthly * 12, PctOfAV: g.PctOfAVAnnual, PremiumLoadByPolicyYear: g.PremiumLoad,
		Per1000Face: g.Per1000FaceMonthly, InterestBonusFromYear: g.InterestBonusFromYear, InterestBonus: g.InterestBonus,
		COIPer1000: RatesByAge{StartAge: g.COIByAge.StartAge, Rates: g.COIByAge.Rates}}
	if rating == 0 { // unrated, as COITable.Rating
		rating = 1
	}
	if g.HasCOITable {
		if g.COIRateBasis != "" {
			basis = g.COIRateBasis
		}
		sc.COITable = newCOITable(g.COITable, g.COIScalar, g.COIAdditive, basis, rating, flatExtra)
	} else if rating != 1 || flatExtra != 0 {
		rated := make([]float64, len(g.COIByAge.Rates))
		for i, q := range g.COIByAge.Rates {
			rated[i] = q*rating + flatExtra
		}
		sc.COIPer1000.Rates = rated
	}
	if g.HasLoadSplit {
		sc.LoadSplit = &TargetCommissions{Target: mp.UniversalLife.TargetPremium, UpToTarget: g.PremiumLoadUpToTarget, Excess: g.PremiumLoadExcess}
	}
	if g.HasNegativeBalanceRate {
		r := g.NegativeBalanceRate
		sc.NegativeRate = &r
	}
	return Account{Name: g.Name, Kind: ShadowAccount, PremiumAllocation: 1, Crediting: cr, Shadow: sc}
}

// sgMinimum is a premium-based guarantee's annual minimum (or specified)
// premium per policy by policy year.
func sgMinimum(g assumptions.PolicySecondaryGuarantee, mp *ModelPoint) (func(int) float64, error) {
	if g.Kind == assumptions.SGSpecifiedPremium {
		annual := g.SpecifiedPremium // the record's, when it gives one, else the basis'
		switch {
		case mp.UniversalLife.SGSpecifiedPremium != nil:
			annual = *mp.UniversalLife.SGSpecifiedPremium
		case !g.HasSpecifiedPremium:
			return nil, fmt.Errorf("%s: guarantee %s: give specified_premium_annual in the basis or sg_specified_premium in the record", mp.ID, g.Name)
		}
		return func(int) float64 { return annual }, nil
	}
	m, face, age := g.MinimumPremium, mp.Face, mp.IssueAge
	if _, err := m.For(age, 1, face); err != nil {
		return nil, fmt.Errorf("%s: guarantee %s: %w", mp.ID, g.Name, err)
	}
	return func(py int) float64 { x, _ := m.For(age, py, face); return x }, nil
}

// rebuildCumulative is a premium test's accumulations at the projection
// start, from issue, assuming every planned premium was paid and nothing
// withdrawn. The premium of the policy month in progress, paid before the
// start (PaidMonths), is in paid, discounted from τ of the month as the
// test grows it back; its minimum falls due in the projection.
func rebuildCumulative(mp *ModelPoint, minimum func(int) float64, accrues func(int) bool, annual bool, rate, tau float64) (paid, due float64) {
	for m := 0; m < mp.PaidMonths; m++ {
		v := math.Pow(1+rate, (float64(mp.DurationMonths-m)-tau)/12)
		paid += mp.PremiumAt(m, 0) * v
		if m < mp.DurationMonths {
			due += sgDue(minimum, accrues, annual, m) * v
		}
	}
	return paid, due
}

// rebuildShadow is a shadow account's value at the projection start, rolled
// from 0 at issue as the account value module rolls it (the same month,
// shadowMonth), assuming every planned premium was paid and nothing
// withdrawn, on the face at the valuation date, with a level or increasing
// death benefit and its NAR on the shadow value (PolicyNAR is false on a
// ULSG's shadow accounts). A COI scale stopping before an attained age past
// lastAge, the policy's last attainable age, is read at lastAge, as the
// roll-forward reads it. A rate source credits its rate at time 0 of
// scenario (the basis' own) before the projection.
func rebuildShadow(a Account, mp *ModelPoint, avb *AccountValueBasis, scenario, lastAge int) (float64, error) {
	dur := mp.DurationMonths
	if mp.PaidMonths == 0 {
		return 0, nil
	}
	var rate func(m int) float64
	switch c := a.Crediting.(type) {
	case FixedRate:
		rate = func(m int) float64 { return c.Rate(m/12+1, 0) }
	case RateSourceCrediting:
		p, err := c.Source.Path(avb.InterestRates, scenario, 1)
		if err != nil {
			return 0, fmt.Errorf("%s: shadow account %s: %w", mp.ID, a.Name, err)
		}
		rate = func(int) float64 { return p[0] }
	default:
		return 0, fmt.Errorf("%s: shadow account %s: cannot rebuild its value from issue; give shadow_account_value", mp.ID, a.Name)
	}
	sc, tau := a.Shadow, avb.contractTiming() // the contract's steps
	if sc.Stops && sc.StopMonth <= dur {      // its guarantee ended before the projection
		return 0, nil
	}
	vNAR := math.Pow(1+avb.DeathBenefit.NARDiscountRate, -1.0/12)
	face := mp.Face
	var split *targetSplit // a premium load split at target, from issue
	if sc.LoadSplit != nil {
		split = newTargetSplit(*sc.LoadSplit, 0, 0)
	}
	negTo, negAfter := negativeRateGrowth(sc.NegativeRate, tau)
	s := 0.0
	for m := 0; m < dur; m++ {
		py := m/12 + 1
		r := rate(m)
		if sc.InterestBonusFromYear > 0 && py >= sc.InterestBonusFromYear {
			r += sc.InterestBonus
		}
		i := math.Pow(1+r, 1.0/12) - 1
		prem := mp.PremiumAt(m, 0)
		sm := shadowCharges(sc, split, py, prem, mp.plannedPremiumAt(m, 0), mp.premiumShare(m), s, face)
		on := math.Max(s, 0) // the shadow value the net amount at risk is measured on
		spec := face
		if mp.UniversalLife.DBOption == DBIncreasing {
			spec = face + on
		}
		to, after := math.Pow(1+i, tau), math.Pow(1+i, 1-tau)
		if sc.NegativeRate != nil && s < 0 {
			to = negTo
		}
		if err := sm.toTau(sc, mp.ID, a.Name, math.Max(spec*vNAR-on, 0), s, to, prem, 0, mp.IssueAge, py, mp.IssueAge+py-1, lastAge); err != nil {
			return 0, err
		}
		if sc.NegativeRate != nil && sm.avTau < 0 {
			after = negAfter
		}
		s = sm.avTau * after
	}
	// The premium of the policy month in progress, paid before the start,
	// less its load: in the value at the start, the month's charges and
	// interest to come in the projection.
	for m := dur; m < mp.PaidMonths; m++ {
		prem := mp.PremiumAt(m, 0)
		s += prem - shadowLoad(sc, split, m/12+1, prem, mp.plannedPremiumAt(m, 0), mp.premiumShare(m))
	}
	return s, nil
}

// shadowMonth is a shadow account's month to τ, per policy, as the monthly
// step (shadowStep.toTau) and the opening rebuild (rebuildShadow) both
// compute it from their own inputs: shadowCharges, then toTau.
type shadowMonth struct {
	premLoad, pctFee, per1000 float64 // the premium load, the % of AV charge and the per-1,000 charge
	fees                      float64 // every charge but the COI: those three and the policy fee
	coi, avTau                float64 // the COI; the value at τ
}

// shadowLoad is a shadow account's premium load on the premium prem in a
// 1-based policy year: split at target (split, nil for none) as
// commissions are, on each payer's premium planned and the share paying;
// else by policy year, or flat.
func shadowLoad(sc *ShadowCharges, split *targetSplit, policyYear int, prem, planned, share float64) float64 {
	if split != nil {
		return split.commission(policyYear, planned, share)
	}
	load := sc.PremiumLoad
	if len(sc.PremiumLoadByPolicyYear) > 0 {
		load = sc.PremiumLoadByPolicyYear.At(policyYear)
	}
	return prem * load
}

// shadowCharges is a shadow account's charges but the COI for a month of
// a 1-based policy year, its value at the start of the month av: the
// premium load (shadowLoad), the % of AV charge on max(av, 0), the policy
// fee and the per-1,000 charge on face.
func shadowCharges(sc *ShadowCharges, split *targetSplit, policyYear int, prem, planned, share, av, face float64) shadowMonth {
	m := shadowMonth{premLoad: shadowLoad(sc, split, policyYear, prem, planned, share), pctFee: math.Max(av, 0) * sc.PctOfAV / 12}
	if len(sc.Per1000Face) > 0 {
		m.per1000 = face * sc.Per1000Face.At(policyYear) / 1000
	}
	m.fees = m.premLoad + m.pctFee + sc.PolicyFee/12 + m.per1000
	return m
}

// toTau sets the month's COI on the net amount at risk nar, from the shadow
// account's COI table (issue age and policy year) or its scale at the
// attained age (past the scale's end, at lastAge: shadowCOIAge), and its
// value at τ: av grown to τ by growTo, plus the premium prem, less the
// fees, the COI and the withdrawal pw. id and name are the policy's and the
// account's, for an error.
func (m *shadowMonth) toTau(sc *ShadowCharges, id, name string, nar, av, growTo, prem, pw float64, issueAge, policyYear, attained, lastAge int) error {
	m.coi = 0
	if sc.COITable != nil {
		if nar > 0 {
			m.coi = sc.COITable.monthly(nar, issueAge, policyYear)
		}
	} else {
		var err error
		if m.coi, err = coiAt(id, sc.COIPer1000, nar, shadowCOIAge(sc.COIPer1000, attained, lastAge)); err != nil {
			return fmt.Errorf("shadow account %s: %w", name, err)
		}
	}
	m.avTau = av*growTo + prem - m.fees - m.coi - pw
	return nil
}

// shadowCOIAge is the attained age a COI scale is read at: the policy's, or
// lastAge, its last attainable age, when the scale stops before an age past
// it.
func shadowCOIAge(scale RatesByAge, attained, lastAge int) int {
	if _, ok := scale.Rate(attained); !ok && attained > lastAge {
		return lastAge
	}
	return attained
}

// negativeRateGrowth is a negative balance rate's growth factors to and
// from τ over a month (0, 0 for none).
func negativeRateGrowth(r *float64, tau float64) (to, after float64) {
	if r == nil {
		return 0, 0
	}
	return math.Pow(1+*r, tau/12), math.Pow(1+*r, (1-tau)/12)
}

// sgAccrues reports, by policy month, whether a premium test's minimum
// falls due: below the guarantee's end (sgEndMonth; -1 for life), whether or
// not premiums are still payable.
func sgAccrues(end int) func(int) bool {
	return func(m int) bool { return m >= 0 && (end < 0 || m < end) }
}

// minimumPremiumPattern sets the premium pattern of a record with
// premium_pattern: minimum: a minimumPayer over the basis' premium-based
// guarantees.
func minimumPremiumPattern(ul *assumptions.PolicyUniversalLife, mp *ModelPoint, p *PremiumPattern) error {
	if p.Type == FixedPctPremium {
		return fieldErr(fmt.Errorf("%s: premium.type fixed_pct cannot go with premium_pattern minimum; select a fixed_amount premium to pay the guarantee minimum", mp.ID), "premium.type", "premium_pattern")
	}
	mpay := &minimumPayer{dur0: mp.DurationMonths, firstNone: -1}
	for i, g := range ul.SecondaryGuarantees {
		if !g.PremiumBased() {
			continue
		}
		minimum, err := sgMinimum(g, mp)
		if err != nil {
			return err
		}
		mpay.members = append(mpay.members, payerMember{index: i, minimum: minimum, end: sgEndMonth(g, mp),
			inAdvance: g.Kind == assumptions.SGCumulativePremium && g.Accrual == assumptions.SGAccrueAnnual})
	}
	if len(mpay.members) == 0 {
		return fmt.Errorf("%s: premium_pattern minimum pays a premium-based guarantee's premium; the basis has only shadow account guarantees", mp.ID)
	}
	p.minimum = mpay
	return nil
}

// minimumPayer is the premium of a record with premium_pattern: minimum
// (PremiumPattern.minimum). Each month it pays the minimum (or specified)
// premium of the premium-based guarantee still alive (not ended, not lost)
// that lasts longest: one for life lasts longest, ties go to the higher
// minimum in the policy year, then to the basis order. It is paid exactly
// (no persistency): by the record's mode, or, for a cumulative_premium
// guarantee with accrual: annual, all of it at each anniversary (in
// advance), so the payment is never behind the accrual. When that guarantee
// ends or is lost the next one is paid; with none alive, nothing. A
// guarantee is lost only from the projection start (sg_status lost, or a
// test failed for good or voided by a loan, as the policy's MultiGuarantee
// records it); before it, for the premiums rebuilt from issue, only the
// guarantees' ends count.
type minimumPayer struct {
	members []payerMember
	dur0    int // the policy month at the projection start
	// lost reports whether the guarantee at an index of the basis' is lost
	// (MultiGuarantee.lost, set by ulGuarantees); nil before the guarantees
	// are built.
	lost func(index int) bool
	// firstNone is the first policy month from the projection start a
	// premium fell due with no premium-based guarantee alive; -1 for none.
	firstNone int
}

// payerMember is a premium-based guarantee a minimumPayer can pay: its
// index in the basis' guarantees (and the MultiGuarantee's members), its
// annual minimum by policy year, whether it is paid at each anniversary,
// and the policy month it ends at (-1 for life).
type payerMember struct {
	index     int
	minimum   func(policyYear int) float64
	inAdvance bool
	end       int
}

// lastsLonger reports whether a guarantee ending at policy month a (-1 for
// life) lasts longer than one ending at b.
func lastsLonger(a, b int) bool { return b >= 0 && (a < 0 || a > b) }

// premium is the premium per policy due in a policy month, with
// paymentsPerYear payments a year by the record's mode.
func (p *minimumPayer) premium(policyMonth, paymentsPerYear int) float64 {
	py := policyMonth/12 + 1
	best, amount := -1, 0.0
	for i := range p.members {
		m := &p.members[i]
		if m.end >= 0 && policyMonth >= m.end || policyMonth >= p.dur0 && p.lost != nil && p.lost(m.index) {
			continue
		}
		x := m.minimum(py)
		if b := best; b < 0 || lastsLonger(m.end, p.members[b].end) || m.end == p.members[b].end && x > amount {
			best, amount = i, x
		}
	}
	switch {
	case best < 0:
		if policyMonth >= p.dur0 && (p.firstNone < 0 || policyMonth < p.firstNone) {
			p.firstNone = policyMonth
		}
		return 0
	case p.members[best].inAdvance:
		if policyMonth%12 != 0 {
			return 0
		}
		return amount
	}
	return amount / float64(paymentsPerYear)
}

// unguaranteed is the policies in force (inForce, by projection month) in
// the first month a premium fell due with no premium-based guarantee left
// for the payer to pay; 0 when there was none.
func (p *minimumPayer) unguaranteed(inForce []float64) float64 {
	if p.firstNone < 0 {
		return 0
	}
	if t := p.firstNone - p.dur0; t < len(inForce) {
		return inForce[t]
	}
	return 0
}

// writeSG writes a UL or IUL contract's secondary guarantee results, when
// its basis has secondary guarantees (avb.Guarantee a MultiGuarantee): the
// guarantee columns into cf and their summary into sum; shadow is the
// shadow accounts' values at the projection start. Nothing without one.
func (e *Engine) writeSG(cf *CashFlows, sum *Summary, avb *AccountValueBasis, res *CashValueResult, mp *ModelPoint, shadow map[string]float64) {
	if mg, ok := avb.Guarantee.(*MultiGuarantee); ok {
		cf.SG = sgFlows(mg, &res.AccountValue.Flows, e.n, avb.Deficit != nil)
		sum.SG = sgSummary(cf.SG, mp, shadow)
		if len(mg.Members) > 1 {
			sum.SG.OpeningFundingByGuarantee = make([]SGOpeningFunding, len(mg.Members))
		}
		for i, member := range mg.Members {
			var funding float64
			switch g := member.Test.(type) {
			case ShadowAccountGuarantee:
				funding = shadow[g.Account]
			case *CumulativePremiumGuarantee:
				funding = g.OpeningPaid - g.OpeningDue
			case *SpecifiedPremiumGuarantee:
				funding = g.OpeningPaid - g.OpeningDue
			default:
				continue
			}
			if len(mg.Members) == 1 {
				sum.SG.OpeningFunding, sum.SG.HasOpeningFunding = funding, true
			} else {
				sum.SG.OpeningFundingByGuarantee[i] = SGOpeningFunding{Value: funding, Valid: true}
			}
		}
		if e.rollAt > 0 { // a rolled snapshot's guarantee state at the start of month rollAt (rolled_av.go)
			writeRolledSG(cf, mg, &res.AccountValue.Flows, avb.Deficit != nil, e.rollAt)
		}
	}
	if p := mp.Premium; p != nil && p.minimum != nil {
		sum.MinimumUnguaranteed = p.minimum.unguaranteed(res.AccountValue.Flows.InForce[:e.n])
		p.minimum.lost = nil // the summary's model point keeps the pattern, not the guarantees' history
	}
}

// sgFlows builds a UL policy's secondary guarantee results from its
// projection; deficit is set with zero_av_charges: deficit.
func sgFlows(mg *MultiGuarantee, f *AccountValueFlows, n int, deficit bool) *SGFlows {
	h := &mg.History
	out := &SGFlows{HasDeficit: deficit}
	sgFlowCols.alloc(out, n)
	copy(out.GuaranteeDeficit, f.DeficitEOM[:n])
	copy(out.DeficitRepaid, f.DeficitRepaid[:n])
	copy(out.Deficit, f.Deficit[:n])
	for t := 0; t < n; t++ {
		out.GuaranteedZeroAV[t] = f.GuaranteedZeroAV[t]
		out.GuaranteeCost[t] = f.GuaranteeCost[t]
		out.GuaranteeCostCOI[t] = f.GuaranteeCostCOI[t]
		out.GuaranteeCostFees[t] = f.GuaranteeCost[t] - f.GuaranteeCostCOI[t]
		out.PVGuaranteeCost += f.GuaranteeCost[t] * f.Discount[t]
		out.PVDeficitRepaid += f.DeficitRepaid[t] * f.Discount[t]
		if t < len(h.Holding) && f.InForce[t] >= InForceEpsilon { // nothing to hold once the policy has gone
			if k := h.Holding[t]; k >= 0 {
				out.Holding[t] = sgMemberName(mg.Members[k])
			}
			if h.Exhausted[t] {
				out.Exhausted[t] = 1
			}
		}
	}
	for t := 0; t < n && t < len(h.Holding); t++ {
		if h.Holding[t] == -1 { // a guarantee could hold the policy, and none does
			out.GuaranteeLapses[t] = f.DefaultLapses[t] // with those a loan turns into surrenders
		}
	}
	for i, m := range mg.Members {
		g := SGGuaranteeFlows{Kind: m.Kind, Loans: m.Loans}
		sgGuaranteeCols.alloc(&g, n)
		g.Name = sgMemberName(m)
		if tt, ok := m.Test.(ShadowAccountGuarantee); ok {
			a, _ := f.Account(tt.Account)
			copy(g.ShadowAtTiming, a.AVAtTiming)
			copy(g.Shadow, a.AVEnd)
			copy(g.ShadowCOI, a.COI)
			copy(g.ShadowFees, a.Fees)
			copy(g.ShadowInterest, a.Interest)
		}
		for t := 0; t < n && t < len(h.Holding); t++ {
			if f.InForce[t] < InForceEpsilon { // the policy has gone: its per-policy values are 0
				clear(g.ShadowAtTiming[t : t+1])
				continue
			}
			g.Pass[t] = h.Passing[i][t]
			g.Passing[t] = f.InForce[t] * h.Passing[i][t]
			g.PremiumsPaid[t], g.MinimumDue[t] = h.Paid[i][t], h.Due[i][t]
			g.Debt[t] = h.Debt[t]
		}
		out.Guarantees = append(out.Guarantees, g)
	}
	return out
}

// sgMemberName is a guarantee's name in the basis.
func sgMemberName(m SGMember) string {
	switch tt := m.Test.(type) {
	case ShadowAccountGuarantee:
		return tt.Account
	case *CumulativePremiumGuarantee:
		return tt.Label
	case *SpecifiedPremiumGuarantee:
		return tt.Label
	}
	return m.Test.Name()
}

// sgSummary is the policy summary's secondary guarantee values.
func sgSummary(f *SGFlows, mp *ModelPoint, opening map[string]float64) *SGSummary {
	s := &SGSummary{Status: mp.UniversalLife.SGStatus, PVGuaranteeCost: f.PVGuaranteeCost, PVDeficitRepaid: f.PVDeficitRepaid}
	for _, g := range f.Guarantees {
		if g.Kind == assumptions.SGShadowAccount {
			s.OpeningShadow = append(s.OpeningShadow, opening[g.Name])
		}
	}
	for t, x := range f.Exhausted {
		if x > 0 {
			s.FirstZeroAVMonth = t + 1
			break
		}
	}
	return s
}

// SGAggregate is the secondary guarantee totals of a group of policies, by
// month, and by guarantee name.
type SGAggregate struct {
	GuaranteedZeroAV, GuaranteeCost, GuaranteeLapses []float64
	// HasDeficit is set when a group's policies carry a guarantee deficit
	// (zero_av_charges: deficit); then GuaranteeDeficit (month-end) and
	// DeficitRepaid are their totals.
	HasDeficit                      bool
	GuaranteeDeficit, DeficitRepaid []float64
	// Passing and Shadow (a shadow account guarantee's month-end value) by
	// guarantee name; Kinds the kind of each name.
	Passing, Shadow map[string][]float64
	Kinds           map[string]assumptions.SGKind
	PVGuaranteeCost float64
	PVDeficitRepaid float64 // the PV of DeficitRepaid
	// Line is the line whose guarantees the names are keyed by, as
	// <line>_<guarantee> (KeyGuaranteesByLine), so a company total never
	// merges two lines' guarantees of the same name; "" when not keyed.
	Line string
}

// sgDeficitCols are SGAggregate's guarantee deficit columns, added only from a policy or group with a deficit (HasDeficit).
var sgDeficitCols = colSet[SGAggregate]{
	{"GuaranteeDeficit", func(s *SGAggregate) *[]float64 { return &s.GuaranteeDeficit }, nil},
	{"DeficitRepaid", func(s *SGAggregate) *[]float64 { return &s.DeficitRepaid }, nil},
}

// sgDeficitPairs add a policy's guarantee deficit columns, when it has a deficit.
var sgDeficitPairs = pairsByName(sgDeficitCols, sgFlowCols)

// sgAggCols are SGAggregate's monthly columns added for every group; sgDeficitCols those added only for one with a deficit.
var sgAggCols = colSet[SGAggregate]{
	{"GuaranteedZeroAV", func(s *SGAggregate) *[]float64 { return &s.GuaranteedZeroAV }, nil},
	{"GuaranteeCost", func(s *SGAggregate) *[]float64 { return &s.GuaranteeCost }, nil},
	{"GuaranteeLapses", func(s *SGAggregate) *[]float64 { return &s.GuaranteeLapses }, nil},
}

// sgPairs add a policy's secondary guarantee columns into the group's.
var sgPairs = pairsByName(sgAggCols, sgFlowCols)

func (a *Aggregate) sg() *SGAggregate {
	if a.SG == nil {
		a.SG = &SGAggregate{Passing: map[string][]float64{}, Shadow: map[string][]float64{}, Kinds: map[string]assumptions.SGKind{}}
		sgAggCols.alloc(a.SG, a.Len())
		sgDeficitCols.alloc(a.SG, a.Len())
	}
	return a.SG
}

// column returns the named column of m, adding a zero one.
func sgColumn(m map[string][]float64, name string, n int) []float64 {
	if m[name] == nil {
		m[name] = make([]float64, n)
	}
	return m[name]
}

// addSG adds a policy's secondary guarantee results (nil adds nothing).
func (a *Aggregate) addSG(f *SGFlows) {
	if f == nil {
		return
	}
	g := a.sg()
	n := a.Len()
	sgPairs.add(g, f)
	if f.HasDeficit { // by hand: only a policy with a deficit
		g.HasDeficit = true
		sgDeficitPairs.add(g, f)
	}
	// Passing and Shadow are columns by guarantee name, in maps: added by
	// hand, each cell on its own.
	for _, x := range f.Guarantees {
		g.Kinds[x.Name] = x.Kind
		p := sgColumn(g.Passing, x.Name, n)
		for t := range p {
			p[t] += x.Passing[t]
		}
		if x.Kind == assumptions.SGShadowAccount {
			s := sgColumn(g.Shadow, x.Name, n)
			for t := range s {
				s[t] += x.Shadow[t]
			}
		}
	}
	g.PVGuaranteeCost += f.PVGuaranteeCost
	g.PVDeficitRepaid += f.PVDeficitRepaid
}

// mergeSG adds another group's secondary guarantee totals.
func (a *Aggregate) mergeSG(o *SGAggregate) {
	if o == nil {
		return
	}
	g := a.sg()
	if len(g.Kinds) == 0 {
		g.Line = o.Line
	} else if g.Line != o.Line {
		g.Line = ""
	}
	n := a.Len()
	sgAggCols.add(g, o)
	if o.HasDeficit { // by hand: only a group with a deficit
		g.HasDeficit = true
		sgDeficitCols.add(g, o)
	}
	for name, kind := range o.Kinds {
		g.Kinds[name] = kind
	}
	// Passing and Shadow by hand, as in addSG; the map order moves no cell.
	for _, m := range []struct{ dst, src map[string][]float64 }{{g.Passing, o.Passing}, {g.Shadow, o.Shadow}} {
		for name, col := range m.src {
			d := sgColumn(m.dst, name, n)
			for t := range d {
				d[t] += col[t]
			}
		}
	}
	g.PVGuaranteeCost += o.PVGuaranteeCost
	g.PVDeficitRepaid += o.PVDeficitRepaid
}

// KeyGuaranteesByLine renames the aggregate's guarantees <line>_<name>,
// once (a no-op when they already are, or without guarantees): a line's
// total in the company results, whose total then keeps each line's
// guarantees apart.
func (a *Aggregate) KeyGuaranteesByLine(line string) {
	g := a.SG
	if g == nil || g.Line == line {
		return
	}
	key := func(m map[string][]float64) map[string][]float64 {
		out := make(map[string][]float64, len(m))
		for name, col := range m {
			out[line+"_"+name] = col
		}
		return out
	}
	g.Passing, g.Shadow = key(g.Passing), key(g.Shadow)
	kinds := make(map[string]assumptions.SGKind, len(g.Kinds))
	for name, k := range g.Kinds {
		kinds[line+"_"+name] = k
	}
	g.Kinds, g.Line = kinds, line
}

// PVCostNetOfRepayment is the PV of the guarantee cost less what was later
// repaid toward the deficit; 0 without guarantees (nil).
func (a *SGAggregate) PVCostNetOfRepayment() float64 {
	if a == nil {
		return 0
	}
	return a.PVGuaranteeCost - a.PVDeficitRepaid
}

// CostNetOfRepayment is month t's guarantee cost less the deficit repaid.
func (a *SGAggregate) CostNetOfRepayment(t int) float64 {
	if a.HasDeficit {
		return a.GuaranteeCost[t] - a.DeficitRepaid[t]
	}
	return a.GuaranteeCost[t]
}

// Names lists the guarantee names in the aggregate, sorted.
func (a *SGAggregate) Names() []string {
	if a == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(a.Kinds))
}

// EndGuaranteeDeficit is the guarantee deficit at the end of the
// projection (0 without one).
func (a *SGAggregate) EndGuaranteeDeficit() float64 {
	if a == nil || len(a.GuaranteeDeficit) == 0 {
		return 0
	}
	return a.GuaranteeDeficit[len(a.GuaranteeDeficit)-1]
}

// PVCost is the PV of the guarantee cost; 0 for a group without
// secondary guarantees (nil).
func (a *SGAggregate) PVCost() float64 {
	if a == nil {
		return 0
	}
	return a.PVGuaranteeCost
}

// EndGuaranteedZeroAV is the policies kept in force by a guarantee with an
// exhausted account value at the end of the projection.
func (a *SGAggregate) EndGuaranteedZeroAV() float64 {
	if a == nil || len(a.GuaranteedZeroAV) == 0 {
		return 0
	}
	return a.GuaranteedZeroAV[len(a.GuaranteedZeroAV)-1]
}

// deficitStep is a guarantee deficit (AccountValueBasis.Deficit) in the
// account value month loop (accountvalue.go): repaid first from premiums at
// τ, kept off the value loans are a share of, paid off when the last
// guarantee is lost (or the policies lapse), grown by the charges waived
// while a guarantee holds a policy at a zero account value, and carried to
// the month-end. Nil without a deficit: every method then does nothing or
// returns its input.
type deficitStep struct {
	lost             interface{ LostThisMonth() bool } // the guarantee, when it says when the last test is lost
	growTo, growFrom float64                           // the deficit's growth to τ and from τ
	// def is the deficit per policy at the month-end (the opening at the
	// projection start); atTau this month's at τ, share the part of each
	// account's net premium repaying it, and lapse whether the account
	// value could not pay it off when the last guarantee was lost.
	def, atTau, share float64
	lapse             bool
	// matured is what the policies maturing this month repaid of the
	// deficit (all of them; mature).
	matured float64
}

// start readies the step for a policy.
func (d *deficitStep) start(dfc *GuaranteeDeficit, g AccountValueGuarantee, tau float64) {
	*d = deficitStep{def: dfc.Opening, growTo: math.Pow(1+dfc.Rate, tau/12), growFrom: math.Pow(1+dfc.Rate, (1-tau)/12)}
	d.lost, _ = g.(interface{ LostThisMonth() bool })
}

// toTau grows the deficit to τ, and repays it from the month's premium
// net of its front-end load (charged: loadRate and bonusRate), in
// proportion to each real account's share of it.
func (d *deficitStep) toTau(premium float64, charged bool, loadRate, bonusRate float64, accts []accountState, realIdx []int) {
	if d == nil {
		return
	}
	d.share, d.lapse = 0, false
	d.atTau = d.def * d.growTo
	if d.atTau > 0 && premium > 0 {
		net := 0.0
		for _, k := range realIdx {
			in := premium * accts[k].acct.PremiumAllocation
			if charged {
				in *= 1 - loadRate + bonusRate
			}
			net += in
		}
		if net > 0 {
			repay := math.Min(d.atTau, net)
			d.share, d.atTau = repay/net, d.atTau-repay
		}
	}
}

// repay is a real account's premium in after its part of the deficit's
// repayment (s.repaid).
func (d *deficitStep) repay(s *accountState, in float64) float64 {
	if d == nil {
		return in
	}
	s.repaid = 0
	if d.share > 0 {
		s.repaid = in * d.share
		in -= s.repaid
	}
	return in
}

// lendOn is the value at τ loans are a share of: less the deficit.
func (d *deficitStep) lendOn(avTau float64) float64 {
	if d == nil {
		return avTau
	}
	return avTau - d.atTau
}

// payOff is the account value at τ after the deficit is paid off, when
// the last guarantee is lost this month: by the earning accounts, in
// proportion, when they can; otherwise the policies left lapse (exits).
func (d *deficitStep) payOff(avTau float64, accts []accountState, realIdx []int) float64 {
	if d == nil || d.lost == nil || !(d.atTau > 0) || !d.lost.LostThisMonth() {
		return avTau
	}
	free := 0.0
	for _, k := range realIdx {
		free += math.Max(accts[k].avTau, 0)
	}
	if free < d.atTau {
		d.lapse = true
		return avTau
	}
	for _, k := range realIdx {
		s := &accts[k]
		x := d.atTau * math.Max(s.avTau, 0) / free
		s.avTau -= x
		s.repaid += x
	}
	avTau, d.atTau = avTau-d.atTau, 0
	return avTau
}

// mature repays the deficit at τ from what the policies maturing this month
// (maturities, all of them) are paid: their account value at τ with any
// term credit, every account but the shadow accounts, in proportion to it,
// at most all of it (UL E2: maturity pays max(0, AV + credit − deficit), as
// the cash value is net of the deficit). s.matRepaid is each account's part
// per maturing policy.
func (d *deficitStep) mature(maturities float64, accts []accountState) {
	if d == nil {
		return
	}
	d.matured = 0
	paid := 0.0
	for k := range accts {
		s := &accts[k]
		s.matRepaid = 0
		if !s.shadow {
			paid += math.Max(s.avTau+s.matCredit, 0)
		}
	}
	if !(maturities > 0) || !(d.atTau > 0) || !(paid > 0) {
		return
	}
	x := math.Min(d.atTau, paid)
	for k := range accts {
		if s := &accts[k]; !s.shadow {
			s.matRepaid = x * math.Max(s.avTau+s.matCredit, 0) / paid
		}
	}
	d.matured = maturities * x
}

// exits are the zero-AV lapses and whether a guarantee holds the policies
// at a zero account value, after the deficit: when the account value could
// not pay it off, every policy left (staying, before maturities) lapses
// with nothing paid. While a guarantee holds them, the charges the account
// value could not cover (waived) are added to the deficit.
func (d *deficitStep) exits(zeroLapses float64, held bool, staying, waived float64) (float64, bool) {
	if d == nil {
		return zeroLapses, held
	}
	if d.lapse { // the account value cannot pay off the deficit: nothing is paid
		zeroLapses, held = staying, false
	}
	if held { // the charges the account value could not cover
		d.atTau += waived
	}
	return zeroLapses, held
}

// writeAccount writes an account's part of the month's repayment, the
// maturing policies' included (maturities).
func (d *deficitStep) writeAccount(f *AccountFlows, t int, lives, maturities float64, s *accountState) {
	if d == nil {
		return
	}
	f.DeficitRepaid[t] = lives * s.repaid
	if s.matRepaid != 0 {
		f.DeficitRepaid[t] += maturities * s.matRepaid
	}
}

// write writes the deficit at τ, what was repaid and the deficit at the
// month-end for the policies staying, and carries it to the next month.
func (d *deficitStep) write(f *AccountValueFlows, t int, lives, stay float64, accts []accountState, realIdx []int) {
	if d == nil {
		return
	}
	repaidAll := 0.0
	for _, k := range realIdx {
		repaidAll += accts[k].repaid
	}
	f.Deficit[t], f.DeficitRepaid[t] = d.atTau, lives*repaidAll
	if d.matured != 0 {
		f.DeficitRepaid[t] += d.matured
	}
	d.def = d.atTau * d.growFrom
	if stay < InForceEpsilon { // no deficit once no policy is held in force
		d.def = 0
	}
	f.DeficitAtEnd[t], f.DeficitEOM[t] = d.def, stay*d.def
}

// shadowStep is a policy's shadow accounts in the account value month loop
// (accountvalue.go): their own premium load, fees and COI, and the policy's
// withdrawals, to τ (they may go negative, growing then at their negative
// balance rate); their values at τ are the guarantees' state. They stop, at
// a value of 0, once the contract has gone (no policy in force at the start
// of the month: after maturity, or the last death or lapse) and from their
// guarantee's end (ShadowCharges.Stops). Nil without shadow accounts: every
// method then does nothing or returns its input.
type shadowStep struct {
	state map[string]float64 // each shadow account at τ; kept with the buffer, cleared per policy
	// lastAge is the policy's last attainable age (A8): a COI scale by
	// attained age need not go further, as an age past it the scale does not
	// give is read at it (past it, every policy left dies in the month).
	lastAge int
}

// start readies the step for a policy whose last attainable age is lastAge.
func (sh *shadowStep) start(lastAge int) {
	if sh.state == nil {
		sh.state = map[string]float64{}
	}
	clear(sh.state)
	sh.lastAge = lastAge
}

// states is each shadow account at τ this month (nil without).
func (sh *shadowStep) states() map[string]float64 {
	if sh == nil {
		return nil
	}
	return sh.state
}

// toTau takes each shadow account to τ in policy month dur, lives the
// policies in force at the start of the month: its premium, its own COI on
// the net amount at risk (from its COI table or scale), its premium load
// (split at target, by policy year or flat), fees and per-1,000 charge, and
// the policy's withdrawal; premium is planned × share, the premium each
// payer pays times the share paying, and a load split at target splits
// planned. The net amount at risk is on the shadow's value
// at the start of the month with a corridor of 1, or with PolicyNAR on the
// base the policy's NAROn names (u's) and the death benefit's corridor at
// the attained age (corridor); on max(value, 0) either way, so a negative
// shadow account pays COI on the death benefit only and its deficit grows
// at its own rate (or its negative balance rate), never at the COI rate.
func (sh *shadowStep) toTau(id string, accts []accountState, dbs *deathBenefitState, u *ulStep, corridor, lives, premium, planned, share, withdrawal, face float64, issueAge, dur, policyYear, attained int) error {
	if sh == nil {
		return nil
	}
	for k := range accts {
		s := &accts[k]
		if !s.shadow {
			continue
		}
		sc := s.acct.Shadow
		if lives <= 0 || sc.Stops && dur >= sc.StopMonth { // the contract has gone, or the guarantee has ended
			s.av, s.prem, s.fees, s.coi, s.pw, s.avTau = 0, 0, 0, 0, 0, 0
			sh.state[s.acct.Name] = 0
			continue
		}
		s.prem = premium * s.acct.PremiumAllocation
		m := shadowCharges(sc, s.split, policyYear, s.prem, planned*s.acct.PremiumAllocation, share, s.av, face)
		narOn, cor, nar := s.av, 1.0, narOnFace
		growTo := s.growTo
		if sc.NegativeRate != nil && s.av < 0 {
			growTo = s.negTo
		}
		if sc.PolicyNAR { // the policy's formula, on the shadow's own values
			narOn = u.narOn(narOn, s.av*growTo+s.prem-m.premLoad, sc.PolicyFee/12, m.per1000, withdrawal, 0, m.pctFee)
			cor, nar = corridor, u.nar
		}
		if err := m.toTau(sc, id, s.acct.Name, nar(dbs, math.Max(narOn, 0), cor, withdrawal), s.av, growTo, s.prem, withdrawal, issueAge, policyYear, attained, sh.lastAge); err != nil {
			return err
		}
		s.fees, s.coi, s.pw, s.avTau = m.fees, m.coi, withdrawal, m.avTau
		sh.state[s.acct.Name] = s.avTau
	}
	return nil
}

// growAfter is an account's growth from τ to the month-end: a shadow
// account's negative balance rate when it is below 0.
func (sh *shadowStep) growAfter(s *accountState) float64 {
	if sh != nil && s.shadow && s.acct.Shadow.NegativeRate != nil && s.avTau < 0 {
		return s.negAfter
	}
	return s.growAfter
}

// interest writes a shadow account's interest under a negative balance
// rate: to τ on the opening value and from τ for those staying, each at
// its own rate (over the base formula's).
func (sh *shadowStep) interest(f *AccountFlows, t int, s *accountState, lives, stay float64) {
	if sh == nil || !s.shadow || s.acct.Shadow.NegativeRate == nil {
		return
	}
	f.Interest[t] = lives*(s.avTau-s.av-s.prem+s.fees+s.coi+s.pw) + stay*(s.end-s.avTau)
}

// guaranteeStep is a guarantee keeping contracts in force at a zero account
// value (AccountValueBasis.Guarantee, or a living benefit rider) in the
// account value month loop (accountvalue.go): a MonthlyGuarantee's test
// every month and its surrender rate while it passes, the share it keeps in
// force when the account value is exhausted (keptShare), and the
// guarantee's cost. Nil with neither: every method then does nothing or
// returns its input (a kept share of 0).
type guaranteeStep struct {
	b      *AccountValueBasis
	mg     MonthlyGuarantee // nil when the guarantee is not tested monthly
	shadow map[string]float64
	// The premiums and withdrawals per policy from the projection start.
	cumPremium, cumWithdrawal float64
	// gone is set in a month the contract has gone (no policy in force at
	// its start): nothing is tested and nothing kept in force.
	gone bool
	// overloaned is set in a month the policy loan has reached the gross
	// value (loanStep.overloaned): the policies leave as overloan lapses,
	// so the guarantee keeps none in force, whatever its loans setting.
	overloaned bool
}

// start readies the step for a policy, its shadow accounts' values at τ in
// shadow (nil for none).
func (g *guaranteeStep) start(b *AccountValueBasis, shadow map[string]float64) {
	*g = guaranteeStep{b: b, shadow: shadow}
	g.mg, _ = b.Guarantee.(MonthlyGuarantee)
}

// overloan records whether the policies are overloaned this month (after
// the month's test, before the exits read what the guarantee keeps).
func (g *guaranteeStep) overloan(overloaned bool) {
	if g == nil {
		return
	}
	g.overloaned = overloaned
}

// add adds the month's premium and withdrawal per policy to the totals
// from the projection start.
func (g *guaranteeStep) add(premium, withdrawal float64) {
	if g == nil {
		return
	}
	g.cumPremium += premium
	g.cumWithdrawal += withdrawal
}

// state is the guarantee's state in policy month dur.
func (g *guaranteeStep) state(dur int, premium, withdrawal float64, exhausted bool, debt float64) GuaranteeState {
	return GuaranteeState{PolicyMonth: dur, Shadow: g.shadow, Premium: premium, Withdrawal: withdrawal,
		CumulativePremiumsPaid: g.cumPremium, CumulativeWithdrawals: g.cumWithdrawal, Exhausted: exhausted, Debt: debt}
}

// test tests a MonthlyGuarantee, on the loan at τ (debt), and returns the
// month's surrender rate: GuaranteeLapse's while it passes. No test runs
// once the contract has gone (lives, in force at the start of the month, 0).
func (g *guaranteeStep) test(t, dur int, lives, premium, withdrawal float64, exhausted bool, debt float64,
	lapse assumptions.LapseRate, wm float64, dynamic *dynamicLapse) (assumptions.LapseRate, float64) {
	if g == nil {
		return lapse, wm
	}
	if g.gone = lives <= 0; g.gone || g.mg == nil {
		return lapse, wm
	}
	g.mg.Test(g.state(dur, premium, withdrawal, exhausted, debt))
	if gl := g.b.GuaranteeLapse; gl != nil && g.mg.Passing() {
		var cr, mk *float64
		if dynamic != nil { // the month's rates, as dynamic lapse took them
			cr, mk = &dynamic.credited, &dynamic.market[t]
		}
		return gl.month(dur, exhausted, cr, mk)
	}
	return lapse, wm
}

// kept is the share of the policies with an exhausted account value the
// guarantee keeps in force (keptShare): 0 without one, and once the
// contract has gone.
func (g *guaranteeStep) kept(dur int, premium, withdrawal float64, exhausted bool, debt float64) float64 {
	if g == nil || g.gone || g.overloaned {
		return 0
	}
	return keptShare(g.b, g.state(dur, premium, withdrawal, exhausted, debt))
}

// write writes the guarantee's cost in month t: when it holds the policies
// at a zero account value, the charges waived (all policies, and their COI
// part) and the policies staying then; 0 in other months.
func (g *guaranteeStep) write(f *AccountValueFlows, t int, held bool, lives, waived, waivedCOI, staying float64) {
	if g == nil {
		return
	}
	f.GuaranteeCost[t], f.GuaranteeCostCOI[t], f.GuaranteedZeroAV[t] = 0, 0, 0
	if held && lives >= InForceEpsilon { // no cost once no policy is held in force
		f.GuaranteeCost[t] = lives * waived
		f.GuaranteeCostCOI[t] = lives * waivedCOI
		f.GuaranteedZeroAV[t] = staying
	}
}

// ShadowGuaranteeReserveRoll exposes the contract's monthiversary shadow
// charges to a reserve basis. It uses the same rated COI, NAR discount,
// monthly fees and credits as the actual projection. It is stateless and
// takes policy month m from issue; split loads and scenario credits need
// history/economics and must be checked by the caller before using it.
func ShadowGuaranteeReserveRoll(g assumptions.PolicySecondaryGuarantee, ul *assumptions.PolicyUniversalLife, mp *ModelPoint) (func(float64, float64, int) (float64, error), error) {
	if g.HasLoadSplit || g.CreditedRate.Source != nil || g.HasNegativeBalanceRate {
		return nil, fmt.Errorf("shadow %s: reserve roll requires a single stateless charge/credit set", g.Name)
	}
	sc := shadowAccount(g, mp, ul.COIRating, ul.COIFlatExtra, ul.COIRateBasis).Shadow
	v := math.Pow(1+ul.NARDiscountRate, -1.0/12)
	return func(av, prem float64, m int) (float64, error) {
		py := m/12 + 1
		rate := g.CreditedRate.ByPolicyYear.At(py)
		if g.InterestBonusFromYear > 0 && py >= g.InterestBonusFromYear {
			rate += g.InterestBonus
		}
		sm := shadowCharges(sc, nil, py, prem, prem, 1, av, mp.Face)
		if err := sm.toTau(sc, mp.ID, g.Name, math.Max(mp.Face*v-math.Max(av, 0), 0), av, 1, prem, 0, mp.IssueAge, py, mp.IssueAge+py-1, ul.MaturityAge()-1); err != nil {
			return 0, err
		}
		return sm.avTau * math.Pow(1+rate, 1.0/12), nil
	}, nil
}
