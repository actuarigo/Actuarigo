package reserves

// PRODUCT: FDA and FIA (the CARVM and AG35 methods, us_stat_carvm.go and
// us_stat_ag35.go).
// VALUATION BASIS: Legacy us_stat CARVM, AG33 integrated benefit streams, and
// AG35 CARVM-UMV: the guaranteed fund hook.
// REGULATORY REGIME: US statutory; not vetted. These calculations have not been vetted. Do not rely on them for valuation reporting.
// The simplifications to review are listed in us_stat_carvm.go and
// us_stat_ag35.go.
//
// The guaranteed fund is the fund the streams start from at each grid point.
// For a fixed deferred annuity (carvmFund): the account on the declared
// rate to the current guarantee's end, then the contractual floor, less the
// monthly policy fee, never below zero. For an indexed annuity
// (carvmIndexedFund): the held strategies' floor path plus the accumulated
// option value of the indexed credit above it (AG35 CARVM-UMV). One held
// strategy is heldStrategyFund; several are us_stat_ag35_strategies.go's
// (exact for fixed accounts and strategies on one index and one term,
// otherwise each strategy on its own and added). A strategy on specified
// term returns is refused here.

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// carvmFund is the guaranteed fund hook of a fixed deferred annuity's CARVM
// set-up.
type carvmFund interface {
	// grow rolls the account without (a) and with (aw) withdrawals per
	// policy from policy month from to policy month to after issue, on the
	// guaranteed rates of a valuation k policy months after issue whose
	// guarantee period in progress declares declared.
	grow(p *carvmPolicy, k int, declared float64, from, to int, a, aw float64) (float64, float64)
}

// carvmFundBand is a band's guaranteed fund options (none today).
type carvmFundBand struct{}

// carvmFundOptionKeys are the band options the guaranteed fund hook reads
// (none today); they are accepted among the fda band's options.
var carvmFundOptionKeys []string

// parseCARVMFundBand reads the guaranteed fund options of a band's options
// at key.
func parseCARVMFundBand(string, map[string]any) (carvmFundBand, []error) {
	return carvmFundBand{}, nil
}

// newCARVMFund is a fixed deferred annuity's guaranteed fund hook.
func newCARVMFund(*carvmPolicy) (carvmFund, error) {
	return guaranteedFund{}, nil
}

// carvmFundCharge is a guaranteed charge the fund takes beyond the policy
// fee (a rider's fee), supplied by the extra streams hook
// (carvmStreams.fundCharge), so that it is taken in every stream of the
// contract.
type carvmFundCharge interface {
	// charge is the charge per policy taken at the end of policy month mm,
	// after that month's credit and policy fee, from the account without
	// (a) and with (aw) withdrawals, for a valuation k policy months after
	// issue. The fund is floored at zero only at grid points.
	charge(p *carvmPolicy, k, mm int, a, aw float64) (ca, caw float64)
}

// guaranteedFund is today's fixed deferred fund: the declared rate to the
// end of the guarantee period in progress, then the floor, less a twelfth
// of the policy fee and any charge of the streams hook (none today) at each
// month-end, floored at zero at each grid point.
type guaranteedFund struct{}

func guaranteedGrowth(p *carvmPolicy, k int, declared float64) (periodEnd int, declaredGrowth, floorGrowth float64) {
	periodEnd = k
	if p.guaranteeMonths > 0 {
		periodEnd = (k/p.guaranteeMonths + 1) * p.guaranteeMonths
	}
	return periodEnd, math.Pow(1+declared, 1.0/12), math.Pow(1+p.floor, 1.0/12)
}

func (guaranteedFund) grow(p *carvmPolicy, k int, declared float64, from, to int, a, aw float64) (float64, float64) {
	periodEnd, gD, gF := guaranteedGrowth(p, k, declared)
	charge := p.streamsHook().fundCharge(p)
	for mm := from; mm < to; mm++ {
		gr := gF
		if mm < periodEnd {
			gr = gD
		}
		a, aw = a*gr-p.fee/12, aw*gr-p.fee/12
		if charge != nil {
			ca, caw := charge.charge(p, k, mm, a, aw)
			a, aw = a-ca, aw-caw
		}
	}
	return max(a, 0), max(aw, 0)
}

