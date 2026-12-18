package projection

// Expense and commission items one by one (EC2a): each item's amount by
// month, written to its own output column (ExpenseFlows.Items), and the
// items the legacy rates of expenses.go do not hold added to the totals
// here. A step of the expense basis (expenseBasis.items), set up once per
// policy (start) in a store reused from policy to policy (an account value
// pass's steps in its flows' working space, CashFlows.items); nil on a
// rider's basis, whose premiums riders.go charges (riderItems), and on a
// pass writing no flows when every item is in the legacy totals.
//
// For month t, in policy year y, with N, N', P, AV as in expenses.go and
//
//	F     the face per policy
//	U, X  the premiums each payer pays up to and in excess of the target
//	      premium (the one split of expenses.go's target), times N × share
//	PTD   premiums paid to date per policy at the start of the month: the
//	      record's premiums_paid (else rebuilt from the premium module),
//	      plus each month's premiums per payer
//	IAV, FAV  the indexed and the fixed strategies' account value at the
//	      start of the month, all policies
//
// an item's amount is r × I × s on its base:
//
//	per_policy             N' (an expense) or N (a commission) × r(y) / 12;
//	                       an acquisition item N × r in the issue month
//	per_1000_face          N × F / 1,000 × r(y) / 12; acquisition: at issue, × r
//	premium                P × r(y)
//	premium_up_to_target   U × r(y);  premium_excess_of_target  X × r(y)
//	premiums_paid_to_date  N × PTD × r(y) / 12
//	account_value          AV × r(y) / 12; indexed and fixed  IAV, FAV × r(y) / 12
//
// with I the item's inflation index (1 without) and s expenses.scale on an
// expense item (1 on a commission). An acquisition item is charged at
// issue on per policy and per 1,000 of face, and in policy year 1 (r(1))
// on every other base. The amounts land in the totals as expenses.go's
// do: acquisition items in AcquisitionExpenses, maintenance items on a
// premium base (premium, up to or in excess of target) in PremiumExpenses,
// other maintenance items in MaintenanceExpenses; a commission item's
// heaped amounts (assumptions.Heaped) in CommissionsUpfront, its renewal
// ones in CommissionsTrail.
//
// Legacy items (legacyItem: the bases and settings the items had before
// these options, EC1) are totaled by expenses.go's rates, exactly as
// before; only the others (extra) are added from their amounts here, so a
// basis using no option totals exactly as it did.

import (
	"github.com/actuarigo/actuarigo/assumptions"
)

// itemBase is which of the month's base values (itemSteps.vals) an item
// is charged on.
type itemBase uint8

const (
	ibMaintained itemBase = iota // N'
	ibInForce                    // N
	ibIssue                      // N in a new sale's issue month, else 0
	ibFace                       // N × F / 1,000
	ibIssueFace                  // N × F / 1,000 in a new sale's issue month, else 0
	ibPremium                    // P
	ibUpTo                       // U
	ibExcess                     // X
	ibPTD                        // N × PTD
	ibAV                         // AV
	ibIndexed                    // IAV
	ibFixed                      // FAV
	nItemBases
)

// itemTo is the total an extra item's amount is added to.
type itemTo uint8

const (
	toMaintenance itemTo = iota
	toPremium
	toAcquisition
	toUpfront
	toTrail
)

// CostItemColumn is one item's output column: its name (the line's,
// assumptions.Basis.CostColumns) and its amount by month, all policies.
type CostItemColumn struct {
	Name   string
	Amount []float64
	// part: only months lo to hi − 1 may be non-zero, the others 0 (a
	// policy's column, kept by its item step: addItems adds only those);
	// false: any month.
	part   bool
	lo, hi int
	// segs are months whose amounts are a legacy total's (src, months lo
	// to hi − 1, in order), not copied into Amount (0 there): a column of
	// flows marked lazy (ExpenseFlows.lazy), read by addItems and
	// cloneItems; nseg of them. eager: a rider wrote the column this
	// year, so the year's months are copied (itemSteps.flush).
	segs  [3]itemSeg
	nseg  int
	eager bool
}

// itemSeg is a column's months lo to hi − 1 read from src, a total's
// column (CostItemColumn.segs).
type itemSeg struct {
	lo, hi int
	src    []float64
}

