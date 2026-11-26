package assumptions

import (
	"errors"
	"fmt"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The two shapes a rate input takes, each decoded and checked once for
// every key that takes it.

// YearRates is a rate given as annual rates by policy year (the last
// repeats), or, when Source is set, as a rate source (a specified rate, or
// a tenor of the interest rate scenario read at each policy anniversary;
// for a key taking one, an earned rate less a target spread, as one source,
// EarnedRate.Source): a
// fixed FIA or IUL strategy's declared rate (declared_rate_by_policy_year),
// a shadow account's credited rate (credited_rate_by_policy_year).
type YearRates struct {
	ByPolicyYear RepeatingVector
	Source       *scenarios.RateSource
}

// EarnedRate is an earned rate less a target spread ({earned_rate: <rate
// source>, target_spread: x}): a fixed strategy's declared rate, a
// renewal's option budget. The earned rate is a rate, a rate source on the
// interest rate scenario, or the asset pool's earned rate (earned_rate:
// portfolio, Rate.Portfolio), which the run gives the projection.
type EarnedRate struct {
	Rate         scenarios.RateSource
	TargetSpread float64
}

// Source is the earned rate less the target spread as one rate source.
func (e EarnedRate) Source() scenarios.RateSource {
	s := e.Rate
	if s.ReadsScenario() || s.Portfolio {
		s.Spread -= e.TargetSpread
	} else {
		s.Rate -= e.TargetSpread
	}
	return s
}

// FIADeclaredRate is a fixed strategy's declared rate.
type FIADeclaredRate = YearRates

// SGRate is a shadow account's credited rate.
type SGRate = YearRates

// yearRatesFile is a YearRates as the file gives it: a list ([0.03]), a
// rate source map ({tenor: 5y, scalar: 1, spread: -0.01}, or {rate: 0.03}),
// or, where the key takes one, an earned rate less a target spread
// ({earned_rate: <rate source>, target_spread: 0.02}).
type yearRatesFile struct {
	byYear []float64
	// Source is exported for the walk for numbers read from the in-force
	// file (mappingForm).
	Source *rateSourceFile `yaml:"-"`
	earned *earnedRateFile
}

// earnedRateFile is an earned rate less a target spread as the file gives
// it.
type earnedRateFile struct {
	EarnedRate   *rateOrSourceFile `yaml:"earned_rate"`
	TargetSpread *float64          `yaml:"target_spread" blank:"0" blankclass:"additive"`
}

// build checks the earned rate, named name in errors.
func (f *earnedRateFile) build(name string) (EarnedRate, error) {
	if f.EarnedRate == nil { // blank: a rate of 0
		return EarnedRate{Rate: scenarios.RateSource{Scalar: 1}, TargetSpread: yamlx.DeclaredValue(f, "TargetSpread", f.TargetSpread)}, nil
	}
	s, err := f.EarnedRate.buildEarned(name + ".earned_rate")
	return EarnedRate{Rate: s, TargetSpread: yamlx.DeclaredValue(f, "TargetSpread", f.TargetSpread)}, err // target spread blank: 0
}

// mappingField is the field the mapping form decodes into (mappingForm).
func (*yearRatesFile) mappingField() string { return "Source" }

func (f *yearRatesFile) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	if m, ok := raw.(map[string]any); ok {
		if hasKey(m, "earned_rate") || hasKey(m, "target_spread") {
			f.earned = &earnedRateFile{}
			return unmarshal(f.earned)
		}
		f.Source = &rateSourceFile{}
		return unmarshal(f.Source)
	}
	if x, ok := raw.(float64); ok { // one rate for every year (a from_inforce default, UI03)
		f.byYear = []float64{x}
		return nil
	}
	switch x := raw.(type) {
	case uint64:
		f.byYear = []float64{float64(x)}
		return nil
	case int64:
		f.byYear = []float64{float64(x)}
		return nil
	}
	if err := unmarshal(&f.byYear); err != nil {
		return errors.New("give rates by policy year ([0.03]) or a rate source ({tenor: 5y, scalar: 1, spread: -0.01})")
	}
	return nil
}

