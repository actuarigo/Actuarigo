package assets

// Hooks for reinvestment, purchases and sales. The projection calls the
// strategy at the end of every month, after the month's asset and liability
// cash flows have gone to cash, in this order: Sales, Purchases, Reinvest,
// executing each round's trades before asking for the next (trade.go).

// Strategy decides trades at the end of month t from the portfolio's state
// and the context (curve, templates, costs; strategy.go). A strategy is a
// rule the engine executes: it sizes its trades to the state it is given.
// The built-in strategies sell only what State.Sellable allows, by sale
// tier (State.SaleTier, the portfolio's sale_priority); a Go strategy may
// read the tier or ignore it (the executor refuses only external assets).
type Strategy interface {
	Sales(t int, s *State, x *Context) []Sale
	Purchases(t int, s *State, x *Context) []Purchase
	Reinvest(t int, s *State, x *Context) []Purchase
}

// Sale sells a share of one holding.
// Sales execute in order, so a second sale of the same holding takes a
// share of what the first left.
type Sale struct {
	Holding  int     // index into State.Holdings
	Fraction float64 // share of the holding's current par sold, 0 to 1
	Reason   string  // for the trade log: ReasonShortfall, ReasonRebalance, ...
}

// Purchase buys a new bond at par at the end of the month: a template's
// (Template.Bond) with Par set. The engine sets its book and market value to
// par and calibrates it at the month.
type Purchase struct {
	Bond   Bond
	Reason string // for the trade log: ReasonReinvest, ReasonRebalance, ...
}

// NoTrades is the strategy "none": hold every bond to maturity and leave
// cash in cash.
type NoTrades struct{}

func (NoTrades) Sales(int, *State, *Context) []Sale         { return nil }
func (NoTrades) Purchases(int, *State, *Context) []Purchase { return nil }
func (NoTrades) Reinvest(int, *State, *Context) []Purchase  { return nil }

// PrincipalSchedule is a bond's scheduled principal before maturity (a
// sinking fund), a Go hook on Bond: nil, the default, is a bullet, par
// repaid at maturity. A holdings file builds its own from a row's sink
// fields or a bond_principal_schedule file (sinks.go, AM1a); a bond with a
// Go PrincipalSchedule and either of those is an error.
//
// It returns the share s of the holding's par outstanding at the start of
// the projection month (1, 2, ...) repaid at par at the end of it: 0 for
// none, at most 1 (outside 0 to 1 is clamped; NaN is an error). It must be
// a pure function of the month: it is called at calibration (calibrateAt,
// for the months after the calibration month up to maturity, the maturity
// month's share taken as 1), not during the projection, and the shares
// become the bond's expected principal schedule (Bond.sch). So:
//
//	book yield       solved on the schedule (monthly accrual on the
//	                 expected par, principal at par when repaid), as is the
//	                 market spread
//	par              falls by s × par at the end of the month, received as
//	                 principal (× survival under the haircut default method)
//	book value       falls by the repaid par: the effective yield already
//	                 carries the discount or premium, so a sink realises no
//	                 gain and makes no amortisation jump
//	accrued interest stays, paid at the next coupon date (all of it when s
//	                 is 1, which retires the holding and ends its coupons)
//	market value     and analytics discount the remaining schedule
//
// A schedule that repays nothing before maturity is a bullet.
type PrincipalSchedule func(month int) float64

// CallRule decides whether the issuer calls a bond, a Go hook on Bond: nil,
// the default, never calls. A holdings file's call fields (call_date,
// call_price, or a bond_call_schedule file's rows) build one at load
// (parCall, calls.go), through this same mechanism; a bond with both a Go
// CallRule and call fields is an error.
//
// The projection calls it once a month for each live holding, before its
// maturity month, after the month's flows and any scheduled principal
// (PrincipalSchedule's schedule), with the projection month, the scenario curve at the
// end of the month and the holding, which it must not change. It returns
// whether the bond is called at the end of the month, and the price per 1
// of par (1.02 for 102). A call at price p:
//
//	cash             par × p as principal, plus the accrued interest as a
//	                 coupon (× survival under the haircut default method)
//	realised gain    par × p − book value, in the month's RealisedGains
//	                 (recognised as a sale's is)
//	holding          retired: par, book value and accrued interest 0
//
// Result.CalledPrincipal and CallGains carry the called part of Principal
// and of RealisedGains.
type CallRule func(month int, cv Curve, h *Holding) (called bool, price float64)

// hooks applies a live bond's call rule (its step's: the Go CallRule or
// the built parCall) in month (t is month − 1) to h, after the month's own
// flows, and returns the month's amortisation, coupon and principal with
// it (see CallRule). A PrincipalSchedule is not here: it is the bond's
// schedule (events.go's vector mode).
func (h *Holding) hooks(month, t int, cv Curve, r *Result, survival, amort, coupon, principal float64) (float64, float64, float64) {
	if called, price := h.ev.call(month, cv, h); called {
		c, p := h.called(t, r, price, survival)
		coupon += c
		principal += p
	}
	return amort, coupon, principal
}
