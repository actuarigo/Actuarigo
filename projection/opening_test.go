package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// SPEC_8 A4: an account value contract's opening cash value is its
// surrender value at the valuation date, the start of month 1. A reported
// test case (an in-force FIA of 10k fixed at 3%, 40k and 50k in index
// strategies, an 8% surrender charge with 10% free) opens at 100,000 less
// 8% × 90,000 = 92,800 per contract, with no MVA; its month-1 surrender
// value at τ, 92,811, has half a month of the fixed bucket's interest
// too. A guaranteed minimum given above the surrender value sets it, with
// no fee taken (the month's fee is at τ). The cash_value reserve keeps its
// τ opening.
func TestOpeningCashValue(t *testing.T) {
	b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0.03), specifiedStrategy("CAP", 12, 0.08), specifiedStrategy("TRIG", 12, 0.05))
	f := b.FixedIndexedAnnuity
	f.SurrenderCharge = assumptions.Flat([]float64{0.08, 0.08, 0.07})
	f.FreeWithdrawal = assumptions.Flat(0.10)
	mp := fiaPoint("CASE", 6, []string{"FIX", "CAP", "TRIG"}, []float64{10000, 40000, 50000})
	mp.PolicyCount, mp.ModalPremium = 3, 100000
	r := projectFIAPoint(t, b, mp, 24)
	if want := 3 * 92800.0; math.Abs(r.Summary.OpeningCashValue-want) > 1e-6 {
		t.Errorf("opening cash value %v, want %v", r.Summary.OpeningCashValue, want)
	}
	tau := 100000 + 10000*(math.Pow(1.03, 0.5/12)-1)
	if want := tau * (1 - 0.08*0.9); math.Abs(r.Flows.CashValue[0]-want) > 1e-6 || math.Round(r.Flows.CashValue[0]) != 92811 {
		t.Errorf("month 1 surrender value at τ %v, want %v (92,811)", r.Flows.CashValue[0], want)
	}

	f.MinimumCashValue = *assumptions.MinimumTerms(assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.01, AnnualFee: 60})
	gmcv := 95000.0
	mp.AccountValue.MinimumCashValue = &gmcv
	if r = projectFIAPoint(t, b, mp, 24); math.Abs(r.Summary.OpeningCashValue-3*gmcv) > 1e-6 {
		t.Errorf("opening cash value with a guaranteed minimum %v, want %v", r.Summary.OpeningCashValue, 3*gmcv)
	}
	if want := (gmcv*math.Pow(1.01, 0.5/12) - 5); math.Abs(r.Flows.CashValue[0]-want) > 1e-6 {
		t.Errorf("month 1 cash value at τ %v, want the minimum %v", r.Flows.CashValue[0], want)
	}
}
