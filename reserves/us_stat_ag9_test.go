package reserves

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// Appendix A's AG IX examples (the US statutory spec's
// appendix_a_worked_examples.md, A.P: P13, P17, P18; the arithmetic is
// printed by us_stat/oracles/appendix_a_payout.py P13 P17 P18). P17 and P18
// are on the shared payout basis (us_stat_payout_test.go): the 2012 IAR
// generational, issue 1 January 2026, 4.50%.

// p13Schedule lays (month, amount) payments out as a schedule from issue.
func p13Schedule(pays [][2]float64) ([]bool, []float64, int) {
	last := int(pays[len(pays)-1][0])
	due, amount := make([]bool, last+13), make([]float64, last+13)
	for _, p := range pays {
		due[int(p[0])], amount[int(p[0])] = true, p[1]
	}
	return due, amount, len(due) - 1
}

// p13Cases are P13's cases a–m (the oracle's ex_P13).
func p13Cases() map[string][][2]float64 {
	const p = 10000.0
	gen := func(n int, f func(k int) (float64, float64)) [][2]float64 {
		out := make([][2]float64, n)
		for k := range out {
			m, a := f(k)
			out[k] = [2]float64{m, a}
		}
		return out
	}
	return map[string][][2]float64{
		"a": gen(20, func(k int) (float64, float64) { return float64(12 * (k + 1)), p }),
		"b": gen(20, func(k int) (float64, float64) { return float64(14 + 12*k), p }),
		"c": gen(240, func(k int) (float64, float64) { return float64(13 + k), 1000 }),
		"d": gen(10, func(k int) (float64, float64) { return float64(12 + 24*k), p }),
		"e": gen(20, func(k int) (float64, float64) { return float64(12 * (k + 1)), p * math.Pow(1.02, float64(k)) }),
		"f": gen(10, func(k int) (float64, float64) { return float64(12 * (k + 1)), p * math.Pow(1.20, float64(k)) }),
		"g": gen(20, func(k int) (float64, float64) {
			extra := 0.0
			if (k+1)%5 == 0 {
				extra = 4 * p
			}
			return float64(12 * (k + 1)), p + extra
		}),
		"h": gen(20, func(k int) (float64, float64) { return float64(12 * (k + 1)), p * math.Pow(1.15, float64(min(k, 5))) }),
		"i": gen(20, func(k int) (float64, float64) { return float64(12 * (k + 1)), p }), // dividends left out
		"j": gen(240, func(k int) (float64, float64) { return float64(6 + k), 1000 }),
		"k": gen(240, func(k int) (float64, float64) { return float64(1 + k), 1000 }),
		"l": gen(4, func(k int) (float64, float64) { return float64(12 * (k + 1)), p }),
		"m": gen(5, func(k int) (float64, float64) { return float64(12 * (k + 1)), p }),
	}
}

var contractYears = ag9Options{partial: ag9PartialLiteral, yearBasis: ag9Contract}

