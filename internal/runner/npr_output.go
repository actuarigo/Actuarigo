package runner

// VM-20 net premium reserve output: the columns a term line on a us_stat
// band with method vm20_npr adds (reserves/us_stat_vm20_npr.go: VM-20 3.E
// and 8.B), after every other feature's, through one function
// (nprColumns). A file gets them only when it holds such a line, so other
// lines' files are unchanged:
//
//	aggregate_cashflows.csv  npr_reinsurance_credit_eom, minimum_npr_eom
//	<id>_cashflows.csv       the same
//
// Both are for the policies in force at the month-end: the credit for
// reinsurance ceded against the NPR, and the policy minimum NPR, the NPR
// (reserve_eom, the gross NPR) less the credit. These calculations have not been vetted. Do not rely on them for valuation reporting.
// (The run log and the policy summary's reserve_method say so for the line.)

import (
	"github.com/actuarigo/actuarigo/projection"
)

var nprHeader = []string{"npr_reinsurance_credit_eom", "minimum_npr_eom"}

// nprColumns are the VM-20 NPR credit columns of a file; nil when it holds
// no line with them.
func nprColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.NPRAggregate { return a.NPR },
			nprHeader, func(d *projection.NPRAggregate, t int) []string {
				return []string{ff6(d.ReinsuranceCredit[t]), ff6(d.MinimumNPR[t])}
			})
	case outDetail:
		return detail(o.flows.NPR, nprHeader, func(d *projection.NPRFlows, t int) []string {
			return []string{ff10(d.ReinsuranceCredit[t]), ff10(d.MinimumNPR[t])}
		})
	}
	return nil
}
