// =============================================================================
// PRODUCT:            Indexed universal life (iul).
//
// VALUATION BASIS:    Model 585 universal life CRVM on AG 36's CRVM with
//
//	updated market values (AG 36 Type 2, Attachment 1),
//	floored at the Model 585 reserve of the same policy with
//	no indexed benefit (AG 36's minimum reserve); and, on the
//	VM-20 All Other route (3.B.6, us_stat_vm20_fund.go), the
//	same reserve on VM-20's table and rate.
//
// REGULATORY REGIME:  US statutory (NAIC), formulaic; unvetted
// CONFIG:             a us_stat valuation-basis file's iul band: a life
//
//	band's options (as a ul band), and the option pricing of
//	ag35_pricing (risk_free, volatility, dividend_yield, by_index;
//	the rates annual effective).
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// These calculations have not been vetted. Do not rely on them for valuation reporting. No
// credentialed reviewer has checked this method; the run log and the policy
// summary's reserve_method say so.
//
// The method (AG 36, Attachment 1, CRVM with updated market values; the
// notes on AG 36, §8 and §9.5):
//
//   - The floor reserve: Model 585 (us_stat_ul585.go) on the policy's
//     guarantees with every indexed account credited at its guaranteed floor
//     in the year its term ends and the fixed accounts at their guaranteed
//     rates, the guaranteed maturity premium solved on those credits.
//   - The option cost of a strategy's term: the market value, per unit of the
//     account it is credited on, of the term's indexed credit above its floor
//     (indexedCreditOption's CallValue at the floor, us_stat_index_option.go,
//     on the strategy's flat market), accumulated to the term's end at the
//     valuation rate. The term in progress at a valuation date is priced then,
//     for the time left, on the index movement so far and its declared
//     parameter; every later term as if it began on the valuation date.
//   - The credit of a policy year: each indexed account's floor plus its
//     accumulated option cost in the year its term ends (0 in the other years
//     of a multi-year term), each fixed account's guaranteed rate, weighted by
//     the allocation between the strategies at the valuation date, held for
//     every later term (ul585Guaranteed.credit).
//   - At issue: the guaranteed maturity premium and fund, the PV of benefits,
//     the allowance and the valuation net premium solved once on that
//     option-augmented projection with issue-date option costs, on the
//     record's premium allocation; not recalculated later.
//   - At a valuation date: Model 585's §5A reserve (and §5B's alternative
//     minimum) with (A) projected from the greater of the guaranteed maturity
//     fund and the account value on the valuation date's credits; the greater
//     of it and the floor reserve. Month-ends between anniversaries: Model
//     585's convention (interpolatedAnniversaries) on the month-end's account
//     value, both anniversaries on the month-end's credits.
//
// For a secondary guarantee the legacy reserve is the greater of AG 36
// and Model 830 §7 with AG 38. VM-20 uses 3.B.5 with this indexed fund for
// the no-guarantee leg and the existing guarantee funding and reserve.
// Each secondary guarantee is valued on its own and the greatest reserve is held.
//
// Not valued: a secondary guarantee design the underlying steps cannot
// value, an unsupported death benefit, or a strategy the option pricer does not price (a
// specified credit, specified term returns, monthly averaging, monthly sum).
//
// Simplifications to review:
//   - One AG 36 method of three: CRVM with updated market values. The implied
//     guaranteed rate method and the updated average market value method are
//     not offered.
//   - One flat risk-free rate and flat volatility and dividend yield per
//     index, with the band’s assumptions as defaults. A missing market
//     leaves the strategy at its floor without option cost.
//   - The valuation-date allocation is held for every later term; the issue
//     quantities use the record's premium allocation.
//   - Those of the universal life method (us_stat_ul.go: annual guaranteed
//     fund rolls, annual-start corridor factors, level or specified amount plus fund death benefits,
//     structural changes not represented). Multi-year terms credit at their end, as the
//     projection does.
//   - On the VM-20 route an opening valuation between anniversaries uses
//     the opening value of the term in progress, priced for the time left
//     on the whole-policy-month clock (AG 36, Attachment 1). Projected
//     month-ends hold the opening allocation and term state; a later term
//     in progress at an anniversary is priced from its start.
//   - AG 36 asks the appointed actuary for a quarterly certification of the
//     option assumptions (Attachment 5): it is the company's, outside the
//     engine.
package reserves

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// usStatIUL is the iul method.
type usStatIUL struct{}

