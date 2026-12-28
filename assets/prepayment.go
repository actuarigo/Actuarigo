package assets

import (
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Mortgage prepayment (AM2a, owner decisions D4, D9, D10; spec choices 1
// and 6). A commercial mortgage loan prepays at the portfolio's
// prepayment.cpr (holding rules: an annual CPR, or a list by loan year,
// year 1 the 12 months from origination_date, the last value carrying
// forward; 0 when no rule names the loan: held to maturity), never on or
// before its lockout_end_date and never under penalty_type defeasance.
//
// Prepayment is scenario-independent (D4): on payment month k in loan year
// y, the share
//
//	p_k = 1 − (1 − CPR_y)^(step/12),  step = 12 / payment_frequency
//
// of the par left after the scheduled principal is prepaid. It is the
// schedule's prepay vector (AM0a), built at calibration with the
// level-payment shares (levelSchedule), so the book yield, the market
// spread, the floater's balance weighting and the analytics include it;
// the remaining scheduled payments fall in proportion (the shares are of
// the current par). The prepaid par is principal, repaid at par (book value
// falls by it), and goes to Result.Prepayment too.
//
// The penalty (D9) is scenario-dependent income in the month received, on
// the prepaid par Q, outside both solves: none 0; step_down Q × the
// mortgage_penalties rate in effect at the payment date (0 before the
// loan's first row); yield_maintenance (D10)
//
//	YM = max(0, Q · Σ_{u=t+1..mat} (c − y)/12 · β_{u−1} · (1 + y)^−(u−t)/12)
//
// with y the scenario rate at the remaining term at t, cv.Rate(t, mat − t),
// no spread (spec choice 1), c the note rate and β the contractual
// expected balance per 1 of the prepaid par (the scheduled shares from t
// on, no further prepayment). It is cash (× survival under the haircut),
// Result.PrepaymentPenalties, and in NetInvestmentIncome.
//
// Limitations (load report and field help): prepayment does not depend on
// rates; defeasance is treated as no prepayment; yield maintenance on a
// floating loan is not modeled (a row error).

// RecordMortgagePenalties is a portfolio's step-down prepayment penalty
// schedules (AM2a, spec choice 6), one row per loan and date, listed among
// its holdings files.
const RecordMortgagePenalties = "mortgage_penalties"

// The penalty_type values.
const (
	PenaltyNone             = "none"
	PenaltyStepDown         = "step_down"
	PenaltyYieldMaintenance = "yield_maintenance"
	PenaltyDefeasance       = "defeasance"
)

// PenaltyTypes are penalty_type's choices.
var PenaltyTypes = []string{PenaltyNone, PenaltyStepDown, PenaltyYieldMaintenance, PenaltyDefeasance}

// penaltyStep is a step-down penalty rate from a date on.
type penaltyStep struct {
	date time.Time
	rate float64
	line int // the penalty file's line, for a message
}

// readPrepaymentFields reads a mortgage row's lockout_end_date and
// penalty_type onto m (readMortgage; b's coupon type is read already).
func readPrepaymentFields(b *Bond, m *MortgageTerms, get func(string) string, errs *errList) {
	if s := get("lockout_end_date"); s != "" {
		d, err := yamlx.ParseDate(s)
		if err != nil {
			errs.addf("lockout_end_date %q must be YYYY-MM-DD", s)
		}
		m.Lockout = d
	}
	m.Penalty = PenaltyNone
	if s := get("penalty_type"); strings.TrimSpace(s) != "" {
		p, err := yamlx.Choice("penalty_type", s, PenaltyTypes...)
		if err != nil {
			errs.addf("%w", err)
			return
		}
		m.Penalty = p
	}
	if m.Penalty == PenaltyYieldMaintenance && b.Floating {
		errs.addf("yield maintenance on a floating loan is not modeled; give step_down or none")
	}
}

// checkLockout refuses a lockout_end_date outside the loan's term: before
// its origination_date (it would let the loan prepay from the start), or
// after its maturity_date, or after the extended maturity when the loan's
// balloon may extend (it would lock the loan out for its whole life).
func (b *Bond) checkLockout() error {
	m := b.Mortgage
	if m.Lockout.IsZero() {
		return nil
	}
	if m.Lockout.Before(m.Origination) {
		return fmt.Errorf("lockout_end_date %s is before origination_date %s: check the date, or leave it blank for no lockout",
			m.Lockout.Format(yamlx.DateLayout), m.Origination.Format(yamlx.DateLayout))
	}
	last, what := b.Maturity, "maturity_date "+b.Maturity.Format(yamlx.DateLayout)
	if b.extension != nil && !b.alreadyExtended() {
		last = addMonths(b.Maturity, b.extension.months)
		what = fmt.Sprintf("the extended maturity %s (maturity_date and extension.months)", last.Format(yamlx.DateLayout))
	}
	if m.Lockout.After(last) {
		return fmt.Errorf("lockout_end_date %s is after %s: check the date", m.Lockout.Format(yamlx.DateLayout), what)
	}
	return nil
}

// loanYear is the loan year holding date d: year 1 is the 12 months after
// origination (a payment on its first anniversary is in year 1).
func (m *MortgageTerms) loanYear(d time.Time) int { return yearSince(m.Origination, d) }

// yearSince is the year from origin holding date d: year 1 is the 12 months
// after origin (a date on its first anniversary is in year 1).
func yearSince(origin, d time.Time) int {
	y := 1
	for addMonths(origin, 12*y).Before(d) {
		y++
	}
	return y
}

// stepRate is the step-down penalty rate in effect at date d: the latest
// row on or before it, 0 before the first.
func (m *MortgageTerms) stepRate(d time.Time) float64 {
	rate := 0.0
	for _, s := range m.steps {
		if s.date.After(d) {
			break
		}
		rate = s.rate
	}
	return rate
}

// planPrepay sets prepayJ, the prepaid share at each payment (couponMonths)
// but the last, and for a step_down loan penaltyJ, the penalty rate at
// each: nil when the loan never prepays (no CPR above 0 outside lockout,
// or defeasance), so a loan held to maturity projects exactly as before.
func (b *Bond) planPrepay() {
	b.prepayJ, b.penaltyJ = nil, nil
	m := b.Mortgage
	if m == nil || m.CPR == nil || m.Penalty == PenaltyDefeasance {
		return
	}
	n, step := len(b.couponMonths), b.step()
	for j := range n - 1 {
		d := addMonths(b.Maturity, -(n-1-j)*step)
		p := m.prepaidShare(d, step)
		if p == 0 {
			continue
		}
		if b.prepayJ == nil {
			b.prepayJ = make([]float64, n)
			if m.Penalty == PenaltyStepDown {
				b.penaltyJ = make([]float64, n)
			}
		}
		b.prepayJ[j] = p
		if b.penaltyJ != nil {
			b.penaltyJ[j] = m.stepRate(d)
		}
	}
}

// prepaidShare is the share of the par left that a payment on date d
// prepays, step months after the one before: 1 − (1 − CPR_y)^(step/12) in
// its loan year y, 0 on or before the lockout end.
func (m *MortgageTerms) prepaidShare(d time.Time, step int) float64 {
	if !m.Lockout.IsZero() && !d.After(m.Lockout) {
		return 0
	}
	cpr := m.cprIn(d)
	if cpr == 0 {
		return 0
	}
	return 1 - math.Pow(1-cpr, float64(step)/12)
}

// prepaysInExtension reports a loan that may prepay only once its balloon
// extends: a mortgage with a CPR above 0 (not defeased) and an extension
// rule, not already in extension, whose lockout ends before the extended
// maturity. Its step's prepay vector may be nil (no payment before the
// balloon prepays: locked out to it, or a CPR of 0 in those loan years),
// so its penalty and the series it writes are set up for it all the same
// (newPenalty, Project), and extendPrepay starts its vector at the
// extension.
func (b *Bond) prepaysInExtension() bool {
	m := b.Mortgage
	if m == nil || m.CPR == nil || m.Penalty == PenaltyDefeasance || b.extension == nil || b.alreadyExtended() {
		return false
	}
	return m.Lockout.IsZero() || m.Lockout.Before(addMonths(b.Maturity, b.extension.months))
}

// extendPrepay continues a loan's prepay vector (and step-down rates) over
// its balloon extension (AM2b, extension.go): the shares up to the
// extension month k (schedule index of month, the loan's old maturity
// month) as they were (none for a loan that did not prepay before), then
// on each of the extended loan nb's payment months after it, dated from
// b's old maturity date, the share and rate of its date (loan year,
// lockout and penalty rows as before), up to run's first share of 1 (its
// final payment: nothing left to prepay). nil, nil when the loan prepays
// at none of them and did not before (prepaysInExtension).
func (e *events) extendPrepay(b, nb *Bond, month, k int, run []float64) (prepay, rates []float64) {
	before := e.prepay != nil
	if !before && !b.prepaysInExtension() {
		return nil, nil
	}
	prepay = make([]float64, len(run))
	if before {
		copy(prepay, e.prepay[:k+1])
	}
	if e.penaltyRate != nil {
		rates = make([]float64, len(run))
		copy(rates, e.penaltyRate[:k+1])
	} else if !before && b.Mortgage.Penalty == PenaltyStepDown {
		rates = make([]float64, len(run))
	}
	m, step := b.Mortgage, nb.step()
	if m == nil || m.CPR == nil || m.Penalty == PenaltyDefeasance {
		return prepay, rates
	}
	some := before
	for _, u := range nb.couponMonths {
		if u <= month {
			continue
		}
		i := u - e.from - 1
		if i >= len(run) || run[i] == 1 {
			break
		}
		d := addMonths(b.Maturity, u-month)
		prepay[i] = m.prepaidShare(d, step)
		some = some || prepay[i] > 0
		if rates != nil && prepay[i] > 0 {
			rates[i] = m.stepRate(d)
		}
	}
	if !some {
		return nil, nil
	}
	return prepay, rates
}

// fillPrepay writes the prepaid shares (and step-down rates) of the
// payments after month into sch, from the calibration month month, up to
// the loan's first share of 1 (its final principal month: nothing is left
// to prepay). levelSchedule calls it.
func (b *Bond) fillPrepay(sch *schedule, month int) {
	if b.prepayJ == nil {
		return
	}
	n := len(sch.sched)
	sch.prepay = make([]float64, n)
	if b.penaltyJ != nil {
		sch.penalty = make([]float64, n)
	}
	for j, u := range b.couponMonths {
		if u <= month {
			continue
		}
		k := u - month - 1
		if sch.sched[k] == 1 || sch.run != nil && sch.run[k] == 1 {
			return
		}
		sch.prepay[k] = b.prepayJ[j]
		if sch.penalty != nil {
			sch.penalty[k] = b.penaltyJ[j]
		}
	}
}

// penaltyFunc is a loan's prepayment penalty on prepaid par q in month
// (schedule month k), chosen once per holding (newPenalty).
type penaltyFunc func(e *events, h *Holding, month, k int, cv Curve, q float64) float64

// newPenalty is the penalty of b's penalty_type: nil for none (and for a
// loan that never prepays).
func newPenalty(b *Bond) penaltyFunc {
	if b.Mortgage == nil || b.sch == nil || b.sch.prepay == nil && !b.prepaysInExtension() {
		return nil
	}
	switch b.Mortgage.Penalty {
	case PenaltyStepDown:
		return stepDownPenalty
	case PenaltyYieldMaintenance:
		return yieldMaintenance
	}
	return nil
}

// stepDownPenalty is q × the rate in effect at the payment.
func stepDownPenalty(e *events, _ *Holding, _, k int, _ Curve, q float64) float64 {
	return q * e.penaltyRate[k]
}

// yieldMaintenance is the curve formula (D10, the file comment): the
// coupon excess over the scenario rate at the remaining term, on the
// prepaid par's contractual expected balance, discounted at that rate,
// floored at 0.
func yieldMaintenance(e *events, h *Holding, month, _ int, cv Curve, q float64) float64 {
	mat := e.final
	if mat <= month {
		return 0
	}
	y := cv.Rate(month, mat-month)
	if 1+y <= 0 {
		return 0
	}
	excess := (h.Bond.CouponRate - y) / 12
	var d discountSeries
	sum, beta := 0.0, 1.0
	for u := month + 1; u <= mat; u++ {
		sum += excess * beta * d.factor(1+y, u-month)
		beta *= 1 - e.sched[u-e.from-1]
	}
	return max(0, q*sum)
}

// defeasanceNote is the load-report note of a portfolio whose loans give
// penalty_type defeasance, "" when none does.
func defeasanceNote(bonds []Bond) string {
	n := 0
	for i := range bonds {
		if m := bonds[i].Mortgage; m != nil && m.Penalty == PenaltyDefeasance {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	what := "loans give"
	if n == 1 {
		what = "loan gives"
	}
	return fmt.Sprintf("%d mortgage %s penalty_type defeasance; defeasance is treated as no prepayment (locked out to maturity)", n, what)
}

// mortgagePenaltiesCatalog is the long-format step-down penalty file
// (spec choice 6): one row per loan and date.
var mortgagePenaltiesCatalog = &layout.Catalog{
	Record:         RecordMortgagePenalties,
	Name:           "mortgage penalties field",
	Records:        "mortgage penalties",
	CheckAttribute: assumptions.CheckHoldingAttributeName,
	KindExamples:   map[layout.Kind]string{layout.Date: "start_date"},
	Fields: []layout.Field{
		{Name: "asset_id", Label: "Asset ID", Kind: layout.Text, Required: true,
			Help:    "The loan the row is for: its asset_id in the portfolio's mortgage holdings, a loan with penalty_type step_down. One row per loan and date.",
			Aliases: []string{"LOANID", "ASSETID", "ASSET", "LOAN", "ID"}},
		{Name: "start_date", Label: "Start date", Kind: layout.Date, Required: true,
			Help:    "The date the row's penalty applies from, to the next row's date; the last row's applies to maturity. Before the loan's first row there is no penalty.",
			Aliases: []string{"STARTDATE", "DATE", "FROMDATE", "EFFECTIVEDATE"}},
		{Name: "penalty", Label: "Penalty", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
			Help:    "The penalty as a share of the prepaid balance from the row's date, a decimal at least 0 and below 1 (0.05 for 5%; 0 opens the loan). A 5-4-3-2-1 penalty is five rows a year apart.",
			Aliases: []string{"PENALTY", "PENALTYRATE", "PENALTYPCT", "RATE"}},
	},
}

// MortgagePenaltiesCatalog is the fields a mortgage penalties layout can
// map.
func MortgagePenaltiesCatalog() *layout.Catalog { return mortgagePenaltiesCatalog }

// penaltySchedule is a mortgage_penalties file as read: each loan's rows,
// in file order.
type penaltySchedule map[string][]penaltyStep

// readPenaltySchedule reads a mortgage penalties file through its layout.
// reject is as for ReadBondHoldings.
func readPenaltySchedule(r io.Reader, l *layout.Layout, reject func(layout.Rejection), stats *layout.ReadStats, scope *holdingScope) (penaltySchedule, error) {
	return readSchedule(r, l, scheduleKind[penaltyStep]{
		cat: mortgagePenaltiesCatalog, record: RecordMortgagePenalties,
		dateField: "start_date", valueField: "penalty", noun: "loan", rows: "mortgage penalty rows",
		check: func(p float64) error {
			if !(p >= 0 && p < 1) {
				return fmt.Errorf("penalty = %v must be at least 0 and below 1: a share of the prepaid balance (0.05 for 5%%)", p)
			}
			return nil
		},
		step: func(d time.Time, p float64, line int) penaltyStep { return penaltyStep{date: d, rate: p, line: line} },
	}, reject, stats, scope)
}

// ReadMortgagePenalties reads a mortgage penalties file through its
// mortgage_penalties layout, checking its rows (the GUI's portfolio page):
// the loan IDs it gives penalties for, sorted. reject is as for
// ReadBondHoldings. Whether each is a step_down loan of the portfolio is
// the pool's check (attachPenalties).
func ReadMortgagePenalties(r io.Reader, l *layout.Layout, reject func(layout.Rejection)) ([]string, error) {
	sch, err := readPenaltySchedule(r, l, reject, nil, nil)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(sch))
	for id := range sch {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

// attachPenalties gives each step_down loan its penalty rows, sorted by
// date: a step_down loan needs at least one; rows for any other holding
// (a loan of another penalty_type, a bond, an external asset) are a row
// error. Rows for no holding of the portfolio are an error, or with
// rejectBond set (reject_rows) orphans, returned sorted for the load
// report, as for the principal schedule.
func attachPenalties(bonds []Bond, sched penaltySchedule, rejectBond func(*Bond, string)) (orphans []string, err error) {
	var errs []error
	used := map[string]bool{}
	fail := func(b *Bond, why string) {
		if rejectBond != nil {
			rejectBond(b, why)
			return
		}
		errs = append(errs, fmt.Errorf("asset %s: %s", b.ID, why))
	}
	for i := range bonds {
		b := &bonds[i]
		rows, has := sched[b.ID]
		if has {
			used[b.ID] = true
		}
		m := b.Mortgage
		switch {
		case m == nil:
			if has {
				fail(b, "is not a mortgage loan, and the mortgage penalties file gives it rows: penalties are for mortgage holdings with penalty_type step_down")
			}
		case m.Penalty == PenaltyStepDown && !has:
			fail(b, "has penalty_type step_down and no rows in a mortgage penalties file: give at least one (asset_id, start_date, penalty)")
		case m.Penalty != PenaltyStepDown && has:
			fail(b, fmt.Sprintf("has penalty_type %s, and the mortgage penalties file gives it rows: rows are for step_down loans only", m.Penalty))
		case has:
			rows = slices.Clone(rows)
			sort.SliceStable(rows, func(i, j int) bool { return rows[i].date.Before(rows[j].date) })
			m.steps = rows
		}
	}
	for id := range sched {
		if !used[id] {
			orphans = append(orphans, id)
		}
	}
	sort.Strings(orphans)
	if len(orphans) > 0 && rejectBond == nil {
		errs = append(errs, fmt.Errorf("mortgage penalty rows of %s are for no holding of the portfolio: every asset_id in a mortgage penalties file must be a step_down loan of its portfolio", listIDs(orphans)))
	}
	return orphans, errors.Join(errs...)
}
