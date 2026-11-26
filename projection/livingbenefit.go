package projection

// Living benefits: the hook for a guaranteed lifetime withdrawal benefit
// (GLWB) rider on a deferred annuity. AccountValueBasis.LivingBenefit is nil
// unless the line's basis has a glwb block (GLWB, glwb.go), and nil changes
// nothing.
//
// The account value module (accountvalue.go) calls a LivingBenefit, per
// policy and policy month (0 = the issue month), at four points:
//   - the monthly roll-forward: Observe is told the account value at the
//     start of the month, the premium paid in it and the basis' own partial
//     withdrawal (what the benefit base moves on); then GuaranteedWithdrawal
//     × Utilization is added to the month's partial withdrawal at τ, taken
//     from the accounts like any other withdrawal, and Fee to its fees;
//   - the premium: while the rider is Paying (its lifetime payments to
//     contracts whose account value is exhausted), asked before the month's
//     Observe, no premium is paid (and so no commission or premium expense);
//   - the surrender decrement: the monthly surrender rate is multiplied by
//     LapseFactor of the moneyness (the benefit base ÷ the account value,
//     both at the start of the month, before the month's premium and an
//     anniversary's roll-up or ratchet: StartBase, or BenefitBase asked
//     before Observe; 1 in the issue month, with no account value before
//     its premium; +Inf when the account value is 0 and the base is not,
//     NaN when both are), capped at 1; and while the rider is Paying they
//     neither surrender nor annuitize;
//   - exhaustion: OnExhaustion is called once, in the month the deductions
//     take the account value to 0 (again only if it is rebuilt and runs out
//     again). A rider is an AccountValueGuarantee: in every month the
//     account value is exhausted, the contract stays in force, at a zero
//     account value, when the rider's KeepsInForce says so (or the basis'
//     own Guarantee does); otherwise it lapses with nothing paid. A rider
//     that is also a PartialGuarantee keeps only its KeptShare of them.
//
//   - the month-end: a rider that is a CreditObserver is told the month's
//     credited rate, the interest credited per policy ÷ what the account
//     held at τ before the month's interest (the account value at the start
//     of the month with the premium, less the withdrawals and fees), for a
//     benefit base or income that grows with the interest credited. With
//     no flows in the month, the year's rates compound to the rate credited.
//
// The company's payments once the account value is exhausted, and the
// rider's own results, are the rider's (GLWB.flows, glwb.go), from the
// account value projection.

import "math"

// LivingBenefit is a guaranteed living benefit rider. Amounts are per
// policy.
type LivingBenefit interface {
	// AccountValueGuarantee decides whether the rider keeps the contract in
	// force once its account value is exhausted.
	AccountValueGuarantee
	// Observe is called first each month: the policy's account value at the
	// start of the month, the premium paid in it and the basis' partial
	// withdrawal (before the rider's).
	Observe(policyMonth int, av, premium, withdrawal float64)
	// BenefitBase is the rider's benefit base in a policy month.
	BenefitBase(policyMonth int) float64
	// GuaranteedWithdrawal is the most the rider lets a policy withdraw in
	// the month without reducing the guarantee.
	GuaranteedWithdrawal(policyMonth int) float64
	// Utilization is the share of the guaranteed withdrawal taken, in [0, 1].
	Utilization(policyMonth int) float64
	// Fee is the rider's fee in the month, deducted from the account value
	// with the basis' fees.
	Fee(policyMonth int) float64
	// LapseFactor multiplies the surrender rate, given the moneyness
	// (benefit base ÷ account value; +Inf at a zero account value with a
	// positive base, the deepest in the money; NaN with neither, no base
	// yet): 1 for no dynamic behaviour.
	LapseFactor(policyMonth int, moneyness float64) float64
	// Paying reports whether the rider pays the contracts in force this
	// month itself, their account value exhausted: they then pay no premium
	// and neither surrender nor annuitize. It is known before the month's
	// Observe.
	Paying(policyMonth int) bool
	// OnExhaustion is called once, in the month the account value runs out:
	// where the rider's payments after exhaustion are to start.
	OnExhaustion(policyMonth int)
}

// CreditObserver is a living benefit told each month's credited rate.
type CreditObserver interface {
	// Credited is called at the end of each policy month with the rate
	// credited in it: the interest per policy (every account's interest
	// from the start of the month and from τ, and any term credit) ÷ what
	// the accounts held at τ before the month's interest; 0 when that is 0.
	Credited(policyMonth int, rate float64)
}

// StartBaser is a living benefit that gives its benefit base at the start
// of the month, before the month's Observe, when BenefitBase asked then
// would not (the GLWB resets in its first month and its pools take
// starters).
type StartBaser interface {
	StartBase(policyMonth int) float64
}

// PartialGuarantee is a guarantee that keeps only a share of the contracts
// whose account value is exhausted in force; the rest lapse as they would
// without it.
type PartialGuarantee interface {
	KeptShare(s GuaranteeState) float64
}

// livingWithdrawal tells the rider the month's account value, premium and
// basis withdrawal, and returns its withdrawal.
func livingWithdrawal(lb LivingBenefit, policyMonth int, av, premium, withdrawal float64) float64 {
	lb.Observe(policyMonth, av, premium, withdrawal)
	return lb.GuaranteedWithdrawal(policyMonth) * lb.Utilization(policyMonth)
}