// P13: the immediate annuity test on cases a–n.
func TestUSStatP13ImmediateAnnuityTest(t *testing.T) {
	cases := p13Cases()
	// Literal reading: T F T F T F F T T F T, then the five-year rule l, m.
	want := map[string]bool{"a": true, "b": false, "c": true, "d": false, "e": true, "f": false, "g": false, "h": true,
		"i": true, "j": false, "k": true, "l": false, "m": true}
	period := map[string]int{"f": 120, "l": 48, "m": 60}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m"} {
		due, amount, last := p13Schedule(cases[id])
		r, err := ag9Test(due, amount, last, 1, contractYears)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if r.immediate != want[id] {
			t.Errorf("case %s: immediate %v, want %v (%s)", id, r.immediate, want[id], r.describe())
		}
		if p, ok := period[id]; ok && r.periodMonths != p {
			t.Errorf("case %s: period %d months, want %d", id, r.periodMonths, p)
		}
		if id <= "k" && !r.fiveYear {
			t.Errorf("case %s: the five-year rule should change nothing (period %d months)", id, r.periodMonths)
		}
	}
	// Max year-on-year ratios f / g / h (1e-12); h passes at exactly 115%.
	for id, w := range map[string]float64{"f": 1.2, "g": 5, "h": 1.15, "c": 12.0 / 11, "k": 12.0 / 11, "e": 1.02} {
		due, amount, last := p13Schedule(cases[id])
		r, _ := ag9Test(due, amount, last, 1, contractYears)
		if math.Abs(r.maxRatio-w) > 1e-12 {
			t.Errorf("case %s: max ratio %.15f, want %.6f (1e-12)", id, r.maxRatio, w)
		} else {
			t.Logf("case %s: max ratio %.12f (want %.6f)", id, r.maxRatio, w)
		}
	}
	due, amount, last := p13Schedule(cases["h"])
	if r, _ := ag9Test(due, amount, last, 1, contractYears); !growthPasses(r.maxRatio) || !r.immediate {
		t.Errorf("case h at exactly 115%% fails: %s", r.describe())
	}
	// Case l: every test of AG IX but the five-year rule passes.
	due, amount, last = p13Schedule(cases["l"])
	if r, _ := ag9Test(due, amount, last, 1, contractYears); !r.within13 || !r.regular || !growthPasses(r.maxRatio) || r.fiveYear {
		t.Errorf("case l: %+v, want only the five-year rule failing", r)
	}
	// Case j: literal fails at 2.000000; skip passes at 1.000000; unset is
	// an error naming the key.
	due, amount, last = p13Schedule(cases["j"])
	r, _ := ag9Test(due, amount, last, 1, contractYears)
	if !r.partialFirst || math.Abs(r.maxRatio-2) > 1e-12 || r.immediate {
		t.Errorf("case j literal: %+v", r)
	}
	r, err := ag9Test(due, amount, last, 1, ag9Options{partial: ag9PartialSkip, yearBasis: ag9Contract})
	if err != nil || !r.immediate || math.Abs(r.maxRatio-1) > 1e-12 {
		t.Errorf("case j skip: immediate %v, max %v (%v)", r.immediate, r.maxRatio, err)
	}
	if _, err := ag9Test(due, amount, last, 1, ag9Options{yearBasis: ag9Contract}); err == nil || !strings.Contains(err.Error(), "ag9_partial_first_year") {
		t.Errorf("case j with ag9_partial_first_year unset: %v", err)
	}
	// Case k: the first contract year is partial, but both readings pass:
	// the key is not required.
	due, amount, last = p13Schedule(cases["k"])
	if r, err := ag9Test(due, amount, last, 1, ag9Options{yearBasis: ag9Contract}); err != nil || !r.immediate || !r.partialFirst {
		t.Errorf("case k unset: %+v, %v", r, err)
	}
}

// P13 case n: contract or calendar years (ag9_year_basis). Issued 1 July,
// monthly from month 0: 1,000 for months 0–17, then 1,160.
func TestUSStatP13YearBasis(t *testing.T) {
	pays := make([][2]float64, 240)
	for k := range pays {
		a := 1000.0
		if k >= 18 {
			a = 1160
		}
		pays[k] = [2]float64{float64(k), a}
	}
	due, amount, last := p13Schedule(pays)
	for _, c := range []struct {
		basis     ag9YearBasis
		partial   ag9Partial
		max       float64
		partial1  bool
		immediate bool
	}{
		{ag9Contract, ag9PartialLiteral, 1.08, false, true},
		{ag9Contract, ag9PartialSkip, 1.08, false, true},
		{ag9Contract, ag9PartialUnset, 1.08, false, true}, // first year complete: not required
		{ag9Calendar, ag9PartialLiteral, 2, true, false},
		{ag9Calendar, ag9PartialSkip, 1.16, true, false},
		{ag9Calendar, ag9PartialUnset, 2, true, false}, // not immediate either way: not required
	} {
		r, err := ag9Test(due, amount, last, 7, ag9Options{partial: c.partial, yearBasis: c.basis})
		name := fmt.Sprintf("%s/%q", c.basis, c.partial)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if math.Abs(r.maxRatio-c.max) > 1e-12 || r.partialFirst != c.partial1 || r.immediate != c.immediate {
			t.Errorf("%s: max %.12f partial %v immediate %v; want %.6f %v %v", name, r.maxRatio, r.partialFirst, r.immediate, c.max, c.partial1, c.immediate)
		} else {
			t.Logf("%s: max ratio %.12f, immediate %v", name, r.maxRatio, r.immediate)
		}
	}
}

