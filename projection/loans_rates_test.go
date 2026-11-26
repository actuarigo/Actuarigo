package projection

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Loan rates by policy year: one rate in a list is the single key, bit for
// bit, on an account value product and a traditional one.
func TestLoanRatesByPolicyYearOneRate(t *testing.T) {
	b := ulTestBasis(t, 0.002, 0.03)
	mp := ulPoint(36, 20000)
	mp.Loans.Balance = 3000
	single := withLoans(b, []float64{0, 0.05}, 0.9, 0.06, ptr(0.04))
	byYear := withLoans(b, []float64{0, 0.05}, 0.9, 0, nil)
	byYear.PolicyLoans.ChargedByPolicyYear, byYear.PolicyLoans.CreditedByPolicyYear = []float64{0.06}, []float64{0.04}
	a, c := projectUL(t, mp, single, 120), projectUL(t, mp, byYear, 120)
	sameColumns(t, &a.Flows, &c.Flows)
	for i, col := range columnsOf(loanFlowCols, a.Flows.Loans) {
		if !slices.Equal(col, columnsOf(loanFlowCols, c.Flows.Loans)[i]) {
			t.Fatalf("loan column %d differs", i)
		}
	}

	wl := multiPay()
	wl.PolicyCount, wl.DurationMonths, wl.Loans.Balance = 100, 12, 50
	e1 := tradLoanEngine(t, 120, []float64{0, 0.1}, 0.06, 0.9)
	e2 := tradLoanEngine(t, 120, []float64{0, 0.1}, 0, 0.9)
	e2.basis.PolicyLoans.ChargedByPolicyYear = []float64{0.06}
	r1, r2 := projectTrad(t, e1, wl), projectTrad(t, e2, wl)
	sameColumns(t, &r1.Flows, &r2.Flows)
	if !slices.Equal(r1.Flows.Loans.BalanceEOM, r2.Flows.Loans.BalanceEOM) {
		t.Fatal("whole life: balances differ")
	}
}

// A published loan-rate case (a UL illustration), by hand: 6% charged in policy years 1-5 and 1.5% after,
// 1.5% credited on the collateral: the balance rolls forward at its rate of
// each policy year, the collateral is swept up to it at the monthiversary and credited its
// rate to the month-end, and from year 6 (after its first month's sweep)
// the loan's net cost is 0 (the interest charged on the balance is at the
// rate the collateral is credited). The loan step is the contract's, at the
// monthiversary (USL02_1 Phase 2).
func TestLoanRatesPublishedCase(t *testing.T) {
	b := withLoans(ulTestBasis(t, 0, 0), []float64{0}, 0.9, 0, nil)
	b.PolicyLoans.ChargedByPolicyYear = []float64{0.06, 0.06, 0.06, 0.06, 0.06, 0.015}
	b.PolicyLoans.CreditedByPolicyYear = []float64{0.015}
	mp := ulPoint(24, 20000) // policy year 3
	mp.Loans.Balance = 3000
	r := projectUL(t, mp, b, 120)
	f, l := &r.Flows, r.Flows.Loans
	checkLoanRollForward(t, l)
	tau := 0.0 // the contract's loan step at the monthiversary (USL02_1 Phase 2)
	bal, coll := 3000.0, 3000.0
	for m := range 120 {
		lives := f.InForce[m] // no decrements
		py := (24+m)/12 + 1
		ch := 0.015
		if py <= 5 {
			ch = 0.06
		}
		atTau := bal * math.Pow(1+ch, tau/12)
		bal = atTau * math.Pow(1+ch, (1-tau)/12)
		coll = atTau * math.Pow(1.015, (1-tau)/12) // swept up to the balance at τ
		if !near(l.BalanceEOM[m], lives*bal, 1e-9*lives*bal) || !near(l.CollateralValue[m], lives*coll, 1e-9*lives*coll) {
			t.Fatalf("month %d: balance %v, collateral %v; by hand %v, %v", m+1, l.BalanceEOM[m], l.CollateralValue[m], lives*bal, lives*coll)
		}
		charged, credited := l.InterestAccrued[m]/l.BalanceBOM[m], l.CollateralInterest[m]/(l.CollateralValue[m]-l.CollateralInterest[m])
		if py >= 6 && (24+m)%12 != 0 && !near(charged, credited, 1e-12) {
			t.Fatalf("month %d (year %d): charged %v, credited %v: the net cost should be 0", m+1, py, charged, credited)
		}
		if py <= 5 && charged <= credited {
			t.Fatalf("month %d (year %d): charged %v, credited %v", m+1, py, charged, credited)
		}
	}
}

