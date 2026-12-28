package projection

// GLWB pools: a GLWB cell (glwb.go) whose utilization is partial, some of
// its contracts withdrawing and some not, is projected as two account value
// pools, so that the withdrawers' withdrawals and fee come out of their own
// account value only:
//
//   - not withdrawing: every contract at the projection start (a record
//     whose withdrawals had started is all withdrawing, and a cell whose
//     utilization is only ever 0 or 1 is one pool at a time: both are
//     projected as one, as before);
//   - withdrawing: the contracts that have started.
//
// Each month the new starters, the utilization increase, leave the
// not-withdrawing pool at the start of the month, a share Δu ÷ (1 − u) of
// its policies (u the utilization they have reached), and join the
// withdrawing pool with their account value (each account's), their
// benefit base and roll-up base after the month's anniversary and premium,
// their guaranteed amount (the withdrawal percentage at their attained age
// on that base) and their guaranteed minimum cash value. The withdrawing
// pool is one pool across start ages: its values per policy are the
// lives-weighted average of its members' and the joiners', and its
// guaranteed amount the sum of each start's (accepted 2026-10-22).
//
// Each pool is then projected as a contract of its own, with the line's
// assumptions: the not-withdrawing pool as a contract nobody in which
// withdraws (utilization 0: the fee on its own base, its moneyness its base
// over its own value, its ratchet on its own value), the withdrawing pool
// as one in which every contract withdraws (utilization 1). Crediting, the
// basis' charges and partial withdrawals and the index strategies apply to
// each pool's own accounts. Deaths and surrenders in each pool are paid that
// pool's value. Exhaustion is tested on the withdrawing pool alone: when it
// runs out, its contracts stay in force at a zero account value and the
// company pays their guaranteed amount for life; the not-withdrawing pool is
// unaffected. Starters after that join a new withdrawing pool (one more
// projection), so that no starter's value is lost in an exhausted pool.
//
// The not-withdrawing pool is projected first: its starters each month,
// with their values (poolTransfer), are what the withdrawing pools receive.
// The cell's results are the pools' summed (mergePool): amounts and counts
// added; values per policy weighted by the policies they are per (poolMerges).
// The detail file's glwb_av_not_withdrawing and glwb_av_withdrawing are each
// pool's account value at the month-end.
//
// The surrender rate is the basis' in both pools, times each pool's own
// lapse factor at its moneyness; there is no separate surrender scalar for
// contracts withdrawing (a limitation).

import (
	"fmt"
	"slices"

	"github.com/actuarigo/actuarigo/assumptions"
)

// glwbPool is one pool of a partially utilized GLWB cell: which, and the
// transfer between them.
type glwbPool struct {
	withdrawing bool
	// from is the first projection month a withdrawing pool takes starters
	// (the month after the pool before it was exhausted).
	from int
	// A withdrawing pool's policies and each real account's value per
	// policy at the start of a rolled snapshot's month (GLWB.rollAt),
	// before the month's starters join it (preSet once written, only when
	// some join then): the rolled split's state (projectGLWBCell).
	preSet   bool
	preLives float64
	preAV    []float64
	*poolTransfer
}

// poolTransfer is what moves between a cell's pools, by projection month.
type poolTransfer struct {
	// Written by the not-withdrawing pool's projection: the policies that
	// leave it at the start of each month; each real account's value per
	// policy then (in every month, starters or not); its benefit base and
	// roll-up base where the starters lock their withdrawal percentage
	// (GLWB.Observe); and each guaranteed minimum cash value per policy at
	// the start of the month, by name.
	moved        []float64
	av           [][]float64
	base, rollUp []float64
	// baseAtStart is the not-withdrawing pool's benefit base per policy at the
	// start of each month, before its premium and anniversary: the
	// starters' side of the withdrawing pool's moneyness.
	baseAtStart []float64
	minimum     map[string][]float64
	// cash is the not-withdrawing pool's cash value per policy at the
	// start of each month, what the starters bring to the withdrawing
	// pool's cap on partial withdrawals (startCash); written once its
	// projection is done, with partial withdrawals only.
	cash []float64
	// Written by the withdrawing pool's: the starters' share of its policies
	// once they have joined (0: none join; 1: the pool held none), and its
	// account value per policy before they join.
	weight, before []float64
}

