package generate

// The American Academy of Actuaries' Interest Rate Generator (AIRG):
// monthly U.S. Treasury curves from a stochastic log volatility model of
// the 20-year rate and the 20-year minus 1-year slope.
//
// Source: the Academy's workbook "Academy's Interest Rate Generator (AIRG)
// Version 7.1.202506" (last saved 2025-06-02). The discrete-time equations
// below are transcribed from its VBA (IntScenarioClass.Generate,
// YieldCurveClass.Initialize, interpolateNS and perturb, GlobalsModule's
// derived constants) and the parameters from its Parameters sheet
// (defs/airg_parameters.yaml); the mean reversion point's blend from its
// MRP sheet (mrp, below). The Academy's written documentation was not
// available when this was transcribed: where the two might differ, the
// workbook's code is what this follows.
//
// Each month t = 1, 2, …, from the state at t − 1 (L the log long rate,
// D the slope, long minus short, V the log volatility of L) and correlated
// standard normal shocks Z1, Z2, Z3:
//
//	V_t = (1 − β3) V_{t−1} + β3 ln τ3 + σ3 Z3
//	L_t = min(ln r1max, max(ln r1min, (1 − β1) L_{t−1} + β1 ln τ1 + ψ (τ2 − D_{t−1}))) + e^{V_t} Z1
//	D_t = (1 − β2) D_{t−1} + β2 τ2 + φ (L_{t−1} − ln τ1) + σ2 Z2 (e^{L_{t−1}})^θ
//	long_t = e^{L_t},  short_t = max(long_t − D_t, r2min)
//
// τ1 is the mean reversion point (MRP). The cap and floor on the long rate
// are soft: they apply before the shock, and the state carries L_t as is
// (the floored short rate does not feed back into D). At month 0, L, D and
// V start from the starting curve's 20-year and 1-year rates and the
// initial volatility.
//
// The curve at month t is the Nelson-Siegel curve through the short
// (1-year) and long (20-year) rates, both floored at 0.01%:
//
//	r(m) = b0 + b1 (1 − e^{−k m}) / (k m),  k = 0.4,  m the maturity in years,
//
// with b0, b1 solved so r(1) = short and r(20) = long, plus the starting
// curve's fit, fit(m) = start(m) − NS_0(m) (its difference from month 0's
// Nelson-Siegel curve), times (12 − t)/12 for t < 12 and 0 after: the
// first year grades from the actual curve to the model's. Every point is
// floored at 0.01%, every month. Month 0 is the starting curve itself.
//
// The rates are Treasury (CMT) par yields, bond-equivalent: the written
// file's rates block says {type: par, compounding: semiannual}, and the
// asset curve converts them (scenarios.AnnualSpots).
//
// The shocks: three independent normals per month from the interest rate
// stream (rng.go), correlated by the Cholesky factor of the 3×3 matrix of
// correl12, correl13, correl23. Actuarigo's random numbers are its own:
// the workbook's stream (its C3RNG, seeded 200 + scenario − 1) is not
// reproduced, so scenario k here is not the workbook's scenario k; the
// distribution is the same.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// airgTenors are the AIRG's ten curve points, in months.
var airgTenors = []int{3, 6, 12, 24, 36, 60, 84, 120, 240, 360}

// The curve points the model generates: the short (1-year) and long
// (20-year) rates.
const (
	airgShort = 2 // index in airgTenors
	airgLong  = 8
)

// fundNames are the AIRG's funds, in the model's order (the index file's
// columns).
var fundNames = []string{
	"us_equity", "international_equity", "intermediate_risk_equity", "aggressive_equity",
	"money_market", "us_itgovt", "us_ltcorp", "diversified_fixed", "diversified_balanced",
}