// participating returns b's policy loans as participating loans.
func participating(b *assumptions.Basis) *assumptions.Basis {
	out := *b
	pl := *b.PolicyLoans
	pl.Type, pl.CreditedRate, pl.CreditedByPolicyYear = assumptions.LoanParticipating, assumptions.Varying[float64]{}, nil
	out.PolicyLoans = &pl
	return &out
}

// Identity: with every strategy fixed at r, a participating loan (the
// loaned value stays in the strategies, credited r) is a standard loan
// whose collateral is credited r: the same account value, death benefit,
// cash value and netting, month by month. Its collateral is 0.
func TestParticipatingLoanIsStandardAtTheSameRate(t *testing.T) {
	ul := ulTestBasis(t, 0.002, 0.03)
	mp := ulPoint(30, 9000)
	mp.Loans.Balance = 2000
	mp.FIA = FIATerms{Strategies: []string{"A", "B"}, Values: []float64{4000, 5000}}
	mp.FIA.PremiumAllocation = []float64{0.3, 0.7}
	std := iulFromUL(withLoans(ul, []float64{0, 0.04}, 0.9, 0.06, ptr(0.04)), fixedStrategy("A", 0.04), fixedStrategy("B", 0.04))
	for _, src := range []assumptions.ChargeSource{assumptions.ChargeProRata, assumptions.ChargeFixedFirst} {
		std.IndexedUniversalLife.ChargeSource = src
		a := projectIUL(t, mp, std, 360)
		c := projectIUL(t, mp, participating(std), 360)
		nearCashFlows(t, &a.Flows, &c.Flows, 1e-9)
		la, lc := a.Flows.Loans, c.Flows.Loans
		checkLoanRollForward(t, lc)
		for m := range la.NewLoans {
			for _, x := range [][2]float64{{la.BalanceEOM[m], lc.BalanceEOM[m]}, {la.NewLoans[m], lc.NewLoans[m]}, {la.Netting[m], lc.Netting[m]},
				{la.InterestAccrued[m], lc.InterestAccrued[m]}, {la.OverloanLapses[m], lc.OverloanLapses[m]}} {
				if !near(x[0], x[1], 1e-9*math.Max(1, math.Abs(x[0]))) {
					t.Fatalf("%s: month %d: standard %v, participating %v", src, m+1, x[0], x[1])
				}
			}
			if lc.CollateralValue[m] != 0 || lc.CollateralInterest[m] != 0 {
				t.Fatalf("%s: month %d: a participating loan has no collateral (%v)", src, m+1, lc.CollateralValue[m])
			}
		}
		if lc.NewLoans[12] <= 0 || la.CollateralValue[100] <= 0 {
			t.Fatal("no loans to test")
		}
	}
}

