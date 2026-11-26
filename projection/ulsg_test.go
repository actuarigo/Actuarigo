package projection

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// sgShadow is a lifetime shadow account guarantee credited at rate, with a
// monthly policy fee and COI by attained age from 0.
func sgShadow(name string, rate, feeMonthly float64, coi []float64) assumptions.SecondaryGuarantee {
	return assumptions.SecondaryGuarantee{Name: name, Kind: assumptions.SGShadowAccount, Lifetime: true, CatchUp: true,
		CreditedRate: assumptions.Flat(assumptions.SGRate{ByPolicyYear: []float64{rate}}), PolicyFeeMonthly: assumptions.Flat(feeMonthly),
		COIByAge: assumptions.Flat(assumptions.AgeRates{Rates: coi}), PremiumLoad: assumptions.Flat([]float64(nil)),
		Per1000FaceMonthly: assumptions.Flat([]float64(nil)), PctOfAVAnnual: assumptions.Flat(0.0)}
}

// sgCumulative is a lifetime cumulative premium guarantee on a flat annual
// minimum.
func sgCumulative(name string, annual, rate float64) assumptions.SecondaryGuarantee {
	return assumptions.SecondaryGuarantee{Name: name, Kind: assumptions.SGCumulativePremium, Lifetime: true, CatchUp: true,
		MinimumPremium: assumptions.Flat(assumptions.MinimumPremium{Annual: annual}), Accrual: assumptions.SGAccrueMonthly,
		InterestRate: rate, WithdrawalsReducePremiumsPaid: true}
}

// sgSpecified is a lifetime specified premium guarantee.
func sgSpecified(name string, annual float64) assumptions.SecondaryGuarantee {
	return assumptions.SecondaryGuarantee{Name: name, Kind: assumptions.SGSpecifiedPremium, Lifetime: true, CatchUp: true,
		HasSpecifiedPremium: true, SpecifiedPremium: assumptions.Flat(annual), WithdrawalsReducePremiumsPaid: true}
}

func sgBasis(t *testing.T, q, w float64, gs ...assumptions.SecondaryGuarantee) *assumptions.Basis {
	b := ulTestBasis(t, q, w)
	b.UniversalLife.SecondaryGuarantees = gs
	b.UniversalLife.LapseScalarWhileGuaranteed = assumptions.Flat(1.0)
	return b
}

// sgPoint is a UL policy that runs out of account value: a thin account
// value and premium.
func sgPoint(dur int, premium float64) ModelPoint {
	mp := ulPoint(dur, 500)
	mp.ModalPremium = premium
	return mp
}

func sgGuarantee(f *SGFlows, name string) *SGGuaranteeFlows {
	for i := range f.Guarantees {
		if f.Guarantees[i].Name == name {
			return &f.Guarantees[i]
		}
	}
	return nil
}

