// =============================================================================
// PRODUCT:            spia: payout annuities, immediate and deferred income,
//
//	structured settlements, on the us_stat payout reserve
//	(us_stat_payout.go).
//
// VALUATION BASIS:    The AG IX series on the payout reserve: AG IX's
//
//	immediate annuity test (which rate a contract takes) and
//	the impaired-life valuation mortality of AG IX-A
//	(structured settlements) and AG IX-C (medically
//	underwritten SPIAs): a constant extra death rate solved at
//	issue and held for life.
//
// REGULATORY REGIME:  US statutory (NAIC Actuarial Guidelines IX, IX-A, IX-B
//
//	¶1 and ¶5(a), IX-C); unvetted
//
// CONFIG:             a us_stat valuation-basis file's spia bands
//
//	(us_stat_basis.go): the band rates deferred_valuation_rate
//	and ix_c_rate, and the band options below; the in-force
//	fields impairment_basis, underwritten_life_expectancy and
//	medical_le_reduction (projection/inforce.go).
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// Band rates (on a spia band, beside valuation_rate; each {fixed: <decimal>}
// or {table: <rate_tables name>}, read at the rate year of ag9b_rate_year
// and, a table, at the guarantee-duration band of the whole years from
// issue to the first payment, rounded up):
//
//	deferred_valuation_rate: the rate of a contract that fails AG IX's
//	                     immediate annuity test (valuation_rate is the
//	                     immediate annuity rate). Required when a contract
//	                     fails it, unless valuation_rate is the VM-V
//	                     formula: VM-V covers deferred income annuities,
//	                     so such a contract then takes its quarterly rate.
//	ix_c_rate:           the level Plan Type A rate the AG IX-C rated-age
//	                     present value is taken at. Required when an
//	                     impairment_basis ix_c record qualifies.
//
// Band options (options: on a spia band):
//
//	ag9_partial_first_year: skip | literal: how a partial first year (its
//	                     first payment one payment interval or more after the
//	                     year's start) enters the 115% test: skip drops the
//	                     ratio of the second year to the first; literal keeps
//	                     it. No default: required when a contract's first year
//	                     is partial and the two readings classify it
//	                     differently (Appendix A P13 case j: literally, a level
//	                     monthly annuity whose first payment falls mid-year
//	                     fails, which cannot be the intent).
//	ag9_year_basis:      contract (default) | calendar: the years the 115%
//	                     test compares (AG IX-B ¶1 and ¶5(a): contract or
//	                     calendar years at the insurer's option, applied
//	                     consistently). One key for this test and USL01_4a's
//	                     block test.
//	ix_c_qualifying_table: valuation (default) | pricing: the table
//	                     medical_le_reduction is measured on (AG IX-C ¶2).
//	                     pricing is the line's best-estimate mortality; a
//	                     line without one is refused when it loads.
//
// The immediate annuity test, on the record's guaranteed schedule from issue
// (projection.PaymentSchedule: the payments due and their amounts while
// every life is alive; dividends are not in it). Policy month m (0 = the
// issue month) falls in contract year ⌊m/12⌋ (a payment on an anniversary
// opens the new year), or under calendar in calendar year ⌊(issue month −
// 1 + m)/12⌋ from the issue year. A contract is an immediate annuity when
// all four hold:
//
//  1. its first payment is due within 13 months of issue (month ≤ 13);
//  2. later payments come at regular intervals of at most 12 months;
//  3. the guaranteed payments of each year with payments are at most 115%
//     of those of the year with payments before it (ratios compared with a
//     tolerance of 1e-12, so a guaranteed 15% growth passes);
//  4. the series covers five years or more: from the first payment to the
//     last plus one payment interval (12 months for a single payment), at
//     least 60 months (AG IX-B ¶1: a shorter series is a lump sum, not an
//     annuity, so not an immediate annuity for the rate either).
//
// A contract that passes takes valuation_rate; one that fails takes
// deferred_valuation_rate for its guarantee duration. The run log gives
// counts by classification, rate and impairment, and the first
// yamlx.MaxRecordNotes model points' notes (ag9Tally, recorded by the
// reserve's own valuation; reserves.Basis.RecordNotes).
//
// Impaired lives (impairment_basis on the record; blank: a standard life).
// The constant extra death rate c is added to the primary life's annual
// valuation rate at every duration, capped at 1 (assumptions.
// WithConstantExtra), solved once at issue and held for life; a second
// life stays on its true-age table.
//
//	ix_a (AG IX-A):  c ≥ 0 by bisection so that the complete life
//	                 expectancy on q + c at the true age equals
//	                 underwritten_life_expectancy (0 when the standard
//	                 expectancy is already at or below it).
//	ix_c (AG IX-C):  qualifies when medical_le_reduction ≥ 25% (else a
//	                 standard life). The rated age is the largest whole age
//	                 whose reduction in life expectancy on the valuation
//	                 table (1 − LE(rated) / LE(true)) does not exceed the
//	                 medical one; the target is the present value of the
//	                 contract at the rated age on the valuation table at
//	                 ix_c_rate; c is solved so the true-age present value on
//	                 q + c at ix_c_rate equals it. The reserve is then the
//	                 payout reserve on q + c at every duration, at the
//	                 contract's own rate.
//
// Sources (NAIC Actuarial Guidelines, AP&P Manual Appendix C, March 2026;
// cited by section and paraphrased, never copied):
//   - AG IX: a single premium annuity is an immediate annuity only if its
//     first payment is due within 13 months of issue, later payments come at
//     least annually at regular intervals, and the guaranteed payments of no
//     contract year exceed 115% of the prior year's (dividends and excess
//     interest left out); otherwise it is valued as a deferred annuity.
//   - AG IX-B ¶1: an annuity is a series of at least annual payments over
//     five years or more, with no year above 115% of the one before; a
//     shorter series is a lump sum; years may be contract or calendar years
//     at the company's option, applied consistently (also ¶5(a)). A year's
//     payments above 115% may be treated as a lump sum or as a new annuity
//     depending on the circumstances: this method does not split a schedule
//     (USL01_4a's split method does).
//   - AG IX-A: for a structured settlement's injured party, the valuation
//     table may be adjusted so long as the reserve is at least the one on
//     the true-age table plus a constant extra death rate, fixed at issue,
//     giving a life expectancy at least the average of the medical
//     directors' or underwriters' expectations: solving for equality gives
//     the least extra rate the text allows. Other lives are on their true
//     age.
//   - AG IX-C ¶1: for an individual SPIA with medical evidence of a
//     reduction in life expectancy of at least 25%, a rated-up age may be
//     used whose reduction in life expectancy on the valuation table does not
//     exceed the medical one, and the reserve must be at least the one with a
//     constant extra death rate whose present value at issue equals the
//     present value at the rated age on the valuation table at the level
//     Plan Type A rate.
//   - AG IX-C ¶2: the 25% may be measured on the current valuation table or
//     on the company's pricing table, consistently applied.
//
// Simplifications to review:
//   - Life expectancy is the complete expectation under UDD (the curtate
//     expectation plus ½ when the rates end with 1), whatever the band's
//     fractional_ages: the guidelines do not say curtate or complete.
//   - The five-year rule measures the period a series covers as first payment
//     to last plus one payment interval; under 60 months is a lump sum.
//   - A contract failing the test takes deferred_valuation_rate at the
//     guarantee duration of the whole years from issue to its first payment
//     (AG IX-B ¶2's reading, the DIA's), rounded up; the whole schedule takes
//     it (no split into an annuity and lump sums).
//   - A year whose first payment is one payment interval or more after its
//     start is partial; under skip the ratio of the next year to it is not
//     tested. Calendar years read policy month m as calendar month issue
//     month + m (the issue day is not read).
//   - The rated age is read on the issue-year cohort: the rated age's
//     diagonal from the issue year (generational tables), as the true age's
//     is. The rated-age reserve is not held: the reserve is the constant extra
//     deaths minimum, which the guideline requires a rated-age reserve to
//     reach at every duration (Appendix A P18: from duration 1 on the
//     rated-age reserve is below it).
//   - The target present value (IX-C) and the solve are the contract's own
//     payout value at issue (its payments, refunds and deferral death
//     benefit, the second life on its true age) at ix_c_rate.
//   - ix_c_qualifying_table: pricing reads medical_le_reduction against the
//     line's best-estimate mortality (its table, scalar, additive and
//     improvement for the record, from issue, the issue year as the valuation
//     year) and converts it to the valuation table through the underwritten
//     life expectancy (1 − r) × LE_pricing(true age): the valuation
//     reduction is 1 − that / LE_valuation(true age).
//   - The extra death rate is solved by bisection on [0, 1] to 1e-15; a
//     record whose target cannot be reached takes the bound reached.
package reserves

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// ag9Partial is ag9_partial_first_year.
type ag9Partial string

