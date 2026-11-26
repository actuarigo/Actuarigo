package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"math"
	"testing"
	"time"
)

func TestAG41UnknownRateAndReplay(t *testing.T) {
	r := &assumptions.Model805Rate{CMT: new(float64), Redetermination: &assumptions.Model805Redetermination{EveryYears: assumptions.Flat(2.0)}}
	r.SetIssueRates(.01, nil)
	r.Redetermination.SetRates(map[int]float64{2028: .025, 2030: .001})
	terms := &assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 1, Model805: r, RedeterminedEvery: 2}}
	mp := &ModelPoint{IssueDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	m, err := NewMinimumForward(terms, mp, 0)
	if err != nil {
		t.Fatal(err)
	}
	v := m.ForValuation(24, .04)
	if got := v.Month(100, 47, 0); math.Abs(got-100*math.Pow(1.025, 1.0/12)) > 1e-10 {
		t.Fatalf("known current rate: %v", got)
	}
	if got := v.Month(100, 48, 0); math.Abs(got-100*math.Pow(1.03, 1.0/12)) > 1e-10 {
		t.Fatalf("future rate should be 3%%, ignoring future .1%% CMT rate: %v", got)
	}
	// Reusing a minimum for multiple streams and valuation months must not
	// leave a later redetermination in the historical period.
	m.Month(100, 48, 0)
	a := m.Month(100, 0, 0)
	if math.Abs(a-100*math.Pow(1.01, 1.0/12)) > 1e-10 {
		t.Fatalf("minimum replay leaked a future rate: %v", a)
	}
}