// iulMethodWords name the method in a refusal.
const iulMethodWords = "indexed universal life reserve"

// iulNote is an iul band's run-log note.
const iulNote = "indexed universal life on Model 585 with AG 36's CRVM with updated market values (Type 2), floored at the Model 585 reserve with no indexed benefit: " + yamlx.UnvettedNote + " The option assumptions are flat per index, with band defaults where given, and the valuation-date allocation is held for every later term; AG 36's quarterly option-assumption certification (Attachment 5) is the company's, outside the engine; secondary guarantees are valued where supported by Model 830 §7 and AG 38 or VM-20 3.B.5"

// iulNoPricingNote is the note of an iul band with no option pricing.
const iulNoPricingNote = "indexed universal life: the band gives no option pricing, so every option cost is 0 and the indexed fund credits only its guarantees (Model 585 with each indexed account at its floor)"

func (usStatIUL) policyValues(*projection.ModelPoint, *usStatPolicyBasis, int, *assumptions.PolicyEndowment) ([]float64, error) {
	return nil, errors.New("the indexed universal life method fills the reserves from the projection (fillReserves)")
}

func (usStatIUL) label(pb *usStatPolicyBasis) string {
	if pb.ag38Section != "" {
		return "US statutory IUL (greater of AG 36 and Model 830 §7 with applicable AG 38 adjustments; unvetted; band " + pb.band.name + ")"
	}
	return "US statutory IUL (Model 585, AG 36 CRVM with updated market values, floored at the reserve with no indexed benefit; unvetted; band " + pb.band.name + ")"
}

// vm20FundLabel names the legacy reserve on the VM-20 All Other route.
func (usStatIUL) vm20FundLabel() string {
	return "Model 585 with AG 36 CRVM with updated market values"
}

// WantsIndexedULValuation opts an iul line into the projection's indexed
// contract snapshot (projection/iul.go).
func (u *USStat) WantsIndexedULValuation() bool {
	_, ok := usStatMethods[u.product].(usStatIUL)
	return ok
}

// WantsIndexedULValuation reports whether the basis's method values an
// indexed universal life contract's strategies.
func (b *Basis) WantsIndexedULValuation() bool {
	r, ok := b.ReserveBasis.(interface{ WantsIndexedULValuation() bool })
	return ok && r.WantsIndexedULValuation()
}

// parseAG36Pricing reads an iul band's option pricing: ag35_pricing, read
// as AG 35's (parseAG35), with no ag35_method; nil when the band gives none.
func parseAG36Pricing(k func(string) string, cfgPath string, s *usStatBandSpec) (*ag35Pricing, error) {
	if s.AG35Method != nil {
		return nil, fmt.Errorf("%s: ag35_method is only for fia; an iul band takes ag35_pricing alone (AG 36 CRVM with updated market values)", k("ag35_method"))
	}
	if p := s.AG35Pricing; p == nil || p.RiskFree == nil || p.Volatility == nil {
		return nil, nil
	}
	c, umv := *s, "carvm_umv"
	c.AG35Method = &umv
	return parseAG35(k, cfgPath, &c)
}

// iulRefusal is the method's refusal of a record (mp, its contract iul),
// nil for one it values. It reads the record and the contract only.
func iulRefusal(mp *projection.ModelPoint, iul *assumptions.PolicyIUL) error {
	ul, fia := iul.PolicyUL, iul.PolicyFIA
	if !ul585DeathBenefitSupported(mp.UniversalLife.DBOption) {
		return refuse(iulMethodWords, "an unsupported death benefit option", fmt.Errorf("us_stat IUL: death benefit option %s is not valued (the projection carries level and specified amount plus fund)", ul585DeathBenefitWords(mp.UniversalLife.DBOption)))
	}
	if ul != nil {
		for _, g := range ul.SecondaryGuarantees {
			if err := iulGuaranteeRefusal(g); err != nil {
				return err
			}
		}
	}
	names := mp.FIA.Strategies
	if len(names) == 0 {
		for _, s := range iul.DefaultPremiumAllocation {
			names = append(names, s.Name)
		}
	}
	for _, name := range names {
		s, ok := fia.Strategy(name)
		if !ok {
			continue // the projection names it
		}
		if err := iulPriced(s); err != nil {
			return err
		}
	}
	return nil
}