// The test on a record's own schedule: immediate life annuities pass, a
// DIA fails the 13 months, P1(b)'s monthly certain annuity (first contract
// year partial, both readings passing) needs no ag9_partial_first_year.
func TestUSStatAG9OnSchedule(t *testing.T) {
	band := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.05}, deferred_valuation_rate: {fixed: 0.045}", iarOptions(t, "udd")))
	life := value(t, payoutMP(assumptions.Male, 65), band)
	if !life.ag9.immediate || life.rate != 0.05 {
		t.Errorf("annual life annuity: %s, rate %v", life.ag9.describe(), life.rate)
	}
	dia := value(t, p10(false), band)
	if dia.ag9.immediate || dia.ag9.within13 || dia.rate != 0.045 {
		t.Errorf("DIA: %s, rate %v", dia.ag9.describe(), dia.rate)
	}
	mp := payoutMP(assumptions.Male, 65)
	mp.Annuity.Form, mp.Annuity.CertainYears, mp.Annuity.Frequency, mp.Annuity.Payment = projection.AnnuityCertain, 10, projection.Monthly, 1000
	if pv := value(t, mp, band); !pv.ag9.immediate || !pv.ag9.partialFirst {
		t.Errorf("monthly certain: %s (partial first %v)", pv.ag9.describe(), pv.ag9.partialFirst)
	}
	// Case j as a record: monthly from month 6 (first_payment_date 1 July).
	mp = payoutMP(assumptions.Male, 65)
	mp.Annuity.Frequency, mp.Annuity.Payment = projection.Monthly, 1000
	mp.Annuity.FirstPaymentDate = time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	if _, err := valuePayout(&mp, band); err == nil || !strings.Contains(err.Error(), "ag9_partial_first_year") {
		t.Errorf("case j record, key unset: %v", err)
	}
	skip := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.05}", "{mortality_improvement: {scale: "+mustAbs(t, scaleG2)+", base_year: 2012}, fractional_ages: udd, ag9_partial_first_year: skip}"))
	if pv := value(t, mp, skip); !pv.ag9.immediate || pv.rate != 0.05 {
		t.Errorf("case j record, skip: %s", pv.ag9.describe())
	}
	// Case l as a record: a 4-year certain annuity is a lump sum.
	mp = payoutMP(assumptions.Male, 65)
	mp.Annuity.Form, mp.Annuity.CertainYears = projection.AnnuityCertain, 4
	if pv := value(t, mp, band); pv.ag9.immediate || pv.ag9.periodMonths != 48 || pv.rate != 0.045 {
		t.Errorf("4-year certain: %s, rate %v", pv.ag9.describe(), pv.rate)
	}
}

