package runner

// Universal life secondary guarantee output: the columns a line with
// universal_life.secondary_guarantees adds to the output files, after every
// other column (an FIA's included), through one function (ulsgColumns). A
// file gets them only when it holds such a line, so other lines' files are
// unchanged:
//
//	aggregate_cashflows.csv  guaranteed_zero_av_inforce, guarantee_cost,
//	                         guarantee_cost_net_of_repayment,
//	                         guarantee_lapses, and for each guarantee of the
//	                         groups (sorted by name) sg_<name>_passing, and
//	                         for a shadow account guarantee shadow_<name>_value
//	aggregate_summary.csv    pv_guarantee_cost, pv_guarantee_cost_net_of_repayment,
//	                         end_guaranteed_zero_av_inforce
//	policy_summary.csv       sg_status, opening_shadow_values, pv_guarantee_cost,
//	                         pv_guarantee_cost_net_of_repayment, first_zero_av_month
//	<id>_cashflows.csv       guaranteed_zero_av_inforce, guarantee_cost,
//	                         guarantee_cost_net_of_repayment,
//	                         guarantee_cost_coi, guarantee_cost_fees,
//	                         guarantee_lapses, av_exhausted,
//	                         holding_guarantee, and for each guarantee (in
//	                         basis order) sg_<name>_pass, sg_<name>_passing,
//	                         then shadow_<name>_value_at_timing,
//	                         shadow_<name>_value_eom, shadow_<name>_coi,
//	                         shadow_<name>_fees, shadow_<name>_interest (a
//	                         shadow account) or sg_<name>_premiums_paid,
//	                         sg_<name>_minimum_due (premium-based), then
//	                         sg_<name>_debt for a guarantee with loans:
//	                         subtract
//
// A line with zero_av_charges: deficit adds, after those:
// guarantee_deficit and deficit_repaid to aggregate_cashflows.csv (when any
// group has a deficit), end_guarantee_deficit to aggregate_summary.csv, and
// guarantee_deficit, deficit_repaid and sg_deficit (per policy at τ) to
// <id>_cashflows.csv.
//
// guarantee_cost_net_of_repayment is guarantee_cost less deficit_repaid:
// the charges waived less what the deficit later repaid of them (the same
// as guarantee_cost without a deficit). In the company files a guarantee
// is named <line>_<name>, so the company total never adds two lines'
// guarantees of the same name together.
//
// Counts and amounts are for all policies, except the per-policy values at
// τ (the shadow account and the premium tests' accumulations) and the 0/1
// flags (sg_<name>_pass, av_exhausted).