// iulGuaranteeRefusal keeps designs outside the shared funding rolls out.
func iulGuaranteeRefusal(g assumptions.PolicySecondaryGuarantee) error {
	if err := ag38CheckLoans(g); err != nil {
		return refuse(iulMethodWords, "a secondary guarantee test that includes policy loans", err)
	}
	switch g.Kind {
	case assumptions.SGSpecifiedPremium, assumptions.SGCumulativePremium:
		return nil
	case assumptions.SGShadowAccount:
		if err := ag38CheckShadow(g); err != nil {
			return refuse(iulMethodWords, "a secondary guarantee with an unsupported shadow charge or credit design", err)
		}
		return nil
	default:
		return refuse(iulMethodWords, "an unsupported secondary guarantee design", fmt.Errorf("us_stat IUL: unsupported secondary guarantee %s", g.Kind))
	}
}

// iulPriced refuses a strategy the option pricer does not price.
func iulPriced(s *assumptions.PolicyFIAStrategy) error {
	switch {
	case s.Method == assumptions.FIAFixed:
		return nil
	case s.CreditsBudget():
		return refuse(iulMethodWords, "a strategy crediting its option budget", fmt.Errorf("us_stat IUL: strategy %s credits its option budget, and a strategy crediting its option budget is not valued on the AG 36 basis", s.Name))
	case !s.Method.ReadsIndex(), s.IndexSpecified(), s.IndexMeasure == assumptions.MeasureMonthlyAverage, s.Method == assumptions.FIAMonthlySum:
		return refuse(iulMethodWords, "a strategy the option pricer does not price", fmt.Errorf("us_stat IUL: strategy %s is not priced: AG 36's option cost is priced for a point-to-point cap, participation, spread or trigger credit on an index (not a specified credit, specified term returns, monthly averaging or a monthly sum)", s.Name))
	}
	return nil
}

// recordRefusal: the indexed universal life contract.
func (usStatIUL) recordRefusal(mp *projection.ModelPoint, pb *assumptions.PolicyBasis, upb *usStatPolicyBasis) error {
	if pb.IndexedUniversalLife == nil {
		return nil
	}
	if err := iulRefusal(mp, pb.IndexedUniversalLife); err != nil {
		return err
	}
	ul := pb.IndexedUniversalLife.PolicyUL
	if ul == nil || len(ul.SecondaryGuarantees) == 0 || upb == nil {
		return nil
	}
	if err := legacyULSGRefusal(mp, ul, upb); err != nil {
		return err
	}
	o := upb.band.life
	if !o.xxx.appliesTo(mp) {
		return nil
	}
	options := o.ag38.forPlan(mp.PlanCode)
	section, err := options.section(mp.IssueDate)
	if err != nil {
		var r *Refusal
		if errors.As(err, &r) {
			return r
		}
		return refuse("AG 38 reserve", "a secondary guarantee without a supported filed classification", err)
	}
	for i := range ul.SecondaryGuarantees {
		if err := options.checkDesign(section, ul.SecondaryGuarantees, i, mp.PlanCode); err != nil {
			return refuse("AG 38 reserve", "a secondary guarantee that differs from its filed classification", err)
		}
	}
	return nil
}

// vm20FundRefusal: the method's refusals hold on the VM-20 All Other route
// too (vm20FundRefuser, us_stat_iswl.go).
func (u usStatIUL) vm20FundRefusal(mp *projection.ModelPoint, pb *assumptions.PolicyBasis) error {
	return u.recordRefusal(mp, pb, nil)
}

// iulStrategy is one strategy the policy holds, for the option costs.
type iulStrategy struct {
	s      *assumptions.PolicyFIAStrategy
	terms  projection.IndexTerms
	market *indexOptionMarket
	// future is the accumulated option cost of a term starting in policy
	// year y+1 priced as if it began on the valuation date (index y), NaN
	// until worked out.
	future []float64
}