// A record failing the test takes deferred_valuation_rate (case f: 10
// annual payments growing 20% a year, certain), and is refused when the
// band gives none.
func TestUSStatAG9DeferredRate(t *testing.T) {
	mp := payoutMP(assumptions.Male, 65)
	mp.Annuity.Form, mp.Annuity.CertainYears, mp.Annuity.COLARate = projection.AnnuityCertain, 10, 0.20
	band := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.05}, deferred_valuation_rate: {fixed: 0.04}", ""))
	pv := value(t, mp, band)
	if pv.ag9.immediate || math.Abs(pv.ag9.maxRatio-1.2) > 1e-12 {
		t.Fatalf("case f: %s", pv.ag9.describe())
	}
	want := func(i float64) float64 {
		s := 0.0
		for k := 1; k <= 10; k++ {
			s += 10000 * math.Pow(1.2, float64(k-1)) * math.Pow(1+i, -float64(k))
		}
		return s
	}
	rel(t, "case f reserve at the deferred rate 4%", pv.at(stPrimary, 0), want(0.04), 1e-12)
	if math.Abs(pv.at(stPrimary, 0)-want(0.05)) < 1 {
		t.Errorf("case f valued at the immediate rate")
	}
	none := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.05}", ""))
	if _, err := valuePayout(&mp, none); err == nil || !strings.Contains(err.Error(), "deferred_valuation_rate") {
		t.Errorf("case f with no deferred_valuation_rate: %v", err)
	}
	// The table form, by the guarantee duration to the first payment.
	table := "rate_tables:\n  by_year: " + mustAbs(t, "../testdata/us_stat/payout_rate_year.csv") + "\n"
	tb := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.05}, deferred_valuation_rate: {table: by_year}", "", table))
	if pv := value(t, mp, tb); pv.rate != 0.045 {
		t.Errorf("case f on the table: %v, want the 2026 le10 rate 0.045", pv.rate)
	}
}

// impairedMP is a life-only annual immediate contract issued 1 January 2026.
func impairedMP(age int, payment float64) projection.ModelPoint {
	mp := payoutMP(assumptions.Male, age)
	mp.Annuity.Payment = payment
	return mp
}

// absTol checks got against want to an absolute tolerance.
func absTol(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if d := math.Abs(got - want); !(d <= tol) {
		t.Errorf("%s: %.12f, want %.12f (difference %.1e, tolerance %.0e)", what, got, want, d, tol)
	} else {
		t.Logf("%s: %.12f (want %.12f, difference %.1e ≤ %.0e)", what, got, want, d, tol)
	}
}

// P17: AG IX-A, male 40, target life expectancy 25.0, 24,000 a year.
func TestUSStatP17IXA(t *testing.T) {
	band := sharedBand(t, "0.045", "udd")
	std := value(t, impairedMP(40, 24000), band)
	mp := impairedMP(40, 24000)
	mp.Annuity.Impairment, mp.Annuity.UnderwrittenLE = projection.ImpairmentIXA, 25
	imp := value(t, mp, band)
	absTol(t, "standard complete life expectancy", imp.impairment.standardLE, 49.890388482, 1e-9)
	absTol(t, "c", imp.impairment.extra, 0.03006887, 1e-8)
	absTol(t, "life expectancy with c", imp.impairment.impairedLE, 25.000000000, 1e-9)
	at := func(pv *payoutValues, d int) float64 {
		if d == 0 {
			return pv.at(stPrimary, 0)
		}
		return pv.after(stPrimary, 12*d)
	}
	for i, d := range []int{0, 5, 10} {
		rel(t, fmt.Sprintf("reserve with c at %d", d), at(imp, d), []float64{296004.634809, 291247.722944, 284960.604590}[i], 1e-6)
		rel(t, fmt.Sprintf("standard reserve at %d", d), at(std, d), []float64{461600.636946, 446143.404801, 427676.114021}[i], 1e-8)
	}
	prev := 0.0
	for _, d := range []int{0, 5, 10, 20, 30} {
		r := at(imp, d) / at(std, d)
		if r <= prev {
			t.Errorf("ratio to standard at %d: %.6f, not above %.6f", d, r, prev)
		}
		prev = r
	}
	// A target at or above the standard expectation needs no extra deaths.
	mp.Annuity.UnderwrittenLE = 55
	if pv := value(t, mp, band); pv.impairment.extra != 0 || pv.at(stPrimary, 0) != std.at(stPrimary, 0) {
		t.Errorf("target above standard: c %v", pv.impairment.extra)
	}
}

