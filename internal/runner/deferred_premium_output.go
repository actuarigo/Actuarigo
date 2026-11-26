package runner

// Deferred premium asset output: the column a line whose reserve basis holds
// a deferred premium asset (the us_stat mean reserve with
// deferred_premium_asset: true, reserves/us_stat_timing.go) adds to the
// output files, after every other feature's, through one function
// (deferredPremiumColumns). A file gets it only when it holds such a line,
// so other lines' files are unchanged:
//
//	aggregate_cashflows.csv  deferred_premium_asset_eom
//	<id>_cashflows.csv       deferred_premium_asset_eom
//
// deferred_premium_asset_eom is the valuation net premiums of the policy
// year not yet due at the month-end, for the policies the mean reserve is
// held for. reserve_eom stays the mean reserve: the asset is not netted from
// it, nor in the statements.

import (
	"github.com/actuarigo/actuarigo/projection"
)

var deferredPremiumHeader = []string{"deferred_premium_asset_eom"}

// deferredPremiumColumns are the deferred premium asset column of a file;
// nil when it holds no line with one.
func deferredPremiumColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.DeferredPremiumAggregate { return a.DeferredPremium },
			deferredPremiumHeader, func(d *projection.DeferredPremiumAggregate, t int) []string { return []string{ff6(d.Asset[t])} })
	case outDetail:
		return detail(o.flows.DeferredPremium, deferredPremiumHeader, func(d *projection.DeferredPremiumFlows, t int) []string {
			return []string{ff10(d.Asset[t])}
		})
	}
	return nil
}
