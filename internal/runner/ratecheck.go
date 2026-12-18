package runner

// The check of the rates a run builds from the interest rate scenarios
// before it projects (IV1e): every rate source the run's lines, treaties
// and asset portfolios declare that reads a tenor (a line's from
// assumptions.Basis.ScenarioRateSources, its modco treaties' modco_rate,
// the portfolios' cash and borrowing rates) is built for every scenario
// the run projects (scenarios.RateSource.PathInto, which checks each rate
// it builds). A rate at or below -1 refuses the run before any record is
// projected, with every source and scenario it fails in, in one error.
// Rates that exist only once the projection runs (an earned rate's
// crediting, reinvestment yields) are checked where they are used.

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// checkBuiltRates builds and checks the rates of the run's lines and asset
// portfolios on the scenarios the run projects (see the top of this
// file). A line whose basis does not load, or a scenario list that does
// not resolve, is left to the run to report.
func checkBuiltRates(o Options, sh shared, lines []projection.Line) error {
	set := sh.settings
	months := set.RunConfig().HorizonMonths
	if months <= 0 {
		return nil
	}
	// The scenarios the run projects: the list (runScenarios), else the
	// projection's one (a single run), else each file's own.
	var nums []int
	if strings.TrimSpace(o.Scenarios) != "" {
		if !set.HasScenarios() {
			return nil
		}
		var err error
		if nums, err = scenarios.ResolveList(o.Scenarios, set.ScenarioCount(), set.ScenarioFile()); err != nil {
			return nil
		}
	} else if sh.scenario > 0 {
		nums = []int{sh.scenario}
	}
	on := func(own int) []int {
		if nums != nil {
			return nums
		}
		return []int{max(own, 1)}
	}
	buf := make([]float64, months)
	var errs []error
	check := func(where string, s scenarios.RateSource, rates *scenarios.InterestRates, scs []int) {
		if !s.ReadsScenario() || rates == nil {
			return
		}
		for _, sc := range scs {
			if err := s.PathInto(buf, rates, sc); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", where, err))
			}
		}
	}
	for _, line := range lines {
		sh.inputs = nil // this read records no input; the line's own load does
		basis, err := loadBasis(line, sh)
		if err != nil {
			continue
		}
		rates, own := basis.InterestScenarios()
		if rates == nil {
			rates, own = basis.ProjectionInterestRates, 1
		}
		for _, s := range basis.ScenarioRateSources() {
			check(fmt.Sprintf("line %s: %s: %s", line.Name, basis.SourceFile, s.Name), s.Source, rates, on(own))
		}
		if ts := sh.treaties[line.Name]; ts != nil {
			for _, t := range ts.Treaties {
				if t.Form == reinsurance.Modco {
					check(fmt.Sprintf("line %s: %s: treaty %s: modco_rate", line.Name, ts.SourceFile, t.Name), t.ModcoRate, rates, on(own))
				}
			}
		}
	}
	var pools []*assets.Config
	if fin := sh.finCfg; fin != nil && fin.InvestmentIncome == financials.IncomeAssetPortfolio && fin.Assets != nil {
		pools = append(pools, fin.Assets)
		if ss := sh.segments; ss != nil {
			for _, p := range ss.pools {
				if p.cfg != nil && !slices.Contains(pools, p.cfg) {
					pools = append(pools, p.cfg)
				}
			}
		}
	}
	for _, a := range pools {
		for _, r := range []struct {
			key string
			src *scenarios.RateSource
		}{{"cash.rate", a.Cash.Rate}, {"cash.borrowing_rate", a.Cash.BorrowingRate}} {
			if r.src != nil {
				check(fmt.Sprintf("%s: %s", a.SourceFile, r.key), *r.src, a.InterestRates, on(a.Scenario))
			}
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("a rate built from the interest rate scenarios is at or below -1, so nothing was projected:\n%w", errors.Join(errs...))
}
