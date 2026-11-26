package projection

// SPEC_39: the in-force date conventions. Every in-force issue date is
// effective on the 1st of its issue month (a record issued on the valuation
// date is a new sale and keeps its date), annuity first payment dates are
// snapped to the 1st of their month, and the in-force record is as at the
// valuation date: what fell due in a policy month that began on or before it
// (below PaidMonths) is in the record; what falls due later, the projection
// start included, is projected. One closed-form test per fix.

import (
	"errors"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The snap, UL (finding UL E1): issued 2024-01-15, valued 2026-12-31, an
// account value of 50 and an annual premium of 4,000. Effective 2024-01-01,
// its third anniversary is the projection start, so it pays 4,000 in month
// 1 and stays in force, as the same record issued 2024-01-01 does. (Before
// the snap its policy month in progress, begun 2026-12-15, was charged with
// no premium and it lapsed in month 1.)
func TestSnapUL(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	cfg := Config{Product: ProductUL, HorizonMonths: 24, ValuationDate: date(2026, 12, 31)}
	project := func(issue time.Time) Result {
		mp := ulPoint(0, 50)
		mp.IssueDate, mp.ModalPremium = issue, 4000
		r, err := Project(mp, b, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	mid, first := project(date(2024, 1, 15)), project(date(2024, 1, 1))
	if mid.ModelPoint.DurationMonths != 36 || mid.ModelPoint.PaidMonths != 36 {
		t.Fatalf("duration %d, paid %d; want 36, 36", mid.ModelPoint.DurationMonths, mid.ModelPoint.PaidMonths)
	}
	if f := mid.Flows; f.Premiums[0] != 10*4000 || f.InForce[1] != 10 || f.Lapses[0] != 0 {
		t.Fatalf("month 1: premiums %v, lapses %v, in force at month 2 %v; want 40,000, 0, 10", f.Premiums[0], f.Lapses[0], f.InForce[1])
	}
	if mid.PV != first.PV {
		t.Fatalf("issued 2024-01-15: PV %+v; issued 2024-01-01: %+v", mid.PV, first.PV)
	}
}

// The snap in a short month (finding Term B1): a monthly term premium,
// issued 2025-08-31 and valued 2026-04-30, effective 2025-08-01: 9 months
// paid, none charged twice, the 111 left of 10 years projected, and its PV
// of premiums equal to the 2025-08-01 record's.
func TestSnapShortMonthTerm(t *testing.T) {
	b := loadBasisFile(t, "../testdata/liability_assumptions_term.yaml")
	e, err := NewEngine(b, Config{Product: ProductTerm, HorizonMonths: 600, ValuationDate: date(2026, 4, 30)})
	if err != nil {
		t.Fatal(err)
	}
	project := func(issue time.Time) Result {
		mp := ModelPoint{ID: "B1", PlanCode: "T10", Sex: assumptions.Male, IssueAge: 40, IssueDate: issue, Face: 100000, PolicyCount: 1,
			PremiumMode: Monthly, PayYears: 10, ModalPremium: 60, UWClass: assumptions.Standard, Smoker: assumptions.Nonsmoker,
			Traditional: TraditionalTerms{CoverageYears: 10}}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	last, first := project(date(2025, 8, 31)), project(date(2025, 8, 1))
	n := 0
	for _, p := range last.Flows.Premiums {
		if p > 0 {
			n++
		}
	}
	if last.ModelPoint.DurationMonths != 9 || last.ModelPoint.PaidMonths != 9 || n != 111 {
		t.Fatalf("duration %d, paid %d, %d premiums projected; want 9, 9, 111", last.ModelPoint.DurationMonths, last.ModelPoint.PaidMonths, n)
	}
	if last.PV.Premiums != first.PV.Premiums || last.PV != first.PV {
		t.Fatalf("PV premiums %v issued 2025-08-31, %v issued 2025-08-01", last.PV.Premiums, first.PV.Premiums)
	}
}

// spiaDated projects a payout annuity issued on issue at a valuation date,
// with its schedule as the engine built it.
func spiaDated(t *testing.T, mp ModelPoint, issue, valuation time.Time, months int) (Result, PaymentSchedule) {
	t.Helper()
	mp.IssueDate = issue
	if err := checkRecord(mp, ProductSPIA); err != nil {
		t.Fatal(err)
	}
	r, err := Project(mp, sexBasis(t, 0.01, 0.01), Config{Product: ProductSPIA, HorizonMonths: months, ValuationDate: valuation})
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.ModelPoint.PaymentSchedule(r.ModelPoint.DurationMonths, months)
	if err != nil {
		t.Fatal(err)
	}
	return r, s
}

// dueAt lists the projection months a payment is projected in.
func dueAt(r Result) []int {
	var out []int
	for t, d := range r.Flows.AnnuityDue {
		if d {
			out = append(out, t)
		}
	}
	return out
}

// An annuity immediate pays in policy months k, 2k, …: the payment due on
// the 1st of a month is in the policy month starting then. Annual, issued
// 2015-01-01 and valued 2026-12-31 with a cash refund: 11 payments to date
// (2016-01-01 to 2026-01-01), the 2027-01-01 payment in projection month 1
// and the next in month 13; a death in month 1 is refunded the premium less
// the 12 payments made by then. Monthly, issued 2015-03-01: 141 payments to
// date and one in every projection month from month 1.
func TestSPIAImmediateByPolicyMonth(t *testing.T) {
	val := date(2026, 12, 31)
	mp := spia(AnnuityLife, 0, 0)
	mp.Annuity.Frequency, mp.Annuity.Refund = Annual, RefundCash
	r, s := spiaDated(t, mp, date(2015, 1, 1), val, 24)
	if got := dueAt(r); !equalInts(got, []int{0, 12}) || s.PaidBefore[0] != 11*1000 {
		t.Fatalf("annual: payments in projection months %v (from 0), %v paid to date; want [0 12] and 11,000", got, s.PaidBefore[0])
	}
	if want := r.Flows.Deaths[0] * (100000 - 12*1000); r.Flows.Deaths[0] == 0 || !near(r.Annuity().RefundLumpSums[0], want, 1e-9) {
		t.Fatalf("month 1 cash refunds %v, want %v", r.Annuity().RefundLumpSums[0], want)
	}

	mp = spia(AnnuityLife, 0, 0)
	r, s = spiaDated(t, mp, date(2015, 3, 1), val, 24)
	if len(dueAt(r)) != 24 || s.PaidBefore[0] != 141*1000 || r.ModelPoint.DurationMonths != 142 || r.ModelPoint.PaidMonths != 142 {
		t.Fatalf("monthly: %d payments in 24 months, %v paid to date, duration %d, paid %d; want 24, 141,000, 142, 142",
			len(dueAt(r)), s.PaidBefore[0], r.ModelPoint.DurationMonths, r.ModelPoint.PaidMonths)
	}
}

// An annuity due pays in policy months 0, k, 2k, …: monthly, issued
// 2015-03-01 and valued 2026-12-31, 142 payments to date and one in month
// 1, as before the rule. Issued 2026-12-15, effective 2026-12-01, the
// December payment was made at issue: month 1 pays January's, not
// December's again.
func TestSPIADueByPolicyMonth(t *testing.T) {
	val := date(2026, 12, 31)
	mp := spia(AnnuityLife, 0, 0)
	mp.Annuity.Timing = PaymentDue
	r, s := spiaDated(t, mp, date(2015, 3, 1), val, 24)
	if len(dueAt(r)) != 24 || s.PaidBefore[0] != 142*1000 {
		t.Fatalf("%d payments in 24 months, %v paid to date; want 24 and 142,000", len(dueAt(r)), s.PaidBefore[0])
	}
	r, s = spiaDated(t, mp, date(2026, 12, 15), val, 24)
	if r.ModelPoint.DurationMonths != 1 || r.ModelPoint.PaidMonths != 1 || s.PaidBefore[0] != 1000 || s.PaidBefore[1] != 2000 || len(dueAt(r)) != 24 {
		t.Fatalf("issued 2026-12-15: duration %d, paid %d, paid to date %v then %v, %d payments in 24 months; want 1, 1, 1,000, 2,000, 24",
			r.ModelPoint.DurationMonths, r.ModelPoint.PaidMonths, s.PaidBefore[0], s.PaidBefore[1], len(dueAt(r)))
	}
}

// A mid-month valuation, 2026-12-15, of an annuity immediate of 1,000 a
// month issued 2015-03-01: projection month 1 is policy month 141, begun
// 2026-12-01, whose payment was made (141 to date); the 2027-01-01 payment,
// policy month 142, is projected in month 2, and none is made twice.
func TestSPIAMidMonthValuation(t *testing.T) {
	mp := spia(AnnuityLife, 0, 0)
	r, s := spiaDated(t, mp, date(2015, 3, 1), date(2026, 12, 15), 24)
	if r.ModelPoint.DurationMonths != 141 || r.ModelPoint.PaidMonths != 142 {
		t.Fatalf("duration %d, paid %d; want 141, 142", r.ModelPoint.DurationMonths, r.ModelPoint.PaidMonths)
	}
	if got := dueAt(r); got[0] != 1 || len(got) != 23 || s.PaidBefore[0] != 141*1000 || s.PaidBefore[1] != 141*1000 || s.PaidBefore[2] != 142*1000 {
		t.Fatalf("payments in projection months %v (from 0), paid to date %v, %v, %v; want from month 1 (from 0), 141,000, 141,000, 142,000",
			got[:2], s.PaidBefore[0], s.PaidBefore[1], s.PaidBefore[2])
	}
}

// A first payment date is snapped to the 1st of its month: a deferred
// income annuity issued 2026-01-01 with a first payment on 2030-06-17 pays
// first in the policy month starting 2030-06-01 (policy month 53, projection
// month 53), for either timing; the record read from a file carries the
// snapped date.
func TestFirstPaymentDateSnapped(t *testing.T) {
	for _, timing := range []PaymentTiming{PaymentImmediate, PaymentDue} {
		mp := spia(AnnuityLife, 0, 0)
		mp.Annuity.Timing, mp.Annuity.FirstPaymentDate = timing, date(2030, 6, 17)
		r, s := spiaDated(t, mp, date(2026, 1, 1), date(2026, 1, 31), 120)
		if s.FirstMonth != 53 || dueAt(r)[0] != 52 || !r.ModelPoint.FirstPaymentDate().Equal(date(2030, 6, 1)) {
			t.Errorf("%s: first payment in policy month %d, projection month %d (from 0), dated %s; want 53, 52, 2030-06-01",
				timing.label(), s.FirstMonth, dueAt(r)[0], r.ModelPoint.FirstPaymentDate().Format(yamlx.DateLayout))
		}
	}
	data := "id,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,annuity_form,annuity_payment,annuity_frequency,first_payment_date\n" +
		"DIA,M,60,2026-01-01,0,1,single,1,100000,life,500,monthly,2030-06-17\n"
	mps, err := ReadInforce(strings.NewReader(data), headerLayout(t, data), ProductSPIA)
	if err != nil {
		t.Fatal(err)
	}
	if !mps[0].Annuity.FirstPaymentDate.Equal(date(2030, 6, 1)) {
		t.Fatalf("read first payment date %s, want 2030-06-01", mps[0].Annuity.FirstPaymentDate.Format(yamlx.DateLayout))
	}
}

// The face at the valuation date (finding Term E1): a face decreasing by 5%
// of 250,000 a year, issued 2017-01-01 and valued 2026-12-31 with a face of
// 137,500 (policy year 10's, in force on the valuation date): 125,000 from
// projection month 1 (year 11, beginning on the projection start), then
// 112,500.
func TestFaceAtTheValuationDate(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.DeathBenefit = assumptions.Flat(&assumptions.DeathBenefitSpec{Simple: true, Annual: true})
	mp := ModelPoint{ID: "DEC", IssueAge: 40, IssueDate: date(2017, 1, 1), Face: 137500, FaceGrowth: -0.05, PolicyCount: 1}
	r, err := Project(mp, b, Config{Product: ProductPreneed, HorizonMonths: 36, ValuationDate: date(2026, 12, 31)})
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m < 24; m++ {
		if want := []float64{125000, 112500}[m/12]; !near(r.Flows.Face[m], want, 1e-9) {
			t.Fatalf("month %d: face %v, want %v", m+1, r.Flows.Face[m], want)
		}
	}
	if !near(r.ModelPoint.FaceAt(0), 250000, 1e-9) {
		t.Fatalf("face at issue %v, want 250,000", r.ModelPoint.FaceAt(0))
	}
}

// glwbAt builds a GLWB rider for a record issued on issue, valued at
// valuation, with a benefit base of base and no one withdrawing.
func glwbAt(t *testing.T, issue, valuation time.Time, base float64, ru assumptions.GLWBRollUp) *GLWB {
	t.Helper()
	mp := ModelPoint{ID: "G", IssueAge: 60, IssueDate: issue, AccountValue: AccountValueTerms{Value: 100000, GLWB: GLWBTerms{BenefitBase: &base}}}
	mp.DurationMonths, mp.PaidMonths = ValuationDuration(issue, valuation), ValuationPaidMonths(issue, valuation)
	g := &assumptions.PolicyGLWB{GLWB: &assumptions.GLWB{RollUp: ru, Ratchet: assumptions.RatchetNone, Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata},
		WithdrawalPct: []assumptions.Step{{At: 0, Value: 0.05}}, UtilisationByAge: []assumptions.Step{{At: 0, Value: 0}}}
	lb, err := newGLWB(&mp, g, &assumptions.ContractTerms{}, "account_value", &AccountValueBasis{}, 30)
	if err != nil {
		t.Fatal(err)
	}
	return lb.(*GLWB)
}

// The roll-ups in the record (finding FDA E3): a premium of 100,000 with a
// 10% simple roll-up for 10 years, issued 2017-01-01 and valued 2026-12-31
// with a benefit base of 190,000 (nine anniversaries, the tenth on the
// projection start): the roll-up base is 100,000 and the benefit base
// 200,000 from month 1. At a mid-month valuation, 2026-01-15, a record
// issued 2025-01-15 (effective 2025-01-01) with a 5% compound roll-up and a
// base of 105,000 has had its first anniversary: it stays 105,000 in
// month 1, and rolls up at the next.
func TestGLWBRollUpsInTheRecord(t *testing.T) {
	simple := assumptions.GLWBRollUp{Rate: 0.10, Type: assumptions.RollUpSimple, Years: 10, From: assumptions.RollUpFromIssue}
	r := glwbAt(t, date(2017, 1, 1), date(2026, 12, 31), 190000, simple)
	r.Observe(120, 100000, 0, 0)
	if !near(r.r, 100000, 1e-9) || !near(r.BenefitBase(120), 200000, 1e-9) {
		t.Fatalf("simple: roll-up base %v, benefit base in month 1 %v; want 100,000 and 200,000", r.r, r.BenefitBase(120))
	}
	compound := assumptions.GLWBRollUp{Rate: 0.05, Type: assumptions.RollUpCompound, Years: 10, From: assumptions.RollUpFromIssue}
	r = glwbAt(t, date(2025, 1, 15), date(2026, 1, 15), 105000, compound)
	if r.start != 12 || r.paid != 13 {
		t.Fatalf("mid-month: start %d, paid %d; want 12, 13", r.start, r.paid)
	}
	r.Observe(12, 100000, 0, 0)
	if !near(r.BenefitBase(12), 105000, 1e-9) {
		t.Fatalf("mid-month: benefit base in month 1 %v, want 105,000", r.BenefitBase(12))
	}
	for m := 13; m <= 24; m++ {
		r.Observe(m, 100000, 0, 0)
	}
	if !near(r.BenefitBase(24), 105000*1.05, 1e-9) {
		t.Fatalf("mid-month: benefit base at the next anniversary %v, want %v", r.BenefitBase(24), 105000*1.05)
	}
}

// A record issued on the valuation date is in force (the valuation date is
// its last moment), snapped to the 1st like any other: at a month-end in a
// short month and at a mid-month valuation it has its first policy month
// paid, no premium in month 1 and its next at the anniversary, and it is
// projected as the same record issued on the 1st of the month (SPEC_42).
func TestValuationDateIssueSnapped(t *testing.T) {
	b := loadBasisFile(t, "../testdata/liability_assumptions_term.yaml")
	for _, c := range []struct {
		val         time.Time
		duration    int
		nextPremium int // the projection month index of the first anniversary
	}{{date(2026, 4, 30), 1, 11}, {date(2026, 12, 15), 0, 12}} {
		val := c.val
		e, err := NewEngine(b, Config{Product: ProductTerm, HorizonMonths: 24, ValuationDate: val})
		if err != nil {
			t.Fatal(err)
		}
		mp := ModelPoint{ID: "NEW", PlanCode: "T10", Sex: assumptions.Male, IssueAge: 40, IssueDate: val, Face: 100000, PolicyCount: 1,
			PremiumMode: Annual, PayYears: 10, ModalPremium: 640, UWClass: assumptions.Standard, Smoker: assumptions.Nonsmoker,
			Traditional: TraditionalTerms{CoverageYears: 10}}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		first := mp
		first.IssueDate = monthStart(val)
		f, err := e.Project(first)
		if err != nil {
			t.Fatal(err)
		}
		got := r.ModelPoint
		if got.DurationMonths != c.duration || got.PaidMonths != 1 || !got.EffectiveIssueDate().Equal(monthStart(val)) ||
			r.Flows.Premiums[0] != 0 || r.Flows.Premiums[c.nextPremium] <= 0 {
			t.Errorf("valued %s: duration %d, paid %d, effective issue date %s, premiums %v in month 1 and %v in month %d; want %d, 1, the 1st, 0 and above 0",
				val.Format(yamlx.DateLayout), got.DurationMonths, got.PaidMonths, got.EffectiveIssueDate().Format(yamlx.DateLayout), r.Flows.Premiums[0],
				r.Flows.Premiums[c.nextPremium], c.nextPremium+1, c.duration)
		}
		if d := bitDiff(reflect.ValueOf(r.Flows), reflect.ValueOf(f.Flows), "CashFlows"); d != "" {
			t.Errorf("valued %s: issued on the valuation date and on the 1st differ: %s", val.Format(yamlx.DateLayout), d)
		}
	}
}

// payment_timing's old values: an in-force file giving arrears and advance
// loads, the reader counts the records (the run warns of them), and they
// project as immediate and due.
func TestOldPaymentTimingValues(t *testing.T) {
	head := "id,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,annuity_form,annuity_payment,annuity_frequency,payment_timing\n"
	rows := "A,M,65,2020-01-01,0,1,single,1,100000,life,500,monthly,%s\nB,F,70,2021-06-15,0,2,single,1,90000,life,400,quarterly,%s\nC,F,70,2021-06-15,0,2,single,1,90000,life,400,quarterly,\n"
	read := func(a, b string) ([]ModelPoint, int) {
		data := head + strings.Replace(strings.Replace(rows, "%s", a, 1), "%s", b, 1)
		r, err := NewInforceReader(strings.NewReader(data), headerLayout(t, data))
		if err != nil {
			t.Fatal(err)
		}
		if err := r.SetProduct(ProductSPIA); err != nil {
			t.Fatal(err)
		}
		var mps []ModelPoint
		for {
			mp, err := r.Next()
			if errors.Is(err, io.EOF) {
				return mps, r.OldPaymentTimings()
			}
			if err != nil {
				t.Fatal(err)
			}
			mps = append(mps, mp)
		}
	}
	old, nOld := read("arrears", "Advance")
	cur, nCur := read("immediate", "due")
	if nOld != 2 || nCur != 0 {
		t.Fatalf("records with old values counted: %d and %d, want 2 and 0", nOld, nCur)
	}
	b := sexBasis(t, 0.01, 0.01)
	cfg := Config{Product: ProductSPIA, HorizonMonths: 120, ValuationDate: date(2026, 1, 31)}
	for i := range old {
		if old[i].Annuity != cur[i].Annuity {
			t.Fatalf("%s: read %+v with the old values, %+v with the new", old[i].ID, old[i].Annuity, cur[i].Annuity)
		}
		a, err := Project(old[i], b, cfg)
		if err != nil {
			t.Fatal(err)
		}
		c, err := Project(cur[i], b, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if a.PV != c.PV || math.IsNaN(a.PV.AnnuityPayments) {
			t.Fatalf("%s: PV %+v with the old values, %+v with the new", old[i].ID, a.PV, c.PV)
		}
	}
	if old[1].Annuity.Timing != PaymentDue || old[0].Annuity.Timing != PaymentImmediate {
		t.Fatalf("timings %q, %q", old[0].Annuity.Timing, old[1].Annuity.Timing)
	}
}

// headerLayout is a layout reading each field from the column of its name
// in data's header (dates YYYY-MM-DD).
func headerLayout(t *testing.T, data string) *InforceLayout {
	t.Helper()
	var b strings.Builder
	b.WriteString("name: header layout\nfile: {type: delimited, header: true}\nfields:\n")
	for _, h := range strings.Split(strings.SplitN(data, "\n", 2)[0], ",") {
		spec := "{column: " + h + "}"
		if strings.HasSuffix(h, "_date") {
			spec = "{column: " + h + ", date_format: YYYY-MM-DD}"
		}
		b.WriteString("  " + h + ": " + spec + "\n")
	}
	l, err := ParseInforceLayout([]byte(b.String()), "header layout")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// The MVA's starting rate is the crediting's rate for the period in
// progress, so a period that starts in a policy month begun on or before
// the valuation date needs nothing in the record: at a mid-month valuation,
// 2026-12-15, a contract issued 2019-12-10 (effective 2019-12-01, a 7-year
// renewing period starting in policy month 84, 2026-12-01) runs, as it
// does valued 2026-11-30, when the period starts on the projection start.
func TestMVAPeriodInTheRecord(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.05, 0.04, []float64{0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01}, assumptions.AVMinimumCashValue{})
	b.AccountValue.Crediting = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 84, Stub: scenarios.RateSource{Rate: 0.04}, Issue: scenarios.RateSource{Rate: 0.04}, Renewal: scenarios.RateSource{Rate: 0.04}})
	b.AccountValue.MVA = assumptions.Flat(&assumptions.AVMarketValueAdjustment{PeriodMonths: 84, Renews: true, Market: scenarios.RateSource{Rate: 0.05}})
	mp := fdaPoint(0, 1000)
	mp.IssueDate = date(2019, 12, 10)
	if _, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 24, ValuationDate: date(2026, 12, 15)}); err != nil {
		t.Fatalf("mid-month, a period begun 2026-12-01: %v", err)
	}
	r, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 24, ValuationDate: date(2026, 11, 30)})
	if err != nil {
		t.Fatalf("month-end, a period beginning on the projection start: %v", err)
	}
	if r.ModelPoint.DurationMonths != 84 || r.ModelPoint.PaidMonths != 84 {
		t.Fatalf("duration %d, paid %d; want 84, 84", r.ModelPoint.DurationMonths, r.ModelPoint.PaidMonths)
	}
}
