package reserves

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// A mandatory maturity after the stream horizon is still valued on the
// indexed (AG 35) grid (finding group 60, LIM-FDA-003). $100, no mortality,
// interest or index credit; a 10% surrender charge for four years, so every
// surrender in the one-year horizon is $90, and maturity at year 5 pays the
// whole $100 undiscounted.
func TestIndexedCARVMValuesMaturityPastHorizon(t *testing.T) {
	p := simpleIndexedPolicy() // stream_horizon_years 1
	p.iC, p.iA = 0, 0
	p.charges = []float64{.10, .10, .10, .10, .10}
	p.maturityMonths = 60
	s := capStrategy()
	s.Cap = []float64{0}
	v, err := p.indexedValue(0, 100, 0, 90, s, projection.IndexTerms{Months: 12}, 0, nil, &ag35Pricing{})
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "maturity at year 5 on a one-year horizon", v.reserve, 100, 1e-12)
}

// The fixed grid's control: the same contract, a one-year horizon and a
// five-year maturity, takes the $100 maturity and says so.
func TestFixedCARVMValuesMaturityPastHorizon(t *testing.T) {
	p := &carvmPolicy{band: &carvmBand{horizonYears: 1}, q: make([]float64, 100), charges: []float64{.10, .10, .10, .10, .10}, maturityMonths: 60}
	v, err := p.value(0, 100, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "maturity at year 5 on a one-year horizon", v.reserve, 100, 1e-12)
	if v.binding != projection.CARVMMaturity || v.years != 5 {
		t.Fatalf("binding %v at %v years, want maturity at 5", v.binding, v.years)
	}
}

// An installment refund whose declining payments never return the premium
// cannot be valued to its end: it is refused with the limit, not cut off
// (finding group 142). $1,000 a year falling 5% a year totals at most
// $20,000, under the $50,000 premium.
func TestPayoutRefundNeverRepaidRefused(t *testing.T) {
	mp := payoutMP(assumptions.Male, 100)
	mp.Annuity.Payment = 1000
	mp.ModalPremium = 50000
	mp.Annuity.Refund = projection.RefundInstallment
	mp.Annuity.COLARate = -0.05
	band := sharedBand(t, "0.045", "udd")
	band.deferred = band.valuation
	_, err := valuePayout(&mp, band)
	if err == nil || !strings.Contains(err.Error(), "does not return the premium") {
		t.Fatalf("want the refund refused at the longest horizon, got %v", err)
	}
}
