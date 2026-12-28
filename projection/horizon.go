package projection

// The horizon: what is still in force at the end of the projection, and
// the lapse at the horizon (the liability basis' lapse_at_horizon).
//
// Every policy's state at the end of its last projection month, before any
// terminal lapse, is kept in Summary.Horizon whatever the switch: the
// policies in force on every status (original, reduced paid-up, extended
// term, an accelerated CI residual group, a payout annuity's survivor,
// certain and refund cohorts) and their value, the account value at the
// month-end on an account value product (an ISWL's with its increased sum
// assured's cash value) and the cash value in force on any other (0 on a
// payout annuity). The run warns when it is material (internal/runner).
//
// With lapse_at_horizon: true, after the last month's decrements,
// benefits, maturities, expiries, charges and crediting, every policy still
// in force lapses at the end of that month (a policy maturing or expiring
// in it has done so first):
//   - Count: the policies in force (Horizon.InForce), added to Lapses; none
//     is in force at the end.
//   - Paid, in Surrenders (and Horizon.Paid): the account value at the
//     month-end on an account value product, gross of surrender charges,
//     an MVA, a low cash value factor and any guarantee deficit, not floored
//     at a minimum cash value, with an ISWL's increased sum assured's cash
//     value; on any other product what a cash surrender pays at the
//     month-end with no nonforfeiture election: the cash value in force
//     (base, paid-up additions or attached bonuses, accumulations, the ETI
//     policies' own) and the terminal dividend or bonus the basis
//     pays on surrender. Nothing where there is no cash value (term without
//     one, a payout annuity, a contract at a zero account value).
//   - A participating policy's dividend declared in the month (the
//     additions or accumulations it went into, out of the value paid) and
//     every premium credit are paid in cash, in DividendsCash at the
//     month-end (parPolicy.exitSettle).
//   - Policy loans: the balance at the month-end is netted against what the
//     policies holding it are paid, at most that (the netting floor); the
//     rest is written off. The balance is then 0.
//   - Nothing else: no expenses, commissions, chargebacks, premium tax,
//     surrender charges or dividends beyond those in the amount paid (the
//     month's expenses are already set when it runs).
//   - It is paid at the end of the month (τ = 1): discounted a full month,
//     whatever the run's cash_flow_timing (every PV, PVNet, ValueNetOutgo
//     and the ceded PVs move it from the surrender timing to the
//     month-end).
//   - The account value and cash value in force at the month-end, the
//     dividend accumulations and the loan balance are then 0, so every
//     reserve for the line is 0 at the horizon (the pv_cash_flows reserve
//     before it values the payment), and the balance sheet holds no policy
//     liability.
//   - Coinsurance and modco cede their share of the payment as they cede
//     any surrender (CededFlows.Surrenders); YRT cedes nothing. The horizon
//     is no recapture: no recapture payment is made at it.
// A line with no policy in force at the horizon is unchanged by it.

import "math"

// HorizonTotals are a policy's (or a group's) state at the end of the
// projection: in force and value before any terminal lapse, and what the
// lapse at the horizon did (0 without it).
type HorizonTotals struct {
	// InForce is the policies in force at the end of the last month, on
	// every status, before any lapse at the horizon; Value their account
	// value (account value products) or cash value in force (others).
	InForce, Value float64
	// Lapsed is the policies lapsed at the horizon, Paid what they were
	// paid (gross of loans, in Surrenders), and LoanNetting and
	// LoanWriteOff the loan balance netted from it and written off.
	Lapsed, Paid, LoanNetting, LoanWriteOff float64
	// CededPaid is the coinsurance and modco treaties' share of Paid (in
	// their ceded surrenders), recovered at the month-end with it.
	CededPaid float64
	// Cash is a participating policy's dividend and premium credits paid
	// in cash at the lapse (in DividendsCash, at the month-end with Paid).
	Cash float64
	// ContingentDividend is the part of Paid payable on surrender but not at maturity.
	ContingentDividend float64
}

func (h *HorizonTotals) add(o HorizonTotals) {
	h.InForce += o.InForce
	h.Value += o.Value
	h.Lapsed += o.Lapsed
	h.Paid += o.Paid
	h.LoanNetting += o.LoanNetting
	h.LoanWriteOff += o.LoanWriteOff
	h.CededPaid += o.CededPaid
	h.Cash += o.Cash
	h.ContingentDividend += o.ContingentDividend
}

