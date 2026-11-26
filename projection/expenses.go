package projection

// Expenses: the company's commissions and expenses, for every product
// (traditional life, payout annuities and account value contracts). They are
// aggregate outgo, paid by the company from its own funds. Charges deducted
// from a policyholder's account value (COI, M&E, rider and policy fees) are
// not expenses; they are in the account value module (accountvalue.go).
//
// For month t, in policy year y, with
//
//	P   premiums received in the month, all policies
//	AV  the policies' account value at the start of the month (0 for
//	    traditional life and payout annuities)
//	N   policies in force at the start of the month
//	N'  policies charged per-policy maintenance: N, plus reduced paid-up
//	    policies (traditional life) or certain-only annuitants (SPIA)
//	I   the expense inflation index (1 in month 0, then compounded monthly at
//	    expenses.inflation)
//
// the basis gives, all from the liability assumptions file:
//
//	commissions  upfront, y = 1:  P × upfront_pct_of_premium + AV × upfront_pct_of_av / 12
//	             trail, y ≥ 2:    P × trail_pct_of_premium(y) + AV × trail_pct_of_av(y) / 12
//	acquisition                   P × pct_of_first_year_premium (y = 1), and in the issue
//	                              month N × (per_policy × I + per_1000_face × face / 1,000)
//	maintenance                   N' × per_policy_annual / 12 × I + AV × pct_of_av / 12
//	premium expense               P × pct_of_premium
//	premium tax                   P × premium_tax
//
// Trail rates are by policy year from year 2; the last repeats. The % of AV
// rates are annual and charged monthly, on the account value at the start of
// the month. Policies issued before the projection start have no issue month
// in the projection, so no per-policy or per-1,000 acquisition expense.
//
// Timing. Every product pays every commission and expense at τ
// (cash_flow_timing), with the rest of the month's flows.
//
// Traditional life and payout annuities have no account value: a basis that
// gives one of them a % of AV rate is an error, not ignored.
//
// Commissions split at a target premium (TargetCommissions, universal life)
// replace the % of premium rates: in each policy year, the premiums paid per
// policy up to the annual target premium earn up_to_target(y), and the rest
// excess(y), both by policy year from year 1 (the last repeats). They count
// as upfront in policy year 1 and trail after. For a policy in force at the
// projection start, the premiums already paid in the policy year in progress
// are rebuilt from its schedule (0 for a % of account value premium).
//
// Commission chargebacks (commissions.chargebacks, optional). When a policy
// dies or lapses early, a share of the commission already paid on it comes
// back to the company. With
//
//	B(t)        the base commission paid per policy since issue, to the end
//	            of month t: upfront (policy year 1, on premium and on account
//	            value) or all (upfront and trail), by the basis' base
//	D, L        the deaths and lapses of month t
//	d(y), l(y)  the death and lapse vectors in policy year y (0 after the
//	            last entry: the last rate does not repeat)
//
// the chargeback in month t is D × d(y) × B(t) + L × l(y) × B(t), positive
// (money back to the company), at τ with the rest of the month's flows. B
// is kept per policy in force: each month adds the month's base commission
// divided by the policies that paid it (N, less the lapses leaving before a
// due premium under lapse.on_due_date: before_premium), so the policies
// leaving are charged back on what one policy paid, not on the model
// point's total. The lapses leaving before a due premium are charged back
// on B(t − 1): that month's commission was not paid on them.
// Commissions stay gross; NetCommissions is commissions less chargebacks,
// and is what every net outgo (net cash flow, PVs, pv_cash_flows reserves,
// statements) takes.
//
// Lapses are every voluntary termination of a premium-paying policy, as each
// product passes them in expenseBase: traditional lapses and full surrenders
// (reduced paid-up elections included) and post-level-term shock lapses;
// account value surrenders (dynamic, overloan) and lapses on an exhausted
// account value. Deaths are the base policy's deaths (a payout annuity's:
// the contracts whose life-contingent payments a death ends). Neither are
// term expiries, maturities, annuitizations, accelerated critical illness
// claims, or reduced paid-up policies leaving later. Partial withdrawals
// carry no chargeback (a simplification). Rider commissions (riders.go, added
// after the base projection) join B in the months they are paid, divided by
// the same payers, and are charged back on the base policy's exits on the
// same schedule (RiderFlows.chargeBack); a rider ending alone is not an
// exit. Chargebacks are direct only: no treaty cedes them.
//
// A policy in force at the projection start has paid commission already:
// its record's commission_paid, else rebuilt from the premiums paid since
// issue (the premium module's) times the basis' commission rates on premium
// (commission on account value cannot be rebuilt, the account value history
// not being known, and counts 0 there; nor are rider commissions rebuilt:
// commission_paid may include them). A new issue starts from 0.

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// expenseBasis is one policy's commission and expense assumptions.
type expenseBasis struct {
	upfrontPctPremium float64                     // policy year 1
	trailPctPremium   assumptions.RepeatingVector // policy years 2, 3, ...
	upfrontPctAV      float64                     // annual, policy year 1
	trailPctAV        assumptions.RepeatingVector // annual, policy years 2, 3, ...
	acqPerPolicy      float64                     // issue month, inflated
	acqPer1000Face    float64                     // issue month
	acqPctFirstYear   float64                     // on policy year 1 premiums
	maintMonthly      float64                     // per policy per month, before inflation
	maintPctPremium   float64
	maintPctAV        float64 // annual
	premiumTax        float64
	// target, when set, splits commissions on premium at a target premium in
	// place of the % of premium rates.
	target *targetSplit
	// chargeback, when set, charges commission back on early exits.
	chargeback *chargebackState
	// The rates by policy year for year: the trails (on premium and on
	// account value) and the chargeback rates; rebuilt when the year
	// changes (0: not yet built).
	year                                    int
	trailPremium, trailAV, cbDeath, cbLapse float64
}

