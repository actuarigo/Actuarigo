package reserves

// USL01_2a: the net premium reserve engine and CRVM (us_stat_life.go)
// against Appendix A's traditional life and term examples
// (the US statutory spec's appendix_a_worked_examples.md, "### L1 " …
// "### L5 ", "### L7 ", "### L16 ", "### T1 ", "### T2 "; the oracle is
// the US statutory spec's oracle appendix_a_trad_life.py and
// appendix_a_term.py). Every case runs annual premiums with the curtate
// options and compares at policy months 12t, per 1,000 of face.

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

const (
	cso80   = "../tables/USA_Mortality/1980_cso_ultimate_alb.csv"
	cso17   = "../tables/USA_Mortality/2017_cso_loaded_anb.csv"
	cso58   = "../testdata/snfl_examples/1958_cso_male_anb.csv"
	tol6    = 1e-6
	l1Issue = "2000-01-01"
)

// lifeBasisFile writes a valuation basis with one band A (1900–2099) for
// product on table at rate, with the band options opts (YAML flow keys
// after method).
func lifeBasisFile(t *testing.T, product, table, rate, method, opts string) string {
	t.Helper()
	age := "alb"
	if strings.Contains(table, "anb") {
		age = "anb"
	}
	o := fmt.Sprintf("method: %s, table_age_basis: %s, policy_age_basis: %s", method, age, age)
	if opts != "" {
		o += ", " + opts
	}
	body := fmt.Sprintf(`label: {valuation_basis: "test", regulatory_regime: "US statutory (NAIC), unvetted"}
products:
  %s:
    bands:
      - {name: A, issued_from: 1900-01-01, issued_to: 2099-12-31, mortality: %s,
         valuation_rate: {fixed: %s}, nonforfeiture_rate: {fixed: %s}, options: {%s}}
`, product, mustAbs(t, table), rate, rate, o)
	p := filepath.Join(t.TempDir(), "basis.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// lifeCase is a policy valued on a one-band basis.
type lifeCase struct {
	lv *lifeValues
	v  []float64 // reserve per policy at the end of policy months 0..
}

func valueLife(t *testing.T, product, table, rate, method, opts string, mp projection.ModelPoint) lifeCase {
	t.Helper()
	b, err := loadUSStatBasis(lifeBasisFile(t, product, table, rate, method, opts))
	if err != nil {
		t.Fatal(err)
	}
	if mp.IssueDate.IsZero() {
		mp.IssueDate = date(t, l1Issue)
	}
	if mp.ID == "" {
		mp.ID = "t"
	}
	if mp.Face == 0 {
		mp.Face = 1000
	}
	if mp.PremiumMode == "" {
		mp.PremiumMode = projection.Annual
	}
	mp.PolicyCount = 1
	pb, err := b.resolve(product, &mp)
	if err != nil {
		t.Fatal(err)
	}
	lv, _, err := lifeValuation(&mp, pb, nil)
	if err != nil {
		t.Fatal(err)
	}
	v, err := usStatLife{}.policyValues(&mp, pb, 12*lv.n+12, nil)
	if err != nil {
		t.Fatal(err)
	}
	return lifeCase{lv, v}
}

// wl45 is Appendix A's common plan: male 45, face 1,000, annual premiums
// for payYears (55: to age 100), maturity at maturityAge (0: none).
func wl45(payYears, maturityAge int) projection.ModelPoint {
	mp := projection.ModelPoint{IssueAge: 45, PayYears: payYears, ModalPremium: 20}
	mp.Traditional.MaturityAge = maturityAge
	return mp
}

func check(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.9f, want %.6f (tolerance %g, off by %.3g)", name, got, want, tol, got-want)
	}
}

// checkAt compares the reserves at policy months 12t.
func checkAtYears(t *testing.T, name string, c lifeCase, want map[int]float64, tol float64) {
	t.Helper()
	for yr, w := range want {
		check(t, fmt.Sprintf("%s V(%d) (month %d)", name, yr, 12*yr), c.v[12*yr], w, tol)
	}
}

// retrospective is the retrospective net level reserve at duration t: the
// PV at issue of the net premiums less the cost of insurance of years 1..t,
// divided by the pure endowment to t (Appendix A L1 step 5), from the
// stream's annual factors.
func retrospective(lv *lifeValues, t int) float64 {
	acc := 0.0
	surv := 1.0 // survival and discount from issue to the start of year y
	for y := 1; y <= t; y++ {
		cost := lv.pvfb[y-1] - lv.yearFactor[y]*lv.pvfb[y] // the year's death benefits, at its start
		acc += surv * (lv.net(y) - cost)
		surv *= lv.yearFactor[y]
	}
	return acc / surv
}

// Appendix A L1: net level premiums and reserves for whole life, 20-pay
// and the 20-year endowment. Tolerance 1e-6; retrospective = prospective to
// 1e-9.
func TestUSStatL1NetLevel(t *testing.T) {
	wl := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "net_level", "timing: terminal_interpolated", wl45(55, 0))
	p20 := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "net_level", "timing: terminal_interpolated", wl45(20, 0))
	e20 := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "net_level", "timing: terminal_interpolated", wl45(20, 65))
	check(t, "WL P", wl.lv.P, 19.204775, tol6)
	check(t, "20-pay P", p20.lv.P, 24.172103, tol6)
	check(t, "20E P", e20.lv.P, 35.310170, tol6)
	checkAtYears(t, "WL", wl, map[int]float64{0: 0, 1: 15.411888, 2: 31.214230, 3: 47.420093, 4: 64.035278, 5: 81.049435, 10: 171.318737, 20: 370.666588}, tol6)
	checkAtYears(t, "20-pay", p20, map[int]float64{1: 20.627415, 10: 238.104008, 20: 564.769584}, tol6)
	checkAtYears(t, "20E", e20, map[int]float64{1: 32.322011, 10: 387.854306, 20: 1000}, tol6)
	// Property: the retrospective accumulation equals the prospective
	// value at every anniversary: to 1e-9 through year 20 (the appendix's
	// durations), and after it to 1e-11 relative, as dividing by a pure
	// endowment from issue to the oldest ages magnifies float64 rounding
	// (1.4e-9 on 957 at age 99).
	for name, c := range map[string]lifeCase{"WL": wl, "20-pay": p20, "20E": e20} {
		for yr := 1; yr < c.lv.n; yr++ {
			tol := 1e-9
			if yr > 20 {
				tol = 1e-11 * math.Max(1, math.Abs(c.lv.formulaV[yr]))
			}
			if r := retrospective(c.lv, yr); math.Abs(r-c.lv.formulaV[yr]) > tol {
				t.Errorf("%s t=%d: retrospective %.12f, prospective %.12f", name, yr, r, c.lv.formulaV[yr])
			}
		}
	}
}