// FromNumber is rates read from an in-force attribute (from_inforce, UI03):
// the policy's number for every policy year.
func (yearRatesFile) FromNumber(x float64) (yearRatesFile, error) {
	return yearRatesFile{byYear: []float64{x}}, nil
}

// FromList is rates by policy year from a table (from_table, UI03).
func (yearRatesFile) FromList(xs []float64) (yearRatesFile, error) {
	return yearRatesFile{byYear: append([]float64(nil), xs...)}, nil
}

// buildYearRates resolves the rules v gives for the key name; earned says
// whether the key takes an earned rate less a target spread.
func buildYearRates(v Varying[yearRatesFile], name string, earned bool) (Varying[YearRates], error) {
	return mapVarying(v.Named(name), func(f yearRatesFile) (YearRates, error) {
		if f.earned != nil {
			if !earned {
				return YearRates{}, fmt.Errorf("%s takes rates by policy year or a rate source, not an earned rate less a target spread", name)
			}
			e, err := f.earned.build(name)
			s := e.Source()
			return YearRates{Source: &s}, err
		}
		if f.Source == nil {
			return YearRates{ByPolicyYear: f.byYear}, nil
		}
		s, err := f.Source.build(name)
		return YearRates{Source: &s}, err
	})
}

// checkYearRates checks every value of the key name, and keeps the check
// for each value read from the in-force file (Validate): a list has at
// least one rate, each above -1; a source's tenor is in rates, the
// interest rate scenario of the block at key.
func checkYearRates(v *Varying[YearRates], key, name string, rates *scenarios.InterestRates) []error {
	return v.Validate(func(r YearRates) error {
		if r.Source != nil {
			return checkTenor(key, rates, name, *r.Source)
		}
		if len(r.ByPolicyYear) == 0 {
			return fmt.Errorf("%s: give at least one rate", name)
		}
		return yamlx.AboveMinusOnes(name, r.ByPolicyYear)
	})
}

// rateOrSourceFile is a rate given as a number (0.06) or a rate source on
// the interest rate scenario ({tenor: 5y, scalar: 1, spread: 0.02}, or
// {rate: 0.06}). The source map also takes a floor, for a key that floors
// its rate (the dividend rates: the shared scenarios.RateSource has none).
//
// Where it is an earned rate (earned_rate), it also takes the word
// portfolio: the asset pool's earned rate (buildEarned).
type rateOrSourceFile struct {
	number    *float64 // a bare rate
	file      rateSourceFile
	floor     *float64
	portfolio bool    // the word portfolio, or the pool map ({portfolio: ALL, income: gross})
	pool      *string // the pool map's portfolio: ALL only
	income    *string // the pool map's income: net or gross
	// mixed are the keys the pool map gives besides its own, which it
	// refuses.
	mixed []string
}

// EarnedPortfolio is the word an earned rate takes for the asset pool's
// earned rate (earned_rate: portfolio).
const EarnedPortfolio = "portfolio"

// EarnedPool is the one pool an earned rate reads in this release (its
// portfolio key): the company total, ALL.
const EarnedPool = "ALL"

// checkEarnedPool refuses an earned rate's portfolio other than ALL (a
// hook-only value: tagged portfolios come later), named name in errors.
func checkEarnedPool(name string, p *string) error {
	if p == nil || *p == EarnedPool {
		return nil
	}
	return fmt.Errorf("%s: earned rate portfolio %s: only %s in this release; tagged portfolios come later", name, *p, EarnedPool)
}

