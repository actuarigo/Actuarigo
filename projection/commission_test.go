package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func commissionBasis(t *testing.T) *assumptions.Basis {
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate = 0.05
	setCost(b, maintPerPolicy, 12.0)
	setCost(b, maintPremium, 0.02)
	setCost(b, acqPerPolicy, 100.0)
	setCost(b, acqPer1000Face, 1.0)
	setCost(b, acqPremium, 0.10)
	setCost(b, commFirstYear, 0.90)
	setCost(b, commRenewal, []float64{0.05, 0.02})
	return b
}

// A new policy (issued in projection month 0) pays the upfront commission and
// acquisition costs in year 1, then trail commissions; the trail's last rate
// repeats; nothing is paid once premiums stop.
func TestCommissionsAndExpenses(t *testing.T) {
	b := commissionBasis(t)
	mp := ModelPoint{ID: "new", IssueAge: 40, Face: 10000, PolicyCount: 2, PremiumMode: Annual, PayYears: 5, ModalPremium: 100}
	r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1e-9 }
	// Month 0: issue month and the first premium.
	if p := c.Premiums[0]; p != 200 ||
		!near(c.CommissionsUpfront[0], 0.9*p) || c.CommissionsTrail[0] != 0 ||
		!near(c.PremiumExpenses[0], 0.02*p) ||
		!near(c.AcquisitionExpenses[0], 0.10*p+2*(100+1*10)) ||
		!near(c.MaintenanceExpenses[0], 2*1) ||
		!near(c.Expenses[0], c.MaintenanceExpenses[0]+c.PremiumExpenses[0]+c.AcquisitionExpenses[0]) {
		t.Fatalf("month 0: %+v", []float64{c.Premiums[0], c.CommissionsUpfront[0], c.PremiumExpenses[0], c.AcquisitionExpenses[0], c.MaintenanceExpenses[0]})
	}
	for _, m := range []struct {
		month int
		trail float64
	}{{12, 0.05}, {24, 0.02}, {36, 0.02}, {48, 0.02}} {
		p := c.Premiums[m.month]
		if p <= 0 || c.CommissionsUpfront[m.month] != 0 || !near(c.CommissionsTrail[m.month], m.trail*p) ||
			c.AcquisitionExpenses[m.month] != 0 || !near(c.PremiumExpenses[m.month], 0.02*p) {
			t.Fatalf("month %d: premium %v trail %v acquisition %v", m.month, p, c.CommissionsTrail[m.month], c.AcquisitionExpenses[m.month])
		}
	}
	pvComm, pvExp, pvNet := 0.0, 0.0, 0.0
	for m := 0; m < c.Len(); m++ {
		if m%12 != 0 && (c.Commissions[m] != 0 || c.AcquisitionExpenses[m] != 0 || c.PremiumExpenses[m] != 0) {
			t.Fatalf("month %d: premium-related cost with no premium", m)
		}
		if m >= 60 && c.Commissions[m] != 0 {
			t.Fatalf("month %d: commission after premiums stopped", m)
		}
		if !near(c.Commissions[m], c.CommissionsUpfront[m]+c.CommissionsTrail[m]) {
			t.Fatalf("month %d: commissions do not add up", m)
		}
		pvComm += c.Commissions[m] * c.Discount[m]
		pvExp += (c.MaintenanceExpenses[m] + c.PremiumExpenses[m] + c.AcquisitionExpenses[m]) * c.Discount[m]
		pvNet += c.PVNet(m)
	}
	if !near(r.PV.Commissions, pvComm) || !near(r.PV.Expenses, pvExp) || !near(pvNet, r.PV.Premiums-r.PV.Total()) {
		t.Fatalf("PVs: commissions %v want %v, expenses %v want %v, net %v want %v",
			r.PV.Commissions, pvComm, r.PV.Expenses, pvExp, pvNet, r.PV.Premiums-r.PV.Total())
	}
}

// In-force business issued before the projection start has no issue month in
// the projection, but its remaining first-year premiums still carry the
// upfront commission and first-year acquisition percentage.
func TestInforceFirstYearCosts(t *testing.T) {
	b := commissionBasis(t)
	mp := ModelPoint{ID: "inf", IssueAge: 40, Face: 10000, PolicyCount: 1, PremiumMode: Monthly, PayYears: 5, ModalPremium: 10, DurationMonths: 9}
	r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	for m := 0; m < 3; m++ { // policy months 9-11: still year 1
		p := c.Premiums[m]
		if math.Abs(c.CommissionsUpfront[m]-0.9*p) > 1e-12 || math.Abs(c.AcquisitionExpenses[m]-0.1*p) > 1e-12 {
			t.Fatalf("month %d: upfront %v acquisition %v on premium %v", m, c.CommissionsUpfront[m], c.AcquisitionExpenses[m], p)
		}
	}
	if p := c.Premiums[3]; c.CommissionsUpfront[3] != 0 || math.Abs(c.CommissionsTrail[3]-0.05*p) > 1e-12 || c.AcquisitionExpenses[3] != 0 {
		t.Fatalf("policy year 2: upfront %v trail %v acquisition %v", c.CommissionsUpfront[3], c.CommissionsTrail[3], c.AcquisitionExpenses[3])
	}
}

func TestCommissionRate(t *testing.T) {
	pb := assumptions.PolicyBasis{CommissionItems: []assumptions.PolicyCostItem{
		{On: assumptions.OnPremium, Rate: 0.9, From: 1, To: 1},
		{On: assumptions.OnPremium, ByYear: assumptions.RepeatingVector{0.05, 0.02}, HasByYear: true, From: 2},
	}}
	for py, want := range map[int]float64{1: 0.9, 2: 0.05, 3: 0.02, 10: 0.02} {
		if got := pb.CommissionRate(py); got != want {
			t.Errorf("policy year %d: %v, want %v", py, got, want)
		}
	}
	if (assumptions.PolicyBasis{}).CommissionRate(5) != 0 {
		t.Error("no trail should give 0")
	}
}
