package runner

// US statutory CARVM output: the detail column a policy valued by the
// us_stat CARVM method (reserves/us_stat_carvm.go) adds to its monthly
// detail, through one function (carvmColumns). A detail gets it only for a
// policy the method valued, so every other file is unchanged:
//
//	<id>_cashflows.csv  carvm_binding_duration
//
// carvm_binding_duration is the stream that binds the reserve at the
// month-end and the policy years from issue at which it takes its benefit,
// as <stream>@<years> (years to 4 decimals: exact policy-month dates):
// cash_value (the cash value now), surrender, annuitization, withdrawal
// (free partial withdrawals, then surrender), withdrawal_annuitization
// (free withdrawals, then annuitization), maturity (mandatory benefit
// without surrender charges), income (a GLWB rider's lifetime income
// started at the duration, or already started at the valuation date: its
// duration then the valuation point's; not vetted: see
// reserves/us_stat_carvm_glwb.go), or
// expense_floor (the account value less the expense allowance); blank when
// no policy is in force or an FIA reserve is interpolated between annual
// valuations without a binding current floor.

import (
	"strconv"

	"github.com/actuarigo/actuarigo/projection"
)

// carvmColumns are the CARVM detail column; nil for any other file or
// policy.
func carvmColumns(table outTable, o *outCtx) func(int) []string {
	if table != outDetail || !o.flows.CARVMWritten() {
		return nil
	}
	return detail(o.flows, []string{"carvm_binding_duration"}, func(c *projection.CashFlows, t int) []string {
		b := projection.CARVMBinding(c.CARVM.Stream[t])
		if b == 0 {
			return []string{""}
		}
		return []string{b.String() + "@" + strconv.FormatFloat(c.CARVM.Duration[t], 'f', 4, 64)}
	})
}
