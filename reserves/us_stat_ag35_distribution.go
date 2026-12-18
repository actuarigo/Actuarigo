package reserves

// PRODUCT: FIA; VALUATION BASIS: AG35 CARVM-UMV distribution integration.
// REGULATORY REGIME: US statutory (NAIC), not vetted.
// Simplifications to review: a flat
// lognormal index with independent resets; one held strategy, or several on
// one index and one term as one combined credit. Single-reset
// option values use closed forms. Successive resets use moment-matched
// probability cells and a compressed one-dimensional distribution: this is
// numerical integration, not an exact multi-reset solution. Check convergence
// by increasing grid_points and integration_points for the contract valued.
// Several strategies on one index keep each account value point's own mix
// of the strategies (ag35Mix): each reset credits every strategy its own
// credit on the one index outcome, so strategies whose credits differ drift
// apart along each path; compression keeps each bucket's balance-weighted
// mix.

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/internal/numeric"
	"github.com/actuarigo/actuarigo/projection"
)

type ag35Point struct{ value, probability float64 }

type ag35Transition struct {
	option projection.IndexCreditOption
	// combined is the credit of several strategies on one index and one
	// term (us_stat_ag35_strategies.go) that replaces option's; nil for one
	// strategy.
	combined                    *ag35CombinedCredit
	discount, mean, least, most float64
	outcomes                    []ag35CreditOutcome
	meanOnly                    bool
}

func newAG35Transition(o projection.IndexCreditOption, cells int) (ag35Transition, error) {
	df := math.Pow(1+o.RiskFree, -o.Years)
	least := o.Floor * o.Multiplier
	most := math.Inf(1)
	if o.Trigger != nil {
		most = max(o.Floor, *o.Trigger) * o.Multiplier
	} else if o.Cap != nil {
		most = *o.Cap * o.Multiplier
	}
	t := ag35Transition{option: o, discount: df, mean: o.Value() / df, least: least, most: most, outcomes: ag35CreditOutcomes(o, cells)}
	return t, t.validate()
}

// The first aggregate reset uses the whole one-term option law. The law
// of later resets is replaced with the mean credit, leaving just one
// stochastic reset on this distribution.
func newAG35AggregateTransition(o projection.IndexCreditOption, cells int, meanOnly bool) (ag35Transition, error) {
	df := math.Pow(1+o.RiskFree, -o.Years)
	t := ag35Transition{option: o, discount: df, mean: o.Value() / df, least: o.Floor * o.Multiplier, most: math.Inf(1), meanOnly: meanOnly}
	if o.Trigger != nil {
		t.most = max(o.Floor, *o.Trigger) * o.Multiplier
	} else if o.Cap != nil {
		t.most = *o.Cap * o.Multiplier
	} else if o.Aggregate.MonthlySum {
		maxReturn := o.Aggregate.Sum + float64(o.Aggregate.Months)*o.Aggregate.Cap
		t.most = max(o.Floor, maxReturn) * o.Multiplier
	}
	if meanOnly || o.Volatility == 0 {
		t.meanOnly = true
		t.outcomes = []ag35CreditOutcome{{t.mean, 1}}
	} else {
		credit := o.AggregateCreditAt()
		t.outcomes = make([]ag35CreditOutcome, cells)
		for i := range t.outcomes {
			u := (float64(i) + .5) / float64(cells)
			t.outcomes[i] = ag35CreditOutcome{credit(math.Sqrt2 * math.Erfinv(2*u-1)), 1 / float64(cells)}
		}
	}
	return t, t.validate()
}

// validate checks a transition's credit mean and integration cells.
func (t *ag35Transition) validate() error {
	if math.IsNaN(t.mean) || math.IsInf(t.mean, 0) {
		return fmt.Errorf("non-finite indexed credit mean")
	}
	mass := 0.0
	for _, c := range t.outcomes {
		if math.IsNaN(c.Credit) || math.IsInf(c.Credit, 0) || math.IsNaN(c.Probability) || math.IsInf(c.Probability, 0) || c.Probability < 0 {
			return fmt.Errorf("non-finite or invalid indexed credit integration cell")
		}
		mass += c.Probability
	}
	if math.Abs(mass-1) > 1e-10 {
		return fmt.Errorf("indexed credit integration mass %v, expected 1", mass)
	}
	return nil
}

// call is E[(max(principal*(1+credit)-cost,0)-strike)+]. A shifted
// credit-call prices account fees, depletion and a crossing minimum exactly.
func (t *ag35Transition) call(principal, cost, strike float64) float64 {
	if principal <= 0 {
		return 0
	}
	k := (cost+strike)/principal - 1
	if t.meanOnly {
		return max(principal*(1+t.mean)-cost-strike, 0)
	}
	if k <= t.least {
		return max(principal*(1+t.mean)-cost-strike, 0)
	}
	if k >= t.most {
		return 0
	}
	if t.combined != nil {
		return principal * t.combined.callValue(k) / t.discount
	}
	return principal * t.option.CallValue(k) / t.discount
}

