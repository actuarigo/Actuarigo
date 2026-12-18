package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The cash value just after a premium (CashValueAfterPremium) is the cash
// value before it plus the month's adjusted premium installment,
// max(0, pvb − pvp + ap ÷ premiums a year), wherever the value before it is
// positive: ap ÷ per year in a premium month, 0 in any other. Monthly and
// annual 20-pay whole life, issued 10 years 10 months before the start.
func TestCashValueAfterPremium(t *testing.T) {
	r := loadNF(t)
	for _, mode := range []struct {
		mode    projection.PremiumMode
		perYear int
	}{{projection.Annual, 1}, {projection.Monthly, 12}} {
		mp := issued(projection.ModelPoint{IssueAge: 35, Face: 100000, PremiumMode: mode.mode, PayYears: 20, ModalPremium: 1450 / float64(mode.perYear)})
		mp.DurationMonths = 130
		s := nfSchedule(t, r, mp, 200)
		if s.CashValueAfterPremium == nil {
			t.Fatal("no cash values after the premium")
		}
		inst, checked := s.AdjustedPremium/float64(mode.perYear), 0
		for i, cv := range s.CashValue {
			k := mp.DurationMonths + i
			want := 0.0
			if k < 240 && k%(12/mode.perYear) == 0 {
				want = inst
			}
			if got := s.CashValueAfterPremium[i] - cv; cv > 0 && math.Abs(got-want) > 1e-9*math.Max(1, cv) {
				t.Fatalf("%s month %d: after − before %v, want %v", mode.mode, k, got, want)
			}
			if s.CashValueAfterPremium[i] < cv {
				t.Fatalf("%s month %d: after the premium %v, below before it %v", mode.mode, k, s.CashValueAfterPremium[i], cv)
			}
			if cv > 0 && want > 0 {
				checked++
			}
		}
		if checked == 0 {
			t.Fatalf("%s: no premium month checked", mode.mode)
		}
	}
}
