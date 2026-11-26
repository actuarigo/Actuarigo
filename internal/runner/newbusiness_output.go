package runner

// New business output: the columns a new business line (newbusiness.go)
// adds to the output files, after every other column. A file gets them
// only when it holds new issues (a <line>_nb folder, or the company files
// of a run with one), so other files are unchanged:
//
//	aggregate_cashflows.csv  new_issues (policies issued in the month) and
//	                         new_business_premium (their first premium:
//	                         the premium of the issue month)
//	aggregate_summary.csv    issues (policies issued over the projection)
//	                         and issue_months (the first and last months
//	                         issued in, period starts, ";"-separated)
//	policy_summary.csv       issue_month (the projection month of issue,
//	                         from 1) on a new business line

import (
	"strconv"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// newBusinessColumns are the new business columns of a file; nil when it
// holds no new issues (the aggregates: no group has any; the policy
// summary: not a new business line).
func newBusinessColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.NewBusinessAggregate { return a.NewBusiness },
			[]string{"new_issues", "new_business_premium"},
			func(nb *projection.NewBusinessAggregate, t int) []string {
				return []string{ff6(nb.Issued[t]), ff6(nb.FirstPremium[t])}
			})
	case outSummary:
		// A group with no new issues has no issue months: blank, not 0.
		if !anyGroup(o.res, func(g *projection.Aggregate) bool { return g.NewBusiness != nil }) {
			return nil
		}
		start := func(m int) string {
			return projection.AddMonths(o.valuation.AddDate(0, 0, 1), m).Format(yamlx.DateLayout)
		}
		return perGroup(o.res, []string{"issues", "issue_months"}, func(_ string, g *projection.Aggregate) []string {
			nb := g.NewBusiness
			if nb == nil || nb.FirstMonth < 0 {
				return []string{ff6(0), ""}
			}
			return []string{ff6(nb.Issues()), start(nb.FirstMonth) + ";" + start(nb.LastMonth)}
		})
	case outPolicy:
		return policyCols(o.policy.nb, o.cur, []string{"issue_month"},
			func(s *projection.Summary) []string { return []string{strconv.Itoa(1 - s.ModelPoint.DurationMonths)} })
	}
	return nil
}