const (
	ag9PartialUnset   ag9Partial = ""
	ag9PartialSkip    ag9Partial = "skip"
	ag9PartialLiteral ag9Partial = "literal"
)

// ag9YearBasis is ag9_year_basis.
type ag9YearBasis string

const (
	ag9Contract ag9YearBasis = "contract"
	ag9Calendar ag9YearBasis = "calendar"
)

// ixcTable is ix_c_qualifying_table.
type ixcTable string

const (
	ixcValuation ixcTable = "valuation"
	ixcPricing   ixcTable = "pricing"
)

// ag9Options are a spia band's AG IX options.
type ag9Options struct {
	partial   ag9Partial
	yearBasis ag9YearBasis
	ixcTable  ixcTable
}

// ag9OptionKeys are the band options this file reads.
var ag9OptionKeys = []string{"ag9_partial_first_year", "ag9_year_basis", "ix_c_qualifying_table"}

// AG IX's limits.
const (
	ag9FirstPaymentMonths = 13   // the first payment within 13 months of issue
	ag9MaxInterval        = 12   // at least annual
	ag9MaxGrowth          = 1.15 // a year at most 115% of the year before
	ag9GrowthTolerance    = 1e-12
	ag9MinPeriodMonths    = 60   // AG IX-B ¶1: five years or more
	ixcQualifying         = 0.25 // AG IX-C: a 25% reduction in life expectancy
)