// fundHook is the policy's guaranteed fund hook (today's when unset).
func (p *carvmPolicy) fundHook() carvmFund {
	if p.fund == nil {
		return guaranteedFund{}
	}
	return p.fund
}

// carvmIndexedFund is the guaranteed fund hook of an indexed annuity's
// AG35 set-up: the strategies it holds and their state, from the
// projection.
type carvmIndexedFund interface {
	// guaranteeMonths is the current guarantee duration the CARVM set-up
	// takes for the contract (its surrender rate's guarantee duration).
	guaranteeMonths() int
	// value is the reserve per policy at the policy's projection point t
	// (0: the valuation date; t > 0: the end of projection month t − 1),
	// on account value av, minimum cash value mcv and cash value cash per
	// policy then. It values the fund's grid through p.indexedResult.
	value(p *carvmPolicy, t int, av, mcv, cash float64) (carvmValue, error)
}

// newCARVMIndexedFund is an indexed annuity's guaranteed fund hook on its
// projection sum and cf and its policy basis pb (its band's AG35 pricing,
// band.ag35, and fund options, band.carvm.fundBand; a contract with several
// strategies records its case there, strategiesCase), or the refusal of a
// contract it cannot value.
func newCARVMIndexedFund(sum *projection.Summary, cf *projection.CashFlows, pb *usStatPolicyBasis) (carvmIndexedFund, error) {
	pricing := pb.band.ag35
	if fee := sum.Deferred.FIA.RiderFee; fee != 0 && pricing != nil {
		resolved := *pricing
		resolved.accountValueFee = fee
		pricing = &resolved
	}
	held, err := carvmIndexedHeld(&sum.ModelPoint, sum.Deferred.FIA)
	if err != nil {
		return nil, err
	}
	if len(held) != len(cf.FIA.Strategies) {
		return nil, errors.New("AG35: the projection's strategies are not the record's")
	}
	for _, s := range held {
		if indexedAggregate(s) {
			pb.indexedAggregate = "; next term option valued, later terms use expected credit"
			break
		}
	}
	if len(held) > 1 {
		f := newStrategiesFund(held, sum, cf, pricing)
		pb.strategies.record(&sum.ModelPoint, f.exact)
		return f, nil
	}
	return &heldStrategyFund{s: held[0], sum: sum, cf: cf, pricing: pricing}, nil
}

// carvmIndexedHeld is the strategies an indexed contract (record mp, its
// contract fia) holds, in the record's order, or the refusal of a contract
// the indexed fund cannot value: a strategy on specified term returns.
// It reads the record and the
// contract only (RecordRefusal reads it before projecting).
func carvmIndexedHeld(mp *projection.ModelPoint, fia *assumptions.PolicyFIA) ([]*assumptions.PolicyFIAStrategy, error) {
	if len(mp.FIA.Strategies) == 0 {
		return nil, errors.New("AG35: held strategy is missing")
	}
	held := make([]*assumptions.PolicyFIAStrategy, len(mp.FIA.Strategies))
	for i, name := range mp.FIA.Strategies {
		s, ok := fia.Strategy(name)
		if !ok {
			return nil, errors.New("AG35: held strategy is missing")
		}
		if s.CreditsBudget() {
			return nil, refuse("AG 35 CARVM reserve", "a strategy crediting its option budget", fmt.Errorf("AG35: strategy %s credits its option budget, and a strategy crediting its option budget is not valued on the AG 35 CARVM basis", s.Name))
		}
		if s.Method.ReadsIndex() && s.IndexSpecified() {
			return nil, refuse("AG 35 CARVM reserve", "a strategy on specified term returns", errors.New("AG35 automatic pricing requires monthly index history (named index or fixed_growth), not specified term returns"))
		}

		held[i] = s
	}
	if err := checkIndexedGLWB(fia); err != nil {
		return nil, err
	}
	return held, nil
}

// heldStrategyFund is today's indexed fund: one held strategy.
type heldStrategyFund struct {
	s       *assumptions.PolicyFIAStrategy
	sum     *projection.Summary
	cf      *projection.CashFlows
	pricing *ag35Pricing
}

func (f *heldStrategyFund) guaranteeMonths() int { return f.s.TermMonths }

