package projection

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Return of premium paid at expiry (rop_paid_on expiry, term's default): an
// ordinary ROP term pays the face on death and the premiums paid back to
// the policies in force at the end of cover.

// ropTerm is a 20-year ROP term issued at 40: 100,000 of face at 500 a
// year, the premiums returned at the end of the 20 years.
var ropTerm = ModelPoint{ID: "rop", IssueAge: 40, Face: 100000, PolicyCount: 100, PremiumMode: Annual, PayYears: 20, ModalPremium: 500,
	Traditional: TraditionalTerms{ROP: true, ROPYears: 20, CoverageYears: 20}}

func ropBasis(t *testing.T) *assumptions.Basis {
	b := basisWith(selectTable(t))
	b.DiscountRate = 0.05
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
	return b
}

func projectROP(t *testing.T, mp ModelPoint, product string) Result {
	t.Helper()
	r, err := Project(mp, ropBasis(t), Config{Product: product, HorizonMonths: 300})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestROPAtExpiry(t *testing.T) {
	r := projectROP(t, ropTerm, ProductTerm) // rop_paid_on blank: term's default, expiry
	c := r.Flows
	// A death in policy year 5 (and any other) pays the full face.
	for m := 0; m < 240; m++ {
		if c.DeathBenefit[m] != 100000 || !near(c.DeathBenefits[m], c.Deaths[m]*100000, 1e-9) {
			t.Fatalf("month %d: death benefit %v, want the face", m, c.DeathBenefit[m])
		}
		if m < 239 && (c.Maturities[m] != 0 || c.Expiries[m] != 0) {
			t.Fatalf("month %d: a return of premium before the end of cover", m)
		}
	}
	// The survivors at the end of year 20 get the 20 premiums paid back,
	// through Maturities, inside Surrenders, and still count as expiries.
	if c.Expiries[239] <= 0 || !near(c.Maturities[239], c.Expiries[239]*20*500, 1e-6) {
		t.Fatalf("expiries %v, return of premium %v, want %v", c.Expiries[239], c.Maturities[239], c.Expiries[239]*10000)
	}
	if !near(c.Surrenders[239], c.Maturities[239]+c.fullSurrenders[239], 1e-9) || r.EndInForce != 0 {
		t.Fatalf("surrenders %v, want the return of premium %v (+ %v)", c.Surrenders[239], c.Maturities[239], c.fullSurrenders[239])
	}

	// With rop_interest, each premium accumulates to the end of cover (at
	// the start of policy year y + 1, (1.03)^(20 − y)); rop_pct scales it.
	mp := ropTerm
	mp.Traditional.ROPInterest, mp.Traditional.ROPPct = 0.03, 0.8
	ci := projectROP(t, mp, ProductTerm).Flows
	want := 0.0
	for y := 0; y < 20; y++ {
		want += 500 * math.Pow(1.03, float64(20-y))
	}
	if !near(ci.Maturities[239]/ci.Expiries[239], 0.8*want, 1e-6) {
		t.Fatalf("return per policy %v, want 0.8 × %v", ci.Maturities[239]/ci.Expiries[239], want)
	}
	if ci.DeathBenefit[100] != 100000 {
		t.Fatalf("death benefit %v with rop_interest", ci.DeathBenefit[100])
	}

	// rop_paid_on death is the preneed behaviour: the accumulated premiums
	// on death in the ROP years and nothing at expiry, as a product whose
	// default it is (preneed) projects the same policy.
	death := ropTerm
	death.Traditional.ROPPaidOn = ROPOnDeath
	d := projectROP(t, death, ProductTerm).Flows
	wl := projectROP(t, ropTerm, ProductPreneed).Flows
	for m := 0; m < 240; m++ {
		if d.DeathBenefit[m] != d.ROPAmount[m] || d.Maturities[m] != 0 {
			t.Fatalf("death: month %d benefit %v, want the ROP amount %v", m, d.DeathBenefit[m], d.ROPAmount[m])
		}
		if d.DeathBenefits[m] != wl.DeathBenefits[m] || d.InForce[m] != wl.InForce[m] || d.Surrenders[m] != wl.Surrenders[m] || d.Expiries[m] != wl.Expiries[m] {
			t.Fatalf("death: month %d differs from the whole life default", m)
		}
	}

	// Graded: the graded face on death, the premiums at expiry.
	g := ropTerm
	g.Traditional.Graded, g.Traditional.GradedPcts = true, []float64{0.25, 0.5}
	gc := projectROP(t, g, ProductTerm).Flows
	if gc.DeathBenefit[0] != 25000 || gc.DeathBenefit[12] != 50000 || gc.DeathBenefit[24] != 100000 || gc.Maturities[239] <= 0 {
		t.Fatalf("graded: %v %v %v, return %v", gc.DeathBenefit[0], gc.DeathBenefit[12], gc.DeathBenefit[24], gc.Maturities[239])
	}
}

// In force at the projection start: the premiums paid before it are in
// the return.
func TestROPAtExpiryInForce(t *testing.T) {
	mp := ropTerm
	mp.DurationMonths = 60
	c := projectROP(t, mp, ProductTerm).Flows
	if !near(c.Maturities[179]/c.Expiries[179], 20*500, 1e-6) || c.Expiries[180] != 0 {
		t.Fatalf("return per policy %v at month 179", c.Maturities[179]/c.Expiries[179])
	}
}

func TestROPPaidOnValidation(t *testing.T) {
	for _, c := range []struct {
		name    string
		product string
		edit    func(*ModelPoint)
		want    string
	}{
		{"whole life cover", ProductTerm, func(mp *ModelPoint) {
			mp.Traditional.CoverageYears = 0
		}, "a return of premium paid at expiry needs cover that ends"}, // a term built with no cover end (the reader gives a blank one age 121)
		{"expiry on whole life", ProductWholeLife, func(mp *ModelPoint) {
			mp.Traditional.CoverageYears, mp.Traditional.ROPPaidOn = 0, ROPAtExpiry
		}, "needs cover that ends"},
		{"rop years", ProductTerm, func(mp *ModelPoint) { mp.Traditional.ROPYears = 10 }, "rop_years 10 must be the cover's 20 years"},
		{"pct on death", ProductTerm, func(mp *ModelPoint) {
			mp.Traditional.ROPPaidOn, mp.Traditional.ROPPct = ROPOnDeath, 0.5
		}, "rop_pct is the share returned at expiry"},
		{"pct on preneed", ProductPreneed, func(mp *ModelPoint) { mp.Traditional.ROPPct = 0.5 }, "rop_pct is the share returned at expiry"},
		{"rop off", ProductTerm, func(mp *ModelPoint) {
			mp.Traditional.ROP, mp.Traditional.ROPYears, mp.Traditional.ROPPaidOn = false, 0, ROPAtExpiry
		}, "rop is off, so rop_paid_on and rop_pct must be blank"},
		{"maturity age", ProductPreneed, func(mp *ModelPoint) {
			mp.Traditional.ROPPaidOn, mp.Traditional.MaturityAge = ROPAtExpiry, 55
		}, "matures at maturity_age 55"},
	} {
		mp := ropTerm
		c.edit(&mp)
		if _, err := Project(mp, ropBasis(t), Config{Product: c.product, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.want)
		}
	}
}

func TestROPPaidOnRead(t *testing.T) {
	fields := strings.NewReplacer("{value: single}", "{value: annual}", "pay_years:     {value: 1}", "pay_years:     {value: 20}").Replace(minimalFields) +
		"  coverage_years: {value: 20}\n  rop: {value: Y}\n  rop_years: {value: 20}\n  rop_interest: {value: 0}\n  rop_paid_on: {position: 7}\n  rop_pct: {position: 8}\n"
	layout := writeTemp(t, "l.yaml", "name: rop test\nfile: {type: delimited, delimiter: pipe, header: false}\n"+fields)
	l, err := LoadInforceLayout(layout)
	if err != nil {
		t.Fatal(err)
	}
	mps, err := ReadInforce(strings.NewReader("P1|1|40|20200315|100|500|expiry|0.9\nP2|1|40|20200315|100|500|death|\nP3|1|40|20200315|100|500||\n"), l, ProductTerm)
	if err != nil {
		t.Fatal(err)
	}
	if tr := mps[0].Traditional; tr.ROPPaidOn != ROPAtExpiry || tr.ROPPct != 0.9 {
		t.Errorf("P1 %+v", tr)
	}
	if tr := mps[1].Traditional; tr.ROPPaidOn != ROPOnDeath || tr.ROPPct != 0 {
		t.Errorf("P2 %+v", tr)
	}
	if tr := mps[2].Traditional; tr.ROPPaidOn != "" || tr.ROPPct != 0 {
		t.Errorf("P3 %+v", tr)
	}
	for _, c := range []struct{ row, want string }{
		{"P1|1|40|20200315|100|500|maturity|", "rop_paid_on"},
		{"P1|1|40|20200315|100|500|expiry|0", `"0" must be positive`},
		{"P1|1|40|20200315|100|500|expiry|x", `rop_pct: "x" is not a`},
	} {
		if _, err := ReadInforce(strings.NewReader(c.row+"\n"), l, ProductTerm); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.row, err, c.want)
		}
	}
	// rop_paid_on and rop_pct are ROP's fields: a product without ROP refuses them.
	if _, err := ReadInforce(strings.NewReader("P1|1|40|20200315|100|500|expiry|\n"), withConstants(t, l, "db_option", "A"), ProductUL); err == nil || !strings.Contains(err.Error(), "does not take rop") {
		t.Errorf("UL with ROP fields: %v", err)
	}
}
