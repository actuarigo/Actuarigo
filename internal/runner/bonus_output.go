package runner

// UL account value bonus output: the column a line with
// account_value_bonus_pct_by_policy_year (UL or IUL) adds to the output
// files, after every other column, through one function (bonusColumns). A
// file gets it only when it holds such a line, so other lines' files are
// unchanged:
//
//	aggregate_cashflows.csv  av_bonus
//	<id>_cashflows.csv       av_bonus
//
// av_bonus is the part of interest_credited the bonus adds, all policies
// (projection/accountvalue.go, Account value bonus).

import (
	"github.com/actuarigo/actuarigo/projection"
)

// bonusColumns are the bonus column of a file; nil when it holds no line
// with a bonus.
func bonusColumns(table outTable, o *outCtx) func(int) []string {
	names := []string{"av_bonus"}
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.BonusFlows { return a.Bonus }, names,
			func(b *projection.BonusFlows, t int) []string { return []string{ff6(b.AVBonus[t])} })
	case outDetail:
		return detail(o.flows.Bonus, names, func(b *projection.BonusFlows, t int) []string { return []string{ff10(b.AVBonus[t])} })
	}
	return nil
}
