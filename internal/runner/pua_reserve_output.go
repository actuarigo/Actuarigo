package runner

import "github.com/actuarigo/actuarigo/projection"

// puaReserveColumns reports the reserve for paid-up additions and attached
// bonuses inside reserve_eom. Only files holding additions gain the column.
func puaReserveColumns(table outTable, o *outCtx) func(int) []string {
	names := []string{"pua_reserve_eom"}
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.PUAReserveFlows { return a.PUAReserve }, names, func(p *projection.PUAReserveFlows, t int) []string { return []string{ff6(p.Reserve[t])} })
	case outDetail:
		return detail(o.flows.PUAReserve, names, func(p *projection.PUAReserveFlows, t int) []string { return []string{ff10(p.Reserve[t])} })
	}
	return nil
}
