package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Rider premiums take the base premium's charges (expenseBasis.onPremium):
// the acquisition % of first-year premium, and commissions on the
// chargeback base (RiderFlows.chargeBack).

// riderExpenseBasis is a whole life basis with no deaths, 10% lapses a
// year, commissions 50% upfront and 10% trail, acq_pct_first_year 50% and
// a term rider on the insured, T, whose premium is half the base's
// (premium_pct_of_base_premium) for termYears years (0: for life).
func riderExpenseBasis(t *testing.T, termYears int) *assumptions.Basis {
	b := basisWith(flatTable(t, 0))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	b.CommissionUpfront = assumptions.Flat(0.5)
	b.CommissionTrail = assumptions.Flat([]float64{0.10})
	b.AcqPctFirstYear = assumptions.Flat(0.5)
	b.Riders = []*assumptions.Rider{{Name: "T", Kind: assumptions.RiderTerm, Life: assumptions.LifeInsured,
		PremiumPctOfBase: assumptions.Flat(0.5), TermYears: termYears}}
	return b
}

// riderExpensePolicy is multiPay (20 a month for 5 years, issued at the
// projection start) with a 10,000 term rider T.
func riderExpensePolicy() ModelPoint {
	return attach(multiPay(), "T", ptr(10000.0), nil)
}

func projectRiderExpenses(t *testing.T, b *assumptions.Basis, mp ModelPoint) *CashFlows {
	t.Helper()
	r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 72})
	if err != nil {
		t.Fatal(err)
	}
	return &r.Flows
}

// Test 2: with acq_pct_first_year 50%, the acquisition expense in policy
// year 1 is 50% of the base premium plus the rider premium; from year 2
// there is none.
func TestRiderPremiumsCarryAcquisition(t *testing.T) {
	f := projectRiderExpenses(t, riderExpenseBasis(t, 0), riderExpensePolicy())
	for m := range 24 {
		base, rider := 20*f.InForce[m], f.Riders.Premiums[m]
		if !cbNear(rider, 10*f.InForce[m]) || rider == 0 {
			t.Fatalf("month %d: rider premium %v, want %v", m+1, rider, 10*f.InForce[m])
		}
		want := 0.0
		if m < 12 {
			want = 0.5 * (base + rider)
		}
		if !cbNear(f.AcquisitionExpenses[m], want) {
			t.Fatalf("month %d: acquisition %v, want %v", m+1, f.AcquisitionExpenses[m], want)
		}
		if !cbNear(f.Expenses[m], f.MaintenanceExpenses[m]+f.PremiumExpenses[m]+f.PremiumTax[m]+f.AcquisitionExpenses[m]) {
			t.Fatalf("month %d: expenses %v are not their parts", m+1, f.Expenses[m])
		}
	}
}

// Tests 3 and 5, a closed-form benchmark: one policy, one rider, flat
// premiums (20 a month, the rider 10), no deaths, a 10% annual lapse rate
// made monthly, upfront commissions charged back 100% on a lapse in
// policy year 1. In month 6 the lapses are N₆ × w with N₆ = (1 − w)⁵ and
// w = 1 − 0.9^(1/12); the commission paid per policy by then is 6 × 50% ×
// (20 + 10) = 90, so the chargeback is N₆ × w × 90 (60 without the rider)
// and the acquisition expense 50% × 30 × N₆.
func TestRiderCommissionsChargedBackClosedForm(t *testing.T) {
	b := riderExpenseBasis(t, 0)
	b.Chargebacks = chargebacks(assumptions.ChargebackUpfront, nil, []float64{1})
	f := projectRiderExpenses(t, b, riderExpensePolicy())
	w := 1 - math.Pow(0.9, 1.0/12)
	n6 := math.Pow(1-w, 5)
	lapses := n6 * w
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-12*math.Max(1, math.Abs(want)) {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}
	near("in force in month 6", f.InForce[5], n6)
	near("lapses in month 6", f.Lapses[5], lapses)
	near("commission per policy to month 6", f.CommissionBasePerPolicy[5], 90)
	near("chargeback in month 6", f.CommissionChargebacks[5], lapses*90)
	near("acquisition in month 6", f.AcquisitionExpenses[5], 0.5*30*n6)

	// The base's schedule every month: B is 15 a month in year 1 and
	// stays at 180 after (upfront base); the lapse vector ends with year 1.
	plain := mp0(t, b)
	for m := range 72 {
		bWant := 15 * float64(min(m+1, 12))
		rate := 0.0
		if m < 12 {
			rate = 1
		}
		near("B", f.CommissionBasePerPolicy[m], bWant)
		near("chargeback", f.CommissionChargebacks[m], f.Lapses[m]*rate*bWant)
		near("base B", plain.CommissionBasePerPolicy[m], 10*float64(min(m+1, 12)))
	}
}

