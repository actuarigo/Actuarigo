package runner

// US statutory reserve adjustments output: the columns a line on the
// us_stat reserve method adds when a band sets deficiency or
// cash_value_floor (reserves/us_stat_life_adjust.go), after every other
// feature's, through one function (usStatColumns). A file gets them only
// when it holds a policy whose band wrote them, so other lines' files are
// unchanged:
//
//	aggregate_cashflows.csv  deficiency_reserve_eom
//	<id>_cashflows.csv       deficiency_reserve_eom, cash_value_floor_excess_eom
//
// Both are for the policies in force at the month-end and are inside
// reserve_eom: reserve_eom = basic + deficiency_reserve_eom +
// cash_value_floor_excess_eom.

import (
	"github.com/actuarigo/actuarigo/projection"
)

// usStatColumns are the US statutory adjustment columns of a file; nil when
// it holds no policy that wrote them.
func usStatColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.USStatAggregate { return a.USStat },
			[]string{"deficiency_reserve_eom"},
			func(u *projection.USStatAggregate, t int) []string { return []string{ff6(u.DeficiencyReserves[t])} })
	case outDetail:
		if !o.flows.HasStatAdjustments() {
			return nil
		}
		return detail(o.flows, []string{"deficiency_reserve_eom", "cash_value_floor_excess_eom"}, func(c *projection.CashFlows, t int) []string {
			return []string{ff10(c.DeficiencyReserves[t]), ff10(c.CashValueFloorExcess[t])}
		})
	}
	return nil
}