func newPoolTransfer(n, accounts int) *poolTransfer {
	p := &poolTransfer{moved: make([]float64, n), av: make([][]float64, accounts), base: make([]float64, n), rollUp: make([]float64, n), baseAtStart: make([]float64, n),
		minimum: map[string][]float64{}, weight: make([]float64, n), before: make([]float64, n), cash: make([]float64, n)}
	for i := range p.av {
		p.av[i] = make([]float64, n)
	}
	return p
}

// poolStep is a GLWB cell's pool in the account value month loop
// (accountvalue.go): at the start of each month the starters leave the
// not-withdrawing pool or join the withdrawing one. Nil for a contract
// projected as one: start then returns the policies unchanged.
type poolStep struct {
	pool  *glwbPool
	rider *GLWB
}

// start moves the month's starters, at the start of projection month t
// (policy month dur), and returns the pool's policies in force then. The
// accounts' values are per policy, at the start of the month.
func (p *poolStep) start(t, dur int, lives float64, accts []accountState, realIdx []int) float64 {
	if p == nil {
		return lives
	}
	x := p.pool
	if !x.withdrawing {
		moved := lives
		if f := p.rider.starting(dur); f < 1 {
			moved = lives * f
		}
		x.moved[t] = moved
		x.baseAtStart[t] = p.rider.StartBase(dur)
		for i, k := range realIdx {
			x.av[i][t] = accts[k].av
		}
		return lives - moved
	}
	in := 0.0
	if t >= x.from && !p.rider.Paying(dur) { // an exhausted pool takes no one: a later pool does
		in = x.moved[t]
	}
	if t == p.rider.rollAt && t > 0 && in > 0 { // a rolled snapshot's: the pool before the month's starters join it
		x.preSet, x.preLives, x.preAV = true, max(lives, 0), make([]float64, len(realIdx))
		for i, k := range realIdx {
			x.preAV[i] = accts[k].av
		}
	}
	if lives <= 0 { // empty: its contracts are the not-withdrawing pool's until starters join
		for i, k := range realIdx {
			accts[k].av = x.av[i][t]
		}
	}
	before := 0.0
	for _, k := range realIdx {
		before += accts[k].av
	}
	x.before[t], x.weight[t] = before, 0
	switch {
	case in <= 0:
	case lives <= 0:
		x.weight[t] = 1
	default:
		w := in / (lives + in)
		x.weight[t] = w
		for i, k := range realIdx {
			s := &accts[k]
			s.av = (1-w)*s.av + w*x.av[i][t]
		}
	}
	return lives + in
}

// anniversaryAV is the account value per policy an anniversary's ratchet
// compares with the bases: av, but in a withdrawing pool its own before the
// month's starters join it (they bring their bases with them).
func (x *glwbPool) anniversaryAV(t int, av float64) float64 {
	if x == nil || !x.withdrawing {
		return av
	}
	return x.before[t]
}

// startBase is a pool's benefit base per policy at the start of projection
// month t, own its own: in a withdrawing pool, with the month's starters'
// (the not-withdrawing pool's at the start of the month) at their share of
// its policies, as the pool's account values are; own unchanged otherwise.
func (x *glwbPool) startBase(t int, own float64) float64 {
	if x == nil || !x.withdrawing {
		return own
	}
	switch w := x.weight[t]; {
	case w <= 0:
		return own
	case w == 1:
		return x.baseAtStart[t]
	default:
		return (1-w)*own + w*x.baseAtStart[t]
	}
}