// rates sets the rates by policy year for policy year y.
func (b *expenseBasis) rates(y int) {
	b.year = y
	b.trailPremium, b.trailAV = b.trailPctPremium.At(y-1), b.trailPctAV.At(y-1) // the trails start at policy year 2: element 0 is year 2
	if cb := b.chargeback; cb != nil {
		b.cbDeath, b.cbLapse = cb.Death.At(y), cb.Lapse.At(y)
	}
}

// chargebackState is one policy's chargeback basis and its base commission
// paid per policy so far.
type chargebackState struct {
	assumptions.PolicyChargebacks
	perPolicy float64 // B, to the end of the last month projected
}

// chargebacks sets up commission chargebacks for a policy, and the flows'
// chargeback columns: on when the basis has a chargebacks block, with the
// base commission paid before the projection start (the record's
// commission_paid, else rebuilt). Call it after splitAtTarget.
func (b *expenseBasis) chargebacks(mp *ModelPoint, pb *assumptions.PolicyBasis, out *ExpenseFlows) error {
	out.Chargebacks = pb.Chargebacks != nil
	if pb.Chargebacks == nil {
		if mp.CommissionPaid != nil {
			return fmt.Errorf("%s: commission_paid needs a line whose basis has commissions.chargebacks", mp.ID)
		}
		return nil
	}
	cb := &chargebackState{PolicyChargebacks: *pb.Chargebacks}
	switch {
	case mp.CommissionPaid != nil:
		if err := yamlx.NonNegative(mp.ID+": commission_paid", *mp.CommissionPaid); err != nil {
			return err
		}
		cb.perPolicy = *mp.CommissionPaid
	case mp.PaidMonths > 0:
		cb.perPolicy = b.commissionPaidBefore(mp, cb.Base)
	}
	b.chargeback = cb
	return nil
}

// commissionPaidBefore rebuilds the base commission paid per policy before
// the projection start: the premiums paid in each month since issue (the
// premium module's) times the basis' commission rates on premium; split at
// a target, each payer's planned premium is split and the commission
// scaled by the share paying (targetSplit.commission).
func (b *expenseBasis) commissionPaidBefore(mp *ModelPoint, base assumptions.ChargebackBase) float64 {
	var split *targetSplit
	if b.target != nil {
		split = &targetSplit{TargetCommissions: b.target.TargetCommissions}
	}
	paid := 0.0
	for m := 0; m < mp.PaidMonths; m++ {
		y := m/12 + 1
		if y > 1 && base == assumptions.ChargebackUpfront {
			break
		}
		if split != nil {
			paid += split.commission(y, mp.plannedPremiumAt(m, 0), mp.premiumShare(m))
		} else {
			paid += mp.PremiumAt(m, 0) * b.commissionRate(y)
		}
	}
	return paid
}

// commissionRate is the basis' commission rate on premium in policy year
// y: upfront in year 1, the trail after (by policy year from year 2: the
// trail's element 0 is year 2).
func (b *expenseBasis) commissionRate(y int) float64 {
	switch {
	case y <= 1:
		return b.upfrontPctPremium
	case y == b.year: // rates has built the year's trail
		return b.trailPremium
	}
	return b.trailPctPremium.At(y - 1)
}

// premiumCharges are the charges on a premium (onPremium): the commission,
// upfront in policy year 1 and trail after, the premium expense, the
// premium tax and the acquisition expense on a policy year 1 premium.
type premiumCharges struct {
	upfront, trail, premium, premiumTax, acquisition float64
}

