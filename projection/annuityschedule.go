package projection

// Payout annuity payment schedule: when each payment of a payout annuity
// (SPIA, annuity.go) falls due and how much it is, worked out once per model
// point before the projection reads it month by month.
//
// Conventions, for policy month m (0 = the issue month, from the effective
// issue date: the 1st of the issue month for an in-force record,
// EffectiveIssueDate) and k = 12, 6, 3 or 1 months between payments.
// Payments are counted in whole policy months; nothing reads a calendar date:
//   - A payment falls due on the 1st of a policy month and is paid in that
//     month, to the contracts in force at its start (before that month's
//     deaths), at τ (cash_flow_timing) of the month.
//   - The first payment falls in policy month f: by default one interval
//     after issue for an annuity immediate (payment_timing immediate, the
//     default: month k) and at issue for an annuity due (due: month 0). A
//     first_payment_date, snapped to the 1st of its month when the record
//     loads, sets f, for both timings: the completed months from the
//     effective issue date to it. Payment n falls in month f + n×k. The
//     months before f are the deferral; a first payment years after issue is
//     a deferred income annuity.
//   - The in-force record is as at the valuation date: a payment in a policy
//     month below the record's PaidMonths (the months that began on or
//     before the valuation date) has been paid; one in a later month, the
//     projection start's included, is projected.
//   - The certain period, if any, is the first 12 × certain_years / k
//     payments, counted from the first payment. temporary_years of
//     life-contingent payments follow it (certain_temporary) or start with
//     the first payment (temporary); on the life form, life-contingent
//     payments with no end follow it.
//   - Cost of living: payment n is P₀ × (1 + cola_rate)^y (compound) or
//     × (1 + cola_rate × y) (simple), where y = ⌊n×k/12⌋ is the number of
//     anniversaries of the first payment date passed and P₀ the original
//     payment: annuity_payment, or under payment_basis current, where
//     annuity_payment is the payment being paid at the valuation date,
//     annuity_payment / (f × the COLA factor of n₀), n₀ the last payment
//     before the projection start and f the survivor share paid in the
//     record's annuitant_status then (1 in the certain period, with every
//     life alive, or none; current = original when no payment came before
//     the projection start).
//   - Installment refund: payments continue after the death that ends the
//     life-contingent ones until the payments made reach modal_premium. That
//     is a certain period of derived length from the first payment: the
//     smallest number of payments whose total reaches the premium (no more
//     than the form pays), the last of them only the remainder.
//   - Payments made to date are the scheduled payments, with their COLA
//     increases, from the first payment on, including those paid (the
//     policy months below PaidMonths); a record's payments_to_date replaces
//     those paid, and the installment refund period then counts on from it,
//     from the first payment projected.
//   - Lump sums (in-force lump_sums, ParseLumpSums): a lump sum falls due on
//     the 1st of its policy month, paid like a payment to the contracts in
//     force at the month's start, besides any payment due that month. A
//     guaranteed (certain) lump sum is paid whether or not the annuitant
//     lives: an annuitant who dies before it moves to the certain-only
//     group, which lasts to the later of the certain period's last payment
//     and the last guaranteed lump sum. A life-contingent one (:life) is
//     paid only to a living annuitant; the lives die while one is ahead. The
//     contract ends with the later of the form's last payment and its last
//     lump sum. Lump sums are for a single life without a refund or a
//     deferral death benefit (validateAnnuity); they are not in Due, Amount
//     or PaidBefore (no refund reads them), and have no COLA.

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// PaymentSchedule is a payout annuity's payment schedule over a projection:
// for each projection month t (policy month Start + t), whether a payment
// falls due, its amount per contract, and the payments made to date.
type PaymentSchedule struct {
	Interval   int // months between payments
	FirstMonth int // policy month of the first payment
	// Payments is the number of payments the form makes, or -1 for life.
	Payments int
	// CertainPayments is the number of payments in the certain period (0
	// when there is none).
	CertainPayments int
	// RefundPayments is the number of payments of the installment refund
	// period (0 when there is none); RefundRemainder is the last one, the
	// remainder of the premium. When the payments due in the projection do
	// not reach the premium, the period runs past the projection's end and
	// RefundRemainder is 0.
	RefundPayments  int
	RefundRemainder float64
	// Start is the policy month of projection month 0, and Paid the first
	// policy month whose payment is projected (the record's PaidMonths: Start
	// or Start + 1); a payment in a month before Paid has been paid.
	Start, Paid int
	// Original is the original payment per contract, P₀: payment n is
	// Original × its COLA factor.
	Original float64
	// Due reports whether a payment falls due in projection month t, and
	// Amount is that payment per contract (after COLA; 0 when none is due).
	Due    []bool
	Amount []float64
	// PaidBefore is the total of the payments per contract made before
	// projection month t's payment, from the first payment on (including
	// those paid before the projection start).
	PaidBefore []float64
	// LumpCertain and LumpLife are the guaranteed and the life-contingent
	// lump sums per contract due in projection month t (empty when the
	// record has none); lastCertainLump and lastLifeLump the policy months
	// of the last of each (-1 for none), paid or not.
	LumpCertain, LumpLife         []float64
	lastCertainLump, lastLifeLump int
}