// callMix is call on a combined transition at the strategies' mix w (the
// shares of the account point's indexed accounts) in place of the
// transition's own weights.
func (t *ag35Transition) callMix(w []float64, principal, cost, strike float64) float64 {
	if principal <= 0 {
		return 0
	}
	c := ag35CombinedCredit{options: t.combined.options, weights: w}
	mean := c.value() / t.discount
	k := (cost+strike)/principal - 1
	if k <= c.least() {
		return max(principal*(1+mean)-cost-strike, 0)
	}
	if k >= c.most() {
		return 0
	}
	return principal * c.callValue(k) / t.discount
}

// ag35Mix is each account point's mix of several strategies on one index
// (the strategies' shares of the point's indexed accounts), parallel to
// the distribution's points (work: to its work).
type ag35Mix struct{ points, work [][]float64 }

// pointCall is the transition's call on the distribution's point i (its
// mix, with several strategies).
func (d *ag35Distribution) pointCall(t *ag35Transition, i int, principal, cost, strike float64) float64 {
	if d.mix != nil && t.combined != nil {
		return t.callMix(d.mix.points[i], principal, cost, strike)
	}
	return t.call(principal, cost, strike)
}

type ag35Symbolic struct {
	principal, cost float64
	transition      *ag35Transition
}

type ag35MergeCursor struct {
	point        ag35Point
	parent, cell int
}

type ag35MinimumPoints struct{ points, work []float64 }

type ag35Distribution struct {
	merge        []ag35MergeCursor
	points, work []ag35Point
	minimum      *ag35MinimumPoints
	mix          *ag35Mix // nil: one strategy, or one mix throughout
	grid         int
	// Until a second random reset, retain the original call representation.
	// Deterministic fees and withdrawals between elections remain affine,
	// so every one-reset benefit is priced without discretization error.
	symbolic *ag35Symbolic
	resets   int
}

func newAG35Distribution(a float64, grid, cells int) *ag35Distribution {
	return &ag35Distribution{points: append(make([]ag35Point, 0, grid), ag35Point{a, 1}), work: make([]ag35Point, 0, grid*(cells+2)), grid: grid, merge: make([]ag35MergeCursor, 0, cells+2)}
}

func (d *ag35Distribution) call(t *ag35Transition, before, after, strike float64) float64 {
	return d.callWithFee(t, before, after, 1, strike)
}

func (d *ag35Distribution) callWithFee(t *ag35Transition, before, after, scale, strike float64) float64 {
	if t != nil && t.meanOnly {
		growth := 1 + t.mean
		t, before, scale = nil, before*growth, scale*growth
	}
	if t == nil && d.symbolic != nil {
		x := d.symbolic
		return x.transition.call(x.principal*scale, x.cost*scale+before+after, strike)
	}
	sum := 0.0
	for i, p := range d.points {
		a := max(p.value*scale-before, 0)
		v := max(a-after-strike, 0)
		if t != nil {
			v = d.pointCall(t, i, a, after, strike)
		}
		sum += p.probability * v
	}
	return sum
}

func (d *ag35Distribution) step(t *ag35Transition, before, after float64) {
	d.stepWithFee(t, before, after, 1)
}

