package assets

import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Curve gives an annual effective rate at the end of projection month t
// (0 = the valuation date) for a term in months.
type Curve interface {
	Rate(month, termMonths int) float64
}

// forward is the annual effective forward rate on cv for length months
// starting start months after the end of month, from the spot rates
// r(k) = cv.Rate(month, k):
//
//	((1 + r(start+length))^((start+length)/12) / (1 + r(start))^(start/12))^(12/length) − 1
//
// and r(length) itself for start = 0. Valuation projects a floater's
// coupons that reset after month at these forwards (Bond.valuedRate).
// An invalid rate returns NaN so that price calibration fails.
func forward(cv Curve, month, start, length int) float64 {
	if c, ok := cv.(*monthlyCurve); ok && month > 0 && start > 0 && start <= c.limit {
		// One slot per reset term. A different index length replaces the
		// entry. Only the unadjusted index is shared, before spread and bounds.
		if c.forwards == nil {
			c.forwards = make([]monthlyForward, c.limit+1)
		}
		f := &c.forwards[start]
		if f.month != month || f.length != length {
			f.rate = spotForward(cv, month, start, length)
			f.month, f.length = month, length
		}
		return f.rate
	}
	return spotForward(cv, month, start, length)
}

func spotForward(cv Curve, month, start, length int) float64 {
	end := start + length
	endRate := cv.Rate(month, end)
	if !validAnnualRate(endRate) {
		return math.NaN()
	}
	if start == 0 {
		return endRate
	}
	startRate := cv.Rate(month, start)
	if !validAnnualRate(startRate) {
		return math.NaN()
	}
	grow := math.Pow(1+endRate, float64(end)/12) / math.Pow(1+startRate, float64(start)/12)
	rate := math.Pow(grow, 12/float64(length)) - 1
	if !validAnnualRate(rate) {
		return math.NaN()
	}
	return rate
}

func validAnnualRate(rate float64) bool {
	return rate > -1 && !math.IsInf(rate, 1)
}

// zeroCurve is used when there are no interest rate scenarios: market value
// spreads are then level yields.
type zeroCurve struct{}

func (zeroCurve) Rate(int, int) float64 { return 0 }

// scenarioCurve reads one interest rate scenario, interpolating linearly in
// the term between its tenors and flat beyond the shortest and longest.
//
// The asset curve interpolates because discounting a bond's cash flows and
// resetting a floater need a rate for any term, not just the tenors in the
// file. Liability rate sources (crediting, MVA, dynamic lapse market rates:
// scenarios.RateSource) instead read their tenor exactly and reject a tenor
// the scenario does not have, so a liability rate is always a rate in the
// file.
//
// A file whose rates block says its rates are not annual effective spot
// rates is converted on load (converted, below); the default reads the file
// as is.
type scenarioCurve struct {
	sc     scenarios.Scenario
	defs   []scenarios.Tenor
	tenors []int
	conv   *converted // nil for annual effective spot rates
}

// newScenarioCurve reads scenario of r. A par curve is bootstrapped at every
// month of the scenario here, so a curve that implies a discount factor ≤ 0
// is an error before anything is projected.
func newScenarioCurve(r scenarios.InterestRates, scenario int) (scenarioCurve, error) {
	c := scenarioCurve{sc: r.Scenarios[scenario-1], defs: r.Tenors}
	for _, t := range r.Tenors {
		c.tenors = append(c.tenors, t.Months)
	}
	if !r.Rates.IsAnnualSpot() {
		c.conv = &converted{def: r.Rates}
		if r.Rates.Type == scenarios.RatePar {
			c.conv.byMonth = make([][]float64, len(c.sc.Rates))
			for month := range c.sc.Rates {
				spots, err := c.conv.bootstrap(c, month)
				if err != nil {
					return c, fmt.Errorf("interest rate scenario %d, month %d: %w", scenario, month, err)
				}
				c.conv.byMonth[month] = spots
			}
		}
	}
	return c, nil
}

func (c scenarioCurve) Rate(month, term int) float64 {
	month = max(month, 0)
	if c.conv != nil {
		return c.conv.rate(c, month, term)
	}
	return c.quoted(month, term)
}

// quoted is the file's rate at the term, linear between tenors and flat
// outside them (scenarios.Interpolate).
func (c scenarioCurve) quoted(month, term int) float64 {
	return scenarios.Interpolate(c.defs, c.sc.Rates[min(month, len(c.sc.Rates)-1)], term)
}

// Tenors are the scenario's tenors in months, for key-rate durations.
func (c scenarioCurve) Tenors() []int { return c.tenors }

