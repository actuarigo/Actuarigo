package runner

// Commission chargeback output: the columns a line with commission
// chargebacks (commissions.chargebacks, projection/expenses.go) adds to the
// output files, after every other column, through one function
// (chargebackColumns). A file gets them only when it holds a line with
// chargebacks, so other lines' files are unchanged:
//
//	aggregate_cashflows.csv  commission_chargebacks, commissions_net
//	aggregate_summary.csv    pv_commission_chargebacks, pv_commissions_net
//	policy_summary.csv       pv_commission_chargebacks, pv_commissions_net
//	<id>_cashflows.csv       commission_chargebacks, chargeback_rate_death, chargeback_rate_lapse,
//	                         commission_base_per_policy
//	scenario_summary.csv     pv_commission_chargebacks, pv_commissions_net
//	sensitivity_summary.csv  pv_commission_chargebacks, pv_commission_chargebacks_delta
//	statements               commission_chargebacks (income; see financials/statements.go)
//
// commissions and pv_commissions stay gross; the _net columns are gross
// less the chargebacks, which is what net_cash_flow, pv_total_outgo and
// the reserves take. commission_base_per_policy is the base commission paid
// per policy in force to the end of the month (the month's own included),
// the chargeback deaths × chargeback_rate_death × base + lapses ×
// chargeback_rate_lapse × base, at the run's cash_flow_timing. The PVs are
// at the commissions' timing, to the projection start.

import (
	"github.com/actuarigo/actuarigo/projection"
)

// chargebackColumns are the chargeback columns of a file; nil when it
// holds no line with chargebacks. A group with no such line has its
// commissions as commissions_net, so the aggregates' rows read the group
// itself (projection.Aggregate.Chargebacks says which have them), not a
// feature aggregate.
func chargebackColumns(table outTable, o *outCtx) func(int) []string {
	self := func(a *projection.Aggregate) *projection.Aggregate { return a }
	switch table {
	case outCashFlows:
		if !anyChargebacks(o.res) {
			return nil
		}
		return aggMonthly(o.res, o.months, self, []string{"commission_chargebacks", "commissions_net"},
			func(g *projection.Aggregate, t int) []string {
				return []string{ff6(g.CommissionChargebacks[t]), ff6(g.NetCommissions(t))}
			})
	case outSummary:
		if !anyChargebacks(o.res) {
			return nil
		}
		return aggSummary(o.res, self, measureNames(chargebackMeasures),
			func(g *projection.Aggregate) []string { return measureValues(chargebackMeasures, g) })
	case outPolicy:
		return policyCols(o.policy.cb, o.cur, []string{"pv_commission_chargebacks", "pv_commissions_net"},
			func(s *projection.Summary) []string { return pvChargebackRow(s.PV.FlowPVs) })
	case outDetail:
		c := o.flows
		if !c.Chargebacks {
			c = nil
		}
		return detail(c, []string{"commission_chargebacks", "chargeback_rate_death", "chargeback_rate_lapse", "commission_base_per_policy"},
			func(c *projection.CashFlows, t int) []string {
				return []string{ff10(c.CommissionChargebacks[t]), ff10(c.ChargebackRateDeath[t]), ff10(c.ChargebackRateLapse[t]), ff10(c.CommissionBasePerPolicy[t])}
			})
	}
	return nil
}

// anyChargebacks reports whether a group of res has a line with
// chargebacks.
func anyChargebacks(res projection.RunResult) bool {
	return anyGroup(res, func(g *projection.Aggregate) bool { return g.Chargebacks })
}

// chargebackMeasures are the summary files' chargeback columns, in a run
// with chargebacks.
var chargebackMeasures = measures("pv_commission_chargebacks", "pv_commissions_net")

// pvChargebackRow is the PV of the chargebacks and of the commissions net
// of them.
func pvChargebackRow(pv projection.FlowPVs) []string {
	return []string{ff6(pv.CommissionChargebacks), ff6(pv.NetCommissions())}
}