// onPremium is the charges on premium p paid in policy year y at
// commission rate comm, with the basis' premium expense
// (pct_of_premium), premium tax and acquisition % of first-year premium:
//
//	commission   p × comm (upfront in policy year 1, trail after)
//	premium      p × pct_of_premium
//	premium tax  p × premium_tax
//	acquisition  p × pct_of_first_year_premium, in policy year 1
//
// The base premium (month) and rider premiums (applyRiders) both take
// their charges from it.
func (b *expenseBasis) onPremium(p float64, y int, comm float64) premiumCharges {
	c := premiumCharges{premium: p * b.maintPctPremium, premiumTax: p * b.premiumTax}
	if y <= 1 {
		c.upfront = p * comm
		c.acquisition = p * b.acqPctFirstYear
	} else {
		c.trail = p * comm
	}
	return c
}

// TargetCommissions are commissions on premium split at a target premium:
// premiums paid per policy in a policy year up to Target (annual, per
// policy) earn UpToTarget, and the rest Excess, both by policy year from
// year 1 (the last repeats; empty means none).
type TargetCommissions struct {
	Target             float64
	UpToTarget, Excess assumptions.RepeatingVector
}

// Validate checks the rates.
func (c TargetCommissions) Validate() error {
	errs := []error{yamlx.NonNegative("target premium", c.Target)} // nil entries are fine: errors.Join drops them
	for _, r := range []struct {
		name string
		xs   []float64
	}{{"up to target", c.UpToTarget}, {"excess", c.Excess}} {
		for i, x := range r.xs {
			errs = append(errs, yamlx.Within(fmt.Sprintf("commission %s in policy year %d", r.name, i+1), x, 0, 2))
		}
	}
	return errors.Join(errs...)
}

// targetSplit tracks the premiums paid in the policy year, for
// TargetCommissions.
type targetSplit struct {
	TargetCommissions
	year int     // the policy year paid is for
	paid float64 // per policy
}

// commission is the commission per policy on a premium paid in a policy
// year: planned, the premium each payer pays, is split at the target (each
// payer has paid the year's planned premiums so far, paid), and the
// commission scaled by share, the share of policies paying it
// (ModelPoint.premiumShare):
//
//	share × (upTo × UpToTarget + (planned − upTo) × Excess),  upTo = min(planned, max(Target − paid, 0))
func (s *targetSplit) commission(policyYear int, planned, share float64) float64 {
	upTo := s.take(policyYear, planned)
	return share * (upTo*s.UpToTarget.At(policyYear) + (planned-upTo)*s.Excess.At(policyYear))
}

// upTo is the part of planned, the premium each payer pays in a policy
// year, up to the target, the year's premiums paid so far counted (paid,
// 0 in a new year); it leaves the split as it is.
func (s *targetSplit) upTo(policyYear int, planned float64) float64 {
	paid := s.paid
	if policyYear != s.year {
		paid = 0
	}
	return math.Min(planned, math.Max(s.Target-paid, 0))
}

// take counts planned, the premium each payer pays in a policy year, in
// the year's premiums paid, and returns its part up to the target (upTo).
func (s *targetSplit) take(policyYear int, planned float64) float64 {
	upTo := s.upTo(policyYear, planned)
	if policyYear != s.year {
		s.year, s.paid = policyYear, 0
	}
	s.paid += planned
	return upTo
}

// rate is the split's rate on the premium per policy paid in a policy year,
// planned × share (the amount commission gives, as a share of that
// premium), taking the planned premium into the year's premiums paid.
// Equal rates up to and above the target give that rate exactly.
func (s *targetSplit) rate(policyYear int, planned, share float64) float64 {
	upTo, excess := s.UpToTarget.At(policyYear), s.Excess.At(policyYear)
	amount := s.commission(policyYear, planned, share)
	premium := planned * share
	if upTo == excess || premium == 0 {
		return upTo
	}
	return amount / premium
}

// splitAtTarget sets commissions on premium to c, for a policy at policy
// month dur at the projection start, with paidInYear the premiums per policy
// paid in the policy year in progress before then.
func (b *expenseBasis) splitAtTarget(c TargetCommissions, dur int, paidInYear float64) {
	b.target = newTargetSplit(c, dur, paidInYear)
}

