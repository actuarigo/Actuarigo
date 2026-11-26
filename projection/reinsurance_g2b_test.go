package projection

import (
	"math"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// SPEC_G2b (n-reins-01), closed form: one whole life policy projected for
// one month, every flow at mid-month (τ = 0.5), discount rate i = 5%, so
// v = 1.05^(−1/12). The month's flows: premium P = 150 (monthly mode), death
// benefit DB = face 100,000 × deaths d, maintenance expense E = 120/12 = 10
// per policy in force. A coinsurance treaty cedes share s = 0.4 with
// allowance a = 0.2 on the ceded premium.
//
// On a pv_cash_flows reserve (no policy_loans block) the ceded reserve at
// the valuation date is the PV of the flows the treaty cedes, per unit of
// share:
//
//	ceded reserve BOM = s × v^0.5 × (DB − (1 − a) × P)
//
// the expense left out (the reinsurer never pays it). The gross reserve is
// v^0.5 × (DB + E − P), so the two differ by s × v^0.5 × (E + a × P): the
// old rule (s × the gross reserve) would have given that much more. At the
// month-end (the horizon) both are 0.
//
// On a reserve that does not value the cash flows (testReserves, 100 per
// policy, as a cash value reserve would be), the ceded reserve stays
// s × the gross reserve = 0.4 × 100 = 40.
//
// A new issue in projection month 0 holds no reserve at the valuation date
// (its gross opening reserve is 0), so its ceded reserve there is 0 too, on
// the flows path as on the gross one; at the end of month 0 it is
// s × the PV of month 1's ceded flows.
func TestCededReserveClosedFormG2b(t *testing.T) {
	const s, a, face, premium, expensePA = 0.4, 0.2, 100000.0, 150.0, 120.0
	tau := 0.5
	b := basisWith(flatTable(t, 0.012))
	b.DiscountRate = 0.05
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	b.ExpensePerPolicyPA = assumptions.Flat(expensePA)
	mp := ModelPoint{ID: "wl", PlanCode: "WL", IssueAge: 50, Face: face, PolicyCount: 1, PremiumMode: Monthly, PayYears: 20,
		ModalPremium: premium, DurationMonths: 6}
	engine := func(r ReserveBasis) *Engine {
		e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 1, CashFlowTiming: &tau})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(r)
		if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{coinsurance("c", s, a)}, SourceFile: "test.yaml"}); err != nil {
			t.Fatal(err)
		}
		return e
	}

	t.Run("pv_cash_flows", func(t *testing.T) {
		r := project(t, engine(pvLoanReserve{0.05}), mp)
		f, c := r.Flows, r.Flows.Ceded[0]
		if f.Loans != nil {
			t.Fatal("the basis has no policy_loans block, but the policy has loan columns")
		}
		d := f.Deaths[0]
		if d <= 0 || f.Premiums[0] != premium || !near(f.DeathBenefits[0], face*d, 1e-9) || !near(f.MaintenanceExpenses[0], expensePA/12, 1e-9) {
			t.Fatalf("month 0: deaths %v, premium %v, death benefits %v, expense %v", d, f.Premiums[0], f.DeathBenefits[0], f.MaintenanceExpenses[0])
		}
		half := math.Pow(1.05, -0.5/12)
		want := s * half * (face*d - (1-a)*premium)
		gross := half * (face*d + expensePA/12 - premium)
		if !near(r.Summary.OpeningReserve, gross, 1e-9) {
			t.Fatalf("gross opening reserve %v, want %v", r.Summary.OpeningReserve, gross)
		}
		if !near(c.ReserveBOM[0], want, 1e-9) {
			t.Fatalf("ceded reserve at the start %v, want s × PV(DB − (1 − a) P) = %v (s × the gross reserve: %v)", c.ReserveBOM[0], want, s*gross)
		}
		if c.ReserveEOM[0] != 0 {
			t.Fatalf("ceded reserve at the horizon %v, want 0", c.ReserveEOM[0])
		}
	})

	t.Run("not on cash flows", func(t *testing.T) {
		r := project(t, engine(testReserves{}), mp)
		c := r.Flows.Ceded[0]
		if !near(c.ReserveBOM[0], s*100, 1e-12) || !near(c.ReserveEOM[0], s*r.Flows.Reserves[0], 1e-12) {
			t.Fatalf("ceded reserve %v / %v, want s × the gross reserve %v / %v", c.ReserveBOM[0], c.ReserveEOM[0], s*100, s*r.Flows.Reserves[0])
		}
	})

	t.Run("new issue", func(t *testing.T) {
		valuation := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
		e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 2, CashFlowTiming: &tau, ValuationDate: valuation})
		if err != nil {
			t.Fatal(err)
		}
		e.SetAllowFutureIssue(true)
		e.SetReserveBasis(pvLoanReserve{0.05})
		if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{coinsurance("c", s, a)}, SourceFile: "test.yaml"}); err != nil {
			t.Fatal(err)
		}
		nb := mp
		nb.DurationMonths, nb.IssueDate = 0, valuation.AddDate(0, 0, 1)
		r := project(t, e, nb)
		f, c := r.Flows, r.Flows.Ceded[0]
		if !r.ModelPoint.NewIssue || r.Summary.OpeningReserve != 0 {
			t.Fatalf("new issue %v, gross opening reserve %v", r.ModelPoint.NewIssue, r.Summary.OpeningReserve)
		}
		if c.ReserveBOM[0] != 0 {
			t.Fatalf("ceded reserve at the valuation date %v, want 0", c.ReserveBOM[0])
		}
		half := math.Pow(1.05, -0.5/12)
		want := s * half * (f.DeathBenefits[1] - (1-a)*f.Premiums[1])
		if !near(c.ReserveEOM[0], want, 1e-9) || want == 0 {
			t.Fatalf("ceded reserve at the end of month 0 %v, want %v", c.ReserveEOM[0], want)
		}
	})
}
