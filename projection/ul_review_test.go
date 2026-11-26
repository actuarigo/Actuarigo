package projection

// Tests of the UL review fixes (SPEC_3a): the NAR and % of AV bases, the
// premium load at target and per premium, the COI rate basis, the lapse
// trigger and grace period, and the per-1,000 face and surrender charge
// grading. Each checks one month by hand against ulTestBasis.

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// One month of a policy in year 3 (no per-1,000 charge, the ultimate COI
// rate 5.7 at attained age 47) with an account value of 5,000 at the
// start, a 1.2% a year % of AV charge and each NAR and % of AV base.
func TestULNAROnAndPctOfAVOn(t *testing.T) {
	g := math.Pow(1.04, 1.0/12)                                         // a whole month's growth from the monthiversary
	after := 5000 + 1200*0.94                                           // after the month's premium, at the monthiversary
	coiOf := func(nar float64) float64 { return nar * 5.7 / 1000 / 12 } // per policy
	for _, c := range []struct {
		nar      assumptions.NARBase
		pct      assumptions.PctOfAVBase
		narOn    float64 // the value the NAR is taken on
		me       func(coi float64) float64
		meBefore bool // the M&E fee is known before COI
	}{
		{"", "", 5000, func(float64) float64 { return 5000 * 0.012 / 12 }, true},
		{assumptions.NAROnAfterPremium, assumptions.PctOfAVOnAfterPremium, after, func(float64) float64 { return after * 0.012 / 12 }, true},
		{assumptions.NAROnAfterPremiumAndCharges, assumptions.PctOfAVOnStartOfMonth, after - 10 - 5000*0.012/12, func(float64) float64 { return 5000 * 0.012 / 12 }, true},
		{assumptions.NAROnAfterPremiumAndCharges, assumptions.PctOfAVOnAfterPremiumAndCOI, after - 10, nil, false},
		{assumptions.NAROnStartOfMonth, assumptions.PctOfAVOnAfterPremiumAndCOI, 5000, nil, false},
	} {
		b := ulTestBasis(t, 0, 0)
		b.UniversalLife.PctOfAVAnnual = assumptions.Flat(0.012)
		b.UniversalLife.NAROn, b.UniversalLife.PctOfAVOn = c.nar, c.pct
		f := projectUL(t, ulPoint(24, 5000), b, 1).Flows
		nar := 100000 - c.narOn
		coi := coiOf(nar)
		me := 0.0
		if c.meBefore {
			me = c.me(coi)
		} else {
			me = (after - 10 - coi) * 0.012 / 12
		}
		av := 10 * (after - 10 - me - coi) * g
		for _, x := range []struct {
			name      string
			got, want float64
		}{
			{"NAR", f.NetAmountAtRisk[0], nar},
			{"COI", f.COICharges[0], 10 * coi},
			{"account value", f.AccountValue[0], av},
		} {
			if !near(x.got, x.want, 1e-9*math.Max(1, math.Abs(x.want))) {
				t.Errorf("nar_on %q, pct_of_av_on %q: %s = %v, want %v", c.nar, c.pct, x.name, x.got, x.want)
			}
		}
	}
}

// The NAR after premium and charges is floored at 0: a value below 0 takes
// the NAR on 0, never above the death benefit.
func TestULNAROnFlooredAtZero(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	b.UniversalLife.NAROn = assumptions.NAROnAfterPremiumAndCharges
	b.UniversalLife.PolicyFeeMonthly = assumptions.Flat(5000.0) // above the premium
	f := projectUL(t, ulPoint(0, 0), b, 1).Flows
	if f.NetAmountAtRisk[0] != 100000 {
		t.Fatalf("NAR %v, want the face 100,000", f.NetAmountAtRisk[0])
	}
}

