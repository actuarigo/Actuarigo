package assets

// Context is what a strategy sees beyond the portfolio's state at the end
// of a month: the scenario curve, the spread table and templates to buy,
// costs, the cash to keep, the liability cash flows still to come, and
// analytics of the holdings, the portfolio and the liabilities on the
// month's curve (analytics.go). Strategies use what they need: NoTrades
// nothing, invest_new_money and target_mix the templates and costs, the
// matching hooks (strategy_hooks.go) the analytics.
type Context struct {
	Month       int   // the month just ended (1, 2, ...)
	Curve       Curve // the scenario curve; Curve.Rate(Month, term)
	Spreads     *SpreadTable
	Templates   []Template
	CostRate    float64 // transaction costs per unit of par traded
	CashMinimum float64 // the cash a strategy keeps uninvested this month (the floor, Cash)
	CashMaximum float64 // the most cash it keeps (the cap; +Inf for none)
	// BorrowingLimit is the most it borrows under shortfall: borrow
	// (cash.borrowing_limit_pct × total assets; +Inf for none).
	BorrowingLimit float64

	// LiabilityCashFlows are the liability net cash flows of the months
	// after this one (LiabilityCashFlows[0] is month Month+1's), nil for
	// none: premiums less benefits and expenses, so negative for net outgo.
	LiabilityCashFlows []float64

	// Tenors are the curve's tenors in months, for key-rate durations (nil
	// with no interest rate scenarios); Bump the rate shift.
	Tenors []int
	Bump   float64

	liab *Analytics
	// strictFunding is a no-borrowing run-off with negative cash to fund.
	strictFunding bool
}

// Buy is a purchase of par of template i at the end of the month.
func (x *Context) Buy(i int, par float64, reason string) Purchase {
	b := x.Templates[i].Bond(x.Month, x.Curve, x.Spreads)
	b.Par = par
	return Purchase{Bond: b, Reason: reason}
}

// Holding is the analytics of holding i's remaining cash flows (coupons and
// principal, before defaults) at the curve plus its market spread.
func (x *Context) Holding(s *State, i int) Analytics {
	return Analyze(x.Month, x.Curve, x.Tenors, x.Bump, s.Holdings[i].stream(x.Month, x.Curve))
}

// Portfolio is the analytics of every holding together, plus cash (at its
// balance, with no duration).
func (x *Context) Portfolio(s *State) Analytics {
	return portfolioAnalytics(x.Month, x.Curve, x.Tenors, x.Bump, holdingStreams(s, x.Month, x.Curve), s.Cash)
}

// Liabilities is the analytics of the liability outgo still to come: the
// negated liability net cash flows, at the curve with no spread.
func (x *Context) Liabilities() Analytics {
	if x.liab == nil {
		a := liabilityAnalytics(x.Month, x.Curve, x.Tenors, x.Bump, x.LiabilityCashFlows)
		x.liab = &a
	}
	return *x.liab
}

// holdingStreams are the remaining cash flows of every live holding.
func holdingStreams(s *State, month int, cv Curve) []Stream {
	var out []Stream
	for i := range s.Holdings {
		if h := &s.Holdings[i]; h.open() {
			out = append(out, h.stream(month, cv))
		}
	}
	return out
}

// portfolioAnalytics measures the holdings' flows plus cash, which adds to
// the present value with no duration (so it dilutes the durations and
// leaves the dollar durations as they are).
func portfolioAnalytics(month int, cv Curve, tenors []int, bump float64, fl []Stream, cash float64) Analytics {
	a := Analyze(month, cv, tenors, bump, fl...)
	total := a.PV + cash
	if total <= 0 || a.PV <= 0 {
		// Cash adds no dollar duration; the durations are undefined.
		return Analytics{PV: total, KRD: make([]float64, len(tenors)), DollarDuration: a.DollarDuration, DollarKRD: a.DollarKRD}
	}
	w := a.PV / total
	a.PV, a.Duration, a.Convexity = total, a.Duration*w, a.Convexity*w
	for i := range a.KRD {
		a.KRD[i] *= w
	}
	return a
}

// liabilityAnalytics measures the outgo −net[k] at the curve, no spread.
func liabilityAnalytics(month int, cv Curve, tenors []int, bump float64, net []float64) Analytics {
	out := make([]float64, len(net))
	for k, v := range net {
		out[k] = -v
	}
	return Analyze(month, cv, tenors, bump, Static(Flows{CF: out}))
}
