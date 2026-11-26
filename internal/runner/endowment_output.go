package runner

// Endowment output: the columns an endowment line adds to the output files,
// after every other column (an FIA's and secondary guarantees' included),
// through one function (endowmentColumns). A file gets them only when it
// holds an endowment, so other lines' files are unchanged:
//
//	aggregate_cashflows.csv  survival_benefits, matured_policies
//	aggregate_summary.csv    pv_maturities, pv_survival_benefits
//	<id>_cashflows.csv       survival_benefits, matured_policies
//
// The maturity benefits and the survival benefits paid, both inside
// surrenders (projection/endowment.go), are every line's maturities column
// (inforce_output.go); survival_benefits is its survival benefit part, and
// matured_policies the policies maturing at the end of the term (an
// endowment counts none as expiries), with an accelerated CI rider's
// residual group (maturity_count has the base's). The PVs are at the surrender timing, to the projection start,
// and pv_maturities includes pv_survival_benefits. Amounts are for every
// endowment policy of the group (a universal life's maturities are not in
// them).

import (
	"github.com/actuarigo/actuarigo/projection"
)

// endowmentColumns are the endowment columns of a file; nil when it holds
// no endowment.
func endowmentColumns(table outTable, o *outCtx) func(int) []string {
	monthly := []string{"survival_benefits", "matured_policies"}
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.EndowmentAggregate { return a.Endowment }, monthly,
			func(e *projection.EndowmentAggregate, t int) []string {
				return []string{ff6(e.SurvivalBenefits[t]), ff6(e.Matured[t])}
			})
	case outSummary:
		return aggSummary(o.res, func(a *projection.Aggregate) *projection.EndowmentAggregate { return a.Endowment }, []string{"pv_maturities", "pv_survival_benefits"},
			func(e *projection.EndowmentAggregate) []string {
				return []string{ff6(e.PVMaturities), ff6(e.PVSurvivalBenefits)}
			})
	case outDetail:
		return detail(o.flows.Endowment, monthly, func(e *projection.EndowmentFlows, t int) []string {
			return []string{ff10(e.SurvivalBenefits[t]), ff10(e.Matured[t])}
		})
	}
	return nil
}