// loadSplit sets ulTestBasis' premium load split at target.
func loadSplit(b *assumptions.Basis, upTo, excess []float64) *assumptions.Basis {
	u := b.UniversalLife
	u.HasLoadSplit, u.PremiumLoad = true, assumptions.Flat([]float64{})
	u.PremiumLoadUpToTarget, u.PremiumLoadExcess = assumptions.Flat(upTo), assumptions.Flat(excess)
	return b
}

// The review's examples, from two published UL illustrations: the first
// (target 12,662; 11.25% up to target, 7.25% above) nets 13,406.02 of a
// 15,000 premium; the second (6% and $3 a premium) 2,347 of 2,500.
func TestULPremiumLoadAtTargetExamples(t *testing.T) {
	mp := ulPoint(0, 0)
	mp.ModalPremium, mp.UniversalLife.TargetPremium = 15000, 12662
	f := projectUL(t, mp, loadSplit(ulTestBasis(t, 0, 0), []float64{0.1125}, []float64{0.0725}), 1).Flows
	if net := (f.Premiums[0] - f.FrontEndLoads[0]) / 10; math.Round(net*100)/100 != 13406.02 {
		t.Errorf("load split at target: net premium %v, want 13,406.02", net)
	}

	b := ulTestBasis(t, 0, 0)
	b.UniversalLife.PerPremiumCharge = assumptions.Flat(3.0)
	mp = ulPoint(0, 0)
	mp.ModalPremium = 2500
	f = projectUL(t, mp, b, 1).Flows
	if net := (f.Premiums[0] - f.FrontEndLoads[0]) / 10; !near(net, 2347, 1e-9) {
		t.Errorf("per-premium charge: net premium %v, want 2,347", net)
	}
}

// Monthly premiums of 100 from policy month 5 with a target of 1,000: the
// 500 paid before the projection start are rebuilt (as the commission
// split does), so months 0 to 4 are loaded at the up-to-target rate, the
// excess from month 5, and the target again from the anniversary.
func TestULPremiumLoadAtTargetMidYear(t *testing.T) {
	mp := ulPoint(5, 1000)
	mp.PremiumMode, mp.ModalPremium = Monthly, 100
	f := projectUL(t, mp, loadSplit(ulTestBasis(t, 0, 0), []float64{0.10}, []float64{0.02}), 8).Flows
	for m, want := range []float64{10, 10, 10, 10, 10, 2, 2, 10} {
		if got := f.FrontEndLoads[m] / 10; !near(got, want, 1e-9) {
			t.Errorf("month %d: load per policy %v, want %v", m, got, want)
		}
	}
	// A premium straddling the target: 50 of the month's 100 up to it.
	mp = ulPoint(0, 0)
	mp.PremiumMode, mp.ModalPremium, mp.UniversalLife.TargetPremium = Monthly, 100, 450
	f = projectUL(t, mp, loadSplit(ulTestBasis(t, 0, 0), []float64{0.10}, []float64{0.02}), 5).Flows
	if got := f.FrontEndLoads[4] / 10; !near(got, 50*0.10+50*0.02, 1e-9) {
		t.Errorf("straddling month: load per policy %v, want 6", got)
	}
}

// Equal rates up to and above the target are the single load, to the bit,
// for a policy mid-year with premium persistency below 1.
func TestULPremiumLoadAtTargetEqualRates(t *testing.T) {
	mp := ulPoint(7, 3000)
	mp.PremiumMode, mp.ModalPremium = Monthly, 150
	single := ulTestBasis(t, 0.002, 0.03)
	single.UniversalLife.PremiumLoad = assumptions.Flat([]float64{0.08, 0.05})
	single.UniversalLife.PremiumPersistency = assumptions.Flat([]float64{1, 0.9})
	split := ulTestBasis(t, 0.002, 0.03)
	split.UniversalLife.PremiumPersistency = assumptions.Flat([]float64{1, 0.9})
	loadSplit(split, []float64{0.08, 0.05}, []float64{0.08, 0.05})
	a, b := projectUL(t, mp, single, 60), projectUL(t, mp, split, 60)
	nearCashFlows(t, &a.Flows, &b.Flows, 0)
}

