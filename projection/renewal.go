package projection

// Renewal solve: an index strategy's renewal block (assumptions/
// fiarenewal.go) sets one part of its formula (the cap, participation rate
// or spread) at the start of each term that starts in the projection, so
// that the cost of the options hedging the term's credit equals the term's
// option budget, then keeps it within the contract's guarantee and the
// company's limit. Every other part keeps its schedule. The term in
// progress at the projection start is not solved, nor a term starting at
// the projection start whose record gives a current rate: they keep the
// current rate, else the schedule.
//
// Budget. specified (option_budget_pct_by_policy_year by the policy year
// the term starts in), a rate source, or an earned rate less a target
// spread, read from the interest rate scenario at the term's start, or for
// earned_rate: portfolio the asset pool's earned rate in the month before
// it (its book yield for a term starting in month 1); floored at 0.
//
// Cost. With the index at 1 at the term's start, T the term in years, the
// risk-free rate and the pricing dividend yield converted from annual
// effective to continuous (ln(1 + rate)), σ from the VolatilitySource, and
// Call(K) the Black–Scholes price of a European call on the index struck at
// K, paid at the term's end, the credit above the floor,
// min(cap, max(floor, participation × r − spread)) − floor, is a call
// spread costing
//
//	participation × (Call(K1) − Call(K2))
//
// as a share of the account value at the term's start, where the credit
// starts at K1 = 1 + (spread + floor) / participation and the cap binds at
// K2 = 1 + (spread + cap) / participation (spread after participation), or
// K1 = 1 + spread + floor / participation and K2 = 1 + spread + cap /
// participation (spread before). No cap: no second call. A credit
// multiplier multiplies the cost. For a monthly average, Call prices the
// average of the term's monthly levels (the start excluded) by moment
// matching: the average is taken as lognormal with its exact first two
// moments (Levy's approximation), priced by Black's formula.
//
// Solve. The cost rises with the cap and the participation rate and falls
// with the spread; the solved part is found by bisection to within 1e-10 of
// the budget. Then a cap or participation rate is at least the guarantee
// and at most the limit, a spread at most the guarantee and at least the
// limit (default 0). A cap whose cost cannot reach the budget at any level
// is the limit, else no cap for the term; a participation rate that cannot
// (with a cap held) is the limit, else an error. When the guarantee binds
// the cost exceeds the budget.
//
// Solved terms are cached on the engine by scenario, projection month,
// strategy and every input of the solve, so policies sharing them solve
// once.

