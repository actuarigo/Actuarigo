package projection

import "math"

// IndexCreditOption prices a credit on a normalized index,
// using the same call-spread pricer as the option-budget renewal solver.
// Spot is the current index divided by the term-start index. Rates are
// annual effective, the dividend yield too (its continuous yield is
// ln(1 + DividendYield), as in the renewal pricer). Floor and Cap are credits for the whole term.
type IndexCreditOption struct {
	Years, Spot, RiskFree, DividendYield, Volatility float64
	Floor, Participation, Spread, Multiplier         float64
	Cap                                              *float64
	SpreadFirst                                      bool
	// Trigger nil is the cap/participation/spread formula; otherwise it is
	// the credit paid when the term return reaches TriggerLevel.
	Trigger      *float64
	TriggerLevel float64
	Aggregate    *IndexAggregate
}

// Value is the present market value per unit of account value of the
// entire term's credit, including its guaranteed floor.
func (o IndexCreditOption) Value() float64 {
	p := optionPricer{flatSigma: o.Volatility, spot: o.Spot, years: o.Years, r: math.Log1p(o.RiskFree), q: math.Log1p(o.DividendYield)}
	if o.Aggregate != nil {
		law := o.aggregateIndex()
		p.aggregate = &law
	}
	df := math.Exp(-p.r * o.Years)
	if o.Participation <= 0 && o.Trigger == nil {
		return df * o.credit(1)
	}
	if o.Trigger != nil {
		strike := 1 + o.TriggerLevel
		fwd := o.Spot * math.Exp((p.r-p.q)*o.Years)
		prob := 0.0
		sd := o.Volatility * math.Sqrt(o.Years)
		if p.aggregate != nil {
			prob = p.aggregate.probabilityAbove(strike)
		} else if strike <= 0 {
			prob = 1
		} else if sd == 0 {
			if fwd >= strike {
				prob = 1
			}
		} else {
			prob = stdNormal((math.Log(fwd/strike) - sd*sd/2) / sd)
		}
		return df * o.Multiplier * (o.Floor + max(*o.Trigger-o.Floor, 0)*prob)
	}
	cp := 0.0
	if o.Cap != nil {
		cp = *o.Cap
	}
	k := renewalKey{floor: o.Floor, spreadFirst: o.SpreadFirst, multiplier: o.Multiplier}
	cost, err := k.cost(p, cp, o.Cap != nil, o.Participation, o.Spread)
	if err != nil {
		// The analytic float-valued API propagates invalid pricing as NaN;
		// renewal solves return the contextual error to their caller.
		return math.NaN()
	}
	return df*o.Floor*o.Multiplier + cost
}

// CallValue is the market value of max(whole-term credit - strike, 0).
// Raising the guaranteed credit floor shifts the call strikes; no sampling
// or quadrature is needed, including for trigger credits and zero volatility.
func (o IndexCreditOption) CallValue(strike float64) float64 {
	df := math.Pow(1+o.RiskFree, -o.Years)
	if o.Multiplier == 0 {
		return max(-strike, 0) * df
	}
	if o.Participation <= 0 && o.Trigger == nil {
		return max(o.credit(1)-strike, 0) * df
	}
	if strike <= o.Floor*o.Multiplier {
		return max(o.Value()-strike*df, 0)
	}
	if o.Cap != nil && o.Trigger == nil && strike >= *o.Cap*o.Multiplier {
		return 0
	}
	o.Floor = strike / o.Multiplier
	return max(o.Value()-strike*df, 0)
}

func (o IndexCreditOption) credit(x float64) float64 {
	c := o.Floor
	if o.Trigger != nil {
		if x >= 1+o.TriggerLevel {
			c = max(c, *o.Trigger)
		}
	} else {
		v := o.Participation*(x-1) - o.Spread
		if o.SpreadFirst {
			v = o.Participation * (x - 1 - o.Spread)
		}
		c = max(c, v)
		if o.Cap != nil {
			c = min(c, *o.Cap)
		}
	}
	return c * o.Multiplier
}

