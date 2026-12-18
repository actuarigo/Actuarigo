package reserves

// PRODUCT: FDA and FIA with a GLWB rider (the CARVM and AG35 methods,
// us_stat_carvm.go and us_stat_ag35.go, through the extra streams hook,
// us_stat_carvm_streams.go).
// VALUATION BASIS: Legacy us_stat CARVM, AG33 integrated benefit streams:
// a guaranteed lifetime withdrawal benefit's income streams (AG 33 §2.C and
// §4, the guaranteed lifetime income benefit example).
// REGULATORY REGIME: US statutory; not vetted. These calculations have not been vetted. Do not rely on them for valuation reporting.
// The simplifications to review are below and in us_stat_carvm.go (and us_stat_ag35.go for an indexed contract).
//
// AG 33 values every pattern of elective benefits the contract guarantees
// and takes the greatest. A GLWB adds one family of streams: for each
// contract anniversary on the grid at which lifetime withdrawals may start
// (income_available), "start then, and take the guaranteed annual amount
// every year for life"; for a contract whose withdrawals have started, the
// one stream "keep taking it". On the contract's guarantees only:
//
//   - The benefit base and amount are the projection's own rider rules
//     (projection.GLWBGuarantee on the shared glwbBase, projection/glwb.go):
//     the guaranteed roll-up, the ratchet only to the guaranteed fund at each
//     anniversary, the withdrawal percentage at the attained age and years
//     waited. Each withdrawing or non-withdrawing pool maximizes its own
//     guaranteed benefits before the reserves are combined by lives.
//   - The fund is the guaranteed fund (the fund hook) from the start
//     anniversary, less each year's amount and the rider fee. The rider fee
//     is charged in the guaranteed fund in every stream of the contract,
//     surrender and annuitization included (fundCharge), each month on the
//     base the stream's rider has then.
//   - Two parts (AG 33 §4): the payments while the fund lasts are
//     withdrawals, valued at the contract's surrender rate (its plan type and
//     guarantee duration); the payments after the fund is exhausted are a
//     life annuity on the valuation mortality at the Plan A rate for the
//     years from issue to the first such payment.
//   - Death benefits along the stream: before the start as in the surrender
//     streams; after it the greater of the fund left at the end of the year
//     and the minimum cash value, which each payment reduces dollar for
//     dollar, until the fund is exhausted; then none (the rider pays none of
//     its own).
//
// Simplifications to review:
//   - The guaranteed amount is taken once a year, at each anniversary after
//     the start (the projection takes it monthly): in arrears, a partial
//     first or final interval its share of the year. An owner already
//     eligible at the valuation point may also start there.
//   - Past the last grid point (stream_horizon_years, or maturity) the
//     remaining payments are valued as a life annuity-immediate at the Plan
//     A rate, whatever fund is left then (on the change-in-fund basis each
//     deposit year's part converted and discounted at its own rate); no
//     maturity benefit is paid on an income stream.
//   - A roll-up on credited interest valued midyear: the in-force record
//     does not give the credit earned in the policy year before the
//     valuation date, so the first anniversary takes those months at the
//     declared rate of the guarantee period in progress (the floor for
//     months before it began) (rollUpCredit). The projection's own first
//     anniversary does not include them.
//   - On an indexed contract the stream's minimum cash value grows in
//     proportion to the minimum of the grid's floor path.
//   - At later valuation points the rider starts from the projected
//     month-end state, including each surviving pool's share and rider.
//   - The free withdrawal streams take the free amount as an excess
//     withdrawal, reducing the base they charge the fee on.
//   - Along the streams other than the income streams the fee and an
//     anniversary's ratchet read the fund after the month's credit (on an
//     indexed contract the floor fund at the start of the year).
//   - An indexed contract valued strategy by strategy takes each
//     strategy's share of the income and of the fee, the rider's base and
//     ratchet read on the whole contract. Where the fixed accounts are
//     valued beside the indexed ones, they take their share of the fee a
//     month, as of the policy fee.
//   - On an indexed contract the drawn-down fund grows in proportion to the
//     guaranteed (floor) fund of the grid; the fee is taken from the floor
//     fund and from the option distribution. A fee on the benefit base is
//     a fixed amount, while a fee on account value scales each outcome.
//   - Not valued (refused, records left out before projecting): an income
//     increase on credited interest, an indexed roll-up on credited
//     interest, or a record whose income rider is not one of the contract's
//     designs (glwbRecordRefusal). Joint lives are rejected where the rider
//     is read.

