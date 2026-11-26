package projection

import (
	"math"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// SPEC_30a: the traditional loop's fixes, each against a figure worked out
// by hand from the inputs (Part 1's is internal/runner's
// TestSurrenderAfterPremium and reserves' TestCashValueAfterPremium).

// Part 2: an accelerated CI claim is share × the policy's death benefit
// that month. A graded term, 250,000 of face at 60% in policy years 1 and 2,
// the whole of it accelerated: each claimant is paid 150,000 then, 250,000
// after.
func TestCIClaimOnTheDeathBenefit(t *testing.T) {
	mp := ModelPoint{ID: "g", IssueAge: 40, Face: 250000, PolicyCount: 100, PremiumMode: Annual, PayYears: 20, ModalPremium: 500,
		Traditional: TraditionalTerms{CoverageYears: 20, Graded: true, GradedPcts: []float64{0.6, 0.6, 1}}}
	r := projectOn(t, basisWithRiders(ropBasis(t), ciRider(t, "0.02", false, false)), ProductTerm, attach(mp, "CI", ptr(1), nil))
	c, rf := r.Flows, r.Flows.Riders
	for m := 0; m < 36; m++ {
		per := 250000.0
		if m < 24 {
			per = 150000
		}
		if rf.CIIncidence[m] <= 0 || !relNear(rf.CIClaims[m], rf.CIIncidence[m]*per, 1e-14) {
			t.Fatalf("month %d: claims %v, want %v claimants × %v", m+1, rf.CIClaims[m], rf.CIIncidence[m], per)
		}
		if c.DeathBenefit[m] != per {
			t.Fatalf("month %d: death benefit %v, want %v", m+1, c.DeathBenefit[m], per)
		}
	}

	// A reduced money-back, 10 years: 50% of the face back at the ends of
	// years 2 and 4, so no death benefit (and no claim) from year 5; half of
	// it in years 3 and 4. Half the death benefit accelerated.
	sb := []assumptions.SurvivalBenefit{{PolicyYear: 2, PctOfFace: 0.5}, {PolicyYear: 4, PctOfFace: 0.5}}
	b := basisWithRiders(withEndowment(endowBasis(t, "liability_assumptions_endowment.yaml"), endowmentBlock(1, sb, true, false)), ciRider(t, "0.02", false, false))
	mb := ModelPoint{ID: "mb", IssueAge: 40, Face: 10000, PolicyCount: 100, PremiumMode: Annual, PayYears: 10, ModalPremium: 900,
		Traditional: TraditionalTerms{CoverageYears: 10}}
	e := projectOn(t, b, ProductEndowment, attach(mb, "CI", ptr(0.5), nil))
	c, rf = e.Flows, e.Flows.Riders
	for m := 0; m < 120; m++ {
		share := 1.0
		switch {
		case m >= 48:
			share = 0
		case m >= 24:
			share = 0.5
		}
		if want := rf.CIIncidence[m] * 0.5 * share * 10000; !relNear(rf.CIClaims[m], want, 1e-14) {
			t.Fatalf("money-back month %d: claims %v, want %v", m+1, rf.CIClaims[m], want)
		}
		if m >= 48 && (rf.CIClaims[m] != 0 || rf.CIIncidence[m] <= 0) {
			t.Fatalf("money-back month %d: claims %v on no death benefit (claimants %v)", m+1, rf.CIClaims[m], rf.CIIncidence[m])
		}
	}
}

// Part 3: the CI residual group is paid (1 − share) of the return of
// premium at expiry, and counted in the expiries in full. A 20-year ROP
// term, half the face accelerated: the base's survivors L and the residual
// group's R at the end of cover are paid (L + R/2) × 10,000.
func TestCIResidualROPAtExpiry(t *testing.T) {
	const share = 0.5
	r := projectOn(t, basisWithRiders(ropBasis(t), ciRider(t, "0.02", true, false)), ProductTerm, attach(ropTerm, "CI", ptr(share), nil))
	c, rf := r.Flows, r.Flows.Riders
	const m = 239
	lives := c.InForce[m] - c.Deaths[m] - c.Lapses[m] - rf.CIIncidence[m]
	res := rf.ResidualInForce[m]*(1-c.QxMonthly[m]) + rf.CIIncidence[m]
	if res <= 0 {
		t.Fatal("test setup: no residual group at expiry")
	}
	if !relNear(c.Expiries[m], lives+res, 1e-12) {
		t.Errorf("expiries %v, want %v + %v", c.Expiries[m], lives, res)
	}
	if want := (lives + (1-share)*res) * 20 * 500; !relNear(c.Maturities[m], want, 1e-12) {
		t.Errorf("return of premium at expiry %v, want %v", c.Maturities[m], want)
	}
}

// Part 5: a CI claimant settles its balance at most its claim; the rest
// goes on as the residual group's balance (written off without a residual
// death benefit), and is settled against what the group is paid. One
// policy, a balance of 1,000, no interest; a claim of 400.
func TestLoanNettingForCIClaimants(t *testing.T) {
	const a, c = 1000.0, 400.0
	run := func(carry bool) *LoanFlows {
		var out LoanFlows
		loanFlowCols.alloc(&out, 3)
		l := &tradLoans{tau: 0.5, charged: []float64{0, 0, 0}, utilisation: assumptions.RepeatingVector{0}, cashValues: []float64{5000, 5000, 5000, 5000},
			startValues: []float64{5000, 5000, 5000, 5000}, out: &out, loan: a}
		// Month 1: the one policy claims and (carry) joins the residual group.
		l.month(0, 0, false, 5000, nil)
		x := tradExits{lives: 1, claimants: 1, death: c, claim: c, carry: carry}
		if carry {
			x.resJoined = 1
		}
		l.monthEnd(0, &x)
		// Month 2: the residual group of one, no deaths.
		l.month(1, 0, false, 5000, nil)
		l.monthEnd(1, &tradExits{carry: carry, resLives: x.resJoined})
		// Month 3: the group's cover ends, each paid 250.
		l.month(2, 0, false, 5000, nil)
		l.monthEnd(2, &tradExits{carry: carry, resLives: x.resJoined, resEnded: x.resJoined, resEnd: 250})
		checkLoanRollForward(t, &out)
		return &out
	}
	o := run(true)
	if o.Netting[0] != c || o.WriteOff[0] != 0 || o.BalanceEOM[0] != a-c {
		t.Errorf("claim: netting %v, write-off %v, balance %v; want %v, 0, %v", o.Netting[0], o.WriteOff[0], o.BalanceEOM[0], c, a-c)
	}
	if o.BalanceBOM[1] != a-c || o.BalanceEOM[1] != a-c {
		t.Errorf("residual group: balance %v to %v, want %v", o.BalanceBOM[1], o.BalanceEOM[1], a-c)
	}
	if o.Netting[2] != 250 || o.WriteOff[2] != a-c-250 || o.BalanceEOM[2] != 0 {
		t.Errorf("end of cover: netting %v, write-off %v, balance %v; want 250, %v, 0", o.Netting[2], o.WriteOff[2], o.BalanceEOM[2], a-c-250)
	}
	o = run(false)
	if o.Netting[0] != c || o.WriteOff[0] != a-c || o.BalanceEOM[0] != 0 || o.Netting[2] != 0 {
		t.Errorf("no residual death benefit: netting %v, write-off %v, balance %v; want %v, %v, 0", o.Netting[0], o.WriteOff[0], o.BalanceEOM[0], c, a-c)
	}

	// In the projection: 1% of the face accelerated against a loan of up
	// to 90% of the cash value, each claim below the balance; the balance
	// rolls forward with the residual group's in it, and less is written
	// off than without a residual death benefit.
	proj := func(residual bool) Result {
		b := basisWithRiders(basisWith(flatTable(t, 0.02)), ciRider(t, "0.02", residual, false))
		b.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
		b.DiscountRate = 0.05
		b = withLoans(b, []float64{0.5}, 0.9, 0.06, nil)
		e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 120})
		if err != nil {
			t.Fatal(err)
		}
		e.SetNonforfeitureBasis(offsetNF{})
		mp := multiPay()
		mp.PolicyCount, mp.DurationMonths = 100, 12
		return projectTrad(t, e, attach(mp, "CI", ptr(0.01), nil))
	}
	with, without := proj(true), proj(false)
	checkLoanRollForward(t, with.Flows.Loans)
	checkLoanRollForward(t, without.Flows.Loans)
	sum := func(x []float64) (s float64) {
		for _, v := range x {
			s += v
		}
		return s
	}
	if l := with.Flows.Loans; with.Flows.Riders.CIClaims[1] <= 0 || l.NewLoans[1] <= 0 || !(sum(l.WriteOff) < sum(without.Flows.Loans.WriteOff)) {
		t.Errorf("claims %v, new loans %v, write-offs %v with a residual death benefit, %v without", with.Flows.Riders.CIClaims[1], l.NewLoans[1],
			sum(l.WriteOff), sum(without.Flows.Loans.WriteOff))
	}
}