// starters is the month's starters in the rider of a pool, after the
// anniversary and the premium: the not-withdrawing pool records its bases
// for them, and nobody in it starts; the withdrawing pool takes theirs, at
// their share of its policies (poolStep.start), with the guaranteed amount
// at their attained age.
func (x *glwbPool) starters(r *GLWB, t, dur int) {
	if !x.withdrawing {
		x.base[t], x.rollUp[t] = r.b, r.r
		return
	}
	w := x.weight[t]
	if w <= 0 {
		return
	}
	b, sr := x.base[t], x.rollUp[t]
	a := r.g.Withdrawal(r.issueAge+dur/12, dur/12) * b
	if w == 1 {
		r.s, r.sr, r.a = b, sr, a
	} else {
		r.s, r.sr, r.a = (1-w)*r.s+w*b, (1-w)*r.sr+w*sr, (1-w)*r.a+w*a
	}
	r.u = 1
}

// minimum is a guaranteed minimum cash value per policy at the start of
// projection month t, v as projected: the not-withdrawing pool records it;
// the withdrawing pool takes the starters' as they join (poolStep.start). v
// unchanged for a contract projected as one.
func (x *glwbPool) minimum(name string, t int, v float64) float64 {
	if x == nil {
		return v
	}
	m := x.poolTransfer.minimum[name]
	if !x.withdrawing {
		if m == nil {
			m = make([]float64, len(x.moved))
			x.poolTransfer.minimum[name] = m
		}
		m[t] = v
		return v
	}
	switch w := x.weight[t]; {
	case m == nil || w <= 0:
		return v
	case w == 1:
		return m[t]
	default:
		return (1-w)*v + w*m[t]
	}
}

// startCash is the cash value per policy at the start of projection month
// t that caps the month's partial withdrawals (withdrawalcap.go), own the
// pool's own: in a withdrawing pool, with the month's starters' (the
// not-withdrawing pool's) at their share of its policies, as the pool's
// account values are; own unchanged otherwise.
func (x *glwbPool) startCash(t int, own float64) float64 {
	if x == nil || !x.withdrawing {
		return own
	}
	switch w := x.weight[t]; {
	case w <= 0:
		return own
	case w == 1:
		return x.cash[t]
	default:
		return (1-w)*own + w*x.cash[t]
	}
}

// recordCash records the not-withdrawing pool's cash value at the start of
// each month from its cash value projection, for the withdrawing pools.
func (x *glwbPool) recordCash(res *CashValueResult) {
	if x == nil || x.withdrawing {
		return
	}
	for t := range x.cash {
		x.cash[t] = cashValueBOM(res, t)
	}
}

// starting is the share of the not-withdrawing pool's policies that start
// their withdrawals in policy month dur: the utilization's increase over
// what has started, of those not started.
func (r *GLWB) starting(dur int) float64 {
	if dur == r.start {
		r.uMoved = r.utilized0 // the share started before the projection start (glwb_utilization_reached)
	}
	r.uBefore = r.uMoved // before the month's starters: a rolled snapshot's (GLWB.snapshot)
	u := r.utilization(dur)
	if u <= r.uMoved {
		return 0
	}
	f := 1.0
	if u < 1 {
		f = (u - r.uMoved) / (1 - r.uMoved)
	}
	r.uMoved = u
	return f
}

// partial reports whether the cell is projected as two pools: its
// withdrawals have not started and its utilization is strictly between 0
// and 1 in some month of the projection.
func (r *GLWB) partial() bool {
	if r.started {
		return false
	}
	for t := range r.n {
		if u := r.utilization(r.start + t); u > 0 && u < 1 {
			return true
		}
	}
	return false
}

// forPool is the rider for one pool of the cell, with its own working
// arrays.
func (r *GLWB) forPool(p *glwbPool) *GLWB {
	c := *r
	n := r.n
	c.pool, c.flows = p, nil
	c.riderW, c.basisW, c.fees, c.otherFees, c.pay = make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	c.runsOut = make([]bool, n)
	return &c
}

