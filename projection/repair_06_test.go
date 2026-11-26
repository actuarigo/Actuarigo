package projection

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestRepair06ResolvedPricingDomain(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, rate := range []float64{-1.1, -1, math.NaN(), math.Inf(1)} {
			t.Run(fmt.Sprintf("%s/%v", product, rate), func(t *testing.T) {
				b := renewalBasis(t, product, 1, renewalStrategy("cap", "cap_by_policy_year: [0.05]\noption_budget_pct_by_policy_year: [0.035]", "solve: cap"+benchmarkRenewal))
				// Resolve a scenario tenor, then shift it to the invalid annual rate.
				var strategies []assumptions.FIAStrategy
				if product == "fia" {
					strategies = b.FixedIndexedAnnuity.Strategies
				} else {
					strategies = b.IndexedUniversalLife.Indexed.Strategies
				}
				src := strategies[0].Renewal.RiskFree.Values()[0]
				src.Tenor, src.Scalar, src.Spread = "5y", 0, rate
				strategies[0].Renewal.RiskFree = assumptions.Flat(src)
				_, err := Project(renewalPoint(product, 0, nil), b, renewalConfig(map[string]string{"fia": ProductFIA, "iul": ProductIUL}[product], 12))
				if err == nil || !strings.Contains(err.Error(), "pricing.risk_free") || !strings.Contains(err.Error(), "greater than -1") {
					t.Fatalf("error=%v; want pricing-rate domain error", err)
				}
			})
		}
	}
}

func TestRepair06FiniteSolve(t *testing.T) {
	base := renewalKey{solve: assumptions.SolveCap, termMonths: 12, hasCap: true, par: 1, multiplier: 1, budget: 0.00001, riskFree: 0.0375}
	for _, rate := range []float64{math.Nextafter(-1, 0), -0.5, -0.01, 0, 0.0375} {
		k := base
		k.riskFree = rate
		rt, err := k.solveTerm(FlatVolatility(0.17))
		if err != nil || math.IsNaN(rt.Cost) || math.IsInf(rt.Cost, 0) || math.IsNaN(rt.Rate) || math.IsInf(rt.Rate, 0) {
			t.Fatalf("rate %v: %+v, %v", rate, rt, err)
		}
		// An uncapped credit may cost less than the budget at very negative rates.
		if rt.HasCap && math.Abs(rt.Cost-k.budget) > renewalTolerance {
			t.Errorf("rate %v: cost %v, budget %v", rate, rt.Cost, k.budget)
		}
	}
	for _, solve := range []assumptions.FIASolve{assumptions.SolveCap, assumptions.SolveParticipation, assumptions.SolveSpread} {
		for _, vol := range []float64{math.NaN(), math.Inf(1), 1e200} {
			k := base
			k.solve = solve
			k.averaged = true
			k.guaranteed = 0.5
			if rt, err := k.solveTerm(FlatVolatility(vol)); err == nil {
				t.Errorf("%s volatility %v: successful nonfinite objective/result %+v", solve, vol, rt)
			}
		}
	}
}

// A finite pricing input can still overflow an objective; a solver must not
// turn it into a contractual parameter. Bisection also guards API objectives.
func TestRepair06NonfiniteObjective(t *testing.T) {
	k := renewalKey{solve: assumptions.SolveCap, termMonths: 12, hasCap: true, par: 2, multiplier: math.MaxFloat64, budget: 0.035, riskFree: 0.0375, guaranteed: 10}
	if rt, err := k.solveTerm(FlatVolatility(0.17)); err == nil {
		t.Fatalf("overflow objective succeeded: %+v", rt)
	}
	for _, value := range []float64{math.NaN(), math.Inf(1)} {
		if x, err := bisect(func(float64) (float64, error) { return value, nil }, 0, 1, 0.5, true); err == nil {
			t.Errorf("objective %v returned successful parameter %v", value, x)
		}
	}
}

// A spread guarantee is its contractual maximum even when it is negative.
// An implicit zero lower bound cannot override that maximum when the budget
// buys more than the guaranteed payoff. Explicit compatible limits still bind.
func TestRepair06NegativeSpreadGuarantee(t *testing.T) {
	for _, hasCap := range []bool{false, true} {
		for _, hasLimit := range []bool{false, true} {
			k := renewalKey{solve: assumptions.SolveSpread, termMonths: 12, hasCap: hasCap, cp: 0.12, par: 0.7, multiplier: 1, budget: 1, riskFree: 0.0375, guaranteed: -0.02, hasLimit: hasLimit, limit: -0.03}
			rt, err := k.solveTerm(FlatVolatility(0.17))
			if err != nil {
				t.Fatal(err)
			}
			want := -0.02
			if hasLimit {
				want = -0.03
			}
			if rt.Spread != want || rt.Spread > k.guaranteed {
				t.Fatalf("cap%v limit%v: contractual spread%v, want%v and at most guarantee%v", hasCap, hasLimit, rt.Spread, want, k.guaranteed)
			}
			// Independent European call spread, index initially one, no dividends.
			r, sigma := math.Log1p(k.riskFree), 0.17
			call := func(strike float64) float64 {
				d1 := (r - math.Log(strike) + sigma*sigma/2) / sigma
				cdf := func(x float64) float64 { return 0.5 * math.Erfc(-x/math.Sqrt2) }
				return cdf(d1) - strike*math.Exp(-r)*cdf(d1-sigma)
			}
			cost := k.par * call(1+want/k.par)
			if hasCap {
				cost -= k.par * call(1+(want+k.cp)/k.par)
			}
			if math.Abs(rt.Cost-cost) > 1e-12 {
				t.Fatalf("guaranteed optioncost%v, independent%v", rt.Cost, cost)
			}
			if hasCap && !hasLimit && math.Abs(rt.Cost-0.04947447210) > 1e-10 {
				t.Fatalf("negative-guarantee controlcost%v", rt.Cost)
			}
		}
	}
}