// The in-code hook's shadow account guarantee, now from the list: one
// lifetime shadow account guarantee with an opening of 0 projects exactly
// as the ShadowAccountGuarantee it used to build.
func TestSGOneShadowReproducesHook(t *testing.T) {
	coi := make([]float64, 121)
	for i := range coi {
		coi[i] = 0.5 + float64(i)/200
	}
	b := sgBasis(t, 0.002, 0.03, sgShadow("sg", 0.03, 5, coi))
	mp := sgPoint(36, 300)
	zero := 0.0
	mp.UniversalLife.ShadowAccountValues = []*float64{&zero}
	with := projectUL(t, mp, b, 240)

	// The same by hand: the account and the old guarantee.
	e, err := NewEngine(b, Config{Product: ProductUL, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := b.For(mp.Policy())
	m := mp
	if m.Premium, err = ulPremium(pb.UniversalLife, &m); err != nil {
		t.Fatal(err)
	}
	avb, _ := ulBases(pb.UniversalLife, &m, e.tau)
	avb.Accounts = append(avb.Accounts, Account{Name: "sg", Kind: ShadowAccount, PremiumAllocation: 1, Crediting: FixedRate{ByPolicyYear: []float64{0.03}},
		Shadow: &ShadowCharges{PolicyFee: 60, COIPer1000: RatesByAge{Rates: coi}}})
	avb.Guarantee = ShadowAccountGuarantee{Account: "sg"}
	old, err := e.ProjectAccountValue(AccountValueContract{ModelPoint: m, AccountValues: map[string]float64{ulAccount: 500, "sg": 0}, DBOption: DBLevel}, avb)
	if err != nil {
		t.Fatal(err)
	}
	held := 0
	for t2 := range old.Flows.InForce {
		if with.Flows.InForce[t2] != old.Flows.InForce[t2] || with.Flows.AccountValue[t2] != old.Flows.Total.AVEnd[t2] ||
			with.Flows.DeathBenefits[t2] != old.Flows.DeathBenefits[t2] {
			t.Fatalf("month %d: in force %v vs %v, AV %v vs %v", t2, with.Flows.InForce[t2], old.Flows.InForce[t2], with.Flows.AccountValue[t2], old.Flows.Total.AVEnd[t2])
		}
		if with.Flows.SG.GuaranteedZeroAV[t2] > 0 {
			held++
		}
	}
	if held == 0 {
		t.Fatal("the guarantee never held the policy: the test proves nothing")
	}
}

// Identity 2: a shadow account with no charges, credited as the UL account
// is, equals the account value every month when the UL has no charges.
func TestSGShadowEqualsAVWithoutCharges(t *testing.T) {
	b := sgBasis(t, 0.001, 0.02, sgShadow("sg", 0, 0, make([]float64, 121)))
	u := b.UniversalLife
	u.PremiumLoad, u.PolicyFeeMonthly, u.Per1000FaceMonthly, u.COIScalar = assumptions.Flat([]float64(nil)), assumptions.Flat(0.0), assumptions.Flat([]float64(nil)), assumptions.Flat(0.0)
	src := scenarios.RateSource{Rate: 0.04}
	u.SecondaryGuarantees[0].CreditedRate = assumptions.Flat(assumptions.SGRate{Source: &src})
	mp := ulPoint(0, 0)
	r := projectUL(t, mp, b, 360)
	g := sgGuarantee(r.Flows.SG, "sg")
	for m := range r.Flows.AccountValue {
		if !near(g.Shadow[m], r.Flows.AccountValue[m], 1e-12*math.Max(1, r.Flows.AccountValue[m])) {
			t.Fatalf("month %d: shadow %v, account value %v", m, g.Shadow[m], r.Flows.AccountValue[m])
		}
	}
}

// Identity 3: a cumulative premium test with no interest is the specified
// premium test at the same premium; with interest r, its premiums paid are a
// shadow account with no charges credited at r, and its result that of a
// shadow account charged the minimum premium as a policy fee.
func TestSGCumulativeIdentities(t *testing.T) {
	const minimum = 1500
	for _, r := range []float64{0, 0.04} {
		noCOI := make([]float64, 121)
		b := sgBasis(t, 0.002, 0.02, sgCumulative("cum", minimum, r), sgSpecified("spec", minimum),
			sgShadow("paid", r, 0, noCOI), sgShadow("net", r, minimum/12.0, noCOI))
		// The shadow accounts' COI: none (NAR on a zero COI rate).
		mp := sgPoint(0, 1200) // underpays, so the tests fail
		mp.PremiumMode = Monthly
		mp.ModalPremium = 1600.0 / 12 // then pays more: catches up
		f := projectUL(t, mp, b, 240).Flows.SG
		cum, spec, paid, net := sgGuarantee(f, "cum"), sgGuarantee(f, "spec"), sgGuarantee(f, "paid"), sgGuarantee(f, "net")
		for m := range cum.Pass {
			if r == 0 && (cum.Pass[m] != spec.Pass[m] || cum.PremiumsPaid[m] != spec.PremiumsPaid[m] || cum.MinimumDue[m] != spec.MinimumDue[m]) {
				t.Fatalf("r = 0, month %d: cumulative %v %v %v, specified %v %v %v", m, cum.Pass[m], cum.PremiumsPaid[m], cum.MinimumDue[m],
					spec.Pass[m], spec.PremiumsPaid[m], spec.MinimumDue[m])
			}
			if !near(cum.PremiumsPaid[m], paid.ShadowAtTiming[m], 1e-9*cum.PremiumsPaid[m]) {
				t.Fatalf("r = %v, month %d: premiums paid %v, shadow %v", r, m, cum.PremiumsPaid[m], paid.ShadowAtTiming[m])
			}
			if d := cum.PremiumsPaid[m] - cum.MinimumDue[m]; !near(d, net.ShadowAtTiming[m], 1e-9*cum.PremiumsPaid[m]) || (math.Abs(d) > 1e-6 && cum.Pass[m] != net.Pass[m]) {
				t.Fatalf("r = %v, month %d: paid − due %v, shadow %v; pass %v vs %v", r, m, d, net.ShadowAtTiming[m], cum.Pass[m], net.Pass[m])
			}
		}
	}
}

// Identity 4: a guarantee to policy year N changes nothing from month 12N:
// a record already past it projects as with no guarantee, and one it holds
// at a zero account value lapses at 12N, an ordinary lapse (the guarantee
// ended; it did not fail).
func TestSGDurationEnds(t *testing.T) {
	g := sgSpecified("spec", 0) // always passes
	g.Lifetime, g.ToPolicyYear = false, 3
	b := sgBasis(t, 0.001, 0.02, g)
	none := ulTestBasis(t, 0.001, 0.02)
	mp := sgPoint(36, 0)
	a, z := projectUL(t, mp, b, 120).Flows, projectUL(t, mp, none, 120).Flows
	for m := range a.InForce {
		if a.InForce[m] != z.InForce[m] || a.AccountValue[m] != z.AccountValue[m] || a.Lapses[m] != z.Lapses[m] || a.DeathBenefits[m] != z.DeathBenefits[m] {
			t.Fatalf("past the guarantee, month %d differs", m)
		}
	}
	mp = sgPoint(0, 0)
	a, z = projectUL(t, mp, b, 120).Flows, projectUL(t, mp, none, 120).Flows
	ex := -1
	for m := range z.InForce {
		if z.InForce[m] > 0 && z.AccountValue[m] == 0 {
			ex = m
			break
		}
	}
	if ex < 0 || ex >= 35 {
		t.Fatalf("test setup: exhausted in month %d, want before 35", ex)
	}
	for m := 0; m < 36; m++ {
		if a.InForce[m] <= 0 || (m < 35 && a.SG.GuaranteedZeroAV[m] == 0 && m >= ex) {
			t.Fatalf("month %d: in force %v, held %v", m, a.InForce[m], a.SG.GuaranteedZeroAV[m])
		}
	}
	if a.InForce[37] != 0 || a.Lapses[36] <= 0 || a.SG.GuaranteeLapses[36] != 0 {
		t.Fatalf("at 12N: in force %v after, lapses %v, guarantee lapses %v", a.InForce[37], a.Lapses[36], a.SG.GuaranteeLapses[36])
	}
}

// Identities 5 and 6: with no premiums after exhaustion, the guarantee cost
// is the uncut charges (fees and COI on face × vNAR), and the death
// benefits are face × deaths (option A).
func TestSGCostAndDeathBenefit(t *testing.T) {
	b := sgBasis(t, 0.003, 0, sgSpecified("spec", 0))
	b.UniversalLife.NARDiscountRate = assumptions.Flat(0.01)
	mp := sgPoint(24, 0)
	mp.AccountValue.Value = 50
	r := projectUL(t, mp, b, 120)
	f, sg := r.Flows, r.Flows.SG
	pb, _ := b.For(mp.Policy())
	ul := pb.UniversalLife
	vNAR := math.Pow(1.01, -1.0/12)
	checked := 0
	for m := 1; m < 120; m++ {
		if sg.GuaranteedZeroAV[m] == 0 || f.AccountValueBOM[m] != 0 {
			continue
		}
		checked++
		py := (24+m)/12 + 1
		want := f.InForce[m] * (ul.PolicyFeeMonthly + mp.Face*ul.Per1000FaceMonthly.At(py)/1000 +
			mp.Face*vNAR*ul.COITable.Qx(45, py)*ul.COIScalar/1000/12)
		if !near(sg.GuaranteeCost[m], want, 1e-9*want) {
			t.Fatalf("month %d: guarantee cost %v, want %v", m, sg.GuaranteeCost[m], want)
		}
		if f.DeathBenefits[m] != f.Deaths[m]*mp.Face || f.CashValue[m] != 0 {
			t.Fatalf("month %d: death benefits %v, deaths × face %v, cash value %v", m, f.DeathBenefits[m], f.Deaths[m]*mp.Face, f.CashValue[m])
		}
	}
	if checked < 100 {
		t.Fatalf("only %d months held at a zero account value", checked)
	}
	// Identity 5 over the policy's life, the exhaustion month included: the
	// guarantee cost is the charges on an unlimited account value (on the
	// account value at the start of each month) less what the account value
	// at the monthiversary could cover (the contract's steps, USL02_1 Phase
	// 2). No premium is paid and nothing withdrawn.
	sumCost, sumWant, exhaustion := 0.0, 0.0, 0
	for m := range f.InForce {
		sumCost += sg.GuaranteeCost[m]
		if sg.GuaranteedZeroAV[m] == 0 {
			continue
		}
		py := (24+m)/12 + 1
		av := 0.0
		if f.InForce[m] > 0 {
			av = f.AccountValueBOM[m] / f.InForce[m]
		}
		if av > 0 {
			exhaustion++
		}
		corr := GPTCorridor()
		c, _ := corr.Rate(45 + py - 1)
		nar := math.Max(math.Max(mp.Face, c*av)*vNAR-av, 0)
		charges := ul.PolicyFeeMonthly + mp.Face*ul.Per1000FaceMonthly.At(py)/1000 + nar*ul.COITable.Qx(45, py)*ul.COIScalar/1000/12
		covered := av // the account value at the monthiversary
		sumWant += f.InForce[m] * (charges - covered)
	}
	if exhaustion != 1 || !near(sumCost, sumWant, 1e-9*sumWant) {
		t.Fatalf("lifetime guarantee cost %v, unlimited charges less covered %v (%d exhaustion months)", sumCost, sumWant, exhaustion)
	}
	if r.Summary.SG == nil || r.Summary.SG.FirstZeroAVMonth == 0 || r.Summary.SG.PVGuaranteeCost <= 0 {
		t.Fatalf("summary %+v", r.Summary.SG)
	}
}

// Catch-up: an underfunded test fails, then passes again once the premiums
// catch up when allowed; when not, the guarantee is lost for good.
func TestSGCatchUp(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		g := sgCumulative("cum", 1200, 0)
		g.CatchUp = allowed
		b := sgBasis(t, 0, 0, g)
		mp := sgPoint(0, 1200) // annual 1,200 at each anniversary; the minimum accrues monthly, so it passes
		mp.ModalPremium = 600  // half: fails from the second half of the year
		f := projectUL(t, mp, b, 36).Flows.SG
		c := sgGuarantee(f, "cum")
		if c.Pass[0] != 1 || c.Pass[11] != 0 {
			t.Fatalf("allowed %v: pass %v", allowed, c.Pass[:12])
		}
		if !allowed { // lost for good the first month it fails
			for m := 11; m < 36; m++ {
				if c.Pass[m] != 0 {
					t.Fatalf("month %d passed after the guarantee was lost", m)
				}
			}
		}
	}
	// Catching up: pays nothing in year 1's second half... then a large premium.
	g := sgCumulative("cum", 1200, 0)
	b := sgBasis(t, 0, 0, g)
	mp := sgPoint(0, 0)
	mp.Premium = &PremiumPattern{AnnualAmount: func(py int) float64 {
		if py == 2 {
			return 6000
		}
		return 0
	}}
	f := projectUL(t, mp, b, 36).Flows.SG
	if c := sgGuarantee(f, "cum"); c.Pass[5] != 0 || c.Pass[12] != 1 {
		t.Fatalf("catch-up: month 5 %v, month 12 %v", c.Pass[5], c.Pass[12])
	}
}

// Annual test frequency: the result holds between anniversaries.
func TestSGAnnualFrequency(t *testing.T) {
	b := sgBasis(t, 0, 0, sgCumulative("cum", 1200, 0))
	b.UniversalLife.SGTestFrequency = assumptions.SGTestAnnual
	mp := sgPoint(6, 600) // half the minimum, paid at anniversaries
	f := projectUL(t, mp, b, 36).Flows.SG
	c := sgGuarantee(f, "cum")
	// Months 0 to 5 are before the first anniversary in the projection: pass.
	for m := 0; m < 6; m++ {
		if c.Pass[m] != 1 {
			t.Fatalf("month %d: %v", m, c.Pass[m])
		}
	}
	// At the anniversary (month 6) the test fails, and holds failed all year.
	for m := 6; m < 18; m++ {
		if c.Pass[m] != 0 {
			t.Fatalf("month %d: %v", m, c.Pass[m])
		}
	}
}

// sg_status lost runs no test, and the policy lapses at exhaustion.
func TestSGLostStatus(t *testing.T) {
	b := sgBasis(t, 0.001, 0, sgSpecified("spec", 0))
	mp := sgPoint(12, 0)
	mp.UniversalLife.SGStatus = SGLost
	r := projectUL(t, mp, b, 120)
	plain := mp
	plain.UniversalLife.SGStatus = SGActive
	z := projectUL(t, plain, ulTestBasis(t, 0.001, 0), 120)
	for m := range r.Flows.InForce {
		if r.Flows.InForce[m] != z.Flows.InForce[m] || r.Flows.SG.Guarantees[0].Pass[m] != 0 || r.Flows.SG.GuaranteeLapses[m] != 0 {
			t.Fatalf("month %d: a lost guarantee changed the projection", m)
		}
	}
}

// The lapse override: the zero-AV rate while held at a zero account value,
// the scaled base rate while a guarantee passes with an account value.
func TestSGLapseOverride(t *testing.T) {
	b := sgBasis(t, 0, 0.06, sgSpecified("spec", 0))
	b.UniversalLife.LapseWhenGuaranteedZeroAV, b.UniversalLife.HasZeroAVLapse = assumptions.Flat([]float64{0.01}), true
	b.UniversalLife.LapseScalarWhileGuaranteed = assumptions.Flat(0.5)
	mp := sgPoint(0, 0)
	f := projectUL(t, mp, b, 60).Flows
	base := 1 - math.Pow(1-0.06*0.5, 1.0/12)
	zero := 1 - math.Pow(1-0.01, 1.0/12)
	sawZero := false
	for m := range f.InForce {
		want := base
		if f.SG.Exhausted[m] == 1 {
			want, sawZero = zero, true
		}
		if !near(f.WxMonthly[m], want, 1e-12) {
			t.Fatalf("month %d (exhausted %v): monthly lapse %v, want %v", m, f.SG.Exhausted[m], f.WxMonthly[m], want)
		}
	}
	if !sawZero {
		t.Fatal("never held at a zero account value")
	}
}

// premium_pattern minimum pays the minimum premium exactly, and so passes
// the test every month.
func TestSGPayMinimum(t *testing.T) {
	g := sgCumulative("cum", 0, 0)
	tbl := writeTemp(t, "min.csv", "issue_age,policy_year,rate\n45,1,12\n45,2,15\n")
	mt, err := assumptions.LoadMinimumPremiumCSV(tbl)
	if err != nil {
		t.Fatal(err)
	}
	g.MinimumPremium = assumptions.Flat(assumptions.MinimumPremium{Table: mt})
	b := sgBasis(t, 0.001, 0.02, sgShadow("sh", 0.03, 0, make([]float64, 121)), g)
	mp := sgPoint(0, 99999)
	mp.PremiumMode = Monthly
	mp.UniversalLife.PremiumPattern = PayMinimum
	r := projectUL(t, mp, b, 60)
	if !near(r.Flows.Premiums[0], r.Flows.InForce[0]*100, 1e-9) || !near(r.Flows.Premiums[13], r.Flows.InForce[13]*125, 1e-9) {
		t.Fatalf("premiums %v, %v", r.Flows.Premiums[0]/r.Flows.InForce[0], r.Flows.Premiums[13]/r.Flows.InForce[13])
	}
	for m, x := range sgGuarantee(r.Flows.SG, "cum").Pass {
		if x != 1 {
			t.Fatalf("month %d: paying the minimum failed the test", m)
		}
	}
	// Only shadow account guarantees: no minimum to pay.
	b = sgBasis(t, 0.001, 0.02, sgShadow("sh", 0.03, 0, make([]float64, 121)))
	if _, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "only shadow account") {
		t.Fatalf("error %v", err)
	}
}

