package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Premium tax is a share of each premium, paid with it, and part of expenses.
func TestPremiumTaxTraditional(t *testing.T) {
	b := commissionBasis(t)
	b.PremiumTax = assumptions.Flat(0.0235)
	mp := ModelPoint{ID: "tax", IssueAge: 40, Face: 10000, PolicyCount: 2, PremiumMode: Annual, PayYears: 5, ModalPremium: 100}
	r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	pvExp, pvNet := 0.0, 0.0
	for m := 0; m < c.Len(); m++ {
		if !near(c.PremiumTax[m], 0.0235*c.Premiums[m], 1e-12) ||
			!near(c.Expenses[m], c.MaintenanceExpenses[m]+c.PremiumExpenses[m]+c.PremiumTax[m]+c.AcquisitionExpenses[m], 1e-12) {
			t.Fatalf("month %d: premium %v tax %v expenses %v", m, c.Premiums[m], c.PremiumTax[m], c.Expenses[m])
		}
		pvExp += (c.MaintenanceExpenses[m] + c.PremiumExpenses[m] + c.PremiumTax[m] + c.AcquisitionExpenses[m]) * c.Discount[m]
		pvNet += c.PVNet(m)
	}
	if c.PremiumTax[0] == 0 || c.PremiumTax[12] == 0 || c.PremiumTax[60] != 0 {
		t.Fatalf("premium tax %v %v %v", c.PremiumTax[0], c.PremiumTax[12], c.PremiumTax[60])
	}
	if !near(r.PV.Expenses, pvExp, 1e-9) || !near(pvNet, r.PV.Premiums-r.PV.Total(), 1e-9) {
		t.Fatalf("PV expenses %v want %v; net %v want %v", r.PV.Expenses, pvExp, pvNet, r.PV.Premiums-r.PV.Total())
	}

	// Without the tax, everything else is unchanged.
	b.PremiumTax = assumptions.Varying[float64]{}
	r0, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m < c.Len(); m++ {
		if !near(r0.Flows.Expenses[m], c.Expenses[m]-c.PremiumTax[m], 1e-12) ||
			r0.Flows.Commissions[m] != c.Commissions[m] || r0.Flows.PremiumTax[m] != 0 {
			t.Fatalf("month %d: the premium tax changed other expenses", m)
		}
	}
}

func avExpenseBasis(t *testing.T) *assumptions.Basis {
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate = 0.05
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
	b.ExpenseInflation = assumptions.Flat(0.03)
	b.ExpensePerPolicyPA = assumptions.Flat(120.0)
	b.ExpensePctPremium = assumptions.Flat(0.02)
	b.ExpensePctAV = assumptions.Flat(0.003)
	b.PremiumTax = assumptions.Flat(0.0235)
	b.AcqPerPolicy = assumptions.Flat(100.0)
	b.AcqPer1000Face = assumptions.Flat(1.0)
	b.AcqPctFirstYear = assumptions.Flat(0.10)
	b.CommissionUpfront = assumptions.Flat(0.50)
	b.CommissionUpfrontPctAV = assumptions.Flat(0.01)
	b.CommissionTrail = assumptions.Flat([]float64{0.03})
	b.CommissionTrailPctAV = assumptions.Flat([]float64{0.0025, 0.005})
	return b
}