// projectGLWBCell projects a deferred annuity (FDA or FIA) into cf, and its
// summary into sum: as one contract (projectDeferred), or, for a partially
// utilized GLWB cell, as its pools (see the top of this file), merged into
// cf. set, for an FIA, writes its strategies' results (writeStrategies) for
// each pool; nil for an FDA.
func (e *Engine) projectGLWBCell(mp *ModelPoint, pb *assumptions.PolicyBasis, d deferredTerms, avb *AccountValueBasis, cvb CashValueBasis,
	values map[string]float64, cf *CashFlows, set *strategySet, sum *Summary) error {
	reader, _ := e.reserves.(interface{ WantsGLWBValuation() bool })
	wantValuation := reader != nil && reader.WantsGLWBValuation()

	project := func(mp ModelPoint, avb AccountValueBasis, values map[string]float64, set *strategySet, cf *CashFlows) (Summary, error) {
		rider, _ := avb.LivingBenefit.(*GLWB)
		if wantValuation && rider != nil {
			rider.valuation = make([]GLWBValuationPoint, e.n)
		}
		sum, res, err := e.projectDeferred(mp, pb, d, avb, cvb, values, cf)
		if err != nil {
			return Summary{}, err
		}
		if set != nil {
			if err := e.writeStrategies(cf, &sum, &mp, &res, &avb, set); err != nil {
				return Summary{}, err
			}
		}
		if wantValuation && rider != nil {
			sum.Deferred.GLWB = []GLWBValuationPool{rider.valuationPool(&mp, &sum, cf)}
		}
		return sum, nil
	}
	g, ok := avb.LivingBenefit.(*GLWB)
	if !ok || !g.partial() {
		if mp.AccountValue.GLWB.Withdrawing != nil {
			return fmt.Errorf("%s: glwb_withdrawing_* carries a withdrawing pool, and the cell has no policies left to start: give the pool as a record of its own", mp.ID)
		}
		s, err := project(*mp, *avb, values, set, cf)
		*sum = s
		return err
	}
	if cf.Riders != nil || cf.Par != nil || cf.Loans != nil || cf.Endowment != nil || cf.ISWL != nil || avb.Loans != nil {
		return fmt.Errorf("%s: a GLWB cell's pools take no riders, dividends, loans, endowment or ISWL columns", mp.ID)
	}
	accounts := 0
	for _, a := range avb.Accounts {
		if a.Kind != ShadowAccount && a.Kind != CollateralAccount {
			accounts++
		}
	}
	rec := newPoolTransfer(e.n, accounts)
	notW := &glwbPool{poolTransfer: rec}
	avbN := *avb
	avbN.LivingBenefit, avbN.glwbPool = g.forPool(notW), notW
	s, err := project(*mp, avbN, values, set, cf)
	if err != nil {
		return err
	}
	*sum = s
	split := rolledSplitOf(cf, rec, e.rollAt) // a rolled snapshot's pools at the start of month rollAt (rolled_av.go)
	if cf.pools == nil {
		cf.pools = &CashFlows{}
	}
	wcf := cf.pools
	wcf.mayStop = cf.mayStop
	mpW := *mp
	mpW.PolicyCount = 0 // its policies are the starters
	// A withdrawing pool carried on the record (glwb_withdrawing_*): the
	// first withdrawing pool starts from it, and the starters join it.
	seeded, err := seededPool(mp, g, avb, values, set)
	if err != nil {
		return err
	}
	for from := 0; from < e.n && (seeded != nil || moves(rec.moved[from:])); {
		pool := &glwbPool{withdrawing: true, from: from, poolTransfer: rec}
		avbW := *avb
		mW, gW, valuesW, setW := mpW, g, values, set
		if seeded != nil {
			mW, gW, valuesW, setW = seeded.mp, seeded.rider, seeded.values, seeded.set
			seeded = nil
		}
		avbW.LivingBenefit, avbW.glwbPool = gW.forPool(pool), pool
		wcf.Par, wcf.Riders, wcf.Loans, wcf.Endowment, wcf.ISWL, wcf.Annuity, wcf.SG, wcf.GLWB = nil, nil, nil, nil, nil, nil, nil, nil
		wcf.Grace, wcf.Bonus, wcf.Caps, wcf.FIA, wcf.CARVM = nil, nil, nil, nil, nil
		ws, err := project(mW, avbW, valuesW, setW, wcf)
		if err != nil {
			return err
		}
		ex := wcf.GLWB.ExhaustedMonth
		if ex > from && wcf.GLWB.KeptShare > 0 && (cf.GLWB.ExhaustedMonth == 0 || ex < cf.GLWB.ExhaustedMonth) {
			t := ex - 1 // the cell's share of the contracts left then kept at a zero account value: the pool's
			if left := staying(cf, t) + staying(wcf, t); left > 0 {
				cf.GLWB.ExhaustedMonth, cf.GLWB.KeptShare = ex, staying(wcf, t)/left
			}
		}
		sum.Deferred.GLWB = append(sum.Deferred.GLWB, ws.Deferred.GLWB...)
		split.add(wcf.RolledAV, pool)
		mergePool(cf, wcf)
		sum.EndInForce += ws.EndInForce
		sum.OpeningCashValue += ws.OpeningCashValue
		sum.OpeningMinimumCashValue += ws.OpeningMinimumCashValue
		sum.PVOptionBudget += ws.PVOptionBudget
		if ex <= from || wcf.GLWB.KeptShare == 0 { // never exhausted, or with no starters in it (as the not-withdrawing pool was)
			break
		}
		from = ex // the month after the one it ran out in
	}
	return nil
}

