package projection

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// withLoans returns b with a policy_loans block: utilization u by policy
// year, the maximum, charged and collateral credited rates.
func withLoans(b *assumptions.Basis, u []float64, max, charged float64, credited *float64) *assumptions.Basis {
	out := *b
	var cr assumptions.Varying[float64]
	if credited != nil {
		cr = assumptions.Flat(*credited)
	}
	out.PolicyLoans = &assumptions.PolicyLoans{Utilization: assumptions.Flat(u), MaxLoanPct: assumptions.Flat(max),
		ChargedRate: assumptions.Flat(scenarios.RateSource{Rate: charged, Scalar: 1}), CreditedRate: cr,
		LoanBasis: assumptions.LoanBasisCashValue, OverloanLapse: true, RepayFromSurvival: true, Scenario: 1}
	return &out
}

// nearCashFlows compares every float column of two projections to a
// relative tolerance, skipping the named ones.
func nearCashFlows(t *testing.T, a, b *CashFlows, tol float64, skip ...string) {
	t.Helper()
	va, vb := reflect.ValueOf(a).Elem(), reflect.ValueOf(b).Elem()
	for i := range va.NumField() {
		f := va.Type().Field(i)
		if !f.IsExported() || f.Type != reflect.TypeOf([]float64(nil)) || strings.Contains(" "+strings.Join(skip, " ")+" ", " "+f.Name+" ") {
			continue
		}
		x, y := va.Field(i).Interface().([]float64), vb.Field(i).Interface().([]float64)
		for m := range x {
			if !near(x[m], y[m], tol*math.Max(1, math.Abs(x[m]))) {
				t.Fatalf("%s month %d: %v vs %v", f.Name, m+1, x[m], y[m])
			}
		}
	}
}

// checkLoanRollForward checks the balance roll-forward of a projection's
// loan columns, month by month, that each month starts where the last
// ended, and that no write-off is negative.
func checkLoanRollForward(t *testing.T, l *LoanFlows) {
	t.Helper()
	for m := range l.NewLoans {
		if l.WriteOff[m] < 0 {
			t.Fatalf("month %d: write-off %v", m+1, l.WriteOff[m])
		}
		want := l.BalanceBOM[m] + l.NewLoans[m] + l.InterestAccrued[m] - l.Netting[m] - l.WriteOff[m] - l.PaidUpConversion[m]
		if !near(l.BalanceEOM[m], want, 1e-7*math.Max(1, want)) {
			t.Fatalf("month %d: balance %v, roll-forward %v", m+1, l.BalanceEOM[m], want)
		}
		if m > 0 && !near(l.BalanceBOM[m], l.BalanceEOM[m-1], 1e-9*math.Max(1, l.BalanceBOM[m])) {
			t.Fatalf("month %d starts at %v, month %d ended at %v", m+1, l.BalanceBOM[m], m, l.BalanceEOM[m-1])
		}
	}
}

// Identity 1 (account value products): with no utilization and no opening
// balance, a line with loans projects as one without, column by column,
// and its loan columns are all 0.
func TestULLoansZeroIsNoLoans(t *testing.T) {
	b := ulTestBasis(t, 0.002, 0.03)
	mp := ulPoint(30, 9000)
	base := projectUL(t, mp, b, 360)
	r := projectUL(t, mp, withLoans(b, []float64{0}, 0.9, 0.06, ptr(0.03)), 360)
	sameColumns(t, &base.Flows, &r.Flows)
	if r.Flows.Loans == nil || base.Flows.Loans != nil {
		t.Fatal("loan columns only on a line with loans")
	}
	for _, col := range columnsOf(loanFlowCols, r.Flows.Loans) {
		for _, x := range col {
			if x != 0 {
				t.Fatal("loan flows with no loans")
			}
		}
	}
}

