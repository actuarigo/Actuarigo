package generate

// The forward generator: the starting curve rolled forward on its implied
// forwards ("rates follow the forwards"), with parallel shifts around it.
//
// The starting curve is converted to annual effective spots s(m) by month
// (scenarios.AnnualSpots, the asset curve's conversion), extended beyond
// its last term at its last one-month forward (flat forward). At month t,
// the curve for term τ months is the forward
//
//	f(t, τ) = [(1 + s(t+τ))^((t+τ)/12) / (1 + s(t))^(t/12)]^(12/τ) − 1
//
// (D(t + τ)/D(t) as a discount factor), quoted back in the starting curve's
// own terms (quote, curve.go): a par curve gives par yields, at its
// compounding, so a liability rate source reading "the 10y" reads the same
// kind of rate it reads in the base file. Scenario k adds shifts[k−1] to
// every quoted rate, then applies the floor. The output's rates block is
// the starting curve's.

import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/scenarios"
)

type forwardGen struct {
	c    *Config
	disc []float64
}

func newForward(c *Config) (Generator, error) {
	d, err := discounts(c.Curve, c.Months+longestTerm(c.Curve.Tenors))
	if err != nil {
		return nil, fmt.Errorf("starting_curve: %w", err)
	}
	return &forwardGen{c: c, disc: d}, nil
}

func (g *forwardGen) Name() string { return "forward" }

func (g *forwardGen) Plan() Plan {
	return Plan{
		Generator: "forward",
		Scenarios: len(g.c.Forward.Shifts),
		Months:    g.c.Months,
		Tenors:    g.c.Curve.Tenors,
		Rates:     g.c.Curve.Rates,
		Note:      fmt.Sprintf("forward curve with parallel shifts %v (scenario k = shift k)", g.c.Forward.Shifts),
	}
}

func (g *forwardGen) Generate(k int, out *ScenarioBuf) error {
	shift := g.c.Forward.Shifts[k-1]
	for t := 0; t <= g.c.Months; t++ {
		disc := scenarios.ForwardCurve(g.disc, t)
		for j, tn := range g.c.Curve.Tenors {
			r := quote(g.c.Curve.Rates, tn.Months, disc) + shift
			if f := g.c.Forward.Floor; f != nil {
				r = max(r, *f)
			}
			if err := checkFinite(r, fmt.Sprintf("month %d %s rate", t, tn.Label)); err != nil {
				return err
			}
			out.Rates[t][j] = r
		}
	}
	return nil
}

// forwardSpot is f(t, τ) as an annual effective rate, for tests and the
// check script's formula.
func forwardSpot(disc []float64, t, tau int) float64 {
	return math.Pow(disc[t]/disc[t+tau], 12/float64(tau)) - 1
}