// Appendix A L2: CRVM whole life, full preliminary term (the cap does not
// bind). Tolerance 1e-6 (V1 = 0 to 1e-9).
func TestUSStatL2CRVMWholeLife(t *testing.T) {
	c := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: terminal_interpolated", wl45(55, 0))
	nl := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "net_level", "timing: terminal_interpolated", wl45(55, 0))
	lv := c.lv
	check(t, "(A)", lv.A, 20.179448, tol6)
	check(t, "cap", lv.cap, 25.842720, tol6)
	check(t, "(B)", lv.B, 4.526316, tol6)
	check(t, "allowance", lv.allow, 15.653133, tol6)
	check(t, "alpha", lv.net(1), 4.526316, tol6)
	check(t, "beta", lv.net(2), 20.179448, tol6)
	check(t, "V1", c.v[12], 0, 1e-9)
	checkAtYears(t, "CRVM", c, map[int]float64{2: 16.049698, 3: 32.509234, 4: 49.384498, 5: 66.664980, 10: 158.347279, 20: 360.815548}, tol6)
	check(t, "NLP - CRVM at 10", nl.v[120]-c.v[120], 12.971458, tol6)
	// Interpolation: the month-6 reserve of year 6 is (V5 + V6) / 2.
	check(t, "month 66", c.v[66], (c.v[60]+c.v[72])/2, 1e-12)
	check(t, "month 66 value", c.v[66], 75.503904, tol6)
}

// Appendix A L3: the 19-pay cap binds (10-pay, 20E) and the 20-pay
// boundary. Tolerance 1e-6.
func TestUSStatL3CRVMCapBinds(t *testing.T) {
	p10 := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "", wl45(10, 0))
	check(t, "10-pay allowance", p10.lv.allow, 21.316404, tol6)
	check(t, "10-pay beta", p10.lv.net(2), 40.855882, tol6)
	check(t, "10-pay alpha", p10.lv.net(1), 19.539478, tol6)
	checkAtYears(t, "10-pay", p10, map[int]float64{1: 15.763315, 2: 54.325206, 5: 179.771650, 9: 373.156110, 10: 426.905860, 20: 564.769584}, tol6)
	nl10 := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "net_level", "", wl45(10, 0))
	for yr := 10; yr <= 20; yr++ { // paid up: CRVM = NLP
		check(t, fmt.Sprintf("10-pay CRVM - NLP at %d", yr), p10.v[12*yr]-nl10.v[12*yr], 0, 1e-9)
	}
	p20 := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "", wl45(20, 0))
	check(t, "20-pay V1", p20.v[12], 0, tol6)
	checkAtYears(t, "20-pay", p20, map[int]float64{2: 21.998274, 5: 92.375526, 9: 196.944323, 10: 225.055263, 20: 564.769584}, tol6)
	e20 := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "", wl45(20, 65))
	check(t, "20E beta", e20.lv.net(2), 36.980787, tol6)
	check(t, "20E alpha", e20.lv.net(1), 15.664383, tol6)
	checkAtYears(t, "20E", e20, map[int]float64{1: 11.694596, 2: 45.981199, 5: 157.213559, 9: 327.673526, 10: 374.805561, 20: 1000}, tol6)
}

