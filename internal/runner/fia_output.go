package runner

// Fixed indexed annuity output: the columns an FIA adds to the output files,
// after every existing column (the ledger anchor's included), through one
// function (fiaColumns). Each file's writer is a fiaCSV, which appends them
// to every row written, so the code writing the existing columns is
// unchanged. A file gets them only when it holds an FIA, so other lines'
// files are unchanged:
//
//	aggregate_cashflows.csv  index_credits, option_budget, and for each
//	                         strategy of the groups (sorted) av_<name>,
//	                         index_credit_<name>, option_budget_<name>
//	aggregate_summary.csv    pv_option_budget
//	policy_summary.csv       strategies, strategy_shares, pv_option_budget
//	<id>_cashflows.csv       index_credits, option_budget, and for each
//	                         strategy of the cell (in its order) av_<name>,
//	                         index_credit_<name>, option_budget_<name>,
//	                         term_return_<name>, credited_rate_<name>
//
// and, after them, for each strategy with a renewal (projection/
// renewal.go), in aggregate_cashflows.csv (sorted) and the detail (in the
// cell's order), solved_rate_<name> (the solved part's rate in the month a
// term starts; a group's averaged by the account value at the terms' start)
// and option_cost_<name> (the term's option cost then).
//
// With the basis' hedge (OB2, projection/hedge.go), and only then, after
// them: hedge_cost and hedge_payoff, and for each hedged strategy
// hedge_cost_<name> and hedge_payoff_<name>, in aggregate_cashflows.csv
// (sorted) and the detail (in the cell's order); pv_hedge_cost and
// pv_hedge_payoff in aggregate_summary.csv.

import (
	"encoding/csv"
	"io"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
)

// fiaColumns are the FIA columns of a file; nil when it holds no FIA. An
// aggregate file's strategies are its groups' (fiaStrategyNames); the
// detail's are its cell's.
func fiaColumns(table outTable, o *outCtx) func(int) []string {
	pick := func(a *projection.Aggregate) *projection.FIAAggregate { return a.FIA }
	switch table {
	case outCashFlows:
		strategies, solved, hedged := fiaStrategyNames(o.res), fiaSolvedNames(o.res), fiaHedgedNames(o.res)
		names := []string{"index_credits", "option_budget"}
		for _, s := range strategies {
			names = o.appendNamedColumns(names, "strategy_", "av_"+s, "index_credit_"+s, "option_budget_"+s)
		}
		for _, s := range solved {
			names = o.appendNamedColumns(names, "strategy_", "solved_rate_"+s, "option_cost_"+s)
		}
		hedge := fiaHedged(o.res)
		if hedge {
			names = append(names, "hedge_cost", "hedge_payoff")
			for _, s := range hedged {
				names = o.appendNamedColumns(names, "strategy_", "hedge_cost_"+s, "hedge_payoff_"+s)
			}
		}
		return aggMonthly(o.res, o.months, pick, names, func(a *projection.FIAAggregate, t int) []string {
			out := []string{ff6(a.IndexCredits[t]), ff6(a.OptionBudget[t])}
			for _, s := range strategies {
				if st := a.Strategies[s]; st != nil {
					out = append(out, ff6(st.AV[t]), ff6(st.IndexCredit[t]), ff6(st.OptionBudget[t]))
				} else {
					out = append(out, ff6(0), ff6(0), ff6(0))
				}
			}
			for _, s := range solved {
				if st := a.Strategies[s]; st != nil && st.Renewal != nil {
					out = append(out, ff6(st.Renewal.SolvedRate(t)), ff6(st.Renewal.OptionCost[t]))
				} else {
					out = append(out, ff6(0), ff6(0))
				}
			}
			if hedge {
				if h := a.Hedge; h != nil {
					out = append(out, ff6(h.Cost[t]), ff6(h.Payoff[t]))
				} else {
					out = append(out, ff6(0), ff6(0))
				}
				for _, s := range hedged {
					if st := a.Strategies[s]; st != nil && st.Hedge != nil {
						out = append(out, ff6(st.Hedge.Cost[t]), ff6(st.Hedge.Payoff[t]))
					} else {
						out = append(out, ff6(0), ff6(0))
					}
				}
			}
			return out
		})
	case outSummary:
		if fiaHedged(o.res) {
			return aggSummary(o.res, pick, []string{"pv_option_budget", "pv_hedge_cost", "pv_hedge_payoff"}, func(a *projection.FIAAggregate) []string {
				return []string{ff6(a.PVOptionBudget), ff6(a.PVHedgeCost), ff6(a.PVHedgePayoff)}
			})
		}
		return aggSummary(o.res, pick, []string{"pv_option_budget"}, func(a *projection.FIAAggregate) []string { return []string{ff6(a.PVOptionBudget)} })
	case outPolicy:
		return policyCols(o.policy.fia, o.cur, []string{"strategies", "strategy_shares", "pv_option_budget"}, func(s *projection.Summary) []string {
			var shares []string
			for _, x := range s.ModelPoint.FIA.ReportedShares() {
				shares = append(shares, ff6(x))
			}
			return []string{strings.Join(s.ModelPoint.FIA.Strategies, "|"), strings.Join(shares, "|"), ff6(s.PVOptionBudget)}
		})
	case outDetail:
		f := o.flows.FIA
		if f == nil {
			return nil
		}
		names := []string{"index_credits", "option_budget"}
		for _, s := range f.Strategies {
			names = o.appendNamedColumns(names, "strategy_", "av_"+s.Name, "index_credit_"+s.Name, "option_budget_"+s.Name, "term_return_"+s.Name, "credited_rate_"+s.Name)
		}
		for _, s := range f.Strategies {
			if s.Renewal != nil {
				names = o.appendNamedColumns(names, "strategy_", "solved_rate_"+s.Name, "option_cost_"+s.Name)
			}
		}
		if f.Hedge != nil {
			names = append(names, "hedge_cost", "hedge_payoff")
			for _, s := range f.Strategies {
				if s.Hedge != nil {
					names = o.appendNamedColumns(names, "strategy_", "hedge_cost_"+s.Name, "hedge_payoff_"+s.Name)
				}
			}
		}
		return detail(f, names, func(f *projection.FIAFlows, t int) []string {
			out := []string{ff10(f.IndexCredits[t]), ff10(f.OptionBudget[t])}
			for _, s := range f.Strategies {
				out = append(out, ff10(s.AV[t]), ff10(s.IndexCredit[t]), ff10(s.OptionBudget[t]), ff10(s.TermReturn[t]), ff10(s.CreditedRate[t]))
			}
			for _, s := range f.Strategies {
				if s.Renewal != nil {
					out = append(out, ff10(s.Renewal.SolvedRate[t]), ff10(s.Renewal.OptionCost[t]))
				}
			}
			if f.Hedge != nil {
				out = append(out, ff10(f.Hedge.Cost[t]), ff10(f.Hedge.Payoff[t]))
				for _, s := range f.Strategies {
					if s.Hedge != nil {
						out = append(out, ff10(s.Hedge.Cost[t]), ff10(s.Hedge.Payoff[t]))
					}
				}
			}
			return out
		})
	}
	return nil
}