func (f *heldStrategyFund) value(p *carvmPolicy, t int, av, mcv, cash float64) (carvmValue, error) {
	it, progress, current, err := strategyState(f.sum, f.cf, 0, f.s, t)
	if err != nil {
		return carvmValue{}, err
	}
	return p.indexedStreams(f.sum.ModelPoint.DurationMonths+t, av, mcv, cash, f.s, it, progress, current, f.pricing)
}

// ag35Term adds conditional average observations to the strategy's reset
// clock only for an indexed reserve.
type ag35Term struct {
	projection.IndexTerms
	average projection.IndexAverageProgress
}

// strategyState is held strategy i's (s, of the contract projected as sum
// and cf) state at the policy's projection point t: its term clock, the
// index return of the term in progress, and the declared parameter of that
// term (nil: the contract's).
func strategyState(sum *projection.Summary, cf *projection.CashFlows, i int, s *assumptions.PolicyFIAStrategy, t int) (ag35Term, float64, *float64, error) {
	d := sum.Deferred
	start, n := sum.ModelPoint.DurationMonths, len(cf.Reserves)
	k := start + t
	current := (*float64)(nil)
	it := ag35Term{IndexTerms: projection.IndexTerms{Months: s.TermMonths}}
	if s.Method.Indexed() {
		if i >= len(d.IndexTerms) {
			return it, 0, nil, errors.New("AG35: no strategy term state")
		}
		it.IndexTerms = d.IndexTerms[i]
	}
	termStart := k
	if s.Method.Indexed() {
		termStart = k - ((k-it.Start)%it.Months+it.Months)%it.Months
	}
	if termStart <= start {
		if len(sum.ModelPoint.FIA.CurrentRates) > 0 {
			current = sum.ModelPoint.FIA.CurrentRates[i]
		}
	}
	if current == nil && s.Renewal != nil && termStart >= start && termStart-start < n {
		sf := cf.FIA.Strategies[i]
		if sf.Renewal != nil && sf.Renewal.SolvedBase[termStart-start] > 0 {
			x := sf.Renewal.SolvedRate[termStart-start]
			current = &x
		}
	}
	if s.Renewal != nil && termStart < k && current == nil {
		return it, 0, nil, errors.New("AG35 in-progress renewal term requires strategy_current_rates for its declared parameter; the guaranteed renewal value cannot substitute for it")
	}
	if s.Method == assumptions.FIAFixed {
		x := cf.FIA.Strategies[i].CreditedRate[min(t, n-1)]
		current = &x
	}
	progress := 0.0
	if s.IndexMeasure == assumptions.MeasureMonthlyAverage && k != termStart {
		if d.IndexAverageProgress == nil {
			return it, 0, nil, errors.New("AG35: no observed levels for the monthly average")
		}
		var err error
		it.average, err = d.IndexAverageProgress(i, t)
		if err != nil {
			return it, 0, nil, err
		}
	} else if s.Method.ReadsIndex() && k != termStart {
		if d.IndexProgress == nil {
			return it, 0, nil, errors.New("AG35: no current index state")
		}
		var err error
		progress, err = d.IndexProgress(i, t)
		if err != nil {
			return it, 0, nil, err
		}
	}
	return it, progress, current, nil
}

// indexedValue is the reserve per policy k policy months after issue on one
// held strategy s (indexedGrid's inputs).
func (p *carvmPolicy) indexedValue(k int, av, mcv, cash float64, s *assumptions.PolicyFIAStrategy, it projection.IndexTerms, progress float64, current *float64, pricing *ag35Pricing) (carvmValue, error) {
	v, err := p.indexedStreams(k, av, mcv, cash, s, ag35Term{IndexTerms: it}, progress, current, pricing)
	if err != nil {
		return carvmValue{}, err
	}
	return p.valuationAnnuitization(k, av, v)
}

// indexedValueWith is indexedValue on lead strategy s and the contract's
// other accounts parts valued with it (nil: s is the only one).
func (p *carvmPolicy) indexedValueWith(k int, av, mcv, cash float64, s *assumptions.PolicyFIAStrategy, it ag35Term, progress float64, current *float64, pricing *ag35Pricing, parts *strategyParts) (carvmValue, error) {
	g, err := p.indexedGrid(k, av, mcv, cash, s, it, progress, current, pricing, parts)
	if err != nil {
		return carvmValue{}, err
	}
	return p.indexedResult(k, av, &g)
}

