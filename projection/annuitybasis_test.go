package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// spiaAt projects a payout annuity valued at 2026-01-31.
func spiaAt(t *testing.T, mp ModelPoint, b *assumptions.Basis, months int) Result {
	t.Helper()
	if err := checkRecord(mp, ProductSPIA); err != nil {
		t.Fatal(err)
	}
	r, err := Project(mp, b, Config{Product: ProductSPIA, HorizonMonths: months, ValuationDate: date(2026, 1, 31)})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// COLA16: issued 2016-03-01, an annuity immediate of 1,000 a month with 3%
// compound COLA, valued at 2026-01-31: policy month 119 at the start,
// payment n in policy month n + 1, the last paid payment 117, in its tenth
// year (y 9). Under original the 1,000 is the first payment, so month 0
// (payment 118, y 9) pays 1,000 × 1.03⁹; under current it is the payment
// being paid today: months 0 and 1 pay 1,000 and month 2 (payment 120, on
// 2026-04-01, the first payment's tenth anniversary: y 10) 1,030.
func TestPaymentBasisCurrentCOLA(t *testing.T) {
	b := sexBasis(t, 0.01, 0.01)
	mp := spia(AnnuityLife, 0, 0)
	mp.IssueDate, mp.Annuity.COLARate = date(2016, 3, 1), 0.03
	r := spiaAt(t, mp, b, 24)
	if want := 1304.77; math.Abs(r.Annuity().PaymentAmount[0]-want) > 0.005 || !near(r.Annuity().PaymentAmount[0], 1000*math.Pow(1.03, 9), 1e-12) {
		t.Fatalf("original: month 0 pays %v, want %v", r.Annuity().PaymentAmount[0], want)
	}
	mp.Annuity.PaymentBasis = PaymentCurrent
	r = spiaAt(t, mp, b, 24)
	if p := r.Annuity().PaymentAmount; !near(p[0], 1000, 1e-12) || !near(p[1], 1000, 1e-12) || !near(p[2], 1030, 1e-12) {
		t.Fatalf("current: months 0, 1 and 2 pay %v, %v and %v, want 1,000, 1,000 and 1,030", p[0], p[1], p[2])
	}
}

// SURV: a joint 50% annuity with only the secondary alive. Original 1,000
// and current 500 both pay the survivor 500 a contract. With a cash refund
// and 60,000 paid to date on a 400,000 premium, a death in month 0 refunds
// 340,000, less the month's payment, made at its start, for either timing.
func TestPaymentBasisCurrentSurvivor(t *testing.T) {
	b := sexBasis(t, 0.05, 0.05)
	surv := func(payment float64, basis PaymentBasis, timing PaymentTiming) ModelPoint {
		mp := joint(spia(AnnuityLife, 0, 0), 0.5, ReduceOnAnyDeath)
		mp.IssueDate, mp.ModalPremium = date(2016, 3, 1), 400000
		mp.Annuity.Status, mp.Annuity.Payment, mp.Annuity.PaymentBasis, mp.Annuity.Timing = StatusSecondaryOnly, payment, basis, timing
		return mp
	}
	perContract := func(r Result, t int) float64 {
		a := r.Annuity()
		return a.SurvivorPayments[t] / a.SecondaryOnly[t] // paid to those in force at the month's start
	}
	for _, mp := range []ModelPoint{surv(1000, PaymentOriginal, PaymentImmediate), surv(500, PaymentCurrent, PaymentImmediate)} {
		r := spiaAt(t, mp, b, 12)
		if p := perContract(r, 0); !near(p, 500, 1e-12) {
			t.Fatalf("%s %v: month 0 pays %v a contract, want 500", mp.Annuity.PaymentBasis, mp.Annuity.Payment, p)
		}
	}
	for _, timing := range []PaymentTiming{PaymentImmediate, PaymentDue} {
		mp := surv(500, PaymentCurrent, timing)
		mp.Annuity.Refund, mp.Annuity.PaymentsToDate, mp.Annuity.PaymentsToDateGiven = RefundCash, 60000, true
		r := spiaAt(t, mp, b, 12)
		for m := 0; m < 2; m++ {
			paid := 60000 + 500*float64(m+1) // before month m, and month m's at its start
			a := r.Annuity()
			if want := a.SecondaryDeaths[m] * (400000 - paid); a.SecondaryDeaths[m] == 0 || !near(a.RefundLumpSums[m], want, 1e-9) {
				t.Fatalf("%s month %d: refunds %v, want %v", timing.label(), m, a.RefundLumpSums[m], want)
			}
		}
	}
}

func (p PaymentTiming) label() string { a := AnnuityTerms{Timing: p}; return a.TimingLabel() }

// The same contract read as original (1,250) and as current (1,326.125 =
// 1,250 × 1.03², the record SPCOLAC_F65_M in its third payment year at the
// valuation date) projects the same.
func TestPaymentBasisReexpression(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_spia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mp := spia(AnnuityLife, 0, 0)
	mp.ID, mp.Sex, mp.PolicyCount, mp.ModalPremium = "SPCOLAC_F65_M", assumptions.Female, 15, 260000
	mp.IssueDate, mp.Annuity.Payment, mp.Annuity.COLARate = date(2023, 7, 1), 1250, 0.03
	original := spiaAt(t, mp, b, 600)
	mp.Annuity.Payment, mp.Annuity.PaymentBasis = 1326.125, PaymentCurrent
	current := spiaAt(t, mp, b, 600)
	for m := range 600 {
		if !relNear(current.Flows.AnnuityPayments[m], original.Flows.AnnuityPayments[m], 1e-12) {
			t.Fatalf("month %d: current pays %v, original %v", m, current.Flows.AnnuityPayments[m], original.Flows.AnnuityPayments[m])
		}
	}
	if original.Flows.AnnuityPayments[0] == 0 || !relNear(current.PV.AnnuityPayments, original.PV.AnnuityPayments, 1e-12) {
		t.Fatalf("PV: current %v, original %v", current.PV.AnnuityPayments, original.PV.AnnuityPayments)
	}
}

// An annuity immediate's annual payments: the first falls due on the 1st of
// policy month 12, so the deaths of month 11 are in the deferral and paid
// the return of premium: 1,000 × (1 − q)¹¹ × q × premium × (1 + i)^(11.5/12),
// and the payment goes to the 1,000 × (1 − q)¹² in force at month 12's
// start. (A proof of this, on other inputs, dropped 272,680
// in month 11.) Month 12's deaths had the payment: no return of premium.
func TestDeferralROPBeforeFirstPayment(t *testing.T) {
	b := sexBasis(t, 0.02, 0.02)
	mp := spia(AnnuityLife, 0, 0)
	mp.PolicyCount, mp.Annuity.Frequency = 1000, Annual
	mp.Annuity.DeferralDeathBenefit, mp.Annuity.ROPInterest = DeferralReturnOfPremium, 0.03
	r := projectSPIA(t, mp, b, 24)
	q := r.Flows.QxMonthly[11]
	if q == 0 || r.Flows.QxMonthly[0] != q {
		t.Fatalf("monthly q %v in month 0, %v in month 11", r.Flows.QxMonthly[0], q)
	}
	want := 1000 * math.Pow(1-q, 11) * q * mp.ModalPremium * math.Pow(1.03, 11.5/12)
	if got := r.Annuity().DeferralDeathBenefits[11]; !near(got, want, 1e-9) || !near(r.Flows.DeathBenefits[11], want, 1e-9) {
		t.Fatalf("month 11: return of premium %v, want %v", got, want)
	}
	if got := r.Flows.AnnuityPayments[11]; got != 0 {
		t.Fatalf("month 11: paid %v, want none", got)
	}
	if got, want := r.Flows.AnnuityPayments[12], 1000*math.Pow(1-q, 12)*1000; !near(got, want, 1e-9) {
		t.Fatalf("month 12: paid %v, want %v", got, want)
	}
	if r.Flows.DeathBenefits[12] != 0 {
		t.Fatalf("month 12: death benefits %v after the first payment", r.Flows.DeathBenefits[12])
	}
}

// Given payments to date replace the schedule's, and an installment refund
// counts on from them, from the first payment in the projection.
func TestPaymentsToDateRefundPeriod(t *testing.T) {
	mp := spia(AnnuityLife, 0, 0) // an annuity immediate of 1,000 a month: payment n in policy month n + 1
	mp.Annuity.Refund, mp.Annuity.PaymentsToDateGiven = RefundInstallment, true
	for _, c := range []struct {
		toDate    float64
		payments  int // RefundPayments: payments 0 to 29 (policy months 1 to 30) came before the start
		remainder float64
	}{
		{40000, 30 + 60, 1000},
		{40500, 30 + 60, 500},
		{100000, 30, 0}, // repaid before the start
	} {
		mp.Annuity.PaymentsToDate = c.toDate
		s, err := mp.PaymentSchedule(31, 200)
		if err != nil {
			t.Fatal(err)
		}
		if s.RefundPayments != c.payments || s.RefundRemainder != c.remainder || s.PaidBefore[0] != c.toDate || s.PaidBefore[1] != c.toDate+1000 {
			t.Errorf("%v to date: %d refund payments, the last %v, paid before %v", c.toDate, s.RefundPayments, s.RefundRemainder, s.PaidBefore[:2])
		}
	}
}
