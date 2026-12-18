package projection

// Expenses: the company's commissions and expenses, for every product
// (traditional life, payout annuities and account value contracts). They are
// aggregate outgo, paid by the company from its own funds. Charges deducted
// from a policyholder's account value (COI, M&E, rider and policy fees) are
// not expenses; they are in the account value module (accountvalue.go).
//
// The basis gives two lists of items (assumptions/costitems.go), each item
// with a base (what it is charged on), a rate r(y) by policy year (0 outside
// its From to To years) and an inflation index I (1 in the run's month 0,
// then compounded monthly at the item's inflation, on any base;
// Engine.inflationIndex shares one index per rate). Every expense item is
// also multiplied by expenses.scale s (1 when not given; not the premium
// tax, not a commission). The formulas below are the items as they were
// before the EC2a options (s = 1 here); every item, and each item on a base
// or with an option they do not show, is charged as expenseitems.go's
// header gives it, written to its own output column (ExpenseFlows.Items)
// and, outside the formulas here, added to the totals there. For
// month t, in policy year y, with
//
//	P   premiums received in the month, all policies
//	AV  the policies' account value at the start of the month (0 for
//	    traditional life and payout annuities)
//	N   policies in force at the start of the month
//	N'  policies charged per-policy maintenance: N, plus reduced paid-up
//	    policies (traditional life) or certain-only annuitants (SPIA)
//
// and, for each base, R(y) the rates of the items on it in policy year y
// added in list order:
//
//	commissions  y = 1, upfront:  P × R_premium(1) + AV × R_account_value(1) / 12
//	             y ≥ 2, trail:    P × R_premium(y) + AV × R_account_value(y) / 12
//	acquisition                   P × R_premium(1) (y = 1, the acquisition items), and in
//	                              the issue month N × Σ (r × I on per_policy, r × face /
//	                              1,000 on per_1000_face)
//	maintenance                   Σ N' × r(y) / 12 × I (the per_policy items) + AV × R_account_value(y) / 12
//	premium expense               P × R_premium(y) (the maintenance items)
//	premium tax                   P × premium_tax
//
// A rate by policy year starts at its item's From year; the last value
// repeats. Rates on account value are annual and charged monthly, on the
// account value at the start of the month. An acquisition item is charged
// at issue on per_policy and per_1000_face and in policy year 1 on premium:
// policies issued before the projection start have no issue month in the
// projection, so no acquisition expense per policy or per 1,000. Which
// bases a product takes is the feature table's (products.go): a base the
// product has not is a load error, never ignored.
//
// Timing. Every product pays every commission and expense at τ
// (cash_flow_timing), with the rest of the month's flows.
//
// Commissions split at a target premium (TargetCommissions, universal life
// and IUL) replace the commissions on premium: in each policy year, the
// premiums paid per policy up to the annual target premium earn
// R_premium_up_to_target(y), and the rest R_premium_excess_of_target(y), one
// split of each premium read by both. They count
// as upfront in policy year 1 and trail after. For a policy in force at the
// projection start, the premiums already paid in the policy year in progress
// are rebuilt from its schedule (0 for a % of account value premium).
//
// Commission chargebacks (commissions.chargebacks, optional). When a policy
// dies or lapses early, a share of the commission already paid on it comes
// back to the company. With
//
//	B(t)        the base commission paid per policy since issue, to the end
//	            of month t, of the commission items charged back
//	            (commissions.items[].charged_back, blank yes): upfront (their
//	            heaped amounts: policy year 1 unless the item's heaped says
//	            otherwise) or all (upfront and trail), by the chargebacks
//	            block's base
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
// issue (the premium module's) times the commission items' rates on premium,
// or split at the target (commission on account value cannot be rebuilt, the account value history
// not being known, and counts 0 there; nor are rider commissions rebuilt:
// commission_paid may include them). A new issue starts from 0.

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// expenseBasis is one policy's commission and expense assumptions: its
// items, set up once per policy, and the rates of the policy year in
// progress.
type expenseBasis struct {
	exp, comm []assumptions.PolicyCostItem // the policy's items (read only)
	// idx is each item's inflation index by month (start), the expense
	// items' then the commission items'; nil for an item without
	// inflation.
	idx        [][]float64
	acqPremium float64 // the acquisition items on premium: policy year 1
	premiumTax float64
	// scale is expenses.scale (1: none), folded into the expense items'
	// rates.
	scale float64
	// items are the policy's item steps (expenseitems.go): each item's
	// amount by month, its column and, for an item outside the legacy
	// rates (legacyItem), its part of the totals; nil before start (a
	// rider's basis).
	items *itemSteps
	// itemsDo is what month does with the item steps: itemsMonth, run
	// their month (itemSteps.endYear: a step to compute, or one outside
	// the legacy totals); itemsPaid, count the premiums paid to date
	// (itemSteps.paid). One test a month when neither.
	itemsDo uint8
	// premiumExpense, when set, is a rider's own premium expense, in place
	// of the maintenance items on premium (applyRiders).
	premiumExpense *float64
	// target, when set, splits commissions on premium at a target premium in
	// place of the items on premium.
	target *targetSplit
	// chargeback, when set, charges commission back on early exits.
	chargeback *chargebackState
	// The rates of policy year year (rates; 0: not yet built): the items'
	// on premium and on account value, the maintenance items' on premium
	// and on account value, the one maintenance item per policy charged
	// in the year (maintOne, its rate per month maintMonthly; -1 none, -2
	// several), and the chargeback rates.
	year int
	// settled is the last policy year in which an item's rate or state can
	// differ from the year before's (settledYear): from the year after,
	// rates keeps last year's.
	settled                                    int
	commPremium, commAV, maintPremium, maintAV float64
	maintOne                                   int
	maintMonthly, cbDeath, cbLapse             float64
}