// mp0 is the rider policy's base alone on b: no rider.
func mp0(t *testing.T, b *assumptions.Basis) *CashFlows {
	mp := riderExpensePolicy()
	mp.Riders = RiderTerms{}
	return projectRiderExpenses(t, b, mp)
}

// Test 4: a rider whose term ends in policy year 3 while the policy stays
// in force is not an exit. With no lapses and no death chargebacks, every
// month's chargeback is 0, though the rider's commissions are in B and
// its lapse chargeback rates run to year 5.
func TestRiderEndingIsNotAChargeback(t *testing.T) {
	b := riderExpenseBasis(t, 2)
	b.MortalityTable = assumptions.Flat(flatTable(t, 0.01))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	b.Chargebacks = chargebacks(assumptions.ChargebackAll, nil, []float64{1, 1, 1, 1, 1})
	f := projectRiderExpenses(t, b, riderExpensePolicy())
	col := &f.Riders.ByRider[0]
	if col.InForce[23] == 0 || col.InForce[24] != 0 || f.InForce[24] == 0 {
		t.Fatalf("rider in force %v, %v in months 24, 25; base %v", col.InForce[23], col.InForce[24], f.InForce[24])
	}
	for m := range 72 {
		if f.CommissionChargebacks[m] != 0 {
			t.Fatalf("month %d: chargeback %v", m+1, f.CommissionChargebacks[m])
		}
	}
	// B has the rider's commissions: 12 × 50% × 30, then 12 × 10% × 30,
	// then 10% × 20 a month to the end of premiums.
	want := 12*0.5*30 + 12*0.1*30 + 36*0.1*20
	if got := f.CommissionBasePerPolicy[59]; math.Abs(got-want) > 1e-9 {
		t.Fatalf("B at month 60: %v, want %v", got, want)
	}
}

// The account value path: a UL policy's rider commissions (the fixture's
// ADB at 5% of premium) join B, divided by the policies in force, and each
// month's chargeback is (D + L) × B under 100% death and lapse rates
// (to policy year 20).
func TestULRiderCommissionsChargedBack(t *testing.T) {
	b := *endowBasis(t, "riders_ul.yaml")
	all := make([]float64, 20) // 100% in policy years 1 to 20
	for i := range all {
		all[i] = 1
	}
	b.Chargebacks = chargebacks(assumptions.ChargebackAll, all, all)
	plainBasis, moved := b, false
	for _, mp := range riderCells(t, ProductUL, "modelpoints_riders_ul.csv") {
		if len(mp.Riders.Attached) == 0 {
			continue
		}
		with := projectOn(t, &b, ProductUL, mp)
		plain := mp
		plain.Riders = RiderTerms{}
		base := projectOn(t, &plainBasis, ProductUL, plain)
		f, g := &with.Flows, &base.Flows
		r := 0.0
		for m := range 36 {
			if f.InForce[m] > 0 {
				r += 0.05 * f.Riders.Premiums[m] / f.InForce[m]
			}
			if got, want := f.CommissionBasePerPolicy[m], g.CommissionBasePerPolicy[m]+r; math.Abs(got-want) > 1e-9*math.Max(1, want) {
				t.Fatalf("%s month %d: B %v, want %v", mp.ID, m+1, got, want)
			}
			exits := f.Deaths[m] + f.Lapses[m]
			if got, want := f.CommissionChargebacks[m], exits*f.CommissionBasePerPolicy[m]; math.Abs(got-want) > 1e-9*math.Max(1, want) {
				t.Fatalf("%s month %d: chargeback %v, want %v", mp.ID, m+1, got, want)
			}
			moved = moved || f.CommissionChargebacks[m] > g.CommissionChargebacks[m]
		}
	}
	if !moved {
		t.Fatal("no rider commission is charged back")
	}
}
