package generate

// Curve arithmetic the deterministic generators share: a starting curve as
// discount factors by month, and a curve of forward discount factors quoted
// back in the starting curve's own terms (spot or par, at its compounding).

import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/scenarios"
)

// discounts are the starting curve's discount factors D(m), m = 0 to
// through months, on the annual effective spots of scenarios.AnnualSpots
// (the asset curve's conversion), flat forward beyond the last term
// (scenarios.Discounts).
func discounts(c Curve, through int) ([]float64, error) {
	spots, err := scenarios.AnnualSpots(c.Tenors, c.Values, c.Rates)
	if err != nil {
		return nil, err
	}
	return scenarios.Discounts(spots, through), nil
}

// startDiscounts are the config's starting discount factors through its
// months plus the curve's longest term: on Spots when the config gives
// them (an extrapolated market curve), else on the curve's tenors.
func (c *Config) startDiscounts() ([]float64, error) {
	through := c.Months + longestTerm(c.Curve.Tenors)
	if c.Spots != nil {
		return scenarios.Discounts(c.Spots, through), nil
	}
	return discounts(c.Curve, through)
}

// startQuotes are month 0's rates at the curve's tenors: the curve's own
// values, or, when the config gives Spots, those spots quoted back in the
// curve's terms (beyond the last liquid point the extrapolated rate, not
// the market's quote).
func (c *Config) startQuotes(disc []float64) []float64 {
	if c.Spots == nil {
		return c.Curve.Values
	}
	out := make([]float64, len(c.Curve.Tenors))
	for j, tn := range c.Curve.Tenors {
		out[j] = quote(c.Curve.Rates, tn.Months, scenarios.ForwardCurve(disc, 0))
	}
	return out
}

// quote is scenarios.Quote.
func quote(def scenarios.RateDefinition, term int, disc func(int) float64) float64 {
	return scenarios.Quote(def, term, disc)
}

// longestTerm is the longest term quote reads at a tenor: par reads up to
// the next multiple of 6 months.
func longestTerm(tenors []scenarios.Tenor) int {
	return (tenors[len(tenors)-1].Months + 5) / 6 * 6
}

// checkFinite is an error for a value that is not a finite number: a curve
// that cannot be quoted.
func checkFinite(v float64, what string) error {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("%s is not a finite number: check the starting curve", what)
	}
	return nil
}