func (d *ag35Distribution) stepWithFee(t *ag35Transition, before, after, scale float64) {
	if t != nil && t.meanOnly {
		growth := 1 + t.mean
		t, before, scale = nil, before*growth, scale*growth
	}
	if t == nil {
		for i := range d.points {
			d.points[i].value = max(d.points[i].value*scale-before-after, 0)
		}
		if d.symbolic != nil {
			d.symbolic.principal *= scale
			d.symbolic.cost = d.symbolic.cost*scale + (before + after)
		}
		return
	}
	if d.resets == 0 && len(d.points) == 1 {
		d.symbolic = &ag35Symbolic{max(d.points[0].value*scale-before, 0), after, t}
	} else {
		d.symbolic = nil
	}
	d.resets++
	// Apply the common pre-credit transformation once per account point.
	// Each credit cell then reads that same adjusted principal.
	if before != 0 || scale != 1 {
		for i := range d.points {
			p := &d.points[i]
			p.value = max(p.value*scale-before, 0)
		}
	}
	d.work = d.work[:0]
	if d.minimum != nil {
		d.minimum.work = d.minimum.work[:0]
	}
	if d.mix != nil && t.combined != nil {
		d.stepMix(t, after)
		d.compress()
		return
	}
	d.merge = d.merge[:0]
	// Each credit cell maps the ordered account grid monotonically. Merge
	// those sorted lists rather than sorting their Cartesian product.
	point := func(parent, cell int) ag35Point {
		p, c := d.points[parent], t.outcomes[cell]
		return ag35Point{max(p.value*(1+c.Credit)-after, 0), p.probability * c.Probability}
	}
	less := func(a, b ag35MergeCursor) bool {
		if a.point.value != b.point.value {
			return a.point.value < b.point.value
		}
		if a.parent != b.parent {
			return a.parent < b.parent
		}
		return a.cell < b.cell
	}
	for cell, c := range t.outcomes {
		if c.Probability <= 0 {
			continue
		}
		d.merge = append(d.merge, ag35MergeCursor{point(0, cell), 0, cell})
		i := len(d.merge) - 1
		for i > 0 {
			parent := (i - 1) / 2
			if !less(d.merge[i], d.merge[parent]) {
				break
			}
			d.merge[i], d.merge[parent] = d.merge[parent], d.merge[i]
			i = parent
		}
	}
	for len(d.merge) > 0 {
		next := d.merge[0]
		d.work = append(d.work, next.point)
		if d.minimum != nil {
			d.minimum.work = append(d.minimum.work, d.minimum.points[next.parent])
		}
		next.parent++
		if next.parent < len(d.points) {
			next.point = point(next.parent, next.cell)
			d.merge[0] = next
		} else {
			d.merge[0] = d.merge[len(d.merge)-1]
			d.merge = d.merge[:len(d.merge)-1]
		}
		i := 0
		for {
			child := 2*i + 1
			if child >= len(d.merge) {
				break
			}
			if child+1 < len(d.merge) && less(d.merge[child+1], d.merge[child]) {
				child++
			}
			if !less(d.merge[child], d.merge[i]) {
				break
			}
			d.merge[i], d.merge[child] = d.merge[child], d.merge[i]
			i = child
		}
	}
	d.compress()
}

// stepMix is the reset of stepWithFee on several strategies' mixes: each
// point's credit on each outcome is its own mix of the strategies' credits
// there, after which the strategies' shares move with their credits. The
// credited points are no longer in order on each outcome, so they are
// sorted (stably, by value).
func (d *ag35Distribution) stepMix(t *ag35Transition, after float64) {
	d.mix.work = d.mix.work[:0]
	type entry struct {
		point   ag35Point
		mix     []float64
		minimum float64
	}
	entries := make([]entry, 0, len(d.points)*len(t.outcomes))
	for parent, p := range d.points {
		w := d.mix.points[parent]
		for cell, c := range t.outcomes {
			if c.Probability <= 0 {
				continue
			}
			credits := t.combined.parts[cell]
			combined := 0.0
			for i, x := range credits {
				combined += w[i] * x
			}
			next := make([]float64, len(w))
			if g := 1 + combined; g > 0 {
				for i, x := range credits {
					next[i] = w[i] * (1 + x) / g
				}
			} else {
				copy(next, w)
			}
			e := entry{point: ag35Point{max(p.value*(1+combined)-after, 0), p.probability * c.Probability}, mix: next}
			if d.minimum != nil {
				e.minimum = d.minimum.points[parent]
			}
			entries = append(entries, e)
		}
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return cmp.Compare(a.point.value, b.point.value) })
	for _, e := range entries {
		d.work = append(d.work, e.point)
		d.mix.work = append(d.mix.work, e.mix)
		if d.minimum != nil {
			d.minimum.work = append(d.minimum.work, e.minimum)
		}
	}
}