// On an index strategy with a positive credit, the loaned value of a
// participating loan earns the credit, where a standard loan's collateral
// earns its own rate (0 here): at the term end the participating loan's
// account value exceeds the standard loan's by the credit on the loaned
// value (the collateral, swept up to the balance at the monthiversary, the
// contract's loan step: USL02_1 Phase 2), and before it they are the same.
func TestParticipatingLoanEarnsTheIndexCredit(t *testing.T) {
	ul := ulTestBasis(t, 0, 0)
	mp := ulPoint(30, 9000) // the term ends at the end of policy month 35: projection month 6
	mp.Loans.Balance = 2000
	mp.FIA = FIATerms{Strategies: []string{"IDX"}, Values: []float64{9000}}
	std := iulFromUL(withLoans(ul, []float64{0}, 0.9, 0.06, ptr(0.0)), specifiedStrategy("IDX", 12, 0.08))
	a, c := projectIUL(t, mp, std, 7), projectIUL(t, mp, participating(std), 7)
	for m := range 5 {
		if !near(a.Flows.AccountValue[m], c.Flows.AccountValue[m], 1e-9*a.Flows.AccountValue[m]) {
			t.Fatalf("month %d: account values %v and %v before the term end", m+1, a.Flows.AccountValue[m], c.Flows.AccountValue[m])
		}
	}
	lives := a.Flows.InForce[6] // no decrements
	if got, want := (c.Flows.AccountValue[5]-a.Flows.AccountValue[5])/lives, 2000*math.Pow(1.06, 5.0/12)*0.08; !near(got, want, 1e-9) {
		t.Fatalf("at the term end: participating less standard %v per policy, want the credit on the loaned value %v", got, want)
	}
}

// Metamorphic: a participating loan charged the index credit plus 50 bp
// leaves the policy's account value path the no-loan path, column by
// column (nothing moves), so its net account value is the no-loan path less
// a balance accruing at the credit plus 50 bp: 50 bp a year more than the
// loaned value earns.
func TestParticipatingLoanNetCost(t *testing.T) {
	ul := ulTestBasis(t, 0, 0)
	mp := ulPoint(24, 9000)
	mp.FIA = FIATerms{Strategies: []string{"IDX"}, Values: []float64{9000}}
	none := iulFromUL(ul, specifiedStrategy("IDX", 12, 0.07))
	base := projectIUL(t, mp, none, 120)
	mp.Loans.Balance = 2000
	r := projectIUL(t, mp, participating(iulFromUL(withLoans(ul, []float64{0}, 0.9, 0.075, nil), specifiedStrategy("IDX", 12, 0.07))), 120)
	sameColumns(t, &base.Flows, &r.Flows)
	l := r.Flows.Loans
	for m := range 120 {
		lives := r.Flows.InForce[m] // no decrements
		bal := 2000 * math.Pow(1.075, float64(m+1)/12)
		if !near(l.BalanceEOM[m], lives*bal, 1e-9*lives*bal) {
			t.Fatalf("month %d: balance %v, want %v", m+1, l.BalanceEOM[m], lives*bal)
		}
		// Each year the balance outgrows the loaned value credited at 7% by
		// 1.075 / 1.07: 50 bp a year in the credit's terms.
		if (m+1)%12 == 0 {
			loaned := 2000 * math.Pow(1.07, float64(m+1)/12)
			if got, want := bal/loaned, math.Pow(1.075/1.07, float64(m+1)/12); !near(got, want, 1e-12) {
				t.Fatalf("month %d: %v", m+1, got)
			}
		}
	}
}

