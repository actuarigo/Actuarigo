package projection

import (
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// renewalBasis loads the FIA or IUL fixture (product) with the strategies
// given (YAML list items, indented as the fixture's) added at the head of
// its strategy list, on the scenario numbered scenario of its interest rate
// and index scenarios.
func renewalBasis(t *testing.T, product string, scenario int, strategies string) *assumptions.Basis {
	t.Helper()
	fixture := map[string]string{"fia": "liability_assumptions_fia.yaml", "iul": "liability_assumptions_iul.yaml"}[product]
	raw, err := os.ReadFile(filepath.Join("../testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	tables, _ := filepath.Abs("../tables")
	r := []string{"../tables/", tables + "/", "  scenario: 1\n", "  scenario: " + string(rune('0'+scenario)) + "\n", "  strategies:\n", "  strategies:\n" + strategies}
	for _, f := range []string{"interest_scenarios_3.yaml", "index_scenarios.yaml", "ul_coi_select_ultimate.csv", "ul_sc_per_1000.csv", "ulsg_coi.csv"} {
		r = append(r, " "+f, " "+filepath.Join(td, f))
	}
	text := strings.NewReplacer(r...).Replace(string(raw))
	path := filepath.Join(t.TempDir(), fixture)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// renewalStrategy is a strategy RENEW: method and its parts (YAML keys,
// one per line), and a renewal whose budget, guarantee and pricing are the
// benchmarks' unless renewal replaces them.
func renewalStrategy(method, parts, renewal string) string {
	var b strings.Builder
	b.WriteString("    - name: RENEW\n      method: " + method + "\n      index: SP500\n")
	if !strings.Contains(parts, "term_months") {
		b.WriteString("      term_months: 12\n")
	}
	for _, p := range strings.Split(strings.TrimSpace(parts), "\n") {
		b.WriteString("      " + strings.TrimSpace(p) + "\n")
	}
	b.WriteString("      renewal:\n")
	for _, p := range strings.Split(strings.TrimSpace(renewal), "\n") {
		b.WriteString("        " + strings.TrimSpace(p) + "\n")
	}
	return b.String()
}

// renewalPoint is a policy of product holding RENEW alone, dur months after
// issue (0: a new sale, its single or first premium paid at the start).
func renewalPoint(product string, dur int, current *float64) ModelPoint {
	f := FIATerms{Strategies: []string{"RENEW"}, Values: []float64{0}, PremiumAllocation: []float64{1}}
	if current != nil {
		f.CurrentRates = []*float64{current}
	}
	if product == "fia" {
		mp := fiaPoint("p", dur, nil, nil)
		if dur > 0 {
			f.Values = []float64{1000}
			mp.AccountValue.Value = 1000
		}
		mp.FIA = f
		return mp
	}
	mp := ulPoint(dur, 0)
	if dur > 0 {
		f.Values = []float64{5000}
		mp.AccountValue.Value = 5000
	}
	mp.FIA = f
	return mp
}

// projectRenewal projects mp on b for months and returns RENEW's flows.
func projectRenewal(t *testing.T, product string, b *assumptions.Basis, mp ModelPoint, months int) *FIAStrategyFlows {
	t.Helper()
	p := map[string]string{"fia": ProductFIA, "iul": ProductIUL}[product]
	r, err := Project(mp, b, renewalConfig(p, months))
	if err != nil {
		t.Fatal(err)
	}
	s := &r.Flows.FIA.Strategies[0]
	if s.Name != "RENEW" || s.Renewal == nil {
		t.Fatalf("strategy %s, renewal %v", s.Name, s.Renewal)
	}
	return s
}

// renewalConfig is a run of product for months from 2026-01-01.
func renewalConfig(product string, months int) Config {
	return Config{Product: product, HorizonMonths: months, ValuationDate: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)}
}

const benchmarkRenewal = `
guaranteed: 0
budget: specified
pricing: {volatility: 0.17, risk_free: {rate: 0.0375}}`

// The closed-form benchmarks (σ 17%, risk-free 3.75%, dividend yield 0,
// budget 3.50%, floor 0, a 1-year point-to-point term unless stated), each
// on an FIA and an IUL basis: a new sale's first term is solved.
func TestRenewalBenchmarks(t *testing.T) {
	for _, c := range []struct {
		name, method, parts, renewal string
		want                         float64
	}{
		{"cap, participation 100%", "cap", "cap_by_policy_year: [0.05]\nparticipation: 1.0\noption_budget_pct_by_policy_year: [0.035]",
			"solve: cap" + benchmarkRenewal, 0.07840269},
		{"cap, dividend yield 1.5%", "cap", "cap_by_policy_year: [0.05]\noption_budget_pct_by_policy_year: [0.035]",
			"solve: cap\nguaranteed: 0\nbudget: specified\npricing: {volatility: 0.17, risk_free: {rate: 0.0375}, dividend_yield: 0.015}", 0.08639784},
		{"cap, participation 80%", "cap", "cap_by_policy_year: [0.05]\nparticipation: 0.8\noption_budget_pct_by_policy_year: [0.035]",
			"solve: cap" + benchmarkRenewal, 0.08340133},
		{"participation, cap 12%", "participation", "participation_by_policy_year: [0.5]\ncap_by_policy_year: [0.12]\noption_budget_pct_by_policy_year: [0.035]",
			"solve: participation" + benchmarkRenewal, 0.47630203},
		{"participation, no cap", "participation", "participation: 0.5\noption_budget_pct_by_policy_year: [0.035]",
			"solve: participation" + benchmarkRenewal, 0.40633283},
		{"spread, no cap", "spread", "spread: 0.02\noption_budget_pct_by_policy_year: [0.035]",
			"solve: spread\nguaranteed: 0.50\nbudget: specified\npricing: {volatility: 0.17, risk_free: {rate: 0.0375}}", 0.12962101},
		{"cap, 2-year term, budget 5%", "cap", "term_months: 24\ncap_by_policy_year: [0.05]\noption_budget_pct_by_policy_year: [0.05]",
			"solve: cap" + benchmarkRenewal, 0.11083325},
		{"cap, budget 0.20%, guaranteed 1%", "cap", "cap_by_policy_year: [0.05]\noption_budget_pct_by_policy_year: [0.002]",
			"solve: cap\nguaranteed: 0.01\nbudget: specified\npricing: {volatility: 0.17, risk_free: {rate: 0.0375}}", 0.01},
	} {
		for _, product := range []string{"fia", "iul"} {
			b := renewalBasis(t, product, 1, renewalStrategy(c.method, c.parts, c.renewal))
			s := projectRenewal(t, product, b, renewalPoint(product, 0, nil), 24)
			if got := s.Renewal.SolvedRate[0]; math.Abs(got-c.want) > 1e-6 {
				t.Errorf("%s, %s: solved %.8f, want %.8f", c.name, product, got, c.want)
			}
			base := s.Renewal.SolvedBase[0]
			budget, cost := s.OptionBudget[0]/base, s.Renewal.OptionCost[0]/base
			switch {
			case base <= 0:
				t.Errorf("%s, %s: base %v", c.name, product, base)
			case c.want == 0.01 && cost <= budget:
				t.Errorf("%s, %s: the guarantee binds, so the cost %v exceeds the budget %v", c.name, product, cost, budget)
			case c.want != 0.01 && math.Abs(cost-budget) > 1e-9:
				t.Errorf("%s, %s: cost %v, budget %v", c.name, product, cost, budget)
			}
		}
	}
	// The last row's solve before the guarantee.
	k := renewalKey{solve: assumptions.SolveCap, termMonths: 12, hasCap: true, par: 1, multiplier: 1, budget: 0.002, riskFree: 0.0375, volatility: 0.17}
	if rt, err := k.solveTerm(FlatVolatility(0.17)); err != nil || math.Abs(rt.Rate-0.003787) > 1e-6 {
		t.Errorf("unguaranteed solve %v, %v: want 0.378700%%", rt.Rate, err)
	}
}

// The term in progress at the projection start keeps the record's current
// rate (else the schedule) and is not solved; the next is. A term starting
// at the projection start is solved unless the record gives a current
// rate.
func TestRenewalTermInProgress(t *testing.T) {
	strategy := renewalStrategy("cap", "cap_by_policy_year: [0.05]\noption_budget_pct_by_policy_year: [0.035]", "solve: cap"+benchmarkRenewal)
	current := 0.09
	for _, product := range []string{"fia", "iul"} {
		b := renewalBasis(t, product, 1, strategy)
		mid := projectRenewal(t, product, b, renewalPoint(product, 18, &current), 24) // 6 months into its term
		for m, x := range mid.Renewal.SolvedRate {
			if want := map[bool]float64{true: 0.07840269}[m == 6 || m == 18]; math.Abs(x-want) > 1e-6 {
				t.Errorf("%s mid-term: month %d solved %v, want %v", product, m, x, want)
			}
		}
		if got, want := mid.CreditedRate[5], math.Min(current, math.Max(0, mid.TermReturn[5])); !near(got, want, 1e-12) {
			t.Errorf("%s: the term in progress credits %v, not %v on its current cap %v", product, got, want, current)
		}
		at := projectRenewal(t, product, b, renewalPoint(product, 12, &current), 24) // a term starting now, with a current rate
		if at.Renewal.SolvedRate[0] != 0 || at.OptionBudget[0] == 0 || math.Abs(at.Renewal.SolvedRate[12]-0.07840269) > 1e-6 {
			t.Errorf("%s at an anniversary with a current rate: solved %v then %v, budget %v", product, at.Renewal.SolvedRate[0], at.Renewal.SolvedRate[12], at.OptionBudget[0])
		}
		none := projectRenewal(t, product, b, renewalPoint(product, 12, nil), 24)
		if math.Abs(none.Renewal.SolvedRate[0]-0.07840269) > 1e-6 {
			t.Errorf("%s at an anniversary without one: solved %v", product, none.Renewal.SolvedRate[0])
		}
	}
}

// The budget sources against hand-computed budgets on scenario 2 (every
// tenor 5% to month 11, 7% from month 12), and a fixed strategy's earned
// rate less a target spread.
func TestRenewalBudgetSources(t *testing.T) {
	const parts = "cap_by_policy_year: [0.05]"
	pricing := "\nguaranteed: 0\npricing: {volatility: 0.17, risk_free: {tenor: 5y}}"
	for _, c := range []struct {
		name, parts, budget string
		want0, want12       float64
	}{
		{"specified", parts + "\noption_budget_pct_by_policy_year: [0.035, 0.03]", "budget: specified", 0.035, 0.03},
		{"rate", parts, "budget: {rate: {tenor: 5y, scalar: 1, spread: -0.01}}", 0.04, 0.06},
		{"earned rate", parts, "budget: {earned_rate: {tenor: 5y, spread: 0.0125}, target_spread: 0.0225}", 0.04, 0.06},
		{"floored", parts, "budget: {rate: {tenor: 5y, scalar: 1, spread: -0.06}}", 0, 0.01},
	} {
		for _, product := range []string{"fia", "iul"} {
			fixed := "    - name: EARNED\n      method: fixed\n      declared_rate_by_policy_year: {earned_rate: {tenor: 5y, spread: 0.01}, target_spread: 0.02}\n      floor: 0.035\n"
			b := renewalBasis(t, product, 2, renewalStrategy("cap", c.parts, "solve: cap\n"+c.budget+pricing)+fixed)
			mp := renewalPoint(product, 0, nil)
			mp.FIA.Strategies, mp.FIA.Values, mp.FIA.PremiumAllocation = []string{"RENEW", "EARNED"}, []float64{0, 0}, []float64{0.5, 0.5}
			r, err := Project(mp, b, renewalConfig(map[string]string{"fia": ProductFIA, "iul": ProductIUL}[product], 24))
			if err != nil {
				t.Fatal(err)
			}
			s, e := &r.Flows.FIA.Strategies[0], &r.Flows.FIA.Strategies[1]
			for _, m := range []struct {
				t    int
				want float64
			}{{0, c.want0}, {12, c.want12}} {
				if got := s.OptionBudget[m.t] / s.Renewal.SolvedBase[m.t]; math.Abs(got-m.want) > 1e-12 {
					t.Errorf("%s, %s: month %d budget %v, want %v", c.name, product, m.t, got, m.want)
				}
			}
			// The declared rate: 5% + 1% − 2% = 4%, then 7% + 1% − 2% = 6%;
			// floored at 3.5% neither time.
			if !near(e.CreditedRate[0], 0.04, 1e-12) || !near(e.CreditedRate[12], 0.06, 1e-12) {
				t.Errorf("%s: earned declared rate %v then %v, want 0.04 then 0.06", product, e.CreditedRate[0], e.CreditedRate[12])
			}
		}
	}
}

// Rising rates (scenario 2): caps rise under an earned-rate budget, and the
// participation rate falls under a fixed one, as the risk-free rate rises.
func TestRenewalRisingRates(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		caps := renewalBasis(t, product, 2, renewalStrategy("cap", "cap_by_policy_year: [0.05]",
			"solve: cap\nguaranteed: 0.01\nbudget: {earned_rate: {tenor: 5y}, target_spread: 0.01}\npricing: {volatility: 0.17, risk_free: {tenor: 5y}}"))
		s := projectRenewal(t, product, caps, renewalPoint(product, 0, nil), 36)
		if a, b := s.Renewal.SolvedRate[0], s.Renewal.SolvedRate[12]; !(b > a) || math.Abs(a-0.08727704) > 1e-6 || math.Abs(b-0.13573630) > 1e-6 {
			t.Errorf("%s: caps %v then %v, want rising 0.08727704 then 0.13573630", product, a, b)
		}
		par := renewalBasis(t, product, 2, renewalStrategy("participation", "participation: 0.5\noption_budget_pct_by_policy_year: [0.035]",
			"solve: participation\nguaranteed: 0\nbudget: specified\npricing: {volatility: 0.17, risk_free: {tenor: 5y}}"))
		s = projectRenewal(t, product, par, renewalPoint(product, 0, nil), 36)
		if a, b := s.Renewal.SolvedRate[0], s.Renewal.SolvedRate[12]; !(b < a) || math.Abs(a-0.37783524) > 1e-6 || math.Abs(b-0.33868687) > 1e-6 {
			t.Errorf("%s: participation %v then %v, want falling 0.37783524 then 0.33868687", product, a, b)
		}
	}
}

// Policies sharing a solve read it from the cache: the same results as
// solving afresh.
func TestRenewalCache(t *testing.T) {
	b := renewalBasis(t, "fia", 2, renewalStrategy("cap", "cap_by_policy_year: [0.05]",
		"solve: cap\nguaranteed: 0.01\nlimit: 0.20\nbudget: {earned_rate: {tenor: 5y}, target_spread: 0.01}\npricing: {volatility: 0.17, risk_free: {tenor: 5y}}"))
	e, err := NewEngine(b, renewalConfig(ProductFIA, 36))
	if err != nil {
		t.Fatal(err)
	}
	project := func(e *Engine) *FIAStrategyFlows {
		t.Helper()
		cf := e.NewCashFlows()
		if _, err := e.ProjectInto(renewalPoint("fia", 0, nil), cf); err != nil {
			t.Fatal(err)
		}
		return &cf.FIA.clone().Strategies[0]
	}
	cold := project(e)
	if len(e.renewal.cache) == 0 {
		t.Fatal("nothing cached")
	}
	warm := project(e)
	fresh, _ := NewEngine(b, renewalConfig(ProductFIA, 36))
	fresh.renewal.cache = map[renewalKey]renewalTerm{}
	for _, other := range []*FIAStrategyFlows{warm, project(fresh)} {
		for m := range cold.CreditedRate {
			if cold.CreditedRate[m] != other.CreditedRate[m] || cold.Renewal.SolvedRate[m] != other.Renewal.SolvedRate[m] || cold.Renewal.OptionCost[m] != other.Renewal.OptionCost[m] {
				t.Fatalf("month %d: %v %v %v, then %v %v %v", m, cold.CreditedRate[m], cold.Renewal.SolvedRate[m], cold.Renewal.OptionCost[m],
					other.CreditedRate[m], other.Renewal.SolvedRate[m], other.Renewal.OptionCost[m])
			}
		}
	}
}

// The volatility hook replaces the flat volatility: a surface at 17% is the
// flat solve, and another level another cap.
type testSurface float64

func (s testSurface) Vol(_ string, _, strike float64, _ int) float64 { return float64(s) }

func TestRenewalVolatilityHook(t *testing.T) {
	b := renewalBasis(t, "fia", 1, renewalStrategy("cap", "cap_by_policy_year: [0.05]\noption_budget_pct_by_policy_year: [0.035]", "solve: cap"+benchmarkRenewal))
	solve := func(v VolatilitySource) float64 {
		e, err := NewEngine(b, renewalConfig(ProductFIA, 12))
		if err != nil {
			t.Fatal(err)
		}
		e.SetVolatility(v)
		cf := e.NewCashFlows()
		if _, err := e.ProjectInto(renewalPoint("fia", 0, nil), cf); err != nil {
			t.Fatal(err)
		}
		return cf.FIA.Strategies[0].Renewal.SolvedRate[0]
	}
	if flat, same, high := solve(nil), solve(testSurface(0.17)), solve(testSurface(0.25)); flat != same || high == flat {
		t.Errorf("flat %v, surface at 17%% %v, at 25%% %v", flat, same, high)
	}
}

// The monthly average's moment-matching price is within 2% of Monte Carlo,
// at and around the money, on 1- and 2-year terms.
func TestMonthlyAverageAgainstMonteCarlo(t *testing.T) {
	const paths = 200000
	rng := rand.New(rand.NewPCG(1, 2))
	for _, months := range []int{12, 24} {
		p := optionPricer{vol: FlatVolatility(0.17), years: float64(months) / 12, r: math.Log1p(0.0375), months: months}
		strikes := []float64{0.95, 1.0, 1.05, 1.08, 1.15}
		sums := make([]float64, len(strikes))
		dt, sd := 1.0/12, 0.17*math.Sqrt(1.0/12)
		for range paths {
			ln, total := 0.0, 0.0
			for range months {
				ln += (p.r-0.17*0.17/2)*dt + sd*rng.NormFloat64()
				total += math.Exp(ln)
			}
			avg := total / float64(months)
			for j, k := range strikes {
				sums[j] += math.Max(avg-k, 0)
			}
		}
		for j, k := range strikes {
			mc := sums[j] / paths * math.Exp(-p.r*p.years)
			got, err := p.call(k)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got/mc-1) > 0.02 {
				t.Errorf("%d months, strike %v: moment matching %v, Monte Carlo %v", months, k, got, mc)
			}
		}
	}
}

// The cost of an averaged term's credit is a cheaper call spread than point
// to point, so its solved cap is higher.
func TestRenewalMonthlyAverage(t *testing.T) {
	ptp := renewalKey{solve: assumptions.SolveCap, termMonths: 12, hasCap: true, par: 1, multiplier: 1, budget: 0.035, riskFree: 0.0375, volatility: 0.17}
	avg := ptp
	avg.averaged = true
	a, err := ptp.solveTerm(FlatVolatility(0.17))
	b, err2 := avg.solveTerm(FlatVolatility(0.17))
	if err != nil || err2 != nil || !(b.Rate > a.Rate) || math.Abs(b.Cost-0.035) > 1e-9 {
		t.Errorf("point to point %v, averaged %v (cost %v): %v %v", a.Rate, b.Rate, b.Cost, err, err2)
	}
}

// The guarantee, the limit and the no-cap case.
func TestRenewalBounds(t *testing.T) {
	base := renewalKey{termMonths: 12, par: 1, multiplier: 1, budget: 0.035, riskFree: 0.0375, volatility: 0.17}
	for _, c := range []struct {
		name   string
		k      func(renewalKey) renewalKey
		rate   float64
		hasCap bool
	}{
		{"cap at its limit", func(k renewalKey) renewalKey {
			k.solve, k.hasCap, k.limit, k.hasLimit = assumptions.SolveCap, true, 0.06, true
			return k
		}, 0.06, true},
		{"no cap: the budget buys the uncapped call", func(k renewalKey) renewalKey {
			k.solve, k.hasCap, k.budget = assumptions.SolveCap, true, 0.20
			return k
		}, 0, false},
		{"no cap: its limit", func(k renewalKey) renewalKey {
			k.solve, k.hasCap, k.budget, k.limit, k.hasLimit = assumptions.SolveCap, true, 0.20, 0.25, true
			return k
		}, 0.25, true},
		{"spread at its limit", func(k renewalKey) renewalKey {
			k.solve, k.guaranteed, k.limit, k.hasLimit = assumptions.SolveSpread, 0.5, 0.15, true
			return k
		}, 0.15, false},
		{"spread at its guarantee", func(k renewalKey) renewalKey {
			k.solve, k.guaranteed = assumptions.SolveSpread, 0.10
			return k
		}, 0.10, false},
		{"participation at its limit", func(k renewalKey) renewalKey {
			k.solve, k.limit, k.hasLimit = assumptions.SolveParticipation, 0.30, true
			return k
		}, 0.30, false},
	} {
		rt, err := c.k(base).solveTerm(FlatVolatility(0.17))
		if err != nil || rt.Rate != c.rate || rt.HasCap != c.hasCap {
			t.Errorf("%s: rate %v, cap %v (%v)", c.name, rt.Rate, rt.HasCap, err)
		}
	}
	k := base
	k.solve, k.hasCap, k.cp, k.budget = assumptions.SolveParticipation, true, 0.12, 0.10
	if _, err := k.solveTerm(FlatVolatility(0.17)); err == nil || !strings.Contains(err.Error(), "give renewal.limit") {
		t.Errorf("a budget no participation rate reaches: %v", err)
	}
}

// A concrete flat volatility avoids boxing for repeated statutory option
// calls, while preserving every bit of the existing surface-based pricer.
func TestFlatPricerMatchesVolatilitySource(t *testing.T) {
	for _, vol := range []float64{0, .2, 1} {
		for _, years := range []float64{.5, 1, 3} {
			for _, months := range []int{0, 12} {
				for _, strike := range []float64{0, .8, 1, 1.2, 2} {
					source := optionPricer{vol: FlatVolatility(vol), years: years, r: math.Log1p(.04), q: .01, months: months}
					flat := source
					flat.vol = nil
					flat.flatSigma = vol
					a, err := source.call(strike)
					if err != nil {
						t.Fatal(err)
					}
					b, err := flat.call(strike)
					if err != nil {
						t.Fatal(err)
					}
					if a != b {
						t.Fatalf("flat volatility moved bits: %v, %v", a, b)
					}
				}
			}
		}
	}
}
