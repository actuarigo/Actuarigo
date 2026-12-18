package assets

import (
	"math"
	"slices"
	"sort"
)

// NewMoney is strategy kind invest_new_money. At the end of every
// month, after all the month's cash flows, with the floor and cap of Cash
// (cash.minimum, minimum_pct, maximum_pct):
//
//	investable cash = cash − floor
//
// When it is positive, Reinvest buys each template by its weight:
//
//	par = weight × investable cash / (1 + transaction cost rate)
//
// so that par plus costs spends exactly the weight's share. The weights
// split each month's investable cash, not the portfolio: a weight on cash
// keeps that share of the month's new money in cash, which then adds up
// month by month unless a cap stops it. When cash would end above the cap,
// the excess over the cap, cash − cap, is invested instead (if more than
// the weights would invest), split over the templates by their weights
// rescaled to sum to 1:
//
//	par = weight / Σ template weights × (cash − cap) / (1 + cost rate)
//
// When investable cash is negative, Sales covers the shortfall by the
// shortfall rule:
//
//	sell_pro_rata   every holding by the same fraction f, with
//	                f = shortfall / Σ (market value + accrued − costs on par)
//	sell_shortest   whole holdings by remaining term, shortest first, the
//	                last one in part, until the proceeds cover the shortfall
//	sell_longest    the same, longest first
//	sell_losses_first  holdings by unrealized gain per unit of par (market
//	                value − book value) / par, the largest loss first: the
//	                holdings with the same gain together, pro rata, until
//	                covered
//	sell_gains_first   the same, the largest gain first
//	borrow          nothing: cash stays negative at cash.borrowing_rate, down
//	                to −cash.borrowing_limit_pct × total assets when it is
//	                given; beyond that, strategy.beyond_limit (a sell_* rule)
//	                sells the rest
//
// With sale_priority (salepriority.go) the rule runs tier by tier: tier 1's
// holdings by the rule (pro rata across tier 1, by term or by gain within
// it), then, for what is still short, tier 2's, and so on; never holdings
// are not sold. If every holding together cannot cover it, all are sold
// and the rest is borrowed. Trades with less par than min_trade are skipped, but never at
// the cost of the floor: sell_pro_rata leaves out the holdings whose slice
// would be under min_trade and sells the rest by a larger fraction, and
// whatever a rule still leaves short is covered by selling the remaining
// holdings whole (the last in part), shortest first (longest first for
// sell_longest), whatever their size.
type NewMoney struct {
	Spec *StrategySpec

	// A run-off owns its strategy and consumes each month's sales before
	// asking for another plan. Reuse those temporary buffers across months.
	saleScratch *saleScratch
}

type saleScratch struct {
	full       []float64
	live, keep []int
	sales      []Sale
	sold       map[int]bool
}

func (a *NewMoney) Sales(month int, s *State, x *Context) []Sale {
	short := x.CashMinimum - s.Cash
	if short <= 0 {
		return nil
	}
	return a.cover(s, x, short, nil)
}

func (a *NewMoney) Purchases(int, *State, *Context) []Purchase { return nil }

// pricesAt: only Sales reads market values (sale proceeds), and only when
// cash is below the minimum (pricesWhen).
func (a *NewMoney) pricesAt(_ int, s *State, x *Context) bool { return x.CashMinimum-s.Cash > 0 }

func (a *NewMoney) Reinvest(month int, s *State, x *Context) []Purchase {
	investable := s.Cash - x.CashMinimum
	if investable <= 0 {
		return nil
	}
	weights := a.Spec.weightsAt(month)
	cashWeight, templates := 0.0, 0.0
	for _, w := range weights {
		if w.Template < 0 {
			cashWeight += w.Weight
		} else {
			templates += w.Weight
		}
	}
	if over := s.Cash - x.CashMaximum; over > (1-cashWeight)*investable && templates > 0 {
		var out []Purchase
		for _, w := range weights {
			if w.Template < 0 || w.Weight == 0 {
				continue
			}
			if par := w.Weight / templates * over / (1 + x.CostRate); par > 0 && par >= a.Spec.MinTrade {
				out = append(out, x.Buy(w.Template, par, ReasonReinvest))
			}
		}
		return out
	}
	return a.invest(investable, x, ReasonReinvest)
}

