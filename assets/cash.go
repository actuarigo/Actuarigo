package assets

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Cash is the portfolio's cash account: interest on a positive balance,
// borrowing cost on a negative one, and the balance a strategy keeps. A
// no-borrowing run-off stops charging that cost after its last liability month.
//
// Each month, on the balance at the start of the month B (the end of the
// month before, after its trades):
//
//	B ≥ 0:  cash interest  = B × ((1 + rate)^(1/12) − 1), paid into cash
//	B < 0:  borrowing cost = −B × ((1 + borrowing rate)^(1/12) − 1), from cash
//
// with the annual effective rates read at the start of the month (time index
// t for month t+1). Both are inside net investment income. With no rate the
// account earns (or costs) nothing, as before cash had a rate.
//
// A strategy keeps cash between a floor and a cap, both set at the end of
// each month from the total assets then (bonds at book value + accrued
// interest + cash, before the month's trades):
//
//	floor = max(minimum, minimum_pct × total assets)
//	cap   = max(floor, maximum_pct × total assets)   (none without maximum_pct)
//
// Below the floor is a shortfall; above the cap, the excess is invested even
// where the strategy's cash weight would have kept it.
type Cash struct {
	Rate          *scenarios.RateSource // nil: a positive balance earns nothing
	BorrowingRate *scenarios.RateSource // nil: a negative balance costs nothing
	Minimum       float64               // the balance a strategy keeps uninvested
	MinimumPct    float64               // the same as a share of total assets
	MaximumPct    float64               // the most kept, as a share of total assets; 0 when HasMaximum is false
	HasMaximum    bool
	// BorrowingLimitPct is cash.borrowing_limit_pct: under shortfall: borrow,
	// the most borrowed, as a share of total assets (HasBorrowingLimit);
	// strategy.beyond_limit sells for the rest.
	BorrowingLimitPct float64
	HasBorrowingLimit bool
}

// borrowingLimit is the most a strategy borrows for total assets total
// (+Inf for no limit).
func (c Cash) borrowingLimit(total float64) float64 {
	if !c.HasBorrowingLimit {
		return math.Inf(1)
	}
	return c.BorrowingLimitPct * max(total, 0)
}

// floor is the cash a strategy keeps for total assets total.
func (c Cash) floor(total float64) float64 { return max(c.Minimum, c.MinimumPct*total) }

// cap is the most cash a strategy keeps for total assets total (+Inf for no cap).
func (c Cash) cap(total float64) float64 {
	if !c.HasMaximum {
		return math.Inf(1)
	}
	return max(c.floor(total), c.MaximumPct*total)
}

// bounds are the floor and the cap a strategy keeps cash between for total
// assets total. With noFloor (Options.NoCashFloor) the floor is gone from
// both: the floor is 0 and the cap is maximum_pct × total (+Inf for no cap).
func (c Cash) bounds(total float64, noFloor bool) (minimum, maximum float64) {
	if !noFloor {
		return c.floor(total), c.cap(total)
	}
	if !c.HasMaximum {
		return 0, math.Inf(1)
	}
	return 0, c.MaximumPct * total
}

// earns reports whether either balance bears interest.
func (c Cash) earns() bool { return c.Rate != nil || c.BorrowingRate != nil }

// rateSpec is a rate in the YAML: a number (0.03), or a rate source on the
// interest rate scenarios, {tenor: 3m, scalar: 1, spread: -0.0025} (or
// {rate: 0.03}).
type rateSpec struct {
	src scenarios.RateSource
	set bool
}

type rateSpecFile struct {
	Rate   *float64 `yaml:"rate" blank:"declared rate or scenario, then 0" blankclass:"rate"`
	Tenor  *string  `yaml:"tenor"`
	Scalar *float64 `yaml:"scalar" blank:"1" blankclass:"multiplicative"`
	Spread *float64 `yaml:"spread" blank:"0" blankclass:"additive"`
}

func (r *rateSpec) UnmarshalYAML(unmarshal func(any) error) error {
	var x float64
	if err := unmarshal(&x); err == nil {
		*r = rateSpec{src: scenarios.RateSource{Rate: x, Scalar: 1}, set: true}
		return nil
	}
	var f rateSpecFile
	if err := unmarshal(&f); err != nil {
		return err
	}
	s := scenarios.RateSource{Rate: yamlx.DeclaredValue(f, "Rate", f.Rate), Scalar: yamlx.DeclaredValue(f, "Scalar", f.Scalar), Spread: yamlx.DeclaredValue(f, "Spread", f.Spread)}
	if f.Tenor != nil {
		s.Tenor = strings.TrimSpace(*f.Tenor)
	}
	if s.Tenor == "" && f.Rate == nil {
		return errors.New("give a rate, or a tenor of the interest rate scenarios")
	}
	*r = rateSpec{src: s, set: true}
	return nil
}