import (
	"errors"
	"fmt"
	"math"
	"sync"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// VolatilitySource is the implied volatility a renewal prices a term's
// options at: for strategy, a term of termYears, a strike (the index at 1
// at the term's start) and the projection month the term starts in (1 for
// the first). Pricing calls it for each strike. The run's is flat, each
// strategy's renewal.pricing.volatility (FlatVolatility); a Go caller sets
// another, a surface, with Engine.SetVolatility. No YAML names one.
type VolatilitySource interface {
	Vol(strategy string, termYears, strike float64, month int) float64
}

// FlatVolatility is one volatility for every strategy, term, strike and
// month.
type FlatVolatility float64

func (v FlatVolatility) Vol(string, float64, float64, int) float64 { return float64(v) }

// SetVolatility sets the volatility every renewal prices at in place of its
// strategy's flat renewal.pricing.volatility; nil restores the flat ones.
// It clears the solved terms cached so far.
func (e *Engine) SetVolatility(v VolatilitySource) {
	e.renewal.mu.Lock()
	defer e.renewal.mu.Unlock()
	e.renewal.vol = v
	clear(e.renewal.cache)
}

// renewalPricing is the engine's part of every renewal: the volatility hook
// and the cache of solved terms, shared by the engine as seen from later
// months (futureissue.go).
type renewalPricing struct {
	mu    sync.Mutex
	vol   VolatilitySource // nil: each strategy's flat volatility
	cache map[renewalKey]renewalTerm
}

// renewalCacheMax is the most solved terms the cache keeps; past it, it
// starts again.
const renewalCacheMax = 1 << 18

func newRenewalPricing() *renewalPricing {
	return &renewalPricing{cache: map[renewalKey]renewalTerm{}}
}

// renewalKey is everything a solved term depends on.
type renewalKey struct {
	scenario, month                    int
	strategy                           string
	solve                              assumptions.FIASolve
	termMonths                         int
	averaged, spreadFirst, hasCap      bool
	cp, par, spread, floor, multiplier float64
	budget, riskFree, dividendYield    float64
	volatility, guaranteed, limit      float64
	hasLimit                           bool
}

// renewalTerm is one term's renewal: its budget, and when Solved, the
// formula's parts after the solve (Cap, HasCap, Participation, Spread), the
// solved part's Rate (0 for no cap) and the Cost of the term's options, as
// shares of the account value at the term's start.
type renewalTerm struct {
	Budget float64
	// Credit is a specified strategy crediting its budget's credit: the
	// budget grown over the term (budgetGrowth); 0 for a solved term.
	Credit             float64
	Solved, HasCap     bool
	Cap, Participation float64
	Spread, Rate, Cost float64
}

// renewalSolver is a strategy's renewal for one policy, chosen once when
// the strategy is built (nil when it has none).
type renewalSolver struct {
	s        *assumptions.PolicyFIAStrategy
	r        *assumptions.PolicyRenewal
	pricing  *renewalPricing
	offset   int              // the projection month of the engine's month 0 (futureissue.go)
	current  bool             // the record gives a current rate: the term starting at the projection start keeps it
	snapshot *renewalSnapshot // non-pricing observation, only allocated for a roll
}

func newRenewalSolver(s *assumptions.PolicyFIAStrategy, pricing *renewalPricing, offset int, current bool) *renewalSolver {
	if s.Renewal == nil || !s.Method.Formula() && !s.CreditsBudget() {
		return nil
	}
	if pricing == nil { // an engine not made by NewEngine
		pricing = newRenewalPricing()
	}
	return &renewalSolver{s: s, r: s.Renewal, pricing: pricing, offset: offset, current: current}
}

// errNoPortfolioRates is a projection of a strategy reading the asset
// pool's earned rate that the run gave none (Engine.SetEarnedPath).
var errNoPortfolioRates = errors.New("earned_rate: portfolio reads the asset pool's earned rate, and the run gave the projection none (it needs the projection's asset pool and financials with investment_income: asset_portfolio)")

// rateAt is a rate source's rate at projection time t (0 = the projection
// start), from the context's interest rate scenario, or for the asset
// pool's earned rate (Portfolio) from the context's EarnedPath.
func rateAt(src scenarios.RateSource, ctx CreditingContext, t int) (float64, error) {
	if src.Portfolio {
		p := ctx.EarnedPath.of(src.Gross)
		if len(p) == 0 {
			return 0, errNoPortfolioRates
		}
		return src.Scalar*p[min(t, len(p)-1)] + src.Spread, nil
	}
	if !src.ReadsScenario() {
		return src.Rate, nil
	}
	if ctx.Rates == nil {
		return 0, fmt.Errorf("tenor %s reads an interest rate scenario, but the projection has none", src.Tenor)
	}
	if ctx.Scenario < 1 || ctx.Scenario > len(ctx.Rates.Scenarios) {
		return 0, fmt.Errorf("scenario %d is not in the interest rate scenarios (1 to %d)", ctx.Scenario, len(ctx.Rates.Scenarios))
	}
	k, err := ctx.Rates.TenorIndex(src.Tenor)
	if err != nil {
		return 0, err
	}
	return src.Scalar*ctx.Rates.Scenarios[ctx.Scenario-1].Rate(t, k) + src.Spread, nil
}

// ratePath is a rate source's rate at each of the context's months
// (rateAt): the scenario's path, or the asset pool's earned rate.
func ratePath(src scenarios.RateSource, ctx CreditingContext) ([]float64, error) {
	if !src.Portfolio {
		return src.Path(ctx.Rates, ctx.Scenario, ctx.Months)
	}
	out := make([]float64, ctx.Months)
	for t := range out {
		var err error
		if out[t], err = rateAt(src, ctx, t); err != nil {
			return nil, err
		}
		if r := out[t]; r <= -1 || math.IsNaN(r) || math.IsInf(r, 0) { // yamlx.AboveMinusOne's test, before building its key: this runs every month
			p := ctx.EarnedPath.of(src.Gross)
			return nil, earnedRateError(src, ctx, t, p[min(t, len(p)-1)], r)
		}
	}
	return out, nil
}

// budget is the option budget of a term starting at projection time t in
// policy year py, floored at 0.
func (r *renewalSolver) budget(ctx CreditingContext, t, py int) (float64, error) {
	b := r.r.Budget
	var x float64
	switch b.Source {
	case assumptions.BudgetSpecified:
		switch {
		case len(r.s.OptionBudget) > 0:
			x = r.s.OptionBudget.At(py)
		case r.r.Solve != "":
			return 0, errors.New("renewal.budget: specified, and no option_budget_pct_by_policy_year")
		} // a strategy crediting its budget: the schedule's blank, 0
	case assumptions.BudgetRate, assumptions.BudgetEarnedRate:
		src := b.Rate
		if b.Source == assumptions.BudgetEarnedRate {
			src = assumptions.EarnedRate{Rate: b.Rate, TargetSpread: b.TargetSpread}.Source()
		}
		var err error
		if x, err = rateAt(src, ctx, t); err != nil {
			return 0, fmt.Errorf("renewal.budget: %w", err)
		}
	default:
		return 0, fmt.Errorf("renewal.budget %q is not known", b.Source)
	}
	if err := renewalFinite("budget", x); err != nil {
		return 0, err
	}
	return math.Max(0, x), nil
}

// term is the renewal of the term starting at projection time t ≥ 0: its
// budget, and its solve unless the term keeps the record's current rate or
// the renewal solves nothing (a specified strategy crediting its budget).
func (r *renewalSolver) term(ctx CreditingContext, t int) (renewalTerm, error) {
	s := r.s
	py := (ctx.DurationMonths+t)/12 + 1
	b, err := r.budget(ctx, t, py)
	if err != nil {
		return renewalTerm{}, err
	}
	if t == 0 && r.current {
		return renewalTerm{Budget: b}, nil
	}
	if r.r.Solve == "" { // a specified strategy crediting its budget: nothing is solved
		g, err := budgetGrowth(ctx, t, s.TermMonths)
		if err != nil {
			return renewalTerm{}, err
		}
		return r.snapshot.observe(t, renewalTerm{Budget: b, Credit: b * g}), nil
	}
	rf, err := rateAt(r.r.RiskFree, ctx, t)
	if err != nil {
		return renewalTerm{}, fmt.Errorf("renewal.pricing.risk_free: %w", err)
	}
	k := renewalKey{scenario: ctx.Scenario, month: r.offset + t + 1, strategy: s.Name, solve: r.r.Solve, termMonths: s.TermMonths,
		averaged: s.IndexMeasure == assumptions.MeasureMonthlyAverage, spreadFirst: s.SpreadFirst, hasCap: len(s.Cap) > 0,
		cp: s.Cap.AtOr(py, 0), par: s.Participation.AtOr(py, 1), spread: s.Spread.AtOr(py, 0), floor: s.Floor, multiplier: 1,
		budget: b, riskFree: rf, dividendYield: r.r.DividendYield, volatility: r.r.Volatility, guaranteed: r.r.Guaranteed}
	if len(s.CreditMultiplier) > 0 {
		k.multiplier = s.CreditMultiplier.At(py)
	}
	if r.r.Limit != nil {
		k.limit, k.hasLimit = *r.r.Limit, true
	}
	p := r.pricing
	p.mu.Lock()
	out, ok := p.cache[k]
	vol := p.vol
	p.mu.Unlock()
	if ok {
		return r.snapshot.observe(t, out), nil
	}
	if out, err = k.solveTerm(vol); err != nil {
		return renewalTerm{}, err
	}
	p.mu.Lock()
	if len(p.cache) >= renewalCacheMax {
		clear(p.cache)
	}
	p.cache[k] = out
	p.mu.Unlock()
	return r.snapshot.observe(t, out), nil
}

// creditOf is the credit of a specified strategy crediting its budget, for
// the term starting at projection time start (below 0: the term in progress
// at the projection start, read at the projection start) in policy year py:
// the term's budget grown over the term (budgetGrowth, OB2).
func (r *renewalSolver) creditOf(ctx CreditingContext, start, py int) (float64, error) {
	if start < 0 {
		b, err := r.budget(ctx, 0, py)
		if err != nil {
			return 0, err
		}
		g, err := budgetGrowth(ctx, 0, r.s.TermMonths)
		return b * g, err
	}
	rt, err := r.term(ctx, start)
	return rt.Credit, err
}

// budgetGrowth is what a strategy crediting its option budget grows the
// budget by over a term of months starting at projection time t (OB2): an
// option's cost grown at the risk-free rate is its expected payoff, so the
// credit is budget × (1 + g)^(months/12), g the interest rate scenario's
// rate at t for a tenor of the term's length, read between the file's
// columns by scenarios.Interpolate (linear in the term between them, flat
// outside: the one place a liability input reads between tenors, as the
// tenor is the term's and not the user's), the rates read as given (annual
// effective). No interest rate scenarios: no growth, 1.
func budgetGrowth(ctx CreditingContext, t, months int) (float64, error) {
	rates := ctx.Rates
	if rates == nil || len(rates.Tenors) == 0 {
		return 1, nil
	}
	if ctx.Scenario < 1 || ctx.Scenario > len(rates.Scenarios) {
		return 0, fmt.Errorf("scenario %d is not in the interest rate scenarios (1 to %d)", ctx.Scenario, len(rates.Scenarios))
	}
	sc := rates.Scenarios[ctx.Scenario-1]
	g := scenarios.Interpolate(rates.Tenors, sc.Rates[min(t, len(sc.Rates)-1)], months)
	if err := renewalFinite("budget growth rate", g); err != nil {
		return 0, err
	}
	return math.Pow(1+g, float64(months)/12), nil
}

// optionPricer prices calls on the index over one term.
type optionPricer struct {
	flatSigma float64 // used when no volatility surface is supplied
	spot      float64 // 0: normalized spot 1 (renewal); otherwise current / term-start level
	vol       VolatilitySource
	strategy  string
	month     int
	years     float64         // T
	r, q      float64         // continuous risk-free rate and dividend yield
	months    int             // the monthly levels averaged; 0 for point to point
	aggregate *aggregateIndex // conditional average or capped monthly sum
}

// stdNormal is the standard normal distribution function.
func stdNormal(x float64) float64 { return 0.5 * math.Erfc(-x/math.Sqrt2) }

func (p optionPricer) sigma(strike float64) float64 {
	if p.vol == nil {
		return p.flatSigma
	}
	return p.vol.Vol(p.strategy, p.years, strike, p.month)
}

// call is the price of a call struck at k, paid at the term's end.
func (p optionPricer) call(k float64) (float64, error) {
	T := p.years
	df := math.Exp(-p.r * T)
	sigma := p.sigma(k)
	if err := yamlx.NonNegative("renewal.pricing.volatility", sigma); err != nil {
		return 0, err
	}
	if err := renewalFinite("option discount factor", df); err != nil {
		return 0, err
	}
	var value float64
	if p.aggregate != nil {
		value = df * p.aggregate.call(k)
	} else if p.months == 0 {
		fwd := math.Exp((p.r - p.q) * T)
		if p.spot != 0 {
			fwd *= p.spot
		}
		if err := renewalFinite("option forward", fwd); err != nil {
			return 0, err
		}
		if k <= 0 {
			value = df * (fwd - k)
		} else {
			value = df * black(fwd, k, sigma*math.Sqrt(T))
		}
	} else {
		m1, m2 := averageIndexMoments(p.months, p.r-p.q, sigma)
		if err := renewalFinite("monthly-average first moment", m1); err != nil {
			return 0, err
		}
		if err := renewalFinite("monthly-average second moment", m2); err != nil {
			return 0, err
		}
		if k <= 0 {
			value = df * (m1 - k)
		} else {
			sd := math.Sqrt(math.Log(m2 / (m1 * m1)))
			if err := renewalFinite("monthly-average standard deviation", sd); err != nil {
				return 0, err
			}
			value = df * black(m1, k, sd)
		}
	}
	return value, renewalFinite("option price", value)
}

// averageIndexMoments gives the first two moments of the monthly index
// levels averaged over a term, with starting level one.
func averageIndexMoments(n int, g, sigma float64) (float64, float64) {
	// Monthly levels exclude the opening level. Match the first two
	// moments of their average to a lognormal forward.
	s2 := sigma * sigma
	m1, m2, tail := 0.0, 0.0, 0.0
	for i := n; i >= 1; i-- {
		ti := float64(i) / 12
		ei := math.Exp(g * ti)
		m1 += ei
		// E[S_i S_j] = exp(g*(t_i+t_j)+sigma²*min(t_i,t_j)).
		m2 += ei * math.Exp(s2*ti) * (ei + 2*tail)
		tail += ei
	}
	m1 /= float64(n)
	m2 /= float64(n * n)
	return m1, m2
}

// renewalFinite guards arithmetic and API inputs that do not pass the YAML parser.
func renewalFinite(name string, x float64) error {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return fmt.Errorf("renewal: %s = %v %w", name, x, yamlx.ErrNotFinite)
	}
	return nil
}