// A collateral account credited at the fixed account's rate leaves the
// policy's account value, death benefit, cash value and every gross column
// as they are without loans: the loan only moves value between two
// accounts earning the same, and the deductions come from the rest. The
// balance rolls forward, the netting is the balance accrued to cash flow
// timing for the policies leaving, and the collateral is swept up to the
// balance at the monthiversary (the new loans and the interest charged
// beyond its own), then grown at its rate to the month-end.
func TestULLoansGross(t *testing.T) {
	b := ulTestBasis(t, 0.002, 0.03)
	mp := ulPoint(36, 20000)
	base := projectUL(t, mp, b, 120)
	mp.Loans.Balance = 3000
	lb := withLoans(b, []float64{0, 0, 0, 0, 0.05}, 0.9, 0.06, ptr(0.04))
	r := projectUL(t, mp, lb, 120)
	f, l := &r.Flows, r.Flows.Loans
	nearCashFlows(t, &base.Flows, f, 1e-9)
	checkLoanRollForward(t, l)
	if l.BalanceBOM[0] != 10*3000 || l.OpeningBalance != 30000 {
		t.Fatalf("opening balance %v, %v", l.BalanceBOM[0], l.OpeningBalance)
	}
	if l.NewLoans[11] != 0 || l.NewLoans[12] <= 0 {
		t.Fatalf("new loans from policy year 5 (month 13): %v, %v", l.NewLoans[11], l.NewLoans[12])
	}
	tau := 0.0     // the contract's loan step at the monthiversary (USL02_1 Phase 2)
	coll := 3000.0 // the collateral per policy
	bal := 3000.0
	for m := 0; m < 120; m++ {
		lives := f.InForce[m]
		stay := lives - f.Deaths[m] - f.Lapses[m] - f.Expiries[m]
		atTau := bal*math.Pow(1.06, tau/12) + l.NewLoans[m]/lives
		if want := (lives - stay) * atTau * math.Pow(1.06, (DefaultCashFlowTiming-tau)/12); !near(l.Netting[m], want, 1e-9*math.Max(1, want)) {
			t.Fatalf("month %d: netting %v, want %v", m+1, l.Netting[m], want)
		}
		bal = atTau * math.Pow(1.06, (1-tau)/12)
		coll = atTau * math.Pow(1.04, (1-tau)/12)
		if !near(l.BalanceEOM[m], stay*bal, 1e-8*l.BalanceEOM[m]) || !near(l.CollateralValue[m], stay*coll, 1e-8*l.CollateralValue[m]) {
			t.Fatalf("month %d: balance %v collateral %v, want %v %v", m+1, l.BalanceEOM[m], l.CollateralValue[m], stay*bal, stay*coll)
		}
		// The new loan is utilization/12 × the cash value at the loan step
		// (the cash value at τ, f.CashValue, brought back to the
		// monthiversary at the credited rate: no surrender charge is left),
		// keeping the balance at most 90% of it.
		if py := (36+m)/12 + 1; py >= 5 {
			avail := f.CashValue[m] / math.Pow(1+f.CreditedRate[m], DefaultCashFlowTiming/12)
			accrued := atTau - l.NewLoans[m]/lives
			if want := math.Max(math.Min(0.05/12*avail, 0.9*avail-accrued), 0); !near(l.NewLoans[m]/lives, want, 1e-9*avail) {
				t.Fatalf("month %d: new loan %v per policy, want %v", m+1, l.NewLoans[m]/lives, want)
			}
		}
	}
	// The company's cash flow is the gross one, less new loans, plus the
	// netting.
	for m := range f.Premiums {
		if want := base.Flows.Net(m) - l.NewLoans[m] + l.Netting[m]; !near(f.Net(m), want, 1e-7*math.Max(1, math.Abs(want))) {
			t.Fatalf("month %d: net %v, want %v", m+1, f.Net(m), want)
		}
	}
}

// Overloan: a balance charged far more than the account value earns
// reaches the account value; in that month every policy that does not die
// surrenders, settling its balance against a cash value below it: the
// netting is the cash value, the rest of the balance is written off, and
// none is left.
func TestULOverloan(t *testing.T) {
	b := ulTestBasis(t, 0.002, 0.03)
	mp := ulPoint(120, 20000) // past the surrender charge
	mp.Loans.Balance = 17000
	r := projectUL(t, mp, withLoans(b, []float64{0}, 0.9, 0.25, ptr(0.0)), 120)
	f, l := &r.Flows, r.Flows.Loans
	checkLoanRollForward(t, l)
	m := -1
	for i, x := range l.OverloanLapses {
		if x > 0 {
			m = i
			break
		}
	}
	if m < 1 {
		t.Fatalf("no overloan lapse, or one in month 1: %v", l.OverloanLapses[:12])
	}
	stay := f.InForce[m] - f.Deaths[m]
	if !near(l.OverloanLapses[m], stay, 1e-9*stay) || !near(f.Lapses[m], stay, 1e-9*stay) || f.InForce[m+1] != 0 {
		t.Fatalf("month %d: %v overloaned, %v lapses, of %v; %v left", m+1, l.OverloanLapses[m], f.Lapses[m], stay, f.InForce[m+1])
	}
	// The balance settled is at or above the cash value that month, and the
	// balance at the month before's loan step (the monthiversary: USL02_1
	// Phase 2) was below that month's cash value.
	perPolicy := func(i int) float64 { return (l.Netting[i] + l.WriteOff[i]) / (f.InForce[i] - f.InForce[i+1]) }
	if bal := perPolicy(m); bal < f.CashValue[m] {
		t.Fatalf("month %d: balance %v below the cash value %v", m+1, bal, f.CashValue[m])
	}
	if bal := l.BalanceEOM[m-1] / f.InForce[m] / math.Pow(1.25, 1.0/12); bal >= f.CashValue[m-1] {
		t.Fatalf("month %d: balance %v already at the cash value %v", m, bal, f.CashValue[m-1])
	}
	// Settled against the cash value: the overloaned policies are paid
	// nothing net, the deaths their death benefit less the balance, and
	// the balance beyond the cash value is written off.
	bal := perPolicy(m)
	if want := f.Deaths[m]*bal + l.OverloanLapses[m]*f.CashValue[m]; !near(l.Netting[m], want, 1e-9*want) {
		t.Fatalf("month %d: netting %v, want %v", m+1, l.Netting[m], want)
	}
	if want := l.OverloanLapses[m] * (bal - f.CashValue[m]); !near(l.WriteOff[m], want, 1e-9*want) || want <= 0 {
		t.Fatalf("month %d: write-off %v, want %v", m+1, l.WriteOff[m], want)
	}
	if l.BalanceEOM[m] != 0 {
		t.Fatalf("balance left %v", l.BalanceEOM[m])
	}
}