// LumpSchedule is a record's lump sums, in ascending policy months.
type LumpSchedule struct{ Sums []LumpSum }

// lumpSums are the record's lump sums (none for nil).
func (a *AnnuityTerms) lumpSums() []LumpSum {
	if a.LumpSums == nil {
		return nil
	}
	return a.LumpSums.Sums
}

// HasLumpSums reports whether the record has lump sums.
func (a *AnnuityTerms) HasLumpSums() bool { return len(a.lumpSums()) > 0 }

// LastLumpMonth is the policy month of the record's last lump sum (-1 for
// none).
func (a *AnnuityTerms) LastLumpMonth() int {
	if l := a.lumpSums(); len(l) > 0 {
		return l[len(l)-1].Month
	}
	return -1
}

// LumpSum is a scheduled lump-sum payment per contract: its policy month
// (0 = the issue month), its amount, and whether it is paid only while the
// annuitant lives (Life) or guaranteed.
type LumpSum struct {
	Month  int
	Amount float64
	Life   bool
}

// ParseLumpSums reads in-force lump_sums: policy month:amount entries
// separated by ;, each optionally :life (paid only while the annuitant
// lives) or :certain (guaranteed, the default). Months are whole numbers
// from 0 to yamlx.MaxMonths, each given once; amounts positive finite
// numbers. The result is in ascending months.
func ParseLumpSums(s string) (*LumpSchedule, error) {
	var out []LumpSum
	for _, e := range strings.Split(s, ";") {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		parts := strings.Split(e, ":")
		if len(parts) < 2 || len(parts) > 3 {
			return nil, fmt.Errorf("lump sum %q: give policy month:amount, optionally :life or :certain (60:40000;120:40000:life)", e)
		}
		m, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil || m < 0 {
			return nil, fmt.Errorf("lump sum %q: the policy month %q is not a whole number of 0 or more", e, parts[0])
		}
		if m > yamlx.MaxMonths {
			return nil, yamlx.OverLimit("lump sum policy month", m, yamlx.MaxMonths, "a lump sum is due within the longest horizon")
		}
		amt, err := yamlx.ParseFinite(strings.TrimSpace(parts[1]))
		if err != nil {
			return nil, fmt.Errorf("lump sum %q: the amount %q is not a %s", e, parts[1], yamlx.Number(err))
		}
		if amt <= 0 {
			return nil, fmt.Errorf("lump sum %q: the amount must be above 0", e)
		}
		ls := LumpSum{Month: m, Amount: amt}
		if len(parts) == 3 {
			switch strings.ToLower(strings.TrimSpace(parts[2])) {
			case "life":
				ls.Life = true
			case "certain":
			default:
				return nil, fmt.Errorf("lump sum %q: %q is not life or certain", e, parts[2])
			}
		}
		out = append(out, ls)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("lump_sums %q gives no lump sum", s)
	}
	slices.SortStableFunc(out, func(a, b LumpSum) int { return a.Month - b.Month })
	for i := 1; i < len(out); i++ {
		if out[i].Month == out[i-1].Month {
			return nil, fmt.Errorf("lump_sums: policy month %d is given twice (one lump sum a month)", out[i].Month)
		}
	}
	return &LumpSchedule{Sums: out}, nil
}

