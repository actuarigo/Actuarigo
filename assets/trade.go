package assets

import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Trading. At the end of every month, after the month's asset and liability
// cash flows have gone to cash, the engine asks the strategy for its trades
// in three rounds and executes each before asking for the next: Sales, then
// Purchases, then Reinvest. Trades settle at the month-end curve; a bond
// bought at the end of month t starts accruing in month t+1.
//
// Sale of a fraction f of a holding (of its current par, book value and
// accrued interest, at its month-end market value):
//
//	costs         = transaction_costs_bps / 10000 × f × par
//	proceeds      = f × (market value + accrued interest) − costs, to cash
//	realised gain = proceeds + costs − f × (book value + accrued interest)
//	              = f × (market value − book value)
//
// A holding sold in full is closed like a matured one. Purchase of a bond
// (a template's, see Template.Bond) at par:
//
//	cash −= par + costs,   costs = transaction_costs_bps / 10000 × par
//
// and the new holding has book value = market value = par and its book yield
// set at the purchase month; a template's bond is priced at par on its
// purchase spread, which is its market spread (Template.Bond). Costs are inside net
// investment income; realised gains are reported apart from it (by default
// recognised in income at once; a Config with RealisedGains GainsHook, set
// in Go, passes them to a RealisedGainsTreatment, such as a later IMR, which
// decides what reaches income each month. The YAML value hook is an error).

// Realised gains treatments.
const (
	GainsImmediate = "immediate" // recognised in the month of the sale
	GainsHook      = "hook"      // passed to Options.GainsTreatment (nil: immediate); a Go hook only, rejected in YAML
)

// RealisedGainsTreatment decides how realised gains reach income, for
// regimes that defer them (US statutory IMR, a later regime script). It is
// called at the end of every month, after the month's trades, with the
// month's realised gain (negative for a loss, 0 for none) and returns the
// amount recognised in income that month, releasing what it deferred before
// as it sees fit. What it holds back is its own balance to report.
type RealisedGainsTreatment interface {
	Recognise(month int, realised float64) float64
}

// Trade is one executed trade, for the trade log.
type Trade struct {
	Month        int
	Kind         string  // buy or sell
	Holding      string  // the bond's ID (a purchased bond's is template@month)
	Template     string  // the template a bond was bought from, or ""
	Par          float64 // par traded
	Price        float64 // clean price per 100 of par
	BookValue    float64 // book value traded, excluding accrued interest (a purchase: par)
	Accrued      float64 // accrued interest traded
	Proceeds     float64 // cash received: a sale's proceeds after costs; a purchase's −(par + costs)
	RealisedGain float64 // a sale's market value less book value
	Costs        float64
	Reason       string
}

// Trade kinds and reasons.
const (
	KindBuy  = "buy"
	KindSell = "sell"

	ReasonReinvest  = "reinvest"
	ReasonShortfall = "shortfall"
	ReasonRebalance = "rebalance"
)

// costRate is the transaction cost per unit of par traded.
func (c *Config) costRate() float64 { return c.TransactionCostsBps / 10000 }

// SaleProceeds is the cash a sale of fraction f of h brings in, after
// costRate per unit of par: what the engine pays out, for a strategy to
// size its sales.
func SaleProceeds(h *Holding, f, costRate float64) float64 {
	return f*h.MarketValue + f*h.AccruedInterest - costRate*(f*h.Par)
}

// executor carries out a projection's trades.
type executor struct {
	c     *Config
	cv    Curve
	r     *Result
	s     *State
	ids   map[string]int // how many holdings have had each ID
	gains RealisedGainsTreatment
	liab  []float64 // the liability net cash flow by month (index t for month t+1), or nil
	// noFloor drops the cash floor (Options.NoCashFloor).
	noFloor bool
	// trial keeps no trade records (Options.trial).
	trial bool
}

// trade runs the strategy's three rounds at the end of month and records
// the trade totals at index t of the Result: t = month − 1, except for the
// round at the valuation date (month 0, strategy.first_trade: valuation),
// whose totals are in month 1's (t = 0) and whose realised gains are
// recognised with month 1's.
func (e *executor) trade(month, t int, st Strategy) error {
	total := e.s.Cash // total assets before the trades: bonds at book + accrued + cash
	for i := range e.s.Holdings {
		if h := &e.s.Holdings[i]; !h.Matured {
			total += h.BookValue + h.AccruedInterest
		}
	}
	minimum, maximum := e.c.Cash.bounds(total, e.noFloor)
	x := &Context{Month: month, Curve: e.cv, Spreads: e.c.Spreads, Templates: e.c.Templates, CostRate: e.c.costRate(),
		CashMinimum: minimum, CashMaximum: maximum, BorrowingLimit: e.c.Cash.borrowingLimit(total), Tenors: curveTenors(e.cv), Bump: DefaultBump}
	if e.liab != nil {
		x.LiabilityCashFlows = e.liab[month:]
	}
	for _, sale := range st.Sales(month, e.s, x) {
		if err := e.sell(month, t, sale); err != nil {
			return fmt.Errorf("assets: month %d: %w", month, err)
		}
	}
	for _, round := range []func(int, *State, *Context) []Purchase{st.Purchases, st.Reinvest} {
		for _, p := range round(month, e.s, x) {
			if err := e.buy(month, t, p); err != nil {
				return fmt.Errorf("assets: month %d: %w", month, err)
			}
		}
	}
	if e.r.BeyondLimit != nil {
		// The loan the beyond_limit sales left beyond the limit (a
		// strategy's cover sells only past −limit: strategy_fixed.go).
		e.r.BeyondLimit[t] = max(0, -e.s.Cash-x.BorrowingLimit)
	}
	if month == 0 {
		return nil
	}
	e.r.RecognisedGains[t] = e.r.RealisedGains[t]
	if e.gains != nil {
		e.r.RecognisedGains[t] = e.gains.Recognise(month, e.r.RealisedGains[t])
	}
	return nil
}

