package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A surrender charge alone never lapses a policy for its loan: in the
// surrender charge period, with the balance above the cash value and below
// the account value, nothing is overloaned. The policies surrendering
// settle the balance against their cash value and the rest is written off;
// deaths settle it in full.
func TestLoanNoOverloanOnSurrenderCharge(t *testing.T) {
	b := withLoans(ulTestBasis(t, 0.002, 0.03), []float64{0}, 0.9, 0.04, ptr(0.04))
	mp := ulPoint(12, 8000) // policy year 2: a charge of 2,000
	mp.Loans.Balance = 7500
	r := projectUL(t, mp, b, 12)
	f, l := &r.Flows, r.Flows.Loans
	checkLoanRollForward(t, l)
	written := 0.0
	for m := range 12 {
		if l.OverloanLapses[m] != 0 || f.InForce[m] <= 0 {
			t.Fatalf("month %d: overloaned %v, in force %v", m+1, l.OverloanLapses[m], f.InForce[m])
		}
		leaving := f.Deaths[m] + f.Lapses[m]
		a := (l.Netting[m] + l.WriteOff[m]) / leaving
		if f.CashValue[m] >= a {
			t.Fatalf("month %d: cash value %v not below the balance %v", m+1, f.CashValue[m], a)
		}
		if want := f.Deaths[m]*a + f.Lapses[m]*f.CashValue[m]; !near(l.Netting[m], want, 1e-9*want) {
			t.Fatalf("month %d: netting %v, want %v", m+1, l.Netting[m], want)
		}
		if want := f.Lapses[m] * (a - f.CashValue[m]); !near(l.WriteOff[m], want, 1e-9*want) {
			t.Fatalf("month %d: write-off %v, want %v", m+1, l.WriteOff[m], want)
		}
		written += l.WriteOff[m]
		// The company receives no more than it pays the policies leaving.
		if l.Netting[m] > f.DeathBenefits[m]+f.Surrenders[m] {
			t.Fatalf("month %d: netting %v above the benefits %v", m+1, l.Netting[m], f.DeathBenefits[m]+f.Surrenders[m])
		}
	}
	if written <= 0 {
		t.Fatal("nothing written off")
	}
}

// A balance that reaches the account value ends the policy while a
// secondary guarantee would hold it at a zero account value (UL E7): every
// policy that does not die that month leaves as an overloan lapse, settling
// the balance, whatever the guarantee's loans setting.
func TestLoanOverloanEndsGuaranteedPolicy(t *testing.T) {
	coi := make([]float64, 121)
	for i := range coi {
		coi[i] = 0.5 + float64(i)/200
	}
	for _, loans := range []assumptions.SGLoans{assumptions.SGLoansSubtract, assumptions.SGLoansVoid, assumptions.SGLoansIgnore} {
		t.Run(string(loans), func(t *testing.T) {
			b := sgBasis(t, 0.002, 0.03, sgShadow("sg", 0.03, 5, coi))
			b.UniversalLife.SecondaryGuarantees[0].Loans = loans
			mp := sgPoint(36, 300)
			r := projectUL(t, mp, withLoans(b, []float64{0.2}, 0.9, 0.12, ptr(0.0)), 360)
			f, l := &r.Flows, r.Flows.Loans
			checkLoanRollForward(t, l)
			m := -1 // the month of the overloan lapse
			for k := range f.InForce {
				if l.OverloanLapses[k] != 0 {
					m = k
					break
				}
			}
			if m < 0 {
				t.Fatal("no overloan lapse")
			}
			if want := f.InForce[m] - f.Deaths[m]; !near(l.OverloanLapses[m], want, 1e-9*want) {
				t.Fatalf("month %d: overloan lapses %v, want every policy that does not die, %v", m+1, l.OverloanLapses[m], want)
			}
			if m+1 < len(f.InForce) && f.InForce[m+1] > InForceEpsilon {
				t.Fatalf("month %d: %v in force after the overloan lapse", m+2, f.InForce[m+1])
			}
		})
	}
}

// ISWL: the increased sum assured's cash value is loanable with the fund's:
// a balance above the fund and below the two together lapses nothing. A
// participating loan, so no sweep moves the fund into a collateral account
// (a standard loan's sweep, charged 20% and credited 0, would empty the
// fund, which then lapses the policy as an exhausted one).
func TestISWLLoanOnIncreasedSA(t *testing.T) {
	b := participating(withLoans(iswlTestBasis(t, 0.002, 0.03, 0.02), []float64{0}, 0.9, 0.2, ptr(0.0)))
	mp := iswlPoint(60, 30000)
	mp.ISWL.IncreasedFace = 50000
	mp.Loans.Balance = 28000
	r := projectISWLTest(t, mp, b, 36)
	f, l := &r.Flows, r.Flows.Loans
	checkLoanRollForward(t, l)
	above := false
	for m := range 36 {
		bal := l.BalanceBOM[m] / f.InForce[m]
		fund := f.ISWL.Fund[max(m-1, 0)] / f.InForce[m]
		inc := f.CashValue[m] - fund // the increased SA's cash value, beside the fund's (no charge after year 3)
		switch {
		case bal > 1.01*fund && bal < 0.99*(fund+inc):
			above = true
			if l.OverloanLapses[m] != 0 {
				t.Fatalf("month %d: overloaned at %v, with the fund %v and the increased SA's cash value %v", m+1, bal, fund, inc)
			}
		case l.OverloanLapses[m] != 0:
			if !above {
				t.Fatalf("month %d: overloaned before the balance passed the fund", m+1)
			}
			return
		}
	}
	if !above {
		t.Fatal("the balance never passed the fund")
	}
}