// newTargetSplit is a split at target for a policy at policy month dur at
// the projection start, with paidInYear the premiums per policy paid in the
// policy year in progress before then (paidInPolicyYear). Commissions on
// premium use it, and so does a UL secondary guarantee's shadow account
// premium load split at target (its rates in place of the commissions').
func newTargetSplit(c TargetCommissions, dur int, paidInYear float64) *targetSplit {
	return &targetSplit{TargetCommissions: c, year: dur/12 + 1, paid: paidInYear}
}

// paidInPolicyYear is the premiums per payer paid in the policy year in
// progress at the projection start, before it (PaidMonths), from the
// premium module: the planned premiums, before persistency, as a split at
// target counts them.
func paidInPolicyYear(mp *ModelPoint) float64 {
	paid := 0.0
	for m := mp.DurationMonths / 12 * 12; m < mp.PaidMonths; m++ {
		paid += mp.plannedPremiumAt(m, 0)
	}
	return paid
}

func newExpenseBasis(pb *assumptions.PolicyBasis) expenseBasis {
	return expenseBasis{
		upfrontPctPremium: pb.CommissionUpfront, trailPctPremium: pb.CommissionTrail,
		upfrontPctAV: pb.CommissionUpfrontPctAV, trailPctAV: pb.CommissionTrailPctAV,
		acqPerPolicy: pb.AcqPerPolicy, acqPer1000Face: pb.AcqPer1000Face, acqPctFirstYear: pb.AcqPctFirstYear,
		maintMonthly: pb.ExpensePerPolicyPA / 12, maintPctPremium: pb.ExpensePctPremium, maintPctAV: pb.ExpensePctAV,
		premiumTax: pb.PremiumTax,
	}
}

// expenseBase is what one month's commissions and expenses are charged on,
// for all policies of the model point.
type expenseBase struct {
	policyMonth int     // 0 = the issue month
	newSale     bool    // a new issue or an undated record at duration 0 (PaidMonths 0): its issue month is projected
	policyYear  int     // 1-based
	inForce     float64 // N
	maintained  float64 // N'
	premiums    float64 // P
	// planned is the premiums the payers pay, times N (P ÷ share), and
	// share the share of policies paying (ModelPoint.premiumShare): a
	// commission split at target splits planned ÷ N, each payer's premium.
	planned, share float64
	face           float64 // per policy
	av             float64 // AV
	inflation      float64 // I
	// The month's exits, for commission chargebacks: deaths, and lapses as
	// the header comment lists them; beforePremium of the lapses left
	// before the month's due premium (lapse.on_due_date: before_premium),
	// so paid no commission this month.
	deaths, lapses, beforePremium float64
}

// expenseMonth is one month's commissions and expenses.
type expenseMonth struct {
	maintenance, premium, premiumTax, acquisition float64
	upfront, trail                                float64 // commissions
	// chargeback is the commission charged back; the rates and the base
	// per policy (B) it was charged on.
	chargeback, rateDeath, rateLapse, basePerPolicy float64
	// The exits the chargeback is on: onBase × B(t) + onLast × B(t − 1),
	// the lapses before a due premium (paying no commission this month)
	// in onLast.
	onBase, onLast float64
}

func (x *expenseMonth) expenses() float64 {
	return x.maintenance + x.premium + x.acquisition + x.premiumTax
}
func (x *expenseMonth) commissions() float64 { return x.upfront + x.trail }

// month works out one month's commissions and expenses into x, which it
// overwrites: both by pointer, as this runs every policy-month.
func (b *expenseBasis) month(in *expenseBase, x *expenseMonth) {
	*x = expenseMonth{}
	if in.policyYear != b.year {
		b.rates(in.policyYear)
	}
	c := b.onPremium(in.premiums, in.policyYear, b.commissionRate(in.policyYear))
	if b.target != nil { // split at the target premium in place of the rate
		c.upfront, c.trail = 0, 0
		if in.inForce > 0 {
			onPremium := in.inForce * b.target.commission(in.policyYear, in.planned/in.inForce, in.share)
			if in.policyYear <= 1 {
				c.upfront = onPremium
			} else {
				c.trail = onPremium
			}
		}
	}
	if in.policyYear <= 1 {
		x.upfront = c.upfront + in.av*b.upfrontPctAV/12
	} else { // the trails start at policy year 2: element 0 is year 2
		x.trail = c.trail + in.av*b.trailAV/12
	}
	x.acquisition = c.acquisition
	if in.policyMonth == 0 && in.newSale { // issued in this month, not before the projection start
		x.acquisition += in.inForce * (b.acqPerPolicy*in.inflation + b.acqPer1000Face*in.face/1000)
	}
	x.maintenance = in.maintained*b.maintMonthly*in.inflation + in.av*b.maintPctAV/12
	x.premium, x.premiumTax = c.premium, c.premiumTax
	if cb := b.chargeback; cb != nil {
		paid := x.upfront
		if cb.Base == assumptions.ChargebackAll {
			paid += x.trail
		}
		// The policies that paid the month's commission: those in force but
		// the lapses before the premium, whose base is last month's.
		last := cb.perPolicy
		if payers := in.inForce - in.beforePremium; payers > 0 {
			cb.perPolicy += paid / payers
		}
		x.rateDeath = b.cbDeath
		x.rateLapse = b.cbLapse
		x.basePerPolicy = cb.perPolicy
		x.onBase = in.deaths*x.rateDeath + (in.lapses-in.beforePremium)*x.rateLapse
		x.onLast = in.beforePremium * x.rateLapse
		x.chargeback = x.onBase*cb.perPolicy + x.onLast*last
	}
}

