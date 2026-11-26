package generate

// The AIRG's fund returns, written as index levels (cumulative wealth
// factors, 1 at month 0): four equity funds on a stochastic log volatility
// model, three bond funds from the generated Treasury curves, and two
// blends.
//
// Source: the Academy's workbook, version 7.1.202506: EquityFundReturnClass,
// FixedFundReturnClass and FundScenarioClass in its VBA, and the
// Parameters sheet's fund tables (defs/airg_parameters.yaml).
//
// An equity fund each month, from its volatility σ_{t−1} (σ_0 its initial
// volatility) and correlated shocks z_v (to the log volatility) and z_r
// (to the return):
//
//	ln σ' = (1 − φ) ln σ_{t−1} + φ ln τ,   σ' = min(σ⁺, e^{ln σ'})
//	σ_t   = max(σ⁻, min(σ*, e^{ln σ' + z_v σ_v}))
//	μ_t   = A + B σ_t + C σ_t²                          (annual log return)
//	R_t   = exp(μ_t/12 + z_r σ_t / √12) − 1
//
// A bond fund each month, from the curve's rate r at its maturity (linear
// in the maturity between the curve's points, flat outside) last month and
// this month, and a shock z:
//
//	R_t = f (r_{t−1} + spread) + duration (r_{t−1} − r_t) + z √r_{t−1} σ
//
// with f the monthly factor. The blends: diversified_fixed = 0.65
// us_itgovt + 0.35 us_ltcorp, diversified_balanced = 0.6 us_equity + 0.4
// diversified_fixed, of the month's returns (the weights are parameters).
//
// The eleven shocks a month come from the funds' own stream (rng.go),
// correlated by the Cholesky factor of fund_correlation; as in the
// workbook they are independent of the interest rate shocks.

import "math"

// fundShocks gives the month's eleven correlated fund shocks, in
// fundCorrelationOrder.
type fundShockSource func(month int, z []float64)

func (g *airgGen) fundShocks(k int) fundShockSource {
	s := newStream(g.c.Seed, k, streamFunds)
	u := make([]float64, 11)
	return func(month int, z []float64) {
		for j := range u {
			u[j] = s.normal(11*(month-1) + j)
		}
		correlate(g.cholFun, u, z)
	}
}

// rateAt is the curve's rate at a maturity in years
// (YieldCurveClass.rateAtMaturity).
func (g *airgGen) rateAt(c *[10]float64, years float64) float64 {
	y := g.years
	if years <= y[0] {
		return c[0]
	}
	for i := 1; i < len(y); i++ {
		if years < y[i] {
			return c[i-1] + (years-y[i-1])/(y[i]-y[i-1])*(c[i]-c[i-1])
		}
	}
	return c[len(c)-1]
}

// fundLevels writes the funds' wealth factors, for the written funds, into
// levels (months 0 to n), from the scenario's curves and shocks.
func (g *airgGen) fundLevels(curves [][10]float64, levels [][]float64, shocks fundShockSource) {
	p := g.p
	var vol [4]float64
	for i := range vol {
		vol[i] = p.Equity[i].InitialVol
	}
	var wealth [9]float64
	for i := range wealth {
		wealth[i] = 1
	}
	var ret [9]float64
	z := make([]float64, 11)
	write := func(t int) {
		for j, f := range g.funds {
			levels[t][j] = wealth[f]
		}
	}
	write(0)
	for t := 1; t < len(levels); t++ {
		shocks(t, z)
		for i := range vol {
			ret[i] = equityReturn(&p.Equity[i], &vol[i], z[2*i+1], z[2*i])
		}
		for i := range p.Bond {
			b := &p.Bond[i]
			prev, cur := g.rateAt(&curves[t-1], b.MaturityYears), g.rateAt(&curves[t], b.MaturityYears)
			ret[4+i] = b.MonthlyFactor*(prev+b.Spread) + b.Duration*(prev-cur) + z[8+i]*math.Sqrt(prev)*b.Volatility
		}
		ret[7] = p.FixedBlend[0]*ret[5] + p.FixedBlend[1]*ret[6]
		ret[8] = p.BalancedBlend[0]*ret[0] + p.BalancedBlend[1]*ret[7]
		for i := range wealth {
			wealth[i] *= 1 + ret[i]
		}
		write(t)
	}
}

// equityReturn is an equity fund's month (EquityFundReturnClass.getNextReturn):
// it updates the volatility *vol and returns the month's total return.
func equityReturn(e *EquityFund, vol *float64, returnShock, volShock float64) float64 {
	lv := (1-e.MeanReversion)*math.Log(*vol) + e.MeanReversion*math.Log(e.TargetVol)
	v := math.Min(e.MaxVolBefore, math.Exp(lv))
	v = math.Exp(math.Log(v) + volShock*e.LogVolSD)
	v = math.Max(e.MinVol, math.Min(e.MaxVolAfter, v))
	*vol = v
	mu := e.A + e.B*v + e.C*v*v
	return math.Exp(mu/12+returnShock*v/math.Sqrt(12)) - 1
}