// seg takes months lo to hi − 1 of src as the column's (segs), joined to
// the last when it runs on from it; false when the column has no room
// left, or a rider wrote it this year (eager): the caller copies them.
func (c *CostItemColumn) seg(lo, hi int, src []float64) bool {
	if lo >= hi {
		return true
	}
	if c.eager {
		return false
	}
	if c.nseg > 0 {
		if g := &c.segs[c.nseg-1]; g.hi == lo && &g.src[0] == &src[0] {
			g.hi = hi
			return true
		}
	}
	if c.nseg == len(c.segs) {
		return false
	}
	c.segs[c.nseg] = itemSeg{lo: lo, hi: hi, src: src}
	c.nseg++
	return true
}

// fixSegments copies each item column's segments (the months it reads
// from a total) into the column and drops them: for a writer to the
// totals after the projection's flush (applyRiders), so the column keeps
// the totals' months as they were then.
func (f *ExpenseFlows) fixSegments() {
	for i := range f.Items {
		c := &f.Items[i]
		for _, g := range c.segs[:c.nseg] {
			copy(c.Amount[g.lo:g.hi], g.src[g.lo:g.hi])
		}
		c.nseg = 0
	}
}

// clearPart zeroes a part column's months lo to hi − 1, but for its
// segments' (0 already: a segment's months are never written in Amount).
func (c *CostItemColumn) clearPart() {
	lo := c.lo
	for _, g := range c.segs[:c.nseg] {
		gl, gh := max(g.lo, lo), min(g.hi, c.hi)
		if gl >= gh {
			continue
		}
		clear(c.Amount[lo:gl])
		lo = gh
	}
	if lo < c.hi {
		clear(c.Amount[lo:c.hi])
	}
}

// addRange adds a into d, element by element (as long as d), four a step:
// the policy's longest loop in addItems.
func addRange(d, a []float64) {
	a = a[:len(d)]
	t := 0
	for ; t+4 <= len(a); t += 4 {
		d4, a4 := d[t:t+4:t+4], a[t:t+4:t+4]
		d4[0] += a4[0]
		d4[1] += a4[1]
		d4[2] += a4[2]
		d4[3] += a4[3]
	}
	for ; t < len(a); t++ {
		d[t] += a[t]
	}
}

// setItems readies f's item columns for a projection of n months, named
// names (the expense items', then the commission items'): made only when
// their number or length changes (reused from policy to policy); every
// month is written by the projection. The columns share one block: the
// first starts 16 places in, and each takes its n months rounded up to a
// multiple of 32. The month loop writes every column at month t; columns
// kept together this way cost it less than arrays made one by one
// (measured on BenchmarkPreneedBlock's profile basis).
func (f *ExpenseFlows) setItems(names []string, n int) {
	if len(names) == 0 {
		f.Items = nil
		return
	}
	if len(f.Items) != len(names) || len(f.Items[0].Amount) != n {
		f.Items = make([]CostItemColumn, len(names))
		const lead = 16
		stride := (n + 31) &^ 31
		back := make([]float64, lead+stride*len(names))
		for i := range f.Items {
			at := lead + i*stride
			f.Items[i].Amount = back[at : at+n : at+n]
		}
	}
	for i := range f.Items {
		f.Items[i].Name = names[i]
	}
}

// costColumns are the line's item columns' names, the expense items' then
// the commission items' (NewEngine), for a policy with n items.
func (e *Engine) costColumns(n int) []string {
	if len(e.costCols) == n {
		return e.costCols
	}
	exp, comm := e.basis.CostColumns() // a basis whose items changed after NewEngine (built in code)
	return append(exp, comm...)
}

// itemStep is one item of a policy.
type itemStep struct {
	it     *assumptions.PolicyCostItem
	base   itemBase
	to     itemTo          // an expense item's total; a commission's, the year's (rates)
	comm   bool            // a commission item
	acq    bool            // an acquisition item
	issue  bool            // charged in the issue month (acquisition per policy or per 1,000 of face)
	annual bool            // an annual rate charged monthly (/ 12)
	extra  bool            // added to the totals here (not legacy)
	cb     bool            // a commission item charged back
	live   bool            // its amounts can be non-zero this year (rates): rate not 0, and charged at issue only in a new sale's year 1
	idx    []float64       // the inflation index by month; nil for none
	scale  float64         // expenses.scale on an expense item, 1 on a commission
	col    []float64       // the item's column
	cc     *CostItemColumn // the column's entry (its months written, with write); nil without columns
	rate   float64         // the year's rate, per month on an annual base, times scale
}

