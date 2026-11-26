package assets

import (
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Hooks for the matching strategies, duration_match and key_rate_match.
// Their YAML is read and checked (below) and then rejected as not yet
// supported; the analytics they need are built (analytics.go, Context) and
// reported in alm_metrics.csv whatever the strategy.
//
//	strategy:
//	  kind: duration_match            # or key_rate_match
//	  target: liabilities             # the only target for now
//	  tolerance_years: 0.25           # the gap left alone
//	  tenors: [2y, 5y, 10y, 30y]      # key_rate_match: the key rates to close
//	  weights: {...}                  # bounds and the cash share, as invest_new_money
//	  shortfall: sell_pro_rata
//
// Intended algorithm (a later spec builds it on Matcher): at the end of each
// month, after the shortfall rule as invest_new_money:
//
//  1. g = Gap(s, x): duration_match one element, the dollar duration gap
//     PV_A × D_A − PV_L × D_L (Analytics.DollarDuration of Context.Portfolio
//     and Context.Liabilities; ALM.DollarDurationGap, dollar_duration_gap in
//     alm_metrics.csv); key_rate_match one per tenor, the dollar key-rate
//     gaps PV_A × KRD_A,i − PV_L × KRD_L,i (dollar_krd_gap_<tenor>).
//  2. While investable cash is left and |g| / PV_L exceeds tolerance_years
//     in some element: for each template, Profile(i, x) is the same vector
//     for one unit of par bought now; buy the template whose profile, times
//     the next lot of cash (the lot no larger than its weight allows, the
//     weights read as upper bounds on each template's share of the month's
//     new money), most reduces |g| (Euclidean norm); update g.
//  3. Invest what is left as invest_new_money would.
//
// Selling to lengthen or shorten (rather than steering new money only) and
// optimisers are outside it: a matching strategy is a rule the engine runs.
type Matcher interface {
	Strategy
	// Gap is the vector the strategy closes at the end of the month.
	Gap(s *State, x *Context) []float64
	// Profile is that vector's change from one unit of par of template i
	// bought now.
	Profile(i int, x *Context) []float64
}

// buildHook checks a duration_match or key_rate_match strategy, then rejects
// it: the kinds are hooks only.
func (sp *StrategySpec) buildHook(f *strategyFile, errs *errList) {
	if f.Target == nil {
		errs.addf("%w", yamlx.Missing("target", "liabilities"))
	} else if t, err := yamlx.Choice("target", *f.Target, "liabilities"); err != nil {
		errs.addf("%w", err)
	} else {
		sp.Target = t
	}
	if f.ToleranceYears == nil {
		errs.addf("%w", yamlx.Missing("tolerance_years", "the duration gap left alone, e.g. 0.25"))
	} else {
		sp.ToleranceYears = *f.ToleranceYears
		if err := yamlx.NonNegative("tolerance_years", sp.ToleranceYears); err != nil {
			errs.addf("%w", err)
		}
	}
	if sp.Kind == StrategyKeyRateMatch {
		if len(f.Tenors) == 0 {
			errs.addf("%w", yamlx.Missing("tenors", "the key rates to match, such as [2y, 5y, 10y]"))
		}
		for _, t := range f.Tenors {
			if _, err := scenarios.ParseTenor(strings.TrimSpace(t)); err != nil {
				errs.addf("tenors: %v", err)
			}
			sp.Tenors = append(sp.Tenors, strings.TrimSpace(t))
		}
	}
	errs.addf("kind %s is not yet supported: its analytics are built (alm_metrics.csv) but not the strategy (see assets/strategy_hooks.go)", sp.Kind)
}
