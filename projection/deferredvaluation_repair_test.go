package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"math"
	"testing"
	"time"
)

func TestMinimumForwardIndependentOrigins(t *testing.T) {
	terms := &assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 1, Model805: model805(t, 0.01, map[int]float64{2031: 0.03, 2041: 0.02}), RedeterminedEvery: 5}}
	mp := &ModelPoint{IssueDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	origin, err := NewMinimumForward(terms, mp, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	// Advancing the origin itself and other clones cannot change a fresh earlier
	// valuation. A missing 2036 redetermination must hold the 2031 rate.
	future := origin.At(181)
	future.Month(100, 181, 0)
	origin.Month(100, 181, 0)
	for _, tc := range []struct {
		month int
		rate  float64
	}{{0, 0.01}, {61, 0.03}, {121, 0.03}, {181, 0.02}, {0, 0.01}} {
		got := future.At(tc.month).Month(100, tc.month, 0)
		want := 100 * math.Pow(1+tc.rate, 1.0/12)
		if !near(got, want, 1e-8+1e-10*want) {
			t.Errorf("month %d got %v want %v", tc.month, got, want)
		}
	}
}
