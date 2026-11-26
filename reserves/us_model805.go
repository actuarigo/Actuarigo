// =============================================================================
// PRODUCT:            Fixed deferred annuity (FDA) and fixed indexed annuity
//
//	(FIA): the guaranteed minimum cash value's rate.
//
// VALUATION BASIS:    Nonforfeiture (minimum cash value) rate — the Model 805
//
//	rate from the 5-year CMT with a per-state floor, at issue
//	and at each redetermination (Model805Rate,
//	us_stat_rates.go).
//
// REGULATORY REGIME:  US statutory (NAIC Model 805, Standard Nonforfeiture Law
//
//	for Individual Deferred Annuities); unvetted
//
// CONFIG:             account_value.contract.minimum_cash_value.rate.model805
//
//	and .redetermination (or fixed_indexed_annuity's), in the
//	liability assumptions (assumptions/model805.go)
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// ResolveMinimumRates turns a basis' Model 805 inputs into rates: the CMT,
// floor and indexed extra reduction, read as whole basis points, through
// Model805Rate; a CMT series (a year-keyed rate series, LoadRateSeries, with
// one rate column) gives a rate for each year it lists. The runner calls it
// once per line, before any policy is projected; the engine reads the rate
// of each contract's year (assumptions.Model805Rate.RateAt) and
// redetermines it from its own series (projection.GuaranteedMinimum).
//
// Simplifications to review:
//
//   - The floor (0.15% since the 9 December 2020 amendment, 1% before, as each
//     state enacts it) is the user's: required, no default.
//   - A CMT series is one rate a calendar year: the year of the issue (or
//     redetermination) date less months_before_issue months. Model 805
//     allows the CMT "as of a date, or averaged over a period" up to 15 months
//     before issue; a monthly series is not read.
//   - Redetermination: the rate is redetermined every every_years policy years
//     from the series cmt_series with the same floor, indexed reduction and
//     lag, and the minimum is carried forward at the new rate. A
//     redetermination date whose year the series does not list keeps the rate
//     in force (the projection reaches years no series has yet).
//   - The indexed extra reduction's condition (its present value no more than
//     the market value of the index benefit) is not checked: there is no
//     option value until AG35, which is deferred. The user sets it only for a
//     contract that meets the condition.
//   - Indebtedness: FDA and FIA have no policy loans, so nothing is deducted
//     for them.

package reserves

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ResolveMinimumRates resolves every Model 805 rate of the basis
// (assumptions.Basis.Model805Rates); each series file is read once.
func ResolveMinimumRates(basis *assumptions.Basis) error {
	series := map[string]*RateSeries{}
	read := func(path string) (*RateSeries, error) {
		if s, ok := series[path]; ok {
			return s, nil
		}
		s, err := LoadRateSeries(path)
		if err != nil {
			return nil, err
		}
		series[path] = s
		return s, nil
	}
	var errs []error
	for _, m := range basis.Model805Rates() {
		errs = append(errs, resolveModel805(m, read))
	}
	return errors.Join(errs...)
}

func resolveModel805(m *assumptions.Model805Rate, read func(string) (*RateSeries, error)) error {
	floor, err := bpOf("model805.floor", m.Floor)
	if err != nil {
		return err
	}
	extra, err := bpOf("model805.indexed_extra_reduction", m.IndexedExtra)
	if err != nil {
		return err
	}
	rateOf := func(cmt BP) float64 { return float64(Model805Rate(cmt, floor, extra)) / 10000 }
	byYear := func(path string) (map[int]float64, error) {
		s, err := read(path)
		if err != nil {
			return nil, err
		}
		if s.Key != "year" || len(s.Columns) != 1 {
			return nil, fmt.Errorf("CMT series %s: the header must be year,<cmt>: one rate column, by year", path)
		}
		ys, _ := s.Years()
		out := make(map[int]float64, len(ys))
		for _, y := range ys {
			cmt, _ := s.Year(y, s.Columns[0]) // the year and column are the series' own
			out[y] = rateOf(cmt)
		}
		return out, nil
	}
	if m.CMT != nil {
		cmt, err := bpOf("model805.cmt", *m.CMT)
		if err != nil {
			return err
		}
		m.SetIssueRates(rateOf(cmt), nil)
	} else {
		ys, err := byYear(m.CMTSeries)
		if err != nil {
			return err
		}
		m.SetIssueRates(0, ys)
	}
	if r := m.Redetermination; r != nil {
		ys, err := byYear(r.CMTSeries)
		if err != nil {
			return err
		}
		r.SetRates(ys)
	}
	return nil
}

// bpOf is a decimal rate as whole basis points, exactly: its shortest
// decimal text read by parseBP (no float64 rounding).
func bpOf(key string, x float64) (BP, error) {
	b, err := parseBP(strconv.FormatFloat(x, 'f', -1, 64))
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return b, nil
}