// indexedChargeParts separates a rider's fixed and account-value fees.
type indexedChargeParts interface {
	chargeParts(p *carvmPolicy, k, mm int, a, aw float64) (fixedA, fixedW, rateA, rateW float64)
}

// indexedFees is the affine account transformation around a credit. Scaling
// the principal and the pre-credit cost by the last month's proportional
// factor leaves the existing account calls and integration unchanged.
type indexedFees struct {
	scale, before, after float64
}

func (f *indexedFees) month(fixed, rate float64, last bool) {
	retain := 1 - rate
	f.scale *= retain
	f.before *= retain
	if last {
		f.after = fixed
	} else {
		f.before += fixed
	}
}

func (f indexedFees) fund(a, credit float64) float64 {
	return max(max(a*f.scale-f.before, 0)*(1+credit)-f.after, 0)
}

// upper is the greatest account value the current transformation could pay.
// When all accounts are exhausted the minimum cannot be reduced by a future
// free withdrawal, so that minimum remains part of the guaranteed floor.
func (f indexedFees) upper(a float64, t *ag35Transition) float64 {
	if a <= 0 || f.scale == 0 || a*f.scale <= f.before {
		return 0
	}
	credit := 0.0
	if t != nil {
		credit = t.most
		if t.meanOnly || len(t.outcomes) == 1 {
			credit = t.mean
		}
	}
	if credit <= -1 {
		return 0
	}
	return f.fund(a, credit)
}

