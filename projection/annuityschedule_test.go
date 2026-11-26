package projection

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func date(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

// dueMonths lists the policy months a schedule has a payment in.
func dueMonths(s PaymentSchedule) []int {
	var out []int
	for t, d := range s.Due {
		if d {
			out = append(out, s.Start+t)
		}
	}
	return out
}

func schedule(t *testing.T, mp ModelPoint, start, months int) PaymentSchedule {
	t.Helper()
	s, err := mp.PaymentSchedule(start, months)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// An annuity immediate's first payment falls in policy month k, one
// interval after issue; an annuity due's at issue. Later ones follow every
// interval.
func TestScheduleTiming(t *testing.T) {
	mp := spia(AnnuityLife, 0, 0)
	mp.Annuity.Frequency = Annual
	if got := dueMonths(schedule(t, mp, 0, 40)); !equalInts(got, []int{12, 24, 36}) {
		t.Fatalf("annual annuity immediate due in policy months %v", got)
	}
	mp.Annuity.Timing = PaymentDue
	if got := dueMonths(schedule(t, mp, 0, 40)); !equalInts(got, []int{0, 12, 24, 36}) {
		t.Fatalf("annual annuity due due in policy months %v", got)
	}
	mp.Annuity.Frequency = Quarterly
	if got := dueMonths(schedule(t, mp, 5, 8)); !equalInts(got, []int{6, 9, 12}) {
		t.Fatalf("quarterly annuity due from month 5 due in %v", got)
	}
	// A certain annuity of 2 years, quarterly: 8 payments in either timing.
	c := spia(AnnuityCertain, 2, 0)
	c.Annuity.Frequency = Quarterly
	if got := dueMonths(schedule(t, c, 0, 40)); !equalInts(got, []int{3, 6, 9, 12, 15, 18, 21, 24}) {
		t.Fatalf("certain annuity immediate due in %v", got)
	}
	c.Annuity.Timing = PaymentDue
	s := schedule(t, c, 0, 40)
	if got := dueMonths(s); !equalInts(got, []int{0, 3, 6, 9, 12, 15, 18, 21}) || s.LastMonth() != 21 || s.LastCertainMonth() != 21 {
		t.Fatalf("certain annuity due due in %v, last %d", got, s.LastMonth())
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A first payment date, snapped to the 1st of its month, places the first
// payment in the policy month starting on it, counted from the effective
// issue date (an in-force record issued 2020-01-15 counts from 2020-01-01),
// for either timing. The checks compare months: an annuity immediate's
// first payment is after the issue month, an annuity due's not before it.
func TestScheduleFirstPaymentDate(t *testing.T) {
	cases := []struct {
		timing PaymentTiming
		first  time.Time
		month  int
	}{
		{PaymentImmediate, date(2020, 2, 15), 1},
		{PaymentImmediate, date(2020, 2, 20), 1},
		{PaymentImmediate, date(2030, 1, 15), 120}, // a deferred income annuity, 10 years out
		{PaymentImmediate, date(2030, 6, 17), 125}, // the policy month starting 2030-06-01
		{PaymentDue, date(2020, 1, 15), 0},
		{PaymentDue, date(2020, 1, 3), 0},
		{PaymentDue, date(2020, 2, 15), 1},
		{PaymentDue, date(2020, 2, 20), 1},
		{PaymentDue, date(2030, 1, 15), 120},
		{PaymentDue, date(2030, 6, 17), 125},
	}
	for _, c := range cases {
		mp := spia(AnnuityCertain, 5, 0)
		mp.IssueDate, mp.PaidMonths = date(2020, 1, 15), 1 // in force: its effective issue date is 2020-01-01
		mp.Annuity.Timing, mp.Annuity.FirstPaymentDate = c.timing, c.first
		s := schedule(t, mp, 1, 300)
		if s.FirstMonth != c.month {
			t.Errorf("%s first payment %s: first month %d, want %d", c.timing.label(), c.first.Format(yamlx.DateLayout), s.FirstMonth, c.month)
		}
		if s.LastCertainMonth() != c.month+59 {
			t.Errorf("%s first payment %s: certain period ends in month %d, want %d", c.timing.label(), c.first.Format(yamlx.DateLayout), s.LastCertainMonth(), c.month+59)
		}
		if want := monthStart(c.first); !mp.FirstPaymentDate().Equal(want) {
			t.Errorf("%s first payment %s: first payment date %s, want %s", c.timing.label(), c.first.Format(yamlx.DateLayout), mp.FirstPaymentDate().Format(yamlx.DateLayout), want.Format(yamlx.DateLayout))
		}
	}
	mp := spia(AnnuityLife, 0, 0)
	mp.IssueDate = date(2020, 1, 15)
	for _, c := range []struct {
		timing PaymentTiming
		first  time.Time
		want   string
	}{
		{PaymentImmediate, date(2020, 1, 31), "after the issue month"},
		{PaymentImmediate, date(2020, 1, 15), "after the issue month"},
		{PaymentDue, date(2019, 12, 31), "before the issue date"},
	} {
		mp.Annuity.Timing, mp.Annuity.FirstPaymentDate = c.timing, c.first
		if _, err := mp.PaymentSchedule(0, 12); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s on %s: err = %v, want %q", c.timing.label(), c.first.Format(yamlx.DateLayout), err, c.want)
		}
	}
	mp.IssueDate, mp.Annuity.Timing = time.Time{}, PaymentImmediate
	if _, err := mp.PaymentSchedule(0, 12); err == nil || !strings.Contains(err.Error(), "needs an issue_date") {
		t.Errorf("no issue date: err = %v", err)
	}
	// The default first payment date, for the outputs: one interval after
	// the effective issue date. A new sale (PaidMonths 0) keeps its issue
	// date, and a month-end issue keeps to the month's end; an in-force
	// record counts from the 1st of its issue month.
	mp.IssueDate, mp.Annuity.FirstPaymentDate = date(2023, 1, 31), time.Time{}
	if got := mp.FirstPaymentDate(); !got.Equal(date(2023, 2, 28)) {
		t.Errorf("new sale's default first payment %s", got.Format(yamlx.DateLayout))
	}
	mp.PaidMonths = 5
	if got := mp.FirstPaymentDate(); !got.Equal(date(2023, 2, 1)) {
		t.Errorf("in-force record's default first payment %s", got.Format(yamlx.DateLayout))
	}
	mp.Annuity.Timing = PaymentDue
	if got := mp.FirstPaymentDate(); !got.Equal(date(2023, 1, 1)) {
		t.Errorf("in-force annuity due's default first payment %s", got.Format(yamlx.DateLayout))
	}
}

// The payment rises on each anniversary of the first payment: compound
// (1 + c)^y or simple 1 + c × y.
func TestScheduleCOLA(t *testing.T) {
	mp := spia(AnnuityLife, 0, 0)
	mp.Annuity.COLARate = 0.03
	s := schedule(t, mp, 0, 40)
	for _, c := range []struct {
		month int
		want  float64
	}{{1, 1000}, {12, 1000}, {13, 1030}, {24, 1030}, {25, 1000 * 1.03 * 1.03}, {36, 1000 * math.Pow(1.03, 2)}, {37, 1000 * math.Pow(1.03, 3)}} {
		if !near(s.Amount[c.month], c.want, 1e-9) {
			t.Errorf("compound: payment in month %d = %v, want %v", c.month, s.Amount[c.month], c.want)
		}
	}
	mp.Annuity.COLAType = COLASimple
	s = schedule(t, mp, 0, 40)
	if !near(s.Amount[25], 1060, 1e-9) || !near(s.Amount[37], 1090, 1e-9) {
		t.Errorf("simple: payments %v and %v", s.Amount[25], s.Amount[37])
	}
	// Annual in advance from a first payment in month 6: the increase is on
	// the anniversaries of the first payment, not of issue.
	mp.Annuity.Frequency, mp.Annuity.Timing, mp.Annuity.COLAType = Annual, PaymentDue, COLACompound
	mp.IssueDate, mp.Annuity.FirstPaymentDate = date(2020, 1, 1), date(2020, 7, 1)
	s = schedule(t, mp, 0, 40)
	if s.Amount[6] != 1000 || !near(s.Amount[18], 1030, 1e-9) || !near(s.Amount[30], 1000*1.03*1.03, 1e-9) {
		t.Errorf("annual from month 6: %v, %v, %v", s.Amount[6], s.Amount[18], s.Amount[30])
	}
}

// The installment refund period is the payments that reach the premium, the
// last only the remainder; payments made before the projection start count.
func TestScheduleInstallmentRefund(t *testing.T) {
	mp := spia(AnnuityLife, 0, 0)
	mp.ModalPremium, mp.Annuity.Refund = 10500, RefundInstallment
	s := schedule(t, mp, 0, 40)
	if s.RefundPayments != 11 || s.RefundRemainder != 500 || s.LastRefundMonth() != 11 {
		t.Fatalf("refund %d payments, remainder %v, last month %d", s.RefundPayments, s.RefundRemainder, s.LastRefundMonth())
	}
	// Exactly reached: the last payment is a full one.
	mp.ModalPremium = 12000
	if s = schedule(t, mp, 0, 40); s.RefundPayments != 12 || s.RefundRemainder != 1000 {
		t.Fatalf("refund %d payments, remainder %v", s.RefundPayments, s.RefundRemainder)
	}
	// With COLA: 12 × 1000 + 12 × 1100 = 25,200, so 30,000 takes 4 more at
	// 1210 (4,840) for 30,040: 28 payments, the last 1210 − 40.
	mp.ModalPremium, mp.Annuity.COLARate = 30000, 0.1
	if s = schedule(t, mp, 0, 40); s.RefundPayments != 28 || !near(s.RefundRemainder, 1170, 1e-9) {
		t.Fatalf("COLA refund %d payments, remainder %v", s.RefundPayments, s.RefundRemainder)
	}
	// A temporary annuity that pays less than the premium: the refund
	// period is the whole term.
	tmp := spia(AnnuityTemporary, 0, 1)
	tmp.ModalPremium, tmp.Annuity.Refund = 50000, RefundInstallment
	if s = schedule(t, tmp, 0, 40); s.RefundPayments != 12 || s.RefundRemainder != 1000 || s.LastRefundMonth() != 12 {
		t.Fatalf("temporary refund %d payments, remainder %v", s.RefundPayments, s.RefundRemainder)
	}
	// A refund not reached in the projection runs past it.
	mp.ModalPremium, mp.Annuity.COLARate = 1e9, 0
	if s = schedule(t, mp, 0, 40); s.LastRefundMonth() < 40 {
		t.Fatalf("refund ends in month %d, within the projection", s.LastRefundMonth())
	}
}

// Payments made before the projection start are rebuilt from the schedule.
func TestSchedulePaidBefore(t *testing.T) {
	mp := spia(AnnuityLife, 0, 0)
	mp.Annuity.COLARate = 0.02
	s := schedule(t, mp, 30, 12)
	// 29 monthly payments of an annuity immediate (months 1..29): 12 at
	// 1000, 12 at 1020, 5 at 1040.4.
	want := 12*1000 + 12*1020 + 5*1000*1.02*1.02
	if !near(s.PaidBefore[0], want, 1e-9) || !near(s.PaidBefore[1], want+s.Amount[0], 1e-9) {
		t.Fatalf("paid before %v then %v, want %v", s.PaidBefore[0], s.PaidBefore[1], want)
	}
	// A deferred income annuity has paid nothing before its first payment.
	mp.IssueDate, mp.Annuity.FirstPaymentDate = date(2020, 1, 1), date(2030, 1, 1)
	if s = schedule(t, mp, 30, 12); s.PaidBefore[11] != 0 || s.FirstMonth != 120 {
		t.Fatalf("deferred: paid %v, first month %d", s.PaidBefore[11], s.FirstMonth)
	}
}