// rates sets the rates by policy year for policy year y, starting in the
// run's month t: the legacy items' (legacyItem), each expense rate times
// the scale, and the item steps' (itemSteps.rate, itemSteps.endYear). One
// pass over the items, each item's rate read once; each sum adds its
// items in list order from 0, as legacySumAt and maintPremiumAt do.
func (b *expenseBasis) rates(y, t int) {
	if y == b.year+1 && b.year > 0 && y > b.settled { // no item's rate or state changes from last year's
		b.year = y
		if cb := b.chargeback; cb != nil {
			b.cbDeath, b.cbLapse = cb.Death.At(y), cb.Lapse.At(y)
		}
		return
	}
	b.year = y
	st := b.items
	if st != nil {
		st.startYear()
	}
	var commPremium, commAV, maintPremium, maintAV float64
	b.maintOne = -1
	ne := len(b.exp)
	for i := range ne + len(b.comm) {
		it := b.item(i)
		comm := i >= ne
		r := it.At(y)
		var legacy bool
		if st != nil {
			legacy = !st.steps[i].extra
		} else {
			legacy = legacyItem(it, comm)
		}
		if legacy {
			switch {
			case comm:
				switch it.On {
				case assumptions.OnPremium:
					commPremium += r
					st.count(slotComm, i, r)
				case assumptions.OnAccountValue:
					commAV += r
				}
			case it.Acquisition:
				if it.On == assumptions.OnPremium && y <= 1 {
					st.count(slotAcq, i, it.At(1))
				}
			default:
				switch it.On {
				case assumptions.OnPremium:
					maintPremium += r
					st.count(slotPrem, i, r)
				case assumptions.OnAccountValue:
					maintAV += r
				case assumptions.OnPerPolicy:
					if y < it.From || it.To > 0 && y > it.To {
						break
					}
					if b.maintOne == -1 {
						b.maintOne, b.maintMonthly = i, r/12*b.scale
					} else {
						b.maintOne = -2
					}
				}
			}
		}
		if st != nil {
			st.rate(i, y, t, r)
		}
	}
	b.commPremium, b.commAV = commPremium, commAV
	if b.premiumExpense != nil {
		b.maintPremium = *b.premiumExpense
	} else {
		b.maintPremium = maintPremium * b.scale
	}
	b.maintAV = maintAV * b.scale
	if cb := b.chargeback; cb != nil {
		b.cbDeath, b.cbLapse = cb.Death.At(y), cb.Lapse.At(y)
	}
	if st != nil {
		st.endYear(b, y, t)
		b.itemsDo = 0
		if !st.lvOK || st.nlv > 0 {
			b.itemsDo |= itemsMonth
		}
		if st.ptdOn {
			b.itemsDo |= itemsPaid
		}
	}
}