// LastCertainLumpMonth and LastLifeLumpMonth are the policy months of the
// last guaranteed and the last life-contingent lump sum (-1 for none).
func (s *PaymentSchedule) LastCertainLumpMonth() int { return s.lastCertainLump }

// LastLifeLumpMonth: see LastCertainLumpMonth.
func (s *PaymentSchedule) LastLifeLumpMonth() int { return s.lastLifeLump }

// CertainGroupEnd is the policy month the certain-only group ends in: the
// later of the certain period's last payment and the last guaranteed lump
// sum (-1 for none).
func (s *PaymentSchedule) CertainGroupEnd() int { return max(s.LastCertainMonth(), s.lastCertainLump) }

// LifeEnd is the policy month of the last life-contingent payment or lump
// sum (-1 for none) of a contract of form f.
func (s *PaymentSchedule) LifeEnd(f AnnuityForm) int {
	last := -1
	if f != AnnuityCertain {
		last = s.LastMonth()
	}
	return max(last, s.lastLifeLump)
}

// End is the policy month of the contract's last payment or lump sum
// (lifeMonths for life).
func (s *PaymentSchedule) End() int { return max(s.LastMonth(), s.lastCertainLump, s.lastLifeLump) }

// HasLumps reports whether the schedule has lump sums.
func (s *PaymentSchedule) HasLumps() bool { return s.lastCertainLump >= 0 || s.lastLifeLump >= 0 }

// Lump is the guaranteed and the life-contingent lump sum per contract due
// in projection month t.
func (s *PaymentSchedule) Lump(t int) (certain, life float64) {
	if t < len(s.LumpCertain) {
		return s.LumpCertain[t], s.LumpLife[t]
	}
	return 0, 0
}

// lifeMonths stands for "no last month": a life annuity's payments run on.
const lifeMonths = math.MaxInt32

// paymentCount is the number of payments in years of payments k months
// apart.
func paymentCount(years, k int) int { return years * 12 / k }

// firstPaymentMonth is the policy month the first payment falls in (see the
// top of this file). The checks compare the months of the snapped dates: an
// annuity due's first payment is not before the issue month, an annuity
// immediate's is after it.
func (mp *ModelPoint) firstPaymentMonth() (int, error) {
	a := &mp.Annuity
	k := a.Frequency.MonthsBetweenPayments()
	if a.DeferralGiven {
		return a.DeferralMonths, nil
	}
	due := a.Timing == PaymentDue
	if a.FirstPaymentDate.IsZero() {
		if due {
			return 0, nil
		}
		return k, nil
	}
	d := monthStart(a.FirstPaymentDate) // snapped when the record loads; again for one built in code
	if mp.IssueDate.IsZero() {
		return 0, fieldErr(fmt.Errorf("%s: first_payment_date needs an issue_date", mp.ID), "first_payment_date", "issue_date")
	}
	issueMonth := monthStart(mp.IssueDate)
	if due && d.Before(issueMonth) {
		return 0, fieldErr(fmt.Errorf("%s: first_payment_date %s is before the issue date", mp.ID, a.FirstPaymentDate.Format(yamlx.DateLayout)), "first_payment_date", "issue_date")
	}
	if !due && !d.After(issueMonth) {
		return 0, fieldErr(fmt.Errorf("%s: an annuity immediate's first payment falls due after the issue month, not on %s (an annuity due pays at issue: payment_timing due)", mp.ID, a.FirstPaymentDate.Format(yamlx.DateLayout)), "first_payment_date", "issue_date", "payment_timing")
	}
	// A new issue keeps its issue date, so a first payment early in a later
	// month can be in its month 0.
	return max(0, CompletedMonths(mp.EffectiveIssueDate(), d)), nil
}

// FirstPaymentDate is the date of the first payment: first_payment_date when
// given (snapped to the 1st of its month), else one interval after the
// effective issue date (annuity immediate) or that date (annuity due). It is
// zero for a model point with no issue date and none given.
func (mp *ModelPoint) FirstPaymentDate() time.Time {
	a := &mp.Annuity
	issue := mp.EffectiveIssueDate()
	switch {
	case a.DeferralGiven && !issue.IsZero():
		return AddMonths(issue, a.DeferralMonths)
	case !a.FirstPaymentDate.IsZero():
		return monthStart(a.FirstPaymentDate)
	case a.Timing == PaymentDue || issue.IsZero():
		return issue
	}
	return AddMonths(issue, a.Frequency.MonthsBetweenPayments())
}