// p18Band is the shared basis with ix_c_rate 4.50% and the options extra.
func p18Band(t *testing.T, extra string) *usStatBand {
	opts := "{mortality_improvement: {scale: " + mustAbs(t, scaleG2) + ", base_year: 2012}, fractional_ages: udd" + extra + "}"
	return loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.045}, ix_c_rate: {fixed: 0.045}", opts))
}

// p18MP is P18's contract: male 75, 12,000 a year, IX-C at reduction red.
func p18MP(red float64) projection.ModelPoint {
	mp := impairedMP(75, 12000)
	mp.Annuity.Impairment, mp.Annuity.MedicalLEReduction, mp.Annuity.MedicalLEReductionGiven = projection.ImpairmentIXC, red, true
	return mp
}

// checkP18 asserts P18's values on an impaired contract's valuation.
func checkP18(t *testing.T, imp *payoutValues, band *usStatBand) {
	t.Helper()
	std := value(t, impairedMP(75, 12000), band)
	rated := value(t, impairedMP(83, 12000), band)
	if !imp.impairment.applied || imp.impairment.ratedAge != 83 {
		t.Fatalf("qualifies %v, rated age %d; want true, 83", imp.impairment.applied, imp.impairment.ratedAge)
	}
	absTol(t, "standard complete life expectancy", imp.impairment.standardLE, 15.847763042, 1e-9)
	// Step 2's table: the rated ages' life expectancy (9 decimals) and
	// reduction (6 decimals) on the 2026 cohort; 84 exceeds 40% and is
	// refused.
	for _, r := range []struct {
		age       int
		le, red   float64
		allowable bool
	}{{80, 11.897480482, 0.249264, true}, {81, 11.164551100, 0.295512, true}, {82, 10.458866137, 0.340041, true},
		{83, 9.780555177, 0.382843, true}, {84, 9.124104727, 0.424265, false}} {
		q, err := band.payout.annualRates(band, r.age, 2026, assumptions.TableKey{Sex: assumptions.Male})
		if err != nil {
			t.Fatal(err)
		}
		le := completeLE(q)
		red := 1 - le/imp.impairment.standardLE
		// At the appendix's printed precision: the same digits.
		if got, want := fmt.Sprintf("%.9f / %.6f", le, red), fmt.Sprintf("%.9f / %.6f", r.le, r.red); got != want {
			t.Errorf("rated age %d: life expectancy / reduction %s, want %s", r.age, got, want)
		} else {
			t.Logf("rated age %d: life expectancy / reduction %s (as printed)", r.age, got)
		}
		if ok := red <= imp.impairment.valuationReduction; ok != r.allowable {
			t.Errorf("rated age %d: reduction %.6f against %.2f allowed %v, want %v", r.age, red, imp.impairment.valuationReduction, ok, r.allowable)
		}
	}
	if imp.impairment.ratedAge == 84 {
		t.Error("rated age 84 (reduction over 40%) was not refused")
	}
	rel(t, "PV at the rated age", imp.impairment.targetPV, 84071.355858, 1e-8)
	absTol(t, "c", imp.impairment.extra, 0.04933281, 1e-8)
	absTol(t, "life expectancy with c", imp.impairment.impairedLE, 10.127669877, 1e-8)
	at := func(pv *payoutValues, d int) float64 {
		if d == 0 {
			return pv.at(stPrimary, 0)
		}
		return pv.after(stPrimary, 12*d)
	}
	mins := []float64{84071.355858, 72260.984299, 58147.503709, 43416.365964, 30788.483785}
	stds := []float64{123717.510890, 100850.383922, 77122.444124, 55122.893784, 37819.784071}
	rateds := []float64{84071.355858, 61771.261188, 43029.367112, 29393.061379, 19240.759951}
	for i, d := range []int{0, 5, 10, 15, 20} {
		rel(t, fmt.Sprintf("minimum reserve at %d", d), at(imp, d), mins[i], 1e-6)
		rel(t, fmt.Sprintf("standard reserve at %d", d), at(std, d), stds[i], 1e-8)
		rel(t, fmt.Sprintf("rated-age reserve at %d", d), at(rated, d), rateds[i], 1e-8)
		// The held reserve is the greater of the rated-age reserve and the
		// minimum: the minimum, here, at every duration (equal at issue, to
		// the solve's tolerance).
		if at(rated, d) > at(imp, d)*(1+1e-10) {
			t.Errorf("duration %d: the rated-age reserve %.6f is above the minimum %.6f", d, at(rated, d), at(imp, d))
		}
	}
}

