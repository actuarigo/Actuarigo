package projection

// Crediting rates for fixed accounts: a declared rate that is reset at the
// end of each guarantee period, either to a specified rate or from an
// interest rate scenario.
//
// A CreditingRate splits a policy's life into guarantee periods of
// GuaranteeMonths, counted from issue. The rate set at the start of a period
// holds for the whole period. Each rate comes from one of three sources:
//   - Issue: the period that starts at issue, for a policy issued during
//     the projection;
//   - Stub: the rest of the period a policy is part-way through at the
//     valuation date;
//   - Renewal: every other period, set when it starts.
//
// A period that starts exactly at the valuation date is a renewal (or the
// issue period, for a policy issued then), not a stub.
//
// Each source is a specified rate, a tenor of the interest rate scenario,
// or the asset pool's earned rate (Portfolio: the net investment earned
// rate, NIER, or the gross with Gross). A scenario source reads a tenor
// from the interest rate scenario at the time the period starts (time
// index t for projection month t+1, so 0 for the valuation date), an
// earned one the earned rate then (CreditingContext.EarnedPath), times
// Scalar plus Spread:
//
//	rate = Scalar × scenario rate(tenor, start) + Spread
//	rate = Scalar × earned rate(start) + Spread
//
// Every rate, specified or from the scenario, is then held between the
// guaranteed Floor and the Ceiling:
//
//	credited = min(Ceiling, max(Floor, rate))
//
// A contract's in-force record may give its current declared rate
// (Current), which then holds for the rest of the period in progress at the
// valuation date in place of the source for it, held between the floor and
// the ceiling too. A specified stub or issue rate, or a current rate, that
// the floor or ceiling moves is reported (CreditingContext.Clamped), for
// the run's warning.
//
// HoldStub holds the rate set at the valuation date for the whole
// projection: Current, else Stub (Issue for a policy issued then), within
// the floor and ceiling, is never reset, and Renewal is not read. The held
// rate is a specified or scenario rate: a held stub or renewal does not
// read the earned rate.

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// DefaultCreditingCeiling is the ceiling on a CreditingRate that leaves it
// nil: 1.00, so a rate left without a ceiling is in effect not capped.
const DefaultCreditingCeiling = 1.00

// DefaultDeclaredCeiling is the ceiling on an FIA's or IUL's fixed strategy
// declared rate (DeclaredCredit) that leaves it nil.
const DefaultDeclaredCeiling = assumptions.DefaultDeclaredCeiling

// EarnedPaths are the earned rate paths a crediting rule reads at each time
// index (Engine.SetEarnedPath): the net and the gross. Gross is nil when
// the run gives one rate (NIER financials): it reads Net.
type EarnedPaths struct {
	Net, Gross []float64
}

// of is the net or the gross path.
func (p EarnedPaths) of(gross bool) []float64 {
	if gross && p.Gross != nil {
		return p.Gross
	}
	return p.Net
}

// from is the paths from time index m on.
func (p EarnedPaths) from(m int) EarnedPaths {
	if p.Net != nil {
		p.Net = p.Net[m:]
	}
	if p.Gross != nil {
		p.Gross = p.Gross[m:]
	}
	return p
}

// CreditingRate is a fixed account's declared rate, reset each guarantee
// period. Rates are annual effective.
type CreditingRate struct {
	// GuaranteeMonths is how long each rate lasts, from the start of its
	// guarantee period (12 for a rate declared each policy year).
	GuaranteeMonths int
	Stub            scenarios.RateSource // the rest of the period in progress at the valuation date
	Issue           scenarios.RateSource // the first period, for a policy issued in the projection
	Renewal         scenarios.RateSource // every later period
	Floor           float64              // guaranteed minimum
	Ceiling         *float64             // nil means DefaultCreditingCeiling (1.00)
	HoldStub        bool                 // the rate set at the valuation date holds for the whole projection
	// NoIssue: no Issue rate (nor a Renewal to take it from), so a policy
	// issued in the projection has no first-period rate: Rates says so.
	NoIssue bool
	// Current is the contract's declared rate for the guarantee period in
	// progress at the projection start, from its in-force record. When set,
	// it holds from the projection start to the end of that period in place
	// of the Stub (or the Issue or Renewal rate, for a period that starts
	// then), held between Floor and Ceiling. nil reads the sources.
	Current *float64
}

