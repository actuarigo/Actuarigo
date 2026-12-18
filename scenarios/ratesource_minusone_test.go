package scenarios

import (
	"strings"
	"testing"
)

// minusOneRates is one tenor (5y) on two scenarios: scenario 1 level at
// 0.25, scenario 2 at 0.25 for months 1 and 2, then -0.5 for six months
// and 0.25 after.
func minusOneRates() *InterestRates {
	s2 := [][]float64{{0.25}, {0.25}, {-0.5}, {-0.5}, {-0.5}, {-0.5}, {-0.5}, {-0.5}, {0.25}, {0.25}}
	return &InterestRates{Tenors: []Tenor{{Label: "5y", Months: 60}}, Scenarios: []Scenario{{Number: 1, Rates: [][]float64{{0.25}}}, {Number: 2, Rates: s2}}}
}

// IV1e: every rate PathInto builds from a scenario is checked; a rate at
// or below -1 is an error showing how it was built, its first month, and
// the count and first few of the scenario's other months. Just above -1
// is not an error (D9).
func TestPathIntoRefusesBuiltRateMinusOne(t *testing.T) {
	rates := minusOneRates()
	cases := []struct {
		spread   float64
		scenario int
		want     string
	}{
		{-1.25, 1, "scenario 1, month 1: the annual rate must be finite and greater than minus 100 percent: the 5y scenario rate 0.25 × scalar 1 + spread -1.25 = -1; so too in 9 more months of the scenario: month 2 (0.25 × 1 + -1.25 = -1), month 3 (0.25 × 1 + -1.25 = -1), month 4 (0.25 × 1 + -1.25 = -1), and 6 more"},
		{-1, 2, "scenario 2, month 3: the annual rate must be finite and greater than minus 100 percent: the 5y scenario rate -0.5 × scalar 1 + spread -1 = -1.5; so too in 5 more months of the scenario: month 4 (-0.5 × 1 + -1 = -1.5), month 5 (-0.5 × 1 + -1 = -1.5), month 6 (-0.5 × 1 + -1 = -1.5), and 2 more"},
		{-0.5, 2, "scenario 2, month 3: the annual rate must be finite and greater than minus 100 percent: the 5y scenario rate -0.5 × scalar 1 + spread -0.5 = -1; so too in 5 more months"},
	}
	for _, c := range cases {
		s := RateSource{Tenor: "5y", Scalar: 1, Spread: c.spread}
		if _, err := s.Path(rates, c.scenario, 10); err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("spread %v, scenario %d: err = %v, want %q", c.spread, c.scenario, err, c.want)
		}
	}
	// One month: no list.
	s := RateSource{Tenor: "5y", Scalar: 1, Spread: -0.5}
	if _, err := s.Path(rates, 2, 3); err == nil || err.Error() != "scenario 2, month 3: the annual rate must be finite and greater than minus 100 percent: the 5y scenario rate -0.5 × scalar 1 + spread -0.5 = -1" {
		t.Errorf("one month: %v", err)
	}
	// Just above -1 runs, and scenario 1 with the spread that fails scenario 2.
	for _, c := range []struct {
		spread   float64
		scenario int
	}{{-0.4999, 2}, {-1.2499, 1}, {-0.5, 1}} {
		if _, err := (RateSource{Tenor: "5y", Scalar: 1, Spread: c.spread}).Path(rates, c.scenario, 10); err != nil {
			t.Errorf("spread %v, scenario %d: %v", c.spread, c.scenario, err)
		}
	}
	// A specified rate is checked as Validate checks it.
	if _, err := (RateSource{Rate: -1}).Path(nil, 1, 3); err == nil || err.Error() != "scenario 1, month 1 and every month after: rate = -1 must be greater than -1" {
		t.Errorf("specified -1: %v", err)
	}
	if _, err := (RateSource{Rate: -1}).Path(nil, 0, 3); err == nil || err.Error() != "rate = -1 must be greater than -1" {
		t.Errorf("specified -1, no scenario: %v", err)
	}
	if err := (RateSource{Rate: -1.5}).Validate(); err == nil || err.Error() != "rate = -1.5 must be greater than -1" {
		t.Errorf("Validate -1.5: %v", err)
	}
	if err := (RateSource{Rate: -0.9999}).Validate(); err != nil {
		t.Errorf("Validate -0.9999: %v", err)
	}
}
