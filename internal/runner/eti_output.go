package runner

// Extended term insurance output: the columns a line whose policies elect
// ETI (projection/eti.go) adds to the output files, after every other
// column, through one function (etiColumns). A file gets them only when it
// holds a policy electing ETI, so other lines' files are unchanged:
//
//	aggregate_cashflows.csv  eti_elections, eti_in_force, eti_amount_in_force, eti_deaths, eti_expiries
//	aggregate_summary.csv    end_eti_in_force
//	<id>_cashflows.csv       eti_elections, eti_in_force, eti_amount_in_force, eti_deaths, eti_expiries
//
// eti_elections are the month's lapses taking ETI; eti_in_force and
// eti_amount_in_force the ETI policies and their amounts at the start of
// the month; eti_deaths their deaths (their death benefits, amount × q, are
// in death_benefits); eti_expiries the ETI policies whose period ends at
// the month-end (not in expiries). end_eti_in_force is the ETI policies in
// force at the end of the projection.

import (
	"github.com/actuarigo/actuarigo/projection"
)

var etiMonthlyHeader = []string{"eti_elections", "eti_in_force", "eti_amount_in_force", "eti_deaths", "eti_expiries"}

// etiColumns are the ETI columns of a file; nil when it holds no policy
// electing ETI.
func etiColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.ETIAggregate { return a.ETI }, etiMonthlyHeader,
			func(e *projection.ETIAggregate, t int) []string {
				return []string{ff6(e.Elections[t]), ff6(e.InForce[t]), ff6(e.AmountInForce[t]), ff6(e.Deaths[t]), ff6(e.Expiries[t])}
			})
	case outSummary:
		return aggSummary(o.res, func(a *projection.Aggregate) *projection.ETIAggregate { return a.ETI }, []string{"end_eti_in_force"},
			func(e *projection.ETIAggregate) []string { return []string{ff6(e.EndInForce)} })
	case outDetail:
		return detail(o.flows.ETI, etiMonthlyHeader, func(e *projection.ETIFlows, t int) []string {
			return []string{ff10(e.Elections[t]), ff10(e.InForce[t]), ff10(e.AmountInForce[t]), ff10(e.Deaths[t]), ff10(e.Expiries[t])}
		})
	}
	return nil
}