// Participating loans are for account value products.
func TestParticipatingLoanChecks(t *testing.T) {
	wl := withLoans(basisWith(flatTable(t, 0.001)), []float64{0}, 0.9, 0.06, nil)
	wl.PolicyLoans.Type = assumptions.LoanParticipating
	if err := CheckBasis(ProductWholeLife, wl); err == nil || !strings.Contains(err.Error(), "product whole_life has no account value for the loaned value to stay in: policy_loans.type must be standard") {
		t.Errorf("whole life: %v", err)
	}
	ul := participating(withLoans(ulTestBasis(t, 0, 0), []float64{0}, 0.9, 0.06, ptr(0.04)))
	if err := CheckBasis(ProductUL, ul); err != nil {
		t.Errorf("ul: %v", err)
	}
	mp := ulPoint(48, 2000)
	mp.Loans.Balance = 2500
	if _, err := Project(mp, ul, Config{Product: ProductUL, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "loan_balance 2500 is more than the account value 2000") {
		t.Errorf("loan above the account value: %v", err)
	}
}

// SPEC_30c Part 1, the closed form: a UL with no premium, charges or
// decrements, a 10,000 balance on a 30,000 account value, 6% charged, 4%
// credited on the collateral and 5% declared on the fixed account. Each
// month at the contract's loan step (the monthiversary, τ_c = 0: USL02_1
// Phase 2) the collateral is swept up to the balance,
// shortfall = B × 1.06^(τ_c/12) − C × 1.04^(τ_c/12), out of the fixed
// account, so the collateral at the month-end is the balance ×
// (1.04/1.06)^((1−τ_c)/12) and the fixed account (E − shortfall) ×
// 1.05^((1−τ_c)/12). Nothing is swept in month 1 (the collateral equals the
// balance at the valuation date), 15.94 in month 2, 1,086.25 over 60
// months, the collateral 13,361.03 against a balance of 13,382.26 at month
// 60 (without the sweep it fell behind by 10,000 × (1.06^5 − 1.04^5) =
// 1,215.73).
func TestLoanCollateralSweep(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	u := b.UniversalLife
	src := scenarios.RateSource{Rate: 0.05, Scalar: 1}
	u.Crediting = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 12, Stub: src, Issue: src, Renewal: src})
	u.COIScalar, u.PremiumLoad, u.PolicyFeeMonthly, u.Per1000FaceMonthly = assumptions.Flat(0.0), assumptions.Flat([]float64{}), assumptions.Flat(0.0), assumptions.Flat([]float64{})
	mp := ulPoint(120, 30000)
	mp.ModalPremium, mp.Loans.Balance = 0, 10000
	r := projectUL(t, mp, withLoans(b, []float64{0}, 0.9, 0.06, ptr(0.04)), 60)
	f, l := &r.Flows, r.Flows.Loans
	checkLoanRollForward(t, l)
	tau := 0.0 // the contract's loan step at the monthiversary (USL02_1 Phase 2)
	bal, coll, earning, swept := 10000.0, 10000.0, 20000.0, 0.0
	for m := range 60 {
		lives := f.InForce[m]
		if lives != 10 {
			t.Fatalf("month %d: in force %v, want 10", m+1, lives)
		}
		bTau := bal * math.Pow(1.06, tau/12)
		shortfall := bTau - coll*math.Pow(1.04, tau/12)
		earning = (earning*math.Pow(1.05, tau/12) - shortfall) * math.Pow(1.05, (1-tau)/12)
		coll, bal = bTau*math.Pow(1.04, (1-tau)/12), bTau*math.Pow(1.06, (1-tau)/12)
		swept += shortfall
		if want := []float64{0, 15.94}; m < 2 && math.Round(shortfall*100)/100 != want[m] {
			t.Fatalf("month %d: swept %v, want %v", m+1, shortfall, want[m])
		}
		for _, x := range []struct {
			name      string
			got, want float64
		}{
			{"balance", l.BalanceEOM[m], lives * bal},
			{"collateral", l.CollateralValue[m], l.BalanceEOM[m] * math.Pow(1.04/1.06, (1-tau)/12)},
			{"collateral by hand", l.CollateralValue[m], lives * coll},
			{"fixed account", f.AccountValue[m] - l.CollateralValue[m], lives * earning},
		} {
			if !near(x.got, x.want, 1e-9*math.Abs(x.want)) {
				t.Fatalf("month %d: %s %v, want %v", m+1, x.name, x.got, x.want)
			}
		}
	}
	for _, x := range []struct {
		name      string
		got, want float64
	}{{"swept", swept, 1086.25}, {"collateral", coll, 13361.03}, {"balance", bal, 13382.26}} {
		if math.Round(x.got*100)/100 != x.want {
			t.Errorf("over 60 months: %s %v, want %v", x.name, x.got, x.want)
		}
	}
}