// creditingRate is the fixed account's CreditingRate from a crediting block
// (UL's, FDA's, ISWL's), every field carried, with the record's current
// declared rate (nil: none).
func creditingRate(c assumptions.AVCrediting, current *float64) CreditingRate {
	return CreditingRate{GuaranteeMonths: c.GuaranteeMonths, Stub: c.Stub, Issue: c.Issue, Renewal: c.Renewal,
		Floor: c.Floor, Ceiling: c.Ceiling, HoldStub: c.HoldStub, NoIssue: c.NoIssue, Current: current}
}

// CreditingContext is what a Crediting needs to set its rates for one model
// point.
type CreditingContext struct {
	DurationMonths int // policy months completed at the projection start
	Months         int // projection months
	// Rates and Scenario (numbered from 1) are the interest rate scenario
	// the projection runs on; Rates is nil when there is none.
	Rates    *scenarios.InterestRates
	Scenario int
	// EarnedPath is the earned rate read at each time index
	// (Engine.SetEarnedPath): the rate a guarantee period starting at t
	// reads, by a source's earned_rate: portfolio; nil when the run gives
	// none.
	EarnedPath EarnedPaths
	// Clamped, when set, is set true when the floor or the ceiling moves
	// the rate set at the projection start from an input: a specified stub
	// or issue rate, or the record's current rate (inputAtStart).
	Clamped *bool
}

func (c CreditingRate) ceiling() float64 {
	if c.Ceiling == nil {
		return DefaultCreditingCeiling
	}
	return *c.Ceiling
}

// Validate checks the crediting rate on its own, without a scenario.
func (c CreditingRate) Validate() error {
	errs := []error{yamlx.AtLeastInt("guarantee period months", c.GuaranteeMonths, 1)} // nil entries are fine: errors.Join drops them
	if c.Floor > c.ceiling() {
		errs = append(errs, fmt.Errorf("floor %v is above the ceiling %v", c.Floor, c.ceiling()))
	}
	errs = append(errs, yamlx.AboveMinusOne("floor", c.Floor))
	if r := c.Current; r != nil {
		errs = append(errs, yamlx.AboveMinusOne("current declared rate", *r))
	}
	srcs, n := c.sources()
	for _, s := range srcs[:n] {
		if err := s.src.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.name, err))
		}
		if s.src.Portfolio {
			errs = append(errs, yamlx.Hint(yamlx.NonNegative(s.name+": earned rate scalar", s.src.Scalar), "1 for the earned rate as is"))
			if math.IsNaN(s.src.Spread) {
				errs = append(errs, fmt.Errorf("%s: earned rate spread = %v is not a number", s.name, s.src.Spread))
			}
		}
	}
	if c.HoldStub && c.Stub.Portfolio {
		errs = append(errs, errors.New("hold_stub holds a declared or scenario rate; the stub here reads the earned rate"))
	}
	return errors.Join(errs...)
}

// rateSource is one of a CreditingRate's sources, named.
type rateSource struct {
	name string
	src  scenarios.RateSource
	at   int // 0 stub, 1 issue, 2 renewal
}

// sources are the rate sources the crediting reads, of stub, issue and
// renewal, each with its place in Rates' paths: renewal is not read
// when the stub rate is held, nor issue when there is none.
func (c CreditingRate) sources() (s [3]rateSource, n int) {
	s[n], n = rateSource{"stub", c.Stub, 0}, n+1
	if !c.NoIssue {
		s[n], n = rateSource{"issue", c.Issue, 1}, n+1
	}
	if !c.HoldStub {
		s[n], n = rateSource{"renewal", c.Renewal, 2}, n+1
	}
	return s, n
}

