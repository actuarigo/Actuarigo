package projection

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Commission chargebacks (expenses.go).

func chargebacks(base assumptions.ChargebackBase, death, lapse []float64) *assumptions.Chargebacks {
	return &assumptions.Chargebacks{Base: assumptions.Flat(base), Death: assumptions.Flat(death), Lapse: assumptions.Flat(lapse)}
}

// cbNear compares a and b to the larger of 1 and |b|.
func cbNear(a, b float64) bool { return math.Abs(a-b) <= 1e-12*math.Max(1, math.Abs(b)) }

// A single-premium FDA issued at the projection start pays 5% upfront on
// its 1,000 premium: 50 per policy. Each exit in policy year 1 is charged
// back 100% of that, in year 2 50%, and from year 3 nothing (the vector's
// last rate does not repeat).
func TestChargebacksSinglePremiumFDA(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.10, 0.03, nil, assumptions.AVMinimumCashValue{})
	b.CommissionUpfront = assumptions.Flat(0.05)
	b.Chargebacks = chargebacks(assumptions.ChargebackUpfront, []float64{1, 0.5}, []float64{1, 0.5})
	r, err := Project(fdaPoint(0, 0), b, Config{Product: ProductFDA, HorizonMonths: 48})
	if err != nil {
		t.Fatal(err)
	}
	f := &r.Flows
	if !f.Chargebacks || f.Commissions[0] != 500 {
		t.Fatalf("chargebacks %v, commissions %v", f.Chargebacks, f.Commissions[0])
	}
	pv := 0.0
	for m := range 48 {
		rate := map[int]float64{1: 1, 2: 0.5}[m/12+1]
		want := (f.Deaths[m] + f.Lapses[m]) * rate * 50
		if !cbNear(f.CommissionChargebacks[m], want) || f.CommissionBasePerPolicy[m] != 50 ||
			f.ChargebackRateDeath[m] != rate || f.ChargebackRateLapse[m] != rate {
			t.Fatalf("month %d: chargeback %v (want %v), base %v, rates %v %v", m, f.CommissionChargebacks[m], want,
				f.CommissionBasePerPolicy[m], f.ChargebackRateDeath[m], f.ChargebackRateLapse[m])
		}
		if m < 24 && want <= 0 {
			t.Fatalf("month %d: no exits to charge back", m)
		}
		pv += f.CommissionChargebacks[m] * f.Discount[m]
	}
	if !cbNear(r.PV.CommissionChargebacks, pv) || !cbNear(r.PV.NetCommissions(), r.PV.Commissions-pv) {
		t.Fatalf("PV chargebacks %v, want %v", r.PV.CommissionChargebacks, pv)
	}
}

// Base all charges back trail commissions too; base upfront only policy
// year 1's. A whole life policy pays 20 a month for 5 years, 50% upfront,
// 10% in year 2 and 5% after; lapses are charged back 100% in years 1 to 3.
func TestChargebacksBaseAll(t *testing.T) {
	for _, base := range []assumptions.ChargebackBase{assumptions.ChargebackAll, assumptions.ChargebackUpfront} {
		b := basisWith(flatTable(t, 0.01))
		b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
		b.CommissionUpfront = assumptions.Flat(0.5)
		b.CommissionTrail = assumptions.Flat([]float64{0.10, 0.05})
		b.Chargebacks = chargebacks(base, nil, []float64{1, 1, 1})
		r, err := Project(multiPay(), b, Config{Product: ProductWholeLife, HorizonMonths: 72})
		if err != nil {
			t.Fatal(err)
		}
		f := &r.Flows
		paid := 0.0
		for m := range 72 {
			y := m/12 + 1
			if m < 60 && (y == 1 || base == assumptions.ChargebackAll) {
				paid += 20 * map[int]float64{1: 0.5, 2: 0.10}[y]
				if y > 2 {
					paid += 20 * 0.05
				}
			}
			rate := 0.0
			if y <= 3 {
				rate = 1
			}
			if !cbNear(f.CommissionBasePerPolicy[m], paid) || !cbNear(f.CommissionChargebacks[m], f.Lapses[m]*rate*paid) {
				t.Fatalf("%s month %d: base %v (want %v), chargeback %v (want %v)", base, m, f.CommissionBasePerPolicy[m], paid,
					f.CommissionChargebacks[m], f.Lapses[m]*rate*paid)
			}
		}
		if base == assumptions.ChargebackAll && !cbNear(paid, 120+24+36) {
			t.Fatalf("base all paid %v", paid)
		}
		if f.CommissionChargebacks[40] != 0 || f.Deaths[40] == 0 {
			t.Fatal("no death vector: deaths carry no chargeback, and nothing after the lapse vector ends")
		}
	}
}

