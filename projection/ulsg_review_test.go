package projection

// Tests of the secondary guarantee conventions: loans in the tests (the
// loans key), the account value deficit while guaranteed (zero_av_charges:
// deficit) and the shadow account conventions (the premium load split at
// target, negative_balance_rate, coi_on).

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// sgLoanCase is the loans case: ulTestBasis with q = w = 0, τ = 0, a 1,500
// specified premium paid exactly at each anniversary, and loans of 30% a
// year of the cash value from policy year 3 (at most 90% of it), charged
// 6%, the collateral credited 4%.
func sgLoanCase(t *testing.T, loans assumptions.SGLoans, months int) Result {
	t.Helper()
	g := sgSpecified("spec", 1500)
	g.Loans = loans
	b := withLoans(sgBasis(t, 0, 0, g), []float64{0, 0, 0.3}, 0.9, 0.06, ptr(0.04))
	tau := 0.0
	r, err := Project(sgPoint(0, 1500), b, Config{Product: ProductUL, HorizonMonths: months, CashFlowTiming: &tau})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// failing lists the months (from 0) a guarantee's test fails.
func failing(g *SGGuaranteeFlows) []int {
	var out []int
	for m, x := range g.Pass {
		if x != 1 {
			out = append(out, m)
		}
	}
	return out
}

// Item 1: loans in the guarantee tests. ignore passes every month; subtract
// tests the premiums paid less the loan balance at τ, failing first in the
// 32nd month (index 31: 4,500 paid less 585.59 of debt is below the 4,000
// due) and for good from the 39th (the 37th and 38th pass on the
// anniversary's premium); void is lost for good the first month a loan is
// outstanding, the 25th (index 24, policy year 3).
func TestSGLoansInTests(t *testing.T) {
	const months = 180
	ign := sgGuarantee(sgLoanCase(t, assumptions.SGLoansIgnore, months).Flows.SG, "spec")
	if f := failing(ign); len(f) != 0 {
		t.Fatalf("ignore fails in months %v", f)
	}

	r := sgLoanCase(t, assumptions.SGLoansSubtract, months)
	sub := sgGuarantee(r.Flows.SG, "spec")
	f := failing(sub)
	if len(f) == 0 || f[0] != 31 || sub.Pass[144] != 0 || len(f) != 147 {
		t.Fatalf("subtract: fails in %d months from %v", len(f), f[:min(len(f), 10)])
	}
	for m := 38; m < months; m++ {
		if sub.Pass[m] != 0 {
			t.Fatalf("subtract passes in month %d", m)
		}
	}
	// The debt the test saw is the balance at τ: (τ = 0) the balance at the
	// start of the month plus the month's new loan, per policy.
	l, in := r.Flows.Loans, r.Flows.InForce
	for m := range sub.Debt {
		if want := (l.BalanceBOM[m] + l.NewLoans[m]) / in[m]; !near(sub.Debt[m], want, 1e-9*math.Max(1, want)) {
			t.Fatalf("month %d: debt %v, balance at τ %v", m, sub.Debt[m], want)
		}
		pass := sub.PremiumsPaid[m]-sub.Debt[m] >= sub.MinimumDue[m]-1e-9*math.Max(1, sub.MinimumDue[m])
		if (sub.Pass[m] == 1) != pass {
			t.Fatalf("month %d: pass %v, paid %v less debt %v against due %v", m, sub.Pass[m], sub.PremiumsPaid[m], sub.Debt[m], sub.MinimumDue[m])
		}
	}
	if sub.Debt[23] != 0 || sub.Debt[24] <= 0 {
		t.Fatalf("debt %v in month 23, %v in month 24", sub.Debt[23], sub.Debt[24])
	}

	void := sgGuarantee(sgLoanCase(t, assumptions.SGLoansVoid, months).Flows.SG, "spec")
	if f := failing(void); len(f) != months-24 || f[0] != 24 {
		t.Fatalf("void fails in %d months from %v", len(f), f[:min(len(f), 5)])
	}
}

// Item 1, shadow account: with subtract the test is the shadow account less
// the loan balance at τ at or above 0.
func TestSGLoansShadowSubtract(t *testing.T) {
	sh := sgShadow("sh", 0.04, 95, make([]float64, 121))
	sh.Loans = assumptions.SGLoansSubtract
	b := withLoans(sgBasis(t, 0, 0, sh), []float64{0, 0.2}, 0.9, 0.06, ptr(0.04))
	r := projectUL(t, sgPoint(0, 1200), b, 120)
	g := sgGuarantee(r.Flows.SG, "sh")
	saw := 0
	for m := range g.Pass {
		pass := g.ShadowAtTiming[m]-g.Debt[m] >= 0
		if (g.Pass[m] == 1) != pass {
			t.Fatalf("month %d: pass %v, shadow %v less debt %v", m, g.Pass[m], g.ShadowAtTiming[m], g.Debt[m])
		}
		if g.ShadowAtTiming[m] >= 0 && !pass {
			saw++
		}
	}
	if saw == 0 {
		t.Fatal("the debt never failed a test the shadow account alone passes: the test proves nothing")
	}
}

// deficitBasis is a basis that holds its policies at a zero account value:
// a specified premium of 0 (always passing) for life, or to policy year
// toYear, with no COI and no credited interest, so the charges are the flat
// policy fee (and year 1's charge per 1,000).
func deficitBasis(t *testing.T, mode assumptions.SGZeroAVCharges, rate float64, toYear int) *assumptions.Basis {
	t.Helper()
	g := sgSpecified("spec", 0)
	if toYear > 0 {
		g.Lifetime, g.ToPolicyYear = false, toYear
	}
	b := sgBasis(t, 0, 0, g)
	u := b.UniversalLife
	zero := scenarios.RateSource{Rate: 0, Scalar: 1}
	u.Crediting = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 12, Stub: zero, Issue: zero, Renewal: zero})
	u.COIScalar = assumptions.Flat(0.0)
	u.ZeroAVCharges, u.DeficitInterestRate = mode, assumptions.Flat(rate)
	return b
}

