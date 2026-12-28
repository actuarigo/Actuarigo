package assumptions

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// ExperienceLapse is one policy's experience lapse basis for one group of
// policies: premium-paying, or reduced paid-up. It is the one place lapse
// rates are built: Wx gives the annual rate for a policy year, and
// Schedule the rate for each month, which is what every product's
// projection uses.
type ExperienceLapse struct {
	// ByPolicyYear holds annual rates for policy years 1, 2, ...; the last
	// value applies to all later years. Empty means a base rate of 0.
	ByPolicyYear RepeatingVector
	Scalar       float64 // multiplies the base rate; 1.00 = rates as given
	Additive     float64 // added after the scalar; 0.01 = 1% a year
	Monthly      MonthlyMethod
	// Skew holds, for policy years 1, 2, ..., the share of the year's annual
	// rate that falls in its first month (see LapseSchedule); 0, or a year
	// past the end of the list, spreads the year's lapses evenly.
	Skew EndingVector
	// Dynamic makes the rate sensitive to the credited rate (see
	// DynamicLapse); nil means none.
	Dynamic *DynamicLapse
	// Shock is the shock lapse at a premium jump (see ShockLapse); nil
	// means none.
	Shock *ShockLapse
}

// LapseRate breaks an annual w into its components.
type LapseRate struct {
	Base     float64 // rate for the policy year
	Scalar   float64
	Additive float64
	Factor   float64 // the dynamic lapse factor; 1 with none
	W        float64 // (Base × Scalar + Additive) × Factor, kept within [0, 1]
}

// Wx returns the annual lapse rate for a 1-based policy year:
//
//	w = base(policy year) × scalar + additive,
//
// kept within [0, 1]. It has no dynamic lapse factor (LapseSchedule.Dynamic
// applies it).
func (l ExperienceLapse) Wx(policyYear int) LapseRate {
	r := LapseRate{Base: l.ByPolicyYear.At(policyYear), Scalar: l.Scalar, Additive: l.Additive, Factor: 1}
	r.W = math.Max(0, math.Min(1, r.Base*r.Scalar+r.Additive))
	return r
}

// MonthlyW converts an annual w to the monthly rate in month j (0-11) of
// the policy year: 1 − (1 − w)^(1/12) in every month, or UDDMonthly under
// UDD. A skewed year's rates are LapseSchedule's.
func (l *ExperienceLapse) MonthlyW(annual float64, j int) float64 {
	if l.Monthly == UDD {
		return UDDMonthly(annual, j)
	}
	return Monthly(annual)
}

// uddIn reports whether a policy year's monthly rates vary by month: UDD
// with no skew.
func (l *ExperienceLapse) uddIn(policyYear int) bool {
	return l.Monthly == UDD && l.Skew.At(policyYear) == 0
}

// LapseSchedule gives one policy's lapse rate month by month. Ask for
// policy months in increasing order; the rates are rebuilt only when the
// policy year changes.
//
// A policy year with no skew spreads its annual rate w evenly
// (ExperienceLapse.Monthly: a constant rate, or UDD's rate for each month
// of the year, see UDDMonthly). A year with skew s front-
// or back-loads it, keeping the year's total at w:
//
//	first month of the year:  s × w
//	each of the other 11:     r, with (1 − s × w)(1 − r)^11 = 1 − w
//
// So s = 1 puts the year's lapses all in its first month, and a policy that
// starts part-way through a year takes only the other months' rate.
//
// Dynamic gives the rates with the dynamic lapse factor applied to w first.
type LapseSchedule struct {
	l           ExperienceLapse
	year        int
	rate        LapseRate
	first, rest float64 // monthly rates: the year's first month, and the others
	udd         bool    // the year's monthly rates vary by month (uddIn)
}

// Schedule starts a policy's lapse schedule.
func (l ExperienceLapse) Schedule() LapseSchedule { return LapseSchedule{l: l} }

// Month returns the annual rate for the policy year of policy month m (0 =
// the issue month), and the monthly rate in month m.
//
// It is small enough to inline: the rebuild is a call of its own.
func (s *LapseSchedule) Month(m int) (LapseRate, float64) {
	if m/12+1 != s.year || s.udd {
		return s.month(m)
	}
	w := s.rest
	if m%12 == 0 {
		w = s.first
	}
	return s.rate, w
}

