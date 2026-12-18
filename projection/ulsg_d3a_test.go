package projection

// Tests of SPEC_D3a: the shadow account's month computed once for the
// opening rebuild and the roll-forward (shadowMonth), and the shadow COI
// table's rate basis.

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The rebuilt opening shadow value is the value the monthly step gives
// rolled from issue, on a shadow account with a premium load split at
// target, a policy fee, a per-1,000 charge, a % of AV charge and a COI
// scale by attained age.
func TestD3aRebuiltShadowMatchesRollForward(t *testing.T) {
	coi := make([]float64, 121)
	for i := range coi {
		coi[i] = 0.8 + float64(i)/40
	}
	sh := sgShadow("sh", 0.035, 6, coi)
	sh.HasLoadSplit = true
	sh.PremiumLoadUpToTarget, sh.PremiumLoadExcess = assumptions.Flat([]float64{0.35, 0.08}), assumptions.Flat([]float64{0.03})
	sh.Per1000FaceMonthly = assumptions.Flat([]float64{0.04, 0.04, 0.02})
	sh.PctOfAVAnnual = assumptions.Flat(0.003)
	b := sgBasis(t, 0, 0, sh)
	b.UniversalLife.NARDiscountRate = assumptions.Flat(0.01)
	mp := sgPoint(0, 110)
	mp.PremiumMode = Monthly
	from := sgGuarantee(projectUL(t, mp, b, 60).Flows.SG, "sh")
	for _, dur := range []int{1, 13, 30, 47} {
		mp.DurationMonths = dur
		at := sgGuarantee(projectUL(t, mp, b, 12).Flows.SG, "sh")
		if want := from.ShadowAtTiming[dur]; want == 0 || !near(at.ShadowAtTiming[0], want, 1e-9*math.Abs(want)) {
			t.Fatalf("duration %d: rebuilt %v, rolled from issue %v", dur, at.ShadowAtTiming[0], want)
		}
	}
}

// d3aMortality is a flat select and ultimate table of q below attained age
// last and 1 from it: a policy issued at 45 attains last at most.
func d3aMortality(t *testing.T, q float64, last int) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(selectTestHeader)
	rate := func(age int) string {
		if age >= last {
			return "1"
		}
		return strconv.FormatFloat(q, 'g', -1, 64)
	}
	for a := 0; a <= 120; a++ {
		addSelectTestRates(&sb, a, rate(a), rate(a+1), rate(a+2))
	}
	tbl, err := assumptions.ReadSelectUltimateCSV("to "+strconv.Itoa(last), strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// The opening rebuild reads a COI scale stopping before an attained age
// past the policy's last attainable age at that age, as the roll-forward
// does: a scale to age 49 rebuilds the value a scale carrying age 49's rate
// on gives. It used to be an error.
func TestD3aRebuildReadsLastAgePastTheScale(t *testing.T) {
	const last = 49
	tbl := d3aMortality(t, 0.001, last)
	if got := (assumptions.ExperienceMortality{Table: tbl, Scalar: 1}).LastAttainableAge(45); got != last {
		t.Fatalf("test setup: last attainable age %d, want %d", got, last)
	}
	short := make([]float64, last+1) // ages 0 to 49
	for i := range short {
		short[i] = 1 + float64(i)/10
	}
	long := append(append([]float64(nil), short...), make([]float64, 20)...)
	for i := last + 1; i < len(long); i++ {
		long[i] = short[last]
	}
	opening := func(rates []float64) float64 {
		b := sgBasis(t, 0, 0, sgShadow("sh", 0.03, 5, rates))
		b.MortalityTable = assumptions.Flat(tbl)
		mp := sgPoint(72, 1500) // attained age 51
		mp.AccountValue.Value = 20000
		r, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: 12})
		if err != nil {
			t.Fatal(err)
		}
		return sgGuarantee(r.Flows.SG, "sh").ShadowAtTiming[0]
	}
	if got, want := opening(short), opening(long); got == 0 || got != want {
		t.Fatalf("scale to age %d: opening at τ %v, want %v as with the rate carried on", last, got, want)
	}
}

