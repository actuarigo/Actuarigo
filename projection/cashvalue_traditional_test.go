package projection

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// risingNF is a stand-in nonforfeiture basis whose cash value rises by 10
// a month from the valuation date.
type risingNF struct{}

func (risingNF) Label() ReserveLabel { return ReserveLabel{Product: "test"} }
func (f risingNF) PolicyValues(mp *ModelPoint, s *NonforfeitureSchedule) error {
	for i := range s.CashValue {
		s.CashValue[i] = 10 * float64(i)
	}
	return nil
}

func tradEngine(t *testing.T, months int) *Engine {
	t.Helper()
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func sameFlows(t *testing.T, what string, a, b CashFlows) {
	t.Helper()
	for name, p := range map[string][2][]float64{"cash value": {a.CashValue, b.CashValue}, "surrenders": {a.Surrenders, b.Surrenders},
		"cash value in force": {a.CashValueInForce, b.CashValueInForce}, "reserves": {a.Reserves, b.Reserves}} {
		for m := range p[0] {
			if p[0][m] != p[1][m] {
				t.Fatalf("%s: month %d %s %v, want %v", what, m, name, p[0][m], p[1][m])
			}
		}
	}
}

// A cash value basis of the nonforfeiture minimum pays what the engine pays
// with no cash value basis.
func TestTraditionalNonforfeitureMinimumUnchanged(t *testing.T) {
	before := tradEngine(t, 72)
	before.SetNonforfeitureBasis(risingNF{})
	before.SetReserveBasis(cashValueReserve{})
	want, err := before.Project(multiPay())
	if err != nil {
		t.Fatal(err)
	}
	after := tradEngine(t, 72)
	after.SetNonforfeitureBasis(risingNF{})
	after.SetReserveBasis(cashValueReserve{})
	if err := after.SetCashValueBasis(CashValueBasis{Paid: NonforfeitureMinimum{}}); err != nil {
		t.Fatal(err)
	}
	got, err := after.Project(multiPay())
	if err != nil {
		t.Fatal(err)
	}
	sameFlows(t, "nonforfeiture minimum", got.Flows, want.Flows)
	if got.Summary.OpeningCashValue != want.Summary.OpeningCashValue || got.Summary.OpeningReserve != want.Summary.OpeningReserve {
		t.Errorf("opening cash value %v, reserve %v; want %v, %v", got.Summary.OpeningCashValue, got.Summary.OpeningReserve,
			want.Summary.OpeningCashValue, want.Summary.OpeningReserve)
	}
}

// The greater of the nonforfeiture minimum and a cash value table (a share
// of the growing face, interpolated) is the cash value in force at the
// month-end, and, between its values at the start and the end
// of the month, what lapses are paid at τ = 0.5.
func TestTraditionalGreatestOfMinimumAndTable(t *testing.T) {
	e := tradEngine(t, 72)
	e.SetNonforfeitureBasis(risingNF{})
	e.SetReserveBasis(cashValueReserve{})
	table := PctOfFace{ByPolicyYear: []float64{0.30, 0.40}, Interpolate: true}
	if err := e.SetCashValueBasis(CashValueBasis{Paid: GreatestOf{Of: []CashValue{NonforfeitureMinimum{}, table}}}); err != nil {
		t.Fatal(err)
	}
	mp := multiPay()
	mp.FaceGrowth = 0.05
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	tableWins, minWins := false, false
	// cv is the cash value s months from issue, and the table's part.
	cv := func(s float64) (float64, float64) {
		y := int(s / 12)
		lo, hi := 0.0, 0.40
		if y == 0 {
			hi = 0.30
		} else if y == 1 {
			lo = 0.30
		} else {
			lo = 0.40
		}
		face := 1000 * math.Pow(1.05, s/12)
		tbl := face * (lo + (s/12-float64(y))*(hi-lo))
		return math.Max(10*s, tbl), tbl
	}
	for m := 0; m < 59; m++ { // the premium period
		s := float64(m + 1) // months from issue at the end of month m
		want, tbl := cv(s)
		tableWins = tableWins || tbl > 10*float64(m+1)
		minWins = minWins || tbl < 10*float64(m+1)
		if !near(c.CashValue[m], want, 1e-9) {
			t.Fatalf("month %d: cash value %v, want %v", m, c.CashValue[m], want)
		}
		if inForce := c.InForce[m+1] * want; !near(c.CashValueInForce[m], inForce, 1e-9) {
			t.Fatalf("month %d: cash value in force %v, want %v", m, c.CashValueInForce[m], inForce)
		}
	}
	if !tableWins || !minWins {
		t.Errorf("want each cash value to be the greater in some month (table %v, minimum %v)", tableWins, minWins)
	}
	start0, _ := cv(0)
	end0, _ := cv(1)
	if want := c.Lapses[0] * (0.5*start0 + 0.5*end0); !near(c.Surrenders[0], want, 1e-12) {
		t.Errorf("month 0 surrenders %v, want %v", c.Surrenders[0], want)
	}
	if r.Summary.OpeningCashValue != 0 { // a new policy: both are 0 at issue
		t.Errorf("opening cash value %v", r.Summary.OpeningCashValue)
	}
}

// A cash value table needs no nonforfeiture basis: lapses take it. Term cover has no cash value from its
// end. Lapses are paid at τ = 0.5, half way between the cash values at the
// start and the end of the month: without interpolate, both the year's
// share, so the first month of a year is not blended with the year before.
func TestTraditionalTableWithoutNonforfeiture(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	e, err := NewEngine(b, Config{Product: ProductTerm, HorizonMonths: 60})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{0.05, 0.10, 0.15}}}); err != nil {
		t.Fatal(err)
	}
	mp := multiPay()
	mp.Traditional.CoverageYears, mp.PayYears, mp.DurationMonths = 3, 3, 6
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	for m, want := range map[int]float64{0: 50, 5: 50, 6: 100, 17: 100, 18: 150, 28: 150, 29: 0} {
		if c.CashValue[m] != want {
			t.Errorf("month %d (policy month %d): cash value %v, want %v", m, 6+m, c.CashValue[m], want)
		}
	}
	if !near(c.Surrenders[6], c.Lapses[6]*100, 1e-12) {
		t.Errorf("month 6: surrenders %v", c.Surrenders[6])
	}
	if !near(c.Surrenders[5], c.Lapses[5]*50, 1e-12) {
		t.Errorf("month 5, the last of policy year 1: surrenders %v, want %v", c.Surrenders[5], c.Lapses[5]*50)
	}
	if r.Summary.OpeningCashValue != 50 { // the valuation date is in policy year 1
		t.Errorf("opening cash value %v, want 50", r.Summary.OpeningCashValue)
	}
}