// A rebuilt opening is the value projected from issue: the shadow account
// and the cumulative premiums of a policy at duration 36 equal those of the
// same policy projected from issue, at month 36, when nothing is withdrawn.
func TestSGRebuiltOpening(t *testing.T) {
	coi := make([]float64, 121)
	for i := range coi {
		coi[i] = 2 + float64(i)/10
	}
	sh := sgShadow("sh", 0.05, 4, coi)
	sh.InterestBonusFromYear, sh.InterestBonus = 2, 0.01
	sh.PremiumLoad = assumptions.Flat([]float64{0.1, 0.05})
	sh.Per1000FaceMonthly = assumptions.Flat([]float64{0.02})
	b := sgBasis(t, 0, 0, sh, sgCumulative("cum", 1000, 0.03))
	b.UniversalLife.NARDiscountRate = assumptions.Flat(0.02)
	mp := sgPoint(0, 1100)
	mp.AccountValue.Value = 50000
	from := projectUL(t, mp, b, 48).Flows.SG
	mp.DurationMonths = 36
	at := projectUL(t, mp, b, 12).Flows.SG
	s0, s36 := sgGuarantee(from, "sh"), sgGuarantee(at, "sh")
	if !near(s36.ShadowAtTiming[0], s0.ShadowAtTiming[36], 1e-9*math.Abs(s0.ShadowAtTiming[36])) {
		t.Fatalf("shadow: rebuilt %v, projected %v", s36.ShadowAtTiming[0], s0.ShadowAtTiming[36])
	}
	c0, c36 := sgGuarantee(from, "cum"), sgGuarantee(at, "cum")
	if !near(c36.PremiumsPaid[0], c0.PremiumsPaid[36], 1e-9*c0.PremiumsPaid[36]) || !near(c36.MinimumDue[0], c0.MinimumDue[36], 1e-9*c0.MinimumDue[36]) {
		t.Fatalf("cumulative: rebuilt %v %v, projected %v %v", c36.PremiumsPaid[0], c36.MinimumDue[0], c0.PremiumsPaid[36], c0.MinimumDue[36])
	}
}