// horizonPayment is a policy's lapse at the horizon on its cash flows:
// what the product sets beside the columns (terminal, puaCV, cover) and
// what the lapse paid and netted, at the end of the last month, with the
// discount factor there (v^(n/12), to the projection start). Zero without
// a lapse at the horizon.
type horizonPayment struct {
	// terminal is paid on top of the value in force (a participating
	// policy's terminal dividend on surrender); puaCV the paid-up
	// additions' (an ISWL's increased sum assured's) cash value inside the
	// value paid, a memo; cover, when covered, the value the policies
	// holding the loan balance are paid (all of it otherwise).
	terminal, puaCV, cover float64
	covered                bool
	paid, netting, acc, v  float64
	// cash is a participating policy's dividend and premium credits paid
	// in cash at the lapse (parPolicy.horizon), in DividendsCash at the
	// month-end; held the part of the value in force that dividend was,
	// not paid again in the surrender.
	cash, held float64
}

// lapsesAtHorizon reports whether the line lapses its policies at the
// horizon.
func (e *Engine) lapsesAtHorizon() bool { return e.basis.LapseAtHorizon && e.n > 0 }

// atHorizon keeps the policy's state at the horizon in sum.Horizon and,
// with lapse_at_horizon, lapses every policy still in force then. After
// the product's projection and riders; before the PVs, reserves and
// treaties.
func (e *Engine) atHorizon(cf *CashFlows, sum *Summary) {
	if e.n == 0 {
		return
	}
	last := e.n - 1
	h := &sum.Horizon
	h.InForce = sum.EndInForce + sum.EndETIInForce
	h.Value = cf.CashValueInForce[last]
	if cf.AccountValueContract() {
		h.Value = cf.AccountValue[last]
	}
	if !e.lapsesAtHorizon() || !(h.InForce > 0) {
		cf.horizon.cash = 0 // nothing lapses: the cash is not paid
		return
	}
	hp := &cf.horizon
	paid := h.Value - hp.held + hp.terminal
	h.Lapsed, h.Paid, h.Cash = h.InForce, paid, hp.cash
	hp.paid, hp.v = paid, e.discEnd
	cf.mark(grpDecrements)
	cf.Lapses[last] += h.InForce
	if paid != 0 {
		cf.mark(grpCashValues)
		cf.Surrenders[last] += paid
		cf.fullSurrenders[last] += paid
	}
	cf.CashValueInForce[last] = 0
	if cf.AccountValueContract() { // the account value is released on the surrender, paid in full
		cf.SurrenderAV[last] += cf.AccountValue[last]
		cf.AccountValue[last] = 0
	}
	if p := cf.Par; p != nil { // the accumulations paid out, the additions' cash value and the terminal dividends
		hp.acc = p.Accumulations[last]
		p.AccumulationPayouts[last] += hp.acc
		p.Accumulations[last] = 0
		p.PUASurrenders[last] += hp.puaCV
		p.TerminalDividends[last] += hp.terminal
		p.DividendsCash[last] += hp.cash
	}
	if l := cf.Loans; l != nil && l.BalanceEOM[last] > 0 {
		cover := paid
		if hp.covered {
			cover = hp.cover
		}
		b := l.BalanceEOM[last]
		netting := math.Min(b, math.Max(cover, 0))
		hp.netting = netting
		h.LoanNetting, h.LoanWriteOff = netting, b-netting
		l.Netting[last] += netting
		l.WriteOff[last] += b - netting
		l.BalanceEOM[last], l.CollateralValue[last] = 0, 0
		l.PVNetting += netting * hp.v
		l.PVWriteOff += (b - netting) * hp.v
	}
	sum.EndInForce, sum.EndETIInForce = 0, 0
}

// atHorizonEnd moves the part of x paid at the horizon from the timing of
// d (its discount factors) to the end of the last month: the correction to
// a PV that discounted it at d.
func (c *CashFlows) atHorizonEnd(x float64, d []float64) float64 {
	if x == 0 {
		return 0
	}
	return x * (c.horizon.v - d[len(d)-1])
}