// parseAG9Options reads the AG IX options of a spia band's options
// (str reads a string option).
func parseAG9Options(k func(string) string, str func(string) (string, bool)) (ag9Options, []error) {
	o := ag9Options{yearBasis: ag9Contract, ixcTable: ixcValuation}
	var errs []error
	if s, ok := str("ag9_partial_first_year"); ok {
		v, err := yamlx.Choice(k("options.ag9_partial_first_year"), s, string(ag9PartialSkip), string(ag9PartialLiteral))
		if err != nil {
			errs = append(errs, err)
		}
		o.partial = ag9Partial(v)
	}
	if s, ok := str("ag9_year_basis"); ok {
		v, err := yamlx.Choice(k("options.ag9_year_basis"), s, string(ag9Contract), string(ag9Calendar))
		if err != nil {
			errs = append(errs, err)
		}
		o.yearBasis = ag9YearBasis(v)
	}
	if s, ok := str("ix_c_qualifying_table"); ok {
		v, err := yamlx.Choice(k("options.ix_c_qualifying_table"), s, string(ixcValuation), string(ixcPricing))
		if err != nil {
			errs = append(errs, err)
		}
		o.ixcTable = ixcTable(v)
	}
	return o, errs
}

// ag9Result is a contract's AG IX immediate annuity test.
type ag9Result struct {
	firstMonth   int  // policy month of the first payment (-1: no payment)
	within13     bool // test 1
	regular      bool // test 2: regular intervals of at most 12 months
	interval     int  // months between the first two payments (12 with one)
	partialFirst bool // the first year with payments is partial
	// maxLiteral is the largest ratio of a year's payments to the year's
	// before, every ratio; maxSkip leaves out the first when the first year
	// is partial (= maxLiteral otherwise).
	maxLiteral, maxSkip float64
	periodMonths        int  // first payment to last plus one interval
	fiveYear            bool // test 4: periodMonths ≥ 60
	// partial is the reading applied; maxRatio and immediate are under it.
	partial   ag9Partial
	maxRatio  float64
	immediate bool
	// vmv: a contract that is not an immediate annuity took the band's VM-V
	// valuation_rate (no deferred_valuation_rate given; contractRate).
	vmv bool
}

// growthPasses reports whether a largest ratio passes the 115% test.
func growthPasses(r float64) bool { return r <= ag9MaxGrowth+ag9GrowthTolerance }