// Appendix A L4: non-level gross premiums (16 for years 1–3, then 21), (A)
// by AG XXI ¶2. Tolerance 1e-6 (V1 to 1e-9).
func TestUSStatL4UniformPercentage(t *testing.T) {
	mp := wl45(55, 0)
	mp.PremiumByPolicyYear = []float64{16, 16, 16, 21}
	c := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "", mp)
	lv := c.lv
	if lv.level {
		t.Fatal("16, 16, 16, 21 valued as level")
	}
	check(t, "c", lv.c, 0.990026, tol6)
	check(t, "(A)", lv.A, 15.840413, tol6)
	if math.Abs(lv.A-20.179448) < 1e-3 {
		t.Error("(A) is the level-pattern 20.179448")
	}
	check(t, "allowance", lv.allow, 11.314097, tol6)
	check(t, "k", lv.kappa, 0.990026, tol6)
	check(t, "first-year net premium", lv.net(1), 4.526316, tol6)
	check(t, "V1 formula", lv.formulaV[1], 0, 1e-9)
	check(t, "V1", c.v[12], 0, 1e-9)
	checkAtYears(t, "CRVM", c, map[int]float64{2: 11.492071, 3: 23.160524, 4: 40.198851, 5: 57.646312, 10: 150.214522, 20: 354.639210}, tol6)
}

// Appendix A L5: single premium whole life: the reserve is the net single
// premium. Tolerance 1e-6.
func TestUSStatL5SinglePremium(t *testing.T) {
	mp := wl45(1, 0)
	mp.PremiumMode = projection.Single
	for _, m := range []string{"crvm", "net_level"} {
		c := valueLife(t, projection.ProductWholeLife, cso80, "0.045", m, "", mp)
		if !c.lv.single {
			t.Fatalf("%s: not valued as single premium", m)
		}
		checkAtYears(t, m, c, map[int]float64{0: 308.426333, 1: 319.084789, 5: 364.477988, 10: 426.905860, 20: 564.769584}, tol6)
	}
}

