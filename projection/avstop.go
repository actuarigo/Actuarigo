package projection

// The account value month loop's stop (projectAccountValue): once no
// policy is in force, nothing more is paid or charged, whatever the account
// value per policy, so the loop stops and the months left are written as
// none, as in the traditional loop (tradSteps.stopped, endTraditional).

// stopped says the account value loop can stop at the end of month t, with
// months left: exactly no policy in force (lives 0 after a maturity, every
// policy dead at the mortality table's last age, every policy surrendered,
// annuitized or lapsed), and past the month a rolled snapshot asks (rollAt;
// 0 without).
//
// Carved out: a GLWB cell's withdrawing pool that starters still join
// (poolStep.joinsAfter). That pool is projected from no policies, the
// starters joining it month by month (glwbpools.go), so no policies in it
// is not the end of its cover while some are still to join.
//
// A secondary guarantee, a GLWB that has run out of account value, a grace
// period and a guarantee deficit need no carve-out: each holds policies in
// force, so lives are not 0 while any of them pays or charges.
func (st *avSteps) stopped(lives float64, t, n, rollAt int) bool {
	return lives == 0 && t+1 < n && t >= rollAt && !st.pool.joinsAfter(t)
}

// joinsAfter says starters join a withdrawing pool after month t. false
// for the not-withdrawing pool, which they only leave, and without pools.
func (p *poolStep) joinsAfter(t int) bool {
	if p == nil || !p.pool.withdrawing {
		return false
	}
	for _, m := range p.pool.moved[t+1:] {
		if m > 0 {
			return true
		}
	}
	return false
}

// endAccountValue writes months from..n-1 of an account value projection
// that stopped with nothing in force: the policy year and discount factor
// of each month, as the month loop would, and every other column the loop
// writes 0 (the buffer's columns hold the last policy's), the accounts' and
// the feature groups' too; then out's discount factors and whether a
// premium falls due (out's shared and expense columns, the cleared months
// 0, are copied whole after the loop: copyShared). The policy total is added
// up from cleared columns, so it is 0 there already.
func (e *Engine) endAccountValue(cf *AccountValueFlows, out *CashFlows, st *avSteps, mp *ModelPoint, from int, vTau float64) {
	avBaseCols.clearFrom(cf, from) // the float columns (monthlyCols' but the accounts'), with no allocation
	expenseCols.clearFrom(&cf.ExpenseFlows, from)
	st.store.expense.clearFrom(from)
	for i := range avGroupCols {
		if g := &avGroupCols[i]; cf.written&g.group != 0 {
			g.cols.clearFrom(cf, from)
		}
	}
	for k := range cf.Accounts {
		accountCols.clearFrom(&cf.Accounts[k], from)
	}
	if c := st.pwCap; c != nil { // no withdrawal asked once none is in force: the caps' next pass compares like with like
		clear(c.c.asked[from:])
		clear(c.c.debt[from:])
	}
	for t := from; t < e.n; t++ {
		dur := mp.DurationMonths + t
		cf.PolicyYear[t] = dur/12 + 1
		cf.Discount[t] = e.discBOM[t] * vTau
		out.PremiumDue[t] = st.glwb.due(dur, mp.PremiumProjected(dur) || mp.premiumsOnAV() && mp.PremiumDue(dur))
		e.writeDiscounts(out, t)
	}
	for _, xs := range [...][]float64{out.MEFees, out.RiderFees, out.AssetFees, out.LivingBenefitFees, out.ArrearsFees} {
		clear(xs[from:])
	}
}
