package projection

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// maturityEngine is a whole life engine on a flat q of 5%, lapses of 10%
// (on risingNF's values), maturing at age.
func maturityEngine(t *testing.T, age float64) *Engine {
	t.Helper()
	b := basisWith(flatTable(t, 0.05))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	b.MaturityAge = assumptions.Flat(age)
	if err := CheckBasis(ProductWholeLife, b); err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(risingNF{})
	return e
}

// The policies in force at the end of the month before the anniversary at
// maturity_age are paid the face as Maturities (inside
// Surrenders) and leave; that month has no lapses.
func TestMaturityAgePaysTheFace(t *testing.T) {
	e := maturityEngine(t, 100)
	mp := ModelPoint{ID: "m", IssueAge: 90, Face: 1000, FaceGrowth: 0.02, PolicyCount: 3,
		PremiumMode: Annual, PayYears: 10, ModalPremium: 80}
	c := project(t, e, mp).Flows
	const last = 119 // policy month 119: the anniversary at 100 ends it
	if c.Lapses[last] != 0 {
		t.Fatalf("lapses in the maturity month %v, want 0", c.Lapses[last])
	}
	stay := c.InForce[last] - c.Deaths[last]
	if want := stay * c.Face[last]; !near(c.Maturities[last], want, 1e-9) || c.Maturities[last] <= 0 {
		t.Fatalf("maturities %v, want %v", c.Maturities[last], want)
	}
	if !near(c.Surrenders[last], c.Maturities[last], 1e-9) { // no lapses that month, so only the maturities
		t.Fatalf("surrenders %v, maturities %v", c.Surrenders[last], c.Maturities[last])
	}
	for m := last + 1; m < 240; m++ {
		if c.InForce[m] != 0 || c.DeathBenefits[m] != 0 || c.Premiums[m] != 0 {
			t.Fatalf("month %d after maturity: in force %v, deaths %v, premiums %v", m, c.InForce[m], c.DeathBenefits[m], c.Premiums[m])
		}
	}
	for m := 0; m < last; m++ {
		if c.Maturities[m] != 0 {
			t.Fatalf("maturities in month %d: %v", m, c.Maturities[m])
		}
	}
	// Without a maturity age the same policy runs on and pays no maturities.
	c0 := project(t, maturityEngine(t, 0), mp).Flows
	if c0.InForce[last+1] <= 0 || c0.Maturities[last] != 0 {
		t.Fatalf("no maturity age: in force %v, maturities %v", c0.InForce[last+1], c0.Maturities[last])
	}
	for m := 0; m < last; m++ {
		if c0.Surrenders[m] != c.Surrenders[m] || c0.DeathBenefits[m] != c.DeathBenefits[m] {
			t.Fatalf("month %d: flows before maturity differ", m)
		}
	}
}

// A record at or past its maturity age at the valuation date is an error;
// so is a maturity age on a product that does not take one.
func TestMaturityAgeErrors(t *testing.T) {
	e := maturityEngine(t, 100)
	mp := ModelPoint{ID: "old", IssueAge: 99, DurationMonths: 12, Face: 1000, PolicyCount: 1, PremiumMode: Single, PayYears: 1, ModalPremium: 900}
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "maturity_age") {
		t.Fatalf("err %v, want a maturity_age error", err)
	}
	b := basisWith(flatTable(t, 0.05))
	b.MaturityAge = assumptions.Flat(100.0)
	if err := CheckBasis(ProductTerm, b); err == nil || !strings.Contains(err.Error(), "maturity_age") {
		t.Fatalf("term with maturity_age: err %v", err)
	}
}

// lapse.on_due_date is for the traditional products only.
func TestLapseOnDueDateProducts(t *testing.T) {
	b := basisWith(flatTable(t, 0.05))
	b.LapseBeforePremium = true
	for _, p := range []string{ProductWholeLife, ProductPreneed, ProductTerm, ProductEndowment} {
		if err := CheckBasis(p, b); err != nil && !strings.Contains(err.Error(), "needs") {
			t.Fatalf("%s: %v", p, err)
		}
	}
	for _, p := range []string{ProductFDA, ProductUL, ProductSPIA, ProductISWL} {
		if err := CheckBasis(p, b); err == nil || !strings.Contains(err.Error(), "lapse.on_due_date") {
			t.Fatalf("%s: err %v, want lapse.on_due_date refused", p, err)
		}
	}
}