// deficitPoint pays 600 in year 1, nothing in years 2 to 10 (the account
// value runs out in year 4, and a guarantee holds it at 0 to the end of
// year 10) and 600 a year from year 11.
func deficitPoint() ModelPoint {
	mp := sgPoint(0, 0)
	mp.AccountValue.Value = 0
	mp.Premium = &PremiumPattern{AnnualAmount: func(py int) float64 {
		if py == 1 || py >= 11 {
			return 600
		}
		return 0
	}}
	return mp
}

// Item 2, identity: with no uncovered charges, deficit and waive project
// the same.
func TestSGDeficitSameWithoutUncoveredCharges(t *testing.T) {
	mp := sgPoint(0, 3000)
	w := projectUL(t, mp, deficitBasis(t, assumptions.SGWaive, 0, 0), 240)
	d := projectUL(t, mp, deficitBasis(t, assumptions.SGDeficit, 0.05, 0), 240)
	nearCashFlows(t, &w.Flows, &d.Flows, 0)
	for m, x := range d.Flows.SG.GuaranteeDeficit {
		if x != 0 || d.Flows.SG.GuaranteedZeroAV[m] != 0 {
			t.Fatalf("month %d: deficit %v, held %v", m, x, d.Flows.SG.GuaranteedZeroAV[m])
		}
	}
}