// Identity 2: with the charged rate the discount rate, the PV of the new
// loans less the netting is the opening balance less the PV of the balance
// left at the horizon: 0 with no opening balance and none left. The loan
// step is at the monthiversary, so undo the discount from the booking
// time of new loans (τ). Settlements already accrue and discount to τ.
func TestULLoansPVIdentity(t *testing.T) {
	b := ulTestBasis(t, 0.002, 0.03) // discount rate 4%
	for _, open := range []float64{0, 2500} {
		mp := ulPoint(48, 20000)
		mp.Loans.Balance = open
		r := projectUL(t, mp, withLoans(b, []float64{0, 0, 0, 0, 0.05}, 0.9, 0.04, ptr(0.04)), 360)
		l := r.Flows.Loans
		n := len(l.NewLoans)
		left := l.BalanceEOM[n-1] * math.Pow(1.04, -float64(n)/12)
		vTau := math.Pow(1.04, -DefaultCashFlowTiming/12)
		if got, want := l.PVNewLoans/vTau-l.PVNetting-l.PVWriteOff, left-10*open; !near(got, want, 1e-7*math.Max(1, 10*open)) {
			t.Fatalf("opening %v: PV new loans − netting %v, want %v", open, got, want)
		}
		if open == 0 && l.PVNewLoans < 1000 {
			t.Fatalf("too few loans to test: PV %v", l.PVNewLoans)
		}
	}
}