// Tiers: the policy is kept while any guarantee passes, and the first
// passing one holds it.
func TestSGTiers(t *testing.T) {
	short := sgSpecified("short", 0)
	short.Lifetime, short.ToPolicyYear = false, 2
	long := sgCumulative("long", 1200, 0)
	b := sgBasis(t, 0, 0, short, long)
	mp := sgPoint(0, 1200)
	f := projectUL(t, mp, b, 60).Flows
	if f.SG.Holding[0] != short.Name && !strings.Contains(f.SG.Holding[0], "short") {
		t.Fatalf("month 0 held by %q", f.SG.Holding[0])
	}
	if !strings.Contains(f.SG.Holding[30], "long") || f.InForce[59] == 0 {
		t.Fatalf("month 30 held by %q; in force at 59: %v", f.SG.Holding[30], f.InForce[59])
	}
}

// premium_pattern: minimum pays the minimum exactly, whatever the
// persistency, and with accrual: annual pays it all at each anniversary, so
// a monthly-mode record passes the test every month.
func TestSGPayMinimumExactly(t *testing.T) {
	for _, annual := range []bool{false, true} {
		g := sgCumulative("cum", 1200, 0.03)
		if annual {
			g.Accrual = assumptions.SGAccrueAnnual
		}
		b := sgBasis(t, 0.001, 0.02, g)
		b.UniversalLife.PremiumPersistency = assumptions.Flat([]float64{1, 0.5})
		mp := sgPoint(0, 99999)
		mp.PremiumMode = Monthly
		mp.UniversalLife.PremiumPattern = PayMinimum
		r := projectUL(t, mp, b, 36)
		for m, x := range sgGuarantee(r.Flows.SG, "cum").Pass {
			if x != 1 {
				t.Fatalf("annual %v, month %d: paying the minimum failed the test", annual, m)
			}
			want := 100.0 // 1,200 a year by month, persistency ignored
			if annual {
				want = 0
				if m%12 == 0 {
					want = 1200
				}
			}
			if got := r.Flows.Premiums[m] / r.Flows.InForce[m]; !near(got, want, 1e-9) {
				t.Fatalf("annual %v, month %d: premium %v, want %v", annual, m, got, want)
			}
		}
	}
	// A planned premium is still scaled by persistency.
	b := sgBasis(t, 0.001, 0.02, sgCumulative("cum", 1200, 0))
	b.UniversalLife.PremiumPersistency = assumptions.Flat([]float64{1, 0.5})
	r := projectUL(t, sgPoint(0, 1000), b, 24)
	if got := r.Flows.Premiums[12] / r.Flows.InForce[12]; got != 500 {
		t.Fatalf("planned premium in year 2: %v, want 500", got)
	}
}