// itemSlot is a legacy total an item's amount can be written from
// (itemSteps.endYear).
type itemSlot uint8

const (
	slotPrem itemSlot = iota // the premium expense (maintenance on premium)
	slotComm                 // the commission on premium
	slotAcq                  // the acquisition expense on premium
	nSlots
)

// liveStep is a live step's month work when only writing columns
// (itemSteps.lv): its column, base, rate and inflation index.
type liveStep struct {
	col, idx []float64
	rate     float64
	base     itemBase
}

// maxLive is the most live steps itemSteps.lv holds; with more, month
// reads every step.
const maxLive = 8

// itemSteps are a policy's items (expenseBasis.items).
type itemSteps struct {
	steps []itemStep
	vals  [nItemBases]float64
	// allCB: every commission item is charged back (the chargebacks take
	// the totals, as before); target: the policy's commissions split at a
	// target premium (U and X are known); write: every item has a column
	// and is in the legacy totals, and every commission item is charged
	// back (month only writes the columns).
	allCB, target, write bool
	// face: an item is on the face (vals[ibFace], vals[ibIssueFace]).
	face bool
	// newSale: the policy is issued in the projection (an item charged
	// at issue is live in its first year only then).
	newSale bool
	// lv are the year's live steps (rates), nlv of them, with write and at
	// most maxLive live (lvOK).
	lv   [maxLive]liveStep
	nlv  int
	lvOK bool
	// slotN and slotAt count the year's items with a rate not 0 in each
	// legacy total's slot, and the last one's index (count); dMaint,
	// dPrem, dComm and dAcq are the columns copied from the totals of tot
	// (the flows the projection writes its totals in; nil: none) from
	// month yStart (endYear, flush; nil: none), dComm from the upfront
	// commissions when commUp, else the trail.
	slotN                      [nSlots]int
	slotAt                     [nSlots]int
	tot                        *ExpenseFlows
	yStart                     int
	commUp                     bool
	dMaint, dPrem, dComm, dAcq *CostItemColumn
	// lazy: the direct columns take the totals' months as segments
	// (CostItemColumn.seg) rather than copies (tot.lazy, start).
	lazy bool
	// planned and upTo are the month's premium per payer and its part up
	// to the target (split).
	planned, upTo float64
	// ptdOn: an item is on premiums paid to date, ptd, per policy at the
	// start of the month.
	ptdOn bool
	ptd   float64
	// accts and realIdx are the account value policy's accounts, read for
	// IAV and FAV; nil without an item on them (strategies).
	accts   []accountState
	realIdx []int
}

// legacyItem reports whether an item's amounts are in expenses.go's
// legacy rates: an item on a base and with settings the items had before
// EC2a. Expense items: per policy (inflation allowed), acquisition per
// 1,000 of face (inflation allowed), premium and maintenance on account
// value without inflation. Commission items: premium, account value and
// the target splits, without inflation, heaped blank.
func legacyItem(it *assumptions.PolicyCostItem, commission bool) bool {
	if commission {
		switch it.On {
		case assumptions.OnPremium, assumptions.OnAccountValue, assumptions.OnPremiumUpToTarget, assumptions.OnPremiumExcessOfTarget:
			return it.Inflation == 0 && it.Heaped == assumptions.HeapedInferred
		}
		return false
	}
	switch it.On {
	case assumptions.OnPerPolicy:
		return true
	case assumptions.OnPer1000Face:
		return it.Acquisition
	case assumptions.OnPremium:
		return it.Inflation == 0
	case assumptions.OnAccountValue:
		return !it.Acquisition && it.Inflation == 0
	}
	return false
}

// legacyCommission is legacyItem for a commission item.
func legacyCommission(it *assumptions.PolicyCostItem) bool { return legacyItem(it, true) }

// legacySumAt is the legacy items' rates on base in a 1-based policy year.
func legacySumAt(items []assumptions.PolicyCostItem, commission bool, base assumptions.CostBase, policyYear int) float64 {
	s := 0.0
	for i := range items {
		if it := &items[i]; it.On == base && legacyItem(it, commission) {
			s += it.At(policyYear)
		}
	}
	return s
}