// seeded is a withdrawing pool carried on a record (GLWBPoolTerms), as the
// cell's first withdrawing pool is projected from it: its contract (the
// record with the pool's policies, account values, minimum cash value and
// GLWB state, its withdrawals started), its rider (the cell's, started on
// the pool's base, amount and roll-up base), its accounts' opening values
// and, for an FIA, its strategies (the cell's, on the pool's values).
type seeded struct {
	mp     ModelPoint
	rider  *GLWB
	values map[string]float64
	set    *strategySet
}

// seededPool is the withdrawing pool mp carries (glwb_withdrawing_*), nil
// for none. g is the cell's rider; values and set (nil for an FDA) the
// cell's accounts' opening values and strategies.
func seededPool(mp *ModelPoint, g *GLWB, avb *AccountValueBasis, values map[string]float64, set *strategySet) (*seeded, error) {
	w := mp.AccountValue.GLWB.Withdrawing
	if w == nil {
		return nil, nil
	}
	var names []string
	for _, a := range avb.Accounts {
		if a.Kind != ShadowAccount && a.Kind != CollateralAccount {
			names = append(names, a.Name)
		}
	}
	if len(names) != len(w.Values) {
		return nil, fieldErr(fmt.Errorf("%s: glwb_withdrawing_values has %d values for %d accounts; give one per account, in the record's account order", mp.ID, len(w.Values), len(names)), "glwb_withdrawing_values")
	}
	vals := make(map[string]float64, len(names))
	av := 0.0
	for i, n := range names {
		vals[n] = w.Values[i]
		av += w.Values[i]
	}
	m := *mp
	m.PolicyCount, m.AccountValue.Value, m.AccountValue.MinimumCashValue = w.Policies, av, w.MinimumCashValue
	base, amount := w.Base, w.Amount
	gt := &m.AccountValue.GLWB
	gt.BenefitBase, gt.WithdrawalsStarted, gt.StartAge, gt.GuaranteedAmount, gt.Utilized, gt.RollUpBase, gt.Withdrawing = &base, true, nil, &amount, 0, w.RollUpBase, nil
	r := *g
	r.started, r.base0, r.amount0, r.rollUpBase0, r.utilized0, r.paysFromStart = true, base, &amount, w.RollUpBase, 0, false
	out := &seeded{mp: m, rider: &r, values: vals}
	if set != nil {
		s := *set
		s.values, s.shares = vals, fiaShares(w.Values)
		m.FIA.Values = slices.Clone(w.Values)
		out.mp, out.set = m, &s
	}
	return out, nil
}