// immediateUnder is the classification under a reading of a partial first
// year.
func (r *ag9Result) immediateUnder(p ag9Partial) (bool, float64) {
	m := r.maxLiteral
	if p == ag9PartialSkip {
		m = r.maxSkip
	}
	return r.within13 && r.regular && growthPasses(m) && r.fiveYear, m
}

// ag9Test is AG IX's immediate annuity test on a schedule from issue: due[m]
// and amount[m] the payment of policy month m (0 = the issue month), up to
// month last; issueMonth (1–12) is the calendar month of issue, read under
// calendar years. It errors when the first year is partial, the two
// readings differ and o.partial is unset.
func ag9Test(due []bool, amount []float64, last, issueMonth int, o ag9Options) (ag9Result, error) {
	r := ag9Result{firstMonth: -1, regular: true, interval: ag9MaxInterval}
	yearOf := func(m int) int {
		if o.yearBasis == ag9Calendar {
			return (issueMonth - 1 + m) / 12
		}
		return m / 12
	}
	yearStart := func(y int) int {
		if o.yearBasis == ag9Calendar {
			return 12*y - (issueMonth - 1)
		}
		return 12 * y
	}
	prev, gap := -1, -1
	curYear, curTotal, prevTotal := 0, 0.0, 0.0
	ratios := 0
	firstRatio := 0.0
	maxAfterFirst := 0.0
	closeYear := func() {
		if prevTotal > 0 {
			ratio := curTotal / prevTotal
			if ratios == 0 {
				firstRatio = ratio
			} else {
				maxAfterFirst = max(maxAfterFirst, ratio)
			}
			ratios++
		}
		prevTotal, curTotal = curTotal, 0
	}
	n := min(last, len(due)-1, len(amount)-1)
	for m := 0; m <= n; m++ {
		if !due[m] || amount[m] <= 0 {
			continue
		}
		y := yearOf(m)
		if prev < 0 {
			r.firstMonth, curYear = m, y
		} else {
			g := m - prev
			switch {
			case gap < 0:
				gap = g
			case g != gap:
				r.regular = false
			}
			if g > ag9MaxInterval {
				r.regular = false
			}
			if y != curYear {
				closeYear()
				curYear = y
			}
		}
		curTotal += amount[m]
		prev = m
	}
	if prev < 0 {
		return r, errors.New("AG IX test: the contract has no payment")
	}
	closeYear()
	if gap > 0 {
		r.interval = gap
	}
	r.within13 = r.firstMonth <= ag9FirstPaymentMonths
	r.maxLiteral = max(firstRatio, maxAfterFirst)
	r.partialFirst = r.firstMonth-yearStart(yearOf(r.firstMonth)) >= r.interval
	r.maxSkip = r.maxLiteral
	if r.partialFirst {
		r.maxSkip = maxAfterFirst
	}
	r.periodMonths = prev - r.firstMonth + r.interval
	r.fiveYear = r.periodMonths >= ag9MinPeriodMonths
	lit, _ := r.immediateUnder(ag9PartialLiteral)
	skip, _ := r.immediateUnder(ag9PartialSkip)
	r.partial = o.partial
	if r.partial == ag9PartialUnset {
		if r.partialFirst && lit != skip {
			return r, fmt.Errorf("AG IX test: the first %s year is partial (first payment in policy month %d), and the 115%% test passes only if it is skipped: give the band options.ag9_partial_first_year (skip or literal)", o.yearBasis, r.firstMonth)
		}
		r.partial = ag9PartialLiteral // the two readings agree
	}
	r.immediate, r.maxRatio = r.immediateUnder(r.partial)
	return r, nil
}

// describe says why a contract is or is not an immediate annuity.
func (r *ag9Result) describe() string {
	if r.immediate {
		return fmt.Sprintf("immediate annuity (first payment in policy month %d, every %d months, largest year-on-year ratio %.6f, %d months of payments)", r.firstMonth, r.interval, r.maxRatio, r.periodMonths)
	}
	var why []string
	if !r.within13 {
		why = append(why, fmt.Sprintf("first payment in policy month %d, after 13 months", r.firstMonth))
	}
	if !r.regular {
		why = append(why, "payments not at regular intervals of at most 12 months")
	}
	if !growthPasses(r.maxRatio) {
		why = append(why, fmt.Sprintf("a year's payments %.6f times the year's before, over 115%%", r.maxRatio))
	}
	if !r.fiveYear {
		why = append(why, fmt.Sprintf("payments over %d months, under five years: a lump sum (AG IX-B ¶1)", r.periodMonths))
	}
	return "not an immediate annuity: " + strings.Join(why, "; ")
}

