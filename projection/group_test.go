package projection

import (
	"context"
	"math"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Every ModelPoint field must be in the grouping key or named in
// groupKeyFields, so a new field cannot be left out of the comparison.
func TestGroupKeyCoversModelPoint(t *testing.T) {
	var check func(mp, key reflect.Type, prefix string)
	check = func(mp, key reflect.Type, prefix string) {
		for _, f := range reflect.VisibleFields(mp) {
			name := prefix + f.Name
			if _, ok := groupKeyFields[name]; ok {
				continue
			}
			kf, ok := key.FieldByName(f.Name)
			switch {
			case !ok:
				t.Errorf("ModelPoint.%s is neither in groupKey nor in groupKeyFields", name)
			case f.Type.Kind() == reflect.Struct && f.Type != kf.Type && f.Type.PkgPath() == mp.PkgPath():
				check(f.Type, kf.Type, name+".") // a sub-struct with its own key type
			}
		}
	}
	check(reflect.TypeOf(ModelPoint{}), reflect.TypeOf(groupKey{}), "")
}

// grouped runs mps grouped and seriatim, checks the totals agree, and
// returns the number of model points grouping made.
func grouped(t *testing.T, e *Engine, mps []ModelPoint) int {
	t.Helper()
	ctx := context.Background()
	want, err := e.Run(ctx, NewSliceSource(mps), RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	src, err := e.Group(NewSliceSource(mps), nil, func(r, mp string) error { ids[r] = mp; return nil })
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.Run(ctx, src, RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	st := src.Stats()
	if st.Records != len(mps) || len(ids) != len(mps) {
		t.Fatalf("%d records, %d mapped, want %d", st.Records, len(ids), len(mps))
	}
	w, g := want.Groups[TotalGroup], got.Groups[TotalGroup]
	rel := func(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(a)) }
	if g.Records != w.Records || g.Policies != w.Policies || !rel(g.PV.Total(), w.PV.Total()) || !rel(g.PV.Premiums, w.PV.Premiums) ||
		!rel(g.EndInForce, w.EndInForce) || !rel(g.OpeningReserve, w.OpeningReserve) || !rel(g.OpeningCashValue, w.OpeningCashValue) {
		t.Fatalf("grouped totals %+v\nseriatim %+v", g.PV, w.PV)
	}
	for m := 0; m < g.Len(); m++ {
		if !rel(g.Surrenders[m], w.Surrenders[m]) || !rel(g.AccountValue[m], w.AccountValue[m]) || !rel(g.Reserves[m], w.Reserves[m]) ||
			!rel(g.InForce[m], w.InForce[m]) || !rel(g.Expenses[m], w.Expenses[m]) {
			t.Fatalf("month %d differs", m)
		}
	}
	return st.ModelPoints
}

func TestGroupFDA(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.05, 0.04, []float64{0.07, 0.05}, assumptions.AVMinimumCashValue{})
	b.AccountValue.PartialWithdrawal = assumptions.Flat([]float64{0.02})
	b.ExpensePerPolicyPA, b.ExpensePctAV, b.CommissionTrailPctAV = assumptions.Flat(40.0), assumptions.Flat(0.001), assumptions.Flat([]float64{0.0025})
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	cfg := Config{Product: ProductFDA, HorizonMonths: 240, ValuationDate: val}
	e, err := NewEngine(b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	sp := func(id string, issue time.Time, count, av float64) ModelPoint {
		return ModelPoint{ID: id, Sex: assumptions.Female, IssueAge: 60, IssueDate: issue, PolicyCount: count, PremiumMode: Single, PayYears: 1, ModalPremium: av * 0.9, AccountValue: AccountValueTerms{Value: av}}
	}
	d1, d2 := time.Date(2023, 3, 5, 0, 0, 0, 0, time.UTC), time.Date(2023, 3, 20, 0, 0, 0, 0, time.UTC) // the same duration
	mps := []ModelPoint{sp("a", d1, 1, 50000), sp("b", d2, 3, 120000), sp("c", d1, 2, 7000),
		sp("d", time.Date(2022, 3, 5, 0, 0, 0, 0, time.UTC), 1, 50000)} // another duration
	if n := grouped(t, e, mps); n != 2 {
		t.Fatalf("%d model points, want 2", n)
	}
	// A flexible premium product is never averaged (SPEC_40a): its premiums
	// are not in proportion to its account values; records merge only when
	// identical.
	b.AccountValue.PremiumType = assumptions.FlexiblePremium
	for i := range mps {
		mps[i].PremiumMode, mps[i].PayYears, mps[i].ModalPremium = Monthly, 10, float64(100*(i+1))
	}
	if n := grouped(t, e, mps); n != 4 {
		t.Fatalf("flexible: %d model points, want 4", n)
	}
	twin := mps[0]
	twin.ID, twin.PolicyCount = "a2", 4
	if n := grouped(t, e, append(mps, twin)); n != 4 {
		t.Fatalf("flexible with an identical record: %d model points, want 4", n)
	}
	// A minimum cash value or a policy fee could bind or exhaust some
	// contracts and not others, so nothing is merged.
	b.AccountValue.MinimumCashValue = *assumptions.MinimumTerms(assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.01})
	if n := grouped(t, e, mps); n != 4 {
		t.Fatalf("minimum cash value: %d model points, want 4", n)
	}
	b.AccountValue.MinimumCashValue, b.AccountValue.PolicyFee = assumptions.MinimumCashValueTerms{}, assumptions.Flat(30.0)
	if n := grouped(t, e, mps); n != 4 {
		t.Fatalf("policy fee: %d model points, want 4", n)
	}
}

// Traditional records merge only when identical; with a reserve basis, the
// issue date must match too, since reserves look up bands by it.
func TestGroupTraditional(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	wl := func(id string, issue time.Time, face float64) ModelPoint {
		return ModelPoint{ID: id, Sex: assumptions.Male, IssueAge: 50, IssueDate: issue, Face: face, PolicyCount: 2,
			PremiumMode: Annual, PayYears: 10, ModalPremium: face * 0.04}
	}
	d1, d2 := time.Date(2020, 6, 3, 0, 0, 0, 0, time.UTC), time.Date(2020, 6, 9, 0, 0, 0, 0, time.UTC)
	mps := []ModelPoint{wl("a", d1, 10000), wl("b", d1, 10000), wl("c", d2, 10000), wl("d", d1, 20000)}
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate, b.LapseByPolicyYear = 0.05, assumptions.Flat([]float64{0.03})
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 120, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	if n := grouped(t, e, mps); n != 2 { // a+b+c (same duration), d (another face)
		t.Fatalf("%d model points, want 2", n)
	}
	e.SetReserveBasis(cashValueReserve{})
	if n := grouped(t, e, mps); n != 2 { // reserves come from the projection, so issue dates still do not matter
		t.Fatalf("with reserves: %d model points, want 2", n)
	}
	e.SetNonforfeitureBasis(fixedNF{cash: 100})
	if n := grouped(t, e, mps); n != 3 { // a+b, c (another issue date), d
		t.Fatalf("with a nonforfeiture basis: %d model points, want 3", n)
	}
	// Records whose detail is wanted stay on their own.
	src, err := e.Group(NewSliceSource(mps), func(mp ModelPoint) bool { return mp.ID == "b" }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st := src.Stats(); st.ModelPoints != 4 {
		t.Fatalf("keep: %d model points", st.ModelPoints)
	}
	first, _ := src.Next()
	if first.ID != "a" || first.Records != 1 || first.PolicyCount != 2 {
		t.Fatalf("first model point %+v", first)
	}
}

// Mostly unique records: grouping gives up, passes the rest through on
// their own, and the totals still agree.
func TestGroupGivesUp(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate = 0.05
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	n := groupGiveUpAt + 5000
	mps := make([]ModelPoint, n)
	for i := range mps {
		// The first 11 are the same and merge; the rest are unique.
		mps[i] = ModelPoint{ID: strconv.Itoa(i), IssueAge: 40, Face: float64(1000 + max(i-10, 0)), PolicyCount: 1, DurationMonths: 12}
	}
	if got := grouped(t, e, mps); got != n-10 {
		t.Fatalf("%d model points", got)
	}
	src, _ := e.Group(NewSliceSource(mps), nil, nil)
	for {
		if _, err := src.Next(); err != nil {
			break
		}
	}
	if st := src.Stats(); !st.GaveUp || st.Records != n {
		t.Fatalf("stats %+v", st)
	}
}