// month is Month in a month that rebuilds the year's rates or whose rate
// varies by month (UDD).
func (s *LapseSchedule) month(m int) (LapseRate, float64) {
	if y := m/12 + 1; y != s.year {
		// Beyond both lists the annual rate holds and the skew is zero.
		// Keep the same monthly conversion as the schedule advances there.
		tail := max(len(s.l.ByPolicyYear), len(s.l.Skew))
		if min(s.year, y) <= tail {
			s.rate = s.l.Wx(y)
			s.first, s.rest = s.l.monthlyRates(s.rate.W, y)
			s.udd = s.l.uddIn(y)
		}
		s.year = y
	}
	if s.udd {
		return s.rate, s.l.MonthlyW(s.rate.W, m%12)
	}
	if m%12 == 0 {
		return s.rate, s.first
	}
	return s.rate, s.rest
}

// Dynamic is Month with the dynamic lapse factor for this month's credited
// and market rates applied to the annual rate before it is made monthly
// (and skewed). With no DynamicLapse it is Month.
func (s *LapseSchedule) Dynamic(m int, credited, market float64) (LapseRate, float64) {
	r, wm := s.Month(m)
	if s.l.Dynamic == nil {
		return r, wm
	}
	if r.Factor = s.l.Dynamic.Factor(credited, market); r.Factor == 1 {
		return r, wm
	}
	r.W = math.Max(0, math.Min(1, r.W*r.Factor))
	if s.udd {
		return r, s.l.MonthlyW(r.W, m%12)
	}
	first, rest := s.l.monthlyRates(r.W, s.year)
	if m%12 == 0 {
		return r, first
	}
	return r, rest
}

// Shock is the share of policies that shock-lapse at a premium jump with
// the given jump ratio (new annual premium ÷ previous annual premium; +Inf
// for a jump from a zero premium). firstJump says whether it is the first
// jump, from the level premium to the first ART premium. With no ShockLapse
// it is 0. Under shock_lapse_basis: total_year, the base lapse it goes on top
// of is the annual rate of the policy year of the last month asked for
// (Month), the year ending at the jump. The premium module gives the jump ratio, and the projection
// applies the rate at the month-end, to the lives left after that month's
// deaths and lapses.
func (s *LapseSchedule) Shock(jumpRatio float64, firstJump bool) float64 {
	return s.l.Shock.At(jumpRatio, firstJump, s.rate.W)
}

// monthlyRates spreads an annual w over a policy year's months: the rate in
// its first month and in each of the others.
func (l *ExperienceLapse) monthlyRates(w float64, policyYear int) (first, rest float64) {
	first = l.MonthlyW(w, 0)
	rest = first
	if k := l.Skew.At(policyYear); k > 0 {
		first = k * w
		rest = 0
		if first < 1 {
			rest = 1 - math.Pow((1-w)/(1-first), 1.0/11)
		}
	}
	return first, rest
}

// None reports whether the rate is 0 in every policy year.
func (l ExperienceLapse) None() bool {
	if l.Wx(1).W > 0 { // covers an empty rate list with an additive
		return false
	}
	for y := range l.ByPolicyYear {
		if l.Wx(y+1).W > 0 {
			return false
		}
	}
	return true
}

// ShockLapse is the lapse at a premium jump, such as a term policy's jump
// from its level premium to annually renewable term (ART) premiums after
// the level term. For a jump ratio r (new annual premium ÷ previous annual
// premium) the share that lapses is
//
//	min(Max, PerJumpRatio × (r − 1))
//
// (none at r = 1), or, with a Table, the table's rate at r, at the jumps Mode chooses. Under
// Basis ShockTotalYear the rate is the policy year's total lapse, and the
// shock is the part beyond the year's base lapse (At). It is set from the
// post_level_term block (shock_lapse_per_jump_ratio, shock_lapse_max,
// shock_lapse_by_jump_ratio, shock_lapse_basis, jump_ratio_lapse).
type ShockLapse struct {
	PerJumpRatio float64
	Max          float64
	Mode         JumpLapseMode // "" is FirstJump
	// Table, when set, replaces PerJumpRatio and Max: the rate by jump ratio
	// (shock_lapse_by_jump_ratio).
	Table JumpTable
	// Basis says whether the rate is the excess over the year's base lapse
	// ("" or ShockExcess) or the policy year's total lapse (ShockTotalYear).
	Basis ShockLapseBasis
}

// JumpLapseMode says which premium jumps cause a shock lapse.
type JumpLapseMode string

