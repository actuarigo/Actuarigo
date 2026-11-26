package reserves

// PRODUCT: any product with indexed strategies (today the AG35 FIA reserve,
// us_stat_ag35.go; open to indexed universal life).
// VALUATION BASIS: the option value of one term's indexed credit, for a
// reserve on updated market values; not vetted (see us_stat_ag35.go's
// simplifications: a flat lognormal index, flat rates and volatility).
// REGULATORY REGIME: US statutory.
//
// The option pricing of one strategy's term, callable on its own: the
// strategy's contractual parameters for the term (or a declared parameter
// for a term in progress) resolved to the projection's option pricer,
// projection.IndexCreditOption, on a flat market.

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// indexOptionMarket is the flat market an indexed credit is priced on:
// annual effective rates and the index's volatility.
type indexOptionMarket struct {
	riskFree, dividendYield, volatility float64
}

// indexedCreditOption resolves the guaranteed credit payoff of strategy s
// for one term (one reset): the term's policy year py from issue, the years
// left to its end, spot the index over its value at the term's start, and
// current the declared parameter of a term in progress (nil: the
// contract's). It reads no annuity or reserve state: price the result with
// its Value (the whole credit) or CallValue (the credit above a strike).
func indexedCreditOption(s *assumptions.PolicyFIAStrategy, py int, years, spot float64, current *float64, m indexOptionMarket) projection.IndexCreditOption {
	o := projection.IndexCreditOption{Years: years, Spot: spot, RiskFree: m.riskFree, DividendYield: m.dividendYield, Volatility: m.volatility,
		Floor: s.Floor, Participation: s.Participation.AtOr(py, 1), Spread: s.Spread.AtOr(py, 0), Multiplier: s.CreditMultiplier.AtOr(py, 1), SpreadFirst: s.SpreadFirst}
	if len(s.Cap) > 0 {
		o.Cap = &s.Cap[min(max(py-1, 0), len(s.Cap)-1)]
	} else if s.Method == assumptions.FIACap {
		zero := 0.0
		o.Cap = &zero
	}
	if s.Renewal != nil {
		x := s.Renewal.Guaranteed
		if current != nil {
			x = *current
		}
		switch s.Renewal.Solve {
		case assumptions.SolveCap:
			o.Cap = &s.Renewal.Guaranteed
			if current != nil {
				o.Cap = current
			}
		case assumptions.SolveParticipation:
			o.Participation = x
		case assumptions.SolveSpread:
			o.Spread = x
		}
	} else if current != nil {
		switch s.Method {
		case assumptions.FIACap:
			o.Cap = current
		case assumptions.FIAParticipation:
			o.Participation = *current
		case assumptions.FIASpread:
			o.Spread = *current
		}
	}
	if s.Method == assumptions.FIATrigger {
		x := s.TriggerRate.AtOr(py, 0)
		if current != nil {
			x = *current
		}
		o.Trigger = &x
		o.TriggerLevel = s.TriggerLevel
	}
	return o
}

func indexedAggregate(s *assumptions.PolicyFIAStrategy) bool {
	return s.IndexMeasure == assumptions.MeasureMonthlyAverage || s.Method == assumptions.FIAMonthlySum
}

func setIndexedAggregate(o *projection.IndexCreditOption, s *assumptions.PolicyFIAStrategy, py, months int, progress float64, current *float64, average projection.IndexAverageProgress, inProgress bool) {
	o.Aggregate = &projection.IndexAggregate{Months: months}
	o.Spot = 1
	if s.Method == assumptions.FIAMonthlySum {
		o.Aggregate.MonthlySum = true
		o.Aggregate.Cap = s.MonthlyCap.AtOr(py, 0)
		o.Participation, o.Spread, o.Cap = 1, 0, nil
		if inProgress {
			o.Aggregate.Sum = progress
			if current != nil {
				o.Aggregate.Cap = *current
			}
		}
	} else if inProgress && average.Months > 0 {
		o.Aggregate.Sum, o.Aggregate.Observed, o.Spot = average.Sum, average.Months, average.Spot
	}
}
