package projection

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// sexBasis is the shipped SPIA basis with a flat q for each sex, no
// improvement and a 5% discount rate.
func sexBasis(t *testing.T, qMale, qFemale float64) *assumptions.Basis {
	t.Helper()
	dir := t.TempDir()
	table := func(name string, q float64) string {
		var b strings.Builder
		b.WriteString("attained_age,rate\n")
		for a := 0; a <= 120; a++ {
			b.WriteString(strconv.Itoa(a) + "," + strconv.FormatFloat(q, 'g', -1, 64) + "\n")
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	src, err := os.ReadFile("../testdata/liability_assumptions_spia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	y := string(src[:strings.Index(string(src), "mortality:")]) + "mortality:\n  table:\n" +
		"    - {sex: male, value: " + table("m.csv", qMale) + "}\n" +
		"    - {sex: female, value: " + table("f.csv", qFemale) + "}\n" +
		"  scalar: 1.00\n  additive: 0.00\n  improvement: {rate: 0.00, type: generational, base_year: 2000}\n"
	p := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(p, []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// joint makes a model point joint with a female second life aged 62.
func joint(mp ModelPoint, survivor float64, reduce ReduceOn) ModelPoint {
	mp.Annuity.Joint, mp.Annuity.JointSex, mp.Annuity.JointIssueAge = true, assumptions.Female, 62
	mp.Annuity.SurvivorPct, mp.Annuity.ReduceOn = survivor, reduce
	return mp
}

func projectSPIA(t *testing.T, mp ModelPoint, b *assumptions.Basis, months int) Result {
	t.Helper()
	if err := checkRecord(mp, ProductSPIA); err != nil {
		t.Fatal(err)
	}
	r, err := Project(mp, b, Config{Product: ProductSPIA, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A second life that changes nothing gives the single-life annuity: a joint
// and 100% survivor annuity whose second life dies at once, and a contingent
// annuity (reduced on the primary's death) paying the survivor nothing
// whatever the second life does. A joint and 100% survivor annuity whose
// second life never dies pays every contract for ever.
func TestJointReducesToSingleLife(t *testing.T) {
	single := projectSPIA(t, spia(AnnuityLife, 0, 0), sexBasis(t, 0.04, 0), 240)
	for _, c := range []struct {
		mp      ModelPoint
		qFemale float64
	}{
		{joint(spia(AnnuityLife, 0, 0), 1, ReduceOnAnyDeath), 1},
		{joint(spia(AnnuityLife, 0, 0), 0, ReduceOnPrimaryDeath), 0},
		{joint(spia(AnnuityLife, 0, 0), 0, ReduceOnPrimaryDeath), 0.3},
	} {
		r := projectSPIA(t, c.mp, sexBasis(t, 0.04, c.qFemale), 240)
		for m := 0; m < 240; m++ {
			if !near(r.Flows.AnnuityPayments[m], single.Flows.AnnuityPayments[m], 1e-9) {
				t.Fatalf("%v %q, second life q %v, month %d: paid %v, single life %v", c.mp.Annuity.SurvivorPct, c.mp.Annuity.ReduceOn, c.qFemale, m,
					r.Flows.AnnuityPayments[m], single.Flows.AnnuityPayments[m])
			}
		}
		if !near(r.PV.AnnuityPayments, single.PV.AnnuityPayments, 1e-6) {
			t.Fatalf("PV %v, single life %v", r.PV.AnnuityPayments, single.PV.AnnuityPayments)
		}
	}
	r := projectSPIA(t, joint(spia(AnnuityLife, 0, 0), 1, ReduceOnAnyDeath), sexBasis(t, 0.04, 0), 240)
	for m := 1; m < 240; m++ { // an annuity immediate: the first payment in month 1
		if !near(r.Flows.AnnuityPayments[m], 10*1000, 1e-9) || r.Annuity().SecondaryDeaths[m] != 0 {
			t.Fatalf("immortal second life, month %d: paid %v", m, r.Flows.AnnuityPayments[m])
		}
	}
	// A contingent annuity paying the survivor half, with an immortal second
	// life: the full payment while the primary lives, half to every contract
	// whose primary has died.
	r = projectSPIA(t, joint(spia(AnnuityLife, 0, 0), 0.5, ReduceOnPrimaryDeath), sexBasis(t, 0.04, 0), 240)
	qm := 1 - math.Pow(1-0.04, 1.0/12)
	for m := 1; m < 240; m++ {
		alive := 10 * math.Pow(1-qm, float64(m)) // primaries alive at the start of month m
		if want := (alive + 0.5*(10-alive)) * 1000; !near(r.Flows.AnnuityPayments[m], want, 1e-9) {
			t.Fatalf("contingent month %d: paid %v, want %v", m, r.Flows.AnnuityPayments[m], want)
		}
	}
}

// Annuity returns the result's payout annuity columns.
func (r Result) Annuity() *AnnuityFlows { return r.Flows.Annuity }

// Two independent lives: each month's transitions between the states
// account for every contract, and a 50% joint and survivor annuity pays the
// full payment to both alive and half to one.
func TestJointStateTransitions(t *testing.T) {
	b := sexBasis(t, 0.05, 0.03)
	mp := joint(spia(AnnuityLife, 0, 0), 0.5, ReduceOnAnyDeath)
	mp.Annuity.Frequency = Quarterly
	r := projectSPIA(t, mp, b, 120)
	f, a := r.Flows, r.Annuity()
	q1, q2 := 1-math.Pow(0.95, 1.0/12), 1-math.Pow(0.97, 1.0/12)
	for m := 0; m+1 < 120; m++ {
		both, p, s := a.BothAlive[m], a.PrimaryOnly[m], a.SecondaryOnly[m]
		if !near(f.InForce[m], both+p+s, 1e-9) || !near(f.QxMonthly[m], q1, 1e-15) || !near(a.SecondaryQxMonth[m], q2, 1e-15) {
			t.Fatalf("month %d: in force %v, states %v %v %v", m, f.InForce[m], both, p, s)
		}
		if !near(a.BothAlive[m+1], both*(1-q1)*(1-q2), 1e-9) ||
			!near(a.PrimaryOnly[m+1], p*(1-q1)+both*q2*(1-q1), 1e-9) ||
			!near(a.SecondaryOnly[m+1], s*(1-q2)+both*q1*(1-q2), 1e-9) {
			t.Fatalf("month %d: transitions do not match", m)
		}
		if ended := both*q1*q2 + p*q1 + s*q2; !near(f.InForce[m]-f.InForce[m+1], ended, 1e-9) {
			t.Fatalf("month %d: %v contracts left, want %v", m, f.InForce[m]-f.InForce[m+1], ended)
		}
		if !near(a.PrimaryDeaths[m], (both+p)*q1, 1e-9) || !near(a.SecondaryDeaths[m], (both+s)*q2, 1e-9) ||
			!near(f.Deaths[m], a.PrimaryDeaths[m]+a.SecondaryDeaths[m], 1e-12) {
			t.Fatalf("month %d: deaths %v %v", m, a.PrimaryDeaths[m], a.SecondaryDeaths[m])
		}
		want := 0.0
		if m > 0 && m%3 == 0 { // paid to those alive at the month's start
			want = (both + 0.5*(p+s)) * 1000
		}
		if !near(f.AnnuityPayments[m], want, 1e-9) {
			t.Fatalf("month %d: paid %v, want %v", m, f.AnnuityPayments[m], want)
		}
		if survivor := 0.5 * (p + s) * 1000; want > 0 && !near(a.SurvivorPayments[m], survivor, 1e-9) {
			t.Fatalf("month %d: survivor payments %v, want %v", m, a.SurvivorPayments[m], survivor)
		}
	}
	// A survivor paid nothing is not kept in force: the first death ends
	// the contract.
	mp = joint(spia(AnnuityLife, 0, 0), 0, ReduceOnAnyDeath)
	r = projectSPIA(t, mp, b, 24)
	for m := 0; m < 24; m++ {
		if r.Annuity().PrimaryOnly[m] != 0 || r.Annuity().SecondaryOnly[m] != 0 {
			t.Fatalf("month %d: survivors kept in force with nothing to pay", m)
		}
	}
	if want := 10 * math.Pow((1-q1)*(1-q2), 24); !near(r.EndInForce, want, 1e-9) {
		t.Fatalf("end in force %v, want %v", r.EndInForce, want)
	}
}

// In a joint annuity's certain period, every contract is paid in full
// whoever has died; after it, survivors get their share.
func TestJointCertainPeriod(t *testing.T) {
	b := sexBasis(t, 0.05, 0.05)
	r := projectSPIA(t, joint(spia(AnnuityCertainTemporary, 2, 3), 0.6, ReduceOnAnyDeath), b, 80)
	f, a := r.Flows, r.Annuity()
	for m := 0; m < 80; m++ {
		var want float64
		switch {
		case m == 0: // an annuity immediate: payments in months 1 to 60
		case m <= 24:
			want = 10 * 1000
			if !near(f.InForce[m]+f.CertainInForce[m], 10, 1e-9) {
				t.Fatalf("month %d: contracts %v + %v", m, f.InForce[m], f.CertainInForce[m])
			}
		case m <= 60:
			want = (a.BothAlive[m] + 0.6*(a.PrimaryOnly[m]+a.SecondaryOnly[m])) * 1000
		}
		if !near(f.AnnuityPayments[m], want, 1e-9) {
			t.Fatalf("month %d: paid %v, want %v", m, f.AnnuityPayments[m], want)
		}
	}
	if f.InForce[61] != 0 || r.EndInForce != 0 || f.QxMonthly[60] != 0 {
		t.Fatalf("contracts or mortality after the last payment")
	}
}

// pvTotal is the PV of every benefit: payments and death benefits.
func pvTotal(r Result) float64 { return r.PV.AnnuityPayments + r.PV.DeathBenefits }

// A cash refund pays premium − payments made to date on death; an
// installment refund pays the same amount by continuing the payments, so
// later: PV none < installment < cash.
func TestRefunds(t *testing.T) {
	b := sexBasis(t, 0.06, 0.06)
	mp := spia(AnnuityLife, 0, 0)
	mp.ModalPremium = 100000
	none := projectSPIA(t, mp, b, 360)
	mp.Annuity.Refund = RefundCash
	cash := projectSPIA(t, mp, b, 360)
	mp.Annuity.Refund = RefundInstallment
	inst := projectSPIA(t, mp, b, 360)
	if !(pvTotal(none) < pvTotal(inst) && pvTotal(inst) < pvTotal(cash)) {
		t.Fatalf("PVs none %v, installment %v, cash %v", pvTotal(none), pvTotal(inst), pvTotal(cash))
	}
	// Cash: the deaths in month m are refunded 100,000 − 1,000 × m (the m
	// payments made at the start of months 1..m).
	for m := 0; m < 360; m++ {
		want := cash.Flows.Deaths[m] * math.Max(0, 100000-1000*float64(m))
		if !near(cash.Flows.DeathBenefits[m], want, 1e-6) || !near(cash.Annuity().RefundLumpSums[m], want, 1e-6) {
			t.Fatalf("cash refund month %d: %v, want %v", m, cash.Flows.DeathBenefits[m], want)
		}
	}
	// Installment: the dead are paid to the 100th payment (month 100), then
	// the group expires.
	a, f := inst.Annuity(), inst.Flows
	dead := 0.0
	for m := 0; m < 360; m++ {
		if !near(a.RefundInForce[m], dead, 1e-9) {
			t.Fatalf("month %d: refund group %v, want %v", m, a.RefundInForce[m], dead)
		}
		pay := 0.0
		if m > 0 {
			pay = (f.InForce[m] + dead) * 1000 // to those alive at the month's start, and the dead
		}
		if !near(f.AnnuityPayments[m], pay, 1e-9) || f.DeathBenefits[m] != 0 {
			t.Fatalf("installment month %d: paid %v, want %v", m, f.AnnuityPayments[m], pay)
		}
		if m < 100 {
			dead += f.Deaths[m]
		}
		if m == 100 {
			if !near(f.Expiries[m], dead, 1e-9) {
				t.Fatalf("refund group expiry %v, want %v", f.Expiries[m], dead)
			}
			dead = 0
		}
	}
}

// An annuity due's payments are an annuity immediate's k months earlier
// (both are paid at τ of the policy month they fall due in), so a certain
// annuity's PV is (1 + i)^(k/12) times larger.
func TestDueVsImmediate(t *testing.T) {
	b := sexBasis(t, 0.05, 0.05)
	for _, freq := range []PremiumMode{Monthly, Quarterly, Annual} {
		mp := spia(AnnuityCertain, 10, 0)
		mp.Annuity.Frequency = freq
		immediate := projectSPIA(t, mp, b, 150)
		mp.Annuity.Timing = PaymentDue
		due := projectSPIA(t, mp, b, 150)
		k := float64(freq.MonthsBetweenPayments())
		if want := immediate.PV.AnnuityPayments * math.Pow(1.05, k/12); !near(due.PV.AnnuityPayments, want, 1e-6) {
			t.Errorf("%s: annuity due PV %v, want %v", freq, due.PV.AnnuityPayments, want)
		}
	}
	// A life annuity due pays those alive at the start of the month.
	mp := spia(AnnuityLife, 0, 0)
	mp.Annuity.Timing = PaymentDue
	r := projectSPIA(t, mp, b, 24)
	for m := 0; m < 24; m++ {
		if !near(r.Flows.AnnuityPayments[m], r.Flows.InForce[m]*1000, 1e-9) {
			t.Fatalf("month %d: paid %v to %v in force", m, r.Flows.AnnuityPayments[m], r.Flows.InForce[m])
		}
	}
}

// A deferred income annuity with a return of premium death benefit at 0%
// pays the premium for every death before the first payment (paid at the
// start of its month, before that month's deaths), then nothing.
func TestDeferralReturnOfPremium(t *testing.T) {
	b := sexBasis(t, 0.02, 0.02)
	mp := spia(AnnuityLife, 0, 0)
	mp.IssueAge, mp.IssueDate = 55, date(2026, 1, 1)
	mp.Annuity.FirstPaymentDate, mp.Annuity.DeferralDeathBenefit = date(2036, 1, 1), DeferralReturnOfPremium
	if err := checkRecord(mp, ProductSPIA); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Product: ProductSPIA, HorizonMonths: 180, ValuationDate: date(2026, 1, 31)}
	r, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	// Duration 1 at the start; the first payment is on 2036-01-01, the 1st
	// of policy month 120 (projection month 119).
	for m := 0; m < 180; m++ {
		want := 0.0
		if m <= 118 {
			want = f.Deaths[m] * 100000
		}
		if !near(f.DeathBenefits[m], want, 1e-6) || !near(r.Annuity().DeferralDeathBenefits[m], want, 1e-6) {
			t.Fatalf("month %d: death benefits %v, want %v", m, f.DeathBenefits[m], want)
		}
		if f.Deaths[m] == 0 {
			t.Fatalf("month %d: no deaths in a life annuity", m)
		}
		if (m >= 119) != (f.AnnuityPayments[m] > 0) {
			t.Fatalf("month %d: paid %v", m, f.AnnuityPayments[m])
		}
	}
	// With interest: premium × (1.03)^((m + 0.5)/12) at policy month m.
	mp.Annuity.ROPInterest = 0.03
	if r, err = Project(mp, b, cfg); err != nil {
		t.Fatal(err)
	}
	if want := r.Flows.Deaths[10] * 100000 * math.Pow(1.03, 11.5/12); !near(r.Flows.DeathBenefits[10], want, 1e-6) {
		t.Fatalf("ROP with interest %v, want %v", r.Flows.DeathBenefits[10], want)
	}
}

// An annuitant who died before the valuation date is paid what is left of
// the certain period, then the contract expires; a deceased annuitant with
// nothing left is an error.
func TestDeceasedAtValuation(t *testing.T) {
	b := sexBasis(t, 0.05, 0.05)
	mp := spia(AnnuityCertainTemporary, 10, 10)
	mp.DurationMonths, mp.Annuity.Status = 24, StatusDeceased
	r := projectSPIA(t, mp, b, 200)
	f := r.Flows
	for m := 0; m < 200; m++ {
		want := 0.0
		if m < 97 { // the certain payments in policy months 24 to 120
			want = 10 * 1000
		}
		if f.AnnuityPayments[m] != want || f.InForce[m] != 0 || f.Deaths[m] != 0 {
			t.Fatalf("month %d: paid %v to %v alive", m, f.AnnuityPayments[m], f.InForce[m])
		}
	}
	if f.Expiries[96] != 10 || f.CertainInForce[96] != 10 || r.EndInForce != 0 {
		t.Fatalf("expiries %v", f.Expiries[96])
	}
	mp.DurationMonths = 130
	if _, err := Project(mp, b, Config{Product: ProductSPIA, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "no certain or installment refund payment is left") {
		t.Fatalf("err = %v", err)
	}
	// A survivor at the valuation date: only the secondary alive, paid her
	// share from the first payment, in month 1.
	j := joint(spia(AnnuityLife, 0, 0), 0.5, ReduceOnAnyDeath)
	j.Annuity.Status = StatusSecondaryOnly
	r = projectSPIA(t, j, b, 12)
	if r.Annuity().SecondaryOnly[0] != 10 || r.Annuity().BothAlive[0] != 0 || !near(r.Flows.AnnuityPayments[1], 10*(1-r.Annuity().SecondaryQxMonth[0])*500, 1e-9) {
		t.Fatalf("secondary only: %v paid", r.Flows.AnnuityPayments[1])
	}
}

// A temporary annuity pays survivors for its term, then expires.
func TestTemporaryAnnuity(t *testing.T) {
	b := sexBasis(t, 0.05, 0.05)
	r := projectSPIA(t, spia(AnnuityTemporary, 0, 5), b, 80)
	f := r.Flows
	qm := 1 - math.Pow(0.95, 1.0/12)
	for m := 0; m < 80; m++ {
		want := 0.0
		if m >= 1 && m <= 60 { // an annuity immediate: months 1 to 60, to those alive at the start
			want = 10 * math.Pow(1-qm, float64(m)) * 1000
		}
		if !near(f.AnnuityPayments[m], want, 1e-9) {
			t.Fatalf("month %d: paid %v, want %v", m, f.AnnuityPayments[m], want)
		}
	}
	if !near(f.Expiries[60], 10*math.Pow(1-qm, 60), 1e-9) || r.EndInForce != 0 {
		t.Fatalf("expiries %v", f.Expiries[60])
	}
}

func TestAnnuityOptionValidation(t *testing.T) {
	life := func(f func(*ModelPoint)) ModelPoint {
		mp := spia(AnnuityLife, 0, 0)
		f(&mp)
		return mp
	}
	cases := map[string]struct {
		mp      ModelPoint
		wantErr string
	}{
		"temporary without years": {spia(AnnuityTemporary, 0, 0), "temporary annuity needs temporary_years"},
		"temporary with certain":  {spia(AnnuityTemporary, 5, 5), "no certain_years"},
		"joint certain":           {joint(spia(AnnuityCertain, 5, 0), 1, ReduceOnAnyDeath), "certain annuity takes no second life"},
		"survivor single":         {life(func(m *ModelPoint) { m.Annuity.SurvivorPct = 0.5 }), "survivor_pct needs a second life"},
		"reduce single":           {life(func(m *ModelPoint) { m.Annuity.ReduceOn = ReduceOnPrimaryDeath }), "reduce_on needs a second life"},
		"survivor range":          {joint(spia(AnnuityLife, 0, 0), 1.5, ReduceOnAnyDeath), "outside [0, 1]"},
		"status single":           {life(func(m *ModelPoint) { m.Annuity.Status = StatusPrimaryOnly }), "needs a second life"},
		"cola":                    {life(func(m *ModelPoint) { m.Annuity.COLARate = -1 }), "cola_rate"},
		"simple cola":             {life(func(m *ModelPoint) { m.Annuity.COLARate, m.Annuity.COLAType = -0.01, COLASimple }), "simple cola_rate"},
		"refund and certain": {func() ModelPoint {
			m := spia(AnnuityCertainTemporary, 5, 5)
			m.Annuity.Refund = RefundCash
			return m
		}(), "choose one guarantee"},
		"payments to date without a refund": {func() ModelPoint {
			m := joint(spia(AnnuityLife, 0, 0), 1, ReduceOnAnyDeath)
			m.Annuity.Status, m.Annuity.PaymentsToDate, m.Annuity.PaymentsToDateGiven = StatusPrimaryOnly, 1000, true
			return m
		}(), "payments_to_date is read only with a refund_type"},
		"payments to date missing, current": {func() ModelPoint {
			m := spia(AnnuityLife, 0, 0)
			m.Annuity.Refund, m.Annuity.PaymentBasis = RefundInstallment, PaymentCurrent
			return m
		}(), "payment_basis current needs payments_to_date"},
		"payments to date missing": {func() ModelPoint {
			m := joint(spia(AnnuityLife, 0, 0), 0.5, ReduceOnAnyDeath)
			m.Annuity.Refund, m.Annuity.Status = RefundCash, StatusSecondaryOnly
			return m
		}(), "needs payments_to_date"},
		"rop interest alone":          {life(func(m *ModelPoint) { m.Annuity.ROPInterest = 0.02 }), "rop_interest needs deferral_death_benefit"},
		"first payment no issue date": {life(func(m *ModelPoint) { m.Annuity.FirstPaymentDate = date(2030, 1, 1) }), "needs an issue_date"},
		"on life insurance": {ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1, PremiumMode: Single, PayYears: 1,
			Annuity: AnnuityTerms{Timing: PaymentDue}}, "does not take payment_timing"},
	}
	for name, c := range cases {
		product := ProductSPIA
		if c.mp.Annuity.Form == "" {
			product = ProductWholeLife
		}
		if err := checkRecord(c.mp, product); err == nil || !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%s: err = %v, want mention of %q", name, err, c.wantErr)
		}
	}
}

// sum adds up a column.
func sum(x []float64) float64 {
	s := 0.0
	for _, v := range x {
		s += v
	}
	return s
}

// A refund on a joint annuity whose survivor payment is reduced follows each
// survivor cohort's own payments made to date. Run off by heavy mortality:
// a cash and an installment refund pay the same amounts, the installment
// later, and every contract gets back at least its premium. Close to a 100%
// survivor payment it is the unreduced annuity (which needs no cohorts).
func TestReducedJointRefunds(t *testing.T) {
	b := sexBasis(t, 0.5, 0.45)
	mp := joint(spia(AnnuityLife, 0, 0), 0.5, ReduceOnAnyDeath)
	mp.ModalPremium = 100000
	none := projectSPIA(t, mp, b, 600)
	mp.Annuity.Refund = RefundCash
	cash := projectSPIA(t, mp, b, 600)
	mp.Annuity.Refund = RefundInstallment
	inst := projectSPIA(t, mp, b, 600)
	if !(pvTotal(none) < pvTotal(inst) && pvTotal(inst) < pvTotal(cash)) {
		t.Fatalf("PVs none %v, installment %v, cash %v", pvTotal(none), pvTotal(inst), pvTotal(cash))
	}
	if inst.EndInForce > 1e-9 || cash.EndInForce > 1e-9 {
		t.Fatalf("not run off: %v, %v", inst.EndInForce, cash.EndInForce)
	}
	cashTotal := sum(cash.Flows.AnnuityPayments) + sum(cash.Flows.DeathBenefits)
	instTotal := sum(inst.Flows.AnnuityPayments) + sum(inst.Flows.DeathBenefits)
	if !near(cashTotal, instTotal, 1e-6) || cashTotal < 10*100000 || sum(inst.Flows.DeathBenefits) != 0 {
		t.Fatalf("nominal totals: cash %v, installment %v", cashTotal, instTotal)
	}
	if sum(inst.Annuity().RefundPayments) <= 0 || sum(inst.Annuity().SurvivorPayments) <= 0 {
		t.Fatalf("no refund or survivor payments")
	}
	// Continuity with the unreduced annuity.
	for _, r := range []RefundType{RefundCash, RefundInstallment} {
		near1 := joint(spia(AnnuityLife, 0, 0), 1-1e-9, ReduceOnAnyDeath)
		near1.ModalPremium, near1.Annuity.Refund = 100000, r
		full := near1
		full.Annuity.SurvivorPct = 1
		a, c := projectSPIA(t, near1, b, 600), projectSPIA(t, full, b, 600)
		if !near(pvTotal(a), pvTotal(c), 1e-4) {
			t.Fatalf("%s: survivor 1 − 1e-9 PV %v, survivor 1 PV %v", r, pvTotal(a), pvTotal(c))
		}
	}
}

// A survivor at the valuation date carries the payments_to_date given: a
// cash refund on her death returns the premium less those and her half
// payments since.
func TestSurvivorPaymentsToDate(t *testing.T) {
	b := sexBasis(t, 0.05, 0.05)
	mp := joint(spia(AnnuityLife, 0, 0), 0.5, ReduceOnAnyDeath)
	mp.ModalPremium, mp.Annuity.Refund, mp.Annuity.Status = 100000, RefundCash, StatusSecondaryOnly
	mp.Annuity.PaymentsToDate, mp.Annuity.PaymentsToDateGiven = 60000, true
	r := projectSPIA(t, mp, b, 120)
	for m := 0; m < 120; m++ {
		want := r.Flows.Deaths[m] * math.Max(0, 40000-500*float64(m))
		if !near(r.Flows.DeathBenefits[m], want, 1e-6) {
			t.Fatalf("month %d: cash refund %v, want %v", m, r.Flows.DeathBenefits[m], want)
		}
	}
	// Dead at the valuation date with an installment refund: 61,500 paid,
	// so 38 payments of 1,000 (months 1 to 38) and a last of 500.
	mp.Annuity.Refund, mp.Annuity.Status, mp.Annuity.PaymentsToDate = RefundInstallment, StatusDeceased, 61500
	r = projectSPIA(t, mp, b, 60)
	for m := 0; m < 60; m++ {
		want := 0.0
		switch {
		case m == 0:
		case m <= 38:
			want = 10 * 1000
		case m == 39:
			want = 10 * 500
		}
		if !near(r.Flows.AnnuityPayments[m], want, 1e-9) || !near(r.Annuity().RefundPayments[m], want, 1e-9) {
			t.Fatalf("month %d: paid %v, want %v", m, r.Flows.AnnuityPayments[m], want)
		}
	}
	if r.Flows.Expiries[39] != 10 || r.EndInForce != 0 {
		t.Fatalf("expiries %v", r.Flows.Expiries[39])
	}
}

// A deferred income annuity can have both a return of premium before its
// first payment and a certain period after it: a death in the deferral
// pays the premium back and ends the contract, a death after the first
// payment leaves the certain payments. A certain-only form applies
// mortality in the deferral for the return of premium, and only there.
func TestDeferralReturnOfPremiumWithCertainPeriod(t *testing.T) {
	b := sexBasis(t, 0.02, 0.02)
	cfg := Config{Product: ProductSPIA, HorizonMonths: 300, ValuationDate: date(2026, 1, 31)}
	for _, form := range []AnnuityForm{AnnuityCertainTemporary, AnnuityCertain} {
		mp := spia(form, 10, 0)
		if form == AnnuityCertainTemporary {
			mp.Annuity.TemporaryYears = 5
		}
		mp.IssueDate = date(2026, 1, 1)
		mp.Annuity.FirstPaymentDate, mp.Annuity.DeferralDeathBenefit = date(2031, 1, 1), DeferralReturnOfPremium
		if err := checkRecord(mp, ProductSPIA); err != nil {
			t.Fatal(err)
		}
		r, err := Project(mp, b, cfg)
		if err != nil {
			t.Fatal(err)
		}
		f := r.Flows
		// Duration 1; the first payment is on 2031-01-01, the 1st of policy
		// month 60 (projection month 59), before that month's deaths: the
		// deaths of months up to 58 are paid the return of premium; the
		// last certain one is in projection month 178.
		for m := 0; m < 300; m++ {
			deferral := m <= 58
			if want := f.Deaths[m] * 100000; deferral && (f.Deaths[m] == 0 || !near(f.DeathBenefits[m], want, 1e-6)) {
				t.Fatalf("%s month %d: deaths %v, death benefits %v", form, m, f.Deaths[m], f.DeathBenefits[m])
			}
			if deferral && f.CertainInForce[m] != 0 {
				t.Fatalf("%s month %d: deferral deaths kept for the certain period", form, m)
			}
			if !deferral && f.DeathBenefits[m] != 0 {
				t.Fatalf("%s month %d: death benefit after the first payment", form, m)
			}
			if form == AnnuityCertain && !deferral && f.Deaths[m] != 0 {
				t.Fatalf("certain month %d: mortality after the deferral", m)
			}
		}
		alive := f.InForce[59] // alive at the first payment
		if form == AnnuityCertainTemporary {
			// In the certain period the dead are paid on: every contract
			// alive at the first payment is paid to its end.
			if !near(f.InForce[100]+f.CertainInForce[100], alive, 1e-9) || f.CertainInForce[100] == 0 {
				t.Fatalf("certain period: %v + %v, want %v", f.InForce[100], f.CertainInForce[100], alive)
			}
		} else if !near(f.AnnuityPayments[100], alive*1000, 1e-9) {
			t.Fatalf("certain form paid %v, want %v", f.AnnuityPayments[100], alive*1000)
		}
	}
}
