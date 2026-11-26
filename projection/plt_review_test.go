package projection

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Tests of the post-level term keys from the term illustration review
// (SPEC_3b_term_review_fixes items 1-3): the ART
// policy fee, modal factors and jump ratio definition; the shock lapse table
// and total-year basis; the deterioration methods.

// artPolicy is a published 10-year level term illustration (as the review quotes it):
// a male 35, $100,000 of 10-year level term at $140 a year (a $65 policy
// fee inside it), renewing at 45 on ART at 6.99 per 1,000 plus the fee:
// $764 in policy year 11.
var artPolicy = ModelPoint{ID: "art10", IssueAge: 35, Face: 100000, PolicyCount: 1, PremiumMode: Annual, PayYears: 10, ModalPremium: 140,
	Traditional: TraditionalTerms{CoverageYears: 10, PLTToAge: 50}}

func artBasis(t *testing.T, fee float64, basis assumptions.JumpRatioBasis, factors assumptions.ModalFactors) *assumptions.Basis {
	b := pltBasis(t, 1, 0.9)
	b.PostLevelTerm.ARTPer1000 = assumptions.Flat(assumptions.ARTScale{StartAge: 45, Rates: []float64{6.99, 7.5, 8.1, 8.8, 9.6}})
	b.PostLevelTerm.ARTPolicyFee = assumptions.Flat(fee)
	b.PostLevelTerm.JumpBasis = basis
	b.PostLevelTerm.ARTModalFactors = assumptions.Flat(factors)
	return b
}