import (
	"errors"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// glwbStreams is the extra streams hook of a contract with a GLWB rider: its
// income streams and its fee in the guaranteed fund.
type glwbStreams struct {
	terms *assumptions.PolicyAccountValue
	// The record's rider at the valuation date (nil: the record holds no
	// design of the list), made on first use.
	rider *projection.GLWBGuarantee
	ready bool
	// Strategy values of a separate share of a mixed FIA cell.
	strategyValues []float64
	anchor         *projection.GLWBGuarantee
	err            error

	// The fee path of the valuation being valued (charge): the rider on the
	// account without (ra) and with (raw) free withdrawals, and the account
	// after the first month's credit and policy fee (to recover the declared
	// rate the fund rolls on).
	ck             int
	ra, raw        projection.GLWBGuarantee
	firstA         float64
	guaranteedRate float64 // the FDA declaration at this valuation point
	// stream is the income stream's rider while its fund rolls (nil: the
	// fee path), streamLast its fund at the start of the month.
	stream     *projection.GLWBGuarantee
	streamLast float64
	// share is the strategy's share of the contract an indexed contract
	// valued strategy by strategy values (partStreams installs only
	// positive shares; 0: the unscaled contract).
	share float64
}

// partStreams is hook h for a strategy valued on its own at share w of the
// contract (an indexed contract's strategies each on its own): a GLWB's
// streams and charge at that share; any other hook as it is.
func partStreams(h carvmStreams, w float64) carvmStreams {
	if g, ok := h.(*glwbStreams); ok {
		if w == 0 {
			return noExtraStreams{}
		}
		return &glwbPart{g: g, w: w}
	}
	return h
}

// glwbPart is a GLWB's streams for a strategy valued on its own.
type glwbPart struct {
	g *glwbStreams
	w float64
}

func (q *glwbPart) fundCharge(p *carvmPolicy) carvmFundCharge {
	if q.g.fundCharge(p) == nil {
		return nil
	}
	return q
}

func (q *glwbPart) charge(p *carvmPolicy, k, mm int, a, aw float64) (float64, float64) {
	q.g.share = q.w
	defer func() { q.g.share = 0 }()
	return q.g.charge(p, k, mm, a, aw)
}

func (q *glwbPart) chargeParts(p *carvmPolicy, k, mm int, a, aw float64) (fixedA, fixedW, rateA, rateW float64) {
	q.g.share = q.w
	defer func() { q.g.share = 0 }()
	return q.g.chargeParts(p, k, mm, a, aw)
}

func (q *glwbPart) extra(p *carvmPolicy, g *grid, k int) ([]carvmStream, error) {
	q.g.share = q.w
	defer func() { q.g.share = 0 }()
	return q.g.extra(p, g, k)
}

// whole is the share of the contract the funds the hook is given are (1:
// the whole contract).
func (s *glwbStreams) whole() float64 {
	if s.share > 0 {
		return s.share
	}
	return 1
}

// newGLWBStreams is a GLWB contract's extra streams hook, or the refusal of
// a rider the streams cannot value.
func newGLWBStreams(terms *assumptions.PolicyAccountValue) (carvmStreams, error) {
	designs := terms.AccountValue.ContractTerms.GLWBDesigns
	if terms.GLWB != nil {
		designs = append([]*assumptions.GLWB{terms.GLWB.GLWB}, designs...)
	}
	for _, d := range designs {
		if d.IncomeIncrease == assumptions.IncomeIncreaseCredited {
			return nil, refuse("CARVM reserve", "a GLWB rider whose income grows with credited interest",
				errors.New("CARVM: a GLWB rider with an income increase on credited interest is not valued"))
		}
	}
	return &glwbStreams{terms: terms, ck: -1}, nil
}

// checkIndexedGLWB refuses an indexed roll-up that depends on the index path.
func checkIndexedGLWB(fia *assumptions.PolicyFIA) error {
	designs := fia.ContractTerms.GLWBDesigns
	if fia.GLWB != nil {
		designs = append([]*assumptions.GLWB{fia.GLWB.GLWB}, designs...)
	}
	for _, d := range designs {
		if d.RollUp.Type == assumptions.RollUpCreditedInterest {
			return refuse("AG 35 CARVM reserve", "a GLWB rider whose roll-up follows indexed credits",
				errors.New("AG35: a GLWB roll-up on indexed credits depends on the index path"))
		}
	}
	return nil
}

// glwbRecordRefusal is err, or else the refusal of record mp's GLWB rider
// on contract terms the streams cannot value: a record whose income rider
// is not a design of the contract's. It
// reads the record and the contract only (RecordRefusal reads it before
// projecting; the streams' set-up, init, makes the same refusal).
func glwbRecordRefusal(mp *projection.ModelPoint, terms *assumptions.PolicyAccountValue, err error) error {
	if err != nil || terms == nil || terms.AccountValue == nil || !(terms.GLWB != nil || terms.HasGLWB()) {
		return err
	}
	if _, gerr := projection.NewGLWBGuarantee(mp, mp.Policy(), terms.GLWB, &terms.AccountValue.ContractTerms, "account_value"); gerr != nil {
		return refuse("CARVM reserve", "a GLWB rider that is not one of the contract's designs",
			errors.New("CARVM: the record's income rider is not one of the contract's GLWB designs"))
	}
	return nil
}

// WantsGLWBValuation opts into the GLWB rider's month-end state.
func (u *USStat) WantsGLWBValuation() bool {
	switch usStatMethods[u.product].(type) {
	case usStatCARVM, usStatIndexedCARVM:
		return true
	default:
		return false
	}
}
func (b *Basis) WantsGLWBValuation() bool {
	reader, ok := b.ReserveBasis.(interface{ WantsGLWBValuation() bool })
	return ok && reader.WantsGLWBValuation()
}

// init makes the record's rider at the valuation date, once.
func (s *glwbStreams) init(p *carvmPolicy) {
	if s.ready {
		return
	}
	s.ready = true
	if s.err = glwbRecordRefusal(p.mp, s.terms, nil); s.err != nil {
		return
	}
	s.rider, s.err = projection.NewGLWBGuarantee(p.mp, p.mp.Policy(), s.terms.GLWB, &s.terms.AccountValue.ContractTerms, "account_value")
}

// glwbPoint is the input to a complete CARVM valuation of one share.
type glwbPoint struct {
	av, mcv, cash float64
	// pool: cash is the projection's own cash value of a withdrawing
	// group's pool (its opening or month-end snapshot), with that pool's
	// market value adjustment, kept as it is.
	pool bool
}

// valueGLWB values each state separately, so that the two shares may elect
// different streams. The larger contribution supplies the binding detail.
func (p *carvmPolicy) valueGLWB(k int, point glwbPoint, value func(*carvmPolicy, glwbPoint) (carvmValue, error)) (carvmValue, error) {
	hook, ok := p.streamsHook().(*glwbStreams)
	if !ok {
		return value(p, point)
	}
	if t := k - p.mp.DurationMonths - 1; t >= 0 && len(p.glwb) > 0 {
		return p.valueProjectedGLWB(t, point, value)
	}
	// Only an explicit withdrawing pool (glwb_withdrawing_*) splits the
	// record: glwb_utilization_reached alone is the cell's history, every
	// policy on the record not yet withdrawing (as the projection reads it,
	// GLWB.starting).
	t := p.mp.AccountValue.GLWB
	if t.WithdrawalsStarted || t.Withdrawing == nil {
		return value(p, point)
	}
	hook.init(p)
	if hook.err != nil {
		return carvmValue{}, hook.err
	}
	if hook.rider == nil {
		return value(p, point)
	}
	notPoint, startedPoint := point, point
	u := t.Utilized
	var notValues, startedValues []float64
	if w := t.Withdrawing; w != nil && k == p.mp.DurationMonths {
		u = w.Policies / (p.mp.PolicyCount + w.Policies)
		notPoint.av, startedPoint.av = p.mp.AccountValue.Value, 0
		notValues, startedValues = p.mp.FIA.Values, w.Values
		for _, v := range startedValues {
			startedPoint.av += v
		}
		if w.MinimumCashValue != nil {
			startedPoint.mcv = *w.MinimumCashValue
		}
		notPoint.cash = p.cashValue(notPoint.av, notPoint.mcv, k)
		startedPoint.cash = p.cashValue(startedPoint.av, startedPoint.mcv, k)
		if len(p.glwb) > 1 {
			pointOf := func(x projection.GLWBValuationPoint) glwbPoint {
				return glwbPoint{av: x.AV, mcv: x.Minimum, cash: x.Cash, pool: true}
			}
			notPoint, startedPoint = pointOf(p.glwb[0].Opening), pointOf(p.glwb[1].Opening)
		}
	}
	var out carvmValue
	largest := math.Inf(-1)
	for _, share := range []struct {
		weight  float64
		point   glwbPoint
		values  []float64
		started bool
	}{{1 - u, notPoint, notValues, false}, {u, startedPoint, startedValues, true}} {
		if share.weight <= 0 {
			continue
		}
		mp := *p.mp
		gt := &mp.AccountValue.GLWB
		gt.Utilized, gt.Withdrawing, gt.WithdrawalsStarted = 0, nil, share.started
		if share.started && t.Withdrawing != nil {
			w := t.Withdrawing
			gt.BenefitBase, gt.RollUpBase, gt.GuaranteedAmount = &w.Base, w.RollUpBase, &w.Amount
		}
		if len(share.values) > 0 {
			mp.FIA.Values = share.values
		}
		if t.Withdrawing != nil && k == p.mp.DurationMonths {
			mp.AccountValue.Value = share.point.av
		}
		part := *p
		part.mp = &mp
		part.streams = &glwbStreams{terms: hook.terms, ck: -1, strategyValues: share.values}
		v, err := value(&part, share.point)
		if err != nil {
			return carvmValue{}, err
		}
		contribution := share.weight * v.reserve
		out.reserve += contribution
		if contribution > largest {
			largest, out.binding, out.years = contribution, v.binding, v.years
		}
	}
	return out, nil
}

// valueProjectedGLWB values the surviving pools separately and weights by
// lives at the month-end. A single pool uses the caller's fund inputs.
func (p *carvmPolicy) valueProjectedGLWB(t int, point glwbPoint, value func(*carvmPolicy, glwbPoint) (carvmValue, error)) (carvmValue, error) {
	var out carvmValue
	lives, largest := 0.0, math.Inf(-1)
	for _, pool := range p.glwb {
		x := &pool.End[t]
		if x.Lives <= 0 {
			continue
		}
		part := *p
		part.streams = &glwbStreams{ready: true, rider: &x.Rider, anchor: &x.Rider, ck: -1, strategyValues: x.Strategies}
		if len(p.glwb) == 1 {
			return value(&part, point)
		}
		v, err := value(&part, glwbPoint{av: x.AV, mcv: x.Minimum, cash: x.Cash, pool: true})
		if err != nil {
			return carvmValue{}, err
		}
		contribution := x.Lives * v.reserve
		out.reserve += contribution
		lives += x.Lives
		if contribution > largest {
			largest, out.binding, out.years = contribution, v.binding, v.years
		}
	}
	if lives > 0 {
		out.reserve /= lives
	}
	return out, nil
}

// indexed reports whether the policy is an indexed contract's (its grid
// is the indexed fund's, which takes no charge of this hook).
func indexed(p *carvmPolicy) bool { return len(p.mp.FIA.Strategies) > 0 }

// riderAt is the record's rider at a valuation k policy months after issue:
// the record's, through the anniversaries before k on the guaranteed
// roll-up, with no ratchet.
func (s *glwbStreams) riderAt(p *carvmPolicy, k int) projection.GLWBGuarantee {
	if s.anchor != nil {
		return *s.anchor
	}
	r := *s.rider
	for m := p.mp.DurationMonths; m < k; m++ {
		r.Anniversary(m, 0, 0)
	}
	return r
}

func (s *glwbStreams) fundCharge(p *carvmPolicy) carvmFundCharge {
	s.init(p)
	if s.rider == nil {
		return nil
	}
	return s
}

// rollUpCredit is the guaranteed growth to anniversary m earned after k,
// and on the first anniversary after the valuation date the growth earned
// in its policy year before that date. The record does not carry that
// growth (nor the projection's rider, which starts at the valuation date):
// it is taken at the declared rate for the months in the guarantee period
// in progress at k, at the floor for earlier months.
func (s *glwbStreams) rollUpCredit(p *carvmPolicy, k, m int, av float64) float64 {
	if !(av > 0) || m <= k || s.rider.Terms().RollUp.Type != assumptions.RollUpCreditedInterest {
		return 0
	}
	end, declared, floor := guaranteedGrowth(p, k, s.guaranteedRate)
	from := max(k, m-12)
	declaredMonths := max(0, min(m, end)-from)
	growth := math.Pow(declared, float64(declaredMonths)) * math.Pow(floor, float64(m-from-declaredMonths))
	if before, d := max(m-12, 0), p.mp.DurationMonths; before < d {
		periodStart := k // no guarantee period: the floor only
		if p.guaranteeMonths > 0 {
			periodStart = k / p.guaranteeMonths * p.guaranteeMonths
		}
		declaredMonths := max(0, d-max(before, periodStart))
		growth *= math.Pow(declared, float64(declaredMonths)) * math.Pow(floor, float64(d-before-declaredMonths))
	}
	return growth - 1
}

// charge is the rider's fee in policy month mm of a valuation k: on an income
// stream's own rider while its fund rolls, else on the fee path's.
func (s *glwbStreams) charge(p *carvmPolicy, k, mm int, a, aw float64) (float64, float64) {
	if r := s.stream; r != nil {
		c := r.Fee(mm, s.streamLast/s.whole()) * s.whole()
		s.streamLast = a - c
		return c, c
	}
	ref, refW := s.advanceFeePath(p, k, mm, a, aw)
	w := s.whole()
	return s.ra.Fee(mm, ref) * w, s.raw.Fee(mm, refW) * w
}

// chargeParts advances the same rider state and gives the fixed amounts and
// proportional rates separately. The rate applies to the entire distribution
// of account values even when its deterministic floor is zero.
func (s *glwbStreams) chargeParts(p *carvmPolicy, k, mm int, a, aw float64) (fixedA, fixedW, rateA, rateW float64) {
	if !s.rider.Terms().FeeOnAV || s.stream != nil {
		fixedA, fixedW = s.charge(p, k, mm, a, aw)
		return fixedA, fixedW, 0, 0
	}
	s.advanceFeePath(p, k, mm, a, aw)
	return 0, 0, s.ra.Fee(mm, 1), s.raw.Fee(mm, 1)
}

// advanceFeePath puts each rider at the point where its fee is charged.
// The income stream rolls its own rider separately in charge.
func (s *glwbStreams) advanceFeePath(p *carvmPolicy, k, mm int, a, aw float64) (float64, float64) {
	if mm == k || s.ck != k {
		s.ck, s.ra = k, s.riderAt(p, k)
		s.raw = s.ra
		s.firstA = a
	}
	// The fund the month's fee and an anniversary's ratchet read: the
	// account after the month's credit (before its policy fee); on the free
	// withdrawal path, before the anniversary's free withdrawal.
	w := s.whole()
	ref, refW := (a+p.fee/12)/w, (aw+p.fee/12)/w // the whole contract's
	if mm%12 == 0 {
		s.ra.Anniversary(mm, s.rollUpCredit(p, k, mm, ref), max(ref, 0))
		if mm > k && p.pwShare > 0 && p.pwShare < 1 && mm != p.maturityMonths { // the grid's free withdrawal, an excess
			before := max(refW, 0) / (1 - p.pwShare)
			s.raw.Anniversary(mm, s.rollUpCredit(p, k, mm, before), before)
			s.raw.Excess(before, p.pwShare*before)
		} else {
			s.raw.Anniversary(mm, s.rollUpCredit(p, k, mm, refW), max(refW, 0))
		}
	}
	return ref, refW
}

// declared is the declared rate of the guarantee period in progress a
// valuation's fund rolls on, recovered from the fee path's first month:
// the fund's own roll (carvmFund.grow) then rolls an income stream's fund.
func (s *glwbStreams) declared(p *carvmPolicy, g *grid) float64 {
	if p.guaranteeMonths == 0 || !(g.av[0] > 0) {
		return p.floor // the floor only (or no fund to roll)
	}
	gr := (s.firstA + p.fee/12) / g.av[0]
	return math.Pow(gr, 12) - 1
}

func (s *glwbStreams) extra(p *carvmPolicy, g *grid, k int) ([]carvmStream, error) {
	s.init(p)
	if s.err != nil {
		return nil, s.err
	}
	if s.rider == nil || g.n < 2 {
		return nil, nil
	}
	declared := 0.0
	if !indexed(p) {
		if p.streamsHook().fundCharge(p) != nil && s.ck != k {
			return nil, errors.New("CARVM GLWB: the fund did not take the rider's fee")
		}
		if s.rider.Terms().RollUp.Type == assumptions.RollUpCreditedInterest {
			declared = s.guaranteedRate
		} else {
			declared = s.declared(p, g)
		}
	}
	w := s.whole()
	r := s.riderAt(p, k)
	r.Anniversary(k, 0, g.av[0]/w)
	if r.Withdrawing() {
		e, err := s.income(p, g, k, 0, r, declared)
		if err != nil {
			return nil, err
		}
		return []carvmStream{e}, nil
	}
	var out []carvmStream
	if k != p.maturityMonths && r.IncomeAvailable(k) { // an owner already eligible may start now
		rs := r
		rs.Start(k)
		e, err := s.income(p, g, k, 0, rs, declared)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	for j := 1; j < g.n-1; j++ {
		m := g.month(k, j)
		if !r.Anniversary(m, s.rollUpCredit(p, k, m, g.av[j]), g.av[j]/w) || m == p.maturityMonths || !r.IncomeAvailable(m) {
			continue
		}
		rs := r
		rs.Start(m)
		e, err := s.income(p, g, k, j, rs, declared)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// income is the stream "take the guaranteed amount every year for life" with
// withdrawals started at grid point j0 (rider r, after its start), on grid g
// of a valuation k.
func (s *glwbStreams) income(p *carvmPolicy, g *grid, k, j0 int, r projection.GLWBGuarantee, declared float64) (carvmStream, error) {
	w, life, db := make([]float64, g.n), make([]float64, g.n), make([]float64, g.n)
	copy(db[1:j0+1], g.db[1:j0+1])
	lifeYear := -1
	f, m := 0.0, 0.0 // the fund and the minimum cash value
	var minimum *projection.MinimumForward
	if !indexed(p) {
		minimum = p.mcv.ForValuation(k, p.ratesHook().minimumRate(p))
	}
	for j := j0 + 1; j < g.n; j++ {
		from, to := g.month(k, j-1), g.month(k, j)
		switch {
		case j == j0+1:
			// The same fund, minimum and base as the stream not withdrawing,
			// to the first payment.
			f, m = g.av[j], g.m[j]
		case indexed(p):
			if g.av[j-1] > 0 {
				f *= g.av[j] / g.av[j-1]
			} else {
				f = 0
			}
			if g.m[j-1] > 0 {
				m *= g.m[j] / g.m[j-1]
			}
		default:
			s.stream, s.streamLast = &r, f
			f, _ = p.fundHook().grow(p, k, declared, from, to, f, f)
			s.stream = nil
			if minimum != nil && m > 0 {
				for mm := from; mm < to; mm++ {
					m = minimum.Month(m, mm, 0)
				}
			}
		}
		f = max(f, 0)
		db[j] = max(f, m)
		pay := r.Amount() * s.whole() * (g.yrs[j] - g.yrs[j-1]) // the interval's share of the year (the strategy's share of it)
		wd := min(pay, f)
		w[j], life[j] = wd, pay-wd
		f -= wd
		m = max(m-wd, 0) // dollar for dollar
		if !(f > 0) {
			m = 0 // exhausted: no cash value, and the minimum stops (projection/glwb.go)
		}
		if life[j] > 0 && lifeYear < 0 {
			lifeYear = to / 12
		}
		r.Anniversary(to, s.rollUpCredit(p, k, to, f), f/s.whole())
	}
	// The payments past the last point: a life annuity-immediate from there,
	// converted at each deposit year's rate (partDiscount).
	last := g.n - 1
	var tail carvmStreamPart
	if y := g.month(k, last) / 12; y < len(p.q) && g.p[last] > 0 {
		if lifeYear < 0 {
			lifeYear = y + 1
		}
		pay := make([]float64, g.n)
		pay[last] = r.Amount() * s.whole()
		tail = carvmStreamPart{pay: pay, planA: true, electionYear: lifeYear, tail: p.q[y:]}
	}
	parts := []carvmStreamPart{{pay: w}}
	if lifeYear >= 0 {
		parts = append(parts, carvmStreamPart{pay: life, planA: true, electionYear: lifeYear})
	}
	if tail.pay != nil {
		parts = append(parts, tail)
	}
	return carvmStream{binding: projection.CARVMIncome, t: j0, db: db, parts: parts}, nil
}