// A variable loan rate reads its tenor of the interest rate scenario,
// times its scalar plus its spread; a record's loan_rate replaces it.
func TestLoanRateFromScenario(t *testing.T) {
	rates, err := scenarios.LoadInterestRates("../testdata/interest_scenarios.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b := withLoans(ulTestBasis(t, 0, 0), []float64{0}, 0.9, 0, ptr(0.04))
	b.PolicyLoans.ChargedRate = assumptions.Flat(scenarios.RateSource{Tenor: "5y", Scalar: 1, Spread: 0.02})
	b.PolicyLoans.InterestRates = &rates
	mp := ulPoint(48, 20000)
	mp.Loans.Balance = 1000
	r := projectUL(t, mp, b, 24)
	k, _ := scenarios.TenorIndex(rates.Tenors, "5y")
	l := r.Flows.Loans
	for m := range 24 {
		ch := rates.Scenarios[0].Rate(m, k) + 0.02
		if got := l.BalanceEOM[m] / l.BalanceBOM[m]; !near(got, math.Pow(1+ch, 1.0/12), 1e-12) { // no decrements
			t.Fatalf("month %d: growth %v, want %v", m+1, got, math.Pow(1+ch, 1.0/12))
		}
	}
	mp.Loans.Rate = ptr(0.08)
	r = projectUL(t, mp, b, 1)
	if got := r.Flows.Loans.BalanceEOM[0] / r.Flows.InForce[0]; !near(got, 1000*math.Pow(1.08, 1.0/12), 1e-9) {
		t.Fatalf("loan_rate: balance %v per policy", got)
	}
}

// IUL loans are fixed loans: the collateral is outside the strategies and
// sources no charges; with it credited at the one fixed strategy's rate
// the IUL is still the UL with the same loans.
func TestIULLoansAreUL(t *testing.T) {
	b := withLoans(ulTestBasis(t, 0.002, 0.03), []float64{0, 0.04}, 0.9, 0.06, ptr(0.035))
	mp := ulPoint(30, 9000)
	mp.Loans.Balance = 2000
	ul := projectUL(t, mp, b, 240)
	mp.FIA = FIATerms{Strategies: []string{"FIX"}, Values: []float64{9000}}
	ib := iulFromUL(b, fixedStrategy("FIX", 0.04))
	for _, src := range []assumptions.ChargeSource{assumptions.ChargeProRata, assumptions.ChargeFixedFirst} {
		ib.IndexedUniversalLife.ChargeSource = src
		iul := projectIUL(t, mp, ib, 240)
		nearCashFlows(t, &ul.Flows, &iul.Flows, 1e-9)
		a, c := columnsOf(loanFlowCols, ul.Flows.Loans), columnsOf(loanFlowCols, iul.Flows.Loans)
		for i := range a {
			for m := range a[i] {
				if !near(a[i][m], c[i][m], 1e-9*math.Max(1, math.Abs(a[i][m]))) {
					t.Fatalf("%s: loan column %d month %d: %v vs %v", src, i, m+1, a[i][m], c[i][m])
				}
			}
		}
	}
}

// ISWL with loans: the collateral is part of the fund the excess interest
// is measured on; with it credited at the accumulation rate, the ISWL is
// the one without loans.
func TestISWLLoansGross(t *testing.T) {
	b := iswlTestBasis(t, 0.002, 0.03, 0.035)
	mp := iswlPoint(60, 30000)
	base := projectISWLTest(t, mp, b, 240)
	mp.Loans.Balance = 4000
	r := projectISWLTest(t, mp, withLoans(b, []float64{0.02}, 0.9, 0.05, ptr(0.035)), 240)
	nearCashFlows(t, &base.Flows, &r.Flows, 1e-9)
	checkLoanRollForward(t, r.Flows.Loans)
	if r.Flows.Loans.NewLoans[0] <= 0 {
		t.Fatal("no new loans")
	}
	for m, x := range r.Flows.ISWL.Fund {
		if !near(x, base.Flows.ISWL.Fund[m], 1e-9*math.Max(1, x)) {
			t.Fatalf("month %d: fund %v, want %v (the collateral included)", m+1, x, base.Flows.ISWL.Fund[m])
		}
	}
}

// The checks the loader cannot make: products, the collateral rate, the
// loan basis, a record's loan fields.
func TestLoanChecks(t *testing.T) {
	ul := ulTestBasis(t, 0, 0)
	for name, c := range map[string]struct {
		product string
		b       *assumptions.Basis
		want    string
	}{
		"term":            {ProductTerm, withLoans(basisWith(flatTable(t, 0.001)), []float64{0}, 0.9, 0.06, nil), "a term product does not use the policy_loans block"},
		"no collateral":   {ProductUL, withLoans(ul, []float64{0}, 0.9, 0.06, nil), "product ul needs policy_loans.credited_rate_on_collateral"},
		"whole life rate": {ProductWholeLife, withLoans(basisWith(flatTable(t, 0.001)), []float64{0}, 0.9, 0.06, ptr(0.04)), "a whole_life product does not use the policy_loans.credited_rate_on_collateral block"},
		"whole life basis": {ProductWholeLife, func() *assumptions.Basis {
			b := withLoans(basisWith(flatTable(t, 0.001)), []float64{0}, 0.9, 0.06, nil)
			b.PolicyLoans.LoanBasis = assumptions.LoanBasisAccountValue
			return b
		}(), "policy_loans.loan_basis must be cash_value"},
		"fda": {ProductFDA, withLoans(basisWith(flatTable(t, 0.001)), []float64{0}, 0.9, 0.06, ptr(0.04)), "an fda product does not use the policy_loans block"},
		"ul collateral from": {ProductUL, func() *assumptions.Basis { // IUL only: the strategies the collateral comes from
			b := withLoans(ul, []float64{0}, 0.9, 0.06, ptr(0.04))
			b.PolicyLoans.CollateralFrom = assumptions.ChargeProRata
			return b
		}(), "a ul product does not use the policy_loans.collateral_from block"},
	} {
		if err := CheckBasis(c.product, c.b); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
	mp := ulPoint(48, 2000)
	mp.Loans.Balance = 100
	if _, err := Project(mp, ul, Config{Product: ProductUL, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "loan_balance and loan_rate are for a line whose basis has a policy_loans block") {
		t.Errorf("loan on a line without loans: %v", err)
	}
	mp.Loans.Balance = 2500
	if _, err := Project(mp, withLoans(ul, []float64{0}, 0.9, 0.06, ptr(0.04)), Config{Product: ProductUL, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "loan_balance 2500 is more than the account value 2000") {
		t.Errorf("loan above the account value: %v", err)
	}
	mp.Loans.Balance = -1
	if _, err := Project(mp, withLoans(ul, []float64{0}, 0.9, 0.06, ptr(0.04)), Config{Product: ProductUL, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "loan_balance = -1 must not be negative") {
		t.Errorf("negative loan: %v", err)
	}
}

// A UL secondary guarantee ignores loans: with the collateral credited at
// the fixed account's rate, the shadow account, the tests and the
// guarantee's holding are those without loans.
func TestULSGIgnoresLoans(t *testing.T) {
	coi := make([]float64, 121)
	for i := range coi {
		coi[i] = 0.5 + float64(i)/200
	}
	b := sgBasis(t, 0.002, 0.03, sgShadow("sg", 0.03, 5, coi), sgCumulative("cum", 1000, 0.02))
	mp := sgPoint(36, 300)
	base := projectUL(t, mp, b, 360)
	r := projectUL(t, mp, withLoans(b, []float64{0.01}, 0.5, 0.06, ptr(0.04)), 360)
	if r.Flows.Loans.NewLoans[0] <= 0 {
		t.Fatal("no loans")
	}
	for i, g := range base.Flows.SG.Guarantees {
		h := r.Flows.SG.Guarantees[i]
		for m := range g.ShadowAtTiming { // per policy, while any are in force (an overloan lapse ends them)
			if r.Flows.InForce[m] == 0 {
				break
			}
			if !near(g.ShadowAtTiming[m], h.ShadowAtTiming[m], 1e-9*math.Max(1, math.Abs(g.ShadowAtTiming[m]))) || g.Pass[m] != h.Pass[m] {
				t.Fatalf("%s month %d: shadow %v pass %v, without loans %v %v", g.Name, m+1, h.ShadowAtTiming[m], h.Pass[m], g.ShadowAtTiming[m], g.Pass[m])
			}
		}
	}
}

// offsetNF is a stand-in nonforfeiture basis whose cash value is 500 at
// the valuation date and rises by 10 a month.
type offsetNF struct{}

func (offsetNF) Label() ReserveLabel { return ReserveLabel{Product: "test"} }
func (offsetNF) PolicyValues(mp *ModelPoint, s *NonforfeitureSchedule) error {
	for i := range s.CashValue {
		s.CashValue[i] = 500 + 10*float64(i)
	}
	return nil
}

// tradLoanEngine is tradEngine's whole life basis, with loans when u is
// not nil, on offsetNF's cash values.
func tradLoanEngine(t *testing.T, months int, u []float64, charged float64, max float64) *Engine {
	t.Helper()
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	b.DiscountRate = 0.05
	if u != nil {
		b = withLoans(b, u, max, charged, nil)
	}
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(offsetNF{})
	e.SetReserveBasis(cashValueReserve{})
	return e
}

func projectTrad(t *testing.T, e *Engine, mp ModelPoint) Result {
	t.Helper()
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Traditional products: no utilization and no opening balance is the
// projection without loans; a loan leaves every gross column as it is,
// rolls forward and nets at every exit.
func TestTraditionalLoans(t *testing.T) {
	mp := multiPay()
	mp.PolicyCount, mp.DurationMonths = 100, 12
	base := projectTrad(t, tradLoanEngine(t, 120, nil, 0, 0), mp)
	zero := projectTrad(t, tradLoanEngine(t, 120, []float64{0}, 0.06, 0.9), mp)
	sameColumns(t, &base.Flows, &zero.Flows)

	mp.Loans.Balance = 50
	r := projectTrad(t, tradLoanEngine(t, 120, []float64{0, 0.1}, 0.06, 0.9), mp)
	f, l := &r.Flows, r.Flows.Loans
	checkLoanRollForward(t, l)
	nearCashFlows(t, &base.Flows, f, 0, "CashValueInForce", "Reserves", "DeathBenefits", "Surrenders", "fullSurrenders")
	if l.OpeningBalance != 5000 || l.NewLoans[0] <= 0 {
		t.Fatalf("opening %v, first new loans %v", l.OpeningBalance, l.NewLoans[0])
	}
	tau := DefaultCashFlowTiming
	bal := 50.0
	for m := 0; m < 120; m++ {
		lives := f.InForce[m]
		cvTau := 500 + 10*(float64(m)+tau)
		accrued := bal * math.Pow(1.06, tau/12)
		if accrued >= cvTau && l.OverloanLapses[m] > 0 {
			if !near(f.Lapses[m], lives-f.Deaths[m], 1e-9*lives) || f.InForce[m+1] != 0 {
				t.Fatalf("month %d: overloan lapses %v of %v", m+1, f.Lapses[m], lives-f.Deaths[m])
			}
			break
		}
		newLoan := math.Max(math.Min(0.1/12*cvTau, 0.9*cvTau-accrued), 0)
		if mp.DurationMonths+m < 12 {
			newLoan = 0 // utilization 0 in policy year 1
		}
		if !near(l.NewLoans[m], lives*newLoan, 1e-9*math.Max(1, lives*newLoan)) {
			t.Fatalf("month %d: new loans %v, want %v", m+1, l.NewLoans[m], lives*newLoan)
		}
		atTau := accrued + newLoan
		end := atTau * math.Pow(1.06, (1-tau)/12)
		elect := 0.0 // no extended term here
		stay := lives - f.Deaths[m] - f.Lapses[m]
		// Each exit settles the balance at most against its benefit: deaths
		// the face (which the stand-in cash value overtakes), lapses the
		// cash value at τ; the rest is written off.
		want := f.Deaths[m]*math.Min(atTau, f.DeathBenefit[m]) + (f.Lapses[m]-elect)*math.Min(atTau, cvTau)
		if !near(l.Netting[m], want, 1e-9*math.Max(1, want)) || !near(l.WriteOff[m], (lives-stay-elect)*atTau-want, 1e-9*math.Max(1, want)) {
			t.Fatalf("month %d: netting %v write-off %v, want %v", m+1, l.Netting[m], l.WriteOff[m], want)
		}
		if want := elect * end; !near(l.PaidUpConversion[m], want, 1e-9*math.Max(1, want)) {
			t.Fatalf("month %d: converted %v, want %v", m+1, l.PaidUpConversion[m], want)
		}
		bal = end
	}
	// The net cash flow is the gross one less new loans plus the netting.
	for m := range f.Premiums {
		if !near(f.Net(m), f.Premiums[m]-f.DeathBenefits[m]-f.Expenses[m]-f.Commissions[m]-f.Surrenders[m]-l.NewLoans[m]+l.Netting[m], 1e-9) {
			t.Fatalf("month %d: net cash flow", m+1)
		}
	}
}

// Identity 2, traditional: with the charged rate the discount rate, the PV
// of new loans less the netting and the write-offs is the balance left at
// the horizon less the opening balance.
func TestTraditionalLoansPVIdentity(t *testing.T) {
	for _, open := range []float64{0, 30} {
		mp := multiPay()
		mp.PolicyCount, mp.DurationMonths, mp.Loans.Balance = 100, 12, open
		e := tradLoanEngine(t, 240, []float64{0.1}, 0.05, 0.5)
		e.basis.PolicyLoans.OverloanLapse = false
		r := projectTrad(t, e, mp)
		l := r.Flows.Loans
		n := len(l.NewLoans)
		var conv float64
		for m, x := range l.PaidUpConversion {
			conv += x * math.Pow(1.05, -float64(m+1)/12)
		}
		left := l.BalanceEOM[n-1] * math.Pow(1.05, -float64(n)/12)
		if got, want := l.PVNewLoans-l.PVNetting-l.PVWriteOff, left+conv-100*open; !near(got, want, 1e-7*math.Max(1, 100*open)) {
			t.Fatalf("opening %v: PV new loans − netting %v, want %v", open, got, want)
		}
	}
}

// Overloan on a traditional policy: a balance charged 50% reaches the
// cash value; every policy that does not die lapses that month and none is
// left. The opening balance is within max_loan_pct × the opening cash value.
func TestTraditionalOverloan(t *testing.T) {
	mp := multiPay()
	mp.PolicyCount, mp.DurationMonths, mp.Loans.Balance = 100, 12, 480
	r := projectTrad(t, tradLoanEngine(t, 36, []float64{0}, 0.5, 0.97), mp)
	f, l := &r.Flows, r.Flows.Loans
	checkLoanRollForward(t, l)
	bal := 480.0
	for m := 0; m < 36; m++ {
		accrued := bal * math.Pow(1.5, 0.5/12)
		if accrued >= 500+10*(float64(m)+0.5) {
			stay := f.InForce[m] - f.Deaths[m]
			if !near(l.OverloanLapses[m], stay, 1e-9*stay) || !near(f.Lapses[m], stay, 1e-9*stay) || f.InForce[m+1] != 0 {
				t.Fatalf("month %d: overloaned %v, lapses %v, of %v", m+1, l.OverloanLapses[m], f.Lapses[m], stay)
			}
			if m < 2 {
				t.Fatalf("overloaned too soon to test: month %d", m+1)
			}
			return
		}
		if l.OverloanLapses[m] != 0 {
			t.Fatalf("month %d: overloaned below the cash value", m+1)
		}
		bal = accrued * math.Pow(1.5, 0.5/12)
	}
	t.Fatal("never overloaned")
}

// An endowment nets the balance from its maturity benefit: the policies
// maturing settle theirs, and none is left. No new loan is taken in the
// maturity month.
func TestEndowmentLoanAtMaturity(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	b.Endowment = &assumptions.Endowment{MaturityPct: assumptions.Flat(1.0), SurvivalBenefits: assumptions.Flat([]assumptions.SurvivalBenefit{}),
		FaceAfterSurvival: "unchanged", DeathBenefit: "face"}
	b = withLoans(b, []float64{0.1}, 0.9, 0.06, nil)
	e, err := NewEngine(b, Config{Product: ProductEndowment, HorizonMonths: 36})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{0.3, 0.6, 0.9}, Interpolate: true}}); err != nil {
		t.Fatal(err)
	}
	mp := multiPay()
	mp.PolicyCount, mp.DurationMonths, mp.Loans.Balance = 100, 12, 50
	mp.Traditional.CoverageYears, mp.PayYears = 3, 3
	r := projectTrad(t, e, mp)
	f, l := &r.Flows, r.Flows.Loans
	checkLoanRollForward(t, l)
	m := 23 // the last month of the term
	matured := f.Endowment.Matured[m]
	if matured <= 0 || f.InForce[m+1] != 0 || l.BalanceEOM[m] != 0 {
		t.Fatalf("month %d: matured %v, %v left, balance %v", m+1, matured, f.InForce[m+1], l.BalanceEOM[m])
	}
	if l.NewLoans[m] != 0 || l.NewLoans[m-1] <= 0 {
		t.Fatalf("new loans %v in the month before maturity, %v in the maturity month, want > 0 and 0", l.NewLoans[m-1], l.NewLoans[m])
	}
	perPolicy := l.BalanceEOM[m-1] / f.InForce[m] * math.Pow(1.06, 0.5/12) // the accrued balance at τ
	if want := (f.Deaths[m] + f.Lapses[m] + matured) * perPolicy; !near(l.Netting[m], want, 1e-9*want) {
		t.Fatalf("netting at maturity %v, want %v", l.Netting[m], want)
	}
}

// A traditional line with loans needs a cash value.
func TestTraditionalLoanNeedsCashValue(t *testing.T) {
	b := withLoans(basisWith(flatTable(t, 0.02)), []float64{0}, 0.9, 0.06, nil)
	if _, err := Project(multiPay(), b, Config{Product: ProductWholeLife, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "policy loans are a share of the cash value, and the line has none") {
		t.Fatalf("got %v", err)
	}
}

// Participating: loans do not change dividends (direct recognition is a
// hook): every dividend column is as without loans.
func TestParLoansKeepDividends(t *testing.T) {
	b := parBasis(t)
	lb := withLoans(b, []float64{0.05}, 0.9, 0.06, nil)
	for _, mp := range parCells(t)[:3] {
		base := project(t, parEngine(t, b), mp)
		r := project(t, parEngine(t, lb), mp)
		if r.Flows.Loans == nil || r.Flows.Loans.PVNewLoans <= 0 {
			t.Fatalf("%s: no loans", mp.ID)
		}
		// Up to the first overloan lapse (risingNF's cash value starts at 0).
		for m := range base.Flows.Par.Dividends {
			if r.Flows.Loans.OverloanLapses[m] > 0 {
				break
			}
			if base.Flows.Par.Dividends[m] != r.Flows.Par.Dividends[m] || base.Flows.Par.PUAFace[m] != r.Flows.Par.PUAFace[m] {
				t.Fatalf("%s month %d: dividends %v, PUA %v; without loans %v, %v", mp.ID, m+1,
					r.Flows.Par.Dividends[m], r.Flows.Par.PUAFace[m], base.Flows.Par.Dividends[m], base.Flows.Par.PUAFace[m])
			}
		}
	}
}

// SPEC_30c Part 5: TestULOverloan's policy (with no decrements, so the
// counts compare) under lapse_trigger net_cash_value and a two-month grace
// period: overloaned, it is in default (its net cash value is at most 0),
// stays in force in grace for two months, and lapses at the grace period's
// end, the same count, as overloan lapses settled against its cash value.
// With grace 0, or lapse_trigger account_value (not in default while the
// account value is above 0), it lapses in the overloan month as before.
func TestOverloanGrace(t *testing.T) {
	base := ulTestBasis(t, 0, 0)
	mp := ulPoint(120, 20000)                    // past the surrender charge
	mp.Loans.Balance, mp.ModalPremium = 17000, 0 // no premium to cure the default
	run := func(trigger assumptions.LapseTrigger, grace int) Result {
		b := *base
		u := *base.UniversalLife
		u.LapseTrigger, u.GracePeriodMonths = trigger, assumptions.Flat(float64(grace))
		b.UniversalLife = &u
		return projectUL(t, mp, withLoans(&b, []float64{0}, 0.9, 0.25, ptr(0.0)), 120)
	}
	first := func(xs []float64) int {
		for i, x := range xs {
			if x > 0 {
				return i
			}
		}
		return -1
	}
	none := run("", 0)
	m := first(none.Flows.Loans.OverloanLapses)
	if m < 1 {
		t.Fatalf("no overloan lapse, or one in month 1")
	}
	for _, c := range []struct {
		trigger assumptions.LapseTrigger
		grace   int
	}{{assumptions.LapseOnNetCashValue, 0}, {assumptions.LapseOnAccountValue, 2}} {
		other := run(c.trigger, c.grace)
		sameColumns(t, &none.Flows, &other.Flows)
	}
	r := run(assumptions.LapseOnNetCashValue, 2)
	f, l := &r.Flows, r.Flows.Loans
	checkLoanRollForward(t, l)
	if got := first(l.OverloanLapses); got != m+2 {
		t.Fatalf("overloan lapse in month %d, want %d (two months after %d)", got+1, m+3, m+1)
	}
	if want := none.Flows.Loans.OverloanLapses[m]; !near(l.OverloanLapses[m+2], want, 1e-9) || !near(f.Lapses[m+2], want, 1e-9) || f.InForce[m+3] != 0 {
		t.Fatalf("month %d: %v overloaned, %v lapses, want %v; %v left", m+3, l.OverloanLapses[m+2], f.Lapses[m+2], want, f.InForce[m+3])
	}
	for k := m; k < m+2; k++ {
		if f.Lapses[k] != 0 || l.NewLoans[k] != 0 || f.Grace.InForce[k] != f.InForce[k+1] || f.InForce[k+1] != 10 {
			t.Fatalf("month %d: lapses %v, new loans %v, in grace %v of %v", k+1, f.Lapses[k], l.NewLoans[k], f.Grace.InForce[k], f.InForce[k+1])
		}
	}
	// Settled against the cash value, the rest written off.
	bal := (l.Netting[m+2] + l.WriteOff[m+2]) / 10
	if want := 10 * f.CashValue[m+2]; !near(l.Netting[m+2], want, 1e-9*want) || !near(l.WriteOff[m+2], 10*bal-want, 1e-9*want) {
		t.Fatalf("month %d: netting %v, write-off %v; cash value %v, balance %v", m+3, l.Netting[m+2], l.WriteOff[m+2], f.CashValue[m+2], bal)
	}
}

// SPEC_30c Part 6: a guarantee's guarantee_lapses count the zero-AV lapses
// a loan balance turns into surrenders. TestB2GuaranteeLapsesUnderCatchUp's
// failing catch-up guarantee (its test ignoring loans), with a loan whose
// collateral is credited more than the balance is charged, so the policy
// is never overloaned: every lapse is a zero-AV lapse with a balance, so a
// surrender and an overloan lapse, and a guarantee lapse.
func TestULSGGuaranteeLapsesWithLoans(t *testing.T) {
	g := sgCumulative("cum", 1200, 0)
	g.Loans = assumptions.SGLoansIgnore
	b := sgBasis(t, 0.002, 0, g)
	mp := sgPoint(0, 600) // half the minimum: failing from the second half of year 1
	mp.Loans.Balance = 100
	f := projectUL(t, mp, withLoans(b, []float64{0}, 0.9, 0.04, ptr(0.06)), 120).Flows
	total := 0.0
	for m := range f.Lapses {
		if f.SG.GuaranteeLapses[m] != f.Lapses[m] || f.SG.GuaranteeLapses[m] != f.Loans.OverloanLapses[m] {
			t.Fatalf("month %d: guarantee lapses %v, lapses %v, overloan lapses %v", m, f.SG.GuaranteeLapses[m], f.Lapses[m], f.Loans.OverloanLapses[m])
		}
		total += f.SG.GuaranteeLapses[m]
	}
	if total == 0 {
		t.Fatal("test setup: nothing lapsed")
	}
}

// Standard loans on an account value product with no collateral rate are
// refused with one typed error (the GUI refuses a save that would write
// such a file before writing it); the message is the engine's as before.
// Participating loans, a product without an account value and a rate given
// (zero included) pass.
func TestCheckLoanCollateral(t *testing.T) {
	none := &assumptions.PolicyLoans{Type: assumptions.LoanStandard}
	err := CheckLoanCollateral(ProductUL, none)
	var m *MissingCollateralError
	if !errors.As(err, &m) || err.Error() != "product ul needs policy_loans.credited_rate_on_collateral (the rate the collateral account is credited)" {
		t.Errorf("standard UL loans with no rate: %v", err)
	}
	if !errors.As(checkLoanBasis(ProductIUL, none), &m) {
		t.Error("checkLoanBasis does not carry the typed refusal")
	}
	zero := &assumptions.PolicyLoans{Type: assumptions.LoanStandard, CreditedRate: assumptions.Flat(0.0)}
	for name, c := range map[string]struct {
		product string
		pl      *assumptions.PolicyLoans
	}{
		"no loans":      {ProductUL, nil},
		"participating": {ProductUL, &assumptions.PolicyLoans{Type: assumptions.LoanParticipating}},
		"whole life":    {ProductWholeLife, none},
		"zero rate":     {ProductIUL, zero},
	} {
		if err := CheckLoanCollateral(c.product, c.pl); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
