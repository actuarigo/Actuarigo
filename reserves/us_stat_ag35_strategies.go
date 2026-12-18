package reserves

// PRODUCT: FIA holding more than one strategy (a fixed account and indexed
// strategies).
// VALUATION BASIS: Legacy us_stat AG35 CARVM-UMV with AG33 integrated
// streams: the guaranteed fund of a contract with several strategies.
// REGULATORY REGIME: US statutory (NAIC); not vetted.
//
// A contract with several strategies is valued in one of two ways, chosen
// once per policy:
//
//  1. Exactly, on the one-dimensional method of one held strategy
//     (indexedGrid), when every strategy is a fixed account or reads one
//     index on one term (the same index, term length, term clock and
//     return to date). The fixed accounts are known in advance: their
//     guaranteed values lower the strike the indexed accounts' option must
//     clear. The indexed strategies are one credit on the one index
//     return, the sum by account share of each strategy's credit
//     (ag35CombinedCredit), given to the existing distribution integration,
//     whose every account value point keeps its own mix of the strategies
//     (ag35Mix): each strategy is credited its own credit on the one index
//     outcome, so the shares follow each path.
//  2. Otherwise (two indices, two term lengths, a specified credit
//     strategy beside another), each strategy is valued on its own with its
//     share of the account value, the minimum value, the cash value and the
//     policy fee in proportion to the accounts at the valuation point, and
//     the results are added. The sum of each part's value above its own
//     minimum is never less than the whole's value above the whole
//     minimum, and each part takes its own best stream, so this is never
//     less than the exact reserve.
//
// One held strategy is heldStrategyFund, today's, unchanged.
//
// Simplifications to review (besides
// us_stat_ag35.go's and us_stat_carvm.go's):
//   - The accounts by strategy at each valuation point are the
//     projection's. Within one valuation, money stays in its strategy, and
//     no transfer between strategies is assumed. In case 1 the strategies'
//     shares move with their own credits along each index path, on the
//     floor path and in the distribution; where compression merges account
//     value points, the merged point takes their balance-weighted mix.
//   - The policy fee, which the projection takes from every strategy in
//     proportion to its value, is split by the shares at the valuation
//     point (exact with no fee, the fixture's case).
//   - Case 2's stream and duration are those of the part with the largest
//     reserve.
//   - The guarantee duration the valuation rate reads is the longest term
//     among the strategies held.