// inputAtStart reports whether the rate set at the projection start, in
// policy month dur, is an input: the record's current rate, or a specified
// (not scenario or earned) stub or issue rate; a renewal's is not.
func (c CreditingRate) inputAtStart(dur int) bool {
	specified := func(s scenarios.RateSource) bool { return !s.ReadsScenario() && !s.Portfolio }
	switch {
	case c.Current != nil:
		return true
	case dur == 0:
		return specified(c.Issue)
	case dur%c.GuaranteeMonths != 0 || c.HoldStub:
		return specified(c.Stub)
	}
	return false
}

// sourcePath is a source's rate at each of the context's months, before
// the floor and ceiling: the specified rate, the scenario's path, or the
// earned rate's (Scalar × earned rate + Spread).
func sourcePath(src scenarios.RateSource, ctx CreditingContext) ([]float64, error) {
	if !src.Portfolio {
		return src.Path(ctx.Rates, ctx.Scenario, ctx.Months)
	}
	path := ctx.EarnedPath.of(src.Gross)
	if len(path) < ctx.Months {
		return nil, fmt.Errorf("earned_rate: portfolio needs the portfolio's earned rate for %d months, but has %d (give a financials config with an asset portfolio or a NIER)", ctx.Months, len(path))
	}
	out := make([]float64, ctx.Months)
	for t := range out {
		r := src.Scalar*path[t] + src.Spread
		out[t] = r
		if r <= -1 || math.IsNaN(r) || math.IsInf(r, 0) { // yamlx.AboveMinusOne's test, before building its key: this runs every month
			return nil, earnedRateError(src, ctx, t, path[t], r)
		}
	}
	return out, nil
}

// earnedRateError is the error of a rate r built from the portfolio's
// earned rate (Scalar × earned + Spread) at time index t that is at or
// below -1: the scenario (in a scenario run), the month and how it was
// built. The caller names the record and the rate.
func earnedRateError(src scenarios.RateSource, ctx CreditingContext, t int, earned, r float64) error {
	where := fmt.Sprintf("month %d", t+1)
	if ctx.Scenario > 0 {
		where = fmt.Sprintf("scenario %d, %s", ctx.Scenario, where)
	}
	return yamlx.AboveMinusOne(fmt.Sprintf("%s: the portfolio's earned rate %v × scalar %v + spread %v", where, earned, src.Scalar, src.Spread), r)
}

// Rates returns the credited rate in each projection month.
func (c CreditingRate) Rates(ctx CreditingContext) ([]float64, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	// The rate each source gives at each time index, before the floor and
	// ceiling.
	if c.NoIssue && ctx.DurationMonths == 0 {
		return nil, errors.New("a policy issued during the projection needs a first-period rate: give crediting.issue or crediting.renewal")
	}
	var stub, issue, renewal []float64
	srcs, n := c.sources()
	outs := [3]*[]float64{&stub, &issue, &renewal}
	for _, p := range srcs[:n] {
		path, err := sourcePath(p.src, ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.name, err)
		}
		*outs[p.at] = path
	}
	out := make([]float64, ctx.Months)
	cur := 0.0
	for t := range out {
		dur := ctx.DurationMonths + t
		if t == 0 || !c.HoldStub && dur%c.GuaranteeMonths == 0 { // a rate is set
			path := renewal
			switch {
			case dur == 0:
				path = issue
			case dur%c.GuaranteeMonths != 0 || c.HoldStub: // t == 0, part-way through a period (or held from the valuation date)
				path = stub
			}
			raw := path[t]
			if t == 0 && c.Current != nil {
				raw = *c.Current
			}
			cur = math.Min(c.ceiling(), math.Max(c.Floor, raw))
			if t == 0 && cur != raw && ctx.Clamped != nil && c.inputAtStart(dur) {
				*ctx.Clamped = true
			}
		}
		out[t] = cur
	}
	return out, nil
}