const (
	// FirstJump: only the jump from the level premium to the first ART
	// premium, at the end of the level term.
	FirstJump JumpLapseMode = "first_jump"
	// EveryJump: also each later ART anniversary, with jump ratio = this
	// year's ART rate ÷ last year's.
	EveryJump JumpLapseMode = "every_jump"
	// NoJumpLapse: no shock lapses (and so no mortality deterioration).
	NoJumpLapse JumpLapseMode = "none"
)

func parseJumpLapseMode(key, s string) (JumpLapseMode, error) {
	m, err := yamlx.Choice(key, s, string(FirstJump), string(EveryJump), string(NoJumpLapse))
	return JumpLapseMode(m), err
}

// Rate is the share that lapses at a jump with the given ratio, whichever
// jump it is, on the excess form: min(Max, PerJumpRatio × (ratio − 1)), or the
// table's rate (JumpTable.FromOne, its implicit point at ratio 1 a rate of
// 0). Only a premium increase shocks: a ratio of 1 or below gives 0. The
// ratio may be +Inf.
func (s *ShockLapse) Rate(jumpRatio float64) float64 { return s.rate(jumpRatio, 0) }

// rate is Rate with the table's rate at ratio 1 atOne.
func (s *ShockLapse) rate(jumpRatio, atOne float64) float64 {
	switch {
	case !(jumpRatio > 1): // no increase (or NaN): no shock
		return 0
	case s.Table != nil:
		return s.Table.FromOne(jumpRatio, atOne)
	case s.PerJumpRatio <= 0:
		return 0
	}
	return math.Max(0, math.Min(s.Max, s.PerJumpRatio*(jumpRatio-1)))
}

// At is the shock lapse rate at a premium jump, on top of the policy year's
// base lapse w (annual, the year ending at the jump): Rate at the jumps
// Mode chooses, and 0 at the others, at a ratio of 1 or below, or with no
// ShockLapse (s nil). Under ShockTotalYear, the rate is the year's total
// lapse, the table's implicit point at ratio 1 being w (no extra shock),
// and the shock is the part of it beyond w, max(0, 1 − (1 − total) / (1 − w)).
func (s *ShockLapse) At(jumpRatio float64, firstJump bool, w float64) float64 {
	switch {
	case s == nil || s.Mode == NoJumpLapse || !(jumpRatio > 1):
		return 0
	case firstJump || s.Mode == EveryJump:
		if s.Basis == ShockTotalYear {
			if w >= 1 {
				return 0
			}
			return math.Max(0, 1-(1-s.rate(jumpRatio, w))/(1-w))
		}
		return s.Rate(jumpRatio)
	}
	return 0
}

// DynamicLapse makes surrenders sensitive to the credited rate: they rise
// when it falls below a market (competitor) rate, and may fall when it is
// above. Each month the annual rate w, after its scalar and additive, is
// multiplied by
//
//	factor = min(Cap, max(Floor, 1 + Sensitivity × (market − credited)))
//
// and kept within [0, 1], before it is made monthly. credited is the
// contract's credited rate for the month (the fixed account's, after its
// floor and ceiling); market is Market, read from the interest rate
// scenario at the start of the month (time index t for projection month
// t+1) or specified. Market's spread is where a threshold goes: with a
// spread of −0.01, lapses rise only once the credited rate is more than 1%
// below the scenario rate.
//
// The factor is applied only where there is a credited rate: account value
// contracts (fixed deferred annuities).
type DynamicLapse struct {
	Market      scenarios.RateSource // the market or competitor rate
	Sensitivity float64              // change in the factor per unit of rate gap: 10 = +10% of w per 1% gap
	Floor, Cap  float64              // on the factor
}

// Factor is the multiplier on w for a credited and a market rate.
func (d *DynamicLapse) Factor(credited, market float64) float64 {
	return math.Min(d.Cap, math.Max(d.Floor, 1+d.Sensitivity*(market-credited)))
}

// MarketRates returns the market rate at the start of each of n projection
// months, from scenario (numbered from 1) of rates when Market reads a
// tenor. rates may be nil for a specified market rate.
func (d *DynamicLapse) MarketRates(rates *scenarios.InterestRates, scenario, n int) ([]float64, error) {
	out, err := d.Market.Path(rates, scenario, n)
	if err != nil {
		return nil, fmt.Errorf("dynamic lapse: market rate: %w", err)
	}
	return out, nil
}