// iulValuation is a policy's AG 36 set-up, worked out once.
type iulValuation struct {
	n      int
	gb     *ul585Guaranteed
	ag36   *ul585Issue // the issue quantities on the option-augmented credits
	floor  *ul585Issue // the floor reserve's, on the floor credits
	vi     float64     // the rate the option costs accumulate at
	strats []iulStrategy
	// issue is the allocation at issue (the record's premium allocation).
	issue []float64
}

// iulTermState is a term in progress at a valuation date: the index over
// its value at the term's start, and its declared parameter (nil: the
// contract's).
type iulTermState struct {
	start   int
	spot    float64
	current *float64
	// The VM-20 opening credit can be reused at both anniversary endpoints.
	pricedCost *float64
}

// newIULValuation checks the policy and works out its issue quantities on
// the band's table at rate vi, every death benefit × claims, with the CRVM
// allowance when crvm.
func newIULValuation(s *projection.Summary, pb *usStatPolicyBasis, vi, claims float64, crvm bool) (*iulValuation, error) {
	mp := &s.ModelPoint
	d := s.Deferred
	if s.UniversalLife == nil || d.FIA == nil {
		return nil, errors.New("us_stat IUL: the projection gave no indexed universal life terms")
	}
	iul := &assumptions.PolicyIUL{PolicyUL: s.UniversalLife, PolicyFIA: d.FIA}
	if err := iulRefusal(mp, iul); err != nil {
		return nil, err
	}
	n, tbl, vq, gb, err := ulContract(s, pb)
	if err != nil {
		return nil, err
	}
	v := &iulValuation{n: n, gb: gb, vi: vi}
	var market *indexOptionMarket
	if pb.band.ag35 != nil {
		m := pb.band.ag35.market()
		market = &m
	}
	for j, name := range mp.FIA.Strategies {
		st, ok := d.FIA.Strategy(name)
		if !ok {
			return nil, fmt.Errorf("us_stat IUL: strategy %s is not in the basis", name)
		}
		is := iulStrategy{s: st, market: market, future: make([]float64, n)}
		if named := pb.band.ag36IndexMarkets[st.IndexName]; named != nil {
			is.market = named
		}
		for y := range is.future {
			is.future[y] = math.NaN()
		}
		if st.Method.Indexed() {
			if j >= len(d.IndexTerms) {
				return nil, errors.New("us_stat IUL: no strategy term state")
			}
			is.terms = d.IndexTerms[j]
		}
		v.strats = append(v.strats, is)
	}
	if len(v.strats) == 0 {
		return nil, errors.New("us_stat IUL: the policy holds no strategy")
	}
	v.issue = iulShares(mp.FIA.PremiumAllocation, len(v.strats))
	o := pb.band.life
	face := mp.Face
	cap19 := nineteenPayWL(mp.IssueAge+1, tbl, endOfYearStream(vi)) * claims
	allow := lifeAllowance(n, face, vq, vi, cap19, o.zeroNegative(mp.IssueDate), crvm, claims)
	issue := func(withOptions bool) (*ul585Issue, error) {
		g := v.basisOn(v.credits(0, v.issue, nil, withOptions))
		u, err := newUL585IssueClaims(n, face, g.roll, vq, vi, 0, allow, claims, g)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", mp.ID, err)
		}
		return u, nil
	}
	if v.floor, err = issue(false); err != nil {
		return nil, err
	}
	if v.ag36, err = issue(true); err != nil {
		return nil, err
	}
	return v, nil
}

// iulShares are weights' shares (equal when they sum to 0 or are missing).
func iulShares(w []float64, n int) []float64 {
	out := make([]float64, n)
	sum := 0.0
	for j := range out {
		if j < len(w) && w[j] > 0 {
			out[j] = w[j]
			sum += w[j]
		}
	}
	for j := range out {
		if sum > 0 {
			out[j] /= sum
		} else {
			out[j] = 1 / float64(n)
		}
	}
	return out
}

