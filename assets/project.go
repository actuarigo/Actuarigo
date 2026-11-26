package assets

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Holding is a bond in the portfolio during the projection, with its
// current par, book value and accrued interest.
type Holding struct {
	Bond            *Bond
	Par             float64
	BookValue       float64
	AccruedInterest float64
	MarketValue     float64 // at the end of the last projected month
	Matured         bool    // matured, or sold in full
	Sold            bool    // sold in full
	// scaled is set once surv is kept month by month (default scalars by
	// projection year): the snapshot's survival (survivalAt) reads it.
	// (Beside the other flags, in their padding.)
	scaled bool
	next   int     // index into Bond.couponMonths of the next coupon
	q      float64 // monthly default rate
	// surv is the cumulative survival since purchase, with
	// defaults.scalar_by_projection_year (the monthly rate then varies by
	// year): the haircut's share of each payment. 1 when bought.
	surv float64
	// costRates are the holding's monthly default rates by year from
	// default cost tables (scaledDefault; the year costMonth reads,
	// defaultcosts.go), set in its first month; nil before, or without
	// tables.
	costRates []float64
	// External is an external asset's cash flows and calibration
	// (external.go); nil for a bond. Bond is then the asset's holdings row.
	External *ExternalAsset
	// ev is the holding's event step (events.go): its schedule and hooks;
	// nil for a bullet without hooks (and an external asset).
	ev *events
}

// State is the portfolio at the end of a month, as the strategy sees it.
type State struct {
	Holdings []Holding
	Cash     float64
}

// Options control a projection.
type Options struct {
	ValuationDate time.Time // must be the asset valuation date
	Months        int
	// LiabilityCashFlow[t] is the liability net cash flow (premiums less
	// benefits, expenses and commissions) of month t+1, added to cash. Nil
	// for none.
	LiabilityCashFlow []float64
	// MonthEndCashFlow, when set, gives a cash flow settled at the end of
	// month t+1, after the month's trades, from the result so far: r's
	// income series at t (NetInvestmentIncome, RecognisedGains) are final
	// then. It is added to cash and to Result.LiabilityCashFlow[t]; the
	// strategy sees it in the next month's cash. The statements pay income
	// tax through it (financials.Config.TaxRate). Nil for none.
	MonthEndCashFlow func(t int, r *Result) float64
	OpeningCash      float64
	Strategy         Strategy // nil for the config's (Config.NewStrategy)
	MarketValues     bool     // reprice holdings every month (otherwise MarketValue stays 0 after the opening); always on with a strategy that trades
	// GainsTreatment defers realised gains when Config.RealisedGains is
	// GainsHook (set in Go only: the YAML value hook is an error); nil (or
	// immediate) recognises them at once. A treatment holds state, so give
	// each projection its own.
	GainsTreatment RealisedGainsTreatment
	// NoCashFloor drops cash.minimum and cash.minimum_pct, for the portfolio
	// projected on its own (no liability cash flows, no opening cash): it
	// would otherwise sell bonds to build the floor out of nothing. The
	// floor is gone from the cap too: the cap is cash.maximum_pct × total
	// assets (none without maximum_pct), not the larger of it and the floor.
	NoCashFloor bool
	// Unscaled projects the holdings as given whatever
	// opening_assets.scale_to says: the portfolio on its own, whose earned
	// rate does not depend on its size. Without it, a config with scale_to
	// must have been scaled (Config.Scale), which needs the statements'
	// opening liabilities.
	Unscaled bool
	// SnapshotMonths are the months (0 for the valuation date) to record
	// the holdings and ALM metrics at, in Result.Snapshots.
	SnapshotMonths []int
	// ByPortfolio records Result.ByPortfolio even with one portfolio: a
	// segment's projection that is summed with others (VB01_4e, Sum), so
	// the company sum has every portfolio's values.
	ByPortfolio bool
	// traceAll writes every snapshot row's trace fields, whatever the pool
	// holds (ValuationHoldings, the GUI's holdings table, AM5a).
	traceAll bool
	// trial keeps no trade records: every trade is made as without it, at
	// the same prices and costs, and every monthly series is the same, but
	// Result.Trades stays nil. A solve's search projections set it (its
	// target reads the monthly series, never the trades); a projection
	// that leaves the solve keeps its records (solveSegments, PF1b).
	trial bool
}

