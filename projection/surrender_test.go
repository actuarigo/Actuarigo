package projection

import (
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"testing"
)

// fixedNF is a stand-in nonforfeiture basis with a constant cash value,
// so the engine's surrender mechanics can be checked by hand.
type fixedNF struct{ cash float64 }

func (f fixedNF) Label() ReserveLabel { return ReserveLabel{Product: "test"} }
func (f fixedNF) PolicyValues(mp *ModelPoint, s *NonforfeitureSchedule) error {
	for i := range s.CashValue {
		s.CashValue[i] = f.cash
	}
	s.AdjustedPremium = 1
	return nil
}

func multiPay() ModelPoint {
	return ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1, PremiumMode: Monthly, PayYears: 5, ModalPremium: 20}
}

func TestSurrenderMechanics(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 72})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(fixedNF{cash: 100})
	r, err := e.Project(multiPay())
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	qm, wm := 1-math.Pow(0.98, 1.0/12), 1-math.Pow(0.90, 1.0/12)

	// Every lapse takes $100, in the premium period and after it.
	lapses := (1 - qm) * wm
	if !near(c.Lapses[0], lapses, 1e-15) || !near(c.Surrenders[0], lapses*100, 1e-12) {
		t.Fatalf("month 0: lapses %v surrenders %v", c.Lapses[0], c.Surrenders[0])
	}
	if !near(c.DeathBenefits[1], c.InForce[1]*qm*1000, 1e-9) {
		t.Fatalf("month 1 death benefits %v", c.DeathBenefits[1])
	}
	if !near(c.Surrenders[59], c.Lapses[59]*100, 1e-9) {
		t.Fatalf("month 59: surrenders %v", c.Surrenders[59])
	}
	for m := 0; m < 71; m++ {
		if !near(c.InForce[m+1], c.InForce[m]-c.Deaths[m]-c.Lapses[m], 1e-15) {
			t.Fatalf("month %d: policies do not balance", m)
		}
	}
	// Surrenders are discounted from their timing in the month.
	pv := 0.0
	for m := 0; m < 72; m++ {
		pv += c.Surrenders[m] * c.Discount[m]
	}
	if !near(r.PV.Surrenders, pv, 1e-12) {
		t.Fatalf("PV surrenders %v, want %v", r.PV.Surrenders, pv)
	}
}

func TestSinglePayLapsesAlwaysTakeCash(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
	e, _ := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 12})
	e.SetNonforfeitureBasis(fixedNF{cash: 700})
	r, err := e.Project(ModelPoint{ID: "s", IssueAge: 60, Face: 1000, PolicyCount: 1, PremiumMode: Single, PayYears: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !near(r.Flows.Surrenders[0], r.Flows.Lapses[0]*700, 1e-12) {
		t.Fatalf("single pay: surrenders %v", r.Flows.Surrenders[0])
	}
}

func TestNoNonforfeitureBasisPaysNothing(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.2})
	e, _ := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 24})
	r, _ := e.Project(multiPay())
	if r.Flows.Lapses[0] <= 0 || r.PV.Surrenders != 0 {
		t.Fatalf("without a basis lapses should exit with nothing: lapses %v PV surr %v", r.Flows.Lapses[0], r.PV.Surrenders)
	}
}

// cashValueReserve is a stand-in reserve basis that holds the cash value in
// force.
type cashValueReserve struct{}

func (cashValueReserve) Name() string { return "test" }
func (cashValueReserve) PolicyReserves(s *Summary, cf *CashFlows) (float64, error) {
	copy(cf.Reserves, cf.CashValueInForce)
	return s.OpeningCashValue, nil
}

// The cash value in force at a month-end counts the policies at the cash
// value; the reserve basis sees it and sets the reserves and opening
// reserve.
func TestCashValueInForce(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	e, _ := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 6})
	e.SetNonforfeitureBasis(fixedNF{cash: 100})
	e.SetReserveBasis(cashValueReserve{})
	r, err := e.Project(multiPay())
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	want := c.InForce[3] * 100 // end of month 2 = start of month 3
	if !near(c.CashValueInForce[2], want, 1e-9) || c.Reserves[2] != c.CashValueInForce[2] {
		t.Fatalf("cash value in force %v, reserve %v, want %v", c.CashValueInForce[2], c.Reserves[2], want)
	}
	if r.Summary.OpeningReserve != 100 || r.Summary.ReserveMethod != "test" {
		t.Fatalf("opening reserve %v, method %q", r.Summary.OpeningReserve, r.Summary.ReserveMethod)
	}
}

// ValueNetOutgo puts each flow where the engine's PVs do: discounted at
// the engine's rate, the months add up to minus the PV of the net cash flow.
func TestValueNetOutgoMatchesPVNet(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.DiscountRate, b.LapseByPolicyYear = 0.05, assumptions.Flat([]float64{0.10})
	e, _ := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 36})
	e.SetNonforfeitureBasis(fixedNF{cash: 100})
	r, err := e.Project(multiPay())
	if err != nil {
		t.Fatal(err)
	}
	checkValueNetOutgo(t, r.Flows, 0.05)
}

func checkValueNetOutgo(t *testing.T, c CashFlows, rate float64) {
	t.Helper()
	v := math.Pow(1+rate, -1.0/12)
	got, want := 0.0, 0.0
	for m := 0; m < c.Len(); m++ {
		got += c.ValueNetOutgo(m, v) * math.Pow(v, float64(m))
		want -= c.PVNet(m)
	}
	if want == 0 || !near(got, want, 1e-9*math.Abs(want)) {
		t.Fatalf("value of net outgo %v, want %v", got, want)
	}
}