// black is Black's undiscounted call price on a lognormal forward fwd with
// total standard deviation sd, struck at k > 0.
func black(fwd, k, sd float64) float64 {
	if sd <= 0 {
		return math.Max(fwd-k, 0)
	}
	d1 := (math.Log(fwd/k) + sd*sd/2) / sd
	return fwd*stdNormal(d1) - k*stdNormal(d1-sd)
}

// cost is the price of the term's credit above the floor on the parts
// given, as a share of the account value at the term's start, times the
// credit multiplier.
func (k renewalKey) cost(p optionPricer, cp float64, hasCap bool, par, spread float64) (float64, error) {
	if par <= 0 {
		return 0, nil
	}
	k1, k2 := 1+(spread+k.floor)/par, 1+(spread+cp)/par
	if k.spreadFirst {
		k1, k2 = 1+spread+k.floor/par, 1+spread+cp/par
	}
	if err := renewalFinite("option strike", k1); err != nil {
		return 0, err
	}
	c, err := p.call(k1)
	if err != nil {
		return 0, err
	}
	if hasCap {
		if err := renewalFinite("option strike", k2); err != nil {
			return 0, err
		}
		upper, err := p.call(k2)
		if err != nil {
			return 0, err
		}
		c -= upper
	}
	value := k.multiplier * par * c
	return value, renewalFinite("option objective", value)
}