import (
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// ulsgColumns are the secondary guarantee columns of a file; nil when it
// holds no line with secondary guarantees. An aggregate file's guarantees
// are its groups' (ulsgNames); the detail's are the policy's.
func ulsgColumns(table outTable, o *outCtx) func(int) []string {
	pick := func(a *projection.Aggregate) *projection.SGAggregate { return a.SG }
	shadow := func(k assumptions.SGKind) bool { return k == assumptions.SGShadowAccount }
	switch table {
	case outCashFlows:
		names, kinds, deficit := ulsgNames(o.res)
		head := []string{"guaranteed_zero_av_inforce", "guarantee_cost", "guarantee_cost_net_of_repayment", "guarantee_lapses"}
		for _, n := range names {
			head = append(head, "sg_"+n+"_passing")
			if shadow(kinds[n]) {
				head = append(head, "shadow_"+n+"_value")
			}
		}
		if deficit {
			head = append(head, "guarantee_deficit", "deficit_repaid")
		}
		return aggMonthly(o.res, o.months, pick, head, func(a *projection.SGAggregate, t int) []string {
			at := func(m map[string][]float64, n string) float64 {
				if m[n] == nil {
					return 0
				}
				return m[n][t]
			}
			out := []string{ff6(a.GuaranteedZeroAV[t]), ff6(a.GuaranteeCost[t]), ff6(a.CostNetOfRepayment(t)), ff6(a.GuaranteeLapses[t])}
			for _, n := range names {
				out = append(out, ff6(at(a.Passing, n)))
				if shadow(kinds[n]) {
					out = append(out, ff6(at(a.Shadow, n)))
				}
			}
			if deficit {
				var d, r float64
				if a.HasDeficit {
					d, r = a.GuaranteeDeficit[t], a.DeficitRepaid[t]
				}
				out = append(out, ff6(d), ff6(r))
			}
			return out
		})
	case outSummary:
		_, _, deficit := ulsgNames(o.res)
		head := []string{"pv_guarantee_cost", "pv_guarantee_cost_net_of_repayment", "end_guaranteed_zero_av_inforce"}
		if deficit {
			head = append(head, "end_guarantee_deficit")
		}
		return aggSummary(o.res, pick, head, func(a *projection.SGAggregate) []string {
			out := []string{ff6(a.PVGuaranteeCost), ff6(a.PVCostNetOfRepayment()), ff6(a.EndGuaranteedZeroAV())}
			if deficit {
				out = append(out, ff6(a.EndGuaranteeDeficit()))
			}
			return out
		})
	case outPolicy:
		return policyCols(o.policy.sg, o.cur, []string{"sg_status", "opening_shadow_values", "pv_guarantee_cost", "pv_guarantee_cost_net_of_repayment", "first_zero_av_month"},
			func(sum *projection.Summary) []string {
				s := sum.SG
				if s == nil {
					return []string{"", "", ff6(0), ff6(0), ""}
				}
				status := "active"
				if s.Status == projection.SGLost {
					status = "lost"
				}
				var opening []string
				for _, x := range s.OpeningShadow {
					opening = append(opening, ff6(x))
				}
				first := ""
				if s.FirstZeroAVMonth > 0 {
					first = strconv.Itoa(s.FirstZeroAVMonth)
				}
				return []string{status, strings.Join(opening, "|"), ff6(s.PVGuaranteeCost), ff6(s.PVGuaranteeCost - s.PVDeficitRepaid), first}
			})
	case outDetail:
		f := o.flows.SG
		if f == nil {
			return nil
		}
		return detail(f, ulsgDetailHeader(f), func(f *projection.SGFlows, t int) []string {
			out := []string{ff10(f.GuaranteedZeroAV[t]), ff10(f.GuaranteeCost[t]), ff10(f.GuaranteeCost[t] - f.DeficitRepaid[t]), ff10(f.GuaranteeCostCOI[t]),
				ff10(f.GuaranteeCostFees[t]), ff10(f.GuaranteeLapses[t]), ff10(f.Exhausted[t]), f.Holding[t]}
			for _, g := range f.Guarantees {
				out = append(out, ff10(g.Pass[t]), ff10(g.Passing[t]))
				if shadow(g.Kind) {
					out = append(out, ff10(g.ShadowAtTiming[t]), ff10(g.Shadow[t]), ff10(g.ShadowCOI[t]), ff10(g.ShadowFees[t]), ff10(g.ShadowInterest[t]))
				} else {
					out = append(out, ff10(g.PremiumsPaid[t]), ff10(g.MinimumDue[t]))
				}
				if g.Loans == assumptions.SGLoansSubtract {
					out = append(out, ff10(g.Debt[t]))
				}
			}
			if f.HasDeficit {
				out = append(out, ff10(f.GuaranteeDeficit[t]), ff10(f.DeficitRepaid[t]), ff10(f.Deficit[t]))
			}
			return out
		})
	}
	return nil
}

// ulsgDetailHeader is a policy's monthly detail's secondary guarantee
// columns.
func ulsgDetailHeader(f *projection.SGFlows) []string {
	out := []string{"guaranteed_zero_av_inforce", "guarantee_cost", "guarantee_cost_net_of_repayment", "guarantee_cost_coi", "guarantee_cost_fees", "guarantee_lapses",
		"av_exhausted", "holding_guarantee"}
	for _, g := range f.Guarantees {
		out = append(out, "sg_"+g.Name+"_pass", "sg_"+g.Name+"_passing")
		if g.Kind == assumptions.SGShadowAccount {
			out = append(out, "shadow_"+g.Name+"_value_at_timing", "shadow_"+g.Name+"_value_eom", "shadow_"+g.Name+"_coi",
				"shadow_"+g.Name+"_fees", "shadow_"+g.Name+"_interest")
		} else {
			out = append(out, "sg_"+g.Name+"_premiums_paid", "sg_"+g.Name+"_minimum_due")
		}
		if g.Loans == assumptions.SGLoansSubtract {
			out = append(out, "sg_"+g.Name+"_debt")
		}
	}
	if f.HasDeficit {
		out = append(out, "guarantee_deficit", "deficit_repaid", "sg_deficit")
	}
	return out
}

// ulsgNames lists the guarantees of a run's groups, sorted, with their
// kinds, and whether any group has a guarantee deficit.
func ulsgNames(res projection.RunResult) ([]string, map[string]assumptions.SGKind, bool) {
	var names []string
	kinds := map[string]assumptions.SGKind{}
	deficit := false
	for _, g := range res.Groups {
		if g.SG == nil {
			continue
		}
		deficit = deficit || g.SG.HasDeficit
		for _, n := range g.SG.Names() {
			kinds[n] = g.SG.Kinds[n]
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	slices.Sort(names)
	return names, kinds, deficit
}