// Result holds monthly portfolio totals. Flows are for month t+1 at index
// t; values are at the end of that month.
//
// A series a feature writes (Prepayment, Recovery, and every series the AM
// specs add) is nil unless some holding of the config uses the feature, and
// is then allocated at set-up, before the month loop, as Prepayment is: a
// run without the feature writes the same files.
type Result struct {
	Par, BookValue, AccruedInterest, MarketValue, Cash []float64

	Coupons   []float64 // coupon cash received (after any haircut)
	Principal []float64 // principal cash received (after any haircut): an external asset's total, scheduled and prepaid
	// Prepayment is the prepaid part of Principal and Recovery the cash
	// received on defaulted par, from external assets whose cash flow file
	// maps them; nil when none does.
	Prepayment, Recovery []float64
	// CalledPrincipal is the called part of Principal (par × call price,
	// after any haircut) and CallGains the called part of RealisedGains
	// (par × call price − book value), when some holding has a call rule
	// (calls.go, or a Go CallRule); nil otherwise.
	CalledPrincipal, CallGains []float64
	// PrepaymentPenalties are the prepayment penalties received (after any
	// haircut; AM2a, prepayment.go), in NetInvestmentIncome; nil unless
	// some mortgage holding prepays with a penalty.
	PrepaymentPenalties []float64
	InterestIncome      []float64 // coupon accrual
	Amortization        []float64 // accrual of discount less amortisation of premium
	InvestmentExpenses  []float64
	DefaultLosses       []float64
	CashInterest        []float64 // interest on a positive start-of-month cash balance
	BorrowingCost       []float64 // interest on a negative start-of-month cash balance
	// BeyondLimit is the loan beyond cash.borrowing_limit_pct that the
	// strategy's beyond_limit sales could not fund, after each month's
	// trades (−cash − the month's borrowing limit, when above 0; OT2d,
	// VB01_12d); nil unless the strategy borrows with a limit
	// (shortfall: borrow and cash.borrowing_limit_pct).
	BeyondLimit         []float64
	NetInvestmentIncome []float64 // InterestIncome + Amortization + PrepaymentPenalties − InvestmentExpenses − DefaultLosses + CashInterest − BorrowingCost − TransactionCosts
	LiabilityCashFlow   []float64

	// ExtendedBalance is the par outstanding in balloon extension at the
	// end of each month and ExtendedPrincipal the par that extended, in
	// the month it did (extension.go), when some holding has an extension
	// rule (or is already extended, a rolled snapshot's extended: 1); nil
	// otherwise. OpeningExtendedBalance is the par in extension at the
	// valuation date.
	ExtendedBalance, ExtendedPrincipal []float64
	OpeningExtendedBalance             float64
	// LoanPrepayment reports that some mortgage holding prepays (AM2a), so
	// Prepayment holds loans' prepaid principal: asset_cashflows.csv then
	// splits Principal (AM4a). An external asset's split alone leaves it
	// false.
	LoanPrepayment bool

	// Trades at the end of the month (see trade.go).
	Purchases        []float64 // par bought
	SalesProceeds    []float64 // cash received from sales, after costs
	RealisedGains    []float64 // market value less book value of what was sold (before costs)
	RecognisedGains  []float64 // the realised gains in income: all of them, unless a treatment defers some
	TransactionCosts []float64 // on par bought and sold; in NetInvestmentIncome
	Trades           []Trade   // every trade, in order; nil from a solve's trial (trial)
	// trial reports a solve's trial projection (Options.trial), which keeps
	// no trade records, and trialScale the scale it was projected at, so
	// the solve can project it again with them (solveSegments, PF1b).
	trial      bool
	trialScale float64

	Snapshots []Snapshot // at Options.SnapshotMonths

	// Reconciliation is the external assets' balances against their cash
	// flow files', for each month a file gives one (reconcile.go); nil when
	// no file maps a balance.
	Reconciliation []ReconciliationRow

	// ByClass is the book and market value at the end of each month by
	// asset class (AssetClasses order: Config.reportedClasses), when the config has asset classes
	// (Config.HasAssetClass), else nil; OpeningByClass at the valuation date.
	ByClass        []ClassValues
	OpeningByClass []ClassValues
	// ByPortfolio is the same by portfolio (Class the portfolio's name),
	// each of Config.Portfolios then reinvestment (what the strategy
	// bought), when the config has more than one portfolio; else nil.
	ByPortfolio        []ClassValues
	OpeningByPortfolio []ClassValues

	// CashEarns reports whether cash bears interest (a cash rate or
	// borrowing rate is set), so that it counts in EarnedRate's base.
	CashEarns bool
	// borrowingRate is the monthly path charged on negative cash, nil
	// when no rate was configured. A configured 0% is a usable rate.
	borrowingRate []float64

	OpeningPar, OpeningBookValue, OpeningAccruedInterest, OpeningMarketValue, OpeningCash float64
}

