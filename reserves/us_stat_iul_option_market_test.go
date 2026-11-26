package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestIULNamedOptionMarketClosedForm(t *testing.T) {
	ptr := func(x float64) *float64 { return &x }
	band := &usStatBandSpec{AG35Pricing: &ag35PricingSpec{RiskFree: ptr(0.035)}}
	indices := map[string]ag36IndexPricingSpec{
		"Broad market":  {Volatility: ptr(0.18), DividendYield: ptr(0.01)},
		"Growth market": {Volatility: ptr(0.28), DividendYield: ptr(0.02)},
		"Blank market":  {DividendYield: ptr(0.03)},
	}
	key := func(s string) string { return s }
	_, markets, err := ag36Markets(key, "", band, indices)
	if err != nil {
		t.Fatal(err)
	}
	v := &iulValuation{n: 1, vi: 0.04}
	for _, c := range []struct {
		index          string
		dy, volatility float64
	}{
		{"Broad market", 0.01, 0.18},
		{"Growth market", 0.02, 0.28},
		{"Blank market", 0, 0},
	} {
		strat := &iulStrategy{
			s: &assumptions.PolicyFIAStrategy{FIAStrategy: &assumptions.FIAStrategy{
				Method: assumptions.FIAParticipation, TermMonths: 12, IndexName: c.index,
			}},
			market: markets[c.index],
			future: []float64{math.NaN()},
		}
		want := 0.0
		if c.volatility > 0 {
			want = bsCall(1, 1, 0.035, c.dy, c.volatility) * 1.04
		}
		got := v.optionCost(strat, 0, 12, 0, nil)
		if math.Abs(got-want) > 1e-12 {
			t.Errorf("%s option cost %.10f, closed form %.10f", c.index, got, want)
		}
		t.Logf("%s: option cost %.10f", c.index, got)
	}

	// A blank volatility override continues to use the band's legacy value.
	band.AG35Pricing.Volatility = ptr(0.15)
	band.AG35Pricing.DividendYield = ptr(0.01)
	flat, markets, err := ag36Markets(key, "", band, indices)
	if err != nil {
		t.Fatal(err)
	}
	if flat.volatility != 0.15 || markets["Blank market"].volatility != 0.15 || markets["Blank market"].dividendYield != 0.03 {
		t.Fatalf("blank override failed to inherit volatility: flat %+v, override %+v", flat, markets["Blank market"])
	}
	band.AG35Pricing.RiskFree = nil
	for _, overrides := range []map[string]ag36IndexPricingSpec{indices, nil} {
		flat, markets, err := ag36Markets(key, "", band, overrides)
		if flat != nil || len(markets) != 0 || err != nil {
			t.Errorf("blank shared rate: flat %+v, markets %+v, error %v", flat, markets, err)
		}
	}
}