// AddMonths adds n months to a date, keeping the day of the month, or the
// month's last day when it has fewer days (31 January + 1 month is 28 or 29
// February). It is the projection calendar's step: projection month t
// starts on AddMonths(ProjectionStart, t), always counted from the start
// (31 January, 28 February, 31 March). assets/bond.go keeps its own copy,
// tested to agree (assets/calendar_test.go).
func AddMonths(d time.Time, n int) time.Time {
	first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, d.Location()).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(d.Day(), last)-1)
}

// colaFactor is the cost-of-living factor on payment n.
func (a *AnnuityTerms) colaFactor(n, k int) float64 {
	y := n * k / 12
	if a.COLAType == COLASimple {
		return 1 + a.COLARate*float64(y)
	}
	return math.Pow(1+a.COLARate, float64(y))
}

// payment is the amount of payment n per contract.
func (s *PaymentSchedule) payment(a *AnnuityTerms, n int) float64 {
	return s.Original * a.colaFactor(n, s.Interval)
}

// original is the original payment per contract, P₀ (see the top of this
// file), for a schedule whose months and counts are set.
func (s *PaymentSchedule) original(a *AnnuityTerms) float64 {
	if a.PaymentBasis != PaymentCurrent || s.FirstMonth >= s.Paid {
		return a.Payment
	}
	n0 := (s.Paid - 1 - s.FirstMonth) / s.Interval // the last payment paid
	if s.Payments >= 0 {
		n0 = min(n0, s.Payments-1)
	}
	f := 1.0
	if s.month(n0) > s.LastCertainMonth() {
		fP, fS := a.survivorFactors()
		switch {
		case a.Status == StatusPrimaryOnly && fP > 0:
			f = fP
		case a.Status == StatusSecondaryOnly && fS > 0:
			f = fS
		}
	}
	return a.Payment / (f * a.colaFactor(n0, s.Interval))
}

// month is the policy month payment n falls in.
func (s *PaymentSchedule) month(n int) int { return s.FirstMonth + n*s.Interval }

// lastMonth is the policy month of the last of count payments: -1 for none,
// lifeMonths for -1 (no end).
func (s *PaymentSchedule) lastMonth(count int) int {
	switch {
	case count < 0:
		return lifeMonths
	case count == 0:
		return -1
	}
	return s.month(count - 1)
}

// LastMonth is the policy month of the last payment the form makes
// (lifeMonths for life).
func (s *PaymentSchedule) LastMonth() int { return s.lastMonth(s.Payments) }

// LastCertainMonth is the policy month of the last payment of the certain
// period, or -1 when there is none.
func (s *PaymentSchedule) LastCertainMonth() int { return s.lastMonth(s.CertainPayments) }

// LastRefundMonth is the policy month of the last installment refund
// payment, or -1 when there is none.
func (s *PaymentSchedule) LastRefundMonth() int { return s.lastMonth(s.RefundPayments) }

// Ahead reports whether a payment in policy month last or before is still to
// come for a contract whose last life dies in policy month m: the payment of
// month m was paid at its start, before its deaths.
func (s *PaymentSchedule) Ahead(last, m int) bool { return last > m }

