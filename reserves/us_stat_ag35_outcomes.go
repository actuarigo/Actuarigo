package reserves

import (
	"github.com/actuarigo/actuarigo/internal/numeric"
	"github.com/actuarigo/actuarigo/projection"
	"math"
)

// ag35CreditOutcome is a credit quadrature node and its probability.
type ag35CreditOutcome struct{ Credit, Probability float64 }

func ag35Normal(x float64) float64 { return 0.5 * math.Erfc(-x/math.Sqrt2) }

func ag35Credit(o projection.IndexCreditOption, x float64) float64 {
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

// ag35Forward is the index's forward at the term's end, per unit of its
// level at the term's start: S × ((1 + r) / (1 + d))^T, the risk-free rate
// and the dividend yield annual effective.
func ag35Forward(o projection.IndexCreditOption) float64 {
	return o.Spot * math.Pow((1+o.RiskFree)/(1+o.DividendYield), o.Years)
}

// Outcomes integrates the credit against a lognormal index. Each continuous
// continuous cell stores two points matching its first two moments; the
// cell width affects later nonlinear payoffs, which require grid convergence.
// This is a deterministic approximation to the distribution, not Monte Carlo.
func ag35CreditOutcomes(o projection.IndexCreditOption, cells int) []ag35CreditOutcome {
	sd := o.Volatility * math.Sqrt(o.Years)
	fwd := ag35Forward(o)
	if sd == 0 || o.Multiplier == 0 || (o.Participation <= 0 && o.Trigger == nil) {
		return []ag35CreditOutcome{{ag35Credit(o, fwd), 1}}
	}
	cdf := func(k float64) float64 {
		if k <= 0 {
			return 0
		}
		return ag35Normal((math.Log(k/fwd) + sd*sd/2) / sd)
	}
	if o.Trigger != nil {
		prob := cdf(1 + o.TriggerLevel)
		return []ag35CreditOutcome{{o.Floor * o.Multiplier, prob}, {max(o.Floor, *o.Trigger) * o.Multiplier, 1 - prob}}
	}
	lo := 1 + (o.Spread+o.Floor)/o.Participation
	hi := math.Inf(1)
	if o.SpreadFirst {
		lo = 1 + o.Spread + o.Floor/o.Participation
	}
	if o.Cap != nil {
		hi = 1 + (o.Spread+*o.Cap)/o.Participation
		if o.SpreadFirst {
			hi = 1 + o.Spread + *o.Cap/o.Participation
		}
	}
	pl, ph := cdf(lo), cdf(hi)
	out := make([]ag35CreditOutcome, 0, cells+2)
	cells = max(cells/2, 1)
	if pl > 0 {
		out = append(out, ag35CreditOutcome{o.Floor * o.Multiplier, pl})
	}
	// The first lognormal moment over normal quantiles a..b is
	// forward * (Phi(b-sd)-Phi(a-sd)). Credit is affine on this interval.
	intercept := -o.Participation - o.Spread
	if o.SpreadFirst {
		intercept = -o.Participation * (1 + o.Spread)
	}
	out = ag35LognormalCells(out, fwd, sd, pl, ph, cells, func(x float64) float64 { return (o.Participation*x + intercept) * o.Multiplier })
	if ph < 1 {
		out = append(out, ag35CreditOutcome{*o.Cap * o.Multiplier, 1 - ph})
	}
	return out
}

// ag35LognormalCells appends to out cells quadrature cells of equal
// probability between the index's cumulative probabilities pl and ph (the
// lognormal index at forward fwd, log standard deviation sd), on which the
// credit is the affine credit(x) of the index x: each cell stores two
// points matching the index's first two moments over it.
func ag35LognormalCells(out []ag35CreditOutcome, fwd, sd, pl, ph float64, cells int, credit func(x float64) float64) []ag35CreditOutcome {
	quantile := func(p float64) float64 { return math.Sqrt2 * math.Erfinv(2*p-1) }
	a := quantile(pl)
	for i := 0; i < cells && ph > pl; i++ {
		left := pl + (ph-pl)*float64(i)/float64(cells)
		right := pl + (ph-pl)*float64(i+1)/float64(cells)
		b := quantile(right)
		prob := right - left
		mean := fwd * (normalInterval(a-sd, b-sd)) / prob
		second := fwd * fwd * math.Exp(sd*sd) * normalInterval(a-2*sd, b-2*sd) / prob
		xlo := fwd * math.Exp(sd*a-sd*sd/2)
		xhi := fwd * math.Exp(sd*b-sd*sd/2)
		low, high, w := numeric.TwoMomentPoints(xlo, xhi, mean, max(second-mean*mean, 0))
		out = append(out, ag35CreditOutcome{credit(low), prob * w})
		if w < 1 {
			out = append(out, ag35CreditOutcome{credit(high), prob * (1 - w)})
		}
		a = b
	}
	return out
}

func normalInterval(a, b float64) float64 {
	if a >= 0 {
		return .5 * (math.Erfc(a/math.Sqrt2) - math.Erfc(b/math.Sqrt2))
	}
	return ag35Normal(b) - ag35Normal(a)
}