// commOptions reports whether a commission item is outside the legacy
// rates or not charged back: the commission paid before the projection
// start is then rebuilt item by item (commissionPaidBeforeItems).
func (b *expenseBasis) commOptions() bool {
	for i := range b.comm {
		if it := &b.comm[i]; it.NoChargeback || !legacyItem(it, true) {
			return true
		}
	}
	return false
}

// anyExtra reports whether an item is outside the legacy totals
// (legacyItem) or a commission item is not charged back.
func (b *expenseBasis) anyExtra() bool {
	for i := range b.exp {
		if !legacyItem(&b.exp[i], false) {
			return true
		}
	}
	return b.commOptions()
}

// start sets up the policy's items for a projection on e: their inflation
// indexes, their steps, their columns (f's Items, named by the line's
// items; none when f is nil, a pass writing no flows) and the premiums
// paid to date. The steps are kept in buf when given (the flows' working
// space, for a pass whose store is not kept from policy to policy), else
// in the store. totals: the projection writes its totals in f's columns
// month by month (ExpenseFlows.set) and flushes the store's steps at its
// end (expenseStore.flush), so a step may take its column from a total's
// (itemSteps.endYear).
func (b *expenseBasis) start(e *Engine, mp *ModelPoint, s *expenseStore, f *ExpenseFlows, buf *[]itemStep, totals bool) {
	b.inflate(e, s)
	b.items, b.itemsDo = nil, 0
	s.steps.tot = nil // no copies from a last policy's steps
	s.steps.dMaint, s.steps.dPrem, s.steps.dComm, s.steps.dAcq = nil, nil, nil, nil
	if f == nil && !b.anyExtra() { // no columns to write, nothing outside the legacy totals: no steps
		return
	}
	st := &s.steps
	ne, n := len(b.exp), len(b.exp)+len(b.comm)
	if buf == nil {
		buf = &st.steps
	}
	if f != nil {
		f.setItems(e.costColumns(n), e.n)
	}
	if cap(*buf) < n {
		*buf = make([]itemStep, n)
	}
	st.steps = (*buf)[:n]
	st.allCB, st.target, st.ptdOn, st.ptd, st.accts, st.realIdx = true, b.target != nil, false, 0, nil, st.realIdx[:0]
	st.write, st.face = f != nil, false
	for i := range n {
		it := b.item(i)
		comm := i >= ne
		x := itemStep{it: it, comm: comm, acq: it.Acquisition, idx: b.idx[i], scale: 1, extra: !legacyItem(it, comm), cb: comm && !it.NoChargeback}
		if x.extra {
			st.write = false
		}
		if f != nil {
			x.cc = &f.Items[i]
			x.col = x.cc.Amount
		}
		if !comm {
			x.scale = b.scale
		}
		if comm && it.NoChargeback {
			st.allCB = false
		}
		x.annual = true
		switch it.On {
		case assumptions.OnPerPolicy:
			switch {
			case x.acq:
				x.base, x.issue, x.annual = ibIssue, true, false
			case comm:
				x.base = ibInForce
			default:
				x.base = ibMaintained
			}
		case assumptions.OnPer1000Face:
			x.base, st.face = ibFace, true
			if x.acq {
				x.base, x.issue, x.annual = ibIssueFace, true, false
			}
		case assumptions.OnPremium:
			x.base, x.annual, x.to = ibPremium, false, toPremium
		case assumptions.OnPremiumUpToTarget:
			x.base, x.annual, x.to = ibUpTo, false, toPremium
		case assumptions.OnPremiumExcessOfTarget:
			x.base, x.annual, x.to = ibExcess, false, toPremium
		case assumptions.OnPremiumsPaidToDate:
			x.base, st.ptdOn = ibPTD, true
		case assumptions.OnAccountValue:
			x.base = ibAV
		case assumptions.OnIndexedAccountValue:
			x.base = ibIndexed
		case assumptions.OnFixedAccountValue:
			x.base = ibFixed
		}
		if x.acq {
			x.to = toAcquisition
		}
		st.steps[i] = x
	}
	if st.ptdOn {
		st.ptd = mp.PremiumsPaidBefore()
	}
	st.write = st.write && st.allCB
	st.newSale = mp.PaidMonths == 0
	st.yStart = 0
	st.lazy = false
	if totals && f != nil {
		st.tot, st.lazy = f, f.lazy
	}
	if f != nil { // the last policy's amounts cleared where it wrote them; with write, the months each column is written in are kept (CostItemColumn.part)
		for i := range st.steps {
			c := st.steps[i].cc
			if c.part {
				c.clearPart()
			} else if st.write {
				clear(c.Amount)
			}
			c.part, c.lo, c.hi = st.write, 0, 0
			c.nseg, c.eager = 0, false
		}
	}
	b.items = st
}