// classify runs the immediate annuity test on the contract's schedule from
// issue (fullSchedule, us_stat_ag9b.go: every payment, paid or not), so a
// contract in force at the valuation date is tested as it was issued, not
// from its first payment after the valuation date. The lump sums
// (projection/annuityschedule.go) are in the test with the payments.
func (c *payoutSetup) classify(band *usStatBand) (ag9Result, error) {
	issueMonth := int(c.mp.EffectiveIssueDate().Month())
	sch, err := c.fullSchedule()
	if err != nil {
		return ag9Result{}, err
	}
	due, amt := testAmounts(sch, true)
	r, err := ag9Test(due, amt, sch.End(), issueMonth, band.payout.ag9)
	if err != nil {
		return r, fmt.Errorf("band %s: %w", band.name, err)
	}
	return r, nil
}

// contractRate is the contract's valuation rate: valuation_rate for an
// immediate annuity, deferred_valuation_rate otherwise (valuation_rate
// still when it is the VM-V formula and the band gives no
// deferred_valuation_rate).
func (c *payoutSetup) contractRate(band *usStatBand, t *ag9Result) (float64, error) {
	if t.immediate {
		return payoutRate(&c.mp, band, &c.sch, band.valuation, "valuation_rate")
	}
	if !band.deferred.given() && band.valuation.kind == rateVMV {
		// VM-V §1.A covers deferred income annuities: the quarterly rate of
		// the contract's bucket, read on its reference period (vmvBucket),
		// is the valuation rate whether payments start now or later.
		t.vmv = true
		return payoutRate(&c.mp, band, &c.sch, band.valuation, "valuation_rate")
	}
	if !band.deferred.given() {
		return 0, fmt.Errorf("band %s: the contract is %s, so it takes deferred_valuation_rate, which the band does not give", band.name, t.describe())
	}
	return payoutRate(&c.mp, band, &c.sch, band.deferred, "deferred_valuation_rate")
}

// given reports whether a band rate is set.
func (r usStatRate) given() bool { return r.kind != rateUnset }

// impairment is a record's impaired-life valuation mortality.
type impairment struct {
	basis      projection.ImpairmentBasis
	applied    bool    // an extra death rate applies (ix_a; ix_c when it qualifies)
	extra      float64 // the constant extra death rate c
	standardLE float64 // complete life expectancy at the true age, valuation table
	impairedLE float64 // with c
	// IX-C: the reduction on the valuation table, the rated age, and the
	// present value at the rated age at ix_c_rate (the target).
	valuationReduction float64
	ratedAge           int
	ixcRate, targetPV  float64
}

// completeLE is the complete life expectancy under UDD on annual rates q.
func completeLE(q []float64) float64 {
	e, _ := assumptions.CompleteLE(q, assumptions.UDD) // UDD is supported
	return e
}

// bisectDecreasing solves f(x) = 0 on [0, 1] for f decreasing in x, with
// f(0) > 0, to 1e-15.
func bisectDecreasing(f func(float64) float64) float64 {
	lo, hi := 0.0, 1.0
	for range 200 {
		mid := 0.5 * (lo + hi)
		if f(mid) > 0 {
			lo = mid
		} else {
			hi = mid
		}
		if hi-lo < 1e-15 {
			break
		}
	}
	return 0.5 * (lo + hi)
}

// startState is the contract's state at issue: both lives, or the one.
func (c *payoutSetup) issueState() payoutState {
	if c.joint {
		return stBoth
	}
	return stPrimary
}