// basisOn is the guaranteed basis with the credits by policy year.
func (v *iulValuation) basisOn(credit []float64) *ul585Guaranteed {
	g := *v.gb
	g.credit = credit
	return &g
}

// optionCost is strategy is's accumulated option cost per unit of the
// account for the term starting at policy month termStart and ending at
// policy month end, for a valuation k policy months after issue; state is
// the term in progress at k (termStart ≤ k < end), nil for a term priced as
// if it began on the valuation date with the contract's parameters.
func (v *iulValuation) optionCost(is *iulStrategy, termStart, end, k int, state *iulTermState) float64 {
	if state != nil && state.pricedCost != nil {
		return *state.pricedCost
	}
	if is.market == nil {
		return 0
	}
	s := is.s
	py := max(termStart, 0)/12 + 1
	strike := s.Floor * s.CreditMultiplier.AtOr(py, 1)
	if state == nil {
		y := min(max(termStart, 0)/12, v.n-1)
		if c := is.future[y]; !math.IsNaN(c) {
			return c
		}
		years := float64(s.TermMonths) / 12
		c := indexedCreditOption(s, py, years, 1, nil, *is.market).CallValue(strike) * math.Pow(1+v.vi, years)
		is.future[y] = c
		return c
	}
	years := float64(end-k) / 12
	return indexedCreditOption(s, py, years, state.spot, state.current, *is.market).CallValue(strike) * math.Pow(1+v.vi, years)
}

// credits are the credited rates by policy year (index t the year t+1) for
// a valuation k policy months after issue on allocation w: each indexed
// strategy's floor (× its multiplier) plus, withOptions, its accumulated
// option cost in the year its term ends, each fixed strategy's guaranteed
// rate. state gives the term in progress at k of strategy j (nil: none
// known, the term priced from its start as if it began on the valuation
// date).
func (v *iulValuation) credits(k int, w []float64, state func(j int) *iulTermState, withOptions bool) []float64 {
	out := make([]float64, v.n)
	for j := range v.strats {
		is := &v.strats[j]
		s := is.s
		if !s.Method.Indexed() {
			for t := range out {
				out[t] += w[j] * s.Floor
			}
			continue
		}
		for t := range out {
			end := 12 * (t + 1)
			if (end-is.terms.Start)%s.TermMonths != 0 {
				continue
			}
			termStart := end - s.TermMonths
			r := s.Floor * s.CreditMultiplier.AtOr(max(termStart, 0)/12+1, 1)
			if withOptions {
				var st *iulTermState
				if termStart <= k && k < end && state != nil {
					st = state(j)
				}
				if st != nil {
					r += v.optionCost(is, termStart, end, k, st)
				} else {
					r += v.optionCost(is, termStart, end, k, nil)
				}
			}
			out[t] += w[j] * r
		}
	}
	return out
}

// at is the reserve per policy at a valuation k policy months after issue
// on account value av, allocation w and term states state: the AG 36
// reserve and the floor reserve at the anniversaries on each side on the
// valuation's credits, interpolated (interpolatedAnniversaries), the
// greater.
func (v *iulValuation) at(k int, av float64, w []float64, state func(j int) *iulTermState) float64 {
	return math.Max(v.on(v.ag36, k, w, state, true)(k, av), v.on(v.floor, k, w, state, false)(k, av))
}

// on is issue quantities u with (A) projected on the valuation's credits:
// the reserve per policy at policy month k on account value av.
func (v *iulValuation) on(u *ul585Issue, k int, w []float64, state func(j int) *iulTermState, withOptions bool) func(k int, av float64) float64 {
	uk := *u
	uk.roll = v.basisOn(v.credits(k, w, state, withOptions)).roll
	return func(k int, av float64) float64 {
		return interpolatedAnniversaries(k, av, func(t int, pv float64) float64 { return uk.reserve(t, pv).reserve })
	}
}