// fallingNF is a stand-in nonforfeiture basis whose cash value is 1,000 at
// the valuation date and falls by 10 a month.
type fallingNF struct{}

func (fallingNF) Label() ReserveLabel { return ReserveLabel{Product: "test"} }
func (fallingNF) PolicyValues(mp *ModelPoint, s *NonforfeitureSchedule) error {
	for i := range s.CashValue {
		s.CashValue[i] = 1000 - 10*float64(i)
	}
	return nil
}

// Part 6: under before_premium the overloan test reads the value the lapses
// are paid, the cash value at the start of a premium month: the policy is
// overloaned in the first month whose balance at τ, 555 accrued at 6%, is
// at least 1,000 − 10t (monthly premiums, every month due): month 36, where
// the τ blend, 5 lower, would have made it month 35.
func TestOverloanBeforePremium(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	b.DiscountRate = 0.05
	b.LapseBeforePremium = true
	b = withLoans(b, []float64{0}, 0.9, 0.06, nil)
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 60})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(fallingNF{})
	mp := multiPay()
	mp.PolicyCount, mp.Loans.Balance = 100, 555
	r := projectTrad(t, e, mp)
	want := -1
	for m := 0; m < 60; m++ {
		if 555*math.Pow(1.06, (float64(m)+e.tau)/12) >= 1000-10*float64(m) {
			want = m
			break
		}
	}
	got := -1
	for m, x := range r.Flows.Loans.OverloanLapses {
		if x > 0 {
			got = m
			break
		}
	}
	if want != 35 || got != want || !r.Flows.PremiumDue[want] {
		t.Errorf("overloaned in month %d, want %d (a premium month)", got+1, want+1)
	}
}