// fiaStrategyNames lists the strategies of a run's groups, sorted.
func fiaStrategyNames(res projection.RunResult) []string {
	var names []string
	for _, g := range res.Groups {
		if g.FIA == nil {
			continue
		}
		for _, s := range g.FIA.StrategyNames() {
			if !slices.Contains(names, s) {
				names = append(names, s)
			}
		}
	}
	slices.Sort(names)
	return names
}

// fiaSolvedNames lists the strategies of a run's groups with a renewal,
// sorted.
func fiaSolvedNames(res projection.RunResult) []string {
	var names []string
	for _, g := range res.Groups {
		if g.FIA == nil {
			continue
		}
		for _, s := range g.FIA.StrategyNames() {
			if g.FIA.Strategies[s].Renewal != nil && !slices.Contains(names, s) {
				names = append(names, s)
			}
		}
	}
	slices.Sort(names)
	return names
}

// fiaHedged reports whether a group of the run has the hedge (OB2).
func fiaHedged(res projection.RunResult) bool {
	for _, g := range res.Groups {
		if g.FIA != nil && g.FIA.Hedge != nil {
			return true
		}
	}
	return false
}

// fiaHedgedNames lists the strategies of a run's groups that are hedged,
// sorted.
func fiaHedgedNames(res projection.RunResult) []string {
	var names []string
	for _, g := range res.Groups {
		if g.FIA == nil {
			continue
		}
		for _, s := range g.FIA.StrategyNames() {
			if g.FIA.Strategies[s].Hedge != nil && !slices.Contains(names, s) {
				names = append(names, s)
			}
		}
	}
	slices.Sort(names)
	return names
}

// pvOptionBudget is a group's PV of FIA option budgets: 0 with no FIA.
func pvOptionBudget(g *projection.Aggregate) float64 {
	if g.FIA == nil {
		return 0
	}
	return g.FIA.PVOptionBudget
}

// fiaCSV is a file's CSV writer that appends columns to each row written
// (the FIA's first, then every other feature's): cols gives them for the
// n-th row (0 = the header). With nil cols it is the plain CSV writer.
type fiaCSV struct {
	*csv.Writer
	cols func(n int) []string
	n    int
}

func newFIACSV(f io.Writer, cols func(n int) []string) *fiaCSV {
	return &fiaCSV{Writer: csv.NewWriter(f), cols: cols}
}

func (w *fiaCSV) Write(rec []string) error {
	if w.cols != nil {
		rec = append(rec, w.cols(w.n)...)
	}
	w.n++
	return w.Writer.Write(rec)
}