// strategies gives the steps an account value policy's accounts, when an
// item is charged on the indexed or the fixed account value.
func (st *itemSteps) strategies(accts []accountState, realIdx []int) {
	if st == nil {
		return
	}
	for i := range st.steps {
		if b := st.steps[i].base; b == ibIndexed || b == ibFixed {
			st.accts, st.realIdx = accts, append(st.realIdx[:0], realIdx...) // a copy: realIdx stays the caller's
			return
		}
	}
}

// startYear readies the year's counts of the legacy totals' items
// (count).
func (st *itemSteps) startYear() {
	st.slotN = [nSlots]int{}
}

// count counts item i in a legacy total's slot when its rate r is not 0
// (expenseBasis.rates): a slot with one such item is that item's amount.
func (st *itemSteps) count(slot itemSlot, i int, r float64) {
	if st != nil && r != 0 {
		st.slotN[slot]++
		st.slotAt[slot] = i
	}
}

// rate sets step i's rate for policy year y, starting in the run's month
// t, from r, the item's rate in the year (expenseBasis.rates): r(y) (r(1)
// on an acquisition item, at issue or in policy year 1, else 0), / 12 on
// an annual base, times the scale; a commission item's total; whether it
// is live, and the months its column may be non-zero in
// (CostItemColumn.part).
func (st *itemSteps) rate(i, y, t int, r float64) {
	x := &st.steps[i]
	switch {
	case x.issue:
		r = x.it.At(1)
	case x.acq:
		r = 0
		if y <= 1 {
			r = x.it.At(1)
		}
	}
	if x.annual {
		r /= 12
	}
	x.rate = r * x.scale
	if x.comm {
		x.to = toTrail
		if x.it.Heaped.In(y) {
			x.to = toUpfront
		}
	}
	was := x.live
	x.live = x.rate != 0 && (!x.issue || st.newSale && y <= 1)
	if c := x.cc; c != nil && c.part {
		if x.live {
			if c.lo == c.hi {
				c.lo = t
			}
			c.hi = len(c.Amount)
		} else if was {
			c.hi = t
		}
	}
}

// endYear sets, from policy year y starting in the run's month t, the
// steps written from the legacy totals and the other live steps month
// writes (lv). With write and totals (start), a step whose amount is, in
// every month of the year, the total it is in (the one item in it with a
// rate not 0: the maintenance per policy of maintOne, with no expense on
// account value; the premium expense; the commission on premium, without
// a target split or a commission on account value, upfront in policy year
// 1 and trail after; the acquisition expense on premium, the issue month
// not projected) takes its column from the total's column (flush) and
// month computes nothing for it. The last year's copies are flushed
// first.
func (st *itemSteps) endYear(b *expenseBasis, y, t int) {
	st.flush(t)
	st.yStart, st.commUp = t, y <= 1
	st.nlv, st.lvOK = 0, st.write
	if !st.write {
		return
	}
	dm, dp, dc, da := -1, -1, -1, -1
	if st.tot != nil {
		one := func(slot itemSlot) int {
			if st.slotN[slot] == 1 && st.steps[st.slotAt[slot]].live {
				return st.slotAt[slot]
			}
			return -1
		}
		if k := b.maintOne; k >= 0 && st.steps[k].live && b.maintAV == 0 {
			dm = k
			st.dMaint = st.steps[k].cc
		}
		if b.premiumExpense == nil {
			if dp = one(slotPrem); dp >= 0 {
				st.dPrem = st.steps[dp].cc
			}
		}
		if b.target == nil && b.commAV == 0 {
			if dc = one(slotComm); dc >= 0 {
				st.dComm = st.steps[dc].cc
			}
		}
		if !st.newSale {
			if da = one(slotAcq); da >= 0 {
				st.dAcq = st.steps[da].cc
			}
		}
	}
	for i := range st.steps {
		x := &st.steps[i]
		if !x.live || i == dm || i == dp || i == dc || i == da {
			continue
		}
		if st.nlv == maxLive { // month computes every live step
			st.lvOK = false
			st.dMaint, st.dPrem, st.dComm, st.dAcq = nil, nil, nil, nil
			return
		}
		l := &st.lv[st.nlv]
		l.col, l.idx, l.rate, l.base = x.col, x.idx, x.rate, x.base
		st.nlv++
	}
}