// Account value contracts pay commissions and expenses on premiums, policies
// and the account value at the start of the month, all at τ. They are the
// company's costs: the account value is the same without them.
func TestAccountValueExpenses(t *testing.T) {
	const n = 60
	e, err := NewEngine(avExpenseBasis(t), Config{Product: ProductWholeLife, HorizonMonths: n})
	if err != nil {
		t.Fatal(err)
	}
	c := AccountValueContract{
		ModelPoint:    ModelPoint{ID: "ul", IssueAge: 45, PolicyCount: 10, Face: 50000, PremiumMode: Monthly, PayYears: 3, ModalPremium: 200},
		AccountValues: map[string]float64{},
		DBOption:      DBLevel,
	}
	avb := fixedOnly(0.04)
	avb.COIPer1000 = coiScale()
	avb.PolicyFee = 60
	r, err := e.ProjectAccountValue(c, avb)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	idx := func(m int) float64 { return math.Pow(1.03, float64(m)/12) }
	pvExp, pvComm := 0.0, 0.0
	for m := 0; m < n; m++ {
		py := m/12 + 1
		lives, av, prem := f.InForce[m], f.Total.AVStart[m], f.Total.Premiums[m]
		upfront, trail, acq := 0.0, 0.0, 0.0
		switch {
		case py == 1:
			upfront, acq = 0.5*prem+0.01*av/12, 0.10*prem
		case py == 2:
			trail = 0.03*prem + 0.0025*av/12
		default:
			trail = 0.03*prem + 0.005*av/12
		}
		if m == 0 {
			acq += lives * (100 + 1*50)
		}
		maint := lives*10*idx(m) + 0.003*av/12
		tol := 1e-9 * math.Max(1, av)
		if !near(f.CommissionsUpfront[m], upfront, tol) || !near(f.CommissionsTrail[m], trail, tol) ||
			!near(f.Commissions[m], upfront+trail, tol) || !near(f.AcquisitionExpenses[m], acq, tol) ||
			!near(f.MaintenanceExpenses[m], maint, tol) || !near(f.PremiumExpenses[m], 0.02*prem, tol) ||
			!near(f.PremiumTax[m], 0.0235*prem, tol) ||
			!near(f.Expenses[m], maint+0.02*prem+0.0235*prem+acq, tol) {
			t.Fatalf("month %d: upfront %v/%v trail %v/%v acquisition %v/%v maintenance %v/%v", m,
				f.CommissionsUpfront[m], upfront, f.CommissionsTrail[m], trail, f.AcquisitionExpenses[m], acq, f.MaintenanceExpenses[m], maint)
		}
		pvExp += f.Expenses[m] * f.Discount[m]
		pvComm += f.Commissions[m] * f.Discount[m]
	}
	if f.Total.Premiums[0] <= 0 || f.Total.AVStart[13] <= 0 || f.Total.Premiums[40] != 0 || f.CommissionsTrail[40] <= 0 {
		t.Fatal("the test does not exercise premiums, AV and AV trail after premiums stop")
	}
	if !near(r.PV.Expenses, pvExp, 1e-6) || !near(r.PV.Commissions, pvComm, 1e-6) {
		t.Fatalf("PV expenses %v want %v, commissions %v want %v", r.PV.Expenses, pvExp, r.PV.Commissions, pvComm)
	}

	// The same contract with no expenses has the same account value.
	plain, err := NewEngine(func() *assumptions.Basis {
		b := basisWith(flatTable(t, 0.01))
		b.DiscountRate = 0.05
		b.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
		return b
	}(), Config{Product: ProductWholeLife, HorizonMonths: n})
	if err != nil {
		t.Fatal(err)
	}
	r0, err := plain.ProjectAccountValue(c, avb)
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m < n; m++ {
		if r0.Flows.Total.AVEnd[m] != f.Total.AVEnd[m] || r0.Flows.DeathBenefits[m] != f.DeathBenefits[m] || r0.Flows.Expenses[m] != 0 || r0.Flows.Commissions[m] != 0 {
			t.Fatalf("month %d: expenses changed the account value or benefits", m)
		}
	}
	if r0.PV.Fees != r.PV.Fees || r0.PV.COI != r.PV.COI {
		t.Fatal("expenses changed the account value charges")
	}
}

// SPEC_30c Part 2: commissions and a premium load split at target split
// the premium each payer pays, then scale by persistency. A planned
// premium of 8,000 a year (monthly), a target of 4,000 and persistency 0.5:
// commissions of 80% up to target and 3% above are
// (4,000 × 0.80 + 4,000 × 0.03) × 0.5 = 1,660 a year per policy, not 3,200
// on the 4,000 average; a load of 7.5% up to target and 3.5% above is
// (300 + 140) × 0.5 = 220, not 300.
func TestTargetSplitOnPayers(t *testing.T) {
	b := loadSplit(ulTestBasis(t, 0, 0), []float64{0.075}, []float64{0.035})
	u := b.UniversalLife
	u.CommissionUpToTarget, u.CommissionExcess = assumptions.Flat([]float64{0.80}), assumptions.Flat([]float64{0.03})
	u.PremiumPersistency = assumptions.Flat([]float64{0.5})
	mp := ulPoint(0, 0)
	mp.PremiumMode, mp.ModalPremium, mp.UniversalLife.TargetPremium = Monthly, 8000.0/12, 4000
	f := projectUL(t, mp, b, 24).Flows
	for y := range 2 {
		var comm, load float64
		for m := 12 * y; m < 12*y+12; m++ {
			if f.InForce[m] != 10 {
				t.Fatalf("month %d: in force %v, want 10", m+1, f.InForce[m])
			}
			comm += f.Commissions[m] / 10
			load += f.FrontEndLoads[m] / 10
		}
		if !near(comm, 1660, 1e-9) || !near(load, 220, 1e-9) {
			t.Errorf("policy year %d: commissions %v, load %v per policy; want 1,660 and 220", y+1, comm, load)
		}
	}
}