func projectTerm(t *testing.T, mp ModelPoint, b *assumptions.Basis, months int) Result {
	t.Helper()
	r, err := Project(mp, b, Config{Product: ProductTerm, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// premiumPerPolicy is the premium per policy due in month m.
func premiumPerPolicy(c *CashFlows, m int) float64 { return c.Premiums[m] / c.InForce[m] }

func TestARTPolicyFeeModalFactorsAndJumpBasis(t *testing.T) {
	// Annual: the year-11 premium is ART × face / 1,000 + fee.
	r := projectTerm(t, artPolicy, artBasis(t, 65, assumptions.PerThousandExFee, assumptions.ModalFactors{}), 180)
	if p := premiumPerPolicy(&r.Flows, 120); !near(p, 764, 1e-9) {
		t.Errorf("year-11 annual premium %v, want 764.00", p)
	}
	if !near(r.Summary.PLTJumpRatio, (764.0-65)/(140-65), 1e-12) {
		t.Errorf("study jump ratio %v, want 9.32", r.Summary.PLTJumpRatio)
	}
	// Later jumps on the study basis: ART(x) ÷ ART(x − 1), fee excluded.
	if j := r.Flows.JumpRatio[131]; !near(j, 7.5/6.99, 1e-12) {
		t.Errorf("year-12 jump %v, want %v", j, 7.5/6.99)
	}
	// Gross annual with the fee: 764 ÷ 140, and later jumps on the gross
	// annual premiums.
	g := projectTerm(t, artPolicy, artBasis(t, 65, assumptions.GrossAnnual, assumptions.ModalFactors{}), 180)
	if !near(g.Summary.PLTJumpRatio, 764.0/140, 1e-12) {
		t.Errorf("gross jump ratio %v, want 5.4571", g.Summary.PLTJumpRatio)
	}
	if j := g.Flows.JumpRatio[131]; !near(j, 815.0/764, 1e-12) {
		t.Errorf("gross year-12 jump %v, want %v", j, 815.0/764)
	}

	// Monthly at a factor of 0.0875: each ART payment is 764 × 0.0875.
	monthly := artPolicy
	monthly.PremiumMode, monthly.ModalPremium = Monthly, 12.75
	m := projectTerm(t, monthly, artBasis(t, 65, assumptions.PerThousandExFee, assumptions.ModalFactors{Monthly: 0.0875}), 180)
	for k := 120; k < 132; k++ {
		if p := premiumPerPolicy(&m.Flows, k); !near(p, 66.85, 1e-9) {
			t.Fatalf("month %d: ART payment %v, want 66.85", k, p)
		}
	}
	// With the specimen's own monthly factor, 12.75 ÷ 140, the level annual
	// premium on the annual mode is 140 and the monthly cell's study jump
	// equals the annual cell's.
	s := projectTerm(t, monthly, artBasis(t, 65, assumptions.PerThousandExFee, assumptions.ModalFactors{Monthly: 12.75 / 140}), 180)
	if !near(s.Summary.PLTJumpRatio, r.Summary.PLTJumpRatio, 1e-12) {
		t.Errorf("monthly study jump %v, want the annual cell's %v", s.Summary.PLTJumpRatio, r.Summary.PLTJumpRatio)
	}

	// A level fee at or above the level annual premium is an error on the
	// study basis.
	bad := artBasis(t, 65, assumptions.PerThousandExFee, assumptions.ModalFactors{})
	bad.PostLevelTerm.LevelPolicyFee = assumptions.Flat(140.0)
	if _, err := Project(artPolicy, bad, Config{Product: ProductTerm, HorizonMonths: 180}); err == nil || !strings.Contains(err.Error(), "level policy fee") {
		t.Errorf("level fee 140: err %v", err)
	}
	// level_policy_fee_annual replaces the ART fee in the study ratio.
	lf := artBasis(t, 65, assumptions.PerThousandExFee, assumptions.ModalFactors{})
	lf.PostLevelTerm.LevelPolicyFee = assumptions.Flat(40.0)
	if l := projectTerm(t, artPolicy, lf, 180); !near(l.Summary.PLTJumpRatio, 6.99/((140-40)*1000.0/100000), 1e-12) {
		t.Errorf("study jump with a level fee of 40: %v", l.Summary.PLTJumpRatio)
	}
}

// The new keys left at their defaults reproduce the projection without
// them bit for bit.
func TestPLTReviewDefaultsUnchanged(t *testing.T) {
	for _, mode := range []PremiumMode{Annual, Monthly, Quarterly} {
		mp := pltPolicy10
		mp.PremiumMode, mp.ModalPremium = mode, 200/float64(mode.PaymentsPerYear())
		base := projectTerm(t, mp, pltBasis(t, 1, 0.9), 300)
		b := pltBasis(t, 1, 0.9)
		b.PostLevelTerm.ARTPolicyFee = assumptions.Flat(0.0)
		b.PostLevelTerm.ARTModalFactors = assumptions.Flat(assumptions.ModalFactors{})
		b.PostLevelTerm.JumpBasis = assumptions.GrossAnnual
		b.PostLevelTerm.ShockBasis = assumptions.ShockExcess
		b.PostLevelTerm.Method = assumptions.StaticDeterioration
		got := projectTerm(t, mp, b, 300)
		nearCashFlows(t, &base.Flows, &got.Flows, 0)
		if base.PV != got.PV || base.Summary.PLTJumpRatio != got.Summary.PLTJumpRatio {
			t.Fatalf("%s: defaults moved the projection", mode)
		}
	}
}

// dollTable is Doll's example: newly select lives die at 0.01 a year for 25
// years, and the base (ultimate) rate is 0.03.
func dollTable(t *testing.T) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString("# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n")
	for age := 0; age <= 120; age++ {
		for year := 1; year <= 25; year++ {
			fmt.Fprintf(&sb, "%d,%d,0.01\n", age, year)
		}
		fmt.Fprintf(&sb, "%d,26,0.03\n", age)
	}
	tbl, err := assumptions.ReadSelectUltimateCSV("doll", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// dollPolicy is a 30-year level term at 30: past the 25-year select period
// at the jump, so the persisters' base rate is the ultimate 0.03.
var dollPolicy = ModelPoint{ID: "doll", IssueAge: 30, Face: 100000, PolicyCount: 1000, PremiumMode: Annual, PayYears: 30, ModalPremium: 300,
	Traditional: TraditionalTerms{CoverageYears: 30, PLTToAge: 70}}

// dollBasis: Doll's inputs, effectiveness 0.8, base lapse 0.10, and a shock
// lapse of 0.85 entered as the year's total (s = 5/6 on top of the base).
func dollBasis(t *testing.T, method assumptions.DeteriorationMethod) *assumptions.Basis {
	b := basisWith(dollTable(t))
	b.DiscountRate = 0.05
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	rates := make([]float64, 50)
	for i := range rates {
		rates[i] = 20 + float64(i)
	}
	b.PostLevelTerm = &assumptions.PostLevelTerm{
		ARTPer1000:                 assumptions.Flat(assumptions.ARTScale{StartAge: 50, Rates: rates}),
		ShockLapseByJumpRatio:      assumptions.Flat(assumptions.JumpTable{{Ratio: 1, Rate: 0.85}}),
		ShockBasis:                 assumptions.ShockTotalYear,
		DeteriorationEffectiveness: assumptions.Flat(0.8),
		Method:                     method,
	}
	return b
}

// multiples are the deterioration factors at the start of post-level
// years 1, 2, ... of a 30-year level term.
func multiples(r Result, years int) []float64 {
	out := make([]float64, years)
	for y := range out {
		out[y] = r.Flows.Deterioration[(30+y)*12]
	}
	return out
}

func TestShockLapseTableAndTotalYear(t *testing.T) {
	// Linear between points, flat outside them.
	tbl := assumptions.JumpTable{{Ratio: 1.5, Rate: 0.166}, {Ratio: 2.5, Rate: 0.306}}
	for _, c := range []struct{ ratio, want float64 }{{1, 0.166}, {1.5, 0.166}, {2, 0.236}, {2.5, 0.306}, {9, 0.306}, {math.Inf(1), 0.306}} {
		if got := tbl.At(c.ratio); !near(got, c.want, 1e-15) {
			t.Errorf("table at %v: %v, want %v", c.ratio, got, c.want)
		}
	}
	// Doll: a total of 0.85 on a base of 0.10 is s = 5/6, and the static
	// deterioration 366.67%, q = 0.1100.
	r := projectTerm(t, dollPolicy, dollBasis(t, assumptions.StaticDeterioration), 480)
	if !near(r.Summary.PLTShockLapse, 5.0/6, 1e-12) {
		t.Errorf("shock %v, want 5/6", r.Summary.PLTShockLapse)
	}
	if q := r.Flows.QxAnnual[360]; !near(q, 0.11, 1e-12) || !near(r.Flows.Deterioration[360], 11.0/3, 1e-10) {
		t.Errorf("q %v factor %v, want 0.1100 and 3.6667", q, r.Flows.Deterioration[360])
	}
	// The year's total lapse is 0.85: the base lapses then the shock.
	c := r.Flows
	survive := (c.InForce[359] - c.Deaths[359] - (c.Lapses[359] - c.ShockLapses[359]))
	if !near(c.ShockLapses[359], 5.0/6*survive, 1e-9) {
		t.Errorf("shock lapses %v, want 5/6 of %v", c.ShockLapses[359], survive)
	}
	// The same run with the excess entered directly.
	ex := dollBasis(t, assumptions.StaticDeterioration)
	ex.PostLevelTerm.ShockBasis = assumptions.ShockExcess
	ex.PostLevelTerm.ShockLapseByJumpRatio = assumptions.Flat(assumptions.JumpTable{{Ratio: 1, Rate: 1 - 0.15/0.9}})
	e := projectTerm(t, dollPolicy, ex, 480)
	nearCashFlows(t, &r.Flows, &e.Flows, 1e-9)

	// The total below the base lapse is no shock.
	low := dollBasis(t, assumptions.StaticDeterioration)
	low.PostLevelTerm.ShockLapseByJumpRatio = assumptions.Flat(assumptions.JumpTable{{Ratio: 1, Rate: 0.05}})
	if l := projectTerm(t, dollPolicy, low, 480); l.Summary.PLTShockLapse != 0 {
		t.Errorf("total 0.05 below the base 0.10: shock %v, want 0", l.Summary.PLTShockLapse)
	}
}

func TestDeteriorationMethods(t *testing.T) {
	// Cohort on Doll's inputs, no later lapses beyond the base: the
	// multiples grow as the persisters shrink faster than the reverters.
	want := []float64{3.6667, 3.9663, 4.3332, 4.7930, 5.3857}
	co := projectTerm(t, dollPolicy, dollBasis(t, assumptions.CohortDeterioration), 480)
	for y, m := range multiples(co, 5) {
		if !near(m, want[y], 0.5e-4) {
			t.Errorf("cohort post-level year %d: %.6f, want %v", y+1, m, want[y])
		}
	}
	// Year 1 is the static method's.
	st := projectTerm(t, dollPolicy, dollBasis(t, assumptions.StaticDeterioration), 480)
	if !near(co.Flows.Deterioration[360], st.Flows.Deterioration[360], 1e-12) {
		t.Errorf("cohort year 1 %v, static %v", co.Flows.Deterioration[360], st.Flows.Deterioration[360])
	}
	// Within a post-level year the multiple is the year's.
	for m := 360; m < 372; m++ {
		if co.Flows.Deterioration[m] != co.Flows.Deterioration[360] {
			t.Fatalf("month %d: the multiple moved within the year", m)
		}
	}

	// Cohort with no shock lapse: no deterioration.
	none := dollBasis(t, assumptions.CohortDeterioration)
	none.PostLevelTerm.ShockLapseByJumpRatio = assumptions.Flat(assumptions.JumpTable{{Ratio: 1, Rate: 0.10}})
	n := projectTerm(t, dollPolicy, none, 480)
	for m, d := range n.Flows.Deterioration {
		if d != 1 {
			t.Fatalf("month %d: deterioration %v with s = 0", m, d)
		}
	}
	// Excess lapse reference: the post-level years' lapses above it add
	// reverters, so the multiples are higher than without; a reference at
	// the base lapse adds none.
	ref := dollBasis(t, assumptions.CohortDeterioration)
	ref.PostLevelTerm.ExcessLapseReference = assumptions.Flat([]float64{0.10})
	same := projectTerm(t, dollPolicy, ref, 480)
	nearCashFlows(t, &co.Flows, &same.Flows, 0)
	ref.PostLevelTerm.ExcessLapseReference = assumptions.Flat([]float64{0.05})
	more := projectTerm(t, dollPolicy, ref, 480)
	got := multiples(more, 5)
	if !near(got[0], co.Flows.Deterioration[360], 1e-12) {
		t.Errorf("excess reference moved year 1: %v", got[0])
	}
	// By hand for year 2: the year-1 excess x = 1 − 0.9/0.95 lapses
	// selectively at the year-end, 0.8 of it newly select.
	r1 := 5 * 0.8 * 0.99 / (1 - 0.11)
	x := 1 - 0.9/0.95
	m2 := 1 + (r1/(1-x)+0.8*x/(1-x))*(1-0.01/0.03)
	if !near(got[1], m2, 1e-9) {
		t.Errorf("year 2 with excess lapses: %v, want %v", got[1], m2)
	}

	// Flat multiple: exactly the multiple, the last repeating; a 1 ends it.
	fm := dollBasis(t, assumptions.FlatMultipleDeterioration)
	fm.PostLevelTerm.FlatMultiple = assumptions.Flat([]float64{2.5, 2.0, 1.75, 1.5})
	f := projectTerm(t, dollPolicy, fm, 480)
	for y, w := range []float64{2.5, 2.0, 1.75, 1.5, 1.5, 1.5} {
		if m := f.Flows.Deterioration[(30+y)*12]; !near(m, w, 1e-15) || !near(f.Flows.QxAnnual[(30+y)*12], 0.03*w, 1e-15) {
			t.Errorf("flat multiple year %d: %v, want %v", y+1, m, w)
		}
	}
	fm.PostLevelTerm.FlatMultiple = assumptions.Flat([]float64{2.0, 1, 3})
	f = projectTerm(t, dollPolicy, fm, 480)
	for y, w := range []float64{2.0, 1, 1, 1} {
		if m := f.Flows.Deterioration[(30+y)*12]; m != w {
			t.Errorf("flat multiple ending at a 1, year %d: %v, want %v", y+1, m, w)
		}
	}
}

// A policy already past its jump at the valuation date: the cohort's
// groups are built from the jump, so its multiples are the same as for a
// policy projected through the jump.
func TestCohortPastTheJump(t *testing.T) {
	co := projectTerm(t, dollPolicy, dollBasis(t, assumptions.CohortDeterioration), 480)
	past := dollPolicy
	past.DurationMonths = 30*12 + 26 // 2 years and 2 months past the jump
	p := projectTerm(t, past, dollBasis(t, assumptions.CohortDeterioration), 120)
	for t2 := range 60 {
		if !near(p.Flows.Deterioration[t2], co.Flows.Deterioration[past.DurationMonths+t2], 1e-12) {
			t.Fatalf("month %d past the jump: %v, want %v", t2, p.Flows.Deterioration[t2], co.Flows.Deterioration[past.DurationMonths+t2])
		}
	}
}
