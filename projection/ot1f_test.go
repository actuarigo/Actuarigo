package projection

import (
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// OT1f item 2 (F-17): with surrender_charge_grading monthly, a new loan is
// a share of the cash value the contract pays, whose surrender charge is
// graded monthly, not of the account value less the policy year's charge.
// The last month of a policy year (F-17's month 72; here month 12, the last
// of policy year 2) is where the two are furthest apart. Annual grading
// (the default) is as it was: the policy year's charge.
func TestF17LoanValueGradesMonthly(t *testing.T) {
	for _, monthly := range []bool{true, false} {
		b := withLoans(ulTestBasis(t, 0.002, 0.03), []float64{0.05}, 0.9, 0.06, ptr(0.04))
		u := *b.UniversalLife
		if monthly {
			u.SurrenderChargeGrading = assumptions.SCGradingMonthly
		}
		b.UniversalLife = &u
		mp := ulPoint(12, 20000) // policy years 2 and 3: 20 then 10 per 1,000, none after
		r := projectUL(t, mp, b, 24)
		f, l := &r.Flows, r.Flows.Loans
		checkLoanRollForward(t, l)
		rates := []float64{30, 20, 10, 0}
		for m := range 24 {
			dur := 12 + m
			rate := rates[dur/12]
			if monthly {
				rate += (rates[dur/12+1] - rate) * float64(dur%12) / 12
			}
			charge := rate * 100000 / 1000
			// The account value at the contract's loan step (the
			// monthiversary) is the one the cash value paid at τ is on,
			// brought back at the credited rate (TestULLoansGross).
			growth := math.Pow(1+f.CreditedRate[m], DefaultCashFlowTiming/12)
			avail := (f.CashValue[m]+charge)/growth - charge
			if got, want := l.NewLoans[m]/f.InForce[m], 0.05/12*avail; !near(got, want, 1e-9*avail) {
				t.Fatalf("monthly %v, month %d: new loan %v per policy, want %v (5%% / 12 of the account value less a charge of %v)", monthly, m+1, got, want, charge)
			}
		}
	}
}

// OT1f item 3 (F-10): a payout annuity's deferral return of premium is the
// premium accumulated at rop_interest to the cash flow timing, when it is
// paid: premium × (1 + i)^((policy month + τ) / 12), at τ = 0, 0.5 (as it
// was, to mid-month) and 1; without and with the refund ledger (a joint
// annuity with a reduced survivor payment and a refund).
func TestF10DeferralROPAtTheCashFlowTiming(t *testing.T) {
	b := sexBasis(t, 0.02, 0.02)
	single := spia(AnnuityLife, 0, 0)
	single.IssueAge, single.IssueDate = 55, date(2026, 1, 1)
	single.Annuity.FirstPaymentDate, single.Annuity.DeferralDeathBenefit, single.Annuity.ROPInterest = date(2036, 1, 1), DeferralReturnOfPremium, 0.03
	ledger := joint(single, 0.5, ReduceOnAnyDeath)
	ledger.Annuity.Refund = RefundInstallment
	for name, mp := range map[string]ModelPoint{"single": single, "ledger": ledger} {
		if err := checkRecord(mp, ProductSPIA); err != nil {
			t.Fatal(err)
		}
		for _, tau := range []float64{0, 0.5, 1} {
			r, err := Project(mp, b, Config{Product: ProductSPIA, HorizonMonths: 180, ValuationDate: date(2026, 1, 31), CashFlowTiming: ptr(tau)})
			if err != nil {
				t.Fatal(err)
			}
			f, paid := r.Flows, 0.0
			for m := 0; m <= 118; m++ { // policy month m + 1; the first payment is in policy month 120
				amount := 100000 * math.Pow(1.03, (float64(m+1)+tau)/12)
				if !near(f.ROPAmount[m], amount, 1e-9*amount) {
					t.Fatalf("%s, timing %v, month %d: return of premium %v, want %v", name, tau, m+1, f.ROPAmount[m], amount)
				}
				if name == "single" && !near(f.DeathBenefits[m], f.Deaths[m]*amount, 1e-9*amount) {
					t.Fatalf("%s, timing %v, month %d: death benefits %v, want %v", name, tau, m+1, f.DeathBenefits[m], f.Deaths[m]*amount)
				}
				if f.DeathBenefits[m] != r.Annuity().DeferralDeathBenefits[m] {
					t.Fatalf("%s, timing %v, month %d: death benefits %v, deferral death benefits %v", name, tau, m+1, f.DeathBenefits[m], r.Annuity().DeferralDeathBenefits[m])
				}
				paid += f.DeathBenefits[m]
			}
			if paid <= 0 {
				t.Fatalf("%s, timing %v: no deferral death benefit paid", name, tau)
			}
		}
	}
}

// OT1f item 4 (F-9): a life annuity with a period certain. The payout
// annuity worked example's base record (a woman of 70, 1,000 a month, 10
// years certain, entered as certain_temporary with 41 temporary years, which
// reach the mortality table's end) entered as life with certain_years 10
// pays the same: every column, over the worked example's 56 years. On the
// shipped payout basis (2012 IAM), and on its table with no improvement.
func TestF9LifeWithPeriodCertain(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_spia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mp := ModelPoint{ID: "BASE", PlanCode: "SPIA10C", Sex: assumptions.Female, IssueAge: 70, IssueDate: date(2026, 12, 31), PolicyCount: 1,
		PremiumMode: Single, PayYears: 1, ModalPremium: 150000,
		Annuity: AnnuityTerms{Form: AnnuityCertainTemporary, Payment: 1000, Frequency: Monthly, CertainYears: 10, TemporaryYears: 41}}
	life := mp
	life.Annuity.Form, life.Annuity.TemporaryYears = AnnuityLife, 0
	for _, joint2 := range []bool{false, true} {
		a, l := mp, life
		if joint2 {
			a, l = joint(a, 0.5, ReduceOnAnyDeath), joint(l, 0.5, ReduceOnAnyDeath)
			a.Annuity.JointIssueAge, l.Annuity.JointIssueAge = 70, 70
		}
		if err := checkRecord(l, ProductSPIA); err != nil {
			t.Fatal(err)
		}
		cfg := Config{Product: ProductSPIA, HorizonMonths: 56 * 12, ValuationDate: date(2026, 12, 31)}
		want, err := Project(a, b, cfg)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Project(l, b, cfg)
		if err != nil {
			t.Fatal(err)
		}
		gf, wf := &got.Flows, &want.Flows
		va, vb := reflect.ValueOf(gf).Elem(), reflect.ValueOf(wf).Elem()
		for i := range va.NumField() {
			f := va.Type().Field(i)
			if !f.IsExported() || f.Type != reflect.TypeOf([]float64(nil)) {
				continue
			}
			// The mortality rate columns are not flows: the life form
			// still writes the table's rates after the certain_temporary
			// form's last life-contingent month (51 years on), with no life left.
			rates := slices.Contains([]string{"QxTable", "ImproveFactor", "QxAnnual", "QxMonthly"}, f.Name)
			x, y := va.Field(i).Interface().([]float64), vb.Field(i).Interface().([]float64)
			for m := range x {
				if (!rates || m < 51*12-1) && !near(x[m], y[m], 0.005) {
					t.Fatalf("joint %v, %s month %d: %v as life with certain_years, %v as certain_temporary", joint2, f.Name, m+1, x[m], y[m])
				}
			}
		}
		paid, certain := 0.0, 0.0
		for m := range gf.AnnuityPayments {
			paid += gf.AnnuityPayments[m]
			if m < 120 {
				certain += gf.AnnuityPayments[m]
			}
		}
		if !near(certain, 120*1000, 1e-6) || paid <= certain {
			t.Fatalf("joint %v: %v paid in the 10 years certain (want 120,000), %v in all", joint2, certain, paid)
		}
		if !near(got.Summary.PV.AnnuityPayments, want.Summary.PV.AnnuityPayments, 0.005) {
			t.Fatalf("joint %v: PV %v as life with certain_years, %v as certain_temporary", joint2, got.Summary.PV.AnnuityPayments, want.Summary.PV.AnnuityPayments)
		}
	}
}