// The minimum accrues to the guarantee's end, past the end of premiums
// (premium_stop_age here): paid holds from age 50 and due overtakes it.
func TestSGMinimumDueAccruesPastPremiumStop(t *testing.T) {
	b := sgBasis(t, 0, 0, sgSpecified("spec", 2400))
	b.UniversalLife.PremiumStopAge = assumptions.Flat(50.0)
	mp := sgPoint(1, 2400)
	mp.AccountValue.Value = 100000
	r := projectUL(t, mp, b, 120)
	c := sgGuarantee(r.Flows.SG, "spec")
	for i := range 120 {
		m := i + 1
		pass := 0.0
		if m <= 59 {
			pass = 1
		}
		if r.Flows.InForce[i] <= 0 || !near(c.MinimumDue[i], 200*float64(m+1), 1e-6) ||
			!near(c.PremiumsPaid[i], 2400*float64(min(m/12+1, 5)), 1e-6) || c.Pass[i] != pass {
			t.Fatalf("policy month %d: in force %v, due %v, paid %v, pass %v", m, r.Flows.InForce[i], c.MinimumDue[i], c.PremiumsPaid[i], c.Pass[i])
		}
	}
	// The rebuilt opening of a policy past the stop age accrues those months too.
	mp.DurationMonths = 84
	c = sgGuarantee(projectUL(t, mp, b, 12).Flows.SG, "spec")
	if !near(c.MinimumDue[0], 17000, 1e-6) || !near(c.PremiumsPaid[0], 12000, 1e-6) {
		t.Fatalf("rebuilt due %v, paid %v, want 17,000 and 12,000", c.MinimumDue[0], c.PremiumsPaid[0])
	}
	// A guarantee to policy year 8 accrues nothing from its end.
	b.UniversalLife.SecondaryGuarantees[0].Lifetime, b.UniversalLife.SecondaryGuarantees[0].ToPolicyYear = false, 8
	mp.DurationMonths = 1
	c = sgGuarantee(projectUL(t, mp, b, 120).Flows.SG, "spec")
	for i := 94; i < 120; i++ {
		if !near(c.MinimumDue[i], 19200, 1e-6) {
			t.Fatalf("policy month %d: due %v, want 19,200", i+1, c.MinimumDue[i])
		}
	}
}