// P18: AG IX-C, male 75, 40% reduction, 12,000 a year, 4.50%.
func TestUSStatP18IXC(t *testing.T) {
	band := p18Band(t, "")
	mp := p18MP(0.40)
	checkP18(t, value(t, mp, band), band)
	// 20% does not qualify: a standard life.
	weak := value(t, p18MP(0.20), band)
	std := value(t, impairedMP(75, 12000), band)
	if weak.impairment.applied || weak.at(stPrimary, 0) != std.at(stPrimary, 0) {
		t.Errorf("a 20%% reduction qualifies (c %v)", weak.impairment.extra)
	}
	// A qualifying record needs ix_c_rate.
	noRate := sharedBand(t, "0.045", "udd")
	if _, err := valuePayout(&mp, noRate); err == nil || !strings.Contains(err.Error(), "ix_c_rate") {
		t.Errorf("no ix_c_rate: %v", err)
	}
}

// ix_c_qualifying_table pricing: with a pricing table equal to the
// valuation table (the 2026 male cohort's diagonal from age 75, as an
// ultimate table), P18 reproduces; a line with no best-estimate mortality
// is refused when it loads.
func TestUSStatP18IXCPricingTable(t *testing.T) {
	band := p18Band(t, ", ix_c_qualifying_table: pricing")
	if band.payout.ag9.ixcTable != ixcPricing {
		t.Fatalf("ix_c_qualifying_table: %q", band.payout.ag9.ixcTable)
	}
	diag, err := band.payout.gen.Diagonal(75, 2026, assumptions.TableKey{Sex: assumptions.Male})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("sex,attained_age,rate\n")
	for age := 0; age <= 120; age++ {
		q := 0.001
		if age >= 75 {
			q = diag[age-75]
		}
		fmt.Fprintf(&b, "M,%d,%v\nF,%d,%v\n", age, q, age, q)
	}
	p := filepath.Join(t.TempDir(), "pricing.csv")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	tbl, err := assumptions.LoadSelectUltimateCSV(p)
	if err != nil {
		t.Fatal(err)
	}
	pricing := &assumptions.Basis{MortalityTable: assumptions.Flat(tbl), MortalityScalar: assumptions.Flat(1.0), MortalityAdditive: assumptions.Flat(0.0)}
	mp := p18MP(0.40)
	pv, err := valuePayoutWith(&mp, band, pricing)
	if err != nil {
		t.Fatal(err)
	}
	absTol(t, "valuation-table reduction", pv.impairment.valuationReduction, 0.40, 1e-12)
	checkP18(t, pv, band)
	// No pricing basis on the line.
	if _, err := valuePayoutWith(&mp, band, nil); err == nil || !strings.Contains(err.Error(), "best-estimate") {
		t.Errorf("pricing with no basis: %v", err)
	}
	b2, err := loadUSStatBasis(payoutBasisFile(t, "{fixed: 0.045}, ix_c_rate: {fixed: 0.045}", "{fractional_ages: udd, ix_c_qualifying_table: pricing}"))
	if err != nil {
		t.Fatal(err)
	}
	u := &USStat{basis: b2, product: projection.ProductSPIA}
	if err := u.checkPricing(projection.ProductSPIA, &assumptions.Basis{}); err == nil || !strings.Contains(err.Error(), "best-estimate mortality") {
		t.Errorf("load check, no mortality: %v", err)
	}
	noDeaths := &assumptions.Basis{MortalityTable: assumptions.Flat(tbl), NoMortalityTable: true} // a file with no mortality.table
	if err := u.checkPricing(projection.ProductSPIA, noDeaths); err == nil {
		t.Error("load check, the no-deaths table taken for best-estimate mortality")
	}
	if _, err := valuePayoutWith(&mp, band, noDeaths); err == nil || !strings.Contains(err.Error(), "best-estimate") {
		t.Errorf("pricing on the no-deaths table: %v", err)
	}
	if err := u.checkPricing(projection.ProductSPIA, pricing); err != nil {
		t.Errorf("load check with mortality: %v", err)
	}
}