// Part 7: at an expiry on an anniversary, the dividend declared is paid in
// cash under the PUA option, and the PUAs it would have bought are not in
// the PUA surrenders: those are the PUAs held at the start of the month at
// their cash value at τ, for the lapses and the policies expiring.
func TestParExpiryDividendInCash(t *testing.T) {
	b := parBasis(t)
	e, err := NewEngine(b, Config{Product: ProductPreneed, HorizonMonths: 600, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	mp := withOption(cell(t, "PAR_PUA_F50_OPEN"), DividendPUA) // no nonforfeiture basis
	mp.Participating.PUAFace = 6000
	mp.Traditional.CoverageToAge = 70
	mp.PayYears = 20
	r := project(t, e, mp)
	c, cv := r.Flows, b.Dividends.PUACashValueRate.Values()[0]
	m := -1
	for i, x := range c.Expiries {
		if x > 0 {
			m = i
		}
	}
	if m < 0 || (r.ModelPoint.DurationMonths+m+1)%12 != 0 || c.Par.Dividends[m] <= 0 {
		t.Fatalf("test setup: expiry in month %d, dividend %v", m+1, c.Par.Dividends[m])
	}
	p := c.Par
	if p.DividendsCash[m] != p.Dividends[m] || p.DividendsToPUA[m] != 0 || p.PUAPurchased[m] != 0 {
		t.Errorf("expiry: cash %v, to PUA %v (bought %v), want the dividend %v in cash", p.DividendsCash[m], p.DividendsToPUA[m], p.PUAPurchased[m], p.Dividends[m])
	}
	age := mp.IssueAge + c.PolicyYear[m] - 1
	r0, _ := cv.Rate(age)
	r1, _ := cv.Rate(age + 1)
	// At τ = 0.5 of the year's last month: half way between 11 months into
	// the year (interpolated, WL E5) and the anniversary.
	want := (c.Lapses[m] + c.Expiries[m]) * p.PUAFace[m] / c.InForce[m] * (0.5*(r0/12+11*r1/12) + 0.5*r1)
	if !relNear(p.PUASurrenders[m], want, 1e-12) {
		t.Errorf("expiry: PUA surrenders %v, want %v", p.PUASurrenders[m], want)
	}
}

// Part 7: the lapse at the horizon pays the premium credit left, credit ×
// the policies lapsing, in cash at the month-end. PAR_PREM_BIG_M60_M holds
// a 4,000 credit and pays 260 a month; a 4-month horizon reaches no
// anniversary, so the credit only falls by the premiums it pays.
func TestParHorizonPaysTheCredit(t *testing.T) {
	mp := cell(t, "PAR_PREM_BIG_M60_M")
	run := func(lapse bool) (Result, *Engine) {
		b := parBasis(t)
		b.LapseAtHorizon = lapse
		e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 4, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		return project(t, e, mp), e
	}
	off, _ := run(false)
	on, e := run(true)
	credit := mp.Participating.PremiumCredit
	for m := 0; m < 4; m++ {
		if (off.ModelPoint.DurationMonths+m+1)%12 == 0 {
			t.Fatal("test setup: an anniversary in the horizon")
		}
		if off.Flows.PremiumDue[m] {
			credit -= math.Min(credit, mp.ModalPremium)
		}
	}
	lives := on.Summary.Horizon.InForce
	if credit <= 0 || lives <= 0 {
		t.Fatalf("test setup: credit %v, in force %v", credit, lives)
	}
	if got := on.Flows.Par.DividendsCash[3] - off.Flows.Par.DividendsCash[3]; !relNear(got, credit*lives, 1e-12) {
		t.Errorf("horizon: cash %v, want the credit %v × %v", got, credit, lives)
	}
	// Paid at the month-end: its PV is v^(n/12) of it.
	if got, want := on.PV.CashDividends-off.PV.CashDividends, credit*lives*e.discEnd; !relNear(got, want, 1e-10) {
		t.Errorf("horizon: PV of cash %v, want %v", got, want)
	}
}

// Part 8: the interest adjustment's base. reserve_table: Reserve(x, y − 1)
// per 1,000, with the net premium only in a year with a premium due (a
// 10-pay at 60: in year 10, not in year 11).
// cash_value: the year in progress at the valuation date adds only the
// premiums not yet paid then (100 of cash value and 10 a month, 5 months
// paid of the year: 100 + 7 × 10).
func TestInterestAdjustmentBase(t *testing.T) {
	res, np := reserveTables(t)
	mp := &ModelPoint{ID: "ia", IssueAge: 60, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 10, ModalPremium: 50}
	ia := &interestAdjusted{a: &assumptions.InterestAdjustment{BaseKind: "reserve_table", Reserve: res, NetPremium: np}, mp: mp}
	v9, _ := res.Per1000(60, 9)
	v10, _ := res.Per1000(60, 10)
	n, _ := np.Rate(60)
	if got, want := ia.faceBase(10, 2000), (v9+n)*2; !relNear(got, want, 1e-14) {
		t.Errorf("year 10: base %v, want (Reserve(60, 9) + NP) × 2 = %v", got, want)
	}
	if got, want := ia.faceBase(11, 2000), v10*2; !relNear(got, want, 1e-14) {
		t.Errorf("year 11: base %v, want Reserve(60, 10) × 2 = %v", got, want)
	}

	cvp := &ModelPoint{ID: "cv", IssueAge: 40, Face: 1000, PolicyCount: 1, PremiumMode: Monthly, PayYears: 20, ModalPremium: 10, DurationMonths: 5, PaidMonths: 5}
	ia = &interestAdjusted{a: &assumptions.InterestAdjustment{BaseKind: "cash_value"}, mp: cvp, dur0: 5, cashValues: []float64{100, 110, 120, 130, 140, 150, 160, 170}}
	if got := ia.faceBase(1, 1000); got != 100+7*10 {
		t.Errorf("year in progress: base %v, want 170", got)
	}
	cvp.PaidMonths = 6 // the valuation month's premium paid too
	if got := ia.faceBase(1, 1000); got != 100+6*10 {
		t.Errorf("year in progress, valuation month paid: base %v, want 160", got)
	}
}

// Part 9: no new loan in a maturity month; and a money-back's return of
// premium on death is the premiums accumulated less the survival benefits
// paid, at least 0.
func TestEndowmentNits(t *testing.T) {
	e := tradLoanEngine(t, 60, []float64{0.2}, 0.06, 0.9)
	mp := multiPay()
	mp.PolicyCount, mp.DurationMonths = 100, 12
	mp.Traditional.MaturityAge, mp.PayYears = 52, 2 // matures at the end of month 12
	r := projectTrad(t, e, mp)
	l := r.Flows.Loans
	if r.Flows.MaturityCount[11] <= 0 || l.NewLoans[10] <= 0 || l.NewLoans[11] != 0 {
		t.Errorf("maturity month: new loans %v (month before %v), matured %v", l.NewLoans[11], l.NewLoans[10], r.Flows.MaturityCount[11])
	}

	sb := []assumptions.SurvivalBenefit{{PolicyYear: 2, PctOfFace: 0.3}, {PolicyYear: 4, PctOfFace: 0.3}}
	b := withEndowment(endowBasis(t, "liability_assumptions_endowment.yaml"), endowmentBlock(1, sb, false, false))
	mb := ModelPoint{ID: "mb", IssueAge: 40, Face: 10000, PolicyCount: 100, PremiumMode: Annual, PayYears: 10, ModalPremium: 1200,
		Traditional: TraditionalTerms{CoverageYears: 10, ROP: true, ROPYears: 10, ROPPaidOn: ROPOnDeath}}
	c := projectOn(t, b, ProductEndowment, mb).Flows
	for m := 0; m < 120; m++ {
		paid := 0.0
		switch {
		case m >= 48:
			paid = 6000
		case m >= 24:
			paid = 3000
		}
		want := math.Max(0, c.ROPAmount[m]-paid)
		if c.DeathBenefit[m] != want {
			t.Fatalf("money-back month %d: death benefit %v, want the return of premium %v less %v", m+1, c.DeathBenefit[m], c.ROPAmount[m], paid)
		}
	}
}