// A policy in force at the projection start has paid commission already:
// rebuilt from its premiums, or its record's commission_paid.
func TestChargebacksInForceRebuild(t *testing.T) {
	// FDA, single premium paid 6 months ago: 50 per policy.
	b := fdaTestBasis(t, 0.01, 0.10, 0.03, nil, assumptions.AVMinimumCashValue{})
	b.CommissionUpfront = assumptions.Flat(0.05)
	b.Chargebacks = chargebacks(assumptions.ChargebackUpfront, []float64{1}, []float64{1})
	for _, c := range []struct {
		paid *float64
		want float64
	}{{nil, 50}, {ptr(80.0), 80}, {ptr(0.0), 0}} {
		mp := fdaPoint(6, 1000)
		mp.CommissionPaid = c.paid
		r, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 12})
		if err != nil {
			t.Fatal(err)
		}
		f := &r.Flows
		if f.CommissionBasePerPolicy[0] != c.want || !cbNear(f.CommissionChargebacks[3], (f.Deaths[3]+f.Lapses[3])*c.want) {
			t.Errorf("commission_paid %v: base %v, want %v", c.paid, f.CommissionBasePerPolicy[0], c.want)
		}
		if f.CommissionChargebacks[6] != 0 { // policy year 2: the vector has ended
			t.Errorf("commission_paid %v: chargeback in year 2", c.paid)
		}
	}

	// Whole life, 18 months in, base all: 12 × 10 + 6 × 2 rebuilt, then 2
	// more in the first month projected.
	wl := basisWith(flatTable(t, 0.01))
	wl.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	wl.CommissionUpfront = assumptions.Flat(0.5)
	wl.CommissionTrail = assumptions.Flat([]float64{0.10})
	wl.Chargebacks = chargebacks(assumptions.ChargebackAll, nil, []float64{1, 1})
	mp := multiPay()
	mp.DurationMonths = 18
	r, err := Project(mp, wl, Config{Product: ProductWholeLife, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Flows.CommissionBasePerPolicy[0]; !cbNear(got, 134) {
		t.Fatalf("rebuilt base %v, want 134", got)
	}

	// commission_paid on a line without chargebacks, or negative, is an error.
	mp = fdaPoint(6, 1000)
	mp.CommissionPaid = ptr(10.0)
	nb := fdaTestBasis(t, 0.01, 0.10, 0.03, nil, assumptions.AVMinimumCashValue{})
	if _, err := Project(mp, nb, Config{Product: ProductFDA, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "commissions.chargebacks") {
		t.Errorf("commission_paid without chargebacks: %v", err)
	}
	mp.CommissionPaid = ptr(-1.0)
	if _, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "negative") {
		t.Errorf("negative commission_paid: %v", err)
	}
}

// An extended term election is a lapse of the premium-paying policy, so it
// is charged back.
func TestChargebacksETIElectionIsALapse(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	b.ETIElection = assumptions.Flat(1.0)
	b.CommissionUpfront = assumptions.Flat(0.5)
	b.Chargebacks = chargebacks(assumptions.ChargebackUpfront, []float64{1}, []float64{1})
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(etiNF{cv: 7.8125, eti: linearETI{perMonth: 0.0009765625, endow: 0.5, end: 4000}})
	r, err := e.Project(multiPay())
	if err != nil {
		t.Fatal(err)
	}
	f := &r.Flows
	for m := range 12 {
		want := (f.Deaths[m] + f.Lapses[m]) * f.CommissionBasePerPolicy[m]
		if f.ETI.Elections[m] <= 0 || !cbNear(f.CommissionChargebacks[m], want) {
			t.Fatalf("month %d: elections %v, chargeback %v, want %v", m, f.ETI.Elections[m], f.CommissionChargebacks[m], want)
		}
	}
}

// Under lapse.on_due_date: before_premium a premium month's lapses leave
// before it: the month's commission is paid by the rest (the base per policy
// adds it over them), and the lapses are charged back on the base before it.
func TestChargebacksLapsesBeforePremium(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	b.CommissionUpfront = assumptions.Flat(0.5)
	b.Chargebacks = chargebacks(assumptions.ChargebackUpfront, []float64{1}, []float64{1})
	b.LapseBeforePremium = true
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Project(multiPay())
	if err != nil {
		t.Fatal(err)
	}
	f := &r.Flows
	base := 0.0 // the base per policy, by hand
	for m := range 24 {
		last := base
		paid := f.CommissionsUpfront[m]
		if m < 12 {
			base += paid / (f.InForce[m] - f.Lapses[m]) // every month is a premium month
		}
		want := (f.Deaths[m]*base + f.Lapses[m]*last)
		if m >= 12 {
			want = 0 // the vectors end with policy year 1
		}
		if !cbNear(f.CommissionBasePerPolicy[m], base) || !cbNear(f.CommissionChargebacks[m], want) || m < 12 && paid <= 0 {
			t.Fatalf("month %d: base %v, want %v; chargeback %v, want %v", m, f.CommissionBasePerPolicy[m], base, f.CommissionChargebacks[m], want)
		}
	}
}

// Gross commissions less chargebacks are the net commissions in every
// month, and the net cash flow, PVs and aggregate take the net.
func TestChargebacksNetIdentity(t *testing.T) {
	b := ulTestBasis(t, 0.002, 0.06)
	b.CommissionTrailPctAV = assumptions.Flat([]float64{0.0025})
	b.Chargebacks = chargebacks(assumptions.ChargebackAll, []float64{1, 0.8, 0.6}, []float64{1, 0.8, 0.6, 0.4})
	r := projectUL(t, ulPoint(0, 0), b, 120)
	nb := ulTestBasis(t, 0.002, 0.06)
	nb.CommissionTrailPctAV = b.CommissionTrailPctAV
	gross := projectUL(t, ulPoint(0, 0), nb, 120)
	f, g := &r.Flows, &gross.Flows
	agg := NewAggregate(120)
	agg.AddPolicy(f, r.Summary)
	any := false
	for m := range 120 {
		cb := f.CommissionChargebacks[m]
		any = any || cb > 0
		if f.Commissions[m]-cb != f.NetCommissions(m) || f.Commissions[m] != g.Commissions[m] {
			t.Fatalf("month %d: gross %v (without chargebacks %v), chargebacks %v, net %v", m, f.Commissions[m], g.Commissions[m], cb, f.NetCommissions(m))
		}
		if !cbNear(f.Net(m), g.Net(m)+cb) || !cbNear(agg.Net(m), f.Net(m)) || agg.CommissionChargebacks[m] != cb {
			t.Fatalf("month %d: net %v, without chargebacks %v, aggregate %v", m, f.Net(m), g.Net(m), agg.Net(m))
		}
		if m >= 48 && cb != 0 {
			t.Fatalf("month %d: chargeback after the vectors end", m)
		}
	}
	if !any || !agg.Chargebacks {
		t.Fatal("no chargebacks")
	}
	if !cbNear(r.PV.Total(), gross.PV.Total()-r.PV.CommissionChargebacks) || r.PV.Net().CommissionChargebacks != r.PV.CommissionChargebacks {
		t.Fatalf("PV outgo %v, without chargebacks %v, PV chargebacks %v", r.PV.Total(), gross.PV.Total(), r.PV.CommissionChargebacks)
	}
}

// Without a chargebacks block nothing is charged back.
func TestNoChargebacks(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.10, 0.03, nil, assumptions.AVMinimumCashValue{})
	b.CommissionUpfront = assumptions.Flat(0.05)
	r, err := Project(fdaPoint(0, 0), b, Config{Product: ProductFDA, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	if r.Flows.Chargebacks || r.PV.CommissionChargebacks != 0 {
		t.Fatal("chargebacks without the block")
	}
	for m := range 24 {
		if r.Flows.CommissionChargebacks[m] != 0 || r.Flows.CommissionBasePerPolicy[m] != 0 {
			t.Fatalf("month %d: chargeback columns set", m)
		}
	}
}