// anniversary is the reserve per policy at the end of policy year t on
// policy value pv (the VM-20 route's), on allocation w with the term states
// state at the opening valuation date.
func (v *iulValuation) anniversary(t int, pv float64, w []float64, state func(j int) *iulTermState) float64 {
	k := 12 * t
	st := func(j int) *iulTermState {
		opening := state(j)
		if opening != nil && opening.start <= k && k < opening.start+v.strats[j].s.TermMonths {
			return opening
		}
		return &iulTermState{spot: 1}
	}
	a := *v.ag36
	a.roll = v.basisOn(v.credits(k, w, st, true)).roll
	f := *v.floor
	f.roll = v.basisOn(v.credits(k, w, st, false)).roll
	return math.Max(a.reserve(t, pv).reserve, f.reserve(t, pv).reserve)
}

// iulState reads the policy's allocation and term states at its projection
// point m (0: the valuation date; m > 0: the end of projection month m − 1).
type iulState struct {
	s  *projection.Summary
	cf *projection.CashFlows
	v  *iulValuation
}

// allocation is the strategies' shares of the account value at point m
// (the record's strategy values at the valuation date, or without the
// projection's cash flows).
func (st iulState) allocation(m int) []float64 {
	n := len(st.v.strats)
	if m == 0 || st.cf == nil || st.cf.FIA == nil || len(st.cf.FIA.Strategies) != n {
		if w := st.s.ModelPoint.FIA.Values; len(w) == n && iulAny(w) {
			return iulShares(w, n)
		}
		return st.v.issue
	}
	w := make([]float64, n)
	for j, sf := range st.cf.FIA.Strategies {
		if m-1 < len(sf.AV) {
			w[j] = sf.AV[m-1]
		}
	}
	if !iulAny(w) {
		return st.v.issue
	}
	return iulShares(w, n)
}

// iulAny reports whether any weight is above 0.
func iulAny(w []float64) bool {
	for _, x := range w {
		if x > 0 {
			return true
		}
	}
	return false
}

// terms gives the term in progress of strategy j at point m: its index
// movement so far and its declared parameter (the record's for a term in
// progress at the valuation date; a renewal's solved one for a term that
// started in the projection).
func (st iulState) terms(m int) (func(j int) *iulTermState, error) {
	mp, d, v := &st.s.ModelPoint, st.s.Deferred, st.v
	start := mp.DurationMonths
	k := start + m
	out := make([]*iulTermState, len(v.strats))
	for j := range v.strats {
		is := &v.strats[j]
		s := is.s
		if !s.Method.Indexed() {
			continue
		}
		termStart := k - ((k-is.terms.Start)%s.TermMonths+s.TermMonths)%s.TermMonths
		ts := &iulTermState{start: termStart, spot: 1}
		if termStart <= start {
			if j < len(mp.FIA.CurrentRates) {
				ts.current = mp.FIA.CurrentRates[j]
			}
		} else if s.Renewal != nil && st.cf.FIA != nil && j < len(st.cf.FIA.Strategies) {
			if r := st.cf.FIA.Strategies[j].Renewal; r != nil && termStart-start < len(r.SolvedBase) && r.SolvedBase[termStart-start] > 0 {
				x := r.SolvedRate[termStart-start]
				ts.current = &x
			}
		}
		if termStart != k {
			if d.IndexProgress == nil {
				return nil, errors.New("us_stat IUL: no current index state")
			}
			p, err := d.IndexProgress(j, m)
			if err != nil {
				return nil, err
			}
			ts.spot = 1 + p
		}
		out[j] = ts
	}
	return func(j int) *iulTermState { return out[j] }, nil
}

// reserve returns the indexed fund reserve at projection month t, including
// its guaranteed-credit floor. At the valuation date t is -1.
func (st iulState) reserve(t, k int, av float64) (float64, error) {
	m := t + 1
	state, err := st.terms(m)
	if err != nil {
		return 0, err
	}
	return st.v.at(k, av, st.allocation(m), state), nil
}