type cashFile struct {
	Rate              *rateSpec `yaml:"rate"`
	BorrowingRate     *rateSpec `yaml:"borrowing_rate"`
	Minimum           *float64  `yaml:"minimum" blank:"0" blankclass:"feature"`
	MinimumPct        *float64  `yaml:"minimum_pct" blank:"0" blankclass:"feature"`
	MaximumPct        *float64  `yaml:"maximum_pct" blank:"no maximum" blankclass:"feature"`
	BorrowingLimitPct *float64  `yaml:"borrowing_limit_pct" blank:"no borrowing limit" blankclass:"feature"` // optional; only with shortfall: borrow
}

// defaultBorrowingSpread is borrowing_rate − rate when borrowing_rate is not given.
const defaultBorrowingSpread = 0.02

// build checks the cash block against the interest rate scenarios (nil for
// none).
func (f *cashFile) build(rates *scenarios.InterestRates) (Cash, error) {
	var c Cash
	if f == nil {
		return c, nil
	}
	var errs []error
	check := func(name string, s scenarios.RateSource) {
		if err := s.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("cash.%s: %w", name, err))
			return
		}
		if !s.ReadsScenario() {
			if s.Rate <= -1 || s.Rate > 0.5 {
				errs = append(errs, fmt.Errorf("cash.%s = %v looks wrong (use a decimal, e.g. 0.03)", name, s.Rate))
			}
			return
		}
		if rates == nil {
			errs = append(errs, fmt.Errorf("cash.%s reads tenor %s, %s", name, s.Tenor, needScenarios))
		} else if _, err := scenarios.TenorIndex(rates.Tenors, s.Tenor); err != nil {
			errs = append(errs, fmt.Errorf("cash.%s: %w", name, err))
		}
	}
	if f.Rate != nil {
		s := f.Rate.src
		check("rate", s)
		c.Rate = &s
	}
	if f.BorrowingRate != nil {
		s := f.BorrowingRate.src
		check("borrowing_rate", s)
		c.BorrowingRate = &s
	} else if c.Rate != nil {
		s := *c.Rate
		if s.ReadsScenario() {
			s.Spread += defaultBorrowingSpread
		} else {
			s.Rate += defaultBorrowingSpread
		}
		c.BorrowingRate = &s
	}
	if f.Minimum != nil {
		c.Minimum = *f.Minimum
		errs = yamlx.AppendErrs(errs, yamlx.NonNegative("cash.minimum", c.Minimum))
	}
	const shareHint = "a share of total assets, as a decimal: 0.02 for 2%"
	if f.MinimumPct != nil {
		c.MinimumPct = *f.MinimumPct
		errs = yamlx.AppendErrs(errs, yamlx.Hint(yamlx.Unit("cash.minimum_pct", c.MinimumPct), shareHint))
	}
	if f.BorrowingLimitPct != nil {
		c.BorrowingLimitPct, c.HasBorrowingLimit = *f.BorrowingLimitPct, true
		errs = yamlx.AppendErrs(errs, yamlx.Hint(yamlx.Unit("cash.borrowing_limit_pct", c.BorrowingLimitPct), shareHint))
	}
	if f.MaximumPct != nil {
		c.MaximumPct, c.HasMaximum = *f.MaximumPct, true
		errs = yamlx.AppendErrs(errs, yamlx.Hint(yamlx.Unit("cash.maximum_pct", c.MaximumPct), shareHint))
		if c.MaximumPct < c.MinimumPct {
			errs = append(errs, fmt.Errorf("cash.maximum_pct = %v is below cash.minimum_pct = %v", c.MaximumPct, c.MinimumPct))
		}
	}
	return c, errors.Join(errs...)
}

// monthlyRates returns the monthly effective rate of src at the start of
// each of months months, or nil for a nil source.
//
// Cash is an asset rate: a tenor on a scenario file whose rates block says
// its rates are not annual effective spot rates reads cv, the asset curve of
// the same file, which converts them (newScenarioCurve), so cash and the
// curve agree at the cash tenor. Liability rate sources read the file as
// given (scenarios.RateSource).
func monthlyRates(src *scenarios.RateSource, rates *scenarios.InterestRates, cv Curve, scenario, months int) ([]float64, error) {
	if src == nil {
		return nil, nil
	}
	path, err := src.Path(rates, scenario, months)
	if err != nil {
		return nil, err
	}
	if src.ReadsScenario() && !rates.Rates.IsAnnualSpot() {
		tenor, err := scenarios.ParseTenor(src.Tenor)
		if err != nil {
			return nil, err
		}
		for t := range path {
			path[t] = src.Scalar*cv.Rate(t, tenor.Months) + src.Spread
		}
	}
	for t, r := range path {
		if !validAnnualRate(r) {
			return nil, fmt.Errorf("scenario %d, month %d: the annual rate must be finite and greater than minus 100 percent", scenario, t+1)
		}
		path[t] = math.Pow(1+r, 1.0/12) - 1
	}
	return path, nil
}
