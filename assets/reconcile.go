package assets

import (
	"fmt"
	"math"
	"slices"
)

// Reconciliation of an external asset's projection against the balances
// its cash flow file gives (par_balance, book_value_balance,
// market_value_balance): a check only. The engine's own roll-forward
// governs, and no number in the projection depends on a balance.

// Balance measures, in ReconciliationRow's order.
const (
	BalancePar = iota
	BalanceBook
	BalanceMarket
	balanceMeasures
)

// BalanceNames are the measures' names, as the output's columns use them.
var BalanceNames = [balanceMeasures]string{"par", "book_value", "market_value"}

// ReconciliationRow is one asset's balances at the end of a month that its
// cash flow file gives one in: the file's and the engine's, by measure
// (BalancePar, BalanceBook, BalanceMarket); Given says which the file gives.
type ReconciliationRow struct {
	AssetID    string
	Scenario   int // the run's scenario
	Month      int
	File       [balanceMeasures]float64
	Engine     [balanceMeasures]float64
	Given      [balanceMeasures]bool
	OpeningPar float64 // the relative difference's base where the file's balance is 0
}

// Difference is the engine's balance less the file's, for measure k.
func (r *ReconciliationRow) Difference(k int) float64 { return r.Engine[k] - r.File[k] }

// Relative is the difference over the file's balance (over the opening par
// where the file's balance is 0; 0 with no opening par either).
func (r *ReconciliationRow) Relative(k int) float64 {
	base := math.Abs(r.File[k])
	if base == 0 {
		base = math.Abs(r.OpeningPar)
	}
	if base == 0 {
		return 0
	}
	return r.Difference(k) / base
}

// ReconcileWarnAbove is the relative difference in par or book value above
// which the run log names an asset. Market value always differs (the vendor
// discounts on its own curve), so it is reported, never warned on.
const ReconcileWarnAbove = 0.001

// reconcile records holding h's balances at the end of month against the
// file's, when the file gives one that month (after the month's flows). A
// market value the projection does not keep (marketValues off) is worked
// out for the row alone.
func (x *ExternalAsset) reconcile(h *Holding, month int, c *Config, r *Result, cv Curve, marketValues bool) {
	p := x.balances
	k := month - 1
	if k >= p.Len() {
		return
	}
	row := ReconciliationRow{AssetID: h.Bond.ID, Scenario: c.Scenario, Month: month, OpeningPar: h.Bond.Par}
	any := false
	for m, bal := range [balanceMeasures][]float64{p.ParBalance, p.BookBalance, p.MarketBalance} {
		if bal != nil && !math.IsNaN(bal[k]) {
			row.File[m], row.Given[m], any = bal[k], true, true
		}
	}
	if !any {
		return
	}
	mv := h.MarketValue
	if !marketValues && !h.Matured && row.Given[BalanceMarket] {
		mv = x.dirtyValue(month, h.Bond.mvSpread, cv) - h.AccruedInterest
	}
	row.Engine = [balanceMeasures]float64{h.Par, h.BookValue, mv}
	r.Reconciliation = append(r.Reconciliation, row)
}

// ReconciliationNotes are the run log's lines on the reconciliation: one
// per asset whose par or book value differs from its file's balances by
// more than ReconcileWarnAbove (0.1%) of them in some month, with the
// largest difference.
func (r *Result) ReconciliationNotes() []string {
	type worst struct {
		rel   [2]float64
		month [2]int
	}
	by := map[string]*worst{}
	var order []string
	for i := range r.Reconciliation {
		row := &r.Reconciliation[i]
		for _, m := range []int{BalancePar, BalanceBook} {
			if !row.Given[m] {
				continue
			}
			w := by[row.AssetID]
			if w == nil {
				w = &worst{}
				by[row.AssetID] = w
				order = append(order, row.AssetID)
			}
			if rel := math.Abs(row.Relative(m)); rel > w.rel[m] {
				w.rel[m], w.month[m] = rel, row.Month
			}
		}
	}
	slices.Sort(order)
	var out []string
	for _, id := range order {
		w := by[id]
		var parts []string
		for m := range 2 {
			if w.rel[m] > ReconcileWarnAbove {
				parts = append(parts, fmt.Sprintf("%s by up to %.4g%% (month %d)", BalanceNames[m], 100*w.rel[m], w.month[m]))
			}
		}
		if len(parts) > 0 {
			out = append(out, fmt.Sprintf("external asset %s: the engine's balances differ from its cash flow file's, %s (external_reconciliation.csv)", id, joinAnd(parts)))
		}
	}
	return out
}

// joinAnd joins two parts with "and".
func joinAnd(parts []string) string {
	if len(parts) == 2 {
		return parts[0] + " and " + parts[1]
	}
	return parts[0]
}
