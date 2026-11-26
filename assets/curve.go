package assets

import (
	"fmt"
	"math"
	"sync"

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
		c.conv = &converted{def: r.Rates, byMonth: map[int][]float64{}}
		if r.Rates.Type == scenarios.RatePar {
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
// effective spot rates (scenarios.AnnualSpots), cached by month (the
// scenario's month: later months repeat the last).
type converted struct {
	def     scenarios.RateDefinition
	mu      sync.Mutex
	byMonth map[int][]float64 // annual effective spot by term in months (index term), for par
}

func (v *converted) rate(c scenarioCurve, month, term int) float64 {
	term = max(term, 1)
	if v.def.Type != scenarios.RatePar {
		return scenarios.Compounded(v.def.Compounding, c.quoted(month, term))
	}
	month = min(month, len(c.sc.Rates)-1)
	v.mu.Lock()
	spots := v.byMonth[month]
	if spots == nil { // every month was bootstrapped, and checked, by newScenarioCurve
		spots, _ = v.bootstrap(c, month)
		v.byMonth[month] = spots
	}
	v.mu.Unlock()
	return spots[min(term, len(spots)-1)]
}

// bootstrap returns the annual effective spot rates at month by term, from
// 1 month to the longest tenor (rounded up to 6 months).
func (v *converted) bootstrap(c scenarioCurve, month int) ([]float64, error) {
	return scenarios.AnnualSpots(c.defs, c.sc.Rates[month], v.def)
}