// moves reports whether any policies move.
func moves(moved []float64) bool {
	for _, x := range moved {
		if x > 0 {
			return true
		}
	}
	return false
}

// staying is the policies of cf in force at the end of month t, after its
// exits.
func staying(cf *CashFlows, t int) float64 {
	return cf.InForce[t] - cf.Deaths[t] - cf.Lapses[t] - cf.Annuitizations[t] - cf.MaturityCount[t]
}

// poolMerge is how a column of a pool's results merges into the cell's
// (mergePool).
type poolMerge uint8

const (
	poolAdd         poolMerge = iota // an amount or a count: the pools' sum
	poolSame                         // the same in every pool (a rate read from a table, a discount factor): kept
	poolInForce                      // per policy in force at the start of the month (or at τ): weighted by them
	poolExposed                      // a surrender rate: weighted by the policies it applies to, in force less deaths
	poolStaying                      // per policy staying at the month-end: weighted by them
	poolWithdrawing                  // per contract withdrawing: weighted by them (in force × utilization)
	poolShifted                      // per policy at the start of the month, from the month before's end: CashValueEOM a month on
)

// poolMerges are the merges of CashFlows', ExpenseFlows' and GLWBFlows'
// float columns that are not added (TestPoolMerges: every column that is
// not aggregated is listed, every one aggregated is added).
var poolMerges = map[string]poolMerge{
	// CashFlows
	"QxTable": poolSame, "ImproveFactor": poolSame, "QxAnnual": poolSame, "QxMonthly": poolSame, "Deterioration": poolSame,
	"Discount": poolSame, "DiscountBOM": poolSame, "DiscountEOM": poolSame, "GradeFactor": poolSame, "ARTRate": poolSame,
	"JumpRatio": poolSame, "CreditedRate": poolSame, "CorridorBinding": poolSame,
	"DeathBenefit": poolInForce, "DeathBenefitBOM": poolInForce, "Face": poolInForce, "ROPAmount": poolInForce,
	"CashValue": poolInForce, "NetAmountAtRisk": poolInForce,
	"WxBase": poolExposed, "WxAnnual": poolExposed, "WxMonthly": poolExposed,
	"CashValueEOM": poolStaying, "CashValueBOM": poolShifted,
	"CashValueInForce": poolAdd, "fullSurrenders": poolAdd, "DeficiencyReserves": poolAdd, "CashValueFloorExcess": poolAdd,
	// ExpenseFlows
	"MaintenanceExpenses": poolAdd, "PremiumExpenses": poolAdd, "CommissionsUpfront": poolAdd, "CommissionsTrail": poolAdd,
	"ChargebackRateDeath": poolSame, "ChargebackRateLapse": poolSame, "CommissionBasePerPolicy": poolStaying,
	// GLWBFlows
	"BenefitBase": poolInForce, "Utilization": poolInForce, "Moneyness": poolInForce, "GuaranteedAmount": poolWithdrawing,
	"AVNotWithdrawing": poolAdd, "AVWithdrawing": poolAdd,
}

// poolWeights are a pool's weights by month, for the values per policy.
type poolWeights struct {
	inForce, exposed, staying, withdrawing []float64
}

func newPoolWeights(cf *CashFlows) poolWeights {
	n := cf.Len()
	w := poolWeights{inForce: append([]float64(nil), cf.InForce...), exposed: make([]float64, n), staying: make([]float64, n), withdrawing: make([]float64, n)}
	for t := range n {
		w.exposed[t] = cf.InForce[t] - cf.Deaths[t]
		w.staying[t] = staying(cf, t)
		if g := cf.GLWB; g != nil {
			w.withdrawing[t] = cf.InForce[t] * g.Utilization[t]
		}
	}
	return w
}

func (w *poolWeights) of(m poolMerge) []float64 {
	switch m {
	case poolInForce:
		return w.inForce
	case poolExposed:
		return w.exposed
	case poolStaying:
		return w.staying
	case poolWithdrawing:
		return w.withdrawing
	}
	return nil
}

