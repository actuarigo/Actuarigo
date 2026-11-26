package projection

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// SPEC_L1: the in-force premiums_paid, the total of the base policy's
// premiums paid per policy through the valuation date (PremiumsPaid,
// PremiumsPaidBefore).

func paidPtr(v float64) *float64 { return &v }

// ropPreneed is a 5-pay monthly preneed policy with ROP for 3 years, 25
// months in force (25 premiums of 10 paid).
func ropPreneed(interest float64) ModelPoint {
	return ModelPoint{ID: "rop", IssueAge: 50, Face: 1000, PolicyCount: 1, DurationMonths: 25, PremiumMode: Monthly, PayYears: 5, ModalPremium: 10,
		Traditional: TraditionalTerms{ROP: true, ROPYears: 3, ROPInterest: interest}}
}

// premiums_paid equal to the rebuilt total moves nothing; blank is the
// rebuild.
func TestPremiumsPaidEqualToRebuilt(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate = 0.05
	for _, interest := range []float64{0, 0.12} {
		mp := ropPreneed(interest)
		mp.PaidMonths = mp.DurationMonths
		rebuilt := mp.rebuiltPremiumsPaid()
		if rebuilt != 250 {
			t.Fatalf("rebuilt %v, want 250", rebuilt)
		}
		base, err := Project(mp, b, Config{Product: ProductPreneed, HorizonMonths: 60})
		if err != nil {
			t.Fatal(err)
		}
		mp.PremiumsPaid = &rebuilt
		given, err := Project(mp, b, Config{Product: ProductPreneed, HorizonMonths: 60})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(base.PV, given.PV) || !reflect.DeepEqual(base.Flows.ROPAmount, given.Flows.ROPAmount) || !reflect.DeepEqual(base.Flows.DeathBenefits, given.Flows.DeathBenefits) {
			t.Fatalf("interest %v: premiums_paid equal to the rebuilt total moved the projection", interest)
		}
	}
}

