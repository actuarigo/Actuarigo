package runner

// Interest-sensitive whole life output: the columns a line with product
// iswl adds to the output files, after every other column (an FIA's and a
// secondary guarantee's included), through one function (iswlColumns). A
// file gets them only when it holds such a line, so other lines' files are
// unchanged:
//
//	aggregate_cashflows.csv  fund_eom, guaranteed_fund_eom, excess_interest,
//	                         increased_face_bom, excess_interest_cumulative,
//	                         increased_face_cv_change
//	<id>_cashflows.csv       the same
//
// All are for all policies. excess_interest is the month's excess interest
// (the month's change in the fund's excess over the guaranteed fund, with
// what a conversion took added back), excess_interest_cumulative the excess
// at the month-end (what a conversion converts; under credited_to_fund the
// whole excess since the valuation date), and increased_face_cv_change the
// month's change in the increased sum assured's cash value in force, which
// account_value_bom and account_value_eom include: with the account value
// columns it closes the roll-forward. The increased sum assured's paid-up additions
// columns (pua_face_bom, pua_purchased, dividends_to_pua for the excess
// converted, pua_death_benefits, pua_cash_value_per_policy_eom,
// pua_surrenders) are the participating columns (par_output.go), and the
// fund's COI, policy fees, net amount at risk and fund floor
// (corridor_binding) the universal life columns.

import (
	"github.com/actuarigo/actuarigo/projection"
)

var iswlHeader = []string{"fund_eom", "guaranteed_fund_eom", "excess_interest", "increased_face_bom", "excess_interest_cumulative", "increased_face_cv_change"}

// iswlColumns are the ISWL columns of a file; nil when it holds no ISWL.
func iswlColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.ISWLAggregate { return a.ISWL }, iswlHeader,
			func(a *projection.ISWLAggregate, t int) []string {
				return []string{ff6(a.Fund[t]), ff6(a.GuaranteedFund[t]), ff6(a.ExcessInterest[t]), ff6(a.IncreasedFace[t]),
					ff6(a.ExcessInterestCumulative[t]), ff6(a.IncreasedFaceCVChange[t])}
			})
	case outDetail:
		return detail(o.flows.ISWL, iswlHeader, func(f *projection.ISWLFlows, t int) []string {
			return []string{ff10(f.Fund[t]), ff10(f.GuaranteedFund[t]), ff10(f.ExcessInterest[t]), ff10(f.IncreasedFace[t]),
				ff10(f.ExcessInterestCumulative[t]), ff10(f.IncreasedFaceCVChange[t])}
		})
	}
	return nil
}
