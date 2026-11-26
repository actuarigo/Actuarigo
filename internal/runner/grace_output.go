package runner

// UL grace period output: the columns a line with
// universal_life.grace_period_months above 0 (UL or IUL) adds to the output
// files, after every other column, through one function (graceColumns). A
// file gets them only when it holds such a line, so other lines' files are
// unchanged:
//
//	aggregate_cashflows.csv  grace_in_force, grace_arrears
//	<id>_cashflows.csv       grace_in_force, grace_arrears
//
// grace_in_force is the policies in their grace period at the month-end
// (in default, not yet lapsed: projection/accountvalue.go, Default and
// grace), and grace_arrears the charges they owe then (all policies).

import (
	"github.com/actuarigo/actuarigo/projection"
)

// graceColumns are the grace period columns of a file; nil when it holds no
// line with a grace period.
func graceColumns(table outTable, o *outCtx) func(int) []string {
	names := []string{"grace_in_force", "grace_arrears"}
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.GraceFlows { return a.Grace }, names,
			func(g *projection.GraceFlows, t int) []string { return []string{ff6(g.InForce[t]), ff6(g.Arrears[t])} })
	case outDetail:
		return detail(o.flows.Grace, names, func(g *projection.GraceFlows, t int) []string {
			return []string{ff10(g.InForce[t]), ff10(g.Arrears[t])}
		})
	}
	return nil
}
