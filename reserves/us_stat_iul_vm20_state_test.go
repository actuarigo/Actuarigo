package reserves

import (
	"math"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestIULVM20MonthEndUsesProjectedState: the VM-20 All Other route values a
// later month-end on the allocation and term states the projection holds
// there, as the legacy AG 36 route does, not on the valuation date's
// (LIM-IUL-003).
func TestIULVM20MonthEndUsesProjectedState(t *testing.T) {
	a, b := iulFiles(t, iulStrategiesBlock("0.10", "0.6", "0.6"), iulPricing("0.18"))
	mp := iulPoint(t, "2021-02-01", []string{"PAR2Y"}, []float64{200000})
	r, pb, _ := iulRun(t, a, b, mp)
	route, ok := vm20FundOf(projection.ProductIUL)
	if !ok {
		t.Fatal("no VM-20 All Other route for iul")
	}
	cf := r.Flows
	cf.Reserves = slices.Clone(r.Flows.Reserves)
	if _, err := route.fillReserves(&r.Summary, pb, &cf); err != nil {
		t.Fatal(err)
	}
	i, err := vm20AllOtherRate(&r.Summary.ModelPoint, pb)
	if err != nil {
		t.Fatal(err)
	}
	v, err := newIULValuation(&r.Summary, pb, i, usStatTiming{claims: claimsIOverDelta}.claimsFactor(i), true)
	if err != nil {
		t.Fatal(err)
	}
	st := iulState{s: &r.Summary, cf: &r.Flows, v: v}
	m := 12 // a later anniversary
	k := r.Summary.ModelPoint.DurationMonths + m
	if k%12 != 0 || m-1 >= len(cf.Reserves) {
		t.Fatalf("fixture month %d is not a projected anniversary", k)
	}
	staying := inForceAtEnd(&cf, m-1)
	av, csv := cf.AccountValue[m-1]/staying, cf.CashValueEOM[m-1]
	// Before the floors (the cash value binds on this fixture), the route's
	// anniversary reserve at k is the projected state's.
	fund, _, err := route.setUp(&r.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	fund.bind(&r.Flows)
	reserve, err := fund.reserveAt(k)
	if err != nil {
		t.Fatal(err)
	}
	preFloor := func(at int) float64 {
		state, err := st.terms(at)
		if err != nil {
			t.Fatal(err)
		}
		return v.anniversary(k/12, av, st.allocation(at), state)
	}
	want, opening := preFloor(m), preFloor(0)
	if math.Abs(want-opening) < 1e-6*math.Abs(want) {
		t.Fatalf("fixture does not separate the projected state (%.6f) from the opening state (%.6f)", want, opening)
	}
	if got := reserve(k/12, av); math.Abs(got-want) > 1e-9*math.Abs(want) {
		t.Errorf("anniversary NPR per policy before floors = %.6f, want %.6f on the projected state (opening state gives %.6f)", got, want, opening)
	}
	// The month-end output is that reserve with 3.D.2's floors.
	if got, w := cf.Reserves[m-1]/staying, floor3D2(want, k, v.ag36.vq, v.ag36.f, av, csv); math.Abs(got-w) > 1e-9*math.Abs(w) {
		t.Errorf("month-end NPR per policy = %.6f, want %.6f", got, w)
	}
}
