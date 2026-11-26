package projection

// The hedge of an indexed contract's index strategies (OB2; the basis'
// hedge block, assumptions/hedge.go), on the FIA and the IUL alike: each
// index strategy, on its own, buys its term's options at the term's start
// and receives their payoff at the term's end.
//
//	hedge cost   (paid, the month a term starts)  = the term's option budget × V
//	hedge payoff (received, the month it ends)    = max(0, credited rate − floor) × V
//
// V, the hedged amount, is the strategy's account value at the term's
// start for every contract in force then (termStartValue: the option
// budget column's base), so the cost is the option budget column. The
// credited rate is the strategy's at the term's end (the term's rate, after
// the floor and the credit multiplier; for a strategy crediting its budget,
// the budget grown over the term). The month a term ends is the month the
// next one starts, the term's length after the cost: a term's payoff and
// the next term's cost fall in the same month.
//
//   - Contracts leaving during the term receive no credit; the payoff is on
//     the whole of V, so their share stays with the company. A premium paid
//     during a term is not hedged: V is the value at the term's start.
//   - A term whose payoff month is past the last projected month has
//     neither cash flow.
//   - The term in progress at the projection start: no cost (its options
//     were bought before the valuation date); its payoff, on the strategy's
//     account value at the valuation date for the contracts in force then,
//     only with hedge.term_in_progress_payoff.
//   - Fixed strategies are not hedged, nor policy loan collateral (outside
//     the strategies). No treaty cedes either cash flow.
//
// Both are paid at the run's cash flow timing (the premiums' τ, as the
// option budget's PV) and are in the net cash flow: less the cost, plus the
// payoff (CashFlows.Net, Aggregate.Net, the PVs, ValueNetOutgo).
//
// The step is hedgeStep, made once per policy by buildStrategies (nil with
// the hedge off: no columns, nothing written), writing its columns from the
// strategies' results in fiaFlows, where the option budget is written.

import "github.com/actuarigo/actuarigo/assumptions"

// HedgeFlows are the hedge's cash flows, all policies, by projection month:
// a strategy's (FIAStrategyFlows.Hedge) or the contract's
// (FIAFlows.Hedge), and a group's totals (FIAAggregate.Hedge).
type HedgeFlows struct {
	// Cost is the options bought at the start of each term (paid); Payoff
	// what they pay at its end (received).
	Cost, Payoff []float64
}

// hedgeFlowCols are HedgeFlows' monthly columns.
var hedgeFlowCols = colSet[HedgeFlows]{
	{"Cost", func(f *HedgeFlows) *[]float64 { return &f.Cost }, nil},
	{"Payoff", func(f *HedgeFlows) *[]float64 { return &f.Payoff }, nil},
}

func (f *HedgeFlows) clone() *HedgeFlows { return cloneFlows(f, hedgeFlowCols) }

// cash is month t's hedge cash flow: the payoff less the cost.
func (f *HedgeFlows) cash(t int) float64 { return f.Payoff[t] - f.Cost[t] }

// hedgeStep is a contract's hedge, chosen once per policy: nil when the
// basis' hedge is off.
type hedgeStep struct {
	inProgress bool // the term in progress at the projection start pays its payoff
}

// newHedgeStep is the hedge of a basis' strategies (nil for none).
func newHedgeStep(h assumptions.Hedge) *hedgeStep {
	if !h.CashFlows {
		return nil
	}
	return &hedgeStep{inProgress: h.TermInProgressPayoff}
}

// flows makes the contract's hedge columns (nil without the hedge).
func (h *hedgeStep) flows(n int) *HedgeFlows {
	if h == nil {
		return nil
	}
	f := &HedgeFlows{}
	hedgeFlowCols.alloc(f, n)
	return f
}

// strategy writes an index strategy's cost and payoff into sf.Hedge (made
// here) and total, the contract's, from its account a, its term clock it
// and its option budget column (written before): dur is the policy's
// months since issue at the projection start. Nothing for a fixed
// strategy, or without the hedge.
func (h *hedgeStep) strategy(sf *FIAStrategyFlows, a *AccountFlows, s *assumptions.PolicyFIAStrategy, it IndexTerms, dur int, total *HedgeFlows) {
	if h == nil || !s.Method.Indexed() {
		return
	}
	n := len(sf.AV)
	f := h.flows(n)
	payoffRate := func(end int) float64 { return max(0, a.CreditedRate[end]-s.Floor) } // end: the term's last month
	for t := range n {
		if !it.startsAt(dur + t) {
			continue
		}
		paid := t + it.Months // the month the term ends: the next one starts
		if paid >= n {
			break // ends past the horizon: neither cash flow, nor for any later term
		}
		f.Cost[t] = sf.OptionBudget[t]
		f.Payoff[paid] = payoffRate(paid-1) * termStartValue(a, t)
	}
	if h.inProgress && !it.startsAt(dur) { // the term in progress, on the value at the valuation date
		for t := range min(it.Months, n-1) {
			if it.endsAt(dur + t) {
				f.Payoff[t+1] = payoffRate(t) * a.AVStart[0]
				break
			}
		}
	}
	for t := range n {
		total.Cost[t] += f.Cost[t]
		total.Payoff[t] += f.Payoff[t]
	}
	sf.Hedge = f
}
