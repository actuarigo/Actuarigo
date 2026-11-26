package assumptions

import (
	"errors"
	"fmt"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// A rate with a floor, per policy (UI03): the dividend accumulation rate,
// the interest adjustment's dividend rate and the policy loan rate. Each is
// a Varying block, so it can be one rate for every policy, rules, or read
// per policy, the whole rate or any of its numbers:
//
//	accumulation_rate: 0.03
//	accumulation_rate: {tenor: 5y, scalar: 1, spread: 0, floor: 0.015}
//	accumulation_rate: {rate: {from_inforce: acc_rate, default: 0.03}, floor: {from_table: floors.csv}}
//	accumulation_rate: {from_inforce: acc_rate, default: 0.03}
//	accumulation_rate:
//	  - {plan: A1, value: 0.04}
//	  - {value: {tenor: 5y, floor: 0.01}}
//
// The rate, scalar, spread and floor are the block's number leaves
// (blockleaves.go): {from_inforce: a, default: d} or {from_table: file}.
// The tenor is one per rule, so the scenario a rate reads is known when the
// file loads. Each policy's rate is resolved once, where its basis is
// built (Dividends.For, PolicyLoans.For), never in a month loop.

// FlooredRate is a rate source with its floor (nil: none).
type FlooredRate struct {
	Source scenarios.RateSource
	Floor  *float64
}

// flooredRateFile is a FlooredRate as the file gives it: a number, or the
// map (a rate source and a floor). Map is exported for the walk for
// numbers read per policy (mappingForm).
type flooredRateFile struct {
	number *float64
	Map    *flooredRateMap `yaml:"-"`
}

// flooredRateMap is the map form: a rate source, and its floor.
type flooredRateMap struct {
	Source rateSourceFile `yaml:",inline"`
	Floor  *float64       `yaml:"floor" blank:"0" blankclass:"rate"`
}

// mappingField is the field the map form decodes into (mappingForm).
func (*flooredRateFile) mappingField() string { return "Map" }

func (f *flooredRateFile) UnmarshalYAML(unmarshal func(any) error) error {
	var x float64
	if err := unmarshal(&x); err == nil {
		*f = flooredRateFile{number: &x}
		return nil
	}
	var word string
	if err := unmarshal(&word); err == nil {
		if word == EarnedPortfolio {
			return fmt.Errorf("%s is an earned rate (earned_rate: %s); give a rate or a rate source here", EarnedPortfolio, EarnedPortfolio)
		}
		return fmt.Errorf("%q: give a rate (0.04) or a rate source ({tenor: 5y, scalar: 1, spread: 0.02} or {rate: 0.04})", word)
	}
	m := &flooredRateMap{}
	if err := unmarshal(m); err != nil {
		return err
	}
	*f = flooredRateFile{Map: m}
	return nil
}

// FromNumber is the whole rate read from an in-force attribute
// ({from_inforce: a, default: d}): that rate, no floor.
func (flooredRateFile) FromNumber(x float64) (flooredRateFile, error) {
	return flooredRateFile{number: &x}, nil
}

// build checks the rate, named name in errors: the source, its floor (when
// floored; else that it gives none), and check on a rate that is not read
// from a scenario.
func (f flooredRateFile) build(name string, floored bool, check func(string, float64) error) (FlooredRate, error) {
	if f.number != nil {
		return FlooredRate{Source: scenarios.RateSource{Rate: *f.number, Scalar: 1}}, check(name, *f.number)
	}
	if f.Map == nil { // blank: a rate of 0
		return FlooredRate{Source: scenarios.RateSource{Scalar: 1}}, nil
	}
	s, err := f.Map.Source.build(name)
	if err == nil && !s.ReadsScenario() {
		err = check(name, s.Rate)
	}
	switch fl := f.Map.Floor; {
	case fl == nil:
	case !floored:
		return FlooredRate{Source: s}, errors.Join(err, fmt.Errorf("%s.floor: this rate takes no floor", name))
	default:
		err = errors.Join(err, yamlx.AboveMinusOne(name+".floor", *fl))
	}
	return FlooredRate{Source: s, Floor: f.Map.Floor}, err
}

// buildFlooredRate reads the rate at key in block b: blank, a rate of 0 for
// every policy; else the file's rules, each value (and each read per
// policy) checked.
func buildFlooredRate(b *block, f *Varying[flooredRateFile], key string, floored bool, check func(string, float64) error) Varying[FlooredRate] {
	name := b.at(key)
	if f == nil {
		return Flat(FlooredRate{Source: scenarios.RateSource{Scalar: 1}}).Named(name)
	}
	v, err := mapVarying(f.Named(name), func(x flooredRateFile) (FlooredRate, error) { return x.build(name, floored, check) })
	b.add(err)
	return v
}

// flooredReadsScenario reports whether a value of v reads a tenor of the
// interest rate scenario.
func flooredReadsScenario(v Varying[FlooredRate]) bool {
	for _, r := range v.Values() {
		if r.Source.ReadsScenario() {
			return true
		}
	}
	return false
}