// Appendix A L16: preneed, 1980 CSO male, age 65, 3.5%, 10 annual
// premiums, 35% / 75% grading; the level face; single pay; the ROP-type
// grading (110% of premiums paid in years 1–2, gross 100). Tolerance 1e-6.
func TestUSStatL16PreneedGraded(t *testing.T) {
	pre := func() projection.ModelPoint {
		return projection.ModelPoint{IssueAge: 65, PayYears: 10, ModalPremium: 100, IssueDate: date(t, "2014-06-01")}
	}
	g := pre()
	g.Traditional.Graded, g.Traditional.GradedPcts = true, []float64{0.35, 0.75}
	c := valueLife(t, projection.ProductPreneed, cso80, "0.035", "crvm", "", g)
	lv := c.lv
	check(t, "PVFB", lv.pvfb[0], 610.747267, tol6)
	check(t, "P", lv.P, 81.646865, tol6)
	check(t, "(A)", lv.A, 92.856894, tol6)
	check(t, "cap amount", lv.capAmt, 972.222222, tol6)
	check(t, "cap", lv.cap, 63.379489, tol6)
	check(t, "(B)", lv.B, 9.001932, tol6)
	check(t, "allowance", lv.allow, 54.377557, tol6)
	check(t, "beta", lv.net(2), 88.916250, tol6)
	check(t, "alpha", lv.net(1), 34.538693, tol6)
	checkAtYears(t, "graded", c, map[int]float64{1: 27.153370, 2: 101.233487, 3: 170.433044, 5: 316.841593, 10: 756.822100, 20: 852.155975}, tol6)

	level := valueLife(t, projection.ProductPreneed, cso80, "0.035", "crvm", "", pre())
	check(t, "level-face V1", level.v[12], 26.425925, tol6)
	check(t, "level-face cap amount", level.lv.capAmt, 1000, 1e-9)

	s := g
	s.PremiumMode, s.PayYears = projection.Single, 1
	single := valueLife(t, projection.ProductPreneed, cso80, "0.035", "crvm", "", s)
	checkAtYears(t, "single pay", single, map[int]float64{0: 610.747267, 1: 639.838933, 2: 659.599942, 5: 697.407378, 10: 756.822100}, tol6)

	r := pre()
	r.Traditional.Limit = &assumptions.LimitedDeathBenefit{Periods: []assumptions.LimitPeriod{{ToMonth: 24, FaceShare: 0, PremiumsMultiple: 1.1}}}
	rop := valueLife(t, projection.ProductPreneed, cso80, "0.035", "crvm", "", r)
	check(t, "ROP-type cap amount", rop.lv.capAmt, 913.333333, tol6)
	check(t, "ROP-type cap", rop.lv.cap, 59.540503, tol6)
	check(t, "ROP-type (B)", rop.lv.B, 2.829179, tol6)
	check(t, "ROP-type allowance", rop.lv.allow, 56.711324, tol6)
	check(t, "ROP-type beta", rop.lv.net(2), 86.527631, tol6)
	check(t, "ROP-type alpha", rop.lv.net(1), 29.816307, tol6)
	checkAtYears(t, "ROP-type", rop, map[int]float64{1: 28.695553, 2: 116.233271, 5: 327.064995}, tol6)

	// Cap amount cross-check (AG XVII's background): 9 × the cap amount = 10
	// × the SNFL average amount of reading (a) (years 1–10) − the year-1
	// death benefit, and both are the face for a level benefit.
	for name, cs := range map[string]struct {
		c       lifeCase
		avg, b1 float64
	}{"graded": {c, 910, 350}, "ROP-type": {rop, 833, 110}, "level": {level, 1000, 1000}} {
		avgA := 0.0
		for y := 1; y <= 10; y++ {
			avgA += cs.c.lv.dbAtYearStart(y)
		}
		avgA /= 10
		check(t, name+" average amount (a)", avgA, cs.avg, 1e-9)
		check(t, name+" 9 × cap amount − (10 × average − year-1 benefit)", 9*cs.c.lv.capAmt-(10*avgA-cs.b1), 0, 1e-9)
	}
	wl := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "", wl45(55, 0))
	check(t, "L2 cap amount", wl.lv.capAmt, 1000, 1e-9)
	p10 := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "", wl45(10, 0))
	check(t, "L3 cap amount", p10.lv.capAmt, 1000, 1e-9)
}

// term40 is T1's and T2's policy: 2017 CSO loaded ANB, M / NS / composite,
// age 40, level term with premiums for the whole term.
func term40(years int) projection.ModelPoint {
	mp := projection.ModelPoint{IssueAge: 40, PayYears: years, ModalPremium: 2, Smoker: assumptions.Nonsmoker}
	mp.Traditional.CoverageYears = years
	return mp
}

// Appendix A T1: 20-year term, 3.75%. (A), (B), the allowance, P and the cap
// to 1e-6 relative; reserves to 1e-6.
func TestUSStatT1Term20(t *testing.T) {
	c := valueLife(t, projection.ProductTerm, cso17, "0.0375", "crvm", "", term40(20))
	lv := c.lv
	rel := func(name string, got, want float64) { check(t, name, got, want, 1e-6*want) }
	rel("P", lv.P, 1.379889)
	rel("(B)", lv.B, 0.192771)
	rel("(A)", lv.A, 1.469109)
	rel("allowance", lv.allow, 1.276338)
	rel("cap", lv.cap, 16.002233)
	check(t, "V1", c.v[12], 0, 1e-9)
	checkAtYears(t, "T1", c, map[int]float64{10: 7.787562, 13: 8.422988, 19: 2.665831, 20: 0}, tol6)
}

// Appendix A T2: 10-year term, 4.25%. Tolerance 1e-6 relative for the
// premiums, 1e-6 for the reserves.
func TestUSStatT2Term10(t *testing.T) {
	c := valueLife(t, projection.ProductTerm, cso17, "0.0425", "crvm", "", term40(10))
	rel := func(name string, got, want float64) { check(t, name, got, want, 1e-6*want) }
	// The appendix prints six decimals; at 1e-6 relative, its (B) 0.191847
	// is outside its own tolerance of the oracle's unrounded 0.191846522782
	// (appendix_a_term.py), so the relative checks are on the oracle's
	// unrounded values, and the six-decimal figures are checked as their
	// rounding.
	rel("(A)", c.lv.A, 0.749096310992)
	rel("(B)", c.lv.B, 0.191846522782)
	rel("allowance", c.lv.allow, 0.557249788211)
	for _, r := range []struct {
		name      string
		got, want float64
	}{{"(A)", c.lv.A, 0.749096}, {"(B)", c.lv.B, 0.191847}, {"allowance", c.lv.allow, 0.557250}} {
		if fmt.Sprintf("%.6f", r.got) != fmt.Sprintf("%.6f", r.want) {
			t.Errorf("%s = %.9f does not round to the appendix's %.6f", r.name, r.got, r.want)
		}
	}
	checkAtYears(t, "T2", c, map[int]float64{5: 1.042794, 6: 1.068901}, tol6)
}