// invest buys the templates by weight with amount (par plus costs).
func (a *NewMoney) invest(amount float64, x *Context, reason string) []Purchase {
	if amount <= 0 {
		return nil
	}
	var out []Purchase
	for _, w := range a.Spec.weightsAt(x.Month) {
		if w.Template < 0 || w.Weight == 0 {
			continue
		}
		par := w.Weight * amount / (1 + x.CostRate)
		if par <= 0 || par < a.Spec.MinTrade {
			continue
		}
		out = append(out, x.Buy(w.Template, par, reason))
	}
	return out
}

// cover returns the sales that raise short by the shortfall rule. left[i]
// is the share of holding i that earlier sales this month leave (nil: all
// of every holding); a sale's fraction is of what is left.
func (a *NewMoney) cover(s *State, x *Context, short float64, left []float64) []Sale {
	rule := a.Spec.Shortfall
	if rule == ShortfallBorrow {
		// Cash may fall to −limit; beyond it, the beyond_limit rule sells.
		if short -= x.CashMinimum + x.BorrowingLimit; short <= 0 || a.Spec.BeyondLimit == "" {
			return nil
		}
		rule = a.Spec.BeyondLimit
	}
	rest := func(i int) float64 {
		if left == nil {
			return 1
		}
		return left[i]
	}
	// full[i] is what selling all that is left of holding i brings in.
	var live []int
	var full []float64
	if a.saleScratch != nil {
		live = a.saleScratch.live[:0]
		full = slices.Grow(a.saleScratch.full[:0], len(s.Holdings))[:len(s.Holdings)]
		a.saleScratch.full = full
	} else {
		full = make([]float64, len(s.Holdings))
	}
	for i := range s.Holdings {
		h := &s.Holdings[i]
		if !s.Sellable(i) || rest(i) <= 0 {
			continue
		}
		if full[i] = rest(i) * SaleProceeds(h, 1, x.CostRate); full[i] > 0 {
			live = append(live, i)
		}
	}
	sc := &shortfallSales{s: s, full: full, short: short, rest: rest, minTrade: a.Spec.MinTrade, sold: map[int]bool{}, strictFunding: x.strictFunding, scratch: a.saleScratch}
	if scratch := a.saleScratch; scratch != nil {
		scratch.live = live
		if scratch.sold == nil {
			scratch.sold = make(map[int]bool)
		}
		clear(scratch.sold)
		sc.sold, sc.out = scratch.sold, scratch.sales[:0]
	}
	// The rule runs tier by tier (sale_priority): a tier is sold, by the
	// rule and then whole for what min_trade left, before the next is
	// touched. With no sale_priority there is one tier, live.
	for k, tier := range byTier(s, live) {
		if k > 0 && sc.covered(tier[0]) {
			break
		}
		sc.cover(rule, tier)
	}
	if a.saleScratch != nil {
		a.saleScratch.sales = sc.out
	}
	return sc.out
}

// shortfallSales are a month's shortfall sales as cover makes them.
type shortfallSales struct {
	s             *State
	full          []float64           // what selling all that is left of holding i brings in
	short         float64             // what is still to raise
	rest          func(i int) float64 // the share of holding i earlier sales this month leave
	minTrade      float64
	out           []Sale
	sold          map[int]bool
	strictFunding bool
	scratch       *saleScratch
}

// big reports whether a sale of fraction f of what is left of holding i
// is at least min_trade.
func (c *shortfallSales) big(i int, f float64) bool {
	return c.rest(i)*f*c.s.Holdings[i].Par >= c.minTrade
}

func (c *shortfallSales) sell(i int, f float64) {
	c.out = append(c.out, Sale{Holding: i, Fraction: min(f, 1), Reason: ReasonShortfall})
	c.sold[i] = true
	c.short -= min(f, 1) * c.full[i]
}