// converted is a scenario curve whose file gives par yields, or spot rates
// compounded other than annually (scenarios.RateDefinition), as annual
// effective spot rates (scenarios.AnnualSpots), by month (the scenario's
// month: later months repeat the last). A par curve's months are all
// bootstrapped by newScenarioCurve before the curve is used and never
// written after, so reads take no lock.
type converted struct {
	def     scenarios.RateDefinition
	byMonth [][]float64 // by scenario month, annual effective spot by term in months (index term), for par
}

func (v *converted) rate(c scenarioCurve, month, term int) float64 {
	term = max(term, 1)
	if v.def.Type != scenarios.RatePar {
		return scenarios.Compounded(v.def.Compounding, c.quoted(month, term))
	}
	spots := v.byMonth[min(month, len(v.byMonth)-1)]
	return spots[min(term, len(spots)-1)]
}

// bootstrap returns the annual effective spot rates at month by term, from
// 1 month to the longest tenor (rounded up to 6 months).
func (v *converted) bootstrap(c scenarioCurve, month int) ([]float64, error) {
	return scenarios.AnnualSpots(c.defs, c.sc.Rates[month], v.def)
}

// monthlyCurve belongs to one Project call. Only the two bond pricing
// loops use it. Strategies, event hooks and duration bumps still get the
// original curve. Each term carries its month so a sparse or lazy round
// neither fills nor clears unused entries.
type monthlyCurve struct {
	scenarioCurve
	limit     int // largest cached term or forward start, in months
	spots     []monthlySpot
	forwards  []monthlyForward
	trial     bool // solve trials reuse spots and forwards but skip the discount table
	discounts *[discountLimit + 1]discountRow
}

type monthlyForward struct {
	month, length int
	rate          float64
}

type monthlySpot struct {
	month int
	rate  float64
}

func pricingCurve(cv Curve, trial bool) Curve {
	c, ok := cv.(scenarioCurve)
	if !ok || len(c.tenors) == 0 || c.conv != nil && c.conv.def.Type == scenarios.RatePar {
		// Zero curves need no interpolation and par curves already have a table.
		return cv
	}
	last := c.tenors[len(c.tenors)-1]
	return &monthlyCurve{scenarioCurve: c, trial: trial, limit: min(last, 12*yamlx.MaxBondTermYears)}
}

func (c *monthlyCurve) Rate(month, term int) float64 {
	if month <= 0 || term <= 0 || term > 12*yamlx.MaxBondTermYears {
		return c.scenarioCurve.Rate(month, term)
	}
	if c.spots == nil {
		// Allocate on the first price only. Beyond the last tenor the
		// quoted curve is flat, including before a compounding conversion.
		c.spots = make([]monthlySpot, c.limit+1)
	}
	spot := &c.spots[min(term, c.limit)]
	if spot.month != month {
		spot.rate = c.scenarioCurve.Rate(month, term)
		spot.month = month
	}
	return spot.rate
}

const discountLimit = 30 * 12 // months

// A ladder of purchases can repeat the same spread and remaining maturity
// across months once the scenario repeats its last row. Share only the
// discount factors, never coupon amounts or forwards. Keep at most one
// spread and coupon interval per maturity, up to a 30-year ladder.
type discountRow struct {
	month   int
	step    uint8 // 1, 3, 6 or 12 months
	invalid bool
	spread  float64
	factors []float64 // from maturity back in steps of step months
}

func (c *monthlyCurve) coupons(month, maturity, step int, spread float64) []float64 {
	if c.trial || month <= 0 || maturity <= 0 || maturity > discountLimit {
		return nil
	}
	if c.discounts == nil {
		c.discounts = new([discountLimit + 1]discountRow)
	}
	d := &c.discounts[maturity]
	row := min(month, len(c.sc.Rates)-1)
	if d.month != row || d.spread != spread || int(d.step) != step {
		// Allocate the factor slice only on a second use of this key.
		d.month, d.spread, d.step = row, spread, uint8(step)
		d.invalid = false
		d.factors = d.factors[:0]
		return nil
	}
	if d.invalid {
		return nil
	}
	if len(d.factors) == 0 {
		n := 1 + (maturity-1)/step
		if cap(d.factors) < n {
			d.factors = make([]float64, n)
		}
		d.factors = d.factors[:n]
		var series discountSeries
		for i := range d.factors {
			term := maturity - i*step
			base := 1 + c.Rate(month, term) + spread
			if base <= 0 {
				// Fall back to the actual payment dates for this key.
				d.invalid = true
				d.factors = d.factors[:0]
				return nil
			}
			d.factors[i] = series.factor(base, term)
		}
	}
	return d.factors
}