// fillReserves values each month-end and the valuation date.
func (usStatIUL) fillReserves(s *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows) (float64, error) {
	o := pb.band.life
	if o == nil {
		return 0, fmt.Errorf("band %s has no method options", pb.band.name)
	}
	v, err := newIULValuation(s, pb, pb.valuationRate, 1, o.method == methodCRVM)
	if err != nil {
		return 0, err
	}
	st := iulState{s: s, cf: cf, v: v}
	if len(s.UniversalLife.SecondaryGuarantees) > 0 {
		legacy, err := newULValuationWithFund(s, pb, s.ModelPoint.DurationMonths+len(cf.Reserves), v.ag36)
		if err != nil {
			return 0, err
		}
		return legacy.fillReserves(s, pb, cf, st.reserve)
	}
	floor := o.adjust.floor
	return fillFundReserves(s, cf, func(t, k int, av, csv, _ float64) (float64, error) {
		r, err := st.reserve(t, k, av)
		if err != nil {
			return 0, err
		}
		if floor {
			if t < 0 {
				return math.Max(r, csv), nil
			}
			if t < len(cf.CashValueEOM) {
				r = math.Max(r, cf.CashValueEOM[t])
			}
		}
		return r, nil
	})
}

// vm20Fund is an IUL policy's reserve on the VM-20 All Other route's basis
// (us_stat_vm20_fund.go): the AG 36 reserve at rate i, every death benefit
// × claims, the CRVM allowance; the DET premiums its valuation net premium
// (the first year's less the allowance) and ulDETGross's. At a month-end k
// both anniversaries are valued on the allocation and term states the
// projection holds at k (the valuation date's at the opening, the record's),
// as the legacy route's (iulState.reserve); a term in progress at a k
// between anniversaries is priced at k for both. The projection's strategy
// accounts and renewals are read once the route binds its cash flows
// (vm20Fund.bind); before, the record's allocation.
func (usStatIUL) vm20Fund(s *projection.Summary, pb *usStatPolicyBasis, i, claims float64) (*vm20Fund, error) {
	v, err := newIULValuation(s, pb, i, claims, true)
	if err != nil {
		return nil, err
	}
	st := &iulState{s: s, v: v}
	k0 := s.ModelPoint.DurationMonths
	// stateAt is the allocation and term states at policy month k >= k0.
	stateAt := func(k int) ([]float64, func(j int) *iulTermState, error) {
		m := k - k0
		w := st.allocation(m)
		state, err := st.terms(m)
		if err != nil {
			return nil, nil, err
		}
		if k%12 != 0 {
			// Both endpoints of the interpolation use this term's value
			// at k. An anniversary already prices the term at that date.
			for j := range v.strats {
				if ts := state(j); ts != nil {
					is := &v.strats[j]
					cost := v.optionCost(is, ts.start, ts.start+is.s.TermMonths, k, ts)
					ts.pricedCost = &cost
				}
			}
		}
		return w, state, nil
	}
	w0, state0, err := stateAt(k0)
	if err != nil {
		return nil, err
	}
	// The latest month's states, kept: a month-end reads both its
	// anniversaries on them.
	lastK, lastW, lastState := k0, w0, state0
	at := func(k int) (func(t int, pv float64) float64, error) {
		k = max(k, k0)
		if k != lastK {
			w, state, err := stateAt(k)
			if err != nil {
				return nil, err
			}
			lastK, lastW, lastState = k, w, state
		}
		w, state := lastW, lastState
		return func(t int, pv float64) float64 {
			if t >= v.n {
				return 0
			}
			return v.anniversary(t, pv, w, state)
		}, nil
	}
	u := v.ag36
	net := make([]float64, u.n+1)
	for y := 1; y <= u.n; y++ {
		net[y] = u.vnp
	}
	net[1] -= u.ea
	return &vm20Fund{face: u.f, deathBenefit: u.increasingBenefit(), q: u.vq,
		// An anniversary up to the first on or after the valuation date
		// (those bracketing it) is on the valuation date's state; a later
		// one on the state at that anniversary.
		reserve: func(t int, pv float64) float64 {
			k := 12 * t
			if k <= 12*((k0+11)/12) {
				k = k0
			}
			r, err := at(k)
			if err != nil {
				return math.NaN() // the route's month-ends read the error (vm20Fund.atMonth)
			}
			return r(t, pv)
		},
		reserveAt: at,
		bind: func(cf *projection.CashFlows) {
			st.cf = cf
			lastK = -1
		},
		net: net, gross: ulDETGross(&s.ModelPoint, u.n, u.gmp)}, nil
}