// indexedGrid is the held strategy's guaranteed benefits at the valuation
// point and each later contract anniversary, k policy months after issue, on
// account value av, minimum cash value mcv and cash value cash per policy:
// the floor path, plus the option value of the indexed credit above it
// accumulated at each benefit's valuation rate (the valuation rates hook's
// updatedValue and updatedAnnuitization). it is the strategy's term
// state, progress the index return of the term in progress, current its
// declared parameter. parts are the contract's other accounts valued with
// s (nil: none): further strategies on s's index and term, in one combined
// credit, and fixed accounts, whose known values lower the strike the
// indexed accounts' option must clear.
func (p *carvmPolicy) indexedGrid(k int, av, mcv, cash float64, s *assumptions.PolicyFIAStrategy, it ag35Term, progress float64, current *float64, pricing *ag35Pricing, parts *strategyParts) (grid, error) {
	rates := p.ratesHook()
	minimum := p.mcv.ForValuation(k, rates.minimumRate(p))
	if pricing == nil {
		return grid{}, errors.New("AG35: missing pricing assumptions")
	}
	// A rider's charge (the extra streams hook's) is read month by month on
	// the contract's fund at the start of the year, and taken as the policy
	// fee is: off the indexed floor fund and the option distribution as
	// fixed amounts (riderBefore, riderAfter: the months before the year's
	// last, and its last), the fixed accounts their share a month.
	charge := p.streamsHook().fundCharge(p)
	proportionalCharge, _ := charge.(indexedChargeParts)
	h := p.band.horizonYears
	if p.maturityMonths > 0 { // to mandatory maturity, past the horizon when it is later
		h = max(p.maturityMonths/12-k/12, 0)
	}
	g := grid{n: h + 1}
	g.alloc()
	g.cv[0] = cash
	g.p[0] = 1
	g.av[0], g.avw[0], g.m[0] = av, av, mcv
	// The indexed accounts' value and fee (the whole contract's with no
	// fixed accounts) and the fixed accounts (fixedAccounts).
	avI, feeI := av, p.fee
	var fixed *fixedAccounts
	if parts != nil && len(parts.fixed) > 0 {
		fixed = parts.newFixedAccounts(av, p.fee, h)
		avI, feeI = av-fixed.total, p.fee*(1-fixed.share)
	}
	// Project each deterministic minimum once at the contract anniversary
	// grid. No voluntary experience or future premiums enter these streams.
	// a and aw are the indexed accounts' (the only account's for one
	// strategy), f and fw the fixed accounts'.
	type state struct{ a, m, aw, mw, f, fw float64 }
	initial := state{avI, mcv, avI, mcv, 0, 0}
	floors := make([]state, h+1)
	floors[0] = initial
	baseCV, baseDB, baseAnn, freeCV, freeDB, freeAnn, freeW := make([]float64, h+1), make([]float64, h+1), make([]float64, h+1), make([]float64, h+1), make([]float64, h+1), make([]float64, h+1), make([]float64, h+1)
	annRate, ratio := make([]float64, h+1), make([]float64, h+1)
	var riderBefore, riderAfter []float64
	if charge != nil {
		riderBefore, riderAfter = make([]float64, h+1), make([]float64, h+1)
	}
	var fees, feesW []indexedFees
	if pricing.accountValueFee != 0 || proportionalCharge != nil {
		fees, feesW = make([]indexedFees, h+1), make([]indexedFees, h+1)
	}
	// The indexed strategies' mix on the floor path: the lowest index
	// return credits each strategy its own floor, so their shares drift.
	var floorMix []float64
	if parts != nil {
		floorMix = slices.Clone(parts.weights)
	}
	indexedShare := 1.0 // the indexed accounts' share of the rider's charge, as of the policy fee
	if fixed != nil {
		indexedShare = 1 - fixed.share
	}
	advanceFloor := func(st state, j int) state {
		end := (k/12 + j) * 12
		prev := k
		if j > 1 {
			prev = end - 12
		}
		months := end - prev
		termStart := prev
		credit := 0.0
		if s.Method.Indexed() {
			termStart = prev - ((prev-it.Start)%s.TermMonths+s.TermMonths)%s.TermMonths
			if (end-it.Start)%s.TermMonths == 0 {
				r := -1.0
				override := (*float64)(nil)
				if termStart <= k {
					override = current
				}
				credit = indexedCredit(s, max(termStart, 0)/12+1, r, override)
				if parts != nil {
					credit = parts.floorCredit(floorMix, credit, max(termStart, 0)/12+1, r, termStart <= k)
				}
			}
		}
		var rb, ra, rbw, raw float64
		var ratesA, ratesW [12]float64
		feeA, feeW := indexedFees{scale: 1}, indexedFees{scale: 1}
		activeFee := false
		if charge != nil || pricing.accountValueFee != 0 {
			for mm := prev; mm < end; mm++ {
				var ca, caw, fA, fW float64
				if proportionalCharge != nil {
					ca, caw, fA, fW = proportionalCharge.chargeParts(p, k, mm, st.a+st.f, st.aw+st.fw)
				} else if charge != nil {
					ca, caw = charge.charge(p, k, mm, st.a+st.f, st.aw+st.fw)
				}
				fA += pricing.accountValueFee / 12
				fW += pricing.accountValueFee / 12
				ratesA[mm-prev], ratesW[mm-prev] = fA, fW
				activeFee = activeFee || fA != 0 || fW != 0
				last := mm == end-1 && s.Method.Indexed() && (end-it.Start)%s.TermMonths == 0
				feeA.month(feeI/12+ca*indexedShare, fA, last)
				feeW.month(feeI/12+caw*indexedShare, fW, last)
				if mm < end-1 {
					rb, rbw = rb+ca, rbw+caw
				} else {
					ra, raw = ra+ca, raw+caw
				}
			}
			if charge != nil {
				riderBefore[j], riderAfter[j] = rb*indexedShare, ra*indexedShare
			}
		}
		// The rider's charge a year (12 a month), for the accounts that
		// take a fee a month.
		riderAnnual := (rb + ra) * 12 / float64(months)
		if activeFee && s.Method.Indexed() {
			fees[j], feesW[j] = feeA, feeW
			st.a, st.aw = feeA.fund(st.a, credit), feeW.fund(st.aw, credit)
		} else if s.Method.Indexed() {
			fee := feeI / 12
			before := float64(months-1) * fee
			st.a = max(max(st.a-before-rb*indexedShare, 0)*(1+credit)-fee-ra*indexedShare, 0)
			st.aw = max(max(st.aw-before-rbw*indexedShare, 0)*(1+credit)-fee-raw*indexedShare, 0)
		} else {
			// Fixed strategies are deterministic; retain their monthly
			// compounding and fee timing exactly.
			st.a, st.aw = fixedRoll(s, current, k, prev, end, p.fee+riderAnnual*indexedShare, st.a, st.aw, ratesA[:], ratesW[:])
		}
		if fixed != nil {
			st.f, st.fw = fixed.roll(k, prev, end, j, riderAnnual, ratesA[:], ratesW[:])
		}
		if p.mcv != nil {
			// Indexed withdrawal minima are completed with the option
			// distribution, which determines whether any account remains.
			fixedWithdrawals := p.pwShare > 0 && !s.Method.ReadsIndex()
			if j > 1 && fixedWithdrawals && g.avw[j-1] > 0 {
				st.mw *= 1 - p.pwShare
			}
			for mm := prev; mm < end; mm++ {
				st.m = minimum.Month(st.m, mm, 0)
				if fixedWithdrawals {
					st.mw = minimum.Month(st.mw, mm, 0)
				} else {
					st.mw = st.m
				}
			}
		}
		return st
	}
	for j := 1; j <= h; j++ {
		end := (k/12 + j) * 12
		g.yrs[j] = float64(end-k) / 12
		q := p.qAt(end/12 - 1)
		if j == 1 && k%12 != 0 {
			q = 1 - math.Pow(1-q, float64(12-k%12)/12)
		}
		g.q[j] = q
		g.p[j] = g.p[j-1] * (1 - q)
		st := advanceFloor(floors[j-1], j)
		floors[j] = st
		g.cv[j] = p.gridCashValue(st.a+st.f, st.m, end)
		g.db[j], g.m[j] = max(st.a+st.f, st.m), st.m
		g.av[j] = st.a + st.f
		g.cvw[j] = p.gridCashValue(st.aw+st.fw, st.mw, end)
		g.dbw[j] = max(st.aw+st.fw, st.mw)
		g.avw[j] = st.aw + st.fw
		g.w[j] = p.pwShare * (st.aw + st.fw)
		floors[j].aw -= p.pwShare * st.aw

		if fixed != nil {
			fixed.withdraw(j, p.pwShare)
		}
		if p.purchase != nil && g.p[j] > 0 && end/12 < len(p.q) {
			var err error
			annRate[j], ratio[j], err = p.annuitization(end / 12)
			if err != nil {
				return grid{}, err
			}
		}
	}

	// Fixed and specified-credit guarantees are deterministic: their actual
	// benefit equals the floor path, so every indexed option is zero.
	if s.Method.ReadsIndex() {
		gridPoints, cells := pricing.gridPoints, pricing.integrationPoints
		if gridPoints == 0 {
			gridPoints = 64
		}
		if cells == 0 {
			cells = 32
		}
		base := newAG35Distribution(avI, gridPoints, cells)
		base.mix = parts.newMix()
		var free *ag35Distribution
		if p.pwShare > 0 {
			free = newAG35Distribution(avI, gridPoints, cells)
			free.mix = parts.newMix()
			if p.mcv != nil {
				free.minimum = &ag35MinimumPoints{points: []float64{mcv}}
			}
		}
		var combined []projection.IndexCreditOption
		if parts != nil {
			combined = make([]projection.IndexCreditOption, 1+len(parts.with))
		}
		// The distributions can retain the first transition for closed-form
		// calls. Later terms need only the previous transition for reuse and
		// the current one, so alternate the other two slots.
		var transitions [3]ag35Transition
		var previous *ag35Transition
		next := 1
		freeMinimum, freeUpper := mcv, avI
		for j := 1; j <= h; j++ {
			end := (k/12 + j) * 12
			prev := k
			if j > 1 {
				prev = end - 12
			}
			months := end - prev
			var tr *ag35Transition
			if (end-it.Start)%s.TermMonths == 0 {
				termStart := end - s.TermMonths
				from := termStart
				spot := 1.0
				override := (*float64)(nil)
				if termStart <= k {
					from = k
					spot = 1 + progress
					override = current
				}
				py := max(termStart, 0)/12 + 1
				o := indexedCreditOption(s, py, float64(end-from)/12, spot, override, pricing.market())
				if previous == nil {
					tr = &transitions[0]
				} else {
					tr = &transitions[next]
					next = 3 - next
				}
				if indexedAggregate(s) {
					setIndexedAggregate(&o, s, py, end-from, progress, override, it.average, termStart <= k)
					var err error
					*tr, err = newAG35AggregateTransition(o, cells, termStart > k)
					if err != nil {
						return grid{}, fmt.Errorf("AG35 at duration %d: %w", end, err)
					}
				} else if parts != nil {
					parts.options(combined, o, max(termStart, 0)/12+1, float64(end-from)/12, spot, termStart <= k, pricing.market())
					if previous != nil && previous.combined != nil && sameAG35Options(previous.combined.options, combined) {
						*tr = *previous
					} else {
						var err error
						if *tr, err = parts.transition(combined, cells); err != nil {
							return grid{}, fmt.Errorf("AG35 at duration %d: %w", end, err)
						}
					}
				} else if previous != nil && sameAG35Option(previous.option, o) {
					*tr = *previous
				} else {
					var err error
					if termStart > k {
						*tr, err = p.ag35FullTransition(o, cells)
					} else {
						*tr, err = newAG35Transition(o, cells)
					}
					if err != nil {
						return grid{}, fmt.Errorf("AG35 at duration %d: %w", end, err)
					}
				}
				previous = tr
			}
			before, after := float64(months)*(feeI/12), 0.0
			if tr != nil {
				before = float64(months-1) * (feeI / 12)
				after = feeI / 12
			}
			if charge != nil { // the rider's charge, the path without withdrawals' for both
				if tr != nil {
					before, after = before+riderBefore[j], after+riderAfter[j]
				} else {
					before += riderBefore[j] + riderAfter[j]
				}
			}
			baseFee := indexedFees{scale: 1, before: before, after: after}
			freeFee := baseFee
			if len(fees) > 0 && (fees[j] != (indexedFees{})) {
				baseFee, freeFee = fees[j], feesW[j]
			}
			// The fixed accounts are known: the indexed accounts' option
			// clears each strike less them.
			fj, fwj := 0.0, 0.0
			if fixed != nil {
				fj, fwj = fixed.at[j], fixed.atW[j]
			}
			factor := p.gridSurrenderFactor(end)
			if factor > 0 {
				baseCV[j] = factor * base.callWithFee(tr, baseFee.before, baseFee.after, baseFee.scale, max(g.av[j], floors[j].m/factor)-fj)
			}
			baseDB[j] = base.callWithFee(tr, baseFee.before, baseFee.after, baseFee.scale, max(g.av[j], floors[j].m)-fj)
			baseAnn[j] = max(base.callWithFee(tr, baseFee.before, baseFee.after, baseFee.scale, 0)+fj-g.av[j], 0)
			if free != nil {
				if p.mcv != nil {
					for mm := prev; mm < end; mm++ {
						freeMinimum = minimum.Month(freeMinimum, mm, 0)
					}
					floors[j].mw = freeMinimum
					g.cvw[j] = p.gridCashValue(g.avw[j], freeMinimum, end)
					g.dbw[j] = max(g.avw[j], freeMinimum)
					for i := range free.points {
						for mm := prev; mm < end; mm++ {
							free.minimum.points[i] = minimum.Month(free.minimum.points[i], mm, 0)
						}
					}
				}
				freeAnn[j] = max(free.callWithFee(tr, freeFee.before, freeFee.after, freeFee.scale, 0)+fwj-g.avw[j], 0)
				freeCV[j] = factor * freeAnn[j]
				freeDB[j] = freeAnn[j]
				if p.mcv != nil {
					freeCV[j] = 0
					if factor > 0 {
						freeCV[j] = factor * free.callWithFee(tr, freeFee.before, freeFee.after, freeFee.scale, max(g.avw[j], floors[j].mw/factor)-fwj)
					}
					freeDB[j] = free.callWithFee(tr, freeFee.before, freeFee.after, freeFee.scale, max(g.avw[j], floors[j].mw)-fwj)
					cashFloor, deathFloor := p.gridCashValue(g.avw[j], floors[j].mw, end), max(g.avw[j], floors[j].mw)
					for i, pt := range free.points {
						pointMinimum := free.minimum.points[i]
						if pointMinimum <= floors[j].mw {
							continue
						}
						principal := max(pt.value*freeFee.scale-freeFee.before, 0)
						expect := func(scale, strike float64) float64 {
							if scale <= 0 {
								return strike
							}
							if tr == nil {
								return max(scale*max(principal-freeFee.after, 0)+scale*fwj, strike)
							}
							return max(scale*fwj, strike) + scale*free.pointCall(tr, i, principal, freeFee.after, max(strike/scale-fwj, 0))
						}
						freeCV[j] += pt.probability * (expect(factor, max(cashFloor, pointMinimum)) - expect(factor, cashFloor))
						freeDB[j] += pt.probability * (expect(1, max(deathFloor, pointMinimum)) - expect(1, deathFloor))
					}
				}
				freeW[j] = p.pwShare * freeAnn[j]
			}
			for _, v := range []float64{baseCV[j], baseDB[j], baseAnn[j], freeCV[j], freeDB[j], freeAnn[j], freeW[j]} {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					return grid{}, fmt.Errorf("AG35 at duration %d: non-finite benefit expectation", end)
				}
			}
			if j < h {
				base.stepWithFee(tr, baseFee.before, baseFee.after, baseFee.scale)
				if free != nil {
					free.stepWithFee(tr, freeFee.before, freeFee.after, freeFee.scale)
					if p.mcv != nil {
						free.withdrawMinimum(p.pwShare, fwj)
						freeUpper = freeFee.upper(freeUpper, tr)
						if freeUpper+fwj > 0 {
							freeMinimum *= 1 - p.pwShare
						}
						if p.pwShare == 1 {
							freeUpper = 0
						} else {
							freeUpper *= 1 - p.pwShare
						}
					}
					free.withdraw(p.pwShare)
				}
			}
		}
	}

	for j := 1; j <= h; j++ {
		t := g.yrs[j]
		rf, y := pricing.riskFree, k/12+j
		g.cv[j] = rates.updatedValue(p, carvmSurrenderBenefit, g.cv[j], baseCV[j], t, rf)
		g.db[j] = rates.updatedValue(p, carvmDeathBenefit, g.db[j], baseDB[j], t, rf)
		g.cvw[j] = rates.updatedValue(p, carvmSurrenderBenefit, g.cvw[j], freeCV[j], t, rf)
		g.dbw[j] = rates.updatedValue(p, carvmDeathBenefit, g.dbw[j], freeDB[j], t, rf)
		g.w[j] = rates.updatedValue(p, carvmSurrenderBenefit, g.w[j], freeW[j], t, rf)
		var err error
		g.ann[j], err = rates.updatedAnnuitization(p, y, annRate[j], ratio[j], g.av[j], baseAnn[j], t, rf)
		if err != nil {
			return grid{}, err
		}
		g.annw[j], err = rates.updatedAnnuitization(p, y, annRate[j], ratio[j], g.avw[j], freeAnn[j], t, rf)
		if err != nil {
			return grid{}, err
		}
	}
	return g, nil
}

