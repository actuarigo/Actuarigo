package projection

import (
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// SPEC_L2: the limited death benefit by policy month, on the product's
// inputs (limited_death_benefit).

// limitBasis is preneed on a flat q with no lapses, limited by l.
func limitBasis(t *testing.T, q float64, l *assumptions.LimitedDeathBenefit) *assumptions.Basis {
	t.Helper()
	b := basisWith(flatTable(t, q))
	if l != nil {
		b.LimitedDeathBenefit = assumptions.Flat(l)
	}
	if err := CheckBasis(ProductPreneed, b); err != nil {
		t.Fatal(err)
	}
	return b
}

func projectLimit(t *testing.T, mp ModelPoint, b *assumptions.Basis, months int) *CashFlows {
	t.Helper()
	r, err := Project(mp, b, Config{Product: ProductPreneed, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	return &r.Flows
}

// wantBenefits checks the death benefit per policy in policy months
// (1-based) of a new issue.
func wantBenefits(t *testing.T, c *CashFlows, want map[int]float64) {
	t.Helper()
	for m, w := range want {
		if got := c.DeathBenefit[m-1]; !near(got, w, 1e-9) {
			t.Errorf("month %d: death benefit %v, want %v", m, got, w)
		}
	}
}

// A premium refund then a share of face: 10-pay, 60 a month, 5,000 level.
func TestLimitPremiumRefundThenShare(t *testing.T) {
	l := &assumptions.LimitedDeathBenefit{Periods: []assumptions.LimitPeriod{
		{ToMonth: 6, FaceShare: 1, PremiumsMultiple: 1.10, Lesser: true},
		{ToMonth: 12, FaceShare: 0.35, PremiumsMultiple: 1},
		{ToMonth: 24, FaceShare: 0.75, PremiumsMultiple: 1},
	}}
	mp := ModelPoint{ID: "gi10", IssueAge: 60, Face: 5000, PolicyCount: 1, PremiumMode: Monthly, PayYears: 10, ModalPremium: 60}
	c := projectLimit(t, mp, limitBasis(t, 0.01, l), 36)
	wantBenefits(t, c, map[int]float64{1: 66, 6: 396, 7: 1750, 12: 1750, 13: 3750, 24: 3750, 25: 5000, 36: 5000})
	// The benefit at the start of month 1 is on the premiums paid before
	// its premium: none.
	if c.DeathBenefitBOM[0] != 0 || !near(c.DeathBenefitBOM[1], 66, 1e-9) {
		t.Errorf("death benefit at the start of months 1 and 2: %v, %v; want 0 and 66", c.DeathBenefitBOM[0], c.DeathBenefitBOM[1])
	}
	if c.GradeFactor[0] != 1 || c.GradeFactor[6] != 0.35 || c.GradeFactor[24] != 1 {
		t.Errorf("grade factors %v, %v, %v; want 1, 0.35, 1", c.GradeFactor[0], c.GradeFactor[6], c.GradeFactor[24])
	}
	if !near(c.DeathBenefits[0], c.Deaths[0]*66, 1e-9) {
		t.Errorf("death benefits %v, want deaths × 66", c.DeathBenefits[0])
	}
}

// monthlyShares are a share of face rising every month: 3.3% to 40.0% in
// months 1–12, 44.1% to 90.0% in months 13–24 (52.3% in month 15).
func monthlyShares() []assumptions.LimitPeriod {
	var ps []assumptions.LimitPeriod
	for m := 1; m <= 12; m++ {
		ps = append(ps, assumptions.LimitPeriod{ToMonth: m, FaceShare: float64(int(float64(m)*40/12*10+0.5)) / 1000})
	}
	for m := 13; m <= 24; m++ {
		s := 0.441 + float64(m-13)*0.041
		if m == 24 {
			s = 0.9
		}
		ps = append(ps, assumptions.LimitPeriod{ToMonth: m, FaceShare: s})
	}
	return ps
}

// A share of face by month on the face at issue: 5-pay, 5,500; 3% growth
// pays the same.
func TestLimitShareByMonthOnInitialFace(t *testing.T) {
	l := &assumptions.LimitedDeathBenefit{InitialFace: true, Periods: monthlyShares()}
	if p := l.Period(15); !near(p.FaceShare, 0.523, 1e-12) {
		t.Fatalf("month 15's share %v, want 0.523", p.FaceShare)
	}
	if p := l.Period(1); p.FaceShare != 0.033 {
		t.Fatalf("month 1's share %v, want 0.033", p.FaceShare)
	}
	b := limitBasis(t, 0.01, l)
	for _, g := range []float64{0, 0.03} {
		mp := ModelPoint{ID: "gi5", IssueAge: 70, Face: 5500, FaceGrowth: g, PolicyCount: 1, PremiumMode: Monthly, PayYears: 5, ModalPremium: 110}
		c := projectLimit(t, mp, b, 36)
		wantBenefits(t, c, map[int]float64{1: 0.033 * 5500, 12: 0.4 * 5500, 15: 0.523 * 5500, 24: 0.9 * 5500})
		if !near(c.DeathBenefit[14], 2876.50, 1e-9) {
			t.Errorf("growth %v: month 15 pays %v, want 2,876.50 (no rounding)", g, c.DeathBenefit[14])
		}
		if want := c.Face[24]; c.DeathBenefit[24] != want {
			t.Errorf("growth %v: month 25 pays %v, want the full current face %v", g, c.DeathBenefit[24], want)
		}
	}
}

// A share of face by year with a premium floor: 4,132, 25% then 50%,
// 5-pay at 87.02 a month, the greater of the share and the premiums paid.
func TestLimitShareByYearWithPremiumFloor(t *testing.T) {
	l := &assumptions.LimitedDeathBenefit{Periods: []assumptions.LimitPeriod{
		{ToMonth: 12, FaceShare: 0.25, PremiumsMultiple: 1},
		{ToMonth: 24, FaceShare: 0.50, PremiumsMultiple: 1},
	}}
	mp := ModelPoint{ID: "fe", IssueAge: 65, Face: 4132, PolicyCount: 1, PremiumMode: Monthly, PayYears: 5, ModalPremium: 87.02}
	c := projectLimit(t, mp, limitBasis(t, 0.01, l), 30)
	want := map[int]float64{12: 1044.24, 13: 2066, 24: 2088.48, 25: 4132}
	for m := 1; m <= 11; m++ {
		want[m] = 1033
	}
	wantBenefits(t, c, want)
}

// The greater of the face and the premiums paid for life (one open
// period): the face until the premiums paid pass it.
func TestLimitGreaterOfFaceAndPremiumsForLife(t *testing.T) {
	l := &assumptions.LimitedDeathBenefit{Periods: []assumptions.LimitPeriod{{FaceShare: 1, PremiumsMultiple: 1}}}
	mp := ModelPoint{ID: "life", IssueAge: 50, Face: 1000, PolicyCount: 1, PremiumMode: Monthly, PayYears: 20, ModalPremium: 100}
	c := projectLimit(t, mp, limitBasis(t, 0.01, l), 400)
	wantBenefits(t, c, map[int]float64{1: 1000, 10: 1000, 11: 1100, 240: 24000, 300: 24000})
}

// The record's premiums_paid in place of the rebuilt amount changes the
// premium side.
func TestLimitReadsPremiumsPaid(t *testing.T) {
	l := &assumptions.LimitedDeathBenefit{Periods: []assumptions.LimitPeriod{{ToMonth: 24, FaceShare: 0.01, PremiumsMultiple: 1}}}
	b := limitBasis(t, 0.01, l)
	mp := ModelPoint{ID: "inf", IssueAge: 60, Face: 5000, PolicyCount: 1, DurationMonths: 3, PremiumMode: Monthly, PayYears: 10, ModalPremium: 60}
	c := projectLimit(t, mp, b, 12)
	if !near(c.DeathBenefit[0], 4*60, 1e-9) || !near(c.ROPAmount[0], 240, 1e-9) { // the 3 rebuilt, and policy month 4's
		t.Fatalf("rebuilt: death benefit %v, premiums paid %v; want 240", c.DeathBenefit[0], c.ROPAmount[0])
	}
	mp.PremiumsPaid = paidPtr(700)
	c = projectLimit(t, mp, b, 12)
	if !near(c.DeathBenefit[0], 760, 1e-9) || !near(c.DeathBenefit[1], 820, 1e-9) || !near(c.DeathBenefitBOM[0], 700, 1e-9) {
		t.Fatalf("premiums_paid 700: death benefits %v, %v (start %v); want 760, 820 (700)", c.DeathBenefit[0], c.DeathBenefit[1], c.DeathBenefitBOM[0])
	}
}

// Lesser caps a premium refund at the face: a single premium above it.
func TestLimitLesserCapsRefund(t *testing.T) {
	l := &assumptions.LimitedDeathBenefit{Periods: []assumptions.LimitPeriod{{ToMonth: 24, FaceShare: 1, PremiumsMultiple: 1, Lesser: true}}}
	mp := ModelPoint{ID: "sp", IssueAge: 80, Face: 5000, PolicyCount: 1, PremiumMode: Single, PayYears: 1, ModalPremium: 6000}
	c := projectLimit(t, mp, limitBasis(t, 0.01, l), 30)
	wantBenefits(t, c, map[int]float64{1: 5000, 24: 5000, 25: 5000})
	mp.ModalPremium = 4000
	c = projectLimit(t, mp, limitBasis(t, 0.01, l), 30)
	wantBenefits(t, c, map[int]float64{1: 4000, 24: 4000, 25: 5000})
}

// Accidental deaths: a share of 0 is the block without it; a share of 1
// pays the full face in every month.
func TestLimitAccidentalDeaths(t *testing.T) {
	periods := []assumptions.LimitPeriod{{ToMonth: 6, FaceShare: 1, PremiumsMultiple: 1.10, Lesser: true}, {ToMonth: 24, FaceShare: 0.35, PremiumsMultiple: 1}}
	mp := ModelPoint{ID: "acc", IssueAge: 60, Face: 5000, PolicyCount: 1, PremiumMode: Monthly, PayYears: 10, ModalPremium: 60}
	plain := projectLimit(t, mp, limitBasis(t, 0.01, &assumptions.LimitedDeathBenefit{Periods: periods}), 36)
	full := &assumptions.LimitedDeathBenefit{AccidentalFullFace: true, Periods: periods}
	b := limitBasis(t, 0.01, full)
	b.AccidentalDeathShare = assumptions.Flat(assumptions.AccidentalDeathShare{{ToAge: 64, Share: 0}, {ToAge: -1, Share: 0}})
	zero := projectLimit(t, mp, b, 36)
	if !reflect.DeepEqual(plain.DeathBenefit, zero.DeathBenefit) || !reflect.DeepEqual(plain.DeathBenefits, zero.DeathBenefits) || !reflect.DeepEqual(plain.Reserves, zero.Reserves) {
		t.Fatal("an accidental share of 0 moved the projection")
	}
	b.AccidentalDeathShare = assumptions.Flat(assumptions.AccidentalDeathShare{{ToAge: -1, Share: 1}})
	one := projectLimit(t, mp, b, 36)
	for m := range 36 {
		if one.DeathBenefit[m] != one.Face[m] {
			t.Fatalf("share 1, month %d: death benefit %v, want the face %v", m+1, one.DeathBenefit[m], one.Face[m])
		}
	}
	// 10% below 65, 4% from it: issue age 64, so 10% in policy year 1 and
	// 4% in year 2.
	b.AccidentalDeathShare = assumptions.Flat(assumptions.AccidentalDeathShare{{ToAge: 64, Share: 0.10}, {ToAge: -1, Share: 0.04}})
	mp.IssueAge = 64
	mixed := projectLimit(t, mp, b, 36)
	if want := 0.10*5000 + 0.90*66; !near(mixed.DeathBenefit[0], want, 1e-9) {
		t.Errorf("month 1: %v, want %v", mixed.DeathBenefit[0], want)
	}
	if want := 0.04*5000 + 0.96*1750; !near(mixed.DeathBenefit[12], want, 1e-9) {
		t.Errorf("month 13: %v, want %v", mixed.DeathBenefit[12], want)
	}
}

// An extended term policy elected in the limited period pays its amount ×
// face_share until the period ends, then its full amount.
func TestLimitExtendedTerm(t *testing.T) {
	nf := etiNF{cv: 7.8125, eti: linearETI{perMonth: 0.0009765625, endow: 0.5, end: 4000}}
	mp := etiPolicyMP
	mp.PremiumMode, mp.ModalPremium = Monthly, 2.5
	run := func(l *assumptions.LimitedDeathBenefit) *CashFlows {
		e := etiEngine(t, 1, 1, nf)
		if l != nil {
			e.basis.LimitedDeathBenefit = assumptions.Flat(l)
		}
		r := project(t, e, mp)
		return &r.Flows
	}
	full := run(nil)
	limited := run(&assumptions.LimitedDeathBenefit{Periods: []assumptions.LimitPeriod{{ToMonth: 24, FaceShare: 0.5}}})
	if full.ETI.Elections[7] == 0 {
		t.Fatal("no ETI elections in month 8")
	}
	for m := range 40 {
		etiFull := full.DeathBenefits[m] - full.Deaths[m]*full.DeathBenefit[m]
		etiLimited := limited.DeathBenefits[m] - limited.Deaths[m]*limited.DeathBenefit[m]
		want := etiFull
		if m < 24 {
			want = 0.5 * etiFull
		}
		if !near(etiLimited, want, 1e-9) {
			t.Fatalf("month %d: extended term death benefits %v, want %v", m+1, etiLimited, want)
		}
	}
}

// A yearly schedule converts exactly: the block holding it projects as the
// old per-record fields did (rop_interest 0).
func TestLimitYearlyIdentity(t *testing.T) {
	cases := []struct {
		name  string
		terms TraditionalTerms
		l     []assumptions.LimitPeriod
	}{
		{"graded", TraditionalTerms{Graded: true, GradedPcts: []float64{0.10, 0.30}},
			[]assumptions.LimitPeriod{{ToMonth: 12, FaceShare: 0.10}, {ToMonth: 24, FaceShare: 0.30}}},
		{"rop", TraditionalTerms{ROP: true, ROPYears: 2},
			[]assumptions.LimitPeriod{{ToMonth: 24, FaceShare: 0, PremiumsMultiple: 1}}},
		{"graded and rop", TraditionalTerms{ROP: true, ROPYears: 3, Graded: true, GradedPcts: []float64{0.25, 0.50}},
			[]assumptions.LimitPeriod{{ToMonth: 12, FaceShare: 0.25, PremiumsMultiple: 1}, {ToMonth: 24, FaceShare: 0.5, PremiumsMultiple: 1}, {ToMonth: 36, FaceShare: 1, PremiumsMultiple: 1}}},
	}
	for _, c := range cases {
		for _, dur := range []int{0, 7, 30} {
			mp := ModelPoint{ID: "y", IssueAge: 70, Face: 3000, FaceGrowth: 0.02, PolicyCount: 3, DurationMonths: dur, PremiumMode: Monthly, PayYears: 5, ModalPremium: 50}
			old := mp
			old.Traditional = c.terms
			b := limitBasis(t, 0.02, nil)
			b.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
			want := projectLimit(t, old, b, 120)
			b.LimitedDeathBenefit = assumptions.Flat(&assumptions.LimitedDeathBenefit{Periods: c.l})
			got := projectLimit(t, mp, b, 120)
			for _, col := range []struct {
				name      string
				got, want []float64
			}{
				{"death benefit", got.DeathBenefit, want.DeathBenefit}, {"at the start", got.DeathBenefitBOM, want.DeathBenefitBOM},
				{"death benefits", got.DeathBenefits, want.DeathBenefits}, {"reserve", got.Reserves, want.Reserves},
			} {
				if !reflect.DeepEqual(col.got, col.want) {
					t.Errorf("%s, duration %d: %s differs", c.name, dur, col.name)
				}
			}
		}
	}
}

// The block on a product other than preneed and whole life is refused.
func TestLimitOnlyOnPreneedAndWholeLife(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.LimitedDeathBenefit = assumptions.Flat(&assumptions.LimitedDeathBenefit{Periods: []assumptions.LimitPeriod{{ToMonth: 12, FaceShare: 0.5}}})
	for _, p := range []string{ProductPreneed, ProductWholeLife} {
		if err := CheckBasis(p, b); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, p := range []string{ProductTerm, ProductEndowment, ProductUL} {
		if err := CheckBasis(p, b); err == nil || !strings.Contains(err.Error(), "does not use the limited_death_benefit block") {
			t.Errorf("%s: %v", p, err)
		}
	}
}

// The old per-record fields on preneed and whole life are refused, each
// named, with the message saying where the limit is set; term and
// endowment keep them.
func TestLimitOldFieldsRefused(t *testing.T) {
	mp := ModelPoint{ID: "old", Traditional: TraditionalTerms{ROP: true, ROPYears: 2, ROPInterest: 0.03, Graded: true, GradedPcts: []float64{0.5}}}
	for _, p := range []string{ProductPreneed, ProductWholeLife} {
		err := mp.CheckProduct(p)
		for _, f := range []string{"rop", "rop_years", "rop_interest", "graded", "graded_pcts"} {
			want := "old: " + f + " is not an in-force field on " + p + ": the death benefit limit is set in the product's inputs (limited_death_benefit)"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v, want %q", p, err, want)
			}
		}
	}
	for _, p := range []string{ProductTerm, ProductEndowment} {
		if err := mp.CheckProduct(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}
