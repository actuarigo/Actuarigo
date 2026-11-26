package projection

import (
	"math"
	"strings"
	"testing"
)

// Price each selected order against a direct Black-Scholes call spread,
// then check a deterministic 6% payoff independently of the credit formula.
func TestRepair07SpreadOrderPricingAndCredit(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, solve := range []string{"participation", "spread"} {
			for _, first := range []bool{false, true} {
				order := "after_participation"
				if first {
					order = "before_participation"
				}
				parts := "participation: 1\ncap_by_policy_year: [0.12]\nspread: 0.02\nspread_applies: " + order + "\noption_budget_pct_by_policy_year: [0.035]"
				renewal := "solve: participation" + benchmarkRenewal
				if solve == "spread" {
					parts = strings.Replace(parts, "participation: 1", "participation: 0.7", 1)
					renewal = "solve: spread\nguaranteed: 0.5\nbudget: specified\npricing: {volatility: 0.17, risk_free: {rate: 0.0375}}"
				}
				strategy := renewalStrategy(solve, parts, renewal)
				strategy = strings.Replace(strategy, "index: SP500", "index: {fixed_growth: 0.06}", 1)
				b := renewalBasis(t, product, 1, strategy)
				s := projectRenewal(t, product, b, renewalPoint(product, 0, nil), 12)
				par, spread := s.Renewal.SolvedRate[0], 0.02
				if solve == "spread" {
					par, spread = 0.7, s.Renewal.SolvedRate[0]
				}
				if solve == "participation" && par == 1 {
					t.Fatal("participation did not change from scheduled unit rate")
				}
				want := par*0.06 - spread
				if first {
					want = par * (0.06 - spread)
				}
				want = math.Min(0.12, math.Max(0, want))
				if math.Abs(s.CreditedRate[11]-want) > 1e-12 {
					t.Fatalf("%s %s %s credit %.12g, want %.12g", product, solve, order, s.CreditedRate[11], want)
				}
				lower, upper := 1+spread/par, 1+(spread+0.12)/par
				if first {
					lower, upper = 1+spread, 1+spread+0.12/par
				}
				r, sigma := math.Log1p(0.0375), 0.17
				call := func(strike float64) float64 {
					d1 := (r - math.Log(strike) + sigma*sigma/2) / sigma
					return stdNormal(d1) - strike*math.Exp(-r)*stdNormal(d1-sigma)
				}
				cost := par * (call(lower) - call(upper))
				if math.Abs(cost-0.035) > renewalTolerance {
					t.Fatalf("%s %s %s independently priced cost%v, want0.035", product, solve, order, cost)
				}
				if solve == "participation" && !first && math.Abs(par-0.658346) > 1e-6 {
					t.Fatalf("reproduction participation%v, want0.658346", par)
				}
			}
		}
	}
}