// The benchmark on a fixture policy: SG_TOAGE pays the specified premium
// (5,000, premium_pattern: minimum) to the stop age 95 (policy month 252),
// and its spec guarantee (catch_up: not_allowed) is lost for good the first
// month the minimum due overtakes it. Issued 2016-04-01, duration 118 at
// the projection start. Hand figures.
func TestSGBenchmarkDuePastStopAge(t *testing.T) {
	e, mps := reuseEngine(t, reuseLine{ProductUL, "liability_assumptions_ulsg.yaml", "actuarigo_ulsg.yaml", "modelpoints_ulsg.csv", ""})
	var mp *ModelPoint
	for i := range mps {
		if mps[i].ID == "SG_TOAGE" {
			mp = &mps[i]
		}
	}
	if mp == nil {
		t.Fatal("SG_TOAGE not in modelpoints_ulsg.csv")
	}
	r, err := e.Project(*mp)
	if err != nil {
		t.Fatal(err)
	}
	c := sgGuarantee(r.Flows.SG, "spec")
	const stop = 134 // policy month 252
	if !(r.Flows.InForce[stop] > 0) {
		t.Fatalf("in force at %d: %v", stop, r.Flows.InForce[stop])
	}
	for _, x := range []struct {
		name      string
		got, want float64
	}{
		{"premiums paid at 133", c.PremiumsPaid[stop-1], 105000}, {"minimum due at 133", c.MinimumDue[stop-1], 105000},
		{"minimum due at 134", c.MinimumDue[stop], 253 * 5000.0 / 12}, {"pass at 133", c.Pass[stop-1], 1},
	} {
		if !near(x.got, x.want, 1e-6) {
			t.Fatalf("%s: %v, want %v", x.name, x.got, x.want)
		}
	}
	for i := stop; i < len(c.Pass); i++ {
		if c.Pass[i] != 0 {
			t.Fatalf("pass at %d: %v, want 0 (lost for good)", i, c.Pass[i])
		}
	}
}

