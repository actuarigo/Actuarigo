package projection

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// iswlPUATable is a PUA rate per 1 of face rising 0.01 a year from 0.20 at
// age 0 (made up: the method only needs a rate by attained age).
func iswlPUATable(step float64) *assumptions.AgeRates {
	r := &assumptions.AgeRates{Name: "pua", StartAge: 0}
	for a := 0; a <= 120; a++ {
		r.Rates = append(r.Rates, math.Min(0.2+step*float64(a), 1))
	}
	return r
}

// iswlTestBasis is an ISWL basis on a flat q and lapse rate, accumulating
// at acc with a guaranteed rate of 2%, a 6% premium load, a 10 a month
// policy fee, 0.5% a year of the fund, the UL test COI table, a surrender
// charge of 30, 20 and 10 per 1,000 of base SA, and commissions of 3% of
// premium in year 1 and 2% after.
func iswlTestBasis(t *testing.T, q, w, acc float64) *assumptions.Basis {
	b := basisWith(flatTable(t, q))
	b.DiscountRate = 0.04
	if w > 0 {
		b.LapseByPolicyYear = assumptions.Flat([]float64{w})
	}
	b.CommissionUpfront, b.CommissionTrail = assumptions.Flat(0.03), assumptions.Flat([]float64{0.02})
	src := scenarios.RateSource{Rate: acc, Scalar: 1}
	b.ISWL = &assumptions.InterestSensitiveWholeLife{Scenario: 1, Increase: assumptions.ISWLPaidUpAdditions, Conversion: assumptions.ISWLConvertAnnual,
		AccumulationRate:                assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 12, Stub: src, Issue: src, Renewal: src, Floor: 0.02}),
		GuaranteedRate:                  assumptions.Flat(0.02),
		COITable:                        assumptions.Flat(ulCOITable(t)),
		COIScalar:                       assumptions.Flat(1.0),
		PremiumLoad:                     assumptions.Flat([]float64{0.06}),
		PolicyFeeMonthly:                assumptions.Flat(10.0),
		PctOfFundAnnual:                 assumptions.Flat(0.005),
		PUAPurchaseRate:                 assumptions.Flat(iswlPUATable(0.01)),
		PUACashValueRate:                assumptions.Flat(iswlPUATable(0.009)),
		DeathBenefitFundFactor:          assumptions.Flat(1.0),
		SurrenderCharge:                 assumptions.Flat([]float64{}),
		SurrenderChargePer1000:          assumptions.Flat(ulSCTable(t)),
		HasSurrenderPer1000:             true,
		SurrenderValueFactorWhilePaying: assumptions.Flat(1.0),
	}
	return b
}

// iswlULBasis is the UL basis with the same charges, crediting and
// commissions as iswlTestBasis: no per-1,000 charge, no corridor, no NAR
// discount, every premium excess over a target of 0.
func iswlULBasis(t *testing.T, q, w, acc float64) *assumptions.Basis {
	b := ulTestBasis(t, q, w)
	u := b.UniversalLife
	src := scenarios.RateSource{Rate: acc, Scalar: 1}
	u.Crediting = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 12, Stub: src, Issue: src, Renewal: src, Floor: 0.02})
	u.Per1000FaceMonthly = assumptions.Flat([]float64{})
	u.PctOfAVAnnual = assumptions.Flat(0.005)
	u.Corridor = assumptions.Corridor{Kind: assumptions.CorridorNone}
	u.CommissionUpToTarget, u.CommissionExcess = assumptions.Flat([]float64{}), assumptions.Flat([]float64{0.03, 0.02})
	return b
}

func iswlPoint(dur int, fund float64) ModelPoint {
	return ModelPoint{ID: "iswl", IssueAge: 45, PolicyCount: 10, Face: 100000, PremiumMode: Annual, PayYears: 20, ModalPremium: 3000,
		DurationMonths: dur, AccountValue: AccountValueTerms{Value: fund}}
}

