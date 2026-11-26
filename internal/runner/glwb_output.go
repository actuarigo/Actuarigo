package runner

// GLWB rider output: the columns a line with a glwb block adds to the
// output files, after every other column (an FIA's and secondary
// guarantees' included). A file gets them only when it holds such a line,
// so other lines' files are unchanged:
//
//	aggregate_cashflows.csv  glwb_withdrawals, glwb_fees, glwb_payments,
//	                         glwb_benefit_base_eom, glwb_inforce_zero_av
//	aggregate_summary.csv    pv_glwb_payments
//	<id>_cashflows.csv       glwb_benefit_base, glwb_guaranteed_amount,
//	                         glwb_withdrawals, glwb_fee, glwb_payments,
//	                         glwb_utilisation, glwb_moneyness,
//	                         glwb_av_not_withdrawing, glwb_av_withdrawing
//
// Amounts and counts are for all policies, except a policy's per-policy
// benefit base (at τ, after the month's events) and guaranteed annual
// amount (per withdrawing contract), and its shares (utilisation,
// moneyness). glwb_payments are part of annuity_payments. The account value
// at the month-end of the contracts not withdrawing and of those
// withdrawing (the cell's two pools, projection/glwbpools.go) are memo
// columns of the detail file only.
//
// A line whose glwb block is a list of designs (glwb_rider) adds, after
// those, each design's aggregate columns, in the list's order:
//
//	aggregate_cashflows.csv  glwb_<NAME>_withdrawals, glwb_<NAME>_fees,
//	                         glwb_<NAME>_payments, glwb_<NAME>_benefit_base_eom,
//	                         glwb_<NAME>_inforce_zero_av
//	aggregate_summary.csv    pv_glwb_<NAME>_payments
//
// (0 for a group without the design; a design no policy holds has none);
// a line with one block adds none.

import (
	"cmp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
)

// glwbColumns are the GLWB columns of a file; nil when it holds no GLWB.
func glwbColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		cols := []func(int) []string{glwbMonthly(o, "glwb_", func(a *projection.Aggregate) *projection.GLWBAggregate { return a.GLWB })}
		for _, d := range glwbDesigns(o.res) {
			cols = append(cols, glwbMonthly(o, "glwb_"+d+"_", func(a *projection.Aggregate) *projection.GLWBAggregate { return glwbDesign(a, d) }))
		}
		return joinCols(cols...)
	case outSummary:
		cols := []func(int) []string{aggSummary(o.res, func(a *projection.Aggregate) *projection.GLWBAggregate { return a.GLWB }, []string{"pv_glwb_payments"},
			func(g *projection.GLWBAggregate) []string { return []string{ff6(g.PVPayments)} })}
		for _, d := range glwbDesigns(o.res) {
			cols = append(cols, perGroup(o.res, []string{"pv_glwb_" + d + "_payments"}, func(_ string, a *projection.Aggregate) []string {
				if g := glwbDesign(a, d); g != nil {
					return []string{ff6(g.PVPayments)}
				}
				return []string{ff6(0)}
			}))
		}
		return joinCols(cols...)
	case outDetail:
		return detail(o.flows.GLWB, []string{"glwb_benefit_base", "glwb_guaranteed_amount", "glwb_withdrawals", "glwb_fee", "glwb_payments", "glwb_utilisation", "glwb_moneyness",
			"glwb_av_not_withdrawing", "glwb_av_withdrawing"},
			func(f *projection.GLWBFlows, t int) []string {
				return []string{ff10(f.BenefitBase[t]), ff10(f.GuaranteedAmount[t]), ff10(f.Withdrawals[t]), ff10(f.Fees[t]), ff10(f.Payments[t]),
					ff10(f.Utilisation[t]), ff10(f.Moneyness[t]), ff10(f.AVNotWithdrawing[t]), ff10(f.AVWithdrawing[t])}
			})
	}
	return nil
}

// glwbMonthly are the GLWB aggregate's monthly columns, named with pre,
// read from pick's aggregate (the line's, or a design's).
func glwbMonthly(o *outCtx, pre string, pick func(*projection.Aggregate) *projection.GLWBAggregate) func(int) []string {
	names := []string{"withdrawals", "fees", "payments", "benefit_base_eom", "inforce_zero_av"}
	for i := range names {
		names[i] = pre + names[i]
	}
	if pre != "glwb_" { // a design's: zeros for a group without it
		return perMonth(o.res, o.months, names, func(a *projection.Aggregate, t int) []string {
			g := pick(a)
			if g == nil {
				return zeros(len(names), ff6(0))
			}
			return []string{ff6(g.Withdrawals[t]), ff6(g.Fees[t]), ff6(g.Payments[t]), ff6(g.BaseEOM[t]), ff6(g.ZeroAV[t])}
		})
	}
	return aggMonthly(o.res, o.months, pick, names, func(g *projection.GLWBAggregate, t int) []string {
		return []string{ff6(g.Withdrawals[t]), ff6(g.Fees[t]), ff6(g.Payments[t]), ff6(g.BaseEOM[t]), ff6(g.ZeroAV[t])}
	})
}

// glwbDesigns are the designs the groups of res hold, in the designs' list
// order (then by name): the files' per-design columns. A design no policy
// holds has none.
func glwbDesigns(res projection.RunResult) []string {
	var all []*projection.GLWBAggregate
	for _, k := range res.GroupKeys() {
		if g := res.Groups[k].GLWB; g != nil {
			for _, d := range g.ByDesign {
				if !slices.ContainsFunc(all, func(x *projection.GLWBAggregate) bool { return x.Design == d.Design }) {
					all = append(all, d)
				}
			}
		}
	}
	slices.SortStableFunc(all, func(a, b *projection.GLWBAggregate) int {
		return cmp.Or(cmp.Compare(a.DesignOrder, b.DesignOrder), strings.Compare(a.Design, b.Design))
	})
	out := make([]string, len(all))
	for i, d := range all {
		out[i] = d.Design
	}
	return out
}

// glwbDesign is a group's results for a design; nil when it holds none.
func glwbDesign(a *projection.Aggregate, name string) *projection.GLWBAggregate {
	if a.GLWB == nil {
		return nil
	}
	for _, d := range a.GLWB.ByDesign {
		if d.Design == name {
			return d
		}
	}
	return nil
}