// A preneed ROP record given another total: without rop_interest its
// refund amount moves by the difference in every month; with it, the
// rebuilt accumulation scales by premiums_paid ÷ rebuilt, and the premiums
// projected do not.
func TestPremiumsPaidROP(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	base, err := Project(ropPreneed(0), b, Config{Product: ProductPreneed, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	mp := ropPreneed(0)
	mp.PremiumsPaid = paidPtr(300) // 50 more than the 25 × 10 rebuilt
	r, err := Project(mp, b, Config{Product: ProductPreneed, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	for m := range 11 { // policy months 25..35: ROP years
		if d := r.Flows.ROPAmount[m] - base.Flows.ROPAmount[m]; !near(d, 50, 1e-9) {
			t.Fatalf("month %d: ROP amount moved %v, want 50", m, d)
		}
		if !reflect.DeepEqual(r.Flows.Premiums[m], base.Flows.Premiums[m]) {
			t.Fatalf("month %d: premiums moved", m)
		}
	}

	mp = ropPreneed(0.12)
	mp.PremiumsPaid = paidPtr(300)
	r, err = Project(mp, b, Config{Product: ProductPreneed, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	g := math.Pow(1.12, 1.0/12)
	past := 0.0 // the 25 premiums before the start, accumulated to the start of policy month 25
	for m := 0; m < 25; m++ {
		past += 10 * math.Pow(g, float64(25-m))
	}
	if want := (300.0/250*past + 10) * math.Sqrt(g); !near(r.Flows.ROPAmount[0], want, 1e-9) {
		t.Fatalf("ROP amount %v, want %v", r.Flows.ROPAmount[0], want)
	}
}

// At a mid-month valuation the premium of the policy month in progress was
// paid before the start (PaidMonths = DurationMonths + 1): it is in the
// record's total, so it scales with the rest.
func TestPremiumsPaidROPMonthInProgress(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	val := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	mp := ropPreneed(0)
	mp.IssueDate = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	cfg := Config{Product: ProductPreneed, HorizonMonths: 12, ValuationDate: val}
	base, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if d, paid := base.ModelPoint.DurationMonths, base.ModelPoint.PaidMonths; d != 24 || paid != 25 {
		t.Fatalf("duration %d, paid months %d; want 24 and 25", d, paid)
	}
	mp.PremiumsPaid = paidPtr(500) // twice the 25 × 10 rebuilt (policy months 0..24)
	r, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !near(base.Flows.ROPAmount[0], 250, 1e-9) || !near(r.Flows.ROPAmount[0], 500, 1e-9) || !near(r.Flows.ROPAmount[1], 510, 1e-9) || r.Flows.Premiums[0] != 0 {
		t.Fatalf("ROP amounts %v → %v, %v; premiums in month 0 %v", base.Flows.ROPAmount[0], r.Flows.ROPAmount[0], r.Flows.ROPAmount[1], r.Flows.Premiums[0])
	}
}

// A single premium FDA in force with premiums_paid and no modal_premium
// projects as the same record with modal_premium equal to it: its minimum
// cash value is built from the premium paid.
func TestPremiumsPaidFDASinglePremium(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.05, 0.02, nil, assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.01})
	cfg := Config{Product: ProductFDA, HorizonMonths: 60}
	withPremium, err := Project(fdaPoint(24, 500), b, cfg) // the minimum binds: 875 × 1.01² > 500
	if err != nil {
		t.Fatal(err)
	}
	mp := fdaPoint(24, 500)
	mp.ModalPremium, mp.PremiumsPaid = 0, paidPtr(1000)
	withPaid, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(withPremium.PV, withPaid.PV) || !reflect.DeepEqual(withPremium.Flows.Surrenders, withPaid.Flows.Surrenders) {
		t.Fatalf("PV %+v\nwant %+v", withPaid.PV, withPremium.PV)
	}
	mp.PremiumsPaid = paidPtr(1200) // more paid: a higher minimum
	more, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !(more.Flows.Surrenders[0] > withPremium.Flows.Surrenders[0]) {
		t.Fatalf("surrenders %v, not above %v", more.Flows.Surrenders[0], withPremium.Flows.Surrenders[0])
	}
}

// An FDA in-force file with a premiums_paid column and no modal_premium
// loads on a basis with a minimum cash value.
func TestPremiumsPaidFDARead(t *testing.T) {
	basis := loadBasisFile(t, "../testdata/liability_assumptions_fda.yaml")
	l := parseLayout(t, fdaExtract+"  premiums_paid: {column: paid}\n")
	mps, rej := readRejecting(t, l, ProductFDA, "id,sex,age,date,prem,av,mcv,paid\nA,M,60,2023-03-15,,111450,,100000\n", basis)
	if len(mps) != 1 || len(rej) != 0 || mps[0].PremiumsPaid == nil || *mps[0].PremiumsPaid != 100000 {
		t.Fatalf("read %+v, rejected %+v", mps, rej)
	}
}

// The account value return of premium option reads the record's
// premiums_paid (withdrawals before the start taken as none), as
// AccountValueContract.PremiumsPaid.
func TestPremiumsPaidAVReturnOfPremium(t *testing.T) {
	e := avEngine(t, 0.01, 0)
	c, b := dbContract(100000, 10000)
	c.DBOption = DBReturnOfPremium
	c.ModelPoint.PremiumsPaid = paidPtr(2000)
	r, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	if !near(perDeath(r.Flows, 0), 100000+2000+500, 1e-9) { // and month 0's premium
		t.Fatalf("death benefit %v, want 102500", perDeath(r.Flows, 0))
	}
}

// A payout annuity's cash refund is measured against premiums_paid: a
// record with premiums_paid and no modal_premium projects as one with
// modal_premium equal to it, and a SPIA layout may map premiums_paid in
// place of modal_premium.
func TestPremiumsPaidSPIARefund(t *testing.T) {
	mp := spia(AnnuityLife, 0, 0)
	mp.Annuity.Refund, mp.DurationMonths = RefundCash, 12
	b := annuityBasis(t, 0.02)
	cfg := Config{Product: ProductSPIA, HorizonMonths: 240}
	withPremium, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	mp.ModalPremium, mp.PremiumsPaid = 0, paidPtr(100000)
	withPaid, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(withPremium.PV, withPaid.PV) || !reflect.DeepEqual(withPremium.Flows.DeathBenefits, withPaid.Flows.DeathBenefits) {
		t.Fatalf("PV %+v\nwant %+v", withPaid.PV, withPremium.PV)
	}
	mp.PremiumsPaid = paidPtr(90000) // the refund: max(0, 90,000 − payments made)
	less, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if d := withPremium.Flows.DeathBenefits[0] - less.Flows.DeathBenefits[0]; !near(d, 10000*withPremium.Flows.Deaths[0], 1e-6) {
		t.Fatalf("death benefits moved %v, want 10,000 × %v deaths", d, withPremium.Flows.Deaths[0])
	}

	layout := "name: spia\nfile: {type: delimited, header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: age}\n" +
		"  issue_date: {column: date, date_format: YYYY-MM-DD}\n  policy_count: {value: 1}\n  premium_mode: {value: single}\n  pay_years: {value: 1}\n" +
		"  annuity_form: {value: life}\n  annuity_payment: {column: pay}\n  annuity_frequency: {value: monthly}\n  premiums_paid: {column: paid}\n"
	l := parseLayout(t, layout)
	mps, rej := readRejecting(t, l, ProductSPIA, "id,sex,age,date,pay,paid\nA,M,70,2024-03-01,800,150000\nNEW,M,70,2026-02-01,800,\n", nil)
	// A new sale with neither is read at a premium of 0 (UI02_2a).
	if len(mps) != 2 || len(rej) != 0 || mps[1].ModalPremium != 0 {
		t.Fatalf("read %d, rejected %+v", len(mps), rej)
	}
}

// Two records identical but for premiums_paid are not merged; blank
// groups as before.
func TestPremiumsPaidGrouping(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate = 0.05
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	wl := func(id string, paid *float64) ModelPoint {
		return ModelPoint{ID: id, IssueAge: 50, Face: 10000, PolicyCount: 2, DurationMonths: 24, PremiumMode: Annual, PayYears: 10, ModalPremium: 400, PremiumsPaid: paid}
	}
	if n := grouped(t, e, []ModelPoint{wl("a", nil), wl("b", nil), wl("c", paidPtr(800)), wl("d", paidPtr(800)), wl("e", paidPtr(700))}); n != 3 {
		t.Fatalf("%d model points, want 3 (a+b, c+d, e)", n)
	}
}

// A new sale has paid nothing before the projection start: premiums_paid
// on one is an error.
func TestPremiumsPaidNewSale(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	mp := ModelPoint{ID: "new", IssueAge: 50, Face: 10000, PolicyCount: 1, PremiumMode: Annual, PayYears: 10, ModalPremium: 400, PremiumsPaid: paidPtr(0)}
	if _, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "premiums_paid is given, but the record is a new sale") {
		t.Fatalf("new sale with premiums_paid: %v", err)
	}
}