// impaired is the record's impaired-life adjustment of the primary life's
// annual rates q1 (q1 itself for a standard life). pricing is the line's
// best-estimate mortality (nil when the line binds none).
func (c *payoutSetup) impaired(band *usStatBand, pricing *assumptions.Basis) ([]float64, impairment, error) {
	a := &c.mp.Annuity
	imp := impairment{basis: a.Impairment}
	if a.Impairment == projection.ImpairmentNone {
		return c.q1, imp, nil
	}
	imp.standardLE = completeLE(c.q1)
	withExtra := func(x float64) []float64 { return assumptions.WithConstantExtra(c.q1, x) }
	switch a.Impairment {
	case projection.ImpairmentIXA:
		target := a.UnderwrittenLE
		imp.applied = true
		if imp.standardLE > target {
			imp.extra = bisectDecreasing(func(x float64) float64 { return completeLE(withExtra(x)) - target })
		}
	case projection.ImpairmentIXC:
		red := a.MedicalLEReduction
		if red < ixcQualifying {
			imp.impairedLE = imp.standardLE
			return c.q1, imp, nil // not impaired enough: a standard life
		}
		imp.applied = true
		imp.valuationReduction = red
		if band.payout.ag9.ixcTable == ixcPricing {
			lePricing, err := pricingLE(pricing, &c.mp)
			if err != nil {
				return nil, imp, fmt.Errorf("band %s: ix_c_qualifying_table pricing: %w", band.name, err)
			}
			imp.valuationReduction = 1 - (1-red)*lePricing/imp.standardLE
		}
		if !band.ixc.given() {
			return nil, imp, fmt.Errorf("band %s: impairment_basis ix_c with a %.4g reduction qualifies, so it needs the band's ix_c_rate (the level Plan Type A rate)", band.name, red)
		}
		rate, err := payoutRate(&c.mp, band, &c.sch, band.ixc, "ix_c_rate")
		if err != nil {
			return nil, imp, err
		}
		imp.ixcRate = rate
		imp.ratedAge = c.mp.IssueAge
		qRated := c.q1
		key, year := c.mp.TableKey(), c.mp.IssueDate.Year()
		for age := c.mp.IssueAge + 1; ; age++ {
			q, err := c.pb.annualRates(band, age, year, key)
			if err != nil {
				break // past the table
			}
			if 1-completeLE(q)/imp.standardLE > imp.valuationReduction+1e-15 {
				break
			}
			imp.ratedAge, qRated = age, q
		}
		st := c.issueState()
		buf := c.values(qRated, c.q2, rate, nil)
		imp.targetPV = buf.at(st, 0)
		pvAt := func(x float64) float64 {
			return c.values(withExtra(x), c.q2, rate, buf).at(st, 0) - imp.targetPV
		}
		if pvAt(0) > 0 {
			imp.extra = bisectDecreasing(pvAt)
		}
	}
	q := withExtra(imp.extra)
	imp.impairedLE = completeLE(q)
	return q, imp, nil
}

// hasBestEstimateMortality reports whether a line's assumptions give a
// mortality table (not the no-deaths table a file without one reads).
func hasBestEstimateMortality(b *assumptions.Basis) bool {
	return b != nil && b.MortalityTable.IsSet() && !b.NoMortalityTable
}

// pricingLE is the complete life expectancy at issue of the record's
// primary life on the line's best-estimate mortality.
func pricingLE(pricing *assumptions.Basis, mp *projection.ModelPoint) (float64, error) {
	if !hasBestEstimateMortality(pricing) {
		return 0, errors.New("the line has no best-estimate mortality")
	}
	m, err := pricing.MortalityFor(mp.Policy())
	if err != nil {
		return 0, err
	}
	year := mp.IssueDate.Year()
	last := m.LastAttainableAge(mp.IssueAge)
	q := make([]float64, 0, max(last-mp.IssueAge+1, 1))
	for t := 0; mp.IssueAge+t <= last; t++ {
		x := m.Qx(mp.IssueAge, t+1, year+t, year).Q
		q = append(q, x)
		if x >= 1 {
			break
		}
	}
	if len(q) == 0 || q[len(q)-1] < 1 {
		q = append(q, 1) // no life outlives its table
	}
	return completeLE(q), nil
}

// describe says what the impairment did.
func (imp *impairment) describe() string {
	switch {
	case imp.basis == projection.ImpairmentNone:
		return ""
	case imp.basis == projection.ImpairmentIXA:
		return fmt.Sprintf("impaired life (AG IX-A): constant extra death rate %.8f, life expectancy %.6f standard, %.6f with it", imp.extra, imp.standardLE, imp.impairedLE)
	case !imp.applied:
		return "impairment_basis ix_c: the medical reduction is under 25%, so a standard life (AG IX-C)"
	}
	return fmt.Sprintf("impaired life (AG IX-C): valuation-table reduction %.6f, rated age %d, present value at the rated age %.6f at %.4f%%, constant extra death rate %.8f, life expectancy %.6f standard, %.6f with it",
		imp.valuationReduction, imp.ratedAge, imp.targetPV, 100*imp.ixcRate, imp.extra, imp.standardLE, imp.impairedLE)
}

