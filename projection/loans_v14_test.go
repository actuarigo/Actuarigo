package projection

import (
	"math"
	"strings"
	"testing"
)

// SPEC_V14: only the balance at the valuation date is projected. With no
// new loans (the loader takes none), a record's own loan_rate replaces the
// basis' charged_rate: the balance grows at it, month by month, and each
// death settles it against the death benefit; no loan is ever repaid.
func TestOpeningBalanceGrowsAtRecordRate(t *testing.T) {
	mp := multiPay()
	mp.PolicyCount, mp.DurationMonths, mp.Loans.Balance, mp.Loans.Rate = 100, 12, 50, ptr(0.08)
	r := projectTrad(t, tradLoanEngine(t, 120, []float64{0}, 0.06, 0.9), mp)
	f, l := &r.Flows, r.Flows.Loans
	checkLoanRollForward(t, l)
	tau := DefaultCashFlowTiming
	bal := 50.0 // per policy at the start of the month
	deaths := 0.0
	for m := range 120 {
		lives := f.InForce[m]
		if l.NewLoans[m] != 0 || l.OverloanLapses[m] != 0 {
			t.Fatalf("month %d: new loans %v, overloan lapses %v", m+1, l.NewLoans[m], l.OverloanLapses[m])
		}
		atTau := bal * math.Pow(1.08, tau/12)
		cvTau := 500 + 10*(float64(m)+tau) // offsetNF's cash value
		// Deaths settle the balance against the death benefit, lapses
		// against the cash value: here both cover it, so nothing is
		// written off.
		want := f.Deaths[m]*math.Min(atTau, f.DeathBenefit[m]) + f.Lapses[m]*math.Min(atTau, cvTau)
		if !near(l.Netting[m], want, 1e-9*math.Max(1, want)) || l.WriteOff[m] != 0 {
			t.Fatalf("month %d: netting %v, write-off %v, want %v and 0", m+1, l.Netting[m], l.WriteOff[m], want)
		}
		end := atTau * math.Pow(1.08, (1-tau)/12)
		stay := lives - f.Deaths[m] - f.Lapses[m]
		if !near(l.BalanceEOM[m], stay*end, 1e-9*math.Max(1, stay*end)) {
			t.Fatalf("month %d: balance %v, want %v policies × %v at 8%%", m+1, l.BalanceEOM[m], stay, end)
		}
		deaths += f.Deaths[m]
		bal = end
	}
	if deaths == 0 {
		t.Fatal("no deaths: the settlement at death is not tested")
	}
	if l.OpeningBalance != 5000 {
		t.Fatalf("opening balance %v, want 5000", l.OpeningBalance)
	}
}

// A line whose policy_loans gives no charged_rate takes each record's
// loan_rate: a record with a balance and no rate is the record's error (in
// the reader, a row error), one with no balance projects.
func TestNoChargedRateNeedsRecordRate(t *testing.T) {
	e := tradLoanEngine(t, 24, []float64{0}, 0, 0.9)
	e.basis.PolicyLoans.NoChargedRate = true
	mp := multiPay()
	mp.PolicyCount, mp.DurationMonths = 10, 12
	if _, err := e.Project(mp); err != nil {
		t.Fatalf("no balance: %v", err)
	}
	mp.Loans.Balance = 50
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "loan_balance 50 has no loan_rate, and policy_loans gives no charged_rate") {
		t.Fatalf("a balance with no rate: %v", err)
	}
	mp.Loans.Rate = ptr(0.05)
	r := projectTrad(t, e, mp)
	f := &r.Flows
	stay := f.InForce[0] - f.Deaths[0] - f.Lapses[0]
	if got, want := f.Loans.BalanceEOM[0], stay*50*math.Pow(1.05, 1.0/12); !near(got, want, 1e-9*want) {
		t.Fatalf("the record's rate: balance %v, want %v", got, want)
	}
}
