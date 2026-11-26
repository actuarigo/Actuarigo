package projection

// Partial withdrawals capped at the cash value (SPEC_41, UL E8). A basis
// partial withdrawal (AccountValueBasis.PartialWithdrawal: the share of
// the account value withdrawn by policy year) takes at most the net cash
// value at the start of the month, per policy: the Paid cash value at the
// end of the month before (CashValueResult.PaidEnd), or at the valuation
// date in projection month 1 (CashValueResult.Opening), as the cash value
// module values it (net of a guarantee deficit, with any MVA), less the
// policy loan balance at the start of the month, never below 0 (the
// decided 2026-10-25). So a withdrawal never takes account value a
// surrender would forfeit or the loan holds. The cap is on the basis' withdrawal alone, before a living
// benefit rider adds its own (glwbStep.observe): a GLWB's withdrawals, the
// guaranteed amount and its payments after exhaustion, are not capped.
// Free withdrawal amounts, surrender charges and MVAs on partial
// withdrawals, and withdrawal fees and minimums are not modelled, as
// before.
//
// The cash values are valued on the account value projection, after it
// (cashvalue.go), and a cash value at a month-end depends on the
// withdrawals before it, so the cap is found by projecting again:
// projectCashValue projects once uncapped; when no month's withdrawal is
// above its cap that projection stands (unchanged). Otherwise it projects
// again with each month capped at the cash value the last projection gave,
// until the caps reproduce. Each projection is exact for one month more
// than the last at least (the opening value does not depend on the caps),
// so it ends within the projection's months plus one; a cash value of 0,
// the usual binding case, settles in two or three. In a partially utilised
// GLWB cell (glwbpools.go) the withdrawing pool's cash value at the start
// of a month is its own with the starters' joining it, at their share of
// its policies, as its account values are.

import "math"

// withdrawalCap is a contract's caps on its basis partial withdrawals, by
// projection month, per policy, and the withdrawals the basis asked for in
// the last projection (withdrawalCapStep writes them).
type withdrawalCap struct {
	// bound is the cash value at the start of each month, from the last
	// projection; debt the loan balance per policy then, this projection's.
	bound, asked, debt []float64
}

// withdrawalCapStep is the cap in the account value month loop
// (accountvalue.go). Nil without a basis partial withdrawal, or outside a
// cash value projection: cap then returns the withdrawal.
type withdrawalCapStep struct{ c *withdrawalCap }

// cap is the basis withdrawal per policy in projection month t, at most
// the month's cash value less debt, the loan balance per policy at the
// start of the month (0 without loans); it records both.
func (s *withdrawalCapStep) cap(t int, withdrawal, debt float64) float64 {
	if s == nil {
		return withdrawal
	}
	s.c.asked[t], s.c.debt[t] = withdrawal, debt
	return s.c.capped(t, s.c.bound[t])
}

// capped is month t's withdrawal asked under a cap at the cash value cv
// less the loan balance then, never below 0.
func (c *withdrawalCap) capped(t int, cv float64) float64 {
	return math.Min(c.asked[t], math.Max(cv-c.debt[t], 0))
}

// withdraws reports whether a basis takes partial withdrawals in any
// policy year.
func withdraws(b *AccountValueBasis) bool {
	for _, r := range b.PartialWithdrawal {
		if r > 0 {
			return true
		}
	}
	return false
}

// newWithdrawalCap is the caps for a projection of n months, none binding
// (+Inf), in buf's arrays when they are n long.
func newWithdrawalCap(buf *withdrawalCap, n int) *withdrawalCap {
	buf.bound, buf.asked, buf.debt = sized(buf.bound, n), sized(buf.asked, n), sized(buf.debt, n)
	for t := range buf.bound {
		buf.bound[t], buf.asked[t], buf.debt[t] = math.Inf(1), 0, 0
	}
	return buf
}

// next sets the caps from a projection's cash values (res: the cash value
// at the start of each month; in a GLWB cell's withdrawing pool with the
// month's starters', pool) and reports whether they reproduce: every
// month's capped withdrawal is the same under the new cap as under the one
// the projection used.
func (c *withdrawalCap) next(res *CashValueResult, pool *glwbPool) (same bool) {
	same = true
	for t := range c.bound {
		cv := pool.startCash(t, cashValueBOM(res, t))
		if c.capped(t, cv) != c.capped(t, c.bound[t]) {
			same = false
		}
		c.bound[t] = cv
	}
	return same
}
