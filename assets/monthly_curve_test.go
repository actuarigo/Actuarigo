package assets

import (
	"math"
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

func TestMonthlyPricingMatchesCurve(t *testing.T) {
	for _, def := range []scenarios.RateDefinition{
		{Type: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual},
		{Type: scenarios.RateSpot, Compounding: scenarios.CompoundContinuous},
		{Type: scenarios.RateSpot, Compounding: scenarios.CompoundSemiannual},
		{Type: scenarios.RatePar, Compounding: scenarios.CompoundSemiannual},
	} {
		rates := parRates(2, 3)
		rates.Rates = def
		rates.Scenarios[0].Rates[1] = []float64{-.01, .005, .025}
		for scenario := 1; scenario <= 2; scenario++ {
			ref := mustCurve(newScenarioCurve(*rates, scenario))
			cv := pricingCurve(ref, false)
			for _, m := range []int{0, 1, 2, 3, 9, 1, 12} {
				check := func(what string, got, want float64) {
					t.Helper()
					if math.Float64bits(got) != math.Float64bits(want) {
						t.Fatalf("%v scenario %d month %d %s: %.17g, want %.17g", def, scenario, m, what, got, want)
					}
				}
				for _, term := range []int{-1, 0, 1, 11, 12, 13, 59, 60, 61, 239, 240, 241, 1200, 2000} {
					check("spot", cv.Rate(m, term), ref.Rate(m, term))
				}
				for _, start := range []int{0, 5, 240, 241, 1199} {
					for _, length := range []int{3, 6, 6, 3} {
						check("forward", forward(cv, m, start, length), forward(ref, m, start, length))
					}
				}
				for _, floating := range []bool{false, true} {
					// Short first and last periods, with the index extending beyond maturity.
					b := Bond{Frequency: 2, Floating: floating, IndexMonths: 12, Spread: .007,
						couponMonths: []int{3, 9, 15, 17}, periodRates: []float64{.04, .05, .03, .02},
						call: &callTerms{}, callPrices: []float64{1, 1, 1, 0}}
					h := Holding{Bond: &b, Par: 1000, AccruedInterest: 5}
					for _, scheduled := range []bool{false, true} {
						if scheduled {
							b.sch = &schedule{sched: make([]float64, 17)}
							b.sch.sched[6], b.sch.sched[16] = .25, 1
						}
						for _, spread := range []float64{-.02, .015, .2, -2} {
							check("dirty", h.value(m, spread, cv), h.value(m, spread, ref))
						}
						if m == 3 {
							h.next = 1
							got, p := parCall(m, cv, &h)
							want, q := parCall(m, ref, &h)
							if got != want || p != q {
								t.Fatal("call changed")
							}
						}
						analyze := func(c Curve) Analytics { return Analyze(m, c, curveTenors(c), DefaultBump, h.stream(m, c)) }
						if !reflect.DeepEqual(analyze(cv), analyze(ref)) {
							t.Fatalf("duration changed for %v, month %d, floating %t, scheduled %t", def, m, floating, scheduled)
						}
					}
				}
			}
		}
	}
}

// On a miss, only the terms actually read (including both ends of a
// forward) should be filled. A new projection starts empty on the same data.
func TestMonthlyCurveOnDemand(t *testing.T) {
	ref := definedCurve([]int{3, 12, 60}, []float64{.03, .04, .05}, scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual})
	cv := pricingCurve(ref, false).(*monthlyCurve)
	if cv.spots != nil {
		t.Fatal("allocated before a price")
	}
	if forward(cv, 4, 7, 6) != forward(ref, 4, 7, 6) {
		t.Fatal("forward changed")
	}
	for k, s := range cv.spots {
		if (s.month == 4) != (k == 7 || k == 13) {
			t.Fatalf("unexpected load at %d", k)
		}
	}
	if n := testing.AllocsPerRun(100, func() { _ = forward(cv, 4, 7, 6) }); n != 0 {
		t.Fatalf("warm forward allocated %v", n)
	}
	if pricingCurve(ref, false).(*monthlyCurve).spots != nil {
		t.Fatal("shared table")
	}
}

func TestMonthlyCurveWorkers(t *testing.T) {
	solve := func(workers int) SetResult {
		cfgs, opts := scenarioSet(t, 4, 12, 60, tradingStrategy+noBorrowing)
		for _, c := range cfgs {
			c.InterestRates.Rates = scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundContinuous}
			if err := c.calibrate(); err != nil {
				t.Fatal(err)
			}
		}
		result, err := SolveRun{Workers: workers}.SolveSet(cfgs, opts, RunOffSet{})
		if err != nil {
			t.Fatal(err)
		}
		if !result.Settled {
			t.Fatal(result.Reason)
		}
		return result
	}
	if !reflect.DeepEqual(solve(1), solve(4)) {
		t.Fatal("scenario results differ at one and four workers")
	}
}