// fraserCRVM values Appendix A L7's plan: the Fraser check, 1958 CSO male
// ANB (the frozen test copy), 3%, ordinary life issued at 55, premiums to
// the table's end (age 99), curtate.
func fraserCRVM(t *testing.T, method string) lifeCase {
	t.Helper()
	return valueLife(t, projection.ProductWholeLife, cso58, "0.03", method, "",
		projection.ModelPoint{IssueAge: 55, PayYears: 45, ModalPremium: 40})
}

// Appendix A L7: the published Fraser CRVM figures. P, (A), the cap and
// (B) to 1e-6; CRVM at months 60, 120, 180, 480 within 0.5 of the
// published 114, 253, 383, 843 and within 1e-4 of the unrounded values.
func TestUSStatL7FraserCRVM(t *testing.T) {
	c := fraserCRVM(t, "crvm")
	check(t, "P", c.lv.P, 39.087730, tol6)
	check(t, "(A)", c.lv.A, 41.025273, tol6)
	check(t, "cap", c.lv.cap, 47.906076, tol6)
	check(t, "(B)", c.lv.B, 12.621359, tol6)
	for _, r := range []struct {
		year             int
		published, unrnd float64
	}{{5, 114, 113.6561}, {10, 253, 252.6928}, {15, 383, 382.5182}, {40, 843, 843.0600}} {
		check(t, fmt.Sprintf("CRVM at %d against the published figure", r.year), c.v[12*r.year], r.published, 0.5)
		check(t, fmt.Sprintf("CRVM at %d", r.year), c.v[12*r.year], r.unrnd, 1e-4)
	}
}

// crvm_cap_amount: equivalent_level_renewal is reserved and refused, naming
// AG XVII.
func TestUSStatCapAmountOption(t *testing.T) {
	p := lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "crvm_cap_amount: equivalent_level_renewal")
	if _, err := loadUSStatBasis(p); err == nil || !strings.Contains(err.Error(), "AG XVII") || !strings.Contains(err.Error(), "RAIA XXXV") {
		t.Fatalf("equivalent_level_renewal: %v, want a load error naming AG XVII", err)
	}
	p = lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "crvm_cap_amount: renewal_nine_year_average")
	if _, err := loadUSStatBasis(p); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ opts, want string }{
		{"death_benefit_timing: mid_year", "death_benefit_timing"},
		{"negative_allowance: none", "negative_allowance"},
	} {
		if _, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", c.opts)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.opts, err)
		}
	}
	// method and the age bases are required.
	p = filepath.Join(t.TempDir(), "b.yaml")
	os.WriteFile(p, []byte(`label: {valuation_basis: x, regulatory_regime: y}
products:
  term:
    bands:
      - {name: A, issued_from: 1900-01-01, issued_to: 2099-12-31, mortality: `+mustAbs(t, cso80)+`,
         valuation_rate: {fixed: 0.04}, nonforfeiture_rate: {fixed: 0.05}, options: {death_benefit_timing: mid_month}}
`), 0o644)
	_, err := loadUSStatBasis(p)
	for _, k := range []string{"options.method", "options.table_age_basis", "options.policy_age_basis"} {
		if err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("missing %s: %v", k, err)
		}
	}
}

// A negative formula value is reported as 0 (the hold at zero: practice,
// not statute).
func TestUSStatHoldAtZero(t *testing.T) {
	lv := &lifeValues{n: 3, pvfb: []float64{100, 50, 40, 0}, w: []float64{0, 1, 1, 1, 0},
		yearFactor: []float64{0, 0.9, 0.9, 0.9}, kappa: 60}
	lv.reserves()
	if lv.formulaV[1] >= 0 || lv.formulaV[2] >= 0 {
		t.Fatalf("the constructed case has no negative formula value: %v", lv.formulaV)
	}
	for yr, v := range lv.V {
		if want := math.Max(0, lv.formulaV[yr]); v != want || v < 0 {
			t.Errorf("V%d = %v, formula %v", yr, v, lv.formulaV[yr])
		}
	}
}