// compress stores two moment-matched nodes per probability cell. It
// preserves mass, mean and variance, including atoms, and bounds work at
// grid*integration_points. It does not collapse an already-small grid.
func (d *ag35Distribution) compress() {
	if len(d.work) <= d.grid {
		d.points = append(d.points[:0], d.work...)
		if d.minimum != nil {
			d.minimum.points = append(d.minimum.points[:0], d.minimum.work...)
		}
		if d.mix != nil {
			d.mix.points = append(d.mix.points[:0], d.mix.work...)
		}
		total := 0.0
		for _, p := range d.points {
			total += p.probability
		}
		for i := range d.points {
			d.points[i].probability /= total
		}
		return
	}

	total := 0.0
	for _, p := range d.work {
		total += p.probability
	}
	d.points = d.points[:0]
	if d.minimum != nil {
		d.minimum.points = d.minimum.points[:0]
	}
	if d.mix != nil {
		d.mix.points = d.mix.points[:0]
	}
	if total == 0 {
		return
	}
	buckets := max(d.grid/2, 1)
	target := total / float64(buckets)
	i := 0
	left := d.work[0].probability
	for bucket := 0; bucket < buckets && i < len(d.work); bucket++ {
		mass, moment, second, minimum := 0.0, 0.0, 0.0, 0.0
		var mixed []float64 // the bucket's balance-weighted mix
		balance := 0.0
		if d.mix != nil {
			mixed = make([]float64, len(d.mix.work[i]))
		}
		lo, hi := d.work[i].value, d.work[i].value
		for mass < target && i < len(d.work) {
			take := left
			if bucket < buckets-1 {
				take = min(take, target-mass)
			}
			mass += take
			if d.minimum != nil {
				minimum += take * d.minimum.work[i]
			}
			if d.mix != nil {
				b := take * d.work[i].value
				balance += b
				for m, x := range d.mix.work[i] {
					mixed[m] += b * x
				}
			}
			delta := d.work[i].value - lo
			moment += take * delta
			second += take * delta * delta
			hi = d.work[i].value
			left -= take
			if left <= 0 {
				i++
				if i < len(d.work) {
					left = d.work[i].probability
				}
			}
			if bucket == buckets-1 && i >= len(d.work) {
				break
			}
		}
		if mass <= 0 {
			continue
		}
		mean := lo + moment/mass
		if d.mix != nil {
			if balance > 0 {
				for m := range mixed {
					mixed[m] /= balance
				}
			} else {
				copy(mixed, d.mix.work[max(i-1, 0)])
			}
		}
		low, high, w := numeric.TwoMomentPoints(lo, hi, mean, max(second/mass-math.Pow(moment/mass, 2), 0))
		appendPoint := func(value, prob float64) {
			if prob <= 0 {
				return
			}
			n := len(d.points)
			if n > 0 && d.points[n-1].value == value {
				last := d.points[n-1].probability
				if d.minimum != nil {
					d.minimum.points[n-1] = (d.minimum.points[n-1]*last + minimum/mass*prob) / (last + prob)
				}
				if d.mix != nil {
					merged := slices.Clone(d.mix.points[n-1])
					for m := range merged {
						merged[m] = (merged[m]*last + mixed[m]*prob) / (last + prob)
					}
					d.mix.points[n-1] = merged
				}
				d.points[n-1].probability += prob
			} else {
				d.points = append(d.points, ag35Point{value, prob})
				if d.minimum != nil {
					d.minimum.points = append(d.minimum.points, minimum/mass)
				}
				if d.mix != nil {
					d.mix.points = append(d.mix.points, mixed)
				}
			}
		}
		appendPoint(low, mass/total*w)
		appendPoint(high, mass/total*(1-w))
	}
}

// withdrawMinimum applies the account withdrawal share to the minimum on
// each funded outcome. A depleted account makes no withdrawal.
func (d *ag35Distribution) withdrawMinimum(share, fixed float64) {
	for i, p := range d.points {
		if p.value+fixed > 0 {
			d.minimum.points[i] *= 1 - share
		}
	}
}

func (d *ag35Distribution) withdraw(share float64) {
	for i := range d.points {
		d.points[i].value *= 1 - share
	}
	if d.symbolic != nil {
		d.symbolic.principal *= 1 - share
		d.symbolic.cost *= 1 - share
	}
}

func sameAG35Option(a, b projection.IndexCreditOption) bool {
	capSame := (a.Cap == nil && b.Cap == nil) || (a.Cap != nil && b.Cap != nil && *a.Cap == *b.Cap)
	triggerSame := (a.Trigger == nil && b.Trigger == nil) || (a.Trigger != nil && b.Trigger != nil && *a.Trigger == *b.Trigger)
	a.Cap, b.Cap, a.Trigger, b.Trigger = nil, nil, nil, nil
	return capSame && triggerSame && a == b
}

// A full future term can be reused across monthly valuation points. Partial
// terms, including their observed index and declared rate, are never cached.
type ag35TransitionKey struct {
	option             projection.IndexCreditOption
	cap, trigger       float64
	hasCap, hasTrigger bool
	cells              int
}

func (p *carvmPolicy) ag35FullTransition(o projection.IndexCreditOption, cells int) (ag35Transition, error) {
	key := ag35TransitionKey{option: o, cells: cells}
	if o.Cap != nil {
		key.hasCap = true
		key.cap = *o.Cap
	}
	if o.Trigger != nil {
		key.hasTrigger = true
		key.trigger = *o.Trigger
	}
	key.option.Cap = nil
	key.option.Trigger = nil
	if cached, ok := p.ag35Transitions[key]; ok {
		return cached, nil
	}
	tr, err := newAG35Transition(o, cells)
	if err != nil {
		return tr, err
	}
	if p.ag35Transitions == nil {
		p.ag35Transitions = make(map[ag35TransitionKey]ag35Transition)
	}
	p.ag35Transitions[key] = tr
	return tr, nil
}