// The AG IX band keys: each error names its key.
func TestUSStatAG9BasisErrors(t *testing.T) {
	for _, c := range []struct{ rate, options, want string }{
		{"{fixed: 0.045}", "{ag9_partial_first_year: annualize}", "ag9_partial_first_year"},
		{"{fixed: 0.045}", "{ag9_year_basis: fiscal}", "ag9_year_basis"},
		{"{fixed: 0.045}", "{ix_c_qualifying_table: experience}", "ix_c_qualifying_table"},
		{"{fixed: 0.045}, deferred_valuation_rate: {formula: spia_080}", "", "deferred_valuation_rate"},
		{"{fixed: 0.045}, ix_c_rate: {table: nope}", "", "ix_c_rate"},
	} {
		_, err := loadUSStatBasis(payoutBasisFile(t, c.rate, c.options))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: %v, want an error naming %s", c.rate, c.options, err, c.want)
		}
	}
	// A life product takes neither AG IX rate.
	dir := t.TempDir()
	body := "label: {valuation_basis: x, regulatory_regime: y}\nproducts:\n  whole_life:\n    bands:\n      - {name: A, issued_from: 2000-01-01, issued_to: 2099-12-31, mortality: " +
		mustAbs(t, "../tables/USA_Mortality/1980_cso_ultimate_alb.csv") + ", valuation_rate: {fixed: 0.04}, nonforfeiture_rate: {fixed: 0.05}, deferred_valuation_rate: {fixed: 0.04}}\n"
	p := filepath.Join(dir, "b.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadUSStatBasis(p); err == nil || !strings.Contains(err.Error(), "deferred_valuation_rate") {
		t.Errorf("whole_life with deferred_valuation_rate: %v", err)
	}
}

// The run log's notes: counts by classification, rate and impairment, and
// the first yamlx.MaxRecordNotes model points' notes; the rest counted.
func TestUSStatAG9RecordNotes(t *testing.T) {
	band := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.045}, deferred_valuation_rate: {fixed: 0.04}, ix_c_rate: {fixed: 0.045}", iarOptions(t, "udd")))
	tally := &ag9Tally{}
	mp := p18MP(0.40)
	mp.ID = "R1"
	tally.add(&mp, band.name, value(t, mp, band))
	dia := p10(false)
	dia.ID = "D1"
	tally.add(&dia, band.name, value(t, dia, band))
	notes := strings.Join(tally.lines(), "\n")
	for _, w := range []string{"AG IX: 1 model points (1.00 policies): immediate annuity on valuation_rate, impaired (AG IX-C)",
		"AG IX: 1 model points (1.00 policies): not an immediate annuity on deferred_valuation_rate, standard life",
		"model point R1: AG IX: immediate annuity", "rate 4.5000% (valuation_rate", "rated age 83",
		"model point D1: AG IX: not an immediate annuity: first payment in policy month 120", "rate 4.0000% (deferred_valuation_rate"} {
		if !strings.Contains(notes, w) {
			t.Errorf("notes %q lack %q", notes, w)
		}
	}
	// Bounded: a block of any size lists yamlx.MaxRecordNotes model points.
	tally.reset()
	pv := value(t, dia, band)
	for range yamlx.MaxRecordNotes + 7 {
		tally.add(&dia, band.name, pv)
	}
	lines := tally.lines()
	if len(lines) != 1+yamlx.MaxRecordNotes+1 || !strings.Contains(lines[0], fmt.Sprintf("%d model points", yamlx.MaxRecordNotes+7)) ||
		!strings.Contains(lines[len(lines)-1], "7 more model points not listed") {
		t.Errorf("%d lines; first %q, last %q", len(lines), lines[0], lines[len(lines)-1])
	}
	var none *ag9Tally // unbound: records nothing
	none.add(&dia, band.name, pv)
	if none.lines() != nil {
		t.Error("a nil tally has lines")
	}
}