// AG XXI ¶1: a negative allowance ((B) above min((A), cap): a first-year
// benefit far above the renewal benefit) is 0 for an issue on or after
// 1987-01-01 and taken as it is before, in one band under the default; an
// explicit literal on a band reaching 1987 is a load error.
func TestUSStatNegativeAllowance(t *testing.T) {
	mp := wl45(55, 0)
	mp.Traditional.Graded, mp.Traditional.GradedPcts = true, []float64{20} // 20,000 in year 1, then 1,000
	val := func(issue, opts string) *lifeValues {
		m := mp
		m.IssueDate = date(t, issue)
		return valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", opts, m).lv
	}
	after, before := val("1987-01-01", ""), val("1986-12-31", "")
	excess := math.Min(after.A, after.cap) - after.B
	if excess >= 0 {
		t.Fatalf("the constructed case has (B) %v below min((A), cap) %v", after.B, math.Min(after.A, after.cap))
	}
	check(t, "allowance, issued 1987-01-01", after.allow, 0, 0)
	check(t, "allowance, issued 1986-12-31", before.allow, excess, 1e-9)
	if before.V[5] <= after.V[5] {
		t.Errorf("a negative allowance should raise the reserve: V5 %v (1986) vs %v (1987)", before.V[5], after.V[5])
	}
	check(t, "explicit zero before 1987", val("1986-12-31", "negative_allowance: zero").allow, 0, 0)
	if _, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "negative_allowance: literal")); err == nil || !strings.Contains(err.Error(), "AG XXI") {
		t.Errorf("literal on a band reaching 1987: %v, want a load error naming AG XXI", err)
	}
	// A band wholly before 1987 may say literal.
	p := strings.Replace(mustRead(t, lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "negative_allowance: literal")), "2099-12-31", "1986-12-31", 1)
	if _, err := loadUSStatBasis(writeFile(t, p)); err != nil {
		t.Errorf("literal on a band before 1987: %v", err)
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "basis.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Rates by formula: life_svl over the 1b fixtures (Moody's averages from the
// 1981 seed, ties half down) gives R2's 2026 rates by guarantee duration
// band, and life_nf_125 (ties half up, no floor) R5's.
func TestUSStatRatesByFormula(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "moodys.csv"), []byte(mustRead(t, "../testdata/us_stat/moodys_june30.csv")), 0o644); err != nil {
		t.Fatal(err)
	}
	basis := func(nf string) string {
		return fmt.Sprintf(`label: {valuation_basis: x, regulatory_regime: y}
rate_tables:
  moodys: moodys.csv
products:
  term:
    bands:
      - {name: C, issued_from: 2020-01-01, issued_to: 2099-12-31, mortality: %s,
         valuation_rate: {formula: life_svl, series: moodys, seed: {year: 1981, le10: 0.045, 10to20: 0.045, gt20: 0.045}},
         nonforfeiture_rate: %s,
         options: {method: crvm, table_age_basis: anb, policy_age_basis: anb}}
`, mustAbs(t, cso17), nf)
	}
	write := func(body string) string {
		p := filepath.Join(dir, "basis.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	b, err := loadUSStatBasis(write(basis("{formula: life_nf_125, floor: none}")))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		years   int
		val, nf float64
	}{{10, 0.0425, 0.0525}, {20, 0.0375, 0.0475}, {30, 0.035, 0.045}} {
		mp := term40(c.years)
		mp.ID, mp.IssueDate = "x", date(t, "2026-03-15")
		pb, err := b.resolve(projection.ProductTerm, &mp)
		if err != nil {
			t.Fatal(err)
		}
		if pb.valuationRate != c.val || pb.nonforfeitureRate != c.nf {
			t.Errorf("%d-year term, 2026: valuation %v, nonforfeiture %v; want %v, %v", c.years, pb.valuationRate, pb.nonforfeitureRate, c.val, c.nf)
		}
	}
	for _, c := range []struct{ nf, want string }{
		{"{formula: life_nf_125}", "floor"},
		{"{formula: life_nf_125, floor: 0.04, tie: up}", "tie"},
		{"{formula: life_svl, series: moodys, seed: {year: 1981, le10: 0.045, 10to20: 0.045, gt20: 0.045}}", "life_svl is a valuation rate formula"},
		{"{fixed: 0.05, tie: half_up}", "only a formula rate takes it"},
		{"{table: moodys}", "is a reference series"},
	} {
		if _, err := loadUSStatBasis(write(basis(c.nf))); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.nf, err, c.want)
		}
	}
	// valuation_rate.series is a path key (a spia band's series is a file):
	// through extends a life_svl series name still finds its rate_tables
	// series, and a series may also be given as a file.
	child := filepath.Join(t.TempDir(), "child.yaml")
	if err := os.WriteFile(child, []byte("extends: "+write(basis("{formula: life_nf_125, floor: none}"))+"\nlabel: {valuation_basis: child, regulatory_regime: y}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadUSStatBasis(child); err != nil {
		t.Errorf("life_svl through extends: %v", err)
	}
	if _, err := loadUSStatBasis(write(strings.Replace(basis("{formula: life_nf_125, floor: none}"), "series: moodys", "series: moodys.csv", 1))); err != nil {
		t.Errorf("life_svl on a series file: %v", err)
	}
	// The 4% floor (Model 808): 2021 > 20 years is 3.75% without, 4.00% with (R5).
	b, err = loadUSStatBasis(write(basis("{formula: life_nf_125, floor: 0.04}")))
	if err != nil {
		t.Fatal(err)
	}
	mp := term40(30)
	mp.ID, mp.IssueDate = "x", date(t, "2021-03-15")
	pb, err := b.resolve(projection.ProductTerm, &mp)
	if err != nil {
		t.Fatal(err)
	}
	if pb.nonforfeitureRate != 0.04 {
		t.Errorf("2021 > 20 years with the 4%% floor: %v", pb.nonforfeitureRate)
	}
}