// The charge per premium is on each premium paid: scaled by the premium
// persistency, as the premium is.
func TestULPerPremiumChargePersistency(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	b.UniversalLife.PerPremiumCharge = assumptions.Flat(3.0)
	b.UniversalLife.PremiumPersistency = assumptions.Flat([]float64{0.8})
	f := projectUL(t, ulPoint(0, 0), b, 1).Flows
	if got, want := f.FrontEndLoads[0]/10, 1200*0.8*0.06+3*0.8; !near(got, want, 1e-9) {
		t.Errorf("load per policy %v, want %v", got, want)
	}
}

// A record without a target premium on a basis whose load is split at
// target is an error.
func TestULPremiumLoadAtTargetNeedsTarget(t *testing.T) {
	mp := ulPoint(0, 0)
	mp.UniversalLife.TargetPremium = 0
	_, err := Project(mp, loadSplit(ulTestBasis(t, 0, 0), []float64{0.1}, []float64{0.02}), Config{Product: ProductUL, HorizonMonths: 12})
	if err == nil || !strings.Contains(err.Error(), "target_premium") {
		t.Fatalf("got %v, want an error naming target_premium", err)
	}
}

// ulCOITableScaled is ulCOITable with every rate times k (k = 1/12 gives
// the same table as monthly rates).
func ulCOITableScaled(t *testing.T, k float64) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(selectTestHeader)
	for a := 0; a <= 110; a++ {
		ult := math.Max(5+float64(a+2-40)/10, 0)
		addSelectTestRates(&sb, a, strconv.FormatFloat(2*k, 'g', -1, 64), strconv.FormatFloat(3*k, 'g', -1, 64), strconv.FormatFloat(ult*k, 'g', -1, 64))
	}
	tbl, err := assumptions.ReadCOITableCSV("coi", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// The month's COI rate on each basis: the first month of a new policy
// (NAR the face, the select rate 2 per 1,000 a year in year 1).
func TestULCOIRateBasis(t *testing.T) {
	for _, c := range []struct {
		basis assumptions.COIRateBasis
		want  float64 // per policy
	}{
		{"", 100000 * 2.0 / 1000 / 12},
		{assumptions.COIAnnualDividedBy12, 100000 * 2.0 / 1000 / 12},
		{assumptions.COIMonthlyPer1000, 100000 * 2.0 / 1000},
		{assumptions.COIAnnualConstantForce, 100000 * (1 - math.Pow(1-0.002, 1.0/12))},
	} {
		b := ulTestBasis(t, 0, 0)
		b.UniversalLife.COIRateBasis = c.basis
		f := projectUL(t, ulPoint(0, 0), b, 1).Flows
		if got := f.COICharges[0] / 10; !near(got, c.want, 1e-9) {
			t.Errorf("%q: COI per policy %v, want %v", c.basis, got, c.want)
		}
	}
}

// The table's rates ÷ 12 entered as monthly rates project as the annual
// table divided by 12: every column over 30 years, with deaths, lapses
// and the corridor. To 1e-12, not to the bit: the table holds rate ÷ 12
// rounded once, where the default divides at run time.
func TestULCOIMonthlyEqualsAnnualDividedBy12(t *testing.T) {
	annual := ulTestBasis(t, 0.003, 0.04)
	monthly := ulTestBasis(t, 0.003, 0.04)
	monthly.UniversalLife.COITable = assumptions.Flat(ulCOITableScaled(t, 1.0/12))
	monthly.UniversalLife.COIRateBasis = assumptions.COIMonthlyPer1000
	mp := ulPoint(30, 40000)
	a, b := projectUL(t, mp, annual, 360), projectUL(t, mp, monthly, 360)
	nearCashFlows(t, &a.Flows, &b.Flows, 1e-12)
}

// graceBasis is ulTestBasis with a grace period and lapse trigger.
func graceBasis(t *testing.T, q float64, months int, trigger assumptions.LapseTrigger) *assumptions.Basis {
	b := ulTestBasis(t, q, 0)
	b.UniversalLife.GracePeriodMonths, b.UniversalLife.LapseTrigger = assumptions.Flat(float64(months)), trigger
	return b
}

// A policy in year 3 (fee 10, COI 5.7 per 1,000 a year, no per-1,000
// charge) with 100 of account value and no premium until month 11 runs out
// in month 1. Without a grace period it lapses then; with 2 months it stays
// in force in months 1 to 3, its unpaid charges accruing as arrears, and
// each death pays the face less the arrears; it lapses in month 3.
func TestULGracePeriodArrears(t *testing.T) {
	const q = 0.01
	g := math.Pow(1.04, 1.0/12) // the charges at the monthiversary, a whole month's interest after
	coi := func(nar float64) float64 { return nar * 5.7 / 1000 / 12 }
	end0 := (100 - 10 - coi(100000-100)) * g
	arr1 := 10 + coi(100000-end0) - end0
	arr2 := arr1 + 10 + coi(100000)
	arr3 := arr2 + 10 + coi(100000)

	none := projectUL(t, ulPoint(25, 100), graceBasis(t, q, 0, ""), 6).Flows
	if none.InForce[2] != 0 || none.Lapses[1] == 0 || none.Grace != nil {
		t.Fatalf("no grace: in force %v, lapses %v, grace columns %v", none.InForce[:3], none.Lapses[:3], none.Grace)
	}
	f := projectUL(t, ulPoint(25, 100), graceBasis(t, q, 2, ""), 6).Flows
	if f.InForce[3] == 0 || f.InForce[4] != 0 || f.Lapses[1] != 0 || f.Lapses[2] != 0 || f.Lapses[3] == 0 {
		t.Fatalf("grace 2: in force %v, lapses %v", f.InForce[:5], f.Lapses[:5])
	}
	for m, arr := range map[int]float64{1: arr1, 2: arr2, 3: arr3} {
		if got := f.DeathBenefits[m] / f.Deaths[m]; !near(got, 100000-arr, 1e-6) {
			t.Errorf("month %d: death benefit per death %v, want the face less arrears %v", m, got, 100000-arr)
		}
	}
	for m, arr := range map[int]float64{1: arr1, 2: arr2} {
		if got := f.Grace.Arrears[m] / f.Grace.InForce[m]; !near(got, arr, 1e-9) {
			t.Errorf("month %d: arrears per policy %v, want %v", m, got, arr)
		}
		if in := f.InForce[m] - f.Deaths[m]; !near(f.Grace.InForce[m], in, 1e-9) {
			t.Errorf("month %d: in grace %v, want %v", m, f.Grace.InForce[m], in)
		}
	}
	if f.Grace.InForce[0] != 0 || f.Grace.InForce[3] != 0 || f.AccountValue[1] != 0 {
		t.Errorf("in grace %v, account value %v", f.Grace.InForce[:4], f.AccountValue[:4])
	}
}

// The same policy two months before its anniversary premium (1,200 less
// the 6% load): it runs out in month 1, and the premium in month 2 pays the
// arrears and the month's charges, curing the default: it stays in force,
// out of grace, and its COI collected over months 1 and 2 is the COI
// charged.
func TestULGracePeriodCure(t *testing.T) {
	f := projectUL(t, ulPoint(34, 100), graceBasis(t, 0, 2, ""), 6).Flows
	if f.Grace.InForce[1] != 10 || f.Grace.InForce[2] != 0 || f.InForce[5] != 10 || f.AccountValue[2] <= 0 {
		t.Fatalf("in grace %v, in force %v, account value %v", f.Grace.InForce[:4], f.InForce[:6], f.AccountValue[:4])
	}
	g := math.Pow(1.04, 1.0/12) // the charges at the monthiversary, a whole month's interest after
	end0 := (100 - 10 - (100000-100)*5.7/12000) * g
	charged := (100000-end0)*5.7/12000 + 100000*5.8/12000 // year 3, then year 4 at the start of month 2
	if got := (f.COICharges[1] + f.COICharges[2]) / 10; !near(got, charged, 1e-9) {
		t.Errorf("COI collected %v, want %v", got, charged)
	}
}

// Net cash value trigger: 1,500 of account value in year 2, under its
// surrender charge of 20 per 1,000 (2,000), with no premium to come. It is
// in default at once: with no grace period it lapses in month 0 with
// nothing paid, its account value still above 0; with 2 months, in month
// 2. On the account value trigger it stays in force.
func TestULNetCashValueTrigger(t *testing.T) {
	mp := ulPoint(13, 1500)
	mp.PayYears = 2
	av := projectUL(t, mp, graceBasis(t, 0, 0, assumptions.LapseOnAccountValue), 4).Flows
	if av.InForce[3] != 10 || av.AccountValue[3] <= 0 {
		t.Fatalf("account value trigger: in force %v", av.InForce)
	}
	now := projectUL(t, mp, graceBasis(t, 0, 0, assumptions.LapseOnNetCashValue), 4).Flows
	if now.Lapses[0] != 10 || now.InForce[1] != 0 || now.Surrenders[0] != 0 || now.Grace != nil {
		t.Fatalf("net cash value, no grace: lapses %v, surrenders %v", now.Lapses, now.Surrenders)
	}
	later := projectUL(t, mp, graceBasis(t, 0, 2, assumptions.LapseOnNetCashValue), 4).Flows
	if later.Lapses[2] != 10 || later.InForce[2] != 10 || later.InForce[3] != 0 || later.Surrenders[2] != 0 {
		t.Fatalf("net cash value, grace 2: lapses %v, in force %v", later.Lapses, later.InForce)
	}
	if later.Grace.Arrears[0] != 0 || later.Grace.InForce[0] != 10 || later.AccountValue[1] <= 0 {
		t.Fatalf("in grace %v, arrears %v, account value %v", later.Grace.InForce, later.Grace.Arrears, later.AccountValue)
	}
}

// A secondary guarantee that holds the policy overrides the grace period:
// a policy held at a zero account value is not in default, so a grace
// period (and the net cash value trigger) change nothing while it passes.
func TestULGraceHeldBySecondaryGuarantee(t *testing.T) {
	mp := sgPoint(24, 200) // runs out; the specified premium of 200 is paid
	base := sgBasis(t, 0.002, 0.02, sgSpecified("sg", 200))
	grace := sgBasis(t, 0.002, 0.02, sgSpecified("sg", 200))
	grace.UniversalLife.GracePeriodMonths, grace.UniversalLife.LapseTrigger = assumptions.Flat(2.0), assumptions.LapseOnNetCashValue
	a, b := projectUL(t, mp, base, 240), projectUL(t, mp, grace, 240)
	held := 0.0
	for _, x := range a.Flows.SG.GuaranteedZeroAV {
		held += x
	}
	if held == 0 {
		t.Fatal("the guarantee never held the policy: the test does not test")
	}
	nearCashFlows(t, &a.Flows, &b.Flows, 0)
	for m, x := range b.Flows.Grace.InForce {
		if x != 0 {
			t.Fatalf("month %d: %v policies in grace while the guarantee holds", m, x)
		}
	}
}

// fixtureULBasis is the UL fixture basis (testdata), with edit applied to
// its universal_life block.
func fixtureULBasis(t *testing.T, edit func(u *assumptions.UniversalLife)) *assumptions.Basis {
	t.Helper()
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_ul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(b.UniversalLife)
	}
	return b
}