// ExpenseFlows holds the commissions and expenses for each projection month,
// for all policies of the model point.
type ExpenseFlows struct {
	Expenses            []float64 // maintenance + premium + premium tax + acquisition
	MaintenanceExpenses []float64 // per policy and % of AV
	PremiumExpenses     []float64 // maintenance as a share of premium
	PremiumTax          []float64
	AcquisitionExpenses []float64 // at issue and on first-year premiums
	Commissions         []float64 // upfront + trail
	CommissionsUpfront  []float64 // policy year 1
	CommissionsTrail    []float64 // policy years 2+
	// CommissionChargebacks are the commissions charged back on early
	// deaths and lapses, positive (money back to the company); 0 without
	// chargebacks. Commissions stay gross: NetCommissions is the net.
	CommissionChargebacks []float64
	// The rates charged back on a death and on a lapse, and the base
	// commission per policy in force (B) at the end of the month.
	ChargebackRateDeath, ChargebackRateLapse, CommissionBasePerPolicy []float64
	// Chargebacks is set when the policy's basis has a chargebacks block.
	Chargebacks bool
}

// NetCommissions is month t's commissions less the chargebacks (the
// commissions when the flows have no chargeback column, as built in code).
func (f *ExpenseFlows) NetCommissions(t int) float64 {
	if f.CommissionChargebacks == nil {
		return f.Commissions[t]
	}
	return f.Commissions[t] - f.CommissionChargebacks[t]
}

// expenseCols are ExpenseFlows' monthly columns.
var expenseCols = colSet[ExpenseFlows]{
	{"Expenses", func(f *ExpenseFlows) *[]float64 { return &f.Expenses }, nil},
	{"MaintenanceExpenses", func(f *ExpenseFlows) *[]float64 { return &f.MaintenanceExpenses }, nil},
	{"PremiumExpenses", func(f *ExpenseFlows) *[]float64 { return &f.PremiumExpenses }, nil},
	{"PremiumTax", func(f *ExpenseFlows) *[]float64 { return &f.PremiumTax }, nil},
	{"AcquisitionExpenses", func(f *ExpenseFlows) *[]float64 { return &f.AcquisitionExpenses }, nil},
	{"Commissions", func(f *ExpenseFlows) *[]float64 { return &f.Commissions }, nil},
	{"CommissionsUpfront", func(f *ExpenseFlows) *[]float64 { return &f.CommissionsUpfront }, nil},
	{"CommissionsTrail", func(f *ExpenseFlows) *[]float64 { return &f.CommissionsTrail }, nil},
	{"CommissionChargebacks", func(f *ExpenseFlows) *[]float64 { return &f.CommissionChargebacks }, nil},
	{"ChargebackRateDeath", func(f *ExpenseFlows) *[]float64 { return &f.ChargebackRateDeath }, nil},
	{"ChargebackRateLapse", func(f *ExpenseFlows) *[]float64 { return &f.ChargebackRateLapse }, nil},
	{"CommissionBasePerPolicy", func(f *ExpenseFlows) *[]float64 { return &f.CommissionBasePerPolicy }, nil},
}

// set writes month t.
func (f *ExpenseFlows) set(t int, x *expenseMonth) {
	f.Expenses[t] = x.expenses()
	f.MaintenanceExpenses[t] = x.maintenance
	f.PremiumExpenses[t] = x.premium
	f.PremiumTax[t] = x.premiumTax
	f.AcquisitionExpenses[t] = x.acquisition
	f.Commissions[t] = x.commissions()
	f.CommissionsUpfront[t] = x.upfront
	f.CommissionsTrail[t] = x.trail
	f.CommissionChargebacks[t] = x.chargeback
	f.ChargebackRateDeath[t], f.ChargebackRateLapse[t], f.CommissionBasePerPolicy[t] = x.rateDeath, x.rateLapse, x.basePerPolicy
}
