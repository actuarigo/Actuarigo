package projection

import (
	"math"
	"testing"
)

// USL02_1 Phase 2 (the review's L‑3): a UL contract credits the premium and
// takes its deductions at the monthiversary and credits interest on what is
// left for the whole month, whatever the run's cash_flow_timing τ; the
// exits are paid at τ on the account value grown from the monthiversary to
// τ, and every flow is discounted at τ. So the account value, the charges
// and the in force do not change with τ, while the exits' values and the
// PVs do.
func TestULAccountValueIndependentOfCashFlowTiming(t *testing.T) {
	b := ulTestBasis(t, 0.01, 0.05)
	run := func(tau float64) Result {
		r, err := Project(ulPoint(24, 20000), b, Config{Product: ProductUL, HorizonMonths: 120, CashFlowTiming: &tau})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r0, r5, r1 := run(0), run(0.5), run(1)
	for _, c := range []struct {
		name    string
		a, b, d []float64
	}{
		{"account value", r0.Flows.AccountValue, r5.Flows.AccountValue, r1.Flows.AccountValue},
		{"COI", r0.Flows.COICharges, r5.Flows.COICharges, r1.Flows.COICharges},
		{"policy fees", r0.Flows.PolicyFees, r5.Flows.PolicyFees, r1.Flows.PolicyFees},
		{"in force", r0.Flows.InForce, r5.Flows.InForce, r1.Flows.InForce},
	} {
		for m := range c.a {
			tol := 1e-12 * math.Max(1, math.Abs(c.a[m]))
			if !near(c.a[m], c.b[m], tol) || !near(c.a[m], c.d[m], tol) {
				t.Fatalf("%s month %d: τ = 0 %v, τ = 0.5 %v, τ = 1 %v", c.name, m+1, c.a[m], c.b[m], c.d[m])
			}
		}
	}
	// The month-end account value plus what the leavers took is the same
	// contract value grown to the month-end for every τ: the interest
	// differs only by the leavers' interest from the monthiversary to τ.
	for m := range r0.Flows.AccountValue {
		if r0.Flows.Deaths[m] > 0 && r5.Flows.InterestCredited[m] <= r0.Flows.InterestCredited[m] {
			t.Fatalf("month %d: interest at τ = 0.5 %v, at τ = 0 %v: the leavers earn to τ", m+1, r5.Flows.InterestCredited[m], r0.Flows.InterestCredited[m])
		}
	}
	if r0.PV.Total() == r5.PV.Total() {
		t.Error("the PVs do not move with cash_flow_timing")
	}
}

// Decision 6 (USL02_1, the review's U4): a UL policy with no secondary
// guarantee whose account value cannot cover the month's deductions is
// charged only what the account value covers, and lapses with nothing paid.
// No premiums, no decrements: the month-end value is (S − charges) × 1.04^(1/12)
// until the month the charges reach S, the value at the monthiversary.
func TestULLapseMonthCharges(t *testing.T) {
	mp := ulPoint(24, 300)
	mp.ModalPremium = 0
	for _, tau := range []float64{0, 0.5} {
		r, err := Project(mp, ulTestBasis(t, 0, 0), Config{Product: ProductUL, HorizonMonths: 24, CashFlowTiming: &tau})
		if err != nil {
			t.Fatal(err)
		}
		f := r.Flows
		s := 300.0 // per policy at the monthiversary
		lapsed := -1
		for m := range f.AccountValue {
			if !(f.InForce[m] > 0) {
				break
			}
			lives := f.InForce[m]
			charges := (f.COICharges[m] + f.PolicyFees[m] + f.Per1000Charges[m] + f.MEFees[m]) / lives
			if charges >= s*(1-1e-12) { // the lapse month: only what the account value covers
				if !near(charges, s, 1e-9*s) || f.AccountValue[m] != 0 || !near(f.Lapses[m], lives, 1e-12) || f.Surrenders[m] != 0 {
					t.Fatalf("τ %v month %d: charges %v of %v, AV %v, lapses %v of %v, surrenders %v", tau, m+1, charges, s, f.AccountValue[m], f.Lapses[m], lives, f.Surrenders[m])
				}
				lapsed = m
				break
			}
			s = (s - charges) * math.Pow(1.04, 1.0/12)
			if !near(f.AccountValue[m]/lives, s, 1e-9*s) {
				t.Fatalf("τ %v month %d: AV %v per policy, by hand %v", tau, m+1, f.AccountValue[m]/lives, s)
			}
		}
		if lapsed < 1 {
			t.Fatalf("τ %v: lapse month %d", tau, lapsed)
		}
		if lapsed+1 < len(f.InForce) && f.InForce[lapsed+1] != 0 {
			t.Fatalf("τ %v: still in force after the lapse month", tau)
		}
	}
}
