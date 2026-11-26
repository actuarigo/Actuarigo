package runner

// Minimum cash value at exits output: the column a line whose every exit
// pays at least the guaranteed minimum cash value (an FDA or FIA with
// minimum_cash_value) adds to the output files, before every other
// feature's (an FIA's strategies come after it), through one function
// (mcvColumns). A file gets it only when it holds such a line, so other
// lines' files are unchanged:
//
//	aggregate_cashflows.csv  mcv_top_up
//	<id>_cashflows.csv       mcv_top_up
//
// mcv_top_up is what the minimum adds, all policies, over what the account
// value pays the contracts leaving: deaths, surrenders, annuitizations,
// maturities and contracts whose account value runs out (paid the minimum
// rather than nothing). It enters the account value at τ for them, so it is
// in the roll-forward (av_output.go), and each exit's av_released_* (and
// annuitization_av) is what it is paid out of: death_benefits,
// annuitization_av, maturities and surrenders include it, and
// surrender_charges are never negative for the minimum
// (projection/fda.go, writeMinimumAtExits).

import (
	"github.com/actuarigo/actuarigo/projection"
)

// mcvColumns are the minimum cash value column of a file; nil when it holds
// no line paying the minimum at exits.
func mcvColumns(table outTable, o *outCtx) func(int) []string {
	names := []string{"mcv_top_up"}
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.AVAggregate {
			if !a.MinimumAtExits {
				return nil
			}
			return a.AV
		}, names, func(g *projection.AVAggregate, t int) []string { return []string{ff6(g.MCVTopUp[t])} })
	case outDetail:
		if !o.flows.MinimumAtExits() {
			return nil
		}
		return detail(o.flows, names, func(c *projection.CashFlows, t int) []string { return []string{ff10(c.MCVTopUp[t])} })
	}
	return nil
}
