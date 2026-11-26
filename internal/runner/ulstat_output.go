package runner

// US statutory universal life reserve output: the columns a UL line on the
// us_stat reserve method adds (reserves/us_stat_ul.go: Model 585 and
// Model 830 §7 with AG 38), after every other feature's, through
// one function (ulStatColumns). A file gets them only when it holds such a
// line, so other lines' files are unchanged:
//
//	aggregate_cashflows.csv  ul_585_reserve_eom, sg_basic_reserve_eom, sg_deficiency_reserve_eom
//	<id>_cashflows.csv       the same
//
// Each is for the policies in force at the month-end: the Model 585 UL
// CRVM reserve, and while a secondary guarantee is in force the Model 830
// §7 secondary guarantee basic and deficiency reserves (0 once it is lost
// or ended). reserve_eom is the minimum reserve, the greater of the 585
// reserve and the §7 total while the guarantee is in force (Model 830
// §7D), the 585 reserve after. AG 38 adjusts the §7 basic and deficiency
// pair for prefunding and catch-up. Unvetted; see us_stat_ag38.go.

import (
	"github.com/actuarigo/actuarigo/projection"
)

var ulStatHeader = []string{"ul_585_reserve_eom", "sg_basic_reserve_eom", "sg_deficiency_reserve_eom"}

// ulStatColumns are the UL statutory reserve's part columns of a file; nil
// when it holds no line with them.
func ulStatColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.ULStatAggregate { return a.ULStat },
			ulStatHeader, func(d *projection.ULStatAggregate, t int) []string {
				return []string{ff6(d.UL585[t]), ff6(d.SGBasic[t]), ff6(d.SGDeficiency[t])}
			})
	case outDetail:
		return detail(o.flows.ULStat, ulStatHeader, func(d *projection.ULStatFlows, t int) []string {
			return []string{ff10(d.UL585[t]), ff10(d.SGBasic[t]), ff10(d.SGDeficiency[t])}
		})
	}
	return nil
}