// flatCOITable is a COI table of rate per 1,000 at every issue age and
// duration.
func flatCOITable(t *testing.T, rate float64) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(selectTestHeader)
	r := strconv.FormatFloat(rate, 'g', -1, 64)
	for a := 0; a <= 120; a++ {
		addSelectTestRates(&sb, a, r, r)
	}
	tbl, err := assumptions.ReadCOITableCSV("flat coi", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// d3aTableShadow is a shadow account guarantee whose COI is the flat table
// of rate per 1,000, on rate basis basis ("" for none given).
func d3aTableShadow(t *testing.T, rate float64, basis assumptions.COIRateBasis) assumptions.SecondaryGuarantee {
	g := sgShadow("sh", 0.04, 0, nil)
	g.HasCOITable, g.COITable, g.COIScalar, g.COIAdditive = true, assumptions.Flat(flatCOITable(t, rate)), assumptions.Flat(1.0), assumptions.Flat(0.0)
	g.COIRateBasis = basis
	return g
}

// The shadow COI table is read on the guarantee's coi.rate_basis, and on
// the policy's when it gives none: a policy whose rates are monthly per
// 1,000 charges its shadow account 0.3 per 1,000 of its first month's NAR
// (the whole face), not a twelfth of it; the guarantee's own
// annual_divided_by_12 reads it as before.
func TestD3aShadowCOIRateBasis(t *testing.T) {
	const rate, face = 0.3, 100000.0
	month0 := func(policy, own assumptions.COIRateBasis) float64 {
		b := sgBasis(t, 0, 0, d3aTableShadow(t, rate, own))
		b.UniversalLife.COIRateBasis = policy
		r := projectUL(t, sgPoint(0, 1200), b, 12)
		return sgGuarantee(r.Flows.SG, "sh").ShadowCOI[0] / r.Flows.InForce[0]
	}
	for _, c := range []struct {
		name        string
		policy, own assumptions.COIRateBasis
		want        float64
	}{
		{"policy monthly, none given", assumptions.COIMonthlyPer1000, "", face * rate / 1000},
		{"policy monthly, own annual ÷ 12", assumptions.COIMonthlyPer1000, assumptions.COIAnnualDividedBy12, face * rate / 1000 / 12},
		{"policy annual ÷ 12, none given", assumptions.COIAnnualDividedBy12, "", face * rate / 1000 / 12},
		{"policy annual ÷ 12, own monthly", assumptions.COIAnnualDividedBy12, assumptions.COIMonthlyPer1000, face * rate / 1000},
		{"policy constant force, none given", assumptions.COIAnnualConstantForce, "", face * (1 - math.Pow(1-rate/1000, 1.0/12))},
	} {
		if got := month0(c.policy, c.own); !relNear(got, c.want, 1e-12) {
			t.Errorf("%s: shadow COI %v, want %v", c.name, got, c.want)
		}
	}
}

// Closed form: one policy, no decrements, a level face of 100,000 and an
// annual premium of 3,000, a shadow account credited 4% with a policy fee
// of 5 a month, its COI table a flat 0.25 per 1,000 a month (the policy's
// monthly_per_1000, none given on the guarantee), τ = 0.5. By hand, month
// by month: at the monthiversary (the contract's steps, USL02_1 Phase 2,
// whatever τ), S + premium − 5 − (100,000 − max(S, 0)) × 0.25 / 1,000, then
// × 1.04^(1/12) to the month-end.
func TestD3aShadowClosedForm(t *testing.T) {
	const face, premium, fee, c, r, tau = 100000.0, 3000.0, 5.0, 0.25, 0.04, 0.5
	g := d3aTableShadow(t, c, "")
	g.PolicyFeeMonthly = assumptions.Flat(fee)
	b := sgBasis(t, 0, 0, g)
	b.UniversalLife.COIRateBasis = assumptions.COIMonthlyPer1000
	mp := sgPoint(0, premium)
	mp.PolicyCount = 1
	timing := tau
	res, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: 12, CashFlowTiming: &timing})
	if err != nil {
		t.Fatal(err)
	}
	got := sgGuarantee(res.Flows.SG, "sh")
	month := math.Pow(1+r, 1.0/12)
	s := 0.0
	for m := 0; m < 12; m++ {
		p := 0.0
		if m == 0 {
			p = premium
		}
		coi := (face - math.Max(s, 0)) * c / 1000
		atTau := s + p - fee - coi // at the monthiversary
		if !relNear(got.ShadowAtTiming[m], atTau, 1e-12) || !relNear(got.ShadowCOI[m], coi, 1e-12) {
			t.Fatalf("month %d: at τ %v (COI %v), by hand %v (COI %v)", m+1, got.ShadowAtTiming[m], got.ShadowCOI[m], atTau, coi)
		}
		s = atTau * month
	}
	// Month 1 in full: 3,000 − 5 − 25.
	if want := premium - fee - face*c/1000; got.ShadowAtTiming[0] != want {
		t.Fatalf("month 1 at τ %v, want %v", got.ShadowAtTiming[0], want)
	}
}

func TestHeldMortalityKeepsShortShadowCOIRunnable(t *testing.T) {
	const last = 49
	var csv strings.Builder
	csv.WriteString("# actuarigo table: 1\n# past last column: hold\nissue_age,policy_year,rate\n")
	for age := 45; age <= 48; age++ {
		addSelectTestRates(&csv, age, "0.001", "0.001")
	}
	tbl, err := assumptions.ReadSelectUltimateCSV("held mortality", strings.NewReader(csv.String()))
	if err != nil {
		t.Fatal(err)
	}
	short := make([]float64, last+1)
	for i := range short {
		short[i] = 1 + float64(i)/10
	}
	long := append(append([]float64(nil), short...), short[last], short[last], short[last])
	run := func(rates []float64) float64 {
		t.Helper()
		b := sgBasis(t, 0, 0, sgShadow("sh", 0.03, 5, rates))
		b.MortalityTable = assumptions.Flat(tbl)
		mp := sgPoint(72, 1500) // attained age 51, past the tabulated age
		mp.AccountValue.Value = 20000
		r, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: 12})
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Flows.QxAnnual[0]; got != 0.001 {
			t.Fatalf("held annual mortality at age 51 = %g, want 0.001", got)
		}
		return sgGuarantee(r.Flows.SG, "sh").ShadowAtTiming[0]
	}
	if got, want := run(short), run(long); got == 0 || got != want {
		t.Fatalf("short shadow scale value %g, want %g from its last tabulated rate", got, want)
	}
}