// IndexAggregate describes a credit on monthly index observations. When
// MonthlySum is false, Sum is the observed sum of normalized index levels.
// Otherwise Sum is the observed capped return sum, and Cap is a monthly cap.
type IndexAggregate struct {
	Months, Observed int
	Sum, Cap         float64
	MonthlySum       bool
}

// aggregateIndex is the affine law offset + direction*X, with X lognormal.
// It uses the renewal pricer's arithmetic-average moments and Black formula.
// For a monthly sum, X is the sum of independent monthly cap deficits. The
// capped-month deficit's first two moments are exact, then matched to a
// lognormal term deficit, retaining the term's maximum return.
type aggregateIndex struct {
	offset, direction, forward, deviation float64
}

func (o IndexCreditOption) aggregateIndex() aggregateIndex {
	a := o.Aggregate
	drift := math.Log1p(o.RiskFree) - math.Log1p(o.DividendYield)
	if !a.MonthlySum {
		mean, second := averageIndexMoments(a.Months, drift, o.Volatility)
		m2 := math.Max(second/(mean*mean), 1)
		total := float64(a.Months + a.Observed)
		return aggregateIndex{
			offset: a.Sum / total, direction: 1,
			forward:   o.Spot * mean * float64(a.Months) / total,
			deviation: math.Sqrt(math.Log(m2)),
		}
	}
	h := 1 + a.Cap
	f := math.Exp(drift / 12)
	sd := o.Volatility / math.Sqrt(12)
	m1, m2 := 0.0, 0.0
	if sd == 0 {
		m1 = max(h-f, 0)
		m2 = m1 * m1
	} else if h > 0 {
		c := (math.Log(h/f) + sd*sd/2) / sd
		p := stdNormal(c)
		first := f * stdNormal(c-sd)
		second := f * f * math.Exp(sd*sd) * stdNormal(c-2*sd)
		m1 = max(h*p-first, 0)
		m2 = max(h*h*p-2*h*first+second, m1*m1)
	}
	n := float64(a.Months)
	deviation := 0.0
	if sd != 0 && m1 > 0 {
		deviation = math.Sqrt(math.Log1p(max(m2/(m1*m1)-1, 0) / n))
	}
	return aggregateIndex{offset: 1 + a.Sum + n*a.Cap, direction: -1, forward: n * m1, deviation: deviation}
}

func (a aggregateIndex) call(strike float64) float64 {
	if a.deviation == 0 || a.forward == 0 {
		return max(a.offset+a.direction*a.forward-strike, 0)
	}
	if a.direction > 0 {
		k := strike - a.offset
		if k <= 0 {
			return a.forward - k
		}
		return black(a.forward, k, a.deviation)
	}
	k := a.offset - strike
	if k <= 0 {
		return 0
	}
	// Black put via its two tail terms, to avoid a difference of large calls.
	d2 := (math.Log(a.forward/k) - a.deviation*a.deviation/2) / a.deviation
	return max(k*stdNormal(-d2)-a.forward*stdNormal(-d2-a.deviation), 0)
}

func (a aggregateIndex) probabilityAbove(strike float64) float64 {
	if a.deviation == 0 || a.forward == 0 {
		if a.offset+a.direction*a.forward >= strike {
			return 1
		}
		return 0
	}
	k := (strike - a.offset) / a.direction
	if k <= 0 {
		if a.direction > 0 {
			return 1
		}
		return 0
	}
	z := (math.Log(a.forward/k) - a.deviation*a.deviation/2) / a.deviation
	return stdNormal(a.direction * z)
}

// AggregateCreditAt returns a credit as a function of a standard-normal
// quantile, for the distribution applied to subsequent account payments.
func (o IndexCreditOption) AggregateCreditAt() func(float64) float64 {
	a := o.aggregateIndex()
	return func(z float64) float64 {
		x := a.forward * math.Exp(a.deviation*z-a.deviation*a.deviation/2)
		return o.credit(a.offset + a.direction*x)
	}
}