// A participating whole life policy maturing at maturity_age is settled in
// full: every survivor is paid the face, its PUA
// face and its accumulations (the dividend declared then in cash), the
// credits held to the next anniversary are paid then, and no flow follows.
func TestParMaturityAgeSettles(t *testing.T) {
	b := writeBasis(t, "liability_assumptions_wl_par.yaml", "maturity_age: 100\ndividends:\n"+
		"  premium_credit_on_exit: next_anniversary\n", nil)
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 600, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(risingNF{})
	matured := 0
	for _, mp := range parCells(t) {
		if mp.Traditional.CoverageToAge > 0 {
			continue // cover ends first
		}
		c := project(t, e, mp).Flows
		p := c.Par
		T := slices.IndexFunc(c.Maturities, func(x float64) bool { return x != 0 })
		if T < 0 {
			continue // matures after the horizon
		}
		matured++
		stay := c.InForce[T] - c.Deaths[T]
		pua := p.PUAFace[T] - p.PUADeathBenefits[T]
		acc := p.AccumulationPayouts[T] - p.AccumulationDeathPayouts[T] - c.PartialWithdrawals[T]
		if want := stay*c.Face[T] + pua + acc; !relNear(c.Maturities[T], want, 1e-12) || c.Lapses[T] != 0 {
			t.Fatalf("%s month %d: maturities %v, want %v (face on %v, PUA %v, accumulations %v); lapses %v",
				mp.ID, T+1, c.Maturities[T], want, stay, pua, acc, c.Lapses[T])
		}
		if p.DividendsToPUA[T] != 0 || p.PUAPurchased[T] != 0 || p.Accumulations[T] != 0 {
			t.Fatalf("%s month %d: additions %v bought, accumulations %v left", mp.ID, T+1, p.PUAPurchased[T], p.Accumulations[T])
		}
		for m := T + 1; m < 600; m++ {
			for name, x := range map[string]float64{"premiums": c.Premiums[m], "death benefits": c.DeathBenefits[m], "surrenders": c.Surrenders[m],
				"cash dividends": p.DividendsCash[m], "dividends": p.Dividends[m], "PUA face": p.PUAFace[m], "accumulations": p.Accumulations[m],
				"cash value in force": c.CashValueInForce[m], "expenses": c.Expenses[m]} {
				if x != 0 {
					t.Fatalf("%s month %d, after maturity in month %d: %s %v", mp.ID, m+1, T+1, name, x)
				}
			}
		}
	}
	if matured < 5 {
		t.Fatalf("%d cells matured", matured)
	}
}

// A participating policy's tables are checked to its last month in force:
// with a maturity age, tables need not reach beyond it, whatever the
// horizon.
func TestParTablesCheckedToMaturity(t *testing.T) {
	var cv strings.Builder
	cv.WriteString("attained_age,rate\n")
	for a := 0; a <= 100; a++ {
		cv.WriteString(itoa(a) + ",0.5\n")
	}
	body := "dividends:\n  pua_cash_value_rate: {table: cv_to_100.csv}\n"
	tables := map[string]string{"cv_to_100.csv": cv.String()}
	cell := parCells(t)[9] // PAR_SP_F65: 71 at the valuation date, 121 at the horizon's end
	vd := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	for _, age := range []int{0, 100} {
		b := writeBasis(t, "liability_assumptions_wl_par.yaml", body+fmt.Sprintf("maturity_age: %d\n", age), tables)
		if age == 0 {
			b = writeBasis(t, "liability_assumptions_wl_par.yaml", body, tables)
		}
		e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 600, ValuationDate: vd})
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.Project(cell)
		if age == 0 && (err == nil || !strings.Contains(err.Error(), "PUA cash value rate")) {
			t.Fatalf("no maturity age: err %v, want the table's age range", err)
		}
		if age == 100 && err != nil {
			t.Fatalf("maturity age 100: %v", err)
		}
	}
}