// The fixture plan ULPW (3% of the account value withdrawn a year from year
// 6, option A, so the face falls) issued at the valuation date: with
// per_1000_on initial_face the charge per 1,000 (0.07 a month in years 1
// to 10) is on the issue face in years 6 to 10, the record's initial_face
// or, without it, its face; with greater_of, the same; on the current face
// it falls with the face.
func TestULPer1000OnInitialFace(t *testing.T) {
	mp := ModelPoint{ID: "pw", PlanCode: "ULPW", Sex: assumptions.Female, IssueAge: 50, PolicyCount: 12, Face: 150000, PremiumMode: Annual, PayYears: 50, ModalPremium: 3000,
		UniversalLife: UniversalLifeTerms{DBOption: DBLevel, TargetPremium: 2000}}
	run := func(on assumptions.Per1000Base, initial *float64) *CashFlows {
		m := mp
		m.UniversalLife.InitialFace = initial
		r, err := Project(m, fixtureULBasis(t, func(u *assumptions.UniversalLife) { u.Per1000On = on }), Config{Product: ProductUL, HorizonMonths: 132})
		if err != nil {
			t.Fatal(err)
		}
		return &r.Flows
	}
	issue := 150000.0
	for _, c := range []struct {
		on      assumptions.Per1000Base
		initial *float64
	}{{assumptions.Per1000OnInitialFace, &issue}, {assumptions.Per1000OnInitialFace, nil}, {assumptions.Per1000OnGreaterOf, nil}} {
		f := run(c.on, c.initial)
		for m := 60; m < 120; m++ {
			if want := f.InForce[m] * 150000 * 0.07 / 1000; !near(f.Per1000Charges[m], want, 1e-9*want) || (m > 60 && f.Face[m] >= 150000) {
				t.Fatalf("%s (initial_face %v), month %d: per 1,000 charges %v, want %v on the issue face (face now %v)", c.on, c.initial, m, f.Per1000Charges[m], want, f.Face[m])
			}
		}
		if f.Per1000Charges[120] != 0 {
			t.Errorf("%s: a charge per 1,000 in year 11", c.on)
		}
	}
	f := run(assumptions.Per1000OnCurrentFace, &issue)
	if m := 100; !near(f.Per1000Charges[m], f.InForce[m]*f.Face[m]*0.07/1000, 1e-9) {
		t.Errorf("current face: per 1,000 charges %v, want on the face %v", f.Per1000Charges[m], f.Face[m])
	}
	// A larger initial_face than the face: initial_face takes it, greater_of
	// too; a smaller one, greater_of takes the current face.
	big, small := 200000.0, 100000.0
	if f := run(assumptions.Per1000OnGreaterOf, &big); !near(f.Per1000Charges[0], f.InForce[0]*200000*0.07/1000, 1e-9) {
		t.Errorf("greater_of a larger initial face: %v", f.Per1000Charges[0])
	}
	if f := run(assumptions.Per1000OnGreaterOf, &small); !near(f.Per1000Charges[0], f.InForce[0]*150000*0.07/1000, 1e-9) {
		t.Errorf("greater_of a smaller initial face: %v", f.Per1000Charges[0])
	}
}

