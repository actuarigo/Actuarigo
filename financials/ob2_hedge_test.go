package financials

import (
	"math"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// OB2: an indexed contract's hedge in the statements. The options bought
// (100 in months 0 and 12) and their payoff (104 in month 12) are
// investment items: in pre-tax income and the cash the assets receive, and
// so in the month's investment income from mid-month (the net cash flow);
// the income statement shows them beside the realised gains among the
// revenues, and its pre-tax line is the statement's. Without the hedge no
// line is shown.
func TestStatementHedge(t *testing.T) {
	off, starts := sample()
	on, _ := sample()
	n := on.Len()
	h := &projection.HedgeFlows{Cost: make([]float64, n), Payoff: make([]float64, n)}
	h.Cost[0], h.Cost[12], h.Payoff[12] = 100, 100, 104
	on.FIA = &projection.FIAAggregate{Hedge: h}
	cfg := &Config{NIER: 0.05}
	so, sn := mustBuild(t, projection.TotalGroup, off, starts, cfg, 300), mustBuild(t, projection.TotalGroup, on, starts, cfg, 300)
	m1 := math.Pow(1.05, 0.5/12) - 1
	prev := sn.OpeningSurplus
	for k := range n {
		cash := h.Payoff[k] - h.Cost[k]
		if sn.HedgePayoffs[k] != h.Payoff[k] || sn.HedgeCosts[k] != h.Cost[k] {
			t.Fatalf("month %d: hedge lines %v, %v", k, sn.HedgePayoffs[k], sn.HedgeCosts[k])
		}
		if want := so.PreTaxIncome[k] + cash*(1+m1); !near(sn.PreTaxIncome[k], want, 1e-12) {
			t.Errorf("month %d: pre-tax income %v, want %v", k, sn.PreTaxIncome[k], want)
		}
		if !near(sn.Surplus[k]-prev, sn.PreTaxIncome[k], 1e-9) {
			t.Errorf("month %d: the surplus moves %v, pre-tax income %v", k, sn.Surplus[k]-prev, sn.PreTaxIncome[k])
		}
		prev = sn.Surplus[k]
	}
	if so.Hedged || so.HedgePayoffs != nil {
		t.Error("a statement without the hedge has hedge lines")
	}
	lines := Present(IncomeStatementRows(), sn, columns(sn))
	keys := keysOf(lines)
	gains, pay, cost, total := slices.Index(keys, "nii"), slices.Index(keys, "hedge_payoffs"), slices.Index(keys, "hedge_costs"), slices.Index(keys, "total_rev")
	if !(gains < pay && pay < cost && cost < total) {
		t.Fatalf("order %v: the hedge's lines among the revenues, after investment income", keys)
	}
	if y := columns(sn)[0].Year; math.Abs(lineOf(lines, "pretax").Amounts[0]-y.PreTaxIncome) > 1e-6 || y.HedgePayoffs != 0 || y.HedgeCosts != 100 {
		t.Errorf("the pre-tax line %v, want %v; the first year's hedge %v, %v", lineOf(lines, "pretax").Amounts[0], y.PreTaxIncome, y.HedgePayoffs, y.HedgeCosts)
	}
	if keys := keysOf(Present(IncomeStatementRows(), so, columns(so))); slices.Contains(keys, "hedge_payoffs") || slices.Contains(keys, "hedge_costs") {
		t.Errorf("without the hedge the lines %v", keys)
	}
}