// mergePool merges a pool's results, src, into the cell's, dst (see the
// top of this file).
func mergePool(dst, src *CashFlows) {
	wd, ws := newPoolWeights(dst), newPoolWeights(src)
	merge := func(name string, d, s []float64) {
		switch m := poolMerges[name]; m {
		case poolAdd:
			for t := range d {
				d[t] += s[t]
			}
		case poolSame, poolShifted:
		default:
			weighted(d, s, wd.of(m), ws.of(m))
		}
	}
	written := dst.written | src.written
	for i := range cashFlowGroups {
		g := &cashFlowGroups[i]
		if written&g.group == 0 {
			continue
		}
		for _, c := range g.cols {
			switch {
			case c.ops == nil:
				merge(c.name, *c.get(dst), *c.get(src))
			case c.name == "ExpenseFlows":
				for _, ec := range expenseCols {
					merge(ec.name, *ec.get(&dst.ExpenseFlows), *ec.get(&src.ExpenseFlows))
				}
				dst.Items = addItems(dst.Items, src.Items, -1) // each item's amounts: added, as the totals
			}
		}
	}
	for t := range dst.PremiumDue { // due when due in a pool with policies in force
		switch {
		case ws.inForce[t] <= 0:
		case wd.inForce[t] <= 0:
			dst.PremiumDue[t] = src.PremiumDue[t]
		default:
			dst.PremiumDue[t] = dst.PremiumDue[t] || src.PremiumDue[t]
		}
	}
	for t := 1; t < len(dst.CashValueBOM); t++ {
		dst.CashValueBOM[t] = dst.CashValueEOM[t-1]
	}
	dst.written = written
	if dst.deathCash != nil && src.deathCash != nil { // an amount: each pool's own (min is not linear in the pools)
		for t := range dst.deathCash {
			dst.deathCash[t] += src.deathCash[t]
			dst.surrenderMVAGains[t] += src.surrenderMVAGains[t]
		}
	}
	if g, o := dst.GLWB, src.GLWB; g != nil && o != nil {
		for _, c := range glwbFlowCols {
			merge(c.name, *c.get(g), *c.get(o))
		}
		g.PVPayments += o.PVPayments
	}
	if f, o := dst.FIA, src.FIA; f != nil && o != nil {
		fiaFlowCols.add(f, o)
		for i := range f.Strategies {
			s, x := &f.Strategies[i], &o.Strategies[i]
			for t := range s.AV {
				s.AV[t] += x.AV[t]
				s.IndexCredit[t] += x.IndexCredit[t]
				s.OptionBudget[t] += x.OptionBudget[t]
			}
			if r, o := s.Renewal, x.Renewal; r != nil && o != nil { // the same solved rate in each pool
				for t := range r.OptionCost {
					r.OptionCost[t] += o.OptionCost[t]
					r.SolvedBase[t] += o.SolvedBase[t]
					r.SolvedRateBase[t] += o.SolvedRateBase[t]
				}
			}
			if h, o := s.Hedge, x.Hedge; h != nil && o != nil { // each pool hedges its own value at a term's start
				hedgeFlowCols.add(h, o)
			}
		}
		f.PVOptionBudget += o.PVOptionBudget
		if h, x := f.Hedge, o.Hedge; h != nil && x != nil {
			hedgeFlowCols.add(h, x)
			f.PVHedgeCost += o.PVHedgeCost
			f.PVHedgePayoff += o.PVHedgePayoff
		}
	}
}

// weighted sets d to the weighted average of d and s, by month, on the
// weights wd and ws: s where d has none, d where s has none.
func weighted(d, s, wd, ws []float64) {
	for t := range d {
		switch {
		case ws[t] <= 0:
		case wd[t] <= 0:
			d[t] = s[t]
		default:
			d[t] = (wd[t]*d[t] + ws[t]*s[t]) / (wd[t] + ws[t])
		}
	}
}