func (r *rateOrSourceFile) UnmarshalYAML(unmarshal func(any) error) error {
	var x float64
	if err := unmarshal(&x); err == nil {
		*r = rateOrSourceFile{number: &x}
		return nil
	}
	var word string
	if err := unmarshal(&word); err == nil {
		if word != EarnedPortfolio {
			return fmt.Errorf("%q: give a rate (0.04), a rate source ({tenor: 5y, scalar: 1, spread: 0.02} or {rate: 0.04}), or, for an earned rate, %s", word, EarnedPortfolio)
		}
		*r = rateOrSourceFile{portfolio: true}
		return nil
	}
	var f struct {
		Rate   *float64 `yaml:"rate" blank:"declared rate or scenario, then 0" blankclass:"rate"`
		Tenor  *string  `yaml:"tenor"`
		Scalar *float64 `yaml:"scalar" blank:"1" blankclass:"multiplicative"`
		Spread *float64 `yaml:"spread" blank:"0" blankclass:"additive"`
		Floor  *float64 `yaml:"floor" blank:"0" blankclass:"rate"`
		Income *string  `yaml:"income"`    // the pool's earned rate
		Pool   *string  `yaml:"portfolio"` // the pool's earned rate
	}
	if err := unmarshal(&f); err != nil {
		return err
	}
	if f.Income != nil || f.Pool != nil { // the asset pool's earned rate, as a map
		*r = rateOrSourceFile{portfolio: true, income: f.Income, pool: f.Pool}
		for _, k := range []struct {
			name string
			set  bool
		}{{"rate", f.Rate != nil}, {"tenor", f.Tenor != nil}, {"scalar", f.Scalar != nil}, {"spread", f.Spread != nil}, {"floor", f.Floor != nil}} {
			if k.set {
				r.mixed = append(r.mixed, k.name)
			}
		}
		return nil
	}
	*r = rateOrSourceFile{file: rateSourceFile{Rate: f.Rate, Tenor: f.Tenor, Scalar: f.Scalar, Spread: f.Spread}, floor: f.Floor}
	return nil
}

// build checks the rate, named name in errors: the source, and its floor
// (nil for none) when floored, else that it gives none.
func (r *rateOrSourceFile) build(name string, floored bool) (scenarios.RateSource, *float64, error) {
	if r.portfolio {
		return scenarios.RateSource{}, nil, fmt.Errorf("%s: %s is an earned rate (earned_rate: %s); give a rate or a rate source here", name, EarnedPortfolio, EarnedPortfolio)
	}
	if r.number != nil {
		return scenarios.RateSource{Rate: *r.number, Scalar: 1}, nil, nil
	}
	s, err := r.file.build(name)
	switch f := r.floor; {
	case f == nil:
	case !floored:
		return s, nil, errors.Join(err, fmt.Errorf("%s.floor: this rate takes no floor", name))
	default:
		err = errors.Join(err, yamlx.AboveMinusOne(name+".floor", *f))
	}
	return s, r.floor, err
}

// buildEarned checks an earned rate, named name in errors: a rate, a rate
// source, or the asset pool's earned rate (the word portfolio, or the map
// {portfolio: ALL, income: net | gross}, each optional; the word is
// {portfolio: ALL, income: net}).
func (r *rateOrSourceFile) buildEarned(name string) (scenarios.RateSource, error) {
	if r.portfolio {
		var errs []error
		if len(r.mixed) > 0 {
			errs = append(errs, fmt.Errorf("%s: the asset pool's earned rate takes portfolio and income, not %s (the target spread is target_spread)", name, strings.Join(r.mixed, ", ")))
		}
		errs = append(errs, checkEarnedPool(name+".portfolio", r.pool))
		income, err := optionalChoice(r.income, name+".income", IncomeNet, IncomeNet, IncomeGross)
		errs = append(errs, err)
		return scenarios.RateSource{Scalar: 1, Portfolio: true, Gross: income == IncomeGross}, errors.Join(errs...)
	}
	s, _, err := r.build(name, false)
	return s, err
}