// A participating policy's accumulations are loanable with its cash value:
// the same balance that overloans the policy without them does not with
// them, and the loans taken are a share of both.
func TestParLoanOnAccumulations(t *testing.T) {
	pb := parBasis(t)
	pb = withLoans(pb, []float64{0.05}, 0.9, 0.08, nil)
	e := parEngine(t, pb)
	mp := withOption(parCells(t)[0], DividendAccumulate)
	mp.Participating.DividendAccumulations = 0
	cash := project(t, e, mp)
	mp.Participating.DividendAccumulations = 5000
	acc := project(t, e, mp)
	checkLoanRollForward(t, cash.Flows.Loans)
	checkLoanRollForward(t, acc.Flows.Loans)
	if acc.Flows.Loans.NewLoans[0] <= cash.Flows.Loans.NewLoans[0] {
		t.Fatalf("new loans %v with accumulations, %v without", acc.Flows.Loans.NewLoans[0], cash.Flows.Loans.NewLoans[0])
	}
}

// An endowment's survival benefit repays the balance, up to the benefit;
// with repay_from_survival_benefits false the balance stays.
func TestEndowmentSurvivalBenefitRepaysLoan(t *testing.T) {
	run := func(repay bool) Result {
		b := basisWith(flatTable(t, 0.01))
		b.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
		b.Endowment = &assumptions.Endowment{MaturityPct: assumptions.Flat(1.0),
			SurvivalBenefits:  assumptions.Flat([]assumptions.SurvivalBenefit{{PolicyYear: 3, PctOfFace: 0.2}}),
			FaceAfterSurvival: "unchanged", DeathBenefit: "face"}
		b = withLoans(b, []float64{0.1}, 0.9, 0.06, nil)
		b.PolicyLoans.RepayFromSurvival = repay
		e, err := NewEngine(b, Config{Product: ProductEndowment, HorizonMonths: 48})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{0.3, 0.6, 0.5, 0.8, 0.9}, Interpolate: true}}); err != nil {
			t.Fatal(err)
		}
		mp := multiPay()
		mp.PolicyCount, mp.DurationMonths, mp.Loans.Balance = 100, 12, 150
		mp.Traditional.CoverageYears, mp.PayYears = 5, 5
		return projectTrad(t, e, mp)
	}
	m := 23 // the end of policy year 3
	on, off := run(true), run(false)
	for _, r := range []Result{on, off} {
		checkLoanRollForward(t, r.Flows.Loans)
	}
	f, l, lo := &on.Flows, on.Flows.Loans, off.Flows.Loans
	sb := f.Endowment.SurvivalBenefits[m]
	stay := f.InForce[m+1]
	if sb <= 0 || stay <= 0 {
		t.Fatalf("no survival benefit in month %d", m+1)
	}
	// Up to then the two runs are the same.
	if !near(l.BalanceBOM[m], lo.BalanceBOM[m], 1e-12*lo.BalanceBOM[m]) {
		t.Fatalf("month %d opens at %v and %v", m+1, l.BalanceBOM[m], lo.BalanceBOM[m])
	}
	// The policies staying repay their balance (at the month-end) out of
	// the survival benefit: the netting rises by it, and the balance falls
	// to 0 or by the benefit.
	balance := lo.BalanceEOM[m] / stay
	repaid := math.Min(balance, sb/stay)
	if got := l.Netting[m] - lo.Netting[m]; !near(got, stay*repaid, 1e-9*stay*repaid) {
		t.Fatalf("repaid %v, want %v", got, stay*repaid)
	}
	if want := lo.BalanceEOM[m] - stay*repaid; !near(l.BalanceEOM[m], want, 1e-9*math.Max(1, want)) {
		t.Fatalf("balance %v, want %v", l.BalanceEOM[m], want)
	}
	// The survival benefit itself is paid gross, as without.
	if !near(sb, off.Flows.Endowment.SurvivalBenefits[m], 1e-12*sb) {
		t.Fatalf("survival benefits %v and %v", sb, off.Flows.Endowment.SurvivalBenefits[m])
	}
}