// flush gives the columns of the steps written from a legacy total
// (endYear) the total's months from the year's start to t − 1 (take: as
// segments read later, for flows marked lazy, else copies), and ends
// those copies. Nil-safe.
func (st *itemSteps) flush(t int) {
	if st == nil || st.tot == nil {
		return
	}
	a, f := st.yStart, st.tot
	if st.dMaint != nil {
		st.take(st.dMaint, a, t, f.MaintenanceExpenses)
	}
	if st.dPrem != nil {
		st.take(st.dPrem, a, t, f.PremiumExpenses)
	}
	if st.dComm != nil {
		if st.commUp {
			st.take(st.dComm, a, t, f.CommissionsUpfront)
		} else {
			st.take(st.dComm, a, t, f.CommissionsTrail)
		}
	}
	if st.dAcq != nil {
		st.take(st.dAcq, a, t, f.AcquisitionExpenses)
	}
	st.dMaint, st.dPrem, st.dComm, st.dAcq = nil, nil, nil, nil
}

// take gives column c months a to t − 1 of the total src: as a segment
// with lazy flows, else (or when the column cannot take one) a copy.
func (st *itemSteps) take(c *CostItemColumn, a, t int, src []float64) {
	if !st.lazy || !c.seg(a, t, src) {
		copy(c.Amount[a:t], src[a:t])
	}
	c.eager = false
}

// split records the month's premium per payer and its part up to the
// target premium, taken once (expenseBasis.month).
func (st *itemSteps) split(planned, upTo float64) {
	if st != nil {
		st.planned, st.upTo = planned, upTo
	}
}

// allCharged reports whether every commission item is charged back (true
// without steps).
func (st *itemSteps) allCharged() bool { return st == nil || st.allCB }

// fill sets the month's base values (vals).
func (st *itemSteps) fill(in *expenseBase) {
	v := &st.vals
	issue := 0.0
	if in.policyMonth == 0 && in.newSale {
		issue = in.inForce
	}
	v[ibMaintained], v[ibInForce], v[ibIssue] = in.maintained, in.inForce, issue
	if st.face {
		v[ibFace], v[ibIssueFace] = in.inForce*in.face/1000, issue*in.face/1000
	}
	v[ibPremium], v[ibAV], v[ibPTD] = in.premiums, in.av, in.inForce*st.ptd
	v[ibUpTo], v[ibExcess] = 0, 0
	if st.target && in.inForce > 0 {
		payers := in.inForce * in.share
		v[ibUpTo], v[ibExcess] = payers*st.upTo, payers*(st.planned-st.upTo)
	}
	if st.accts != nil {
		indexed, fixed := 0.0, 0.0
		for _, k := range st.realIdx {
			switch a := &st.accts[k]; a.acct.Kind {
			case IndexedAccount:
				indexed += a.av
			case FixedAccount:
				fixed += a.av
			}
		}
		v[ibIndexed], v[ibFixed] = in.inForce*indexed, in.inForce*fixed
	}
}