// The bits of expenseBasis.itemsDo.
const (
	itemsMonth uint8 = 1 << iota
	itemsPaid
)

// maintPremiumAt is the premium expense rate in policy year y: the legacy
// maintenance items' on premium times the scale, or a rider's own.
func (b *expenseBasis) maintPremiumAt(y int) float64 {
	if b.premiumExpense != nil {
		return *b.premiumExpense
	}
	s := 0.0
	for i := range b.exp {
		if it := &b.exp[i]; !it.Acquisition && it.On == assumptions.OnPremium && legacyItem(it, false) {
			s += it.At(y)
		}
	}
	return s * b.scale
}

// maintenance is the month's maintenance expense on the items charged per
// policy: N' × r(y) / 12 × I each.
func (b *expenseBasis) maintenance(in *expenseBase) float64 {
	switch b.maintOne {
	case -1:
		return 0
	case -2:
		s := 0.0
		for i := range b.exp {
			it := &b.exp[i]
			if it.Acquisition || it.On != assumptions.OnPerPolicy {
				continue
			}
			v := in.maintained * (it.At(in.policyYear) / 12 * b.scale)
			if idx := b.idx[i]; idx != nil {
				v *= idx[in.month]
			}
			s += v
		}
		return s
	}
	v := in.maintained * b.maintMonthly
	if idx := b.idx[b.maintOne]; idx != nil {
		v *= idx[in.month]
	}
	return v
}

// atIssue is the acquisition expense per policy in the issue month: r × I
// on each acquisition item per policy, r × face / 1,000 (× I) on each per
// 1,000 of face, times the scale.
func (b *expenseBasis) atIssue(in *expenseBase) float64 {
	s := 0.0
	for i := range b.exp {
		it := &b.exp[i]
		if !it.Acquisition {
			continue
		}
		var v float64
		switch it.On {
		case assumptions.OnPerPolicy:
			v = it.At(1)
		case assumptions.OnPer1000Face:
			v = it.At(1) * in.face / 1000
		default:
			continue
		}
		if idx := b.idx[i]; idx != nil {
			v *= idx[in.month]
		}
		s += v
	}
	return s * b.scale
}

// expenseStore is a worker's buffers for the items' inflation indexes,
// their steps and their columns, reused from policy to policy.
type expenseStore struct {
	idx, bufs [][]float64
	steps     itemSteps
}

// inflate sets each item's inflation index from the engine's
// (Engine.inflationIndex: the line's own, else written into the store's
// buffer for the item): the expense items', then the commission items'.
func (b *expenseBasis) inflate(e *Engine, s *expenseStore) {
	ne := len(b.exp)
	n := ne + len(b.comm)
	if len(s.bufs) < n {
		s.bufs = append(s.bufs, make([][]float64, n-len(s.bufs))...)
	}
	if len(s.idx) < n {
		s.idx = make([][]float64, n)
	}
	b.idx = s.idx[:n]
	for i := range n {
		it := b.item(i)
		b.idx[i] = nil
		if r := it.Inflation; r != 0 {
			b.idx[i] = e.inflationIndex(r, &s.bufs[i])
		}
	}
}

