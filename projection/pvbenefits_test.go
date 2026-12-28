package projection

import (
	"math"
	"testing"
)

// PVBenefitsAt values the benefits net of ceded benefits on a given
// discount path, month t at d[t] (US3b; VM-20 6.A.2.a.iii): death benefits,
// surrenders, annuity payments, annuitization benefits, rider claims and
// cash dividends count, less what is ceded of each; premiums, expenses,
// commissions, ceded premiums, allowances and the modco adjustment do not.
func TestPVBenefitsAt(t *testing.T) {
	a := NewAggregate(3)
	a.Riders = &RiderAggregate{Claims: make([]float64, 3)}
	a.Par = &ParAggregate{DividendsCash: make([]float64, 3)}
	for m := range 3 {
		a.DeathBenefits[m] = 100
		a.Surrenders[m] = 20
		a.AnnuityPayments[m] = 3
		a.AnnuitizationAV[m] = 4
		a.Riders.Claims[m] = 5
		a.Par.DividendsCash[m] = 6
		a.CededDeathBenefits[m] = 40
		a.CededSurrenders[m] = 2
		// Not benefits.
		a.Premiums[m], a.Expenses[m], a.Commissions[m] = 1000, 70, 30
		a.CededPremiums[m], a.Allowances[m], a.ModcoAdjustment[m] = 50, 9, 11
	}
	d := []float64{0.99, 0.98, 0.97, 0.5}
	got, err := a.PVBenefitsAt(d)
	if err != nil {
		t.Fatal(err)
	}
	// Each month: 100 + 20 + 3 + 4 + 5 + 6 − 40 − 2 = 96.
	want := 96*0.99 + 96*0.98 + 96*0.97
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("PV of benefits %v, want %v", got, want)
	}
	// Before what is ceded: 138.
	if gross, err := a.PVGrossBenefitsAt(d); err != nil || math.Abs(gross-138*(0.99+0.98+0.97)) > 1e-9 {
		t.Errorf("PV of benefits before reinsurance %v, %v", gross, err)
	}
	if _, err := a.PVBenefitsAt(d[:2]); err == nil {
		t.Error("a discount path shorter than the projection is not refused")
	}
}
