package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A pricing dividend yield is annual effective: its continuous yield is
// ln(1 + d), as in the renewal pricer. At r 4%, d 2%, σ 15%, one year, at
// the money, IndexCreditOption.Value is the Black–Scholes call typed here,
// and the renewal pricer's cost of the same call.
func TestIndexCreditOptionDividendYieldAnnualEffective(t *testing.T) {
	for _, d := range []float64{0.02, 0} {
		o := IndexCreditOption{Years: 1, Spot: 1, RiskFree: 0.04, DividendYield: d, Volatility: 0.15, Participation: 1, Multiplier: 1}
		r, q, sd := math.Log(1.04), math.Log(1+d), 0.15
		d1 := (r - q + sd*sd/2) / sd
		n := func(x float64) float64 { return 0.5 * math.Erfc(-x/math.Sqrt2) }
		want := math.Exp(-q)*n(d1) - math.Exp(-r)*n(d1-sd)
		got := o.Value()
		if math.Abs(got-want) > 1e-12 {
			t.Fatalf("d %v: IndexCreditOption.Value %.12f, Black–Scholes with q = ln(1 + d) %.12f", d, got, want)
		}
		k := renewalKey{solve: assumptions.SolveParticipation, termMonths: 12, par: 1, multiplier: 1, budget: want, riskFree: 0.04, dividendYield: d, volatility: 0.15}
		rt, err := k.solveTerm(FlatVolatility(0.15))
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(rt.Participation-1) > 1e-8 {
			t.Fatalf("d %v: the renewal pricer buys participation %.10f with the call's price, not 1", d, rt.Participation)
		}
	}
}
