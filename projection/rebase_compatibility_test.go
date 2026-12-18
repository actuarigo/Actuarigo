package projection

import (
	"math"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// AG35's option API retains spot normalization and the concrete flat-volatility
// path while renewal's shared call pricer now returns validation errors.
func TestRebaseIndexCreditOptionSpotAndErrors(t *testing.T) {
	capRate := .1
	for _, spot := range []float64{.8, 1.2, 1.5} {
		for _, cap := range []*float64{nil, &capRate} {
			o := IndexCreditOption{Years: 2, Spot: spot, RiskFree: .04, DividendYield: .02, Participation: 1, Multiplier: 1, Cap: cap}
			credit := math.Max(spot*math.Pow(1.04/1.02, 2)-1, 0)
			if cap != nil {
				credit = math.Min(credit, *cap)
			}
			want := credit / math.Pow(1.04, 2)
			if got := o.Value(); math.Abs(got-want) > 1e-12 {
				t.Fatalf("spot %g cap %v: got %g want %g", spot, cap, got, want)
			}
		}
	}
	o := IndexCreditOption{Years: 1, Spot: 1, Volatility: math.NaN(), Participation: 1, Multiplier: 1}
	if !math.IsNaN(o.Value()) {
		t.Fatal("invalid analytic pricing must propagate through the float-valued API")
	}
}

func TestRebaseMinimumValuationCloneRetainsAG41(t *testing.T) {
	r := &assumptions.Model805Rate{CMT: new(float64), Redetermination: &assumptions.Model805Redetermination{EveryYears: assumptions.Flat(2.0)}}
	r.SetIssueRates(.01, nil)
	r.Redetermination.SetRates(map[int]float64{2028: .025, 2030: .001})
	terms := &assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 1, Model805: r, RedeterminedEvery: 2}}
	mp := &ModelPoint{IssueDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	m, err := NewMinimumForward(terms, mp, 0)
	if err != nil {
		t.Fatal(err)
	}
	valuation := m.ForValuation(24, .04)
	clone := valuation.At(48)
	for _, month := range []int{48, 47, 72, 24, 48} {
		rate := .025
		if month >= 48 {
			rate = .03 // AG41 NI, ignoring the future observed .001
		}
		want := 100 * math.Pow(1+rate, 1.0/12)
		for _, stream := range []*MinimumForward{valuation, clone} {
			if got := stream.Month(100, month, 0); math.Abs(got-want) > 1e-10 {
				t.Fatalf("month %d: got %g want %g", month, got, want)
			}
		}
	}
	if got := m.At(48).Month(100, 48, 0); math.Abs(got-100*math.Pow(1.001, 1.0/12)) > 1e-10 {
		t.Fatalf("raw historical advancement must retain the known table: %g", got)
	}
}