// ClassValues are one asset class's book and market value (excluding
// accrued interest), by month or at one date.
type ClassValues struct {
	Class                  string
	BookValue, MarketValue []float64
}

// Len is the number of months.
func (r *Result) Len() int { return len(r.Par) }

// InvestedAssets is book value plus accrued interest at the end of month
// t+1, or at the valuation date for t = −1.
func (r *Result) InvestedAssets(t int) float64 {
	if t < 0 {
		return r.OpeningBookValue + r.OpeningAccruedInterest
	}
	return r.BookValue[t] + r.AccruedInterest[t]
}

// TotalAssets is invested assets plus cash at the end of month t+1, or at the
// valuation date for t = −1.
func (r *Result) TotalAssets(t int) float64 {
	if t < 0 {
		return r.InvestedAssets(-1) + r.OpeningCash
	}
	return r.InvestedAssets(t) + r.Cash[t]
}

// EarnedRate is the net investment income for month t+1 over the bonds'
// book value plus accrued interest at the start of the month (plus cash,
// when cash bears interest): a monthly rate, 0 when nothing is invested.
func (r *Result) EarnedRate(t int) float64 {
	base := r.EarnedRateBase(t)
	if base > 0 {
		return r.NetInvestmentIncome[t] / base
	}
	return 0
}

// EarnedRateBase is EarnedRate's base for month t+1: invested assets at
// the start of the month, plus cash when cash bears interest. It can be 0
// or below (nothing invested, or borrowing netted when cash earns).
func (r *Result) EarnedRateBase(t int) float64 {
	if r.CashEarns {
		return r.TotalAssets(t - 1)
	}
	return r.InvestedAssets(t - 1)
}

// CashAt is the cash balance at the end of month t+1, or at the valuation
// date for t = −1.
func (r *Result) CashAt(t int) float64 {
	if t < 0 {
		return r.OpeningCash
	}
	return r.Cash[t]
}

// CreditingBase is the base of the earned rate crediting reads, at the
// start of month t+1: the bonds' book value plus accrued interest plus
// positive cash, whether or not cash earns interest (idle cash dilutes the
// rate). Negative cash is not in it; its borrowing cost is in the
// numerator. EarnedRate (asset_cashflows.csv's earned_rate) keeps its own
// base.
func (r *Result) CreditingBase(t int) float64 {
	return r.InvestedAssets(t-1) + max(r.CashAt(t-1), 0)
}

// NetEarnedIncome is the numerator of the net earned rate for month t+1:
// net investment income (after investment expenses, default losses,
// transaction costs and borrowing cost) plus the realised gains and losses
// recognised in income.
func (r *Result) NetEarnedIncome(t int) float64 {
	return r.NetInvestmentIncome[t] + r.RecognisedGains[t]
}

// GrossEarnedIncome is the numerator of the gross earned rate for month
// t+1: interest income plus amortisation plus cash interest less borrowing
// cost, before investment expenses, default losses, transaction costs and
// realised gains and losses.
func (r *Result) GrossEarnedIncome(t int) float64 {
	return r.InterestIncome[t] + r.Amortization[t] + r.CashInterest[t] - r.BorrowingCost[t]
}

// CreditingRate is the monthly earned rate crediting reads in month t+1,
// net (NetEarnedIncome) or gross (GrossEarnedIncome) over CreditingBase,
// and whether the base is positive (the rate is 0 when it is not).
func (r *Result) CreditingRate(t int, gross bool) (float64, bool) {
	base := r.CreditingBase(t)
	if base <= 0 {
		return 0, false
	}
	if gross {
		return r.GrossEarnedIncome(t) / base, true
	}
	return r.NetEarnedIncome(t) / base, true
}