// Through the engine and the Basis binders: an impaired record's reserve is
// the impaired valuation's; CheckMortality refuses pricing on a line with
// no best-estimate mortality; RecordNotes gives the valued model points'
// notes, recorded by the valuation itself.
func TestUSStatAG9ThroughProjection(t *testing.T) {
	basis := payoutBasisFile(t, "{fixed: 0.045}, ix_c_rate: {fixed: 0.045}", "{mortality_improvement: {scale: "+mustAbs(t, scaleG2)+", base_year: 2012}, fractional_ages: udd, ix_c_qualifying_table: pricing}")
	cfg := filepath.Join(filepath.Dir(basis), "reserves.yaml")
	if err := os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: basis.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rb, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	exp, err := assumptions.LoadBasis("../testdata/liability_assumptions_spia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := rb.CheckMortality(projection.ProductSPIA, exp); err != nil {
		t.Errorf("a line with best-estimate mortality: %v", err)
	}
	if err := rb.CheckMortality(projection.ProductSPIA, &assumptions.Basis{}); err == nil || !strings.Contains(err.Error(), "ix_c_qualifying_table pricing") {
		t.Errorf("a line with none: %v", err)
	}
	rb = rb.ForProduct(projection.ProductSPIA).ForLineAssumptions(exp)
	rb.ResetRecordNotes()
	band := loadSpiaBand(t, basis)
	mp := impairedMP(40, 24000)
	mp.Annuity.Impairment, mp.Annuity.UnderwrittenLE, mp.PolicyCount = projection.ImpairmentIXA, 25, 10
	e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductSPIA, HorizonMonths: 120, ValuationDate: mp.IssueDate})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb)
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	pv := value(t, mp, band)
	rel(t, "opening reserve (IX-A)", r.Summary.OpeningReserve, 10*pv.at(stPrimary, r.ModelPoint.DurationMonths), 1e-12)
	rel(t, "opening reserve (P17 at issue)", r.Summary.OpeningReserve/10, 296004.634809, 1e-6)
	if n := strings.Join(rb.RecordNotes(), "\n"); !strings.Contains(n, "AG IX-A") || !strings.Contains(n, "immediate annuity") || !strings.Contains(n, "(10.00 policies)") {
		t.Errorf("record notes: %q", n)
	}
}

// A contract in force at the valuation date is tested as issued (USL01_5a):
// P3's life annuity issued 1 January 2018, valued in 2026 with 8 payments
// made, is an immediate annuity on valuation_rate, not deferred (its first
// payment after the valuation date is 97 months from issue), and its
// values are the new issue's.
func TestUSStatAG9InForceTestedAsIssued(t *testing.T) {
	band := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.045}, deferred_valuation_rate: {fixed: 0.04}", iarOptions(t, "udd")))
	issued := payoutMP(assumptions.Male, 65)
	issued.IssueDate = time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC)
	seasoned := issued
	seasoned.DurationMonths, seasoned.PaidMonths = 96, 96
	want, got := value(t, issued, band), value(t, seasoned, band)
	if !got.ag9.immediate || got.rate != 0.045 {
		t.Fatalf("in force: %s at %v; want an immediate annuity at 0.045", got.ag9.describe(), got.rate)
	}
	for _, m := range []int{96, 97, 120, 240} {
		if a, b := got.at(stPrimary, m), want.at(stPrimary, m); a != b {
			t.Errorf("month %d: in force %v, as issued %v", m, a, b)
		}
	}
}
