package reserves

// USL02_1 Phase 4 through the engine: a UL line on us_stat (Model 585 and
// Model 830 §7, AG 38) on the fixture line us_ul
// (testdata/us_stat/fixture_ulsg.yaml, fixture_basis.yaml's ul band).

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// ulRun projects mp on the assumptions file with the fixture's us_stat
// reserves.
func ulRun(t *testing.T, basis string, mp projection.ModelPoint, months int) (projection.Result, error) {
	t.Helper()
	exp, err := loadFixture(t, basis)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := NewStatutory("../testdata/us_stat/fixture_basis.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := rb.CheckLine(projection.ProductUL, true); err != nil {
		t.Fatal(err)
	}
	e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductUL, HorizonMonths: months, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(projection.ProductUL))
	return e.Project(mp)
}

// ulsgPoint is the fixture's UL_SG_M55_ZEROAV: no account value, the
// specified premium paid, the guarantee holding.
func ulsgPoint(t *testing.T) projection.ModelPoint {
	return projection.ModelPoint{ID: "z", PlanCode: "UL1", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 55, IssueDate: date(t, "2016-06-01"),
		Face: 250000, PolicyCount: 10, PremiumMode: projection.Annual, PayYears: 45, ModalPremium: 2400,
		UniversalLife: projection.UniversalLifeTerms{DBOption: projection.DBLevel, TargetPremium: 2400}}
}

// The review's H‑2 property: a ULSG policy with no account value, kept in
// force by its guarantee, holds a reserve above 0 (the §7 reserve; the
// 585 reserve is 0 with no policy value); reserve_eom is the greater of the
// two parts while the guarantee holds; the parts are written.
func TestUSStatULSGZeroAVHoldsReserve(t *testing.T) {
	r, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", ulsgPoint(t), 120)
	if err != nil {
		t.Fatal(err)
	}
	f := &r.Flows
	if f.ULStat == nil {
		t.Fatal("no UL statutory columns")
	}
	if !(r.Summary.OpeningReserve > 0) {
		t.Errorf("opening reserve %v with no account value and the guarantee holding", r.Summary.OpeningReserve)
	}
	if !strings.Contains(r.Summary.ReserveMethod, "AG 38") || strings.Contains(r.Summary.ReserveMethod, "not applied") {
		t.Errorf("reserve method %q", r.Summary.ReserveMethod)
	}
	for m := range f.Reserves {
		staying := inForceAtEnd(f, m)
		if !(staying > 0) {
			continue
		}
		u := f.ULStat
		sg := u.SGBasic[m] + u.SGDeficiency[m]
		if want := math.Max(u.UL585[m], sg); math.Abs(f.Reserves[m]-want) > 1e-9*math.Max(1, want) {
			t.Fatalf("month %d: reserve_eom %v, the greater of 585 %v and §7 %v", m, f.Reserves[m], u.UL585[m], sg)
		}
		if f.AccountValue[m] == 0 && !(f.Reserves[m] > 0) {
			t.Fatalf("month %d: no account value, guarantee holding, reserve %v", m, f.Reserves[m])
		}
		if f.AccountValue[m] == 0 && u.UL585[m] != 0 {
			t.Fatalf("month %d: no account value, 585 reserve %v (r = 0)", m, u.UL585[m])
		}
	}
}

// The 585 reserve at a month-end interpolates the anniversaries' on each
// side on the month-end account value, and is the anniversary's own there.
func TestUSStatUL585MonthEnd(t *testing.T) {
	mp := ulsgPoint(t)
	mp.AccountValue.Value = 20000
	r, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", mp, 36)
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductUL, &r.Summary.ModelPoint)
	if err != nil {
		t.Fatal(err)
	}
	v, err := newULValuation(&r.Summary, pb, 0)
	if err != nil {
		t.Fatal(err)
	}
	start := r.Summary.ModelPoint.DurationMonths
	for m := 0; m < 36; m++ {
		staying := inForceAtEnd(&r.Flows, m)
		k := start + m + 1
		av := r.Flows.AccountValue[m] / staying
		t0, s := k/12, float64(k%12)/12
		want := (1-s)*v.u.reserve(t0, av).reserve + s*v.u.reserve(t0+1, av).reserve
		if s == 0 {
			want = v.u.reserve(t0, av).reserve
		}
		rel(t, "585 reserve per policy", r.Flows.ULStat.UL585[m]/staying, want, 1e-12)
	}
}

// A missing guaranteed COI table is refused. D8's multiple-guarantee
// acceptance is covered by TestULSecondaryGuaranteesHoldGreatest.
func TestUSStatULRefusals(t *testing.T) {
	if _, err := ulRun(t, "../testdata/liability_assumptions_ul.yaml", ulsgPoint(t), 12); err == nil || !strings.Contains(err.Error(), "guaranteed_table") {
		t.Errorf("no guaranteed COI table: %v", err)
	}
}