// Item 2, the constructed case (a contract held at a zero account value in
// years 4 to 10 and paying again from year 11, as a carrier that keeps a
// "loan-like" deficit rather than waiving the charges):
//   - at 0% the deficit at the end of year 10 is the charges waived, and at
//     5% their roll-up;
//   - from year 11 the account value is the waive mode's less what has been
//     repaid of the deficit (no COI, no interest, flat fees), and the
//     deficit falls by the same amount until repaid;
//   - the cash value is max(0, AV − surrender charge − D).
func TestSGDeficitConstructedCase(t *testing.T) {
	mp := deficitPoint()
	w := projectUL(t, mp, deficitBasis(t, assumptions.SGWaive, 0, 0), 240)
	d := projectUL(t, mp, deficitBasis(t, assumptions.SGDeficit, 0, 0), 240)
	lives := mp.PolicyCount
	waived, held := 0.0, 0
	for m := 0; m < 120; m++ {
		waived += w.Flows.SG.GuaranteeCost[m] / lives
		if w.Flows.SG.GuaranteedZeroAV[m] > 0 {
			held++
		}
	}
	if held < 70 || w.Flows.SG.GuaranteedZeroAV[35] != 0 {
		t.Fatalf("test setup: held at 0 in %d months of years 1 to 10 (want years 4 to 10)", held)
	}
	sg := d.Flows.SG
	if d0 := sg.Deficit[119]; !near(d0, waived, 1e-9*waived) || !near(sg.GuaranteeDeficit[119], lives*d0, 1e-9*waived) {
		t.Fatalf("deficit at 0%%: %v, the charges waived %v", d0, waived)
	}
	repaid := 0.0
	for m := 120; m < 240; m++ {
		repaid += sg.DeficitRepaid[m] / lives
		// What has been repaid net of the charges added since (the account
		// value covered those in waive mode).
		want := w.Flows.AccountValue[m] - lives*(waived-sg.Deficit[m])
		if !near(d.Flows.AccountValue[m], want, 1e-9*math.Max(1, math.Abs(want))) {
			t.Fatalf("month %d: account value %v, waive's less the deficit repaid %v", m, d.Flows.AccountValue[m], want)
		}
	}
	if sg.DeficitRepaid[120] <= 0 || sg.Deficit[239] != 0 || repaid < waived {
		t.Fatalf("repaid %v of %v; deficit at the end %v", repaid, waived, sg.Deficit[239])
	}
	// The cash value: no surrender charge after year 3 here, so max(0, AV −
	// D), at τ (no interest: the month-end value).
	for m := 36; m < 240; m++ {
		av := d.Flows.AccountValue[m] / lives
		if want := math.Max(av-sg.Deficit[m], 0); !near(d.Flows.CashValue[m], want, 1e-9*math.Max(1, want)) {
			t.Fatalf("month %d: cash value %v, max(0, AV %v − D %v)", m, d.Flows.CashValue[m], av, sg.Deficit[m])
		}
	}

	// At 5%: the roll-up of the charges, each from the monthiversary of its
	// month (the contract's steps, USL02_1 Phase 2), the month-end a whole
	// month after the last.
	d5 := projectUL(t, mp, deficitBasis(t, assumptions.SGDeficit, 0.05, 0), 240).Flows.SG
	want := 0.0
	for m := 0; m < 120; m++ {
		want += w.Flows.SG.GuaranteeCost[m] / lives * math.Pow(1.05, float64(119-m)/12)
	}
	if !near(d5.Deficit[119], want, 1e-9*want) || !near(d5.GuaranteeDeficit[119], lives*want*math.Pow(1.05, 1.0/12), 1e-9*want*lives) {
		t.Fatalf("deficit at 5%%: %v (month-end %v), the roll-up %v", d5.Deficit[119], d5.GuaranteeDeficit[119], want)
	}
}