type interestParams struct {
	Beta1            *float64 `yaml:"beta1" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	Theta            *float64 `yaml:"theta" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	Tau2             *float64 `yaml:"tau2" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	Beta2            *float64 `yaml:"beta2" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	Sigma2           *float64 `yaml:"sigma2" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"feature"`
	Tau3             *float64 `yaml:"tau3" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	Beta3            *float64 `yaml:"beta3" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	Sigma3           *float64 `yaml:"sigma3" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"feature"`
	Correl12         *float64 `yaml:"correl12" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"split"`
	Correl13         *float64 `yaml:"correl13" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"split"`
	Correl23         *float64 `yaml:"correl23" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"split"`
	Psi              *float64 `yaml:"psi" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	Phi              *float64 `yaml:"phi" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	ShortRateFloor   *float64 `yaml:"short_rate_floor" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	LongRateFloor    *float64 `yaml:"long_rate_floor" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	LongRateCap      *float64 `yaml:"long_rate_cap" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	InitialVol       *float64 `yaml:"initial_volatility" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	CurveFloor       *float64 `yaml:"curve_floor" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	NelsonSiegelK    *float64 `yaml:"nelson_siegel_k" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	InitialFitMonths *int     `yaml:"initial_fit_months" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"feature"`
}

type bondFundParams struct {
	MaturityYears *float64 `yaml:"maturity_years" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"feature"`
	MonthlyFactor *float64 `yaml:"monthly_factor" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"feature"`
	Spread        *float64 `yaml:"spread" blank:"0" blankclass:"additive"`
	Duration      *float64 `yaml:"duration" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"feature"`
	Volatility    *float64 `yaml:"volatility" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
}

type equityFundParams struct {
	TargetVol     *float64 `yaml:"target_volatility" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	MeanReversion *float64 `yaml:"mean_reversion" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"feature"`
	LogVolSD      *float64 `yaml:"log_volatility_sd" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	A             *float64 `yaml:"a" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"feature"`
	B             *float64 `yaml:"b" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"feature"`
	C             *float64 `yaml:"c" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"feature"`
	InitialVol    *float64 `yaml:"initial_volatility" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	MinVol        *float64 `yaml:"min_volatility" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"rate"`
	MaxVolBefore  *float64 `yaml:"max_volatility_before_shock" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"additive"`
	MaxVolAfter   *float64 `yaml:"max_volatility_after_shock" blank:"no parameter declared; existing calibration loader rejects blank" blankclass:"additive"`
}

type parameterFile struct {
	Interest        *interestParams               `yaml:"interest"`
	BondFunds       map[string]*bondFundParams    `yaml:"bond_funds"`
	EquityFunds     map[string]*equityFundParams  `yaml:"equity_funds"`
	Blends          map[string]map[string]float64 `yaml:"blends" blank:"0" blankclass:"split"`
	FundCorrelation *struct {
		Order  []string    `yaml:"order"`
		Matrix [][]float64 `yaml:"matrix" blank:"0" blankclass:"split"`
	} `yaml:"fund_correlation"`
}

// AIRGParams are the checked parameters.
type AIRGParams struct {
	Beta1, Theta, Tau2, Beta2, Sigma2, Tau3, Beta3, Sigma3 float64
	Correl12, Correl13, Correl23, Psi, Phi                 float64
	ShortFloor, LongFloor, LongCap, InitialVol, CurveFloor float64
	NSK                                                    float64
	FitMonths                                              int
	Bond                                                   [3]BondFund   // money_market, us_itgovt, us_ltcorp
	Equity                                                 [4]EquityFund // us, international, intermediate risk, aggressive
	FixedBlend                                             [2]float64    // us_itgovt, us_ltcorp
	BalancedBlend                                          [2]float64    // us_equity, diversified_fixed
	FundCorrelation                                        [][]float64   // 11×11, fundCorrelationOrder
}

// BondFund is a bond fund's return parameters.
type BondFund struct {
	MaturityYears, MonthlyFactor, Spread, Duration, Volatility float64
}

// EquityFund is an equity fund's stochastic log volatility parameters.
type EquityFund struct {
	TargetVol, MeanReversion, LogVolSD, A, B, C, InitialVol, MinVol, MaxVolBefore, MaxVolAfter float64
}

var fundCorrelationOrder = []string{
	"us_equity_log_vol", "us_equity_return", "international_equity_log_vol", "international_equity_return",
	"intermediate_risk_equity_log_vol", "intermediate_risk_equity_return", "aggressive_equity_log_vol",
	"aggressive_equity_return", "money_market_return", "us_itgovt_return", "us_ltcorp_return",
}