// month writes each item's amount for the month into its column, adds the
// extra items' into x's totals, and returns the commission items charged
// back's heaped and renewal amounts (0, 0 when every item is: the
// chargebacks then take the totals). With write set it writes only the
// live steps' columns, reading the plain bases straight from in.
func (st *itemSteps) month(in *expenseBase, x *expenseMonth) (cbHeaped, cbRenewal float64) {
	if st == nil {
		return 0, 0
	}
	t := in.month
	if st.lvOK { // the live steps, from lv
		filled := false
		for k := range st.lv[:st.nlv] {
			s := &st.lv[k]
			var b float64
			switch s.base {
			case ibMaintained:
				b = in.maintained
			case ibInForce:
				b = in.inForce
			case ibPremium:
				b = in.premiums
			case ibAV:
				b = in.av
			default:
				if !filled {
					st.fill(in)
					filled = true
				}
				b = st.vals[s.base]
			}
			a := b * s.rate
			if s.idx != nil {
				a *= s.idx[t]
			}
			s.col[t] = a
		}
		return 0, 0
	}
	if st.write {
		filled := false
		for i := range st.steps {
			s := &st.steps[i]
			if !s.live {
				continue
			}
			var b float64
			switch s.base {
			case ibMaintained:
				b = in.maintained
			case ibInForce:
				b = in.inForce
			case ibPremium:
				b = in.premiums
			case ibAV:
				b = in.av
			default:
				if !filled {
					st.fill(in)
					filled = true
				}
				b = st.vals[s.base]
			}
			a := b * s.rate
			if s.idx != nil {
				a *= s.idx[t]
			}
			s.col[t] = a
		}
		return 0, 0
	}
	st.fill(in)
	v := &st.vals
	for i := range st.steps {
		s := &st.steps[i]
		a := v[s.base] * s.rate
		if s.idx != nil {
			a *= s.idx[t]
		}
		if s.col != nil {
			s.col[t] = a
		}
		if s.extra {
			switch s.to {
			case toMaintenance:
				x.maintenance += a
			case toPremium:
				x.premium += a
			case toAcquisition:
				x.acquisition += a
			case toUpfront:
				x.upfront += a
			case toTrail:
				x.trail += a
			}
		}
		if s.cb && !st.allCB {
			if s.to == toUpfront {
				cbHeaped += a
			} else {
				cbRenewal += a
			}
		}
	}
	return cbHeaped, cbRenewal
}

// paid adds the month's premiums per payer to the premiums paid to date.
func (st *itemSteps) paid(in *expenseBase) {
	if st == nil || !st.ptdOn {
		return
	}
	if payers := in.inForce - in.beforePremium; payers > 0 {
		st.ptd += in.premiums / payers
	}
}

// flush ends the steps' copies from the totals at month from (the
// projection's end, or the month it stopped with nothing in force).
func (s *expenseStore) flush(from int) { s.steps.flush(from) }

// clearFrom zeroes the item columns from month from on (a projection
// stopped with nothing in force); a column keeping its months (0 outside
// them, never written from from on) ends them there.
func (s *expenseStore) clearFrom(from int) {
	for i := range s.steps.steps {
		x := &s.steps.steps[i]
		if x.col == nil {
			continue
		}
		if c := x.cc; c != nil && c.part {
			c.hi = min(c.hi, from)
			c.lo = min(c.lo, c.hi)
			continue
		}
		clear(x.col[from:])
	}
}

// riderItems charges a rider premium p paid in month t, policy year y, by
// the items on premium (P10): each item's amount added to its column, and
// the extra items' returned (the legacy ones are onPremium's): the
// commission (none with the rider's own rate, ownComm, or a target split),
// the premium expense (none with the rider's own, ownExp) and the
// acquisition expense (policy year 1). An item's inflation index is e's
// (Engine.inflationIndex), kept in x when not the line's; cols are the
// line's item columns (nil: none).
func (b *expenseBasis) riderItems(e *Engine, x *riderInflation, p float64, t, y int, ownComm, ownExp bool, cols []CostItemColumn) (comm, prem, acq float64) {
	ne := len(b.exp)
	for i := range ne + len(b.comm) {
		it := b.item(i)
		if it.On != assumptions.OnPremium {
			continue
		}
		var a float64
		switch {
		case i >= ne:
			if ownComm {
				continue
			}
			a = p * it.At(y)
		case it.Acquisition:
			if y > 1 {
				continue
			}
			a = p * it.At(1) * b.scale
		default:
			if ownExp {
				continue
			}
			a = p * it.At(y) * b.scale
		}
		if r := it.Inflation; r != 0 {
			a *= x.index(e, r)[t]
		}
		if cols != nil {
			cols[i].Amount[t] += a
			cols[i].part = false // a rider month may be outside the step's months
			cols[i].eager = true // the year's copy from a total, if any, overwrites it (flush)
		}
		if legacyItem(it, i >= ne) {
			continue
		}
		switch {
		case i >= ne:
			comm += a
		case it.Acquisition:
			acq += a
		default:
			prem += a
		}
	}
	return comm, prem, acq
}

// riderInflation is a policy's rider charges' inflation index at one rate
// (riderItems), built on first use and again only for another rate.
type riderInflation struct {
	rate float64
	idx  []float64
	buf  []float64
}