// Project runs the portfolio forward month by month.
func Project(c *Config, o Options) (*Result, error) {
	if !o.ValuationDate.Equal(c.ValuationDate) {
		return nil, fmt.Errorf("assets: the projection valuation date %s differs from the asset valuation_date %s in %s",
			o.ValuationDate.Format(yamlx.DateLayout), c.ValuationDate.Format(yamlx.DateLayout), c.SourceFile)
	}
	if c.ScaleTo != ScaleNone && c.ScaleTo != "" && c.OpeningScale == 0 && !o.Unscaled {
		return nil, fmt.Errorf("assets: %s: opening_assets.scale_to %s scales the holdings to the statements' opening liabilities, so it needs a financials run (investment_income: asset_portfolio)", c.SourceFile, c.ScaleTo)
	}
	if o.LiabilityCashFlow != nil && len(o.LiabilityCashFlow) != o.Months {
		return nil, fmt.Errorf("assets: %d months of liability cash flow for a %d-month projection", len(o.LiabilityCashFlow), o.Months)
	}
	strat := o.Strategy
	if strat == nil {
		strat = c.NewStrategy()
	}
	_, noTrades := strat.(NoTrades)
	marketValues := o.MarketValues || !noTrades // sales need market values
	n := o.Months
	f := func() []float64 { return make([]float64, n) }
	r := &Result{Par: f(), BookValue: f(), AccruedInterest: f(), MarketValue: f(), Cash: f(),
		Coupons: f(), Principal: f(), InterestIncome: f(), Amortization: f(), InvestmentExpenses: f(),
		DefaultLosses: f(), CashInterest: f(), BorrowingCost: f(), NetInvestmentIncome: f(), LiabilityCashFlow: f(),
		Purchases: f(), SalesProceeds: f(), RealisedGains: f(), RecognisedGains: f(), TransactionCosts: f(),
		OpeningCash: o.OpeningCash, CashEarns: c.Cash.earns(), trial: o.trial}
	if c.Cash.HasBorrowingLimit && c.Strategy.Shortfall == ShortfallBorrow {
		r.BeyondLimit = f()
	}
	cv, err := c.curve()
	if err != nil {
		return nil, fmt.Errorf("assets: %w", err)
	}
	cashRate, err := monthlyRates(c.Cash.Rate, c.InterestRates, cv, c.Scenario, n)
	if err != nil {
		return nil, fmt.Errorf("assets: cash interest: %w", err)
	}
	borrowRate, err := monthlyRates(c.Cash.BorrowingRate, c.InterestRates, cv, c.Scenario, n)
	if err != nil {
		return nil, fmt.Errorf("assets: borrowing interest: %w", err)
	}

	r.borrowingRate = borrowRate

	s := &State{Cash: o.OpeningCash, Holdings: make([]Holding, len(c.Bonds))}
	for i := range c.Bonds {
		b, err := c.Bonds[i].withGoSchedule(cv)
		if err != nil {
			return nil, fmt.Errorf("assets: asset %s: %w", c.Bonds[i].ID, err)
		}
		if b.CallRule != nil && b.call != nil {
			return nil, fmt.Errorf("assets: asset %s has a Go CallRule and call fields (call_date, call_price or call schedule rows): give it one or the other", b.ID)
		}
		s.Holdings[i] = Holding{Bond: b, Par: b.Par, BookValue: b.BookValue, AccruedInterest: b.accrued, MarketValue: b.MarketValue, q: c.monthlyDefault(b), surv: b.survival0(), ev: newEvents(b)}
		if ev := s.Holdings[i].ev; ev != nil && ev.call != nil && r.CalledPrincipal == nil {
			r.CalledPrincipal, r.CallGains = f(), f()
		}
		if ev := s.Holdings[i].ev; ev != nil && ev.x != nil && r.ExtendedBalance == nil {
			r.ExtendedBalance, r.ExtendedPrincipal = f(), f()
		}
		if ev := s.Holdings[i].ev; ev != nil && (ev.prepay != nil || ev.x != nil && b.prepaysInExtension()) {
			// A prepaying mortgage (AM2a), or one that may prepay once its
			// balloon extends: its prepaid part of Principal, and its
			// penalties when it has one.
			if r.Prepayment == nil {
				r.Prepayment = f()
			}
			r.LoanPrepayment = true
			if ev.penalty != nil && r.PrepaymentPenalties == nil {
				r.PrepaymentPenalties = f()
			}
		}
		r.OpeningExtendedBalance += s.Holdings[i].ev.extendedPar(&s.Holdings[i])
		r.OpeningPar += b.Par
		r.OpeningBookValue += b.BookValue
		r.OpeningAccruedInterest += b.accrued
		r.OpeningMarketValue += b.MarketValue
	}
	addExternalHoldings(s)
	for _, h := range s.Holdings {
		if x := h.External; x != nil {
			if x.HasPrepayment && r.Prepayment == nil {
				r.Prepayment = f()
			}
			if x.HasRecovery && r.Recovery == nil {
				r.Recovery = f()
			}
		}
	}
	classOf := map[string]int{}
	if c.HasAssetClass {
		for k, cl := range c.reportedClasses() {
			classOf[cl] = k
			r.ByClass = append(r.ByClass, ClassValues{Class: cl, BookValue: f(), MarketValue: f()})
			r.OpeningByClass = append(r.OpeningByClass, ClassValues{Class: cl, BookValue: make([]float64, 1), MarketValue: make([]float64, 1)})
		}
		for _, h := range s.Holdings {
			k := classOf[h.Bond.Class()]
			r.OpeningByClass[k].BookValue[0] += h.BookValue
			r.OpeningByClass[k].MarketValue[0] += h.MarketValue
		}
	}

	portfolioOf := map[string]int{}
	if len(c.Portfolios) > 1 || o.ByPortfolio {
		for k, p := range append(slices.Clone(c.Portfolios), PortfolioReinvestment) {
			portfolioOf[p] = k
			r.ByPortfolio = append(r.ByPortfolio, ClassValues{Class: p, BookValue: f(), MarketValue: f()})
			r.OpeningByPortfolio = append(r.OpeningByPortfolio, ClassValues{Class: p, BookValue: make([]float64, 1), MarketValue: make([]float64, 1)})
		}
		for _, h := range s.Holdings {
			k := portfolioOf[h.Bond.Portfolio]
			r.OpeningByPortfolio[k].BookValue[0] += h.BookValue
			r.OpeningByPortfolio[k].MarketValue[0] += h.MarketValue
		}
	}

	ex := &executor{c: c, cv: cv, r: r, s: s, ids: map[string]int{}, gains: o.GainsTreatment, liab: o.LiabilityCashFlow, noFloor: o.NoCashFloor, trial: o.trial}
	for _, h := range s.Holdings {
		ex.ids[h.Bond.ID] = 1
	}
	if c.RealisedGains != GainsHook {
		ex.gains = nil
	}
	if c.Strategy.FirstTrade == FirstTradeValuation {
		// strategy.first_trade: valuation: a round at month 0, before
		// month 1, so the opening cash does not idle a month.
		if err := ex.trade(0, 0, strat); err != nil {
			return nil, err
		}
	}
	snap := map[int]bool{}
	for _, m := range o.SnapshotMonths {
		snap[m] = true
	}
	// The snapshot rows' trace fields (AM4a) are only written for a pool
	// with a scheduled holding, or summed with one (a segment's).
	trace := len(snap) > 0 && (o.ByPortfolio || o.traceAll || c.HasScheduledHoldings())
	if snap[0] {
		r.Snapshots = append(r.Snapshots, snapshot(0, s, cv, o.LiabilityCashFlow, c, trace))
	}
	parDecrement := c.DefaultMethod == DefaultParDecrement || costMethod(c.DefaultMethod)
	for t := 0; t < n; t++ {
		month := t + 1
		penalties := 0.0 // the month's prepayment penalties received (AM2a): 0 but for prepaying mortgages
		// Cash interest on the start-of-month balance.
		switch {
		case s.Cash >= 0 && cashRate != nil:
			r.CashInterest[t] = s.Cash * cashRate[t]
			s.Cash += r.CashInterest[t]
		case s.Cash < 0 && borrowRate != nil:
			r.BorrowingCost[t] = -s.Cash * borrowRate[t]
			s.Cash -= r.BorrowingCost[t]
		}
		for i := range s.Holdings {
			h := &s.Holdings[i]
			if h.Matured {
				continue
			}
			if h.External != nil {
				h.External.step(h, t, c, r, s, cv, marketValues)
				continue
			}
			b := h.Bond
			q := h.q
			survival := 1.0 // haircut: share of each payment received
			if c.defaultsVary(b) {
				q = c.scaledDefault(h, month)
				h.surv *= 1 - q
				h.scaled = true
				if !parDecrement {
					survival = h.surv
				}
			} else if !parDecrement {
				survival = math.Pow(1-q, float64(month-b.purchased))
				if b.Survival != nil { // already cut before the valuation date (default_survival)
					survival *= *b.Survival
				}
			}
			expense := c.expenseAt(b, month) / 12 * h.BookValue
			loss := 0.0
			if parDecrement {
				loss = q * (h.BookValue + h.AccruedInterest)
				h.Par *= 1 - q
				h.BookValue *= 1 - q
				h.AccruedInterest *= 1 - q
			}

			rate := b.accrualRate(h.next)
			accrual := h.Par * rate / 12
			// The holding's amortisation, coupon and principal: its event
			// step's (events.go), the bullet's when it has none.
			amort, coupon, principal, penalty := h.ev.apply(h, month, t, cv, r, accrual, survival)
			received := (coupon + principal) * survival
			loss += coupon + principal - received
			penalty *= survival // income as received: a haircut cuts it, with no default loss
			penalties += penalty

			r.Coupons[t] += coupon * survival
			r.Principal[t] += principal * survival
			r.InterestIncome[t] += accrual
			r.Amortization[t] += amort
			r.InvestmentExpenses[t] += expense
			r.DefaultLosses[t] += loss
			s.Cash += received + penalty - expense

			h.MarketValue = 0
			if marketValues && !h.Matured {
				h.MarketValue = h.value(month, b.marketSpread(month), cv) - h.AccruedInterest
				if b.Floating && (math.IsNaN(h.MarketValue) || math.IsInf(h.MarketValue, 0)) {
					return nil, fmt.Errorf("assets: asset %s, month %d: cannot value the remaining cash flows on the interest rate curve", b.ID, month)
				}
			}
		}
		if o.LiabilityCashFlow != nil {
			r.LiabilityCashFlow[t] = o.LiabilityCashFlow[t]
			s.Cash += o.LiabilityCashFlow[t]
		}

		if err := ex.trade(month, t, strat); err != nil {
			return nil, err
		}

		r.NetInvestmentIncome[t] = r.InterestIncome[t] + r.Amortization[t] + penalties - r.InvestmentExpenses[t] - r.DefaultLosses[t]
		if r.CashEarns {
			r.NetInvestmentIncome[t] += r.CashInterest[t] - r.BorrowingCost[t]
		}
		r.NetInvestmentIncome[t] -= r.TransactionCosts[t]
		if o.MonthEndCashFlow != nil {
			x := o.MonthEndCashFlow(t, r)
			r.LiabilityCashFlow[t] += x
			s.Cash += x
		}
		// End-of-month balances, after the month's trades.
		for i := range s.Holdings {
			h := &s.Holdings[i]
			r.Par[t] += h.Par
			r.BookValue[t] += h.BookValue
			r.AccruedInterest[t] += h.AccruedInterest
			r.MarketValue[t] += h.MarketValue
			if r.ExtendedBalance != nil {
				r.ExtendedBalance[t] += h.ev.extendedPar(h)
			}
			if r.ByClass != nil {
				k := classOf[h.Bond.Class()]
				r.ByClass[k].BookValue[t] += h.BookValue
				r.ByClass[k].MarketValue[t] += h.MarketValue
			}
			if r.ByPortfolio != nil {
				k := portfolioOf[h.Bond.Portfolio]
				r.ByPortfolio[k].BookValue[t] += h.BookValue
				r.ByPortfolio[k].MarketValue[t] += h.MarketValue
			}
		}
		r.Cash[t] = s.Cash
		if snap[t+1] {
			r.Snapshots = append(r.Snapshots, snapshot(t+1, s, cv, o.LiabilityCashFlow, c, trace))
		}
	}
	return r, nil
}