// In-force counts: a record of 10 policies, projected with deaths and
// lapses, holds the per-policy reserve × the policies in force at each
// month-end, and at the valuation date the opening in force × the value
// there; the policy summary's method names the band.
func TestUSStatInForceCounts(t *testing.T) {
	tbl, err := assumptions.LoadSelectUltimateCSV(cso80)
	if err != nil {
		t.Fatal(err)
	}
	b := &assumptions.Basis{
		MortalityTable:    assumptions.Flat(tbl),
		MortalityScalar:   assumptions.Flat(1.0),
		LapseByPolicyYear: assumptions.Flat([]float64{0.05}),
		DiscountRate:      0.05,
	}
	val := date(t, "2026-01-31")
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 120, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	cfg := lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "")
	rb, err := NewStatutory(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(projection.ProductWholeLife).ReserveBasis)
	// Issued three years and four months before the valuation date.
	mp := projection.ModelPoint{ID: "wl45", IssueAge: 45, IssueDate: date(t, "2022-10-01"), Face: 1000, PolicyCount: 10,
		PremiumMode: projection.Annual, PayYears: 55, ModalPremium: 20}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	cf := r.Flows
	ref := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "", projection.ModelPoint{IssueAge: 45, IssueDate: date(t, "2022-10-01"), PayYears: 55, ModalPremium: 20})
	start := r.Summary.ModelPoint.DurationMonths
	if cf.Deaths[0] <= 0 {
		t.Fatal("no deaths projected")
	}
	check(t, "opening reserve", r.Summary.OpeningReserve, cf.InForce[0]*ref.v[start], 1e-9)
	if cf.InForce[0] != 10 {
		t.Fatalf("opening in force %v", cf.InForce[0])
	}
	for m := range 119 {
		check(t, fmt.Sprintf("reserve_eom month %d", m), cf.Reserves[m], cf.InForce[m+1]*ref.v[start+m+1], 1e-9)
	}
	if got := r.Summary.ReserveMethod; got != "US statutory CRVM (band A)" {
		t.Errorf("reserve_method %q", got)
	}
}

// An endowment line's policy (the term and the maturity benefit from its
// endowment block, Summary.Endowment) gives Appendix A's 20E (L1, L3); its
// survival benefits are refused.
func TestUSStatEndowmentProduct(t *testing.T) {
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductEndowment, cso80, "0.045", "crvm", ""))
	if err != nil {
		t.Fatal(err)
	}
	mp := projection.ModelPoint{ID: "e", IssueAge: 45, IssueDate: date(t, l1Issue), Face: 1000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 50}
	mp.Traditional.CoverageYears = 20
	pb, err := b.resolve(projection.ProductEndowment, &mp)
	if err != nil {
		t.Fatal(err)
	}
	v, err := usStatLife{}.policyValues(&mp, pb, 300, &assumptions.PolicyEndowment{MaturityPct: 1})
	if err != nil {
		t.Fatal(err)
	}
	for yr, want := range map[int]float64{1: 11.694596, 10: 374.805561, 20: 1000} {
		check(t, fmt.Sprintf("20E V%d", yr), v[12*yr], want, tol6)
	}
	if v[241] != 0 {
		t.Errorf("after maturity: %v", v[241])
	}
	_, err = usStatLife{}.policyValues(&mp, pb, 300, &assumptions.PolicyEndowment{MaturityPct: 1, SurvivalBenefits: []assumptions.SurvivalBenefit{{PolicyYear: 5, PctOfFace: 0.1}}})
	if err == nil || !strings.Contains(err.Error(), "survival benefits") {
		t.Errorf("survival benefits: %v", err)
	}
}