// build fills the schedule for model point mp over the months projection
// months from policy month start, the payments in months before paid (the
// record's PaidMonths) having been paid. The model point is validated.
func (s *PaymentSchedule) build(mp *ModelPoint, start, paidMonths, months int) error {
	a := &mp.Annuity
	k := a.Frequency.MonthsBetweenPayments()
	first, err := mp.firstPaymentMonth()
	if err != nil {
		return err
	}
	*s = PaymentSchedule{Interval: k, FirstMonth: first, Start: start, Paid: max(start, paidMonths),
		Due: resize(s.Due, months), Amount: resize(s.Amount, months), PaidBefore: resize(s.PaidBefore, months),
		LumpCertain: s.LumpCertain[:0], LumpLife: s.LumpLife[:0], lastCertainLump: -1, lastLifeLump: -1}
	s.buildLumps(a.lumpSums(), months)
	switch a.Form {
	case AnnuityCertain:
		s.Payments, s.CertainPayments = paymentCount(a.CertainYears, k), paymentCount(a.CertainYears, k)
	case AnnuityCertainTemporary:
		s.Payments, s.CertainPayments = paymentCount(a.CertainYears+a.TemporaryYears, k), paymentCount(a.CertainYears, k)
	case AnnuityTemporary:
		s.Payments = paymentCount(a.TemporaryYears, k)
	default: // life, with a period certain when it has certain_years
		s.Payments, s.CertainPayments = -1, paymentCount(a.CertainYears, k)
	}
	if a.BenefitType == BenefitLumpSum {
		s.Payments = 1
		if a.Form == AnnuityCertain {
			s.CertainPayments = 1
		}
	}
	s.Original = s.original(a)
	end := start + months // first policy month after the projection
	// Payments paid (before s.Paid), and the installment refund period, from
	// the first payment on; given payments to date stand for those paid, the
	// refund counting on from the first payment projected.
	paid, total, from := 0.0, 0.0, 0
	if a.PaymentsToDateGiven {
		total = a.PaymentsToDate
		if s.Paid > first {
			from = (s.Paid - first + k - 1) / k
		}
	}
	premium := mp.annuityPremium()
	findRefund := a.Refund == RefundInstallment && premium > 0
	for n := 0; s.Payments < 0 || n < s.Payments; n++ {
		m := s.month(n)
		if m >= s.Paid && !findRefund {
			break
		}
		if m >= end { // the payments in the projection do not reach the premium
			s.RefundPayments, findRefund = n+1, false
			break
		}
		amt := s.payment(a, n)
		if m < s.Paid {
			paid += amt
		}
		if findRefund && n >= from {
			switch {
			case n == from && total >= premium: // repaid before the projection
				s.RefundPayments, findRefund = n, false
			case total+amt >= premium:
				s.RefundPayments, s.RefundRemainder, findRefund = n+1, premium-total, false
			case s.Payments >= 0 && n == s.Payments-1: // the form ends first
				s.RefundPayments, s.RefundRemainder, findRefund = s.Payments, amt, false
			}
			total += amt
		}
	}
	if a.PaymentsToDateGiven {
		paid = a.PaymentsToDate
	}
	for t := 0; t < months; t++ {
		s.PaidBefore[t] = paid
		m := start + t
		if m < s.Paid || m < first || (m-first)%k != 0 {
			continue // paid before the projection start, or none falls due
		}
		n := (m - first) / k
		if s.Payments >= 0 && n >= s.Payments {
			continue
		}
		s.Due[t], s.Amount[t] = true, s.payment(a, n)
		paid += s.Amount[t]
	}
	return nil
}

// buildLumps fills the lump sums due in the projection's months (those in
// months before Paid have been paid) and the months of the last of each.
func (s *PaymentSchedule) buildLumps(lumps []LumpSum, months int) {
	if len(lumps) == 0 {
		return
	}
	s.LumpCertain, s.LumpLife = resize(s.LumpCertain, months), resize(s.LumpLife, months)
	for _, l := range lumps {
		if l.Life {
			s.lastLifeLump = max(s.lastLifeLump, l.Month)
		} else {
			s.lastCertainLump = max(s.lastCertainLump, l.Month)
		}
		t := l.Month - s.Start
		if l.Month < s.Paid || t < 0 || t >= months {
			continue
		}
		if l.Life {
			s.LumpLife[t] += l.Amount
		} else {
			s.LumpCertain[t] += l.Amount
		}
	}
}

// resize returns x with length n and every element zero, reusing its array
// when it is large enough.
func resize[T any](x []T, n int) []T {
	if cap(x) < n {
		return make([]T, n)
	}
	x = x[:n]
	clear(x)
	return x
}

// PaymentSchedule builds the payment schedule of an annuity model point
// over a projection of the given months from policy month start (its
// DurationMonths at the projection start), the payments before its
// PaidMonths (when above start) having been paid.
func (mp *ModelPoint) PaymentSchedule(start, months int) (PaymentSchedule, error) {
	var s PaymentSchedule
	if err := mp.validateAnnuity(); err != nil {
		return s, err
	}
	return s, s.build(mp, start, mp.PaidMonths, months)
}
