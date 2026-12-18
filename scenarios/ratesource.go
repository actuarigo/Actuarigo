package scenarios

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// RateSource is a rate the liability side reads: a specified Rate, or, when
// Tenor is set, Scalar × the scenario rate at that tenor + Spread. It is
// used for crediting rates, the MVA current rate and the dynamic lapse
// market rate.
//
// With Portfolio set, the rate is Scalar × the asset pool's earned rate +
// Spread instead: a run's input, not a scenario's (earned_rate: portfolio,
// read by a fixed FIA or IUL strategy's declared rate and a renewal's
// option budget only). Path refuses it: the projection reads the pool's
// earned rate path the run gives it.
//
// A liability rate source reads its tenor exactly (TenorIndex): a tenor the
// scenario does not have is an error, never interpolated. The asset curve
// (assets/curve.go) interpolates instead, because discounting a bond needs a
// rate for any term.
type RateSource struct {
	Rate   float64 // the specified rate, when Tenor is ""
	Tenor  string  // a tenor in the scenario file, such as 5y (or 60m)
	Scalar float64 // on the scenario rate; leave 1 (or 0) for a specified rate
	Spread float64 // on the scenario rate; leave 0 for a specified rate
	// Portfolio reads the asset pool's earned rate in place of a scenario
	// tenor (Scalar and Spread apply to it).
	Portfolio bool
	// Gross reads the pool's gross earned rate (income: gross) in place of
	// the net; only with Portfolio.
	Gross bool
}

// ReadsScenario reports whether the source reads an interest rate scenario.
func (s RateSource) ReadsScenario() bool { return s.Tenor != "" }

// Validate checks the source on its own, without a scenario: a specified
// rate must be greater than -1.
func (s RateSource) Validate() error {
	if s.Portfolio {
		if s.Tenor != "" || s.Rate != 0 {
			return errors.New("the portfolio's earned rate takes no rate or tenor")
		}
		return nil
	}
	if s.Gross {
		return errors.New("income: gross is for the portfolio's earned rate")
	}
	if !s.ReadsScenario() {
		if s.Spread != 0 || (s.Scalar != 0 && s.Scalar != 1) {
			return errors.New("scalar and spread apply to a scenario tenor; with a specified rate, leave them at 1 and 0")
		}
		return yamlx.AboveMinusOne("rate", s.Rate) // a rate is used as 1 + rate
	}
	var errs []error
	if _, err := ParseTenor(s.Tenor); err != nil {
		errs = append(errs, err)
	}
	if s.Rate != 0 {
		errs = append(errs, errors.New("give a rate or a tenor, not both"))
	}
	if err := yamlx.Positive("scalar", s.Scalar); err != nil {
		errs = append(errs, yamlx.Hint(err, "1 for the scenario rate as is"))
	}
	return errors.Join(errs...)
}

// Path returns the source's rate at each time index t < months (projection
// month t+1, so 0 for the valuation date): the specified rate, or
// Scalar × rate(Tenor) + Spread from scenario (numbered from 1) of rates.
// rates may be nil for a specified rate.
func (s RateSource) Path(rates *InterestRates, scenario, months int) ([]float64, error) {
	out := make([]float64, months)
	if err := s.PathInto(out, rates, scenario); err != nil {
		return nil, err
	}
	return out, nil
}

// PathInto is Path writing into out, one rate per time index t < len(out).
// Every rate it writes is checked, for it is used as 1 + rate: a
// specified rate must be greater than -1 (as Validate; with the scenario
// and month when a scenario is given), and a rate built
// from the scenario that is at or below -1, or not finite, is an error
// showing how it was built, in the first month it fails and the count and
// first few of the scenario's other months (builtError).
func (s RateSource) PathInto(out []float64, rates *InterestRates, scenario int) error {
	if s.Portfolio {
		return errors.New("the portfolio's earned rate is the run's: it has no scenario path")
	}
	if !s.ReadsScenario() {
		if len(out) > 0 {
			if err := yamlx.AboveMinusOne("rate", s.Rate); err != nil {
				if scenario > 0 {
					return fmt.Errorf("scenario %d, month 1 and every month after: %w", scenario, err)
				}
				return err
			}
		}
		for t := range out {
			out[t] = s.Rate
		}
		return nil
	}
	if rates == nil {
		return fmt.Errorf("tenor %s reads an interest rate scenario, but the projection has none", s.Tenor)
	}
	if scenario < 1 || scenario > len(rates.Scenarios) {
		return fmt.Errorf("scenario %d is not in the interest rate scenarios (1 to %d)", scenario, len(rates.Scenarios))
	}
	k, err := rates.TenorIndex(s.Tenor)
	if err != nil {
		return err
	}
	sc := rates.Scenarios[scenario-1]
	bad := 0
	for t := range out {
		r := s.Scalar*sc.Rate(t, k) + s.Spread
		out[t] = r
		if r <= -1 || math.IsNaN(r) || math.IsInf(r, 0) { // yamlx.AboveMinusOne's test, before building a message: this runs every month
			bad++
		}
	}
	if bad > 0 {
		return s.builtError(out, sc, k, scenario, bad)
	}
	return nil
}

// builtShown is how many months besides the first a built rate's error
// shows.
const builtShown = 3

// builtError is the error of a scenario in which bad of the rates in out,
// built from the scenario's rate at tenor index k, are at or below -1 or
// not finite: the first month it fails in (projection month t+1) with how
// the rate was built, then the count of the others and the first few.
func (s RateSource) builtError(out []float64, sc Scenario, k, scenario, bad int) error {
	failed := func(r float64) bool { return r <= -1 || math.IsNaN(r) || math.IsInf(r, 0) }
	var b strings.Builder
	shown := 0
	for t, r := range out {
		if !failed(r) {
			continue
		}
		switch {
		case shown == 0:
			fmt.Fprintf(&b, "scenario %d, month %d: the annual rate must be finite and greater than minus 100 percent: the %s scenario rate %v × scalar %v + spread %v = %v",
				scenario, t+1, s.Tenor, sc.Rate(t, k), s.Scalar, s.Spread, r)
			if bad > 1 {
				fmt.Fprintf(&b, "; so too in %d more months of the scenario: ", bad-1)
			}
		case shown <= builtShown:
			if shown > 1 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "month %d (%v × %v + %v = %v)", t+1, sc.Rate(t, k), s.Scalar, s.Spread, r)
		}
		shown++
		if shown > builtShown {
			break
		}
	}
	if more := bad - shown; more > 0 {
		fmt.Fprintf(&b, ", and %d more", more)
	}
	return errors.New(b.String())
}