// ag9Tally is a line's run-log record of its payout model points' AG IX
// classifications and impairments, filled by the reserve's own valuation
// (no second one) from the projection's workers: counts by classification,
// rate and impairment, and the notes on the first yamlx.MaxRecordNotes
// model points (the rest only counted). A line's tally is its own
// (Basis.ForLineAssumptions); the runner resets it before a projection and
// logs it after (Basis.ResetRecordNotes, RecordNotes).
type ag9Tally struct {
	mu       sync.Mutex
	counts   map[string]*ag9Count
	notes    []string
	unlisted int // model points counted but not listed
}

// ag9Count is one kind of model point's count and policies.
type ag9Count struct {
	points   int
	policies float64
}

// add records a valued model point.
func (t *ag9Tally) add(mp *projection.ModelPoint, band string, pv *payoutValues) {
	if t == nil {
		return
	}
	which := "valuation_rate"
	if !pv.ag9.immediate && !pv.ag9.vmv {
		which = "deferred_valuation_rate"
	}
	if pv.ag9b != nil {
		which = pv.ag9b.rateName()
	}
	class := "immediate annuity"
	if !pv.ag9.immediate {
		class = "not an immediate annuity"
	}
	life := "standard life"
	switch imp := &pv.impairment; {
	case imp.basis == projection.ImpairmentIXA:
		life = "impaired (AG IX-A)"
	case imp.basis == projection.ImpairmentIXC && imp.applied:
		life = "impaired (AG IX-C)"
	case imp.basis == projection.ImpairmentIXC:
		life = "ix_c under 25%: standard life"
	}
	key := class + " on " + which + ", " + life
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.counts == nil {
		t.counts = map[string]*ag9Count{}
	}
	c := t.counts[key]
	if c == nil {
		c = &ag9Count{}
		t.counts[key] = c
	}
	c.points++
	c.policies += mp.PolicyCount
	if len(t.notes) >= yamlx.MaxRecordNotes {
		t.unlisted++
		return
	}
	note := fmt.Sprintf("model point %s: AG IX: %s; rate %.4f%% (%s, band %s)", mp.ID, pv.ag9.describe(), 100*pv.rate, which, band)
	if d := pv.impairment.describe(); d != "" {
		note += "; " + d
	}
	if pv.ag9b != nil {
		note += "; " + pv.ag9b.describe()
	}
	t.notes = append(t.notes, note)
}

// reset empties the tally.
func (t *ag9Tally) reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.counts, t.notes, t.unlisted = nil, nil, 0
}

// lines are the tally's run-log lines: the counts by kind, then the notes
// listed, then how many more were counted.
func (t *ag9Tally) lines() []string {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.counts) == 0 {
		return nil
	}
	var out []string
	for _, k := range sortedNames(t.counts) {
		c := t.counts[k]
		out = append(out, fmt.Sprintf("AG IX: %d model points (%.2f policies): %s", c.points, c.policies, k))
	}
	out = append(out, t.notes...)
	if t.unlisted > 0 {
		out = append(out, fmt.Sprintf("AG IX: %d more model points not listed (the first %d are)", t.unlisted, yamlx.MaxRecordNotes))
	}
	return out
}

// checkPricing refuses ix_c_qualifying_table pricing on a line whose
// assumptions have no best-estimate mortality.
func (u *USStat) checkPricing(product string, basis *assumptions.Basis) error {
	for _, b := range u.basis.products[product] {
		if b.payout != nil && b.payout.ag9.ixcTable == ixcPricing && !hasBestEstimateMortality(basis) {
			return fmt.Errorf("valuation basis %s, product %s, band %s: options.ix_c_qualifying_table pricing reads the line's best-estimate mortality, and the line's assumptions have none (mortality.table)", u.basis.SourceFile, product, b.name)
		}
	}
	return nil
}