// index is the inflation index at rate (Engine.inflationIndex).
func (x *riderInflation) index(e *Engine, rate float64) []float64 {
	if x.idx == nil || x.rate != rate {
		x.rate, x.idx = rate, e.inflationIndex(rate, &x.buf)
	}
	return x.idx
}

// commissionPaidBeforeItems is commissionPaidBefore item by item: the
// premiums paid in each month since issue times the rates on premium of
// the commission items charged back (with the chargebacks' base upfront,
// their heaped amounts), split at a target premium by the target items
// charged back. No inflation is applied before the projection start.
func (b *expenseBasis) commissionPaidBeforeItems(mp *ModelPoint, base assumptions.ChargebackBase) float64 {
	upfront := base == assumptions.ChargebackUpfront
	keepIn := func(y int) func(*assumptions.PolicyCostItem) bool {
		return func(it *assumptions.PolicyCostItem) bool {
			return !it.NoChargeback && (!upfront || it.Heaped.In(y))
		}
	}
	later := false // an amount after policy year 1 counts: base all, or an item heaped in every year
	for i := range b.comm {
		if it := &b.comm[i]; !upfront || !it.NoChargeback && it.Heaped == assumptions.HeapedYes {
			later = true
		}
	}
	var split *targetSplit
	if b.target != nil {
		split = &targetSplit{TargetCommissions: b.target.TargetCommissions}
	}
	paid := 0.0
	for m := 0; m < mp.PaidMonths; m++ {
		y := m/12 + 1
		if y > 1 && !later {
			break
		}
		keep := keepIn(y)
		if split != nil { // targetSplit.commission at the items' rates
			planned := mp.plannedPremiumAt(m, 0)
			upTo := split.take(y, planned)
			paid += mp.premiumShare(m) * (upTo*sumAt(b.comm, assumptions.OnPremiumUpToTarget, y, keep) +
				(planned-upTo)*sumAt(b.comm, assumptions.OnPremiumExcessOfTarget, y, keep))
		} else {
			paid += mp.PremiumAt(m, 0) * sumAt(b.comm, assumptions.OnPremium, y, keep)
		}
	}
	return paid
}

// cloneItems is a copy of item columns (nil stays nil).
func cloneItems(xs []CostItemColumn) []CostItemColumn {
	if xs == nil {
		return nil
	}
	out := make([]CostItemColumn, len(xs))
	for i := range xs {
		c := &xs[i]
		out[i] = CostItemColumn{Name: c.Name, Amount: append([]float64(nil), c.Amount...)}
		for _, g := range c.segs[:c.nseg] { // the months read from a total: copied now
			copy(out[i].Amount[g.lo:g.hi], g.src[g.lo:g.hi])
		}
	}
	return out
}

// addItems adds src's item columns into dst's, by name: dst[t] += src[t]
// over the months both have; a column dst does not have is added at the
// end, n months long (n < 0: src's length). It returns dst.
func addItems(dst, src []CostItemColumn, n int) []CostItemColumn {
	for i := range src {
		s := &src[i]
		k := -1
		if i < len(dst) && dst[i].Name == s.Name { // the same line's items: in the same place
			k = i
		} else {
			for j := range dst {
				if dst[j].Name == s.Name {
					k = j
					break
				}
			}
		}
		if k < 0 {
			m := n
			if m < 0 {
				m = len(s.Amount)
			}
			dst = append(dst, CostItemColumn{Name: s.Name, Amount: make([]float64, m)})
			k = len(dst) - 1
		}
		dst[k].part = false // a policy's column with another's added (a GLWB pool's): any month
		d, a := dst[k].Amount, s.Amount
		if len(a) < len(d) {
			d = d[:len(a)]
		}
		a = a[:len(d)]
		lo, hi := 0, len(d)
		if s.part { // the months the policy may have written
			lo, hi = min(s.lo, len(d)), min(s.hi, len(d))
		}
		for _, g := range s.segs[:s.nseg] { // months read from a total (0 in a), in order
			gl, gh := max(g.lo, lo), min(g.hi, hi)
			if gl >= gh {
				continue
			}
			addRange(d[lo:gl], a[lo:gl])
			addRange(d[gl:gh], g.src[gl:gh])
			lo = gh
		}
		if lo < hi {
			addRange(d[lo:hi], a[lo:hi])
		}
	}
	return dst
}