func (e *executor) sell(month, t int, sale Sale) error {
	f := sale.Fraction
	if err := yamlx.Unit("sale fraction", f); err != nil {
		return err
	}
	if sale.Holding < 0 || sale.Holding >= len(e.s.Holdings) {
		return fmt.Errorf("a sale names holding %d of %d", sale.Holding, len(e.s.Holdings))
	}
	h := &e.s.Holdings[sale.Holding]
	if f == 0 {
		return nil
	}
	if h.External != nil {
		if e.c.forbidExternalSales {
			return fmt.Errorf("forbid: external_sales (the asset overlay), and the strategy sells external asset %s, a vendor-projected asset: replace the strategy with one that sells bonds only", h.Bond.ID)
		}
		return fmt.Errorf("external asset %s cannot be sold in this version", h.Bond.ID)
	}
	if h.Matured {
		return fmt.Errorf("a sale of %s, which has matured or been sold", h.Bond.ID)
	}
	par, book, ai, mv := f*h.Par, f*h.BookValue, f*h.AccruedInterest, f*h.MarketValue
	costs := e.c.costRate() * par
	proceeds := mv + ai - costs
	gain := proceeds + costs - (book + ai)
	if f == 1 {
		h.Par, h.BookValue, h.AccruedInterest, h.MarketValue = 0, 0, 0, 0
		h.Matured, h.Sold = true, true
	} else {
		h.Par -= par
		h.BookValue -= book
		h.AccruedInterest -= ai
		h.MarketValue -= mv
	}
	e.s.Cash += proceeds
	e.r.SalesProceeds[t] += proceeds
	e.r.RealisedGains[t] += gain
	e.r.TransactionCosts[t] += costs
	price := 0.0
	if par > 0 {
		price = 100 * mv / par
	}
	if !e.trial {
		e.r.Trades = append(e.r.Trades, Trade{Month: month, Kind: KindSell, Holding: h.Bond.ID, Template: h.Bond.Template, Par: par, Price: price,
			BookValue: book, Accrued: ai, Proceeds: proceeds, RealisedGain: gain, Costs: costs, Reason: sale.Reason})
	}
	return nil
}

func (e *executor) buy(month, t int, p Purchase) error {
	b := new(Bond)
	*b = p.Bond
	if err := yamlx.Positive("par", b.Par); err != nil {
		return fmt.Errorf("a purchase of %q: %w", b.ID, err)
	}
	if len(b.couponMonths) == 0 || b.couponMonths[0] <= month {
		return fmt.Errorf("a purchase of %q has no coupon schedule after the month (build it with Template.Bond)", b.ID)
	}
	costs := e.c.costRate() * b.Par
	need := b.Par + costs
	if e.s.Cash-need < -1e-9*math.Max(1, need) {
		return fmt.Errorf("buying %s (par %.2f, %.2f with costs) needs more than the %.2f cash after sales: a strategy must size its purchases to cash",
			b.ID, b.Par, need, e.s.Cash)
	}
	b.purchased = month
	b.BookValue, b.MarketValue, b.accrued = b.Par, b.Par, 0
	if err := b.calibrateAt(month, e.cv); err != nil {
		return fmt.Errorf("a purchase of %s: %w", b.ID, err)
	}
	if k := e.ids[b.ID]; k > 0 {
		e.ids[b.ID] = k + 1
		b.ID = fmt.Sprintf("%s#%d", b.ID, k+1)
	} else {
		e.ids[b.ID] = 1
	}
	e.s.Cash -= need
	e.s.Holdings = append(e.s.Holdings, Holding{Bond: b, Par: b.Par, BookValue: b.Par, MarketValue: b.Par, q: e.c.monthlyDefault(b), surv: 1, ev: newEvents(b)})
	e.r.Purchases[t] += b.Par
	e.r.TransactionCosts[t] += costs
	if !e.trial {
		e.r.Trades = append(e.r.Trades, Trade{Month: month, Kind: KindBuy, Holding: b.ID, Template: b.Template, Par: b.Par, Price: 100,
			BookValue: b.Par, Proceeds: -need, Costs: costs, Reason: p.Reason})
	}
	return nil
}