// A rebuilt shadow account credited from a rate source is the same in every
// scenario: it reads the basis' own scenario at time 0. A basis whose only
// rate source is a shadow account reads the scenario.
func TestSGRebuiltShadowIndependentOfScenario(t *testing.T) {
	sh := sgShadow("sh", 0, 2, make([]float64, 121))
	src := scenarios.RateSource{Tenor: "5y", Scalar: 1}
	sh.CreditedRate = assumptions.Flat(assumptions.SGRate{Source: &src})
	b := sgBasis(t, 0, 0, sh)
	b.UniversalLife.InterestRates = &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "5y", Months: 60}},
		Scenarios: []scenarios.Scenario{{Number: 1, Rates: [][]float64{{0.03}}}, {Number: 2, Rates: [][]float64{{0.08}}}}, LayoutFile: "rates.yaml"}
	if !b.ReadsScenario() {
		t.Fatal("a shadow account credited from a tenor reads the scenario")
	}
	mp := sgPoint(60, 1500)
	var opening, later []float64
	for _, sc := range []int{1, 2} {
		e, err := NewEngine(b, Config{Product: ProductUL, HorizonMonths: 24})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.SetScenario(sc); err != nil {
			t.Fatal(err)
		}
		var cf CashFlows
		sum, err := e.ProjectInto(mp, &cf)
		if err != nil {
			t.Fatal(err)
		}
		opening = append(opening, sum.SG.OpeningShadow[0])
		later = append(later, sgGuarantee(cf.SG, "sh").Shadow[23])
	}
	if opening[0] != opening[1] || later[0] == later[1] {
		t.Fatalf("openings %v (want equal), month 24 %v (want different)", opening, later)
	}
}