// item is the i-th of the policy's items: the expense items, then the
// commission items.
func (b *expenseBasis) item(i int) *assumptions.PolicyCostItem {
	if i < len(b.exp) {
		return &b.exp[i]
	}
	return &b.comm[i-len(b.exp)]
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
		if b.commOptions() {
			cb.perPolicy = b.commissionPaidBeforeItems(mp, cb.Base)
		} else {
			cb.perPolicy = b.commissionPaidBefore(mp, cb.Base)
		}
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

// commissionRate is the commission rate on premium in policy year y: the
// legacy commission items' on premium (the year's when rates has built
// it).
func (b *expenseBasis) commissionRate(y int) float64 {
	if y == b.year {
		return b.commPremium
	}
	return legacySumAt(b.comm, true, assumptions.OnPremium, y)
}

// premiumCharges are the charges on a premium (onPremium): the commission,
// upfront in policy year 1 and trail after, the premium expense, the
// premium tax and the acquisition expense on a policy year 1 premium.
type premiumCharges struct {
	upfront, trail, premium, premiumTax, acquisition float64
}

// onPremium is the charges on premium p paid in policy year y at
// commission rate comm, with the maintenance items' rate on premium (the
// premium expense), the premium tax and the acquisition items' on premium:
//
//	commission   p × comm (upfront in policy year 1, trail after)
//	premium      p × R_premium(y), the maintenance items
//	premium tax  p × premium_tax
//	acquisition  p × R_premium(1), the acquisition items, in policy year 1
//
// The base premium (month) and rider premiums (applyRiders) both take
// their charges from it.
func (b *expenseBasis) onPremium(p float64, y int, comm float64) premiumCharges {
	prem := b.maintPremium
	if y != b.year {
		prem = b.maintPremiumAt(y)
	}
	return b.charges(p, y, comm, prem)
}

// charges is onPremium given the premium expense rate prem (month: the
// year's, rates has built it); small enough to inline in the month.
func (b *expenseBasis) charges(p float64, y int, comm, prem float64) premiumCharges {
	c := premiumCharges{premium: p * prem, premiumTax: p * b.premiumTax}
	if y <= 1 {
		c.upfront = p * comm
		c.acquisition = p * b.acqPremium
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

// YearAmount is the split's amount on a premium per policy paid at the
// start of a policy year, none of the year's paid before it: premium up
// to the target at UpToTarget, the rest at Excess (commission's split, on
// an annual premium: a reserve's guaranteed fund roll).
func (c TargetCommissions) YearAmount(policyYear int, premium float64) float64 {
	return newTargetSplit(c, (policyYear-1)*12, 0).commission(policyYear, premium, 1)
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
	return s.amount(policyYear, planned, s.take(policyYear, planned), share)
}

// amount is commission's amount given the part of planned up to the
// target, upTo (take's).
func (s *targetSplit) amount(policyYear int, planned, upTo, share float64) float64 {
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

// splitAtTarget splits commissions on premium at c's target premium, at
// the rates of the commission items on premium up to and in excess of the
// target, for a policy at policy month dur at the projection start, with
// paidInYear the premiums per policy paid in the policy year in progress
// before then.
func (b *expenseBasis) splitAtTarget(c TargetCommissions, dur int, paidInYear float64) {
	c.UpToTarget = byPolicyYear(b.comm, assumptions.OnPremiumUpToTarget, legacyCommission)
	c.Excess = byPolicyYear(b.comm, assumptions.OnPremiumExcessOfTarget, legacyCommission)
	b.target = newTargetSplit(c, dur, paidInYear)
}

// byPolicyYear is the rates of the items on base that keep is true of as
// one list by policy year from year 1, the last repeating: one item's own
// list when it is that already (from year 1, for life), else the items'
// rates added by year.
func byPolicyYear(items []assumptions.PolicyCostItem, base assumptions.CostBase, keep func(*assumptions.PolicyCostItem) bool) assumptions.RepeatingVector {
	var one *assumptions.PolicyCostItem
	n, count := 0, 0
	for i := range items {
		it := &items[i]
		if it.On != base || !keep(it) {
			continue
		}
		one, count = it, count+1
		k := it.From
		if it.HasByYear {
			k = it.From - 1 + max(len(it.ByYear), 1)
		}
		if it.To > 0 {
			k = max(k, it.To+1)
		}
		n = max(n, k)
	}
	switch {
	case count == 0:
		return nil
	case count == 1 && one.HasByYear && one.From == 1 && one.To == 0:
		return one.ByYear
	}
	out := make(assumptions.RepeatingVector, n)
	for y := range out {
		out[y] = sumAt(items, base, y+1, keep)
	}
	return out
}

// sumAt is the rates of the items on base that keep is true of in a 1-based
// policy year, added in list order from 0 (assumptions.SumAt, filtered).
func sumAt(items []assumptions.PolicyCostItem, base assumptions.CostBase, policyYear int, keep func(*assumptions.PolicyCostItem) bool) float64 {
	s := 0.0
	for i := range items {
		if it := &items[i]; it.On == base && keep(it) {
			s += it.At(policyYear)
		}
	}
	return s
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

// newExpenseBasis is the policy's commissions and expenses: its items, and
// the legacy acquisition items' rate on premium (policy year 1), times the
// scale.
func newExpenseBasis(pb *assumptions.PolicyBasis) expenseBasis {
	b := expenseBasis{exp: pb.ExpenseItems, comm: pb.CommissionItems, premiumTax: pb.PremiumTax, scale: 1}
	if pb.ExpenseScaled {
		b.scale = pb.ExpenseScale
	}
	for i := range b.exp {
		if it := &b.exp[i]; it.Acquisition && it.On == assumptions.OnPremium && legacyItem(it, false) {
			b.acqPremium += it.At(1)
		}
	}
	b.acqPremium *= b.scale
	b.settled = b.settledYear()
	return b
}

// settledYear is the last policy year in which an item's rate, or what
// rates sets from it, can differ from the year before's: 2 (an
// acquisition item, a commission heaped in year 1, an item charged at
// issue: policy year 1 only), each item's From and To + 1, and the year
// its rates by policy year reach their last (repeating) value.
func (b *expenseBasis) settledYear() int {
	last := 2
	for i := range len(b.exp) + len(b.comm) {
		it := b.item(i)
		last = max(last, it.From)
		if it.To > 0 {
			last = max(last, it.To+1)
		}
		if it.HasByYear {
			last = max(last, it.From+len(it.ByYear)-1)
		}
	}
	return last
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
	month          int     // the run's month: the items' inflation indexes are read at it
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
		b.rates(in.policyYear, in.month)
	}
	// The year's rates (rates); with a target premium, split at it in place
	// of the rate.
	c := b.charges(in.premiums, in.policyYear, b.commPremium, b.maintPremium)
	if b.target != nil {
		c.upfront, c.trail = 0, 0
		if in.inForce > 0 {
			// The split's part up to the target, taken once a month: the
			// item steps read it too (targetSplit.commission).
			planned := in.planned / in.inForce
			upTo := b.target.take(in.policyYear, planned)
			b.items.split(planned, upTo)
			onPremium := in.inForce * b.target.amount(in.policyYear, planned, upTo, in.share)
			if in.policyYear <= 1 {
				c.upfront = onPremium
			} else {
				c.trail = onPremium
			}
		}
	}
	if in.policyYear <= 1 {
		x.upfront = c.upfront + in.av*b.commAV/12
	} else {
		x.trail = c.trail + in.av*b.commAV/12
	}
	x.acquisition = c.acquisition
	if in.policyMonth == 0 && in.newSale { // issued in this month, not before the projection start
		x.acquisition += in.inForce * b.atIssue(in)
	}
	if b.maintOne >= 0 { // one item per policy: in line, as this runs every policy-month
		v := in.maintained * b.maintMonthly
		if idx := b.idx[b.maintOne]; idx != nil {
			v *= idx[in.month]
		}
		x.maintenance = v
	} else {
		x.maintenance = b.maintenance(in)
	}
	x.maintenance += in.av * b.maintAV / 12
	x.premium, x.premiumTax = c.premium, c.premiumTax
	// Each item's amount, its column, and the items outside the legacy
	// rates into the totals (expenseitems.go).
	var cbHeaped, cbRenewal float64
	if b.itemsDo != 0 {
		if b.itemsDo&itemsMonth != 0 {
			cbHeaped, cbRenewal = b.items.month(in, x)
		}
		if b.itemsDo&itemsPaid != 0 {
			b.items.paid(in) // premiums paid to date, for the next month (the chargebacks below do not read them)
		}
	}
	if cb := b.chargeback; cb != nil {
		paid := x.upfront
		if cb.Base == assumptions.ChargebackAll {
			paid += x.trail
		}
		if !b.items.allCharged() { // only the items charged back: their heaped amounts, and with base all their renewal ones
			paid = cbHeaped
			if cb.Base == assumptions.ChargebackAll {
				paid += cbRenewal
			}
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
	// Items are each expense and commission item's amount by month (the
	// expense items', then the commission items'; expenseitems.go), in
	// the totals above; nil for a line with no items.
	Items []CostItemColumn
	// lazy: the item columns may read months from the totals above
	// (CostItemColumn.segs) instead of holding them; set by projectBatch,
	// whose flows only addItems reads (and cloneItems, for a detail).
	lazy bool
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