// LoadAIRGParameters reads a parameter file: "default" for the embedded
// Academy values.
func LoadAIRGParameters(path string) (*AIRGParams, error) {
	var f parameterFile
	var err error
	if path == "default" || path == "" {
		raw, rerr := defs.ReadFile("defs/airg_parameters.yaml")
		if rerr != nil {
			return nil, rerr
		}
		_, err = yamlx.Parse(raw, "airg_parameters.yaml (default)", &f)
	} else {
		_, err = yamlx.Load(path, &f)
	}
	if err != nil {
		return nil, err
	}
	p, err := checkParams(f)
	if err != nil {
		if path == "default" || path == "" {
			path = "airg parameters (default)"
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

func checkParams(f parameterFile) (*AIRGParams, error) {
	p := &AIRGParams{}
	var errs []error
	num := func(key string, v *float64, dst *float64, check func(string, float64) error) {
		if v == nil {
			errs = append(errs, yamlx.Missing(key))
			return
		}
		if check != nil {
			if err := check(key, *v); err != nil {
				errs = append(errs, err)
			}
		}
		*dst = *v
	}
	if i := f.Interest; i == nil {
		errs = append(errs, yamlx.Missing("interest"))
	} else {
		num("interest.beta1", i.Beta1, &p.Beta1, yamlx.Unit)
		num("interest.theta", i.Theta, &p.Theta, nil)
		num("interest.tau2", i.Tau2, &p.Tau2, nil)
		num("interest.beta2", i.Beta2, &p.Beta2, yamlx.Unit)
		num("interest.sigma2", i.Sigma2, &p.Sigma2, yamlx.NonNegative)
		num("interest.tau3", i.Tau3, &p.Tau3, yamlx.Positive)
		num("interest.beta3", i.Beta3, &p.Beta3, yamlx.Unit)
		num("interest.sigma3", i.Sigma3, &p.Sigma3, yamlx.NonNegative)
		num("interest.correl12", i.Correl12, &p.Correl12, nil)
		num("interest.correl13", i.Correl13, &p.Correl13, nil)
		num("interest.correl23", i.Correl23, &p.Correl23, nil)
		num("interest.psi", i.Psi, &p.Psi, nil)
		num("interest.phi", i.Phi, &p.Phi, nil)
		num("interest.short_rate_floor", i.ShortRateFloor, &p.ShortFloor, nil)
		num("interest.long_rate_floor", i.LongRateFloor, &p.LongFloor, yamlx.Positive)
		num("interest.long_rate_cap", i.LongRateCap, &p.LongCap, yamlx.Positive)
		num("interest.initial_volatility", i.InitialVol, &p.InitialVol, yamlx.Positive)
		num("interest.curve_floor", i.CurveFloor, &p.CurveFloor, yamlx.Positive)
		num("interest.nelson_siegel_k", i.NelsonSiegelK, &p.NSK, yamlx.Positive)
		if i.InitialFitMonths == nil {
			errs = append(errs, yamlx.Missing("interest.initial_fit_months"))
		} else if err := yamlx.NonNegativeInt("interest.initial_fit_months", *i.InitialFitMonths); err != nil {
			errs = append(errs, err)
		} else {
			p.FitMonths = *i.InitialFitMonths
		}
		if p.LongCap > 0 && p.LongFloor > p.LongCap {
			errs = append(errs, errors.New("interest.long_rate_floor is above interest.long_rate_cap"))
		}
	}
	bonds := []string{"money_market", "us_itgovt", "us_ltcorp"}
	errs = append(errs, onlyKeys("bond_funds", f.BondFunds, bonds))
	for j, name := range bonds {
		b := f.BondFunds[name]
		key := "bond_funds." + name
		if b == nil {
			errs = append(errs, yamlx.Missing(key))
			continue
		}
		d := &p.Bond[j]
		num(key+".maturity_years", b.MaturityYears, &d.MaturityYears, yamlx.Positive)
		num(key+".monthly_factor", b.MonthlyFactor, &d.MonthlyFactor, yamlx.NonNegative)
		num(key+".spread", b.Spread, &d.Spread, nil)
		num(key+".duration", b.Duration, &d.Duration, nil)
		num(key+".volatility", b.Volatility, &d.Volatility, yamlx.NonNegative)
		if d.MaturityYears > 30 {
			errs = append(errs, fmt.Errorf("%s.maturity_years %v is beyond the curve's 30 years", key, d.MaturityYears))
		}
	}
	equities := fundNames[:4]
	errs = append(errs, onlyKeys("equity_funds", f.EquityFunds, equities))
	for j, name := range equities {
		e := f.EquityFunds[name]
		key := "equity_funds." + name
		if e == nil {
			errs = append(errs, yamlx.Missing(key))
			continue
		}
		d := &p.Equity[j]
		num(key+".target_volatility", e.TargetVol, &d.TargetVol, yamlx.Positive)
		num(key+".mean_reversion", e.MeanReversion, &d.MeanReversion, yamlx.Unit)
		num(key+".log_volatility_sd", e.LogVolSD, &d.LogVolSD, yamlx.NonNegative)
		num(key+".a", e.A, &d.A, nil)
		num(key+".b", e.B, &d.B, nil)
		num(key+".c", e.C, &d.C, nil)
		num(key+".initial_volatility", e.InitialVol, &d.InitialVol, yamlx.Positive)
		num(key+".min_volatility", e.MinVol, &d.MinVol, yamlx.Positive)
		num(key+".max_volatility_before_shock", e.MaxVolBefore, &d.MaxVolBefore, yamlx.Positive)
		num(key+".max_volatility_after_shock", e.MaxVolAfter, &d.MaxVolAfter, yamlx.Positive)
		if d.MinVol > d.MaxVolAfter {
			errs = append(errs, fmt.Errorf("%s.min_volatility is above max_volatility_after_shock", key))
		}
	}
	errs = append(errs, onlyKeys("blends", f.Blends, []string{"diversified_fixed", "diversified_balanced"}))
	blend := func(name string, parts []string, dst *[2]float64) {
		m := f.Blends[name]
		if m == nil {
			errs = append(errs, yamlx.Missing("blends."+name))
			return
		}
		errs = append(errs, onlyKeys("blends."+name, m, parts))
		for i, part := range parts {
			v, ok := m[part]
			if !ok {
				errs = append(errs, yamlx.Missing("blends."+name+"."+part))
			}
			dst[i] = v
		}
	}
	blend("diversified_fixed", []string{"us_itgovt", "us_ltcorp"}, &p.FixedBlend)
	blend("diversified_balanced", []string{"us_equity", "diversified_fixed"}, &p.BalancedBlend)
	if fc := f.FundCorrelation; fc == nil {
		errs = append(errs, yamlx.Missing("fund_correlation"))
	} else {
		if strings.Join(fc.Order, ",") != strings.Join(fundCorrelationOrder, ",") {
			errs = append(errs, fmt.Errorf("fund_correlation.order must be %s", strings.Join(fundCorrelationOrder, ", ")))
		}
		p.FundCorrelation = fc.Matrix
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	if _, err := cholesky(p.interestCorrelation(), "the interest rate correlations (correl12, correl13, correl23)"); err != nil {
		return nil, err
	}
	if _, err := cholesky(p.FundCorrelation, "fund_correlation.matrix"); err != nil {
		return nil, err
	}
	return p, nil
}

func onlyKeys[V any](key string, m map[string]V, allowed []string) error {
	var errs []error
	for k := range m {
		found := false
		for _, a := range allowed {
			found = found || a == k
		}
		if !found {
			errs = append(errs, fmt.Errorf("%s: unknown key %q (%s)", key, k, yamlx.OrList(allowed)))
		}
	}
	return errors.Join(errs...)
}

func (p *AIRGParams) interestCorrelation() [][]float64 {
	return [][]float64{
		{1, p.Correl12, p.Correl13},
		{p.Correl12, 1, p.Correl23},
		{p.Correl13, p.Correl23, 1},
	}
}

type airgGen struct {
	c       *Config
	p       *AIRGParams
	mrp     float64
	mrpMsg  string      // where the mean reversion point came from, when read from a history
	mrpWarn bool        // the history's latest December was used, not the standard one
	start   [10]float64 // the starting curve
	fit     [10]float64 // start − NS through its 1- and 20-year rates
	years   [10]float64
	cholInt [][]float64
	cholFun [][]float64
	funds   []int // fund indices written, in fundNames
}

func newAIRG(c *Config) (Generator, error) {
	if c.Curve.Rates.Type != scenarios.RatePar || c.Curve.Rates.Compounding != scenarios.CompoundSemiannual {
		return nil, errors.New("starting_curve: the AIRG takes a Treasury (CMT) par curve, bond-equivalent: rates: {type: par, compounding: semiannual}")
	}
	if len(c.Curve.Tenors) != len(airgTenors) {
		return nil, fmt.Errorf("starting_curve: the AIRG takes its ten tenors, 3m 6m 1y 2y 3y 5y 7y 10y 20y 30y; this curve has %d", len(c.Curve.Tenors))
	}
	g := &airgGen{c: c}
	for i, t := range c.Curve.Tenors {
		if t.Months != airgTenors[i] {
			return nil, fmt.Errorf("starting_curve: the AIRG takes its ten tenors, 3m 6m 1y 2y 3y 5y 7y 10y 20y 30y; %s is not one", t.Label)
		}
		g.start[i] = c.Curve.Values[i]
		g.years[i] = float64(airgTenors[i]) / 12
	}
	p, err := LoadAIRGParameters(c.AIRG.Parameters)
	if err != nil {
		return nil, err
	}
	g.p = p
	switch {
	case c.AIRG.MRP != nil:
		g.mrp = *c.AIRG.MRP
	default:
		h, err := readHistory(c.AIRG.History)
		if err != nil {
			return nil, fmt.Errorf("airg.mean_reversion_point.history: %w", err)
		}
		p, err := mrpAt(h, c.ValuationDate)
		if err != nil {
			return nil, fmt.Errorf("airg.mean_reversion_point.history: %s: %w", c.AIRG.History, err)
		}
		g.mrp = p.rate
		g.mrpMsg, g.mrpWarn = mrpMessage(p, c.AIRG.History, c.ValuationDate)
	}
	if !(g.mrp > 0) {
		return nil, fmt.Errorf("the mean reversion point %v must be above 0", g.mrp)
	}
	ns := g.nelsonSiegel(math.Max(g.start[airgShort], p.CurveFloor), math.Max(g.start[airgLong], p.CurveFloor))
	for i := range g.fit {
		g.fit[i] = g.start[i] - ns[i]
	}
	g.cholInt, _ = cholesky(p.interestCorrelation(), "")
	g.cholFun, _ = cholesky(p.FundCorrelation, "")
	for _, n := range c.AIRG.Funds {
		for j, f := range fundNames {
			if f == n {
				g.funds = append(g.funds, j)
			}
		}
	}
	return g, nil
}

func (g *airgGen) Name() string { return "airg" }

func (g *airgGen) Plan() Plan {
	tenors := make([]scenarios.Tenor, len(g.c.Curve.Tenors))
	copy(tenors, g.c.Curve.Tenors)
	var funds []string
	for _, j := range g.funds {
		funds = append(funds, fundNames[j])
	}
	return Plan{
		Generator: "airg",
		Scenarios: g.c.Scenarios,
		Months:    g.c.Months,
		Tenors:    tenors,
		Rates:     scenarios.RateDefinition{Type: scenarios.RatePar, Compounding: scenarios.CompoundSemiannual},
		Indices:   funds,
		MRP:       g.mrp,
		MRPNote:   g.mrpMsg,
		MRPWarn:   g.mrpWarn,
		Note:      "American Academy of Actuaries' Interest Rate Generator, transcribed from workbook version 7.1.202506; not the current NAIC prescribed generator (GOES)",
	}
}

// nelsonSiegel is the AIRG's two-point Nelson-Siegel curve through the
// short (1-year) and long (20-year) rates (YieldCurveClass.interpolateNS).
func (g *airgGen) nelsonSiegel(short, long float64) [10]float64 {
	k := g.p.NSK
	c1 := (1 - math.Exp(-k*1)) / (k * 1)
	c20 := (1 - math.Exp(-k*20)) / (k * 20)
	b1 := (short - long) / (c1 - c20)
	b0 := short - b1*c1
	var out [10]float64
	for i, m := range g.years {
		out[i] = b0 + b1*(1-math.Exp(-k*m))/(k*m)
	}
	return out
}

// shocks gives the month's correlated interest shocks (Z1, Z2, Z3): from
// the stream, or fixed ones in tests.
type shockSource func(month int, z *[3]float64)

func (g *airgGen) streamShocks(k int) shockSource {
	s := newStream(g.c.Seed, k, streamInterest)
	var u, cz [3]float64
	return func(month int, z *[3]float64) {
		for j := range u {
			u[j] = s.normal(3*(month-1) + j)
		}
		correlate(g.cholInt, u[:], cz[:])
		*z = cz
	}
}

// curves runs the interest model for months 1 to n from the starting
// curve, with shocks.
func (g *airgGen) curves(n int, shocks shockSource) [][10]float64 {
	p := g.p
	out := make([][10]float64, n+1)
	for i := range out[0] {
		out[0][i] = math.Max(g.start[i], p.CurveFloor) // NS_0 + fit, floored
	}
	lnTau1 := math.Log(g.mrp)
	lnMin, lnMax := math.Log(p.LongFloor), math.Log(p.LongCap)
	oldL := math.Log(out[0][airgLong])
	oldD := out[0][airgLong] - out[0][airgShort]
	oldV := math.Log(p.InitialVol)
	var z [3]float64
	for t := 1; t <= n; t++ {
		shocks(t, &z)
		v := (1-p.Beta3)*oldV + p.Beta3*math.Log(p.Tau3) + z[2]*p.Sigma3
		oldLong := math.Exp(oldL)
		l := math.Max(lnMin, math.Min(lnMax, (1-p.Beta1)*oldL+p.Beta1*lnTau1+p.Psi*(p.Tau2-oldD))) + math.Exp(v)*z[0]
		long := math.Exp(l)
		d := (1-p.Beta2)*oldD + p.Beta2*p.Tau2 + p.Phi*(oldL-lnTau1) + p.Sigma2*z[1]*math.Pow(oldLong, p.Theta)
		short := long - d
		if short < p.ShortFloor {
			short = p.ShortFloor
		}
		ns := g.nelsonSiegel(math.Max(short, p.CurveFloor), math.Max(long, p.CurveFloor))
		w := 0.0
		if t < p.FitMonths {
			w = float64(p.FitMonths-t) / float64(p.FitMonths)
		}
		for i := range ns {
			out[t][i] = math.Max(ns[i]+w*g.fit[i], p.CurveFloor)
		}
		oldL, oldD, oldV = l, d, v
	}
	return out
}

func (g *airgGen) Generate(k int, out *ScenarioBuf) error {
	cv := g.curves(g.c.Months, g.streamShocks(k))
	for t := range out.Rates {
		copy(out.Rates[t], cv[t][:])
	}
	if out.Levels != nil {
		g.fundLevels(cv, out.Levels, g.fundShocks(k))
	}
	return nil
}

// history is a monthly series of 20-year Treasury yields.
type history struct {
	months []int // year*12 + month − 1, consecutive
	rates  []float64
}

// readHistory reads a date,rate CSV of month-end 20-year yields, one row a
// month, in order (date YYYY-MM-DD or YYYY-MM).
func readHistory(path string) (*history, error) {
	raw, err := yamlx.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r, err := yamlx.ReadHeadedCSV(bytes.NewReader(raw), path, "date,rate", "date", "rate")
	if err != nil {
		return nil, err
	}
	h := &history{}
	for {
		row, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		ds := strings.TrimSpace(row[0])
		d, err := yamlx.ParseDate(ds)
		if err != nil {
			if d, err = time.Parse("2006-01", ds); err != nil {
				return nil, r.Errorf("line %d: date %q must be YYYY-MM-DD or YYYY-MM", r.Line(), ds)
			}
		}
		v, err := yamlx.ParseFinite(strings.TrimSpace(row[1]))
		if err != nil {
			return nil, r.Errorf("line %d: rate %q is not a %s", r.Line(), row[1], yamlx.Number(err))
		}
		m := d.Year()*12 + int(d.Month()) - 1
		if n := len(h.months); n > 0 && m != h.months[n-1]+1 {
			return nil, r.Errorf("line %d: %s does not follow the month before (one row a month, in order)", r.Line(), ds)
		}
		h.months = append(h.months, m)
		h.rates = append(h.rates, v)
	}
	if len(h.months) == 0 {
		return nil, fmt.Errorf("%s: no rows", path)
	}
	return h, nil
}

// naicMRP is the mean reversion point the workbook's MRP sheet gives a
// starting date (its "NAIC MRP Rounded" column, read by MRP_Update): the
// blend
//
//	0.2 × median of the last 600 months + 0.3 × mean of the last 120 + 0.5 × mean of the last 36
//
// of the 20-year yield (fewer months where the history is shorter),
// rounded to the nearest 0.25%, computed at the December before the
// starting date's year (it changes once a year, in January). A history
// that ends before that December is read at its latest December instead
// (mrpAt says which).
func naicMRP(h *history, date time.Time) (float64, error) {
	r, err := mrpAt(h, date)
	return r.rate, err
}

// mrpPoint is a mean reversion point and the month it was computed at.
type mrpPoint struct {
	rate   float64
	used   int // the December read, year*12 + 11
	wanted int // the December before the starting date's year
}

func (p mrpPoint) fallback() bool { return p.used != p.wanted }

// mrpAt computes the mean reversion point at the December before the
// starting date's year, or, when the history ends before that December,
// at the history's latest December.
func mrpAt(h *history, date time.Time) (mrpPoint, error) {
	wanted := date.Year()*12 - 1 // December of the year before
	last := h.months[len(h.months)-1]
	dec := wanted
	if dec > last {
		dec = last - (last%12+1)%12 // the latest December at or before last
	}
	i := dec - h.months[0]
	if i < 0 {
		return mrpPoint{}, fmt.Errorf("the history starts after December %d, the month the mean reversion point for %s is computed at", dec/12, date.Format("2006-01"))
	}
	window := func(n int) []float64 { return h.rates[max(0, i-n+1) : i+1] }
	mean := func(xs []float64) float64 {
		s := 0.0
		for _, x := range xs {
			s += x
		}
		return s / float64(len(xs))
	}
	med := append([]float64(nil), window(600)...)
	sort.Float64s(med)
	n := len(med)
	median := med[n/2]
	if n%2 == 0 {
		median = (med[n/2-1] + med[n/2]) / 2
	}
	blend := 0.2*median + 0.3*mean(window(120)) + 0.5*mean(window(36))
	return mrpPoint{rate: math.Floor(blend*400+0.5) / 400, used: dec, wanted: wanted}, nil
}

// mrpMessage says which mean reversion point the history gave and where
// it came from; warn is true when the history ends before the standard
// December and its latest December was used instead.
func mrpMessage(p mrpPoint, path string, date time.Time) (msg string, warn bool) {
	src := fmt.Sprintf("the 20-year Treasury history (%s)", filepath.Base(path))
	month := func(m int) string { return time.Month(m%12+1).String() + " " + strconv.Itoa(m/12) }
	pct := strconv.FormatFloat(p.rate*100, 'f', 2, 64) + "%"
	vd := date.Format(yamlx.DateLayout)
	if !p.fallback() {
		return fmt.Sprintf("AIRG mean reversion point: %s, from %s at %s, the December before the valuation date %s.", pct, src, month(p.used), vd), false
	}
	return fmt.Sprintf("Warning: AIRG mean reversion point: %s ends at %s, but the standard date is %s (the December before the valuation date %s). Using %s instead: %s. Add the history through %s to use the standard date.",
		src, month(p.used), month(p.wanted), vd, month(p.used), pct, month(p.wanted)), true
}