import (
	"fmt"
	"math"
	"slices"
	"sync"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// strategiesCase is a policy's case on its policy basis (words, added to
// the method's label; "" for one strategy) and the line's tally of the
// cases, written to the run log once.
type strategiesCase struct {
	words string
	tally *strategiesTally
}

// The label's words for each case.
const (
	strategiesExactWords = "; fixed accounts and strategies on one index and term, valued together"
	strategiesEachWords  = "; each strategy on its own, added"
)

// record sets the policy mp's case, exact (case 1) or not (case 2).
func (c *strategiesCase) record(mp *projection.ModelPoint, exact bool) {
	c.words = strategiesEachWords
	if exact {
		c.words = strategiesExactWords
	}
	c.tally.add(mp, exact)
}

// strategiesTally counts a line's model points (and policies) holding
// several strategies by case.
type strategiesTally struct {
	mu                      sync.Mutex
	exact, each             int
	exactPolicy, eachPolicy float64
}

func (z *strategiesTally) add(mp *projection.ModelPoint, exact bool) {
	if z == nil {
		return
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if exact {
		z.exact++
		z.exactPolicy += mp.PolicyCount
	} else {
		z.each++
		z.eachPolicy += mp.PolicyCount
	}
}

func (z *strategiesTally) reset() {
	if z == nil {
		return
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	z.exact, z.each, z.exactPolicy, z.eachPolicy = 0, 0, 0, 0
}

// lines is the run log's one line; none when no policy holds several
// strategies.
func (z *strategiesTally) lines() []string {
	if z == nil {
		return nil
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.exact+z.each == 0 {
		return nil
	}
	return []string{fmt.Sprintf("us_stat: AG 35 contracts holding several strategies (not vetted): %d model points (%.2f policies) valued together (fixed accounts and strategies on one index and term), %d model points (%.2f policies) each strategy on its own, added", z.exact, z.exactPolicy, z.each, z.eachPolicy)}
}

// strategiesFund is the indexed fund of a contract holding several
// strategies.
type strategiesFund struct {
	strats  []*assumptions.PolicyFIAStrategy // held, in the record's order
	sum     *projection.Summary
	cf      *projection.CashFlows
	pricing *ag35Pricing
	// exact is case 1, on lead (the first indexed strategy); false is case 2.
	exact bool
	lead  int
}

// newStrategiesFund is the indexed fund of a contract (sum, cf) holding the
// strategies held, with the case that values it.
func newStrategiesFund(held []*assumptions.PolicyFIAStrategy, sum *projection.Summary, cf *projection.CashFlows, pricing *ag35Pricing) *strategiesFund {
	f := &strategiesFund{strats: held, sum: sum, cf: cf, pricing: pricing}
	f.lead, f.exact = oneIndexTerm(held, &sum.ModelPoint.FIA, sum.Deferred.IndexTerms)
	return f
}

// oneIndexTerm is the first indexed strategy of held and whether every
// strategy held is a fixed account or reads that strategy's index on its
// term (case 1): the same index, measure and dividend yield, term length,
// term clock and return to date, and no negative credit multiplier (the
// combined credit must rise with the index). terms are the strategies'
// term clocks, fia the record's strategies.
func oneIndexTerm(held []*assumptions.PolicyFIAStrategy, fia *projection.FIATerms, terms []projection.IndexTerms) (int, bool) {
	toDate := func(i int) float64 {
		if i < len(fia.ReturnsToDate) && fia.ReturnsToDate[i] != nil {
			return *fia.ReturnsToDate[i]
		}
		return 0
	}
	growth := func(s *assumptions.PolicyFIAStrategy) (float64, bool) {
		if s.IndexFixedGrowth == nil {
			return 0, false
		}
		return *s.IndexFixedGrowth, true
	}
	lead := -1
	for i, s := range held {
		if s.Method == assumptions.FIAFixed {
			continue
		}
		if !s.Method.ReadsIndex() || slices.ContainsFunc(s.CreditMultiplier, func(x float64) bool { return x < 0 }) || i >= len(terms) {
			return lead, false
		}
		if lead < 0 {
			lead = i
			continue
		}
		l := held[lead]
		lg, lok := growth(l)
		g, ok := growth(s)
		if indexedAggregate(s) || indexedAggregate(l) || s.IndexName != l.IndexName || ok != lok || g != lg || s.IndexMeasure != l.IndexMeasure || s.IndexDividendYield != l.IndexDividendYield ||
			s.TermMonths != l.TermMonths || terms[i] != terms[lead] || toDate(i) != toDate(lead) {
			return lead, false
		}
	}
	return lead, lead >= 0
}

// guaranteeMonths: the longest term among the strategies held.
func (f *strategiesFund) guaranteeMonths() int {
	m := 0
	for _, s := range f.strats {
		m = max(m, s.TermMonths)
	}
	return m
}

// shares are each strategy's share of the account value at the policy's
// projection point t: the projection's accounts by strategy (at t = 0 the
// record's, or its premium allocation for a contract with no value yet).
func (f *strategiesFund) shares(t int) []float64 {
	if t == 0 {
		return f.sum.ModelPoint.FIA.ReportedShares()
	}
	values := make([]float64, len(f.strats))
	for i := range values {
		values[i] = f.cf.FIA.Strategies[i].AV[t-1]
	}
	return projection.FIATerms{Values: values}.Shares()
}

func (f *strategiesFund) value(p *carvmPolicy, t int, av, mcv, cash float64) (carvmValue, error) {
	w := f.shares(t)
	streams := p.streamsHook()
	h, hasGLWB := streams.(*glwbStreams)
	if hasGLWB && len(h.strategyValues) > 0 {
		w = projection.FIATerms{Values: h.strategyValues}.Shares()
	}
	k := f.sum.ModelPoint.DurationMonths + t
	if f.exact {
		parts := &strategyParts{}
		indexed := 0.0
		for i, s := range f.strats {
			if s.Method.Indexed() {
				indexed += w[i]
			}
		}
		share := func(i int) float64 {
			if indexed > 0 {
				return w[i] / indexed
			}
			return 0
		}
		parts.weights = append(parts.weights, share(f.lead))
		for i, s := range f.strats {
			if i == f.lead {
				continue
			}
			_, _, current, err := strategyState(f.sum, f.cf, i, s, t)
			if err != nil {
				return carvmValue{}, err
			}
			if s.Method.Indexed() {
				parts.with = append(parts.with, partStrategy{s: s, current: current})
				parts.weights = append(parts.weights, share(i))
			} else {
				parts.fixed = append(parts.fixed, partStrategy{s: s, current: current, share: w[i]})
			}
		}
		s := f.strats[f.lead]
		it, progress, current, err := strategyState(f.sum, f.cf, f.lead, s, t)
		if err != nil {
			return carvmValue{}, err
		}
		return p.indexedValueWith(k, av, mcv, cash, s, it, progress, current, f.pricing, parts)
	}
	// Case 2: each strategy on its own, with its share of the contract's
	// account, minimum and cash values and policy fee, added.
	// With no opening fund, ReportedShares can use a default premium
	// allocation that includes strategies the record does not hold.
	// If those shares are incomplete, put the whole rider on one part.
	riderOnce := false
	if hasGLWB && av == 0 && t == 0 && len(h.strategyValues) == 0 {
		var total float64
		for _, share := range w {
			total += share
		}
		riderOnce = math.Abs(total-1) > 1e-9 // the premium allocation tolerance
	}
	if p.ag35Transitions == nil {
		p.ag35Transitions = make(map[ag35TransitionKey]ag35Transition)
	}
	var out carvmValue
	largest := math.Inf(-1)
	for i, s := range f.strats {
		it, progress, current, err := strategyState(f.sum, f.cf, i, s, t)
		if err != nil {
			return carvmValue{}, err
		}
		part := *p
		part.fee = p.fee * w[i]
		riderShare := w[i]
		if riderOnce {
			riderShare = 0
			if i == 0 {
				riderShare = 1
			}
		}
		part.streams = partStreams(streams, riderShare)
		v, err := part.indexedStreams(k, av*w[i], mcv*w[i], cash*w[i], s, it, progress, current, f.pricing)
		if err != nil {
			return carvmValue{}, err
		}
		out.reserve += v.reserve
		if v.reserve > largest {
			largest, out.binding, out.years = v.reserve, v.binding, v.years
		}
	}
	return out, nil
}

// strategyParts are the accounts of a case 1 contract valued with its lead
// indexed strategy in indexedGrid: further indexed strategies on the lead's
// index and term (with) and fixed accounts (fixed). weights are the indexed
// strategies' shares of the indexed accounts, the lead's first; a fixed
// account's share is of the whole account value.
type strategyParts struct {
	with, fixed []partStrategy
	weights     []float64
}

// partStrategy is one account of strategyParts: its strategy, its declared
// parameter for the term in progress at the valuation point (nil: the
// contract's), and, for a fixed account, its share of the account value.
type partStrategy struct {
	s       *assumptions.PolicyFIAStrategy
	current *float64
	share   float64
}

// floorCredit is the combined credit at index return r of a term starting
// in policy year py, given the lead strategy's credit lead, on the indexed
// strategies' mix (the lead's first), which it then moves to the shares
// after each strategy's own credit; inProgress is whether the term is the
// one in progress at the valuation point (its declared parameters hold).
func (sp *strategyParts) floorCredit(mix []float64, lead float64, py int, r float64, inProgress bool) float64 {
	credits := make([]float64, len(mix))
	credits[0] = lead
	for i, w := range sp.with {
		override := (*float64)(nil)
		if inProgress {
			override = w.current
		}
		credits[1+i] = indexedCredit(w.s, py, r, override)
	}
	x := 0.0
	for i, c := range credits {
		x += mix[i] * c
	}
	if g := 1 + x; g > 0 {
		for i, c := range credits {
			mix[i] *= (1 + c) / g
		}
	}
	return x
}

// newMix is the indexed strategies' mix at the valuation point, for the
// distribution integration (nil: a single indexed strategy).
func (sp *strategyParts) newMix() *ag35Mix {
	if sp == nil || len(sp.with) == 0 {
		return nil
	}
	return &ag35Mix{points: [][]float64{slices.Clone(sp.weights)}}
}

// options fills buf with the indexed strategies' options for one term: the
// lead's (o), then each further strategy's on the same term (policy year
// py, years to its end, spot) and market m.
func (sp *strategyParts) options(buf []projection.IndexCreditOption, o projection.IndexCreditOption, py int, years, spot float64, inProgress bool, m indexOptionMarket) {
	buf[0] = o
	for i, w := range sp.with {
		override := (*float64)(nil)
		if inProgress {
			override = w.current
		}
		buf[1+i] = indexedCreditOption(w.s, py, years, spot, override, m)
	}
}

// transition is the distribution integration's transition on the combined
// credit of options (copied) at the parts' weights.
func (sp *strategyParts) transition(options []projection.IndexCreditOption, cells int) (ag35Transition, error) {
	return newAG35CombinedTransition(&ag35CombinedCredit{options: slices.Clone(options), weights: sp.weights}, cells)
}

// sameAG35Options reports whether two sets of options are the same term's.
func sameAG35Options(a, b []projection.IndexCreditOption) bool {
	return slices.EqualFunc(a, b, sameAG35Option)
}

// fixedAccounts are a case 1 contract's fixed accounts in one grid: each
// account's value without (a) and with (aw) withdrawals and its policy
// fee, their total and share of the account value at the valuation point,
// and their total at each grid point without (at) and with withdrawals
// (atW, before the withdrawal there).
type fixedAccounts struct {
	accounts     []partStrategy
	a, aw, fee   []float64
	total, share float64
	at, atW      []float64
}

// newFixedAccounts are the parts' fixed accounts on account value av and
// policy fee fee per policy at the valuation point, for a grid of h
// anniversaries after it.
func (sp *strategyParts) newFixedAccounts(av, fee float64, h int) *fixedAccounts {
	fa := &fixedAccounts{accounts: sp.fixed, at: make([]float64, h+1), atW: make([]float64, h+1)}
	for _, f := range sp.fixed {
		v := av * f.share
		fa.a, fa.aw, fa.fee = append(fa.a, v), append(fa.aw, v), append(fa.fee, fee*f.share)
		fa.total += v
		fa.share += f.share
	}
	fa.at[0], fa.atW[0] = fa.total, fa.total
	return fa
}

// roll rolls every fixed account from policy month prev to end (grid point
// j) for a valuation k policy months after issue, and gives their totals;
// rider is a rider's charge a year on the contract, each account taking its
// share as of the policy fee.
func (fa *fixedAccounts) roll(k, prev, end, j int, rider float64, ratesA, ratesW []float64) (float64, float64) {
	t, tw := 0.0, 0.0
	for i, f := range fa.accounts {
		fa.a[i], fa.aw[i] = fixedRoll(f.s, f.current, k, prev, end, fa.fee[i]+rider*f.share, fa.a[i], fa.aw[i], ratesA, ratesW)
		t += fa.a[i]
		tw += fa.aw[i]
	}
	fa.at[j], fa.atW[j] = t, tw
	return t, tw
}

// withdraw takes the withdrawal share at grid point j from every fixed
// account with withdrawals.
func (fa *fixedAccounts) withdraw(_ int, share float64) {
	for i := range fa.aw {
		fa.aw[i] -= share * fa.aw[i]
	}
}

// ag35CombinedCredit is the credit of several strategies on one index and
// one term: the sum, by weight (account share), of each strategy's credit on
// the one index return. Each credit rises with the index (oneIndexTerm), so
// the sum does, and its option prices from each strategy's own option
// (projection.IndexCreditOption): above the index level x* at which the sum
// first exceeds a strike k, every strategy's credit is at least its credit
// at x*, so E[(C − k)+] = Σ w·E[(c − c(x*))+] + (C(x*) − k)·P(X > x*).
type ag35CombinedCredit struct {
	options []projection.IndexCreditOption // one term, one market: the lead's first
	weights []float64
	// parts are each integration cell's credit by strategy, in options'
	// order: the credits on that cell's one index level (the transition's).
	parts [][]float64
}

// newAG35CombinedTransition is the distribution integration's transition
// on credit c, with cells integration cells.
func newAG35CombinedTransition(c *ag35CombinedCredit, cells int) (ag35Transition, error) {
	o := c.options[0]
	df := math.Pow(1+o.RiskFree, -o.Years)
	outcomes, levels := c.outcomesAt(cells)
	c.parts = make([][]float64, len(levels))
	for j, x := range levels {
		c.parts[j] = make([]float64, len(c.options))
		for i := range c.options {
			c.parts[j][i] = ag35PartCredit(&c.options[i], x)
		}
	}
	t := ag35Transition{option: o, combined: c, discount: df, mean: c.value() / df, least: c.least(), most: c.most(), outcomes: outcomes}
	return t, t.validate()
}

// ag35ConstantCredit is the credit of an option that does not move with
// the index, as the option pricer reads it (no multiplier; a formula with no
// participation), and whether it is one.
func ag35ConstantCredit(o *projection.IndexCreditOption) (float64, bool) {
	if o.Multiplier == 0 {
		return 0, true
	}
	if o.Participation <= 0 && o.Trigger == nil {
		return ag35Credit(*o, 1), true
	}
	return 0, false
}

// partCredit is one option's credit at index level x (the right limit at a
// trigger's level).
func ag35PartCredit(o *projection.IndexCreditOption, x float64) float64 {
	if c, ok := ag35ConstantCredit(o); ok {
		return c
	}
	return ag35Credit(*o, x)
}

// ag35Kinks are the index levels at which an option's credit changes form:
// a formula's floor and cap, a trigger's level.
func ag35Kinks(o *projection.IndexCreditOption) []float64 {
	if _, ok := ag35ConstantCredit(o); ok {
		return nil
	}
	if o.Trigger != nil {
		return []float64{1 + o.TriggerLevel}
	}
	lo := 1 + (o.Spread+o.Floor)/o.Participation
	if o.SpreadFirst {
		lo = 1 + o.Spread + o.Floor/o.Participation
	}
	if o.Cap == nil {
		return []float64{lo}
	}
	hi := 1 + (o.Spread+*o.Cap)/o.Participation
	if o.SpreadFirst {
		hi = 1 + o.Spread + *o.Cap/o.Participation
	}
	return []float64{lo, hi}
}

// edges are 0 and the combined credit's kinks above 0, in order: the
// credit is affine between consecutive edges and above the last.
func (c *ag35CombinedCredit) edges() []float64 {
	out := []float64{0}
	for i := range c.options {
		if c.weights[i] == 0 {
			continue
		}
		for _, x := range ag35Kinks(&c.options[i]) {
			if x > 0 {
				out = append(out, x)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// inside is a point strictly between edge lo and the next edge hi (+Inf
// above the last).
func inside(lo, hi float64) float64 {
	switch {
	case math.IsInf(hi, 1):
		return 2*lo + 1
	case lo == 0:
		return hi / 2
	}
	return (lo + hi) / 2
}

// credit is the combined credit at index level x.
func (c *ag35CombinedCredit) credit(x float64) float64 {
	s := 0.0
	for i := range c.options {
		s += c.weights[i] * ag35PartCredit(&c.options[i], x)
	}
	return s
}

// linear reports whether option o's credit is affine with positive slope
// at index level x, between its floor and cap.
func ag35Linear(o *projection.IndexCreditOption, x float64) bool {
	if _, ok := ag35ConstantCredit(o); ok || o.Trigger != nil {
		return false
	}
	k := ag35Kinks(o)
	return x > k[0] && (len(k) == 1 || x < k[1])
}

// slope is the combined credit's slope in the index at level x, between
// kinks.
func (c *ag35CombinedCredit) slope(x float64) float64 {
	s := 0.0
	for i := range c.options {
		if o := &c.options[i]; ag35Linear(o, x) {
			s += c.weights[i] * o.Participation * o.Multiplier
		}
	}
	return s
}

// affine is the combined credit as an affine function of the index on the
// piece holding level x.
func (c *ag35CombinedCredit) affine(x float64) func(float64) float64 {
	a, b := 0.0, 0.0
	for i := range c.options {
		o := &c.options[i]
		if !ag35Linear(o, x) {
			a += c.weights[i] * ag35PartCredit(o, x)
			continue
		}
		intercept := -o.Participation - o.Spread
		if o.SpreadFirst {
			intercept = -o.Participation * (1 + o.Spread)
		}
		a += c.weights[i] * intercept * o.Multiplier
		b += c.weights[i] * o.Participation * o.Multiplier
	}
	return func(y float64) float64 { return a + b*y }
}

// value is the market value of the whole term's combined credit.
func (c *ag35CombinedCredit) value() float64 {
	s := 0.0
	for i := range c.options {
		if c.weights[i] != 0 {
			s += c.weights[i] * c.options[i].Value()
		}
	}
	return s
}

// least and most bound the combined credit below and above.
func (c *ag35CombinedCredit) least() float64 {
	s := 0.0
	for i := range c.options {
		o := &c.options[i]
		if x, ok := ag35ConstantCredit(o); ok {
			s += c.weights[i] * x
		} else {
			s += c.weights[i] * o.Floor * o.Multiplier
		}
	}
	return s
}

func (c *ag35CombinedCredit) most() float64 {
	s := 0.0
	for i := range c.options {
		o, w := &c.options[i], c.weights[i]
		if w == 0 {
			continue
		}
		x, ok := ag35ConstantCredit(o)
		switch {
		case ok:
		case o.Trigger != nil:
			x = max(o.Floor, *o.Trigger) * o.Multiplier
		case o.Cap != nil:
			x = *o.Cap * o.Multiplier
		default:
			return math.Inf(1)
		}
		s += w * x
	}
	return s
}

// callValue is the market value of max(combined credit − k, 0).
func (c *ag35CombinedCredit) callValue(k float64) float64 {
	o := c.options[0]
	edges := c.edges()
	at := -1.0 // the index level x* at which the credit first exceeds k
	for i, lo := range edges {
		hi := math.Inf(1)
		if i+1 < len(edges) {
			hi = edges[i+1]
		}
		from := c.credit(lo) // the right limit at lo
		if from > k {
			at = lo
			break
		}
		if b := c.slope(inside(lo, hi)); b > 0 {
			if x := lo + (k-from)/b; x < hi {
				at = x
				break
			}
		}
	}
	switch {
	case at < 0:
		return 0
	case at == 0:
		return max(c.value()-k*math.Pow(1+o.RiskFree, -o.Years), 0)
	}
	v := 0.0
	for i := range c.options {
		p := &c.options[i]
		if _, ok := ag35ConstantCredit(p); ok || c.weights[i] == 0 {
			continue
		}
		v += c.weights[i] * p.CallValue(ag35PartCredit(p, at))
	}
	one := 1.0
	digital := projection.IndexCreditOption{Years: o.Years, Spot: o.Spot, RiskFree: o.RiskFree, DividendYield: o.DividendYield, Volatility: o.Volatility,
		Multiplier: 1, Trigger: &one, TriggerLevel: at - 1}
	return v + (c.credit(at)-k)*digital.Value()
}

// outcomesAt are the combined credit's integration cells: an atom on each
// piece where it is flat, and on each piece where it rises cells in
// proportion to the piece's probability (at least one each; cells/2 in
// all, as one strategy's), two moment-matched points each; and each
// cell's index level, at which every strategy's own credit is read.
func (c *ag35CombinedCredit) outcomesAt(cells int) ([]ag35CreditOutcome, []float64) {
	o := c.options[0]
	sd := o.Volatility * math.Sqrt(o.Years)
	fwd := ag35Forward(o)
	if sd == 0 {
		return []ag35CreditOutcome{{c.credit(fwd), 1}}, []float64{fwd}
	}
	cdf := func(k float64) float64 {
		switch {
		case k <= 0:
			return 0
		case math.IsInf(k, 1):
			return 1
		}
		return ag35Normal((math.Log(k/fwd) + sd*sd/2) / sd)
	}
	edges := c.edges()
	type piece struct{ pl, ph, x float64 }
	pieces := make([]piece, len(edges))
	rising := 0.0
	for i, lo := range edges {
		hi := math.Inf(1)
		if i+1 < len(edges) {
			hi = edges[i+1]
		}
		pieces[i] = piece{cdf(lo), cdf(hi), inside(lo, hi)}
		if c.slope(pieces[i].x) > 0 {
			rising += pieces[i].ph - pieces[i].pl
		}
	}
	half := max(cells/2, 1)
	out := make([]ag35CreditOutcome, 0, cells+2*len(pieces))
	levels := make([]float64, 0, cap(out))
	for _, p := range pieces {
		if p.ph <= p.pl {
			continue
		}
		if c.slope(p.x) <= 0 {
			out = append(out, ag35CreditOutcome{c.credit(p.x), p.ph - p.pl})
			levels = append(levels, p.x)
			continue
		}
		n := max(int(math.Round(float64(half)*(p.ph-p.pl)/rising)), 1)
		affine := c.affine(p.x)
		out = ag35LognormalCells(out, fwd, sd, p.pl, p.ph, n, func(x float64) float64 {
			levels = append(levels, x)
			return affine(x)
		})
	}
	return out, levels
}