// WL B6: a share of face by policy year without interpolate holds for every
// point of its policy year: shares 10/20/30% of 100,000 pay a lapse 10,000
// in policy months 1–12, 20,000 in 13–24 (none blended in month 13) and
// 30,000 from 25, at τ; the month-end cash value of month 12 is year 1's.
// With interpolate, unchanged: linear between the year-ends.
func TestPctOfFaceStepHoldsForItsYear(t *testing.T) {
	for _, interp := range []bool{false, true} {
		e := tradEngine(t, 48)
		if err := e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{0.10, 0.20, 0.30}, Interpolate: interp}}); err != nil {
			t.Fatal(err)
		}
		mp := ModelPoint{ID: "s", IssueAge: 40, Face: 100000, PolicyCount: 100, PremiumMode: Annual, PayYears: 20, ModalPremium: 1500}
		c := project(t, e, mp).Flows
		for m := 0; m < 48; m++ {
			got := c.Surrenders[m] / c.Lapses[m]
			want := []float64{10000, 20000, 30000}[min(m/12, 2)]
			if interp {
				share := func(s int) float64 { // the share s months from issue
					y := s / 12
					lo, hi := 0.0, []float64{0.10, 0.20, 0.30}[min(y, 2)]
					if y > 0 {
						lo = []float64{0.10, 0.20, 0.30}[min(y-1, 2)]
					}
					return lo + float64(s%12)/12*(hi-lo)
				}
				want = 100000 * (0.5*share(m) + 0.5*share(m+1))
			}
			if !near(got, want, 1e-9) {
				t.Fatalf("interpolate %v: policy month %d: lapse value %v, want %v", interp, m+1, got, want)
			}
		}
		if !interp && (c.CashValue[11] != 10000 || c.CashValue[12] != 20000) {
			t.Errorf("month-end cash values %v, %v; want 10,000 at the end of year 1, 20,000 a month on", c.CashValue[11], c.CashValue[12])
		}
	}
}

func TestTraditionalCashValueBasisErrors(t *testing.T) {
	e := tradEngine(t, 12)
	for _, tc := range []struct {
		paid CashValue
		want string
	}{
		{SurrenderValue{}, "needs an account value"},
		{GreatestOf{Of: []CashValue{NonforfeitureMinimum{}, GuaranteedMinimum{PremiumPct: 0.9}}}, "needs an account value"},
		{PctOfFace{}, "share of face"},
		{nil, "give the cash value paid"},
	} {
		if err := e.SetCashValueBasis(CashValueBasis{Paid: tc.paid}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: error %v, want %q", tc.paid, err, tc.want)
		}
	}
	if err := e.SetCashValueBasis(CashValueBasis{Paid: NonforfeitureMinimum{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Project(multiPay()); err == nil || !strings.Contains(err.Error(), "needs a nonforfeiture basis") {
		t.Errorf("no nonforfeiture basis: error %v", err)
	}
}

// The liability basis' cash_values set what lapses take; an engine-wide
// cash value basis overrides them.
func TestTraditionalCashValuesFromBasis(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	tbl := func(x float64) *assumptions.CashValueSpec {
		return &assumptions.CashValueSpec{Kind: assumptions.CVPctOfFace, ByPolicyYear: []float64{x}}
	}
	// Two unlabelled tables: they are numbered so their names are unique.
	b.CashValues = assumptions.Flat(&assumptions.CashValueSpec{Kind: assumptions.CVGreatestOf, Of: []*assumptions.CashValueSpec{tbl(0.05), tbl(0.08)}})
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Project(multiPay())
	if err != nil {
		t.Fatal(err)
	}
	if r.Flows.CashValue[3] != 80 || !near(r.Flows.Surrenders[3], r.Flows.Lapses[3]*80, 1e-12) {
		t.Errorf("from the basis: cash value %v, surrenders %v", r.Flows.CashValue[3], r.Flows.Surrenders[3])
	}
	if err := e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{0.01}}}); err != nil {
		t.Fatal(err)
	}
	if r, _ = e.Project(multiPay()); r.Flows.CashValue[3] != 10 {
		t.Errorf("overridden: cash value %v, want 10", r.Flows.CashValue[3])
	}

	// A bad spec is an error when the engine is made.
	b.CashValues = assumptions.Flat(&assumptions.CashValueSpec{Kind: "surrender_value"})
	if _, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "surrender_value") {
		t.Errorf("bad spec: error %v", err)
	}
}
