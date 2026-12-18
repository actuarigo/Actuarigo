package reserves

import (
	"cmp"
	"math"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestIndexCreditIntegrationMoments(t *testing.T) {
	cap, trigger := .08, .06
	cases := []projection.IndexCreditOption{
		{Years: 1, Spot: 1.03, RiskFree: .04, Volatility: .2, Participation: 1, Cap: &cap, Multiplier: 1},
		{Years: 2, Spot: 1, RiskFree: .04, DividendYield: .02, Volatility: .15, Participation: 1, Cap: &cap, Multiplier: 1},
		{Years: 2, Spot: .8, RiskFree: .02, Volatility: .7, Participation: .5, Spread: .01, Multiplier: 1.2, SpreadFirst: true},
		{Years: .5, Spot: 1.1, RiskFree: .04, Volatility: .2, Trigger: &trigger, TriggerLevel: 0, Multiplier: 1},
		{Years: 1, Spot: 1, RiskFree: 0, Volatility: 0, Trigger: &trigger, TriggerLevel: 0, Multiplier: 1},
		{Years: 1, Spot: 1, RiskFree: .04, Volatility: .2, Participation: 0, Floor: -.01, Multiplier: 1},
	}
	for _, o := range cases {
		mean, mass := 0.0, 0.0
		for _, c := range ag35CreditOutcomes(o, 32) {
			if c.Probability < 0 || math.IsNaN(c.Credit) || math.IsInf(c.Credit, 0) {
				t.Fatalf("invalid integration cell: %v", c)
			}
			mass += c.Probability
			mean += c.Probability * c.Credit
		}
		want := o.Value() * math.Pow(1+o.RiskFree, o.Years)
		if math.Abs(mass-1) > 1e-12 || math.Abs(mean-want) > 1e-12 {
			t.Fatalf("mass %v, credit mean %v, expected %v", mass, mean, want)
		}
		if o.Floor >= 0 && math.Abs(o.CallValue(0)-o.Value()) > 1e-12 {
			t.Fatal("nonnegative credit call at zero differs from its value")
		}
	}
}

// Check the merged Cartesian product independently, including distinct
// probabilities at tied depleted values and unordered credit cells.
func TestAG35OrderedMerge(t *testing.T) {
	for _, cost := range []struct{ before, after float64 }{{0, 0}, {10, 20}, {1000, 1000}} {
		d := newAG35Distribution(0, 64, 8)
		d.points = []ag35Point{{0, .1}, {5, .2}, {50, .3}, {100, .4}}
		tr := ag35Transition{outcomes: []ag35CreditOutcome{{.08, .2}, {0, .1}, {.04, .3}, {.1, 0}, {-.01, .4}}}
		var want []ag35Point
		for _, p := range d.points {
			for _, c := range tr.outcomes {
				if c.Probability > 0 {
					want = append(want, ag35Point{max(max(p.value-cost.before, 0)*(1+c.Credit)-cost.after, 0), p.probability * c.Probability})
				}
			}
		}
		slices.SortStableFunc(want, func(a, b ag35Point) int { return cmp.Compare(a.value, b.value) })
		d.step(&tr, cost.before, cost.after)
		if !slices.Equal(want, d.work) {
			t.Fatalf("cost %+v: merge differs from sorted Cartesian product", cost)
		}
	}
}

// The AG 35 outcomes' forward reads the dividend yield as annual effective:
// at no volatility the one outcome is the credit at S × ((1 + r) / (1 + d))^T,
// here 1 × (1.04 / 1.02)^2 − 1 = 0.0396001538 (typed by hand).
func TestAG35ForwardDividendYieldAnnualEffective(t *testing.T) {
	o := projection.IndexCreditOption{Years: 2, Spot: 1, RiskFree: .04, DividendYield: .02, Participation: 1, Multiplier: 1}
	out := ag35CreditOutcomes(o, 32)
	if len(out) != 1 || out[0].Probability != 1 || math.Abs(out[0].Credit-0.0396001538) > 1e-10 {
		t.Fatalf("outcomes %v, want the one credit 0.0396001538", out)
	}
}