// livingLapse is the monthly surrender rate with the rider's dynamic
// behaviour at the moneyness given: wm as is without a rider.
func livingLapse(lb LivingBenefit, policyMonth int, wm, money float64) float64 {
	if lb == nil {
		return wm
	}
	if lb.Paying(policyMonth) {
		return 0
	}
	return min(1, wm*lb.LapseFactor(policyMonth, money))
}

// moneyness is the benefit base ÷ the account value: +Inf when the account
// value is 0 and the base is not (the deepest in the money), NaN when both
// are 0 (no benefit base yet).
func moneyness(base, av float64) float64 {
	switch {
	case av > 0:
		return base / av
	case base > 0:
		return math.Inf(1)
	}
	return math.NaN()
}

// livingAnnuitization is the monthly annuitization rate with the rider: 0
// while it pays the contracts itself.
func livingAnnuitization(lb LivingBenefit, policyMonth int, am float64) float64 {
	if lb.Paying(policyMonth) {
		return 0
	}
	return am
}

// keptShare is the share of the contracts whose account value is exhausted
// that stay in force: all of them when the basis' guarantee keeps them, else
// the living benefit rider's share (all or none for a rider that is not a
// PartialGuarantee), else none. In the month loop it is read through
// guaranteeStep (ulsg.go), the step of every guarantee at a zero account
// value, a living benefit rider's included.
func keptShare(b *AccountValueBasis, st GuaranteeState) float64 {
	if b.Guarantee != nil && b.Guarantee.KeepsInForce(st) {
		return 1
	}
	if lb := b.LivingBenefit; lb != nil {
		if p, ok := lb.(PartialGuarantee); ok {
			return p.KeptShare(st)
		}
		if lb.KeepsInForce(st) {
			return 1
		}
	}
	return 0
}

// glwbStep is a living benefit rider (a GLWB) in the account value month
// loop (accountvalue.go), at its points in the month, in their order:
// premium (none while the rider pays), observe (Observe, the rider's
// withdrawal, its lapse and annuitization rates), fee, the exhaustion, then
// credited at the month-end, before any rebalancing. Its KeptShare is read
// with the guarantee's (keptShare). Nil without a rider: every method then
// does nothing or returns its input.
type glwbStep struct {
	lb       LivingBenefit
	observer CreditObserver // the rider, when it is told the credited rate; nil otherwise
	starter  StartBaser     // the rider, when it gives its base at the start of the month; nil otherwise
	// exhausted is whether the account value was exhausted last month.
	exhausted bool
}

// start readies the step for a policy.
func (g *glwbStep) start(lb LivingBenefit) {
	*g = glwbStep{lb: lb}
	g.observer, _ = lb.(CreditObserver)
	g.starter, _ = lb.(StartBaser)
}

// premium is the month's premium: due, as given, or 0 while the rider pays
// the contracts itself (their account value exhausted).
func (g *glwbStep) premium(dur int, due float64) float64 {
	if g != nil && g.lb.Paying(dur) {
		return 0
	}
	return due
}

// due is whether a premium falls due in the month: as given, but never
// while the rider pays.
func (g *glwbStep) due(dur int, due bool) bool {
	return due && !(g != nil && g.lb.Paying(dur))
}

// observe tells the rider the month's account value, premium and basis
// withdrawal, and returns the withdrawal with the rider's added, and the
// surrender and annuitization rates with its behaviour. The moneyness is the
// benefit base ÷ the account value, both at the start of the month (the base
// read before Observe adds the premium and applies an anniversary's roll-up
// or ratchet); 1 in the issue month, which has no account value before its
// premium. The fourth argument, the premium into the accounts, is not used.
func (g *glwbStep) observe(dur int, avStart, premium, _, withdrawal, wm, am float64) (float64, float64, float64) {
	if g == nil {
		return withdrawal, wm, am
	}
	money := 1.0 // the issue month
	if dur > 0 {
		base := 0.0
		if g.starter != nil {
			base = g.starter.StartBase(dur)
		} else {
			base = g.lb.BenefitBase(dur)
		}
		money = moneyness(base, avStart)
	}
	withdrawal += livingWithdrawal(g.lb, dur, avStart, premium, withdrawal)
	return withdrawal, livingLapse(g.lb, dur, wm, money), livingAnnuitization(g.lb, dur, am)
}

// fee is the rider's fee in the month (0 without one).
func (g *glwbStep) fee(dur int) float64 {
	if g == nil {
		return 0
	}
	return g.lb.Fee(dur)
}

// exhaust tells the rider, once, the month the account value runs out (not
// while it already pays: a record exhausted at the valuation date).
func (g *glwbStep) exhaust(dur int, exhausted bool) {
	if g == nil {
		return
	}
	if exhausted && !g.exhausted && !g.lb.Paying(dur) {
		g.lb.OnExhaustion(dur)
	}
	g.exhausted = exhausted
}

// credited tells a CreditObserver rider the month's credited rate on the
// real accounts: their interest per policy (to τ on the opening value,
// from τ, and any term credit) on what they held at τ before it.
func (g *glwbStep) credited(dur int, accts []accountState, realIdx []int) {
	if g == nil || g.observer == nil {
		return
	}
	interest, base := 0.0, 0.0
	for _, k := range realIdx {
		s := &accts[k]
		before := s.av * (s.growTo - 1) // the interest to τ
		interest += before + s.avTau*(s.growAfter-1) + s.credit
		base += s.avTau - before
	}
	rate := 0.0
	if base > 0 {
		rate = interest / base
	}
	g.observer.Credited(dur, rate)
}