// saleCutoff is the most cash an ordinary shortfall may leave unraised as
// rounding (half a cent, below the one-cent run-off cash allowance): a
// method's precision, not an assumption.
const saleCutoff = 0.005

// covered retains the ordinary trading cutoff below one part in a billion
// of holding i, but never more than saleCutoff in cash, so a small payment
// next to a very large holding is still sold for (LIM-EBS-015); the
// floating-point residual of a sale sized to the shortfall, a few parts in
// 1e16 of the holding, stays far inside it. Strict funding cannot use any
// cutoff: a small payment relative to a large holding still needs actual
// sale proceeds.
func (c *shortfallSales) covered(i int) bool {
	if c.strictFunding {
		return c.short <= 0
	}
	return c.short <= min(1e-9*max(1, c.full[i]), saleCutoff)
}

// cover sells by rule from live, one sale tier's holdings (indexes into
// s.Holdings, in holding order), then, for what min_trade left short, the
// tier's remaining holdings whole, whatever their size.
func (c *shortfallSales) cover(rule string, live []int) {
	s, full := c.s, c.full
	// byTerm is live by remaining term, shortest first (longest first for
	// sell_longest).
	longest := rule == ShortfallSellLongest
	byTerm := append([]int(nil), live...)
	sort.SliceStable(byTerm, func(p, q int) bool {
		mp, mq := s.Holdings[byTerm[p]].MaturityMonth(), s.Holdings[byTerm[q]].MaturityMonth()
		if longest {
			return mp > mq
		}
		return mp < mq
	})
	switch rule {
	case ShortfallSellLossesFirst, ShortfallSellGainsFirst:
		// By unrealized gain per unit of par, the largest loss (gain)
		// first; holdings with the same gain together, pro rata.
		gain := func(i int) float64 {
			h := &s.Holdings[i]
			return (h.MarketValue - h.BookValue) / h.Par
		}
		order := append([]int(nil), live...)
		sort.SliceStable(order, func(p, q int) bool {
			if rule == ShortfallSellLossesFirst {
				return gain(order[p]) < gain(order[q])
			}
			return gain(order[p]) > gain(order[q])
		})
		for k := 0; k < len(order) && !c.covered(order[k]); {
			end := k + 1
			for end < len(order) && math.Abs(gain(order[end])-gain(order[k])) <= 1e-12 {
				end++
			}
			total := 0.0
			for _, i := range order[k:end] {
				total += full[i]
			}
			f := min(1, c.short/total)
			for _, i := range order[k:end] {
				if c.big(i, f) {
					c.sell(i, f)
				}
			}
			k = end
		}
	case ShortfallSellProRata:
		// Leave out the holdings whose slice is under min_trade, and sell
		// the rest by the fraction that covers the shortfall without them.
		eligible := live
		for len(eligible) > 0 {
			total := 0.0
			for _, i := range eligible {
				total += full[i]
			}
			f := min(1, c.short/total)
			var keep []int
			if c.scratch != nil {
				// An in-place filter writes only at or before the index
				// currently being read when eligible is already this buffer.
				keep = c.scratch.keep[:0]
			}
			for _, i := range eligible {
				if c.big(i, f) {
					keep = append(keep, i)
				}
			}
			if c.scratch != nil {
				c.scratch.keep = keep
			}
			if len(keep) == len(eligible) {
				for _, i := range eligible {
					c.sell(i, f)
				}
				break
			}
			eligible = keep
		}
	case ShortfallSellShortest, ShortfallSellLongest:
		for _, i := range byTerm {
			if c.covered(i) {
				break
			}
			if f := min(1, c.short/full[i]); c.big(i, f) {
				c.sell(i, f)
			}
		}
	}
	// What min_trade left short: the remaining holdings, whole, whatever
	// their size.
	for _, i := range byTerm {
		if c.covered(i) {
			break
		}
		if !c.sold[i] {
			c.sell(i, c.short/full[i])
		}
	}

}