// Validate checks the dynamic lapse on its own, without a scenario.
func (d *DynamicLapse) Validate() error {
	var errs []error
	if math.IsNaN(d.Sensitivity) || math.IsInf(d.Sensitivity, 0) {
		errs = append(errs, fmt.Errorf("sensitivity %v must be a number", d.Sensitivity))
	}
	errs = append(errs, yamlx.NonNegative("floor", d.Floor))
	if d.Cap < d.Floor || math.IsNaN(d.Cap) {
		errs = append(errs, fmt.Errorf("cap %v must not be below the floor %v", d.Cap, d.Floor))
	}
	return errors.Join(errs...)
}

// dynamicLapseFile is the dynamic_lapse block.
type dynamicLapseFile struct {
	Market      *rateSourceFile `yaml:"market_rate"`
	Sensitivity *float64        `yaml:"sensitivity" blank:"0" blankclass:"feature"`
	Floor       *float64        `yaml:"floor" blank:"0" blankclass:"rate"`
	Cap         *float64        `yaml:"cap" blank:"no cap" blankclass:"rate"`
}

func (f dynamicLapseFile) build() (*DynamicLapse, error) {
	d := &DynamicLapse{}
	b := &block{key: "dynamic_lapse"}
	var err error
	d.Market, err = f.Market.build(b.at("market_rate"))
	b.add(err)
	d.Sensitivity = yamlx.DeclaredValue(f, "Sensitivity", f.Sensitivity) // blank: 0, no dynamic effect
	d.Floor = yamlx.DeclaredValue(f, "Floor", f.Floor)                   // blank: no floor (the factor's least, 0)
	d.Cap = yamlx.DeclaredValue(f, "Cap", f.Cap, math.MaxFloat64)        // blank: no cap
	return d, errors.Join(b.errs...)
}

// LapseBlock is a lapse block read on its own (ReadLapse): its rates by
// policy year (or the table file they are read from, RatesTable, Rates
// then the zero Varying), scale, addition and skew, and its dynamic lapse
// (the zero Varying when the block has none).
type LapseBlock struct {
	RatesTable       string
	Rates, Skew      Varying[[]float64]
	Scalar, Additive Varying[float64]
	Dynamic          Varying[*DynamicLapse]
}

// ReadLapse reads a lapse block (the YAML under lapse:) through the
// loader's keys and checks: the GUI's read-back puts the block in words
// from what it builds.
func ReadLapse(raw []byte) (*LapseBlock, error) {
	var f lapseFile
	if err := yamlx.Decode(raw, &f); err != nil {
		return nil, err
	}
	b := &block{key: "lapse"}
	l := &LapseBlock{
		Scalar:   optional(b, f.Scalar, "scalar", 1),
		Additive: optional(b, f.Additive, "additive", 0),
		Skew:     optional(b, f.Skew, "skew_by_policy_year", []float64{}),
	}
	switch t := f.RatesTable; {
	case t != nil && f.Rates != nil:
		b.addf("give lapse.rates_by_policy_year or lapse.rates_table, not both")
	case t != nil: // the file is read with the product's file (resolveRateTables)
		l.RatesTable = t.File
	default:
		l.Rates = optional(b, f.Rates, "rates_by_policy_year", []float64{}) // left out, no lapses
	}
	b.add(Check(&l.Rates, "lapse.rates_by_policy_year", yamlx.Units)...)
	b.add(Check(&l.Skew, "lapse.skew_by_policy_year", yamlx.Units)...)
	b.add(NonNegative(&l.Scalar, "lapse.scalar")...)
	b.add(l.Additive.Validate(func(a float64) error {
		if a <= -1 || a >= 1 || math.IsNaN(a) {
			return &yamlx.ValueError{Key: "lapse.additive", Value: a, Rule: "is outside (-1, 1) (an annual rate: 0.01 = 1% a year)"}
		}
		return nil
	})...)
	if f.Dynamic != nil {
		f.Dynamic.name = "lapse.dynamic"
		d, err := mapVarying(*f.Dynamic, dynamicLapseFile.build)
		if err != nil {
			b.add(fmt.Errorf("lapse.dynamic: %w", err))
		} else {
			l.Dynamic = d
			b.add(d.Validate(func(d *DynamicLapse) error {
				if err := d.Validate(); err != nil {
					return fmt.Errorf("lapse.dynamic: %w", err)
				}
				return nil
			})...)
		}
	}
	return l, errors.Join(b.errs...)
}