// renewalTolerance is how near the solved cost comes to the budget.
const renewalTolerance = 1e-10

// bisect finds x in [lo, hi] where f(x) = target, f rising (or falling when
// rising is false) with f(lo) and f(hi) on either side of target.
func bisect(f func(float64) (float64, error), lo, hi, target float64, rising bool) (float64, error) {
	for range 400 {
		mid := lo + (hi-lo)/2
		v, err := f(mid)
		if err != nil {
			return 0, err
		}
		if err := renewalFinite("solver objective", v); err != nil {
			return 0, err
		}
		if math.Abs(v-target) <= renewalTolerance || mid == lo || mid == hi {
			return mid, nil
		}
		if (v < target) == rising {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo + (hi-lo)/2, nil
}

// renewalSearchMax bounds the search for a level whose cost reaches the
// budget: a cap or participation rate of this, or a spread this far above
// the guarantee's floor, ends it.
const renewalSearchMax = 1e6

// solveTerm solves the term k describes, pricing at vol.
func (k renewalKey) solveTerm(vol VolatilitySource) (renewalTerm, error) {
	if err := yamlx.AboveMinusOne("renewal.pricing.risk_free", k.riskFree); err != nil {
		return renewalTerm{}, err
	}
	if err := yamlx.AboveMinusOne("renewal.pricing.dividend_yield", k.dividendYield); err != nil {
		return renewalTerm{}, err
	}
	for _, v := range []struct {
		name  string
		value float64
	}{{"budget", k.budget}, {"cap", k.cp}, {"participation", k.par}, {"spread", k.spread}, {"floor", k.floor}, {"multiplier", k.multiplier}, {"guaranteed", k.guaranteed}, {"limit", k.limit}} {
		if err := renewalFinite(v.name, v.value); err != nil {
			return renewalTerm{}, err
		}
	}
	p := optionPricer{flatSigma: k.volatility, vol: vol, strategy: k.strategy, month: k.month, years: float64(k.termMonths) / 12, r: math.Log1p(k.riskFree), q: math.Log1p(k.dividendYield)}
	if k.averaged {
		p.months = k.termMonths
	}
	out := renewalTerm{Budget: k.budget, Solved: true, HasCap: k.hasCap, Cap: k.cp, Participation: k.par, Spread: k.spread}
	var f func(float64) (float64, error)
	lo, hi, rising := k.guaranteed, k.limit, true
	switch k.solve {
	case assumptions.SolveCap:
		f = func(x float64) (float64, error) { return k.cost(p, x, true, k.par, k.spread) }
		lo = math.Max(lo, k.floor)
		out.HasCap = true
	case assumptions.SolveParticipation:
		f = func(x float64) (float64, error) { return k.cost(p, k.cp, k.hasCap, x, k.spread) }
	case assumptions.SolveSpread:
		f = func(x float64) (float64, error) { return k.cost(p, k.cp, k.hasCap, k.par, x) }
		lo, hi, rising = 0, k.guaranteed, false
		if k.hasLimit {
			lo = k.limit
		}
	default:
		return renewalTerm{}, fmt.Errorf("renewal.solve %q is not known", k.solve)
	}
	low, err := f(lo)
	if err != nil {
		return renewalTerm{}, err
	}
	var rate float64
	switch {
	case !rising && hi <= lo: // the contractual spread maximum takes precedence over the implicit lower bound
		rate = hi
	case rising && low >= k.budget:
		rate = lo
	case !rising && low <= k.budget:
		rate = lo
	case !rising:
		high, err := f(hi)
		if err != nil {
			return renewalTerm{}, err
		}
		if hi <= lo || high >= k.budget {
			rate = hi
		} else {
			rate, err = bisect(f, lo, hi, k.budget, false)
			if err != nil {
				return renewalTerm{}, err
			}
		}
	default:
		bound := false
		if k.hasLimit {
			high, err := f(hi)
			if err != nil {
				return renewalTerm{}, err
			}
			if high <= k.budget {
				rate, bound = hi, true
			}
		}
		if !bound && k.solve == assumptions.SolveCap {
			uncapped, err := k.cost(p, 0, false, k.par, k.spread)
			if err != nil {
				return renewalTerm{}, err
			}
			if uncapped <= k.budget {
				rate, out.HasCap, bound = 0, false, true
			}
		}
		if !bound {
			reached := false
			for step := 0.1; ; step *= 2 {
				hi = lo + step
				high, err := f(hi)
				if err != nil {
					return renewalTerm{}, err
				}
				if high >= k.budget {
					reached = true
					break
				}
				if hi > renewalSearchMax {
					break
				}
			}
			if !reached {
				return renewalTerm{}, fmt.Errorf("renewal: the option budget %v buys more than any %s with the cap at %v: give renewal.limit", k.budget, k.solve, k.cp)
			}
			rate, err = bisect(f, lo, hi, k.budget, true)
			if err != nil {
				return renewalTerm{}, err
			}
		}
	}
	if err := renewalFinite("solved parameter", rate); err != nil {
		return renewalTerm{}, err
	}
	out.Rate = rate
	switch k.solve {
	case assumptions.SolveCap:
		out.Cap = rate
	case assumptions.SolveParticipation:
		out.Participation = rate
	case assumptions.SolveSpread:
		out.Spread = rate
	}
	out.Cost, err = k.cost(p, out.Cap, out.HasCap, out.Participation, out.Spread)
	if err != nil {
		return renewalTerm{}, err
	}
	return out, nil
}

// FIARenewalFlows are a strategy's solved terms, in the month each starts:
// SolvedRate the solved part's rate (0 for no cap), OptionCost the term's
// option cost, SolvedBase the account value it is a share of (at the term's
// start, with the premium paid then), SolvedRateBase SolvedRate ×
// SolvedBase (the weight a group's average solved rate reads); 0 in other
// months, and for a term not solved.
type FIARenewalFlows struct {
	SolvedRate, OptionCost, SolvedBase, SolvedRateBase []float64
}

// fiaRenewalCols are FIARenewalFlows' monthly columns.
var fiaRenewalCols = colSet[FIARenewalFlows]{
	{"SolvedRate", func(f *FIARenewalFlows) *[]float64 { return &f.SolvedRate }, nil},
	{"OptionCost", func(f *FIARenewalFlows) *[]float64 { return &f.OptionCost }, nil},
	{"SolvedBase", func(f *FIARenewalFlows) *[]float64 { return &f.SolvedBase }, nil},
	{"SolvedRateBase", func(f *FIARenewalFlows) *[]float64 { return &f.SolvedRateBase }, nil},
}

// FIARenewalTotals are a group's solved terms of one strategy: the solved
// rate averaged by account value is SolvedRateBase ÷ SolvedBase
// (SolvedRate).
type FIARenewalTotals struct {
	OptionCost, SolvedBase, SolvedRateBase []float64
}

// fiaRenewalTotalCols are FIARenewalTotals' monthly columns.
var fiaRenewalTotalCols = colSet[FIARenewalTotals]{
	{"OptionCost", func(f *FIARenewalTotals) *[]float64 { return &f.OptionCost }, nil},
	{"SolvedBase", func(f *FIARenewalTotals) *[]float64 { return &f.SolvedBase }, nil},
	{"SolvedRateBase", func(f *FIARenewalTotals) *[]float64 { return &f.SolvedRateBase }, nil},
}

// fiaRenewalPairs add a policy's solved terms into its strategy's totals.
var fiaRenewalPairs = pairsByName(fiaRenewalTotalCols, fiaRenewalCols)

// SolvedRate is the group's solved rate in month t, averaged by the
// account value at the terms' start; 0 when none is solved then.
func (f *FIARenewalTotals) SolvedRate(t int) float64 {
	if f.SolvedBase[t] == 0 {
		return 0
	}
	return f.SolvedRateBase[t] / f.SolvedBase[t]
}

// flows writes the strategy's option budget at each term start in the
// projection (into sf and total, the contract's) from the renewal's
// budget, and its solved terms (sf.Renewal), from its account a.
func (r *renewalSolver) flows(sf *FIAStrategyFlows, a *AccountFlows, ctx CreditingContext, it IndexTerms, total []float64) error {
	var f *FIARenewalFlows
	if r.r.Solve != "" { // a strategy crediting its budget solves nothing: no solved terms
		f = &FIARenewalFlows{}
		fiaRenewalCols.alloc(f, ctx.Months)
	}
	for t := range ctx.Months {
		if !it.startsAt(ctx.DurationMonths + t) {
			continue
		}
		rt, err := r.term(ctx, t)
		if err != nil {
			return fmt.Errorf("term starting in policy month %d: %w", ctx.DurationMonths+t, err)
		}
		base := termStartValue(a, t)
		sf.OptionBudget[t] = rt.Budget * base
		total[t] += sf.OptionBudget[t]
		if rt.Solved {
			f.SolvedRate[t], f.OptionCost[t], f.SolvedBase[t], f.SolvedRateBase[t] = rt.Rate, rt.Cost*base, base, rt.Rate*base
		}
	}
	sf.Renewal = f
	return nil
}