func projectISWLTest(t *testing.T, mp ModelPoint, b *assumptions.Basis, months int) Result {
	t.Helper()
	r, err := Project(mp, b, Config{Product: ProductISWL, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The first month of a new policy, by hand: the premium less its load goes
// in at the monthiversary, less the policy fee and COI on a NAR of the whole
// base SA at the select rate for (45, year 1), and what is left is credited
// a whole month's interest; the guaranteed fund takes the same.
func TestISWLOneMonth(t *testing.T) {
	r := projectISWLTest(t, iswlPoint(0, 0), iswlTestBasis(t, 0, 0, 0.04), 24)
	f, x := r.Flows, r.Flows.ISWL
	coi := 100000 * 2.0 / 1000 / 12
	tau := 3000*(1-0.06) - 10 - coi
	for _, c := range []struct {
		name      string
		got, want float64
	}{
		{"premiums", f.Premiums[0], 30000},
		{"premium loads", f.FrontEndLoads[0], 1800},
		{"COI", f.COICharges[0], 10 * coi},
		{"NAR", f.NetAmountAtRisk[0], 100000},
		{"fund", x.Fund[0], 10 * tau * math.Pow(1.04, 1.0/12)},
		{"guaranteed fund", x.GuaranteedFund[0], 10 * tau * math.Pow(1.02, 1.0/12)},
		{"account value", f.AccountValue[0], 10 * tau * math.Pow(1.04, 1.0/12)},
		{"cash value", f.CashValue[0], 0}, // the 30 per 1,000 charge is above the fund
		{"death benefit", f.DeathBenefit[0], 100000},
		{"commissions", f.Commissions[0], 900},
		{"year 2 commissions", f.Commissions[12], 600},
	} {
		if !near(c.got, c.want, 1e-9*math.Max(1, math.Abs(c.want))) {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	if f.Par == nil || f.Par.PUAFace[0] != 0 || f.Par.PUAPurchased[0] != 0 {
		t.Fatalf("no increased SA in month 1: par %v", f.Par)
	}
}

// At each anniversary the excess of the fund over the guaranteed fund buys
// increased SA at the purchase rate for the attained age in the year
// starting, and leaves the fund, so the fund is the guaranteed fund; the
// increased SA is paid on death from the next month, on top of the base SA,
// and is not charged COI: the NAR stays base SA − fund.
func TestISWLAnniversaryConversion(t *testing.T) {
	b := iswlTestBasis(t, 0.002, 0.03, 0.04)
	r := projectISWLTest(t, iswlPoint(5, 2000), b, 60)
	f, x, p := r.Flows, r.Flows.ISWL, r.Flows.Par
	inc := 0.0 // per policy
	for m := 0; m < f.Len(); m++ {
		dur := 5 + m
		stay := f.InForce[m] - f.Deaths[m] - f.Lapses[m]
		if !near(p.PUAFace[m], f.InForce[m]*inc, 1e-6) {
			t.Fatalf("month %d: increased SA in force %v, want %v", m+1, p.PUAFace[m], f.InForce[m]*inc)
		}
		if want := 100000 + inc; !near(f.DeathBenefit[m], want, 1e-6) {
			t.Fatalf("month %d: death benefit %v, want %v", m+1, f.DeathBenefit[m], want)
		}
		if m > 0 {
			fund := x.Fund[m-1] / f.InForce[m] // the fund per policy at the start of the month
			if !near(f.NetAmountAtRisk[m], 100000-fund, 1e-6) {
				t.Fatalf("month %d: NAR %v, want base SA − fund %v (increased SA %v not charged)", m+1, f.NetAmountAtRisk[m], 100000-fund, inc)
			}
		}
		if (dur+1)%12 != 0 {
			if p.PUAPurchased[m] != 0 {
				t.Fatalf("month %d is not an anniversary, but excess %v bought %v", m+1, x.ExcessInterestCumulative[m], p.PUAPurchased[m])
			}
			continue
		}
		excess := x.ExcessInterestCumulative[m] / stay
		if excess <= 0 {
			t.Fatalf("month %d: no excess interest at 4%% over 2%%", m+1)
		}
		age := 45 + (dur+1)/12
		if bought := p.PUAPurchased[m] / stay; !near(bought, excess/(0.2+0.01*float64(age)), 1e-9) {
			t.Fatalf("month %d: bought %v, want %v", m+1, bought, excess/(0.2+0.01*float64(age)))
		}
		if !near(x.Fund[m], x.GuaranteedFund[m], 1e-6) || !near(p.DividendsToPUA[m], x.ExcessInterestCumulative[m], 1e-9) {
			t.Fatalf("month %d: fund %v, guaranteed fund %v after converting %v (excess %v)", m+1, x.Fund[m], x.GuaranteedFund[m], p.DividendsToPUA[m], x.ExcessInterestCumulative[m])
		}
		inc += p.PUAPurchased[m] / stay
	}
	if inc == 0 || r.Summary.ModelPoint.Participating.PUAFace != 0 {
		t.Fatalf("increased SA bought %v, opening %v", inc, r.Summary.ModelPoint.Participating.PUAFace)
	}
}

// Identity 1: with the accumulation rate at the guaranteed rate there is no
// excess, so no increased SA, and the cell is the UL cell with the same
// charges and crediting (option A).
func TestISWLAtGuaranteedRateIsUL(t *testing.T) {
	ul := projectUL(t, ulPointLike(iswlPoint(30, 8000)), iswlULBasis(t, 0.004, 0.04, 0.02), 360)
	is := projectISWLTest(t, iswlPoint(30, 8000), iswlTestBasis(t, 0.004, 0.04, 0.02), 360)
	for m := range is.Flows.Par.PUAPurchased {
		if is.Flows.Par.PUAPurchased[m] != 0 || is.Flows.ISWL.ExcessInterestCumulative[m] != 0 {
			t.Fatalf("month %d: excess %v bought %v at the guaranteed rate", m+1, is.Flows.ISWL.ExcessInterestCumulative[m], is.Flows.Par.PUAPurchased[m])
		}
	}
	sameAsUL(t, is, ul)
}

// Identity 2: with credited_to_fund (and a death benefit floor at the fund)
// nothing is converted, and the cell is the same UL cell, the fund earning
// its whole rate.
func TestISWLCreditedToFundIsUL(t *testing.T) {
	b := iswlTestBasis(t, 0.004, 0.04, 0.035)
	b.ISWL.Increase = assumptions.ISWLCreditedToFund
	ul := projectUL(t, ulPointLike(iswlPoint(30, 8000)), iswlULBasis(t, 0.004, 0.04, 0.035), 360)
	is := projectISWLTest(t, iswlPoint(30, 8000), b, 360)
	if is.Flows.ISWL.ExcessInterestCumulative[5] <= 0 { // the first anniversary: reported, not converted
		t.Fatalf("excess at the first anniversary %v", is.Flows.ISWL.ExcessInterestCumulative[5])
	}
	sameAsUL(t, is, ul)
}

// ulPointLike is an ISWL model point as a UL one: option A, every premium
// excess over a target of 0.
func ulPointLike(mp ModelPoint) ModelPoint {
	mp.UniversalLife.DBOption = DBLevel
	return mp
}

// sameAsUL checks an ISWL projection with no increased SA equals the UL one.
func sameAsUL(t *testing.T, is, ul Result) {
	t.Helper()
	a, b := is.Flows, ul.Flows
	for _, c := range []struct {
		name     string
		got, ref []float64
	}{
		{"in force", a.InForce, b.InForce}, {"deaths", a.Deaths, b.Deaths}, {"lapses", a.Lapses, b.Lapses},
		{"premiums", a.Premiums, b.Premiums}, {"death benefits", a.DeathBenefits, b.DeathBenefits}, {"surrenders", a.Surrenders, b.Surrenders},
		{"account value", a.AccountValue, b.AccountValue}, {"cash value", a.CashValue, b.CashValue}, {"COI", a.COICharges, b.COICharges},
		{"commissions", a.Commissions, b.Commissions}, {"expenses", a.Expenses, b.Expenses}, {"surrender charges", a.SurrenderCharges, b.SurrenderCharges},
		{"interest", a.InterestCredited, b.InterestCredited}, {"NAR", a.NetAmountAtRisk, b.NetAmountAtRisk},
	} {
		for m := range c.got {
			if !near(c.got[m], c.ref[m], 1e-9*math.Max(1, math.Abs(c.ref[m]))) {
				t.Fatalf("%s month %d: ISWL %v, UL %v", c.name, m+1, c.got[m], c.ref[m])
			}
		}
	}
	if !near(is.PV.Total(), ul.PV.Total(), 1e-6) || !near(is.PV.Premiums, ul.PV.Premiums, 1e-6) {
		t.Fatalf("PV outgo %v, UL %v", is.PV.Total(), ul.PV.Total())
	}
}

// Identity 3: the paying-period factor at 1 is no factor: the cash values
// are those of the fund's surrender value on its own. At 0.7 they are 70%
// of it while premiums are paid, and the same after.
func TestISWLScaledWhilePaying(t *testing.T) {
	b := iswlTestBasis(t, 0.003, 0.04, 0.04)
	b.ISWL.SurrenderChargePer1000, b.ISWL.HasSurrenderPer1000 = assumptions.Flat[*assumptions.SurrenderChargeTable](nil), false
	b.ISWL.SurrenderCharge = assumptions.Flat([]float64{0.05, 0.04})
	mp := iswlPoint(20, 6000)
	mp.PayYears = 5 // premiums until policy month 60
	one := projectISWLTest(t, mp, b, 120)

	e, err := NewEngine(b, Config{Product: ProductISWL, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(mp.Policy())
	if err != nil {
		t.Fatal(err)
	}
	m := mp
	m.Premium = iswlPremium(pb.ISWL, nil)
	m.UniversalLife.DBOption = DBLevel
	conv := &iswlConversion{dur0: 20, issueAge: 45, lastAge: math.MaxInt, convert: true, purchase: pb.ISWL.PUAPurchaseRate,
		stock: make([]float64, 120), excess: make([]float64, 120), taken: make([]float64, 120), bought: make([]float64, 120)}
	avb, cvb := iswlBases(pb.ISWL, &m, e.tau, conv)
	cvb.Paid = cvb.Paid.(ScaledWhilePaying).Of // no factor
	res, err := e.ProjectCashValue(CashValueContract{AccountValueContract: AccountValueContract{ModelPoint: m,
		AccountValues: map[string]float64{iswlFund: 6000, iswlGuaranteed: 6000}, DBOption: DBLevel}}, avb, cvb)
	if err != nil {
		t.Fatal(err)
	}
	for t2 := range res.Paid {
		base := one.Flows.CashValue[t2] - iswlPUACVAtTau(one, t2, mp, b)
		if !near(base, res.Paid[t2], 1e-9*math.Max(1, res.Paid[t2])) {
			t.Fatalf("month %d: cash value with factor 1 %v, without %v", t2+1, base, res.Paid[t2])
		}
	}

	b.ISWL.SurrenderValueFactorWhilePaying = assumptions.Flat(0.7)
	low := projectISWLTest(t, mp, b, 120)
	for t2 := range res.Paid {
		want := one.Flows.CashValue[t2] - iswlPUACVAtTau(one, t2, mp, b)
		if 20+t2 < 60 {
			want *= 0.7
		}
		if got := low.Flows.CashValue[t2] - iswlPUACVAtTau(low, t2, mp, b); !near(got, want, 1e-9*math.Max(1, want)) {
			t.Fatalf("month %d: low cash value %v, want %v", t2+1, got, want)
		}
	}
	if low.PV.Surrenders >= one.PV.Surrenders {
		t.Fatalf("PV surrenders %v with a 0.7 factor, %v without", low.PV.Surrenders, one.PV.Surrenders)
	}
}

// iswlPUACVAtTau is the increased SA's cash value per policy at τ in month
// t of r (the test basis' cash value table).
func iswlPUACVAtTau(r Result, t int, mp ModelPoint, b *assumptions.Basis) float64 {
	f := r.Flows
	if f.InForce[t] == 0 || f.Par.PUAFace[t] == 0 {
		return 0
	}
	cv, _ := b.ISWL.PUACashValueRate.For(mp.Policy())
	dur := mp.DurationMonths + t
	at := func(age int) float64 { x, _ := cv.Rate(age); return x }
	return f.Par.PUAFace[t] / f.InForce[t] * (0.5*at(mp.IssueAge+dur/12) + 0.5*at(mp.IssueAge+(dur+1)/12))
}

// Identity 4: with the cash value table the purchase table, the increased
// SA's cash value rises by the excess converted at each anniversary.
func TestISWLPurchaseEqualsCashValue(t *testing.T) {
	b := iswlTestBasis(t, 0.003, 0.04, 0.045)
	b.ISWL.PUACashValueRate = b.ISWL.PUAPurchaseRate
	mp := iswlPoint(40, 9000)
	mp.ISWL.IncreasedFace = 1500
	r := projectISWLTest(t, mp, b, 96)
	f, p, x := r.Flows, r.Flows.Par, r.Flows.ISWL
	rate := func(age int) float64 { v, _ := iswlPUATable(0.01).Rate(age); return v }
	n := 0
	for m := 0; m < f.Len(); m++ {
		dur := 40 + m
		if (dur+1)%12 != 0 {
			continue
		}
		stay := f.InForce[m] - f.Deaths[m] - f.Lapses[m]
		before := p.PUAFace[m] / f.InForce[m] * rate(45+(dur+1)/12) // the increased SA held, at the month-end age
		if got, want := p.PUACashValue[m]-before, x.ExcessInterestCumulative[m]/stay; !near(got, want, 1e-9*math.Max(1, want)) || want <= 0 {
			t.Fatalf("month %d: increased SA cash value rose %v, excess converted %v", m+1, got, want)
		}
		n++
	}
	if n != 8 {
		t.Fatalf("%d anniversaries, want 8", n)
	}
	// The opening increased SA is held in the opening value.
	if want := 9000 + 1500*rate(45+40/12); !near(r.Summary.ModelPoint.AccountValue.Value, want, 1e-9) || r.Summary.ModelPoint.Participating.PUAFace != 1500 {
		t.Fatalf("opening value %v, want %v", r.Summary.ModelPoint.AccountValue.Value, want)
	}
	// So is the opening cash value: the fund's (as projected with no
	// increased SA) plus count × increased SA × its cash value rate.
	none := mp
	none.ISWL.IncreasedFace = 0
	fund := projectISWLTest(t, none, b, 96).Summary.OpeningCashValue
	if want := fund + 10*1500*rate(45+40/12); fund <= 0 || !near(r.Summary.OpeningCashValue, want, 1e-9) {
		t.Fatalf("opening cash value %v, want %v (the fund's %v)", r.Summary.OpeningCashValue, want, fund)
	}
}

// Identity 5: the death benefit is base SA + increased SA every month unless
// the fund floor binds, when it is the fund × factor + increased SA; with
// option B it is base SA + increased SA + the fund. The NAR charged COI never
// includes the increased SA.
func TestISWLDeathBenefit(t *testing.T) {
	for _, c := range []struct {
		name   string
		face   float64
		factor float64
		opt    DeathBenefitOption
		mode   string
	}{
		{"level, floor never binds", 100000, 1, DBLevel, assumptions.ISWLConvertAnnual},
		{"level, floor binds", 20000, 1.05, DBLevel, assumptions.ISWLConvertMonthly},
		{"fund plus SA", 100000, 1, DBIncreasing, assumptions.ISWLConvertAnnual},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := iswlTestBasis(t, 0.005, 0.02, 0.05)
			b.ISWL.DeathBenefitFundFactor, b.ISWL.Conversion = assumptions.Flat(c.factor), c.mode
			mp := iswlPoint(24, 25000)
			mp.Face, mp.UniversalLife.DBOption = c.face, c.opt
			r := projectISWLTest(t, mp, b, 240)
			f := r.Flows
			binds := 0
			for m := 0; m < f.Len(); m++ {
				inc := f.Par.PUAFace[m] / f.InForce[m]
				want := c.face + inc
				switch {
				case f.CorridorBinding[m] == 1:
					binds++
					if f.DeathBenefit[m] <= c.face+inc {
						t.Fatalf("month %d: the floor binds, but the death benefit %v is not above %v", m+1, f.DeathBenefit[m], c.face+inc)
					}
				case c.opt == DBLevel && !near(f.DeathBenefit[m], want, 1e-6):
					t.Fatalf("month %d: death benefit %v, want base + increased SA %v", m+1, f.DeathBenefit[m], want)
				case c.opt == DBIncreasing && !near(f.NetAmountAtRisk[m], c.face, 1e-6):
					t.Fatalf("month %d: NAR %v, want base SA %v", m+1, f.NetAmountAtRisk[m], c.face)
				}
				if c.opt == DBLevel && f.NetAmountAtRisk[m] > c.face {
					t.Fatalf("month %d: NAR %v above the base SA %v", m+1, f.NetAmountAtRisk[m], c.face)
				}
				if !near(f.DeathBenefits[m], f.Deaths[m]*f.DeathBenefit[m], 1e-6) || !near(f.Par.PUADeathBenefits[m], f.Deaths[m]*inc, 1e-6) {
					t.Fatalf("month %d: death benefits %v, increased SA's %v", m+1, f.DeathBenefits[m], f.Par.PUADeathBenefits[m])
				}
			}
			if (binds > 0) != (c.factor > 1) {
				t.Fatalf("floor bound in %d months", binds)
			}
		})
	}
}

// Every month: the fund rolls forward from its components (the conversion
// a negative transfer), the policies in force from the decrements, and
// PVNet adds up.
func TestISWLIdentities(t *testing.T) {
	b := iswlTestBasis(t, 0.006, 0.05, 0.04)
	mp := iswlPoint(30, 4000)
	mp.ISWL.IncreasedFace = 800
	g := 3800.0
	mp.ISWL.GuaranteedFund = &g
	r := projectISWLTest(t, mp, b, 240)
	f := r.Flows
	pv := 0.0
	for m := 0; m < f.Len(); m++ {
		if m+1 < f.Len() {
			if want := f.InForce[m] - f.Deaths[m] - f.Lapses[m]; !near(f.InForce[m+1], want, 1e-9) {
				t.Fatalf("month %d: in force %v, want %v", m+1, f.InForce[m+1], want)
			}
		}
		pv += f.PVNet(m)
	}
	if want := r.PV.Premiums - r.PV.Total(); !near(pv, want, 1e-6) {
		t.Fatalf("sum of PVNet %v, PV premiums less outgo %v", pv, want)
	}
	// The fund's roll-forward, per month, at the account value module.
	e, err := NewEngine(b, Config{Product: ProductISWL, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := b.For(mp.Policy())
	m := mp
	m.Premium = iswlPremium(pb.ISWL, nil)
	m.UniversalLife.DBOption = DBLevel
	conv := &iswlConversion{dur0: 30, issueAge: 45, lastAge: math.MaxInt, convert: true, purchase: pb.ISWL.PUAPurchaseRate,
		stock: make([]float64, 240), excess: make([]float64, 240), taken: make([]float64, 240), bought: make([]float64, 240)}
	avb, _ := iswlBases(pb.ISWL, &m, e.tau, conv)
	av, err := e.ProjectAccountValue(AccountValueContract{ModelPoint: m, AccountValues: map[string]float64{iswlFund: 4000, iswlGuaranteed: g}, DBOption: DBLevel}, avb)
	if err != nil {
		t.Fatal(err)
	}
	a := av.Flows.Accounts[0]
	for t2 := range a.AVEnd {
		want := a.AVStart[t2] + a.Premiums[t2] - a.FrontEndLoads[t2] + a.Interest[t2] - a.Fees[t2] - a.COI[t2] - a.DeathAV[t2] - a.SurrenderAV[t2] - a.LapseAV[t2] + a.Transfers[t2]
		if !near(a.AVEnd[t2], want, 1e-6) {
			t.Fatalf("month %d: fund %v, rolled forward %v", t2+1, a.AVEnd[t2], want)
		}
		if !near(-a.Transfers[t2], r.Flows.Par.DividendsToPUA[t2], 1e-6) {
			t.Fatalf("month %d: transfer out %v, converted %v", t2+1, -a.Transfers[t2], r.Flows.Par.DividendsToPUA[t2])
		}
		if !near(a.AVEnd[t2], r.Flows.ISWL.Fund[t2], 1e-9) {
			t.Fatalf("month %d: fund %v, ISWL fund %v", t2+1, a.AVEnd[t2], r.Flows.ISWL.Fund[t2])
		}
	}
}

// A single premium is charged the premium load (the bank-channel initial
// charge), the guaranteed fund too, and the paying-period factor never
// applies.
func TestISWLSinglePremium(t *testing.T) {
	b := iswlTestBasis(t, 0.002, 0.02, 0.04)
	b.ISWL.SurrenderValueFactorWhilePaying = assumptions.Flat(0.7)
	mp := iswlPoint(0, 0)
	mp.PremiumMode, mp.PayYears, mp.ModalPremium = Single, 1, 50000
	r := projectISWLTest(t, mp, b, 36)
	f, x := r.Flows, r.Flows.ISWL
	if f.Premiums[0] != 500000 || !near(f.FrontEndLoads[0], 500000*0.06, 1e-9) || f.Premiums[1] != 0 {
		t.Fatalf("premiums %v %v, loads %v", f.Premiums[0], f.Premiums[1], f.FrontEndLoads[0])
	}
	// The guaranteed fund takes the load too, so the excess is the interest
	// difference only.
	if x.ExcessInterestCumulative[11] <= 0 || x.ExcessInterestCumulative[11] > 0.02*500000 {
		t.Fatalf("excess at the first anniversary %v", x.ExcessInterestCumulative[11])
	}
	// In year 2 the cash value is the fund less 20 per 1,000, unscaled.
	tau := x.Fund[13] / (f.InForce[13] - f.Deaths[13] - f.Lapses[13]) // the fund per policy at the start of month 15
	if got, want := f.CashValue[14], tau-20*100000/1000.0; got <= 0.98*want || got >= 1.02*(want+f.Par.PUACashValue[14]) {
		t.Fatalf("cash value %v, want about %v", got, want)
	}
}

// What an ISWL line rejects.
func TestISWLRejects(t *testing.T) {
	b := iswlTestBasis(t, 0, 0, 0.04)
	for name, c := range map[string]struct {
		mp   func(*ModelPoint)
		want string
	}{
		"option C":                {func(mp *ModelPoint) { mp.UniversalLife.DBOption = DBReturnOfPremium }, "option C is not supported for product iswl"},
		"negative increased face": {func(mp *ModelPoint) { mp.ISWL.IncreasedFace = -1 }, "increased_face = -1 must not be negative"},
		// A purchase table ending at 60 (the COI table, which has a row for
		// the issue age, runs further).
		"purchase table too short": {func(mp *ModelPoint) { mp.IssueAge = 59 }, "PUA purchase rate table"},
	} {
		mp := iswlPoint(0, 0)
		c.mp(&mp)
		cb := *b
		w := *b.ISWL
		pua := iswlPUATable(0.01)
		pua.Rates = pua.Rates[:61]
		w.PUAPurchaseRate, cb.ISWL = assumptions.Flat(pua), &w
		if _, err := Project(mp, &cb, Config{Product: ProductISWL, HorizonMonths: 36}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want mention of %q", name, err, c.want)
		}
	}
	b.Dividends = &assumptions.Dividends{}
	if err := CheckBasis(ProductISWL, b); err == nil || !strings.Contains(err.Error(), "an iswl product does not use the dividends block") {
		t.Errorf("dividends on an ISWL: err %v", err)
	}
}

// iswlMVAEngine is an engine on the ISWL MVA fixture (iswl_mva.yaml, or
// iswl_mva_credited.yaml), with the fixture's model points; noMVA drops the
// market value adjustment from the basis.
func iswlMVAEngine(t *testing.T, file string, noMVA bool) (*Engine, []ModelPoint) {
	t.Helper()
	b, err := assumptions.LoadBasis("../testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	if noMVA {
		w := *b.ISWL
		w.MVA = assumptions.Varying[*assumptions.AVMarketValueAdjustment]{}
		b.ISWL = &w
	}
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, s.Config(Line{Product: ProductISWL}))
	if err != nil {
		t.Fatal(err)
	}
	return e, readFile(t, ProductISWL, "../testdata/inforce/actuarigo_iswl_mva.yaml", "../testdata/modelpoints_iswl_mva.csv")
}

func projectISWLScenario(t *testing.T, e *Engine, mp ModelPoint, scenario int) Result {
	t.Helper()
	if err := e.SetScenario(scenario); err != nil {
		t.Fatal(err)
	}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatalf("%s: %v", mp.ID, err)
	}
	return r
}

// iswlColumns lists every exported []float64 column of a CashFlows, its
// par and its ISWL columns, by name.
func iswlColumns(cf *CashFlows) map[string][]float64 {
	out := map[string][]float64{}
	add := func(prefix string, v reflect.Value) {
		for i := 0; i < v.NumField(); i++ {
			if f := v.Type().Field(i); f.IsExported() && f.Type == reflect.TypeOf([]float64(nil)) {
				out[prefix+f.Name] = v.Field(i).Interface().([]float64)
			}
		}
	}
	add("", reflect.ValueOf(cf).Elem())
	add("Par.", reflect.ValueOf(cf.Par).Elem())
	add("ISWL.", reflect.ValueOf(cf.ISWL).Elem())
	return out
}

// An MVA whose crediting rate is the market rate (the accumulation rate is
// the 10-year rate, declared at each reset, with no record's rate), on the
// level scenario, is 0 throughout: every column is as with no MVA, bit for
// bit, under both increase treatments, but the two the MVA is computed
// into (MVA, SurrenderCharges), which are 0 and as without to 1e-9: on
// arm64 the compiler fuses the MVA's factor, which leaves a rounding error
// of about 3e-11 (SPEC_G1).
func TestISWLMVAAtTheMarketRateIsNone(t *testing.T) {
	for _, file := range []string{"iswl_mva.yaml", "iswl_mva_credited.yaml"} {
		withMVA, mps := iswlMVAEngine(t, file, false)
		without, _ := iswlMVAEngine(t, file, true)
		tenor := scenarios.RateSource{Tenor: "10y", Scalar: 1}
		at := assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 120, Stub: tenor, Issue: tenor, Renewal: tenor, Floor: 0.015})
		for _, e := range []*Engine{withMVA, without} {
			w := *e.basis.ISWL
			w.AccumulationRate = at
			e.basis.ISWL = &w
		}
		for _, mp := range mps {
			mp.AccountValue.CreditedRate = nil
			got := projectISWLScenario(t, withMVA, mp, 1).Flows
			want := projectISWLScenario(t, without, mp, 1).Flows
			wantCols := iswlColumns(&want)
			for name, col := range iswlColumns(&got) {
				if name == "MVA" || name == "SurrenderCharges" {
					w := wantCols[name]
					if len(col) != len(w) {
						t.Errorf("%s %s: %s has %d months, %d with no MVA", file, mp.ID, name, len(col), len(w))
						continue
					}
					for m := range col {
						if math.Abs(col[m]-w[m]) > 1e-9*math.Max(1, math.Abs(w[m])) {
							t.Errorf("%s %s: %s month %d is %v with an MVA of 0, %v without", file, mp.ID, name, m, col[m], w[m])
							break
						}
					}
				} else if !reflect.DeepEqual(col, wantCols[name]) {
					t.Errorf("%s %s: %s differs with an MVA of 0", file, mp.ID, name)
				}
			}
		}
	}
}

// The MVA by hand: ((1 + I) / (1 + J))^N − 1 within the floor and cap, I the
// accumulation rate declared for the guarantee period in progress (the
// record's credited_rate for the one at the valuation date: MVA_SINGLE_F65
// credits 2.4% to its policy month 120), J the scenario's 10-year rate (5%,
// then from month 13 7% in scenario 2 and 3% in 3), N the years left in the
// period at τ, the period the guarantee period (120 months), renewing.
// With credited_to_fund and no increased SA the surrender value is the
// fund's alone, so its ratio to the value with no MVA is 1 + MVA, the
// paying-period factor included (MVA_LOWCV_M45): the rate rise lowers the
// surrender value, the fall raises it. The fund itself does not move. Then
// again with a floor of −2% and a cap of 2%, which bind.
func TestISWLMVAByHand(t *testing.T) {
	withMVA, mps := iswlMVAEngine(t, "iswl_mva_credited.yaml", false)
	without, _ := iswlMVAEngine(t, "iswl_mva_credited.yaml", true)
	iswlMVAByHand(t, withMVA, without, mps, 0.20, false)
	w := *withMVA.basis.ISWL
	floor, ceiling := -0.02, 0.02
	w.MVA = assumptions.Flat(&assumptions.AVMarketValueAdjustment{Renews: true, Market: scenarios.RateSource{Tenor: "10y", Scalar: 1}, Floor: &floor, Cap: &ceiling})
	tight := *withMVA.basis
	tight.ISWL = &w
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(&tight, s.Config(Line{Product: ProductISWL}))
	if err != nil {
		t.Fatal(err)
	}
	iswlMVAByHand(t, e, without, mps, 0.02, true)
}

// iswlMVAByHand checks TestISWLMVAByHand's ratios within ±bound; bind: the
// bound must bind.
func iswlMVAByHand(t *testing.T, withMVA, without *Engine, mps []ModelPoint, bound float64, bind bool) {
	t.Helper()
	bound0 := false
	j := func(scenario, t int) float64 {
		switch {
		case t < 12 || scenario == 1:
			return 0.05
		case scenario == 2:
			return 0.07
		}
		return 0.03
	}
	const period = 120
	for _, mp := range mps {
		if mp.ISWL.IncreasedFace > 0 {
			mp.ISWL.IncreasedFace = 0 // the fund's surrender value alone
		}
		for _, scenario := range []int{1, 2, 3} {
			got := projectISWLScenario(t, withMVA, mp, scenario)
			want := projectISWLScenario(t, without, mp, scenario)
			d := got.ModelPoint.DurationMonths
			// The rate declared for the period in progress: the record's, the
			// stub (2.5%) or, at issue and each reset, the 10-year rate less 2%.
			i := 0.025
			if mp.AccountValue.CreditedRate != nil {
				i = *mp.AccountValue.CreditedRate
			}
			for k := 0; k < 240; k++ {
				dur := d + k
				if dur%period == 0 && (k > 0 || mp.AccountValue.CreditedRate == nil) {
					i = math.Max(0.015, j(scenario, k)-0.02) // the floor
				}
				if got.Flows.ISWL.CreditedRate[k] != i {
					t.Fatalf("%s scenario %d month %d: accumulation rate %v, want %v", mp.ID, scenario, k+1, got.Flows.ISWL.CreditedRate[k], i)
				}
				end := (dur/period + 1) * period
				n := (float64(end) - (float64(dur) + 0.5)) / 12
				raw := math.Pow((1+i)/(1+j(scenario, k)), n) - 1
				mva := math.Min(bound, math.Max(-bound, raw))
				bound0 = bound0 || mva != raw
				g, w := got.Flows.CashValue[k], want.Flows.CashValue[k]
				if w == 0 {
					continue
				}
				if !near(g/w, 1+mva, 1e-12) {
					t.Fatalf("%s scenario %d month %d: surrender value %v, %v with no MVA: ratio %v, want 1 + %v", mp.ID, scenario, k+1, g, w, g/w, mva)
				}
				if got.Flows.ISWL.Fund[k] != want.Flows.ISWL.Fund[k] {
					t.Fatalf("%s month %d: the MVA moved the fund", mp.ID, k+1)
				}
			}
		}
	}
	if bind && !bound0 {
		t.Fatal("the floor and cap never bound")
	}
}

// With paid_up_additions the increased SA's cash value is not adjusted: the
// par columns are those with no MVA, while the surrender value moves.
func TestISWLMVANotOnIncreasedSA(t *testing.T) {
	withMVA, mps := iswlMVAEngine(t, "iswl_mva.yaml", false)
	without, _ := iswlMVAEngine(t, "iswl_mva.yaml", true)
	moved := false
	for _, mp := range mps {
		for _, scenario := range []int{2, 3} {
			got := projectISWLScenario(t, withMVA, mp, scenario).Flows
			want := projectISWLScenario(t, without, mp, scenario).Flows
			for _, c := range []struct {
				name      string
				got, want []float64
			}{{"pua cash value", got.Par.PUACashValue, want.Par.PUACashValue}, {"pua face", got.Par.PUAFace, want.Par.PUAFace},
				{"increased face bought", got.Par.PUAPurchased, want.Par.PUAPurchased}, {"death benefits", got.DeathBenefits, want.DeathBenefits},
				{"fund", got.ISWL.Fund, want.ISWL.Fund}} {
				if !reflect.DeepEqual(c.got, c.want) {
					t.Errorf("%s scenario %d: the MVA moved the %s", mp.ID, scenario, c.name)
				}
			}
			moved = moved || !reflect.DeepEqual(got.CashValue, want.CashValue)
		}
	}
	if !moved {
		t.Fatal("the MVA moved no surrender value")
	}
}

// The guaranteed fund is charged COI by the fund's formula, the death
// benefit floored at the guaranteed fund × death_benefit_fund_factor: with
// the accumulation rate at the guaranteed rate and the floor binding (a
// single premium at an old age, a factor of 1.5), the fund and the
// guaranteed fund roll alike, so the fund never falls below it and there is
// no excess; above it, each conversion takes the fund back to the
// guaranteed fund.
func TestISWLGuaranteedFundFloor(t *testing.T) {
	for _, acc := range []float64{0.02, 0.04} {
		b := iswlTestBasis(t, 0.002, 0.02, acc)
		b.ISWL.DeathBenefitFundFactor = assumptions.Flat(1.5)
		mp := iswlPoint(0, 0)
		mp.IssueAge, mp.PremiumMode, mp.PayYears, mp.ModalPremium = 75, Single, 1, 90000
		r := projectISWLTest(t, mp, b, 240)
		f, x := r.Flows, r.Flows.ISWL
		binds := 0
		for m := range f.InForce {
			stay := f.InForce[m] - f.Deaths[m] - f.Lapses[m]
			if stay <= 0 {
				break
			}
			fund, g := x.Fund[m]/stay, x.GuaranteedFund[m]/stay
			binds += int(f.CorridorBinding[m])
			if acc == 0.02 && (fund < g-1e-9 || x.ExcessInterestCumulative[m] != 0) {
				t.Fatalf("at the guaranteed rate, month %d: fund %v below the guaranteed fund %v (excess %v)", m+1, fund, g, x.ExcessInterestCumulative[m])
			}
			if acc == 0.04 && (m+1)%12 == 0 && !near(fund, g, 1e-9*g) {
				t.Fatalf("month %d: fund %v after converting, want the guaranteed fund %v", m+1, fund, g)
			}
		}
		if binds == 0 {
			t.Fatalf("acc %v: the floor never binds", acc)
		}
	}
}

// The conversion takes at most the fund free of loan collateral: with a
// loan of 89% of the fund, or a guaranteed fund that goes negative, the
// excess can be more than that. What is taken (dividends_to_pua) is what
// leaves the fund, it buys taken / purchase rate of increased SA, and the
// rest stays in the fund to be measured again.
func TestISWLConversionCappedAtFreeFund(t *testing.T) {
	loan := iswlTestBasis(t, 0.002, 0.03, 0.05)
	loanMP := iswlPoint(60, 30000)
	loanMP.ISWL.GuaranteedFund = ptr(15000)
	loanMP.Loans.Balance = 0.89 * 30000
	neg := iswlTestBasis(t, 0.002, 0.03, 0.05)
	negMP := iswlPoint(60, 20000)
	negMP.IssueAge, negMP.PayYears, negMP.ISWL.GuaranteedFund = 70, 5, ptr(0)
	for name, c := range map[string]struct {
		mp ModelPoint
		b  *assumptions.Basis
	}{
		"loan":                     {loanMP, withLoans(loan, []float64{0}, 0.95, 0.05, ptr(0.02))},
		"negative guaranteed fund": {negMP, neg},
	} {
		r := projectISWLTest(t, c.mp, c.b, 120)
		f, x, p := r.Flows, r.Flows.ISWL, r.Flows.Par
		capped := 0
		for m := range f.InForce {
			dur := c.mp.DurationMonths + m
			stay := f.InForce[m] - f.Deaths[m] - f.Lapses[m]
			if (dur+1)%12 != 0 || stay <= 0 {
				continue
			}
			collateral := 0.0
			if f.Loans != nil {
				collateral = f.Loans.CollateralValue[m]
			}
			taken, excess, free := p.DividendsToPUA[m], x.ExcessInterestCumulative[m], x.Fund[m]-collateral // free: after the conversion
			rate := 0.2 + 0.01*float64(c.mp.IssueAge+(dur+1)/12)
			if !near(p.PUAPurchased[m], taken/rate, 1e-9*math.Max(1, taken)) {
				t.Fatalf("%s month %d: bought %v, want taken %v / %v", name, m+1, p.PUAPurchased[m], taken, rate)
			}
			if taken > excess*(1+1e-12) || free < -1e-9*math.Max(1, x.Fund[m]) {
				t.Fatalf("%s month %d: took %v of an excess %v, leaving %v free", name, m+1, taken, excess, free)
			}
			if taken < excess*(1-1e-9) { // capped: the free fund is all taken
				capped++
				if math.Abs(free) > 1e-9*math.Max(1, x.Fund[m]) {
					t.Fatalf("%s month %d: took %v of an excess %v but left %v free", name, m+1, taken, excess, free)
				}
			} else if !near(x.Fund[m], x.GuaranteedFund[m], 1e-9*math.Max(1, x.Fund[m])) {
				t.Fatalf("%s month %d: fund %v after converting the whole excess, want the guaranteed fund %v", name, m+1, x.Fund[m], x.GuaranteedFund[m])
			}
		}
		if capped == 0 {
			t.Fatalf("%s: the conversion is never capped", name)
		}
	}
}

// iswlBaseColumns runs mp's account value projection as projectISWL does
// (no policy loans) and writes it with writeULColumns, UL's shared writer:
// the base columns ISWL adds its increased SA's amounts to, and the
// account value flows they are written from.
func iswlBaseColumns(t *testing.T, mp ModelPoint, b *assumptions.Basis, months int) (*CashFlows, *AccountValueFlows) {
	t.Helper()
	e, err := NewEngine(b, Config{Product: ProductISWL, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(mp.Policy())
	if err != nil {
		t.Fatal(err)
	}
	w := pb.ISWL
	mp.UniversalLife.DBOption = DBLevel
	mp.Premium = iswlPremium(w, mp.Premium)
	lastAge := lastAttainableAge(&pb, mp.IssueAge)
	conv := &iswlConversion{dur0: mp.DurationMonths, issueAge: mp.IssueAge, lastAge: lastAge, monthly: w.Conversion == assumptions.ISWLConvertMonthly,
		convert: w.Increase == assumptions.ISWLPaidUpAdditions, purchase: w.PUAPurchaseRate,
		stock: make([]float64, months), excess: make([]float64, months), taken: make([]float64, months), bought: make([]float64, months), face: mp.ISWL.IncreasedFace}
	avb, cvb := iswlBases(w, &mp, e.tau, conv)
	e.runSettings(&avb)
	guaranteed := mp.AccountValue.Value
	if g := mp.ISWL.GuaranteedFund; g != nil {
		guaranteed = *g
	}
	conv.carry = excessOver(mp.AccountValue.Value, guaranteed)
	c := CashValueContract{AccountValueContract: AccountValueContract{ModelPoint: mp,
		AccountValues: map[string]float64{iswlFund: mp.AccountValue.Value, iswlGuaranteed: guaranteed}, DBOption: DBLevel}}
	cf := e.NewCashFlows()
	res, err := e.runAV(c, avb, cvb, &pb, cf)
	if err != nil {
		t.Fatal(err)
	}
	e.writeULColumns(cf, &res)
	return cf, &res.AccountValue.Flows
}

// ISWL writes its base columns through writeULColumns and adds the
// increased SA's amounts: with none, every base column is writeULColumns'
// exactly; with one, each combined column is the base column plus the
// increased SA's cash value (at τ, the month-end and the month-start) or
// surrenders, and the cash value in force is the policies staying times
// the combined month-end cash value.
func TestISWLSharedColumns(t *testing.T) {
	credited := iswlTestBasis(t, 0.004, 0.04, 0.035)
	credited.ISWL.Increase = assumptions.ISWLCreditedToFund
	increased := iswlPoint(40, 9000)
	increased.ISWL.IncreasedFace = 1500
	for name, c := range map[string]struct {
		mp   ModelPoint
		b    *assumptions.Basis
		none bool // no increased SA in any month
	}{
		"none":      {iswlPoint(30, 8000), credited, true},
		"increased": {increased, iswlTestBasis(t, 0.003, 0.04, 0.045), false},
	} {
		const months = 240
		r := projectISWLTest(t, c.mp, c.b, months)
		f, p := r.Flows, r.Flows.Par
		base, av := iswlBaseColumns(t, c.mp, c.b, months)
		cv, _ := c.b.ISWL.PUACashValueRate.For(c.mp.Policy())
		at := func(age int) float64 { x, _ := cv.Rate(age); return x }
		bought := false
		for m := 0; m < months; m++ {
			if f.InForce[m] == 0 {
				break
			}
			inc := p.PUAFace[m] / f.InForce[m] // per policy at the start of the month
			bought = bought || inc > 0
			dur := c.mp.DurationMonths + m
			for _, col := range []struct {
				name           string
				got, base, add float64
			}{
				{"face", f.Face[m], base.Face[m], 0},
				{"NAR", f.NetAmountAtRisk[m], base.NetAmountAtRisk[m], 0},
				{"corridor binding", f.CorridorBinding[m], base.CorridorBinding[m], 0},
				{"maturities", f.Maturities[m], base.Maturities[m], 0},
				{"maturity count", f.MaturityCount[m], base.MaturityCount[m], 0},
				{"surrender charges", f.SurrenderCharges[m], base.SurrenderCharges[m], 0},
				{"MVA", f.MVA[m], base.MVA[m], 0},
				{"cash value", f.CashValue[m], base.CashValue[m], iswlPUACVAtTau(r, m, c.mp, c.b)},
				{"cash value EOM", f.CashValueEOM[m], base.CashValueEOM[m], p.PUACashValue[m]},
				{"cash value BOM", f.CashValueBOM[m], base.CashValueBOM[m], inc * at(c.mp.IssueAge+dur/12)},
				{"surrenders", f.Surrenders[m], base.Surrenders[m], p.PUASurrenders[m]},
				{"full surrenders", f.fullSurrenders[m], base.fullSurrenders[m], p.PUASurrenders[m]},
				// staying × the combined month-end cash value, as a sum:
				// with none, staying × the base's, writeULColumns' own.
				{"cash value in force", f.CashValueInForce[m], av.staying(m) * f.CashValueEOM[m], 0},
			} {
				want := col.base + col.add
				if c.none {
					if col.add != 0 || col.got != want {
						t.Fatalf("%s month %d: %s %v, writeULColumns %v (increased SA %v)", name, m+1, col.name, col.got, want, col.add)
					}
				} else if !near(col.got, want, 1e-12*math.Max(1, math.Abs(want))) {
					t.Fatalf("%s month %d: %s %v, want %v + %v", name, m+1, col.name, col.got, col.base, col.add)
				}
			}
		}
		if bought == c.none {
			t.Fatalf("%s: increased SA bought %v", name, bought)
		}
	}
}