// Monthly grading of the fixture's 10-year surrender charge (issue age 50):
// the annual rate at every anniversary, linear in between, the year 10
// rate ÷ 12 in the last month of year 10, and 0 from the end of year 10.
func TestULSurrenderChargeMonthlyGrading(t *testing.T) {
	tbl, err := assumptions.LoadSurrenderChargeCSV("../testdata/ul_sc_per_1000.csv")
	if err != nil {
		t.Fatal(err)
	}
	annual := SurrenderChargePer1000{Table: tbl, Face: 1000}
	monthly := SurrenderChargePer1000{Table: tbl, Face: 1000, Monthly: true}
	for dur := 0; dur < 132; dur++ {
		y, m := dur/12+1, dur%12
		r, _ := tbl.Per1000(50, y)
		next, _ := tbl.Per1000(50, y+1)
		got := monthly.charge(50, dur)
		if m == 0 && got != annual.charge(50, dur) {
			t.Fatalf("anniversary %d: monthly %v, annual %v", y, got, annual.charge(50, dur))
		}
		if want := r + (next-r)*float64(m)/12; !near(got, want, 1e-12) {
			t.Fatalf("policy month %d: %v, want %v", dur, got, want)
		}
	}
	r10, _ := tbl.Per1000(50, 10)
	if got := monthly.charge(50, 119); !near(got, r10/12, 1e-12) || monthly.charge(50, 120) != 0 {
		t.Fatalf("end of year 10: %v then %v, want %v then 0", got, monthly.charge(50, 120), r10/12)
	}
	// In a projection: the same cash value at each anniversary, a lower one
	// between (the charge falls through the year).
	b := fixtureULBasis(t, func(u *assumptions.UniversalLife) { u.SurrenderChargeGrading = assumptions.SCGradingMonthly })
	mp := ModelPoint{ID: "sc", PlanCode: "UL1", Sex: assumptions.Male, IssueAge: 50, PolicyCount: 1, Face: 100000, PremiumMode: Annual, PayYears: 50, ModalPremium: 2500,
		UniversalLife: UniversalLifeTerms{DBOption: DBLevel, TargetPremium: 2000}}
	a, err := Project(mp, fixtureULBasis(t, nil), Config{Product: ProductUL, HorizonMonths: 132})
	if err != nil {
		t.Fatal(err)
	}
	g, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: 132})
	if err != nil {
		t.Fatal(err)
	}
	for t2 := 0; t2 < 120; t2++ { // no charge from year 11
		switch x, y := a.Flows.CashValue[t2], g.Flows.CashValue[t2]; {
		case t2%12 == 0 && x != y:
			t.Fatalf("month %d (an anniversary): cash value %v graded, %v annual", t2, y, x)
		case t2%12 != 0 && x > 0 && y <= x:
			t.Fatalf("month %d: graded cash value %v not above the annual %v", t2, y, x)
		}
	}
}