// Item 2: when the last guarantee ends with a deficit, an account value of
// at least the deficit pays it off at τ and the policy continues; a smaller
// one lapses with nothing paid. Neither is a guarantee lapse (B2): the
// guarantee ended, it did not fail.
func TestSGDeficitWhenGuaranteeEnds(t *testing.T) {
	b := deficitBasis(t, assumptions.SGDeficit, 0, 5) // ends at month 60
	for _, c := range []struct {
		av, deficit float64
		pays        bool
	}{{50000, 5000, true}, {1000, 5000, false}} {
		mp := sgPoint(48, 0)
		mp.AccountValue.Value = c.av
		mp.UniversalLife.SGDeficit = ptr(c.deficit)
		r := projectUL(t, mp, b, 36)
		f, sg := r.Flows, r.Flows.SG
		const end = 12 // policy month 60
		if sg.Deficit[end-1] != c.deficit || sg.GuaranteeLapses[end] != 0 {
			t.Fatalf("av %v: deficit before the end %v, guarantee lapses %v", c.av, sg.Deficit[end-1], sg.GuaranteeLapses[end])
		}
		if c.pays {
			before := f.AccountValue[end-1] / f.InForce[end]
			if sg.Deficit[end] != 0 || !near(sg.DeficitRepaid[end], f.InForce[end]*c.deficit, 1e-9) || f.InForce[end+1] != f.InForce[end] ||
				!near(f.AccountValue[end]/f.InForce[end+1], before-c.deficit-10, 1e-9) {
				t.Fatalf("paid off: deficit %v, repaid %v, in force %v → %v, AV %v → %v", sg.Deficit[end], sg.DeficitRepaid[end],
					f.InForce[end], f.InForce[end+1], before, f.AccountValue[end]/f.InForce[end+1])
			}
			continue
		}
		if f.InForce[end+1] != 0 || f.Lapses[end] != f.InForce[end] || f.Surrenders[end] != 0 {
			t.Fatalf("not paid off: in force %v after, lapses %v of %v, paid %v", f.InForce[end+1], f.Lapses[end], f.InForce[end], f.Surrenders[end])
		}
	}
	// sg_deficit belongs to a line with zero_av_charges: deficit.
	mp := sgPoint(48, 0)
	mp.UniversalLife.SGDeficit = ptr(10)
	if _, err := Project(mp, deficitBasis(t, assumptions.SGWaive, 0, 0), Config{Product: ProductUL, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "sg_deficit") {
		t.Fatalf("error %v", err)
	}
}

// The audit's design: a record whose guarantees were lost (sg_status lost)
// or ended (at policy month 48) before the projection start settles its
// sg_deficit in month 0 by the pay-off rule. Hand figures.
func TestAuditDeficitLostBeforeStart(t *testing.T) {
	for _, c := range []struct {
		name   string
		toYear int
		lost   bool
	}{{"ended", 4, false}, {"lost", 0, true}} {
		b := deficitBasis(t, assumptions.SGDeficit, 0, c.toYear)
		for _, av := range []float64{50000, 1000} {
			mp := sgPoint(60, 0)
			mp.AccountValue.Value = av
			mp.UniversalLife.SGDeficit = ptr(5000)
			if c.lost {
				mp.UniversalLife.SGStatus = SGLost
			}
			r := projectUL(t, mp, b, 36)
			f, sg := r.Flows, r.Flows.SG
			if av == 50000 {
				if sg.DeficitRepaid[0] != 50000 || sg.Deficit[0] != 0 || sg.GuaranteeDeficit[0] != 0 || f.InForce[1] != 10 ||
					!near(f.AccountValue[0]/10, 44990, 1e-9) || f.Lapses[0] != 0 || sg.GuaranteeLapses[0] != 0 {
					t.Fatalf("%s, AV %v: repaid %v, deficit %v (%v), in force %v, AV %v, lapses %v, guarantee lapses %v", c.name, av,
						sg.DeficitRepaid[0], sg.Deficit[0], sg.GuaranteeDeficit[0], f.InForce[1], f.AccountValue[0]/10, f.Lapses[0], sg.GuaranteeLapses[0])
				}
				continue
			}
			if f.Lapses[0] != 10 || f.Surrenders[0] != 0 || f.InForce[1] != 0 {
				t.Fatalf("%s, AV %v: lapses %v, paid %v, in force %v", c.name, av, f.Lapses[0], f.Surrenders[0], f.InForce[1])
			}
		}
	}
}

// A guarantee to an age at or below the issue age has ended before the
// projection: it never passes, and does not count as a lifetime guarantee.
func TestSGToAgeBelowIssueAge(t *testing.T) {
	g := sgSpecified("spec", 0) // always passes while it lasts
	g.Lifetime, g.ToAge = false, 40
	b := sgBasis(t, 0, 0, g)
	mp := sgPoint(0, 0) // issue age 45
	r := projectUL(t, mp, b, 120)
	plain := projectUL(t, mp, ulTestBasis(t, 0, 0), 120)
	for m, x := range sgGuarantee(r.Flows.SG, "spec").Pass {
		if x != 0 || r.Flows.InForce[m] != plain.Flows.InForce[m] {
			t.Fatalf("month %d: pass %v, in force %v (without the guarantee %v)", m, x, r.Flows.InForce[m], plain.Flows.InForce[m])
		}
	}
}

// Item 3: the shadow premium load split at the record's target premium, as
// commissions are: 30% up to target, 5% on the excess, in the first month
// (an annual premium of 1,200 on a target of 1,000), and the split rebuilt
// for a policy mid-year (monthly premiums: 1,000 a year up to target).
func TestSGShadowLoadSplit(t *testing.T) {
	sh := sgShadow("sh", 0.04, 0, make([]float64, 121))
	sh.HasLoadSplit = true
	sh.PremiumLoadUpToTarget, sh.PremiumLoadExcess = assumptions.Flat([]float64{0.3}), assumptions.Flat([]float64{0.05})
	b := sgBasis(t, 0, 0, sh)
	r := projectUL(t, sgPoint(0, 1200), b, 24)
	g := sgGuarantee(r.Flows.SG, "sh")
	if want := r.Flows.InForce[0] * (1000*0.3 + 200*0.05); !near(g.ShadowFees[0], want, 1e-9) {
		t.Fatalf("month 0 fees %v, want %v", g.ShadowFees[0], want)
	}
	mp := sgPoint(0, 100)
	mp.PremiumMode = Monthly
	from := projectUL(t, mp, b, 24).Flows.SG
	mp.DurationMonths = 6
	at := projectUL(t, mp, b, 12).Flows.SG
	a, z := sgGuarantee(from, "sh"), sgGuarantee(at, "sh")
	for m := 0; m < 12; m++ {
		if !near(z.ShadowFees[m], a.ShadowFees[m+6], 1e-9) || !near(z.ShadowAtTiming[m], a.ShadowAtTiming[m+6], 1e-9*math.Abs(a.ShadowAtTiming[m+6])) {
			t.Fatalf("month %d mid-year: fees %v, from issue %v", m, z.ShadowFees[m], a.ShadowFees[m+6])
		}
	}
	// Policy month 9: the tenth 100, the year's 1,000th: up to target.
	// Month 10: excess.
	if !near(a.ShadowFees[9], 10*30, 1e-9) || !near(a.ShadowFees[10], 10*5, 1e-9) {
		t.Fatalf("fees in months 9 and 10: %v, %v", a.ShadowFees[9], a.ShadowFees[10])
	}
	// No target premium: all 1,200 per policy is charged at the 5% excess rate.
	mp = sgPoint(0, 1200)
	mp.UniversalLife.TargetPremium = 0
	r = projectUL(t, mp, b, 12)
	g = sgGuarantee(r.Flows.SG, "sh")
	if want := mp.PolicyCount * 1200 * .05; !near(g.ShadowFees[0], want, 1e-9) {
		t.Fatalf("shadow fees with blank target %v, want %v", g.ShadowFees[0], want)
	}
}

// Item 3: negative_balance_rate. A shadow account charged more than it
// takes goes negative and grows at 8% then; at or above 0 at its own 4%.
// By hand from the values at the contract's step, the monthiversary
// (USL02_1 Phase 2): a whole month's growth to the month-end, none from the
// month-end to the next month's step.
func TestSGShadowNegativeRate(t *testing.T) {
	sh := sgShadow("sh", 0.04, 120, make([]float64, 121))
	sh.HasNegativeBalanceRate, sh.NegativeBalanceRate = true, 0.08
	b := sgBasis(t, 0, 0, sh)
	mp := sgPoint(0, 1200)
	r := projectUL(t, mp, b, 60)
	g := sgGuarantee(r.Flows.SG, "sh")
	neg := 0
	for m := 0; m < 59; m++ {
		s := g.ShadowAtTiming[m]
		rate := 0.04
		if s < 0 {
			rate, neg = 0.08, neg+1
		}
		want := s * math.Pow(1+rate, 1.0/12)
		if got := g.Shadow[m] / r.Flows.InForce[m+1]; !near(got, want, 1e-9*math.Max(1, math.Abs(want))) {
			t.Fatalf("month %d: month-end %v, at τ %v grown at %v: %v", m, got, s, rate, want)
		}
		// And the next month's step, from the month-end value.
		start := g.Shadow[m] / r.Flows.InForce[m+1]
		prem := 0.0
		if (m+1)%12 == 0 {
			prem = 1200
		}
		if want := start + prem - 120; !near(g.ShadowAtTiming[m+1], want, 1e-9*math.Max(1, math.Abs(want))) {
			t.Fatalf("month %d: at τ %v, want %v", m+1, g.ShadowAtTiming[m+1], want)
		}
	}
	if neg == 0 || neg == 59 {
		t.Fatalf("negative in %d months: want some", neg)
	}
}

// Item 3: coi_on. A negative shadow account pays COI on DB × v, never on
// DB × v − S (more than the face), with either value of coi_on (B2: its
// deficit grows at its own rate, not at the COI rate).
func TestSGShadowCOIOn(t *testing.T) {
	coi := make([]float64, 121)
	for i := range coi {
		coi[i] = 6
	}
	for _, floored := range []bool{false, true} {
		sh := sgShadow("sh", 0.04, 80, coi)
		if floored {
			sh.COIOn = assumptions.SGCOIOnShadowFloored
		}
		b := sgBasis(t, 0, 0, sh)
		r := projectUL(t, sgPoint(0, 600), b, 36)
		g := sgGuarantee(r.Flows.SG, "sh")
		checked := 0
		for m := 1; m < 36; m++ {
			s := g.Shadow[m-1] / r.Flows.InForce[m]
			if s >= 0 {
				continue
			}
			checked++
			if want := r.Flows.InForce[m] * 100000 * 6 / 1000 / 12; !near(g.ShadowCOI[m], want, 1e-9*want) {
				t.Fatalf("floored %v, month %d: COI %v, want %v on S = %v", floored, m, g.ShadowCOI[m], want, s)
			}
		}
		if checked == 0 {
			t.Fatal("the shadow account never went negative")
		}
	}
}

// Item 3: every key applies in the rebuild, so a policy at duration 30 opens
// at the value projected from issue.
func TestSGShadowConventionsRebuilt(t *testing.T) {
	coi := make([]float64, 121)
	for i := range coi {
		coi[i] = 1 + float64(i)/20
	}
	sh := sgShadow("sh", 0.03, 40, coi)
	sh.HasLoadSplit = true
	sh.PremiumLoadUpToTarget, sh.PremiumLoadExcess = assumptions.Flat([]float64{0.4, 0.1}), assumptions.Flat([]float64{0.02})
	sh.HasNegativeBalanceRate, sh.NegativeBalanceRate = true, 0.09
	sh.COIOn = assumptions.SGCOIOnShadowFloored
	b := sgBasis(t, 0, 0, sh)
	mp := sgPoint(0, 90)
	mp.PremiumMode = Monthly
	from := sgGuarantee(projectUL(t, mp, b, 48).Flows.SG, "sh")
	mp.DurationMonths = 30
	at := sgGuarantee(projectUL(t, mp, b, 12).Flows.SG, "sh")
	neg := false
	for m := 0; m < 30; m++ {
		neg = neg || from.ShadowAtTiming[m] < 0
	}
	if !neg {
		t.Fatal("test setup: the shadow account never went negative before month 30")
	}
	if !near(at.ShadowAtTiming[0], from.ShadowAtTiming[30], 1e-9*math.Abs(from.ShadowAtTiming[30])) {
		t.Fatalf("rebuilt %v, projected %v", at.ShadowAtTiming[0], from.ShadowAtTiming[30])
	}
}

// TestULSGPublishedExamples checks the engine against published secondary
// guarantee conventions (τ = 0, as illustrations are):
//
//   - a published no-lapse guarantee UL, as the review (ulsg_review_fixes.md) describes
//     it: a running No Lapse Credit, premiums less the monthly minimum,
//     accumulated at 4% a year with the monthly factor 1.00327374
//     (1.04^(1/12) to 8 places). The engine's cumulative_premium test at
//     interest_rate 0.04 is that roll as premiums paid less minimum due; it
//     must agree to 1e-4 and pass and fail in the same months. The filing's
//     text was not checked here; its different rates ahead and behind are
//     not modeled.
//   - The constructed cases of the review, each named for the contract
//     design it represents.
//
// The AAA Life Reserves Work Group's April 2006 report to LHATF (UL with
// secondary guarantees, Exhibit 1 shadow fund) is not reproduced here: its
// product inputs are not in the repository, and could not be retrieved
// where these tests were written.
func TestULSGPublishedExamples(t *testing.T) {
	t.Run("published No Lapse Credit at 4%", func(t *testing.T) {
		const minimum, factor = 1200.0, 1.00327374
		b := sgBasis(t, 0, 0, sgCumulative("nlc", minimum, 0.04))
		mp := sgPoint(0, 0)
		prem := func(py int) float64 { // underfunds in years 2 to 4, then catches up
			switch {
			case py == 1:
				return 1500
			case py <= 4:
				return 600
			}
			return 2400
		}
		mp.Premium = &PremiumPattern{AnnualAmount: prem}
		tau := 0.0
		r, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: 240, CashFlowTiming: &tau})
		if err != nil {
			t.Fatal(err)
		}
		g := sgGuarantee(r.Flows.SG, "nlc")
		nlc, fails := 0.0, 0
		for m := range g.Pass {
			p := 0.0
			if m%12 == 0 {
				p = prem(m/12 + 1)
			}
			nlc = nlc*factor + p - minimum/12
			if got := g.PremiumsPaid[m] - g.MinimumDue[m]; math.Abs(got-nlc) > 1e-4*math.Max(1, g.PremiumsPaid[m]) {
				t.Fatalf("month %d: paid − due %v, No Lapse Credit %v", m, got, nlc)
			}
			if (g.Pass[m] == 1) != (nlc >= 0) {
				t.Fatalf("month %d: pass %v, No Lapse Credit %v", m, g.Pass[m], nlc)
			}
			if nlc < 0 {
				fails++
			}
		}
		if fails == 0 || fails == len(g.Pass) {
			t.Fatalf("the credit is negative in %d months: want some", fails)
		}
	})
	for _, c := range []struct {
		name string
		test func(*testing.T)
	}{
		{"loans netted from the tests (subtract), voiding the guarantee (void), or ignored", TestSGLoansInTests},
		{"a shadow account test net of policy debt", TestSGLoansShadowSubtract},
		{"charges carried in a deficit while held at zero AV, repaid from later premiums", TestSGDeficitConstructedCase},
		{"a deficit paid off, or the policy lapsing, when the guarantee ends", TestSGDeficitWhenGuaranteeEnds},
		{"a shadow fund premium load split at target", TestSGShadowLoadSplit},
		{"a negative shadow fund charged interest at its own rate", TestSGShadowNegativeRate},
		{"shadow COI on the floored shadow value", TestSGShadowCOIOn},
	} {
		t.Run(c.name, c.test)
	}
}