// gridCashValue is the cash value the indexed grid pays at policy month
// end: at mandatory maturity the contractual maturity benefit, the account
// or the minimum with no surrender charge (as fixedValue pays it).
func (p *carvmPolicy) gridCashValue(av, mcv float64, end int) float64 {
	if p.maturityMonths > 0 && end == p.maturityMonths {
		return max(av, mcv, 0)
	}
	return p.cashValue(av, mcv, end)
}

// gridSurrenderFactor is the share of the fund the indexed grid's cash
// value pays at policy month end: all of it at mandatory maturity.
func (p *carvmPolicy) gridSurrenderFactor(end int) float64 {
	if p.maturityMonths > 0 && end == p.maturityMonths {
		return 1
	}
	return p.surrenderFactor(end)
}

// fixedRoll rolls a fixed account without (a) and with (aw) withdrawals
// from policy month prev to end, for a valuation k policy months after
// issue: the strategy's floor rate, its declared rate current in the policy
// year in progress at k, compounded monthly, less a twelfth of the annual
// fee fee each month, never below zero.
func fixedRoll(s *assumptions.PolicyFIAStrategy, current *float64, k, prev, end int, fee, a, aw float64, ratesA, ratesW []float64) (float64, float64) {
	for mm := prev; mm < end; mm++ {
		rate := s.Floor
		if mm/12 == k/12 && current != nil {
			rate = max(rate, *current)
		}
		c := math.Pow(1+rate, 1.0/12) - 1
		scaleA, scaleW := 1.0, 1.0
		if ratesA != nil {
			scaleA, scaleW = 1-ratesA[mm-prev], 1-ratesW[mm-prev]
		}
		a = max(a*(1+c)*scaleA-fee/12, 0)
		aw = max(aw*(1+c)*scaleW-fee/12, 0)
	}
	return a, aw
}
