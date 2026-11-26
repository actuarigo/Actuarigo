package assets

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// cashRates is a one-scenario file at tenors 3m, 5y and 10y with rates of
// definition def, two months long.
func cashRates(rates []float64, def scenarios.RateDefinition) *scenarios.InterestRates {
	r := &scenarios.InterestRates{Rates: def, Scenarios: []scenarios.Scenario{{Number: 1, Rates: [][]float64{rates, rates}}}}
	for _, m := range []struct {
		l string
		n int
	}{{"3m", 3}, {"5y", 60}, {"10y", 120}} {
		r.Tenors = append(r.Tenors, scenarios.Tenor{Label: m.l, Months: m.n})
	}
	return r
}

func cashPath(t *testing.T, src scenarios.RateSource, r *scenarios.InterestRates) ([]float64, Curve) {
	t.Helper()
	cv := mustCurve(newScenarioCurve(*r, 1))
	path, err := monthlyRates(&src, r, cv, 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	return path, cv
}

// assets-02: a cash rate on a scenario tenor reads the file's rates block
// the way the asset curve does.
func TestAuditCashRateConverted(t *testing.T) {
	src := scenarios.RateSource{Tenor: "3m", Scalar: 1}

	// 4% continuous: e^0.04 − 1 = 4.0811% annual effective.
	cont := cashRates([]float64{0.04, 0.04, 0.04}, scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundContinuous})
	path, _ := cashPath(t, src, cont)
	want := math.Pow(math.Exp(0.04), 1.0/12) - 1
	for k, got := range path {
		if !near(got, want, 1e-15) {
			t.Fatalf("continuous 4%%, month %d: monthly %v, want %v (annual %.4f%%)", k, got, want, 100*(math.Exp(0.04)-1))
		}
	}
	// Scalar and spread apply to the converted rate.
	path, _ = cashPath(t, scenarios.RateSource{Tenor: "3m", Scalar: 0.5, Spread: 0.001}, cont)
	if want := math.Pow(1+0.5*(math.Exp(0.04)-1)+0.001, 1.0/12) - 1; !near(path[0], want, 1e-15) {
		t.Fatalf("scalar and spread: %v, want %v", path[0], want)
	}

	// A par-quoted file: cash and the curve agree at the cash tenor.
	par := cashRates([]float64{0.03, 0.04, 0.05}, scenarios.RateDefinition{Type: scenarios.RatePar, Compounding: scenarios.CompoundSemiannual})
	for k, tenor := range par.Tenors {
		path, cv := cashPath(t, scenarios.RateSource{Tenor: tenor.Label, Scalar: 1}, par)
		if want := math.Pow(1+cv.Rate(0, tenor.Months), 1.0/12) - 1; path[0] != want {
			t.Fatalf("par, %s: cash %v, curve %v", tenor.Label, path[0], want)
		}
		if quoted := math.Pow(1+par.Rate(1, 0, k), 1.0/12) - 1; path[0] == quoted {
			t.Fatalf("par, %s: cash reads the par yield as given", tenor.Label)
		}
	}

	// No rates block: the file as given, to the bit.
	plain := cashRates([]float64{0.03, 0.04, 0.05}, scenarios.RateDefinition{})
	path, _ = cashPath(t, scenarios.RateSource{Tenor: "5y", Scalar: 1.1, Spread: -0.0025}, plain)
	if want := math.Pow(1+1.1*0.04-0.0025, 1.0/12) - 1; path[0] != want {
		t.Fatalf("no rates block: %v, want %v", path[0], want)
	}
}

// reinvest-03: with the floor dropped (Options.NoCashFloor), the cap is
// maximum_pct × total assets; the company portfolio keeps the floor in it.
func TestAuditNoFloorCap(t *testing.T) {
	c := Cash{Minimum: 50000, MaximumPct: 0.02, HasMaximum: true}
	if lo, hi := c.bounds(1e6, false); lo != 50000 || hi != 50000 {
		t.Fatalf("floor kept: bounds %v, %v, want 50,000 and 50,000", lo, hi)
	}
	if lo, hi := c.bounds(1e6, true); lo != 0 || hi != 20000 {
		t.Fatalf("no floor: bounds %v, %v, want 0 and 20,000", lo, hi)
	}
	if lo, hi := (Cash{Minimum: 50000}).bounds(1e6, true); lo != 0 || !math.IsInf(hi, 1) {
		t.Fatalf("no floor, no maximum_pct: bounds %v, %v, want 0 and +Inf", lo, hi)
	}

	// Cash of 45,000 above a 20,000 cap invests 25,000.
	a := &NewMoney{Spec: &StrategySpec{Weights: []Weight{{Template: -1, Weight: 0.9}, {Template: 0, Weight: 0.1}}}}
	cfg := tradingFixture(t, "")
	cv := configCurve(cfg)
	x := &Context{Curve: cv, Spreads: cfg.Spreads, Templates: cfg.Templates, CashMinimum: 0, CashMaximum: 20000, BorrowingLimit: math.Inf(1)}
	buys := a.Reinvest(1, &State{Cash: 45000}, x)
	if len(buys) != 1 || !near(buys[0].Bond.Par, 25000, 1e-12) {
		t.Fatalf("no floor: bought %+v, want 25,000 par", buys)
	}
	// With the floor in the cap (50,000), the same cash is under it and
	// invests by weight: 10% of 45,000.
	x.CashMinimum, x.CashMaximum = 0, 50000
	if buys := a.Reinvest(1, &State{Cash: 45000}, x); len(buys) != 1 || !near(buys[0].Bond.Par, 4500, 1e-12) {
		t.Fatalf("floor in the cap: bought %+v, want 4,500 par", buys)
	}
}

// The stand-alone portfolio ends its first month at the cap, maximum_pct ×
// total assets, though the floor is above it.
func TestAuditNoFloorCapProjected(t *testing.T) {
	c := tradingFixture(t, "cash: {rate: 0.02, minimum: 100000, maximum_pct: 0.02}\n"+
		"strategy: {kind: invest_new_money, weights: {cash: 0.9, corp_a_10y: 0.1}, shortfall: sell_pro_rata}\n")
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 12, OpeningCash: 80000, NoCashFloor: true})
	if err != nil {
		t.Fatal(err)
	}
	if limit := 0.02 * totalBefore(r, 0); limit > 100000 || !near(r.Cash[0], limit, 1e-9) {
		t.Fatalf("month 1: cash %.2f, want the cap %.2f", r.Cash[0], limit)
	}
}