// A survival benefit of 0% of the face, how a page saves Survival benefits
// On with nothing typed (ACT-346), is none: the CRVM and VM-20 NPR reserves
// are those with no survival benefits, on an endowment and a pure one, as
// of issue and in force; a benefit that pays is still refused.
func TestUSStatZeroSurvivalBenefitIsNone(t *testing.T) {
	for _, method := range []string{"crvm", "vm20_npr"} {
		b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductEndowment, cso80, "0.045", method, "timing: terminal_interpolated"))
		if err != nil {
			t.Fatal(err)
		}
		mp := projection.ModelPoint{ID: "z", IssueAge: 45, IssueDate: date(t, "2000-01-01"), Face: 1000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 55}
		mp.Traditional.CoverageYears = 20
		pb, err := b.resolve(projection.ProductEndowment, &mp)
		if err != nil {
			t.Fatal(err)
		}
		values := func(pure bool, sb ...assumptions.SurvivalBenefit) ([]float64, error) {
			return usStatLife{}.policyValues(&mp, pb, 300, &assumptions.PolicyEndowment{MaturityPct: 1, NoDeathBenefit: pure, SurvivalBenefits: sb})
		}
		for _, pure := range []bool{false, true} {
			want, err := values(pure)
			if err != nil {
				t.Fatalf("%s, pure %v: %v", method, pure, err)
			}
			if want[120] <= 0 {
				t.Fatalf("%s, pure %v: no reserve to compare", method, pure)
			}
			got, err := values(pure, assumptions.SurvivalBenefit{PolicyYear: 1})
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("%s, pure %v: a benefit of 0%% moves the reserve or is refused: %v", method, pure, err)
			}
			if _, err := values(pure, assumptions.SurvivalBenefit{PolicyYear: 1}, assumptions.SurvivalBenefit{PolicyYear: 5, PctOfFace: 0.1}); err == nil || !strings.Contains(err.Error(), "survival benefits") {
				t.Errorf("%s, pure %v: a benefit of 10%%: %v", method, pure, err)
			}
		}
	}
}

// table_age_basis alb with policy_age_basis anb converts the band's table
// (R10: 1980 CSO male ANB 45 = 0.004550) and says so; a select table is
// refused.
func TestUSStatAgeBasisConversion(t *testing.T) {
	p := strings.Replace(mustRead(t, lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "")), "policy_age_basis: alb", "policy_age_basis: anb", 1)
	b, err := loadUSStatBasis(writeFile(t, p))
	if err != nil {
		t.Fatal(err)
	}
	bd := &b.products[projection.ProductWholeLife][0]
	tbl, err := bd.life.tableFor(bd.table, "", assumptions.TableKey{Sex: assumptions.Male})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "ANB 45", tbl.Qx(45, 1), 0.004550, 1e-12)
	check(t, "ANB 35", tbl.Qx(35, 1), 0.002110, 1e-12)
	if notes := b.Notes(projection.ProductWholeLife); len(notes) != 1 || !strings.Contains(notes[0], "is ALB and the policies' ages ANB") {
		t.Errorf("notes %q", notes)
	}
	p = strings.Replace(mustRead(t, lifeBasisFile(t, projection.ProductTerm, cso17, "0.045", "crvm", "")), "policy_age_basis: anb", "policy_age_basis: alb", 1)
	if _, err := loadUSStatBasis(writeFile(t, p)); err == nil || !strings.Contains(err.Error(), "select table") {
		t.Errorf("select table conversion: %v", err)
	}
}

// The "XXX is deferred" run-log note is gone (USL02_1 Phase 3): R1's term
// bands reaching 2000 are valued under Model 830.
func TestUSStatXXXNote(t *testing.T) {
	b, err := loadUSStatBasis(r1Basis)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range b.Notes(projection.ProductTerm) {
		if strings.Contains(n, "XXX") || strings.Contains(n, "Model 830") {
			t.Errorf("term note %q: Model 830 is no longer deferred (USL02_1 Phase 3)", n)
		}
	}
	if n := b.Notes(projection.ProductWholeLife); len(n) != 0 {
		t.Errorf("whole life notes %q", n)
	}
}
