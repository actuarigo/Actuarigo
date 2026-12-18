package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestReserveRecalculationVM20TermFloorUsesPaidToDate(t *testing.T) {
	// VM-20 §3.D.1.a. Annual premium is paid at issue and the next paid-to
	// date is the anniversary. One month after issue, 11 months of cover
	// remain. Given a first-year tabular insurance cost of $120 (the
	// $120 PV of the year's claims less $0 for later years), the prorated
	// floor is 11/12 × $120 = $110. Nothing in the mean reserve convention
	// makes that remaining coverage six months long.
	st := &stream{K: 12}
	lv := &lifeValues{n: 1, pvfb: []float64{120, 0}, yearFactor: []float64{0, 0}}
	mp := &projection.ModelPoint{PremiumMode: projection.Annual, PayYears: 1, ModalPremium: 100}
	reserve := make([]float64, 2)
	floorCostOfInsurance3D1a(mp, st, lv, reserve)
	if math.Abs(reserve[1]-110) > 0.01 {
		t.Fatalf("VM-20 term cost-of-insurance floor at month 1 = $%.2f, want $110.00", reserve[1])
	}
}

func TestVM20TermFloorStopsAtQuarterlyPaidToDate(t *testing.T) {
	// A $120 annual tabular cost is $10 per month. At elapsed month
	// 4 a quarterly payer is covered to elapsed month 6: $20 remains.
	// At the paid-to boundary itself, none of that installment remains.
	st := &stream{K: 12}
	lv := &lifeValues{n: 1, pvfb: []float64{120, 0}, yearFactor: []float64{0, 0}}
	mp := &projection.ModelPoint{PremiumMode: projection.Quarterly, PayYears: 1, ModalPremium: 100}
	held := make([]float64, 7)
	floorCostOfInsurance3D1a(mp, st, lv, held)
	check(t, "quarterly paid-to month 4", held[4], 20, 1e-12)
	check(t, "quarterly paid-to month 6", held[6], 0, 1e-12)
	// At a mid-month close the due premium may already be paid.
	// The coverage extends through month 9: $120 × 3/12 = $30.
	mp.DurationMonths, mp.PaidMonths = 6, 7
	held = make([]float64, 10)
	floorCostOfInsurance3D1a(mp, st, lv, held)
	check(t, "paid opening installment", held[6], 30, 1e-12)
	check(t, "future due date still before payment", held[9], 0, 1e-12)
}