// SPEC_30c Part 4: with nar_on after_premium_and_charges the base is net of
// the month's withdrawal W, and so is the level face it is measured against
// (withdrawals reduce a level face): NAR = (face − W) − base. Before the
// charges (start_of_month, after_premium) the face is the start's.
func TestULNARFaceAfterWithdrawal(t *testing.T) {
	after := 5000 + 1200*0.94 // after the month's premium, at the monthiversary
	w := 5000 * 0.12 / 12     // 12% a year of the account value at the start
	for _, c := range []struct {
		nar  assumptions.NARBase
		want float64
	}{
		{assumptions.NAROnAfterPremiumAndCharges, (100000 - w) - (after - 10 - w)},
		{assumptions.NAROnAfterPremium, 100000 - after},
		{assumptions.NAROnStartOfMonth, 100000 - 5000},
	} {
		b := ulTestBasis(t, 0, 0)
		b.UniversalLife.NAROn = c.nar
		b.UniversalLife.PartialWithdrawal = assumptions.Flat([]float64{0.12})
		f := projectUL(t, ulPoint(24, 5000), b, 2).Flows
		if !near(f.NetAmountAtRisk[0], c.want, 1e-9*c.want) || !near(f.COICharges[0], 10*c.want*5.7/1000/12, 1e-9*c.want) {
			t.Errorf("nar_on %q: NAR %v, COI %v; want %v", c.nar, f.NetAmountAtRisk[0], f.COICharges[0], c.want)
		}
		if f.Face[1] != 100000-w {
			t.Errorf("nar_on %q: face %v after the withdrawal, want %v", c.nar, f.Face[1], 100000-w)
		}
	}
}
