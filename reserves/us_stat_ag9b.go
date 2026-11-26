// =============================================================================
// PRODUCT:            spia: payout annuities and structured settlements
//
//	whose payments fail AG IX's immediate annuity test
//	(balloons, step-ups above 115%), on the us_stat payout
//	reserve (us_stat_payout.go).
//
// VALUATION BASIS:    AG IX-B's rate methods on the payout reserve: the
//
//	block test (a block of a year's issues keeps the
//	immediate annuity rate), and otherwise (a) the split
//	method or (b) graded interest.
//
// REGULATORY REGIME:  US statutory (NAIC Actuarial Guideline IX-B ¶4, ¶5,
//
//	¶6(a), ¶6(b)); unvetted
//
// CONFIG:             a us_stat valuation-basis file's spia bands
//
//	(us_stat_basis.go): the band options below, with the
//	band rates valuation_rate (the immediate annuity rate) and
//	deferred_valuation_rate (the Plan Type A rate by
//	guarantee duration, us_stat_ag9.go); the in-force field
//	lump_sums (projection/annuityschedule.go).
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// Band options (options: on a spia band):
//
//	ag9b_method:         split | graded: how a contract that fails AG IX's
//	                     immediate annuity test is valued when its block
//	                     fails the block test. Absent: AG IX-B is not
//	                     applied (a failing contract takes
//	                     deferred_valuation_rate, us_stat_ag9.go).
//	ag9b_block_mortality: before (default) | after: the block test's
//	                     year-to-year comparison before mortality and any
//	                     certain period (the guaranteed payments as
//	                     scheduled), or after (each contract's payments
//	                     weighted by its survival from issue on the band's
//	                     valuation table). Read only with ag9b_method.
//	ag9b_graded_cohort:  contract (default) | issue_year: the graded rate X
//	                     solved per contract, or once for all the block's
//	                     issues as one contract issued 1 July of the issue
//	                     year (AG IX-B ¶6(b)(iv)). Read only with
//	                     ag9b_method graded.
//
// The rate year of every rate here is the contract's ag9b_rate_year (2c's
// option, us_stat_payout.go); the Plan Type A rate for a guarantee duration
// is deferred_valuation_rate read at that duration's band (a table's le5,
// 5to10, 10to20, gt20 cells: atGuarantee, AnnuityBandOf).
//
// The block test (AG IX-B ¶5). A block is a band's contracts issued in one
// calendar year. Before the line is projected, the runner reads its
// in-force once (Basis.ObserveBlock, FinishBlocks) and each block is tested:
//
//	(a) every contract in it passes AG IX's immediate annuity test
//	    (us_stat_ag9.go, on ag9_year_basis); or
//	(b) the block's total guaranteed payments of each calendar year after the
//	    first are at most 110% of the calendar year's before, counting only
//	    contracts whose payments (lump sums aside) are at least annual and
//	    cover five years or more (a shorter series is a lump sum, AG IX-B
//	    ¶1), each weighted by its policy count.
//
// The run log gives each block's result, worst ratio and its calendar year
// (the first yamlx.MaxRecordNotes blocks; the rest counted). A contract that
// fails the immediate annuity test, whose payments (lump sums aside) start
// within 13 months, are at least annual at regular intervals and cover five
// years or more, then takes
//
//   - valuation_rate (the immediate annuity rate) when its block passes;
//   - otherwise ag9b_method. A contract the in-force pass did not see (a new
//     issue, a reserve run without the runner) is in no passing block.
//
// Any other failing contract (a deferred first payment, a lump sum under
// five years) takes deferred_valuation_rate as without AG IX-B.
//
// (a) split (AG IX-B ¶6(a)): the passing part is the periodic payments up
// to 115% of the year before: year by year (ag9_year_basis), the passing
// level is the year's payments, at most 115% of the passing level of the
// year with payments before it (the first year in full; under
// ag9_partial_first_year skip, the year after a partial first year in full
// too), at the Plan Type A rate for the guarantee duration from issue to
// the first payment. The rest, the step-ups above that level (each
// payment's share above its year's passing level) and the lump sums, are
// deferred lump sums, each at the Plan Type A rate for its own guarantee
// duration (issue to that payment), the rates of the rate year. The reserve
// is the sum of the parts' payout reserves. ¶4: a split is the valuation
// actuary's, but one not in accordance with ¶5 and ¶6(a) is valued under
// ¶6(b) or ¶6(c): a contract whose passing part, so split, still fails the
// immediate annuity test is valued by graded interest.
//
// (b) graded (AG IX-B ¶6(b)): L is the level Plan Type A rate for the
// guarantee duration from issue to the date the first payment is due
// (¶6(b)(i)); PV(0) the contract's present value at issue at L. X is solved
// (bisection on [0, 0.5] to 1e-15) so the present value at issue,
// discounting at X for the first 20 contract years and at the Plan Type A
// rate for guarantee durations over 20 years after, equals PV(0); X is at
// most 115% of L (GradedRateCap, in basis points; the present value at
// issue then exceeds PV(0)). The reserve at each month is the greater of the
// graded reserve (the same discounting) and the level reserve at L, state by
// state. Under ag9b_graded_cohort issue_year, X is solved once for the
// block's issues as one contract issued 1 July: their expected payments
// (after mortality on the valuation table, by policy count) at their times
// from 1 July, L for the guarantee duration from 1 July to the block's
// earliest first payment, the 20 years to 1 July twenty years on; each
// contract then grades at that X from its issue to that date.
//
// Sources (NAIC Actuarial Guidelines, AP&P Manual Appendix C, March 2026;
// cited by section and paraphrased, never copied):
//   - AG IX-B ¶1: an annuity is a series of at least annual payments over
//     five years or more; a shorter series is a lump sum (the five-year rule
//     that leaves a contract out of the 110% test). Where a year's payments
//     exceed 115% of the year before, the excess may be treated as a lump sum
//     or as a new annuity, depending on the circumstances: the split here
//     treats each step-up as a deferred lump sum.
//   - AG IX-B ¶2: for payments deferred without cash settlement options,
//     the guarantee duration runs from issue to the first payment, at the
//     issue-year valuation rate: why a contract whose first payment is
//     deferred (not within 13 months) is outside AG IX-B here and takes
//     deferred_valuation_rate for that duration (us_stat_ag9.go).
//   - AG IX-B ¶4: how payments are split between an annuity and lump sums is
//     the valuation actuary's judgement, but a split that does not follow
//     ¶5 and ¶6(a) is valued under ¶6(b) or ¶6(c).
//   - AG IX-B ¶5: a block of contracts issued in a calendar year may be
//     valued at the immediate annuity rate if every contract meets the
//     115% test or the block's total guaranteed payments of no calendar year
//     after the first exceed 110% of the prior year's, counting contracts
//     with at least annual payments over five years or more; ¶5(b): the
//     comparison may be before or after the effect of mortality or any
//     certain period (ag9b_block_mortality).
//   - AG IX-B ¶6(a): payments meeting the test at the Plan Type A rate(s)
//     the test rests on; the others as deferred lump sums at the Plan Type
//     A rate for their own guarantee duration, year-of-issue rates.
//   - AG IX-B ¶6(b): (i) the level Plan Type A rate for the guarantee
//     duration from issue or purchase to the first payment's due date gives
//     PV(0); (ii) one rate for the first twenty contract years, then the
//     Plan Type A rate for guarantee durations over twenty years, reproduces
//     it, at most 115% of the step-one rate; (iii) the reserve is the
//     greater of the graded and the level; (iv) a year's issues may be
//     valued as one contract issued 1 July (ag9b_graded_cohort).
//
// Simplifications to review:
//   - The block is a band's issues of one calendar year (a band is an
//     issue-date range, so a year split by two bands is two blocks). Its
//     contracts are the in-force records the line reads, weighted by their
//     policy count at the valuation date, not the year's issues as written.
//   - The 110% test's first calendar year is the first with payments; a
//     later year after one without payments has an infinite ratio (fails).
//     With ag9_partial_first_year skip the ratio of the second calendar year
//     to a partial first one is not tested (a partial year: the block's
//     first payment one payment interval or more after 1 January); literal
//     otherwise.
//   - after (ag9b_block_mortality): each contract's expected payments from
//     issue on the band's standard valuation table (no impairment), the
//     certain period and guaranteed lump sums paid in every state.
//   - The split's passing part is the periodic payments up to 115% of the
//     passing level of the year before (a payment's share is its year's
//     passing level over its year's payments); its failing part every
//     step-up above that and every lump sum, each a deferred lump sum (never
//     a new annuity, the other treatment ¶1 allows). A lump sum due with a
//     periodic payment is not merged into it. Each year is capped by the
//     passing level of the year before (after a fall in the payments, the
//     lower level), not by that year's whole payments.
//   - Guarantee durations are whole years rounded up from policy months
//     (the first payment's month, a lump sum's month); 0 is in the 5 years or
//     less band.
//   - X's solve and PV(0) read the contract's schedule from issue (payments
//     before the valuation date included); the issue state's value. The
//     graded and level reserves are taken state by state at each month.
//   - The cohort's expected payments are after mortality (one contract
//     issued 1 July cannot be "before mortality" for life-contingent
//     payments); its rates are read at the issue year.
//   - Graded interest's level rate and the rate after twenty years are
//     deferred_valuation_rate at the bands of the first payment's guarantee
//     duration and of over 20 years; a fixed deferred_valuation_rate is the
//     same at both, and X is then that rate.
package reserves

import (
	"fmt"
	"math"
	"sort"
	"sync"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// AG IX-B's option values.
const (
	ag9bSplit        = "split"
	ag9bGraded       = "graded"
	ag9bBefore       = "before"
	ag9bAfter        = "after"
	ag9bContract     = "contract"
	ag9bIssueYear    = "issue_year"
	ag9bBlockGrowth  = 1.10 // a calendar year at most 110% of the year before
	ag9bGradedYears  = 20   // X for the first twenty contract years
	ag9bOver20Years  = 21   // a guarantee duration over twenty years
	ag9bBisectMax    = 0.5  // X is solved on [0, 0.5]
	ag9bBisectTol    = 1e-15
	ag9bBisectRounds = 300
)

// ag9bOptions are a spia band's AG IX-B options.
type ag9bOptions struct {
	method    string // "" (not applied), split, graded
	mortality string // before, after
	cohort    string // contract, issue_year
}

// ag9bOptionKeys are the band options this file reads.
var ag9bOptionKeys = []string{"ag9b_block_mortality", "ag9b_graded_cohort", "ag9b_method"}

// parseAG9BOptions reads the AG IX-B options of a spia band's options (str
// reads a string option).
func parseAG9BOptions(k func(string) string, str func(string) (string, bool)) (ag9bOptions, []error) {
	o := ag9bOptions{mortality: ag9bBefore, cohort: ag9bContract}
	var errs []error
	choice := func(key string, dst *string, values ...string) bool {
		s, ok := str(key)
		if !ok {
			return false
		}
		v, err := yamlx.Choice(k("options."+key), s, values...)
		if err != nil {
			errs = append(errs, err)
		}
		*dst = v
		return true
	}
	choice("ag9b_method", &o.method, ag9bSplit, ag9bGraded)
	if choice("ag9b_block_mortality", &o.mortality, ag9bBefore, ag9bAfter) && o.method == "" {
		errs = append(errs, fmt.Errorf("%s: read only with options.ag9b_method (split or graded)", k("options.ag9b_block_mortality")))
	}
	if choice("ag9b_graded_cohort", &o.cohort, ag9bContract, ag9bIssueYear) && o.method != ag9bGraded {
		errs = append(errs, fmt.Errorf("%s: read only with options.ag9b_method graded", k("options.ag9b_graded_cohort")))
	}
	return o, errs
}

// ag9bResult is how AG IX-B valued a contract that failed the immediate
// annuity test.
type ag9bResult struct {
	eligible bool   // its periodic payments start within 13 months, at least annual, five years or more
	block    string // the block test's result for it: "passes", "fails", "unknown"
	method   string // "" (valuation_rate, the block passes; or not eligible), split, graded
	toGraded bool   // split asked, graded used (¶4: the passing part still fails)
	stepUps  int    // split: periodic payments with a step-up above 115% split off as deferred lump sums
	cohort   bool   // X is the block's (ag9b_graded_cohort issue_year)
	level    float64
	after20  float64
	xSolved  float64 // graded: the solved X before the cap
	x        float64 // graded: X used
	capped   bool
}

// rateName is the band rate or method the contract took.
func (r *ag9bResult) rateName() string {
	switch {
	case !r.eligible:
		return "deferred_valuation_rate"
	case r.method == "":
		return "valuation_rate (AG IX-B block passes)"
	case r.toGraded:
		return "AG IX-B graded (split asked; the split's passing part fails)"
	}
	return "AG IX-B " + r.method
}

// describe is the contract's run-log note.
func (r *ag9bResult) describe() string {
	switch {
	case !r.eligible:
		return "AG IX-B: not applied (payments do not start within 13 months, at least annual, for five years or more)"
	case r.method == "":
		return "AG IX-B: the block passes the block test: the immediate annuity rate"
	case r.method == ag9bSplit && r.stepUps > 0:
		return fmt.Sprintf("AG IX-B: block %s; split: periodic payments to 115%% of the year before at %.4f%%, the step-ups above it in %d payments and the lump sums as deferred lump sums at their own guarantee durations", r.block, 100*r.level, r.stepUps)
	case r.method == ag9bSplit:
		return fmt.Sprintf("AG IX-B: block %s; split: periodic payments at %.4f%%, lump sums at their own guarantee durations", r.block, 100*r.level)
	}
	s := fmt.Sprintf("AG IX-B: block %s; graded: level %.4f%%, after 20 years %.4f%%, X %.10f%%", r.block, 100*r.level, 100*r.after20, 100*r.x)
	if r.capped {
		s += fmt.Sprintf(" (solved %.10f%%, capped at 115%%)", 100*r.xSolved)
	}
	if r.cohort {
		s += " (the issue year's cohort)"
	}
	if r.toGraded {
		s += "; split asked, but its passing part fails the immediate annuity test (AG IX-B ¶4)"
	}
	return s
}

// fullSchedule is the contract's schedule from issue, every payment and
// lump sum due (paid or not): the schedule AG IX-B's tests and X read.
func (c *payoutSetup) fullSchedule() (*projection.PaymentSchedule, error) {
	if c.full != nil {
		return c.full, nil
	}
	mp := c.mp
	a := &mp.Annuity
	if a.PaymentBasis == projection.PaymentCurrent {
		a.Payment, a.PaymentBasis = c.sch.Original, projection.PaymentOriginal
	}
	mp.PaidMonths, mp.DurationMonths = 0, 0
	a.PaymentsToDate, a.PaymentsToDateGiven = 0, false
	sch, err := mp.PaymentSchedule(0, c.months)
	if err != nil {
		return nil, err
	}
	c.full = &sch
	return c.full, nil
}

// testAmounts are a schedule's payments by policy month for AG IX's tests:
// the periodic payments, with the lump sums when lumps is set.
func testAmounts(sch *projection.PaymentSchedule, lumps bool) ([]bool, []float64) {
	if !lumps || !sch.HasLumps() {
		return sch.Due, sch.Amount
	}
	due, amt := make([]bool, len(sch.Due)), make([]float64, len(sch.Amount))
	for m := range due {
		lc, ll := sch.Lump(m)
		due[m], amt[m] = sch.Due[m] || lc+ll > 0, sch.Amount[m]+lc+ll
	}
	return due, amt
}

// ag9bTests are a contract's AG IX tests from issue: on every payment and
// lump sum (whole), and on the periodic payments alone (periodic).
func (c *payoutSetup) ag9bTests(band *usStatBand) (whole, periodic ag9Result, err error) {
	full, err := c.fullSchedule()
	if err != nil {
		return whole, periodic, err
	}
	issueMonth := int(c.mp.EffectiveIssueDate().Month())
	due, amt := testAmounts(full, true)
	if whole, err = ag9Test(due, amt, full.End(), issueMonth, band.payout.ag9); err != nil {
		return whole, periodic, fmt.Errorf("band %s: %w", band.name, err)
	}
	if periodic, err = ag9Test(full.Due, full.Amount, full.LastMonth(), issueMonth, band.payout.ag9); err != nil {
		return whole, periodic, fmt.Errorf("band %s (periodic payments): %w", band.name, err)
	}
	return whole, periodic, nil
}

// inBlockTest reports whether a contract's periodic payments count in the
// 110% test: at least annual at regular intervals, five years or more.
func inBlockTest(periodic *ag9Result) bool { return periodic.regular && periodic.fiveYear }

// valueAG9B values a contract that failed the immediate annuity test on a
// band with ag9b_method: nil (and no error) when AG IX-B does not apply to
// it (the caller values it as without AG IX-B).
func (c *payoutSetup) valueAG9B(band *usStatBand, q1, q2 []float64, blocks *ag9bBlocks) (*payoutValues, *ag9bResult, error) {
	_, periodic, err := c.ag9bTests(band)
	if err != nil {
		return nil, nil, err
	}
	res := &ag9bResult{eligible: periodic.within13 && inBlockTest(&periodic)}
	if !res.eligible {
		return nil, res, nil
	}
	key := blockKey{band: band.name, year: c.mp.IssueDate.Year()}
	blk := blocks.lookup(key)
	res.block = "unknown (not in the line's in-force pass)"
	if blk != nil {
		res.block = blk.verdict()
	}
	if blk != nil && blk.passes {
		rate, err := payoutRate(&c.mp, band, &c.sch, band.valuation, "valuation_rate")
		if err != nil {
			return nil, nil, err
		}
		return c.values(q1, q2, rate, nil), res, nil
	}
	if !band.deferred.given() {
		return nil, nil, fmt.Errorf("band %s: AG IX-B (ag9b_method %s) takes the Plan Type A rates from deferred_valuation_rate, which the band does not give", band.name, band.payout.ag9b.method)
	}
	res.method = band.payout.ag9b.method
	if res.method == ag9bSplit {
		scale, err := c.stepUpSplit(band, &periodic, res)
		if err != nil {
			return nil, nil, err
		}
		if !res.toGraded {
			pv, err := c.split(band, q1, q2, scale, res)
			return pv, res, err
		}
		res.method = ag9bGraded
	}
	pv, err := c.graded(band, q1, q2, blk, res)
	return pv, res, err
}

// planARate is deferred_valuation_rate for a guarantee duration of years
// whole years, at the contract's rate year.
func (c *payoutSetup) planARate(band *usStatBand, years int) (float64, error) {
	date, err := rateDate(&c.mp, band)
	if err != nil {
		return 0, err
	}
	v, err := band.deferred.atGuarantee(date.Year(), years)
	if err != nil {
		return 0, fmt.Errorf("band %s deferred_valuation_rate: %w", band.name, err)
	}
	return v, nil
}

// lumpGuaranteeYears is the whole years, rounded up, from issue to policy month m.
func lumpGuaranteeYears(m int) int { return (max(m, 0) + 11) / 12 }

// stepUpSplit is the passing share of each policy month's periodic
// payment (nil: all of it passes) for AG IX-B's split: year by year (the
// years of ag9_year_basis, on the schedule from issue), the passing level
// is the year's payments, at most 115% of the passing level of the year
// with payments before it (the first year's in full; under
// ag9_partial_first_year skip, the year after a partial first year in
// full too); a payment's share is its year's passing level over its
// payments. The rest of each payment, a step-up above 115%, is a deferred
// lump sum (AG IX-B ¶1, ¶6(a)). res counts the step-ups; it is sent to
// graded interest (¶4) only if the passing part, so split, still fails AG
// IX's test.
func (c *payoutSetup) stepUpSplit(band *usStatBand, periodic *ag9Result, res *ag9bResult) ([]float64, error) {
	full, err := c.fullSchedule()
	if err != nil {
		return nil, err
	}
	if imm, _ := periodic.immediateUnder(periodic.partial); imm {
		return nil, nil
	}
	issueMonth := int(c.mp.EffectiveIssueDate().Month())
	yearOf := func(m int) int {
		if band.payout.ag9.yearBasis == ag9Calendar {
			return (issueMonth - 1 + m) / 12
		}
		return m / 12
	}
	totals := map[int]float64{}
	var years []int
	for m, due := range full.Due {
		if !due || full.Amount[m] <= 0 {
			continue
		}
		y := yearOf(m)
		if _, ok := totals[y]; !ok {
			years = append(years, y)
		}
		totals[y] += full.Amount[m]
	}
	share := map[int]float64{}
	pass := 0.0
	for i, y := range years {
		p := totals[y]
		switch {
		case i == 0, i == 1 && periodic.partialFirst && periodic.partial == ag9PartialSkip:
			pass = p
		default:
			pass = min(p, ag9MaxGrowth*pass)
		}
		share[y] = pass / p
	}
	scale := make([]float64, c.months+1)
	passing := make([]float64, len(full.Amount))
	for m := range scale {
		scale[m] = 1
		if m < len(full.Due) && full.Due[m] && full.Amount[m] > 0 {
			scale[m] = share[yearOf(m)]
			passing[m] = full.Amount[m] * scale[m]
			if scale[m] < 1 {
				res.stepUps++
			}
		}
	}
	t, err := ag9Test(full.Due, passing, full.LastMonth(), issueMonth, band.payout.ag9)
	if err != nil {
		return nil, fmt.Errorf("band %s (the split's passing part): %w", band.name, err)
	}
	res.toGraded = !t.immediate
	return scale, nil
}

// split is AG IX-B ¶6(a): the passing periodic payments (scale: each
// month's passing share, nil for all) at the Plan Type A rate for the first
// payment's guarantee duration; each step-up above them and each lump sum a
// deferred lump sum at the Plan Type A rate for its own guarantee duration
// (issue to that payment); the reserve the parts' sum.
func (c *payoutSetup) split(band *usStatBand, q1, q2 []float64, scale []float64, res *ag9bResult) (*payoutValues, error) {
	level, err := c.planARate(band, lumpGuaranteeYears(c.sch.FirstMonth))
	if err != nil {
		return nil, err
	}
	res.level = level
	part := *c
	part.rules.part = &payPart{periodic: true, scale: scale}
	pv := part.values(q1, q2, level, nil)
	// The step-ups and the lump sums, by rate.
	type failing struct {
		excess []float64 // the step-up share of each month's payment
		lumps  []bool
	}
	byRate := map[float64]*failing{}
	var rates []float64
	at := func(m int) (*failing, error) {
		r, err := c.planARate(band, lumpGuaranteeYears(m))
		if err != nil {
			return nil, err
		}
		if byRate[r] == nil {
			byRate[r] = &failing{}
			rates = append(rates, r)
		}
		return byRate[r], nil
	}
	for m, s := range scale {
		if s >= 1 {
			continue
		}
		f, err := at(m)
		if err != nil {
			return nil, err
		}
		if f.excess == nil {
			f.excess = make([]float64, c.months+1)
		}
		f.excess[m] = 1 - s
	}
	var lumps []projection.LumpSum
	if c.mp.Annuity.LumpSums != nil {
		lumps = c.mp.Annuity.LumpSums.Sums
	}
	for _, l := range lumps {
		f, err := at(l.Month)
		if err != nil {
			return nil, err
		}
		if f.lumps == nil {
			f.lumps = make([]bool, c.months+1)
		}
		if l.Month <= c.months {
			f.lumps[l.Month] = true
		}
	}
	var tmp *payoutValues
	for _, r := range rates {
		f := byRate[r]
		part.rules.part = &payPart{periodic: f.excess != nil, scale: f.excess, lumps: f.lumps}
		tmp = part.values(q1, q2, r, tmp)
		for s := range pv.v {
			for m := range pv.v[s] {
				pv.v[s][m] += tmp.v[s][m]
				pv.pay[s][m] += tmp.pay[s][m]
			}
		}
	}
	pv.rules = c.rules
	return pv, nil
}

// gradedFactors are monthly discount factors over months months: X for the
// first gradedMonths, then after.
func gradedFactors(x, after float64, gradedMonths, months int, into []float64) []float64 {
	f := resizeFloats(into, months)
	vx, va := math.Pow(1+x, -1.0/12), math.Pow(1+after, -1.0/12)
	for m := range f {
		f[m] = va
		if m < gradedMonths {
			f[m] = vx
		}
	}
	return f
}

func resizeFloats(x []float64, n int) []float64 {
	if cap(x) < n {
		return make([]float64, n)
	}
	return x[:n]
}

// gradedRates are graded interest's level rate L (¶6(b)(i)), the rate
// after twenty years, and the cap on X.
func (c *payoutSetup) gradedRates(band *usStatBand, firstMonth int) (level, after, xCap float64, err error) {
	if level, err = c.planARate(band, lumpGuaranteeYears(firstMonth)); err != nil {
		return
	}
	if after, err = c.planARate(band, ag9bOver20Years); err != nil {
		return
	}
	xCap, err = gradedCap(level)
	return
}

// gradedCap is 115% of the level rate, through GradedRateCap in basis
// points.
func gradedCap(level float64) (float64, error) {
	bp, err := decimalBP(level)
	if err != nil {
		return 0, fmt.Errorf("AG IX-B graded: the level Plan Type A rate %v: %w (the 115%% cap is taken in basis points)", level, err)
	}
	return float64(GradedRateCap(bp)) / (rawPerBP * 10000), nil
}

// solveX solves X so pv(X) = target by bisection on [0, 0.5], pv
// decreasing in X; the bound reached when the target is outside.
func solveX(pv func(float64) float64, target float64) float64 {
	lo, hi := 0.0, ag9bBisectMax
	for i := 0; i < ag9bBisectRounds && hi-lo > ag9bBisectTol; i++ {
		mid := (lo + hi) / 2
		if pv(mid) > target {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2
}

// graded is AG IX-B ¶6(b): X solved per contract (or the block's, under
// ag9b_graded_cohort issue_year), the reserve the greater of the graded and
// the level reserve, state by state.
func (c *payoutSetup) graded(band *usStatBand, q1, q2 []float64, blk *blockResult, res *ag9bResult) (*payoutValues, error) {
	level, after, xCap, err := c.gradedRates(band, c.sch.FirstMonth)
	if err != nil {
		return nil, err
	}
	res.level, res.after20 = level, after
	gradedMonths := 12 * ag9bGradedYears
	switch {
	case band.payout.ag9b.cohort == ag9bIssueYear && blk != nil && blk.cohortSolved:
		res.cohort = true
		res.xSolved, res.x, res.capped = blk.xSolved, blk.x, blk.capped
		gradedMonths = 12*ag9bGradedYears + 7 - int(c.mp.EffectiveIssueDate().Month()) // to 1 July twenty years on
	default:
		full, err := c.fullSchedule()
		if err != nil {
			return nil, err
		}
		fs := *c
		fs.sch = *full
		st := c.issueState()
		pv0 := fs.values(q1, q2, level, nil).at(st, 0)
		g := &gradedDiscount{}
		d := discount{graded: g}
		var tmp *payoutValues
		res.xSolved = solveX(func(x float64) float64 {
			g.factor = gradedFactors(x, after, gradedMonths, c.months, g.factor)
			tmp = fs.valuesWith(q1, q2, &d, tmp)
			return tmp.at(st, 0)
		}, pv0)
		res.x, res.capped = min(res.xSolved, xCap), res.xSolved > xCap
	}
	d := discount{rate: res.x, graded: &gradedDiscount{factor: gradedFactors(res.x, after, gradedMonths, c.months, nil)}}
	pv := c.valuesWith(q1, q2, &d, nil)
	lv := c.values(q1, q2, level, nil)
	for s := range pv.v {
		for m := range pv.v[s] {
			pv.v[s][m] = max(pv.v[s][m], lv.v[s][m])
		}
	}
	return pv, nil
}

// --- The block test ----------------------------------------------------------

// blockKey names a block: a band's issues of one calendar year.
type blockKey struct {
	band string
	year int
}

// blockAcc is a block's totals as the in-force pass reads it.
type blockAcc struct {
	totals        map[int]float64 // guaranteed payments by calendar year (the 110% test's contracts)
	counted, left int             // records in the 110% test, records left out of it
	policies      float64
	allPass       bool      // every record passes the immediate annuity test
	firstMonth    int       // the earliest first payment, in calendar months from January of the issue year
	interval      int       // the shortest payment interval seen (months)
	partialSkip   bool      // the band's ag9_partial_first_year is skip
	cohort        bool      // the band grades by issue-year cohort
	cohortPay     []float64 // expected payments by month from 1 July, offset cohortOffset
	cohortFirst   int       // earliest first payment, months from 1 July
	cohortRate    *usStatBand
	cohortDate    projection.ModelPoint // a record of the block (the cohort's rate year)
	cohortSeen    bool
}

// cohortOffset is the cohort stream's index of 1 July (a January issue's
// month 0 is six months before it).
const cohortOffset = 6

// blockResult is a block's result.
type blockResult struct {
	key                  blockKey
	counted, left        int
	policies             float64
	allPass, passes      bool
	worst                float64
	worstYear            int
	cohortSolved, capped bool
	xSolved, x           float64
	cohortErr            error
}

// verdict is "passes" or "fails".
func (b *blockResult) verdict() string {
	if b.passes {
		return "passes"
	}
	return "fails"
}

// ag9bBlocks are a line's blocks: accumulated by the in-force pass, then
// tested once (finish); read by every worker after.
type ag9bBlocks struct {
	mu      sync.Mutex
	acc     map[blockKey]*blockAcc
	results map[blockKey]*blockResult
	done    bool
	lines   []string
}

// lookup is a block's result (nil when none).
func (b *ag9bBlocks) lookup(k blockKey) *blockResult {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.results[k]
}

// wants reports whether the product's bands apply AG IX-B and the blocks
// are not yet tested.
func (u *USStat) wantsBlocks() bool {
	if u.blocks == nil || u.product == "" {
		return false
	}
	u.blocks.mu.Lock()
	done := u.blocks.done
	u.blocks.mu.Unlock()
	if done {
		return false
	}
	for _, b := range u.basis.products[u.product] {
		if b.payout != nil && b.payout.ag9b.method != "" {
			return true
		}
	}
	return false
}

// observe adds an in-force record to its block. A record the method cannot
// read is left out (its projection reports it).
func (u *USStat) observe(mp *projection.ModelPoint) {
	if u.blocks == nil || !usStatPayoutProduct(u.product) {
		return
	}
	pb, err := u.basis.resolve(u.product, mp)
	if err != nil || pb.band.payout == nil || pb.band.payout.ag9b.method == "" {
		return
	}
	band := pb.band
	c, err := preparePayout(mp, band)
	if err != nil {
		return
	}
	whole, periodic, err := c.ag9bTests(band)
	if err != nil {
		return
	}
	full, _ := c.fullSchedule()
	issue := c.mp.EffectiveIssueDate()
	key := blockKey{band: band.name, year: mp.IssueDate.Year()}
	var amounts []float64
	if band.payout.ag9b.mortality == ag9bAfter || band.payout.ag9b.cohort == ag9bIssueYear {
		amounts = c.expected(full)
	}
	u.blocks.mu.Lock()
	defer u.blocks.mu.Unlock()
	if u.blocks.acc == nil {
		u.blocks.acc = map[blockKey]*blockAcc{}
	}
	a := u.blocks.acc[key]
	if a == nil {
		a = &blockAcc{totals: map[int]float64{}, allPass: true, firstMonth: math.MaxInt32, interval: 12,
			partialSkip: band.payout.ag9.partial == ag9PartialSkip, cohort: band.payout.ag9b.cohort == ag9bIssueYear,
			cohortFirst: math.MaxInt32, cohortRate: band}
		u.blocks.acc[key] = a
	}
	a.allPass = a.allPass && whole.immediate
	if !inBlockTest(&periodic) {
		a.left++
		return
	}
	a.counted++
	a.policies += mp.PolicyCount
	im := int(issue.Month()) - 1 // calendar months from January of the issue year to policy month 0
	a.firstMonth = min(a.firstMonth, im+whole.firstMonth)
	a.interval = min(a.interval, max(periodic.interval, 1))
	due, amt := testAmounts(full, true)
	for m := range due {
		x := amt[m]
		if band.payout.ag9b.mortality == ag9bAfter {
			x = amounts[m]
		}
		if x != 0 {
			a.totals[issue.Year()+(im+m)/12] += x * mp.PolicyCount
		}
	}
	if a.cohort {
		a.cohortDate = c.mp
		a.cohortSeen = true
		for m, x := range amounts {
			if x == 0 {
				continue
			}
			t := im + m - 6 + cohortOffset // months from 1 July, offset
			if t >= len(a.cohortPay) {
				a.cohortPay = append(a.cohortPay, make([]float64, t+1-len(a.cohortPay))...)
			}
			a.cohortPay[t] += x * mp.PolicyCount
		}
		a.cohortFirst = min(a.cohortFirst, im+whole.firstMonth-6)
	}
}

// expected are a contract's expected payments by policy month from issue
// (schedule full): each state's payments weighted by the probability of
// being in it, on the band's standard valuation table.
func (c *payoutSetup) expected(full *projection.PaymentSchedule) []float64 {
	r := c.rules
	out := make([]float64, len(full.Due))
	var st states
	st[c.issueState()] = 1
	var pay [nStates]float64
	for m := range out {
		r.payments(m, full, &pay)
		for s := range st {
			out[m] += st[s] * pay[s]
		}
		q1, q2 := 0.0, 0.0
		if r.mortality(m) {
			q1 = c.pb.monthly(c.q1, m)
			if c.joint {
				q2 = c.pb.monthly(c.q2, m)
			}
		}
		st = r.endOfMonth(st, q1, q2, m)
	}
	return out
}

// finish tests every block once, and keeps the run-log lines.
func (b *ag9bBlocks) finish() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done {
		return
	}
	b.done = true
	b.results = map[blockKey]*blockResult{}
	keys := make([]blockKey, 0, len(b.acc))
	for k := range b.acc {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].band != keys[j].band {
			return keys[i].band < keys[j].band
		}
		return keys[i].year < keys[j].year
	})
	passed, failed := 0, 0
	for i, k := range keys {
		a := b.acc[k]
		r := a.test(k)
		if a.cohort && a.cohortSeen {
			a.solveCohort(r)
		}
		b.results[k] = r
		if r.passes {
			passed++
		} else {
			failed++
		}
		if i < yamlx.MaxRecordNotes {
			b.lines = append(b.lines, r.line())
		}
	}
	if n := len(keys) - yamlx.MaxRecordNotes; n > 0 {
		b.lines = append(b.lines, fmt.Sprintf("AG IX-B: %d more blocks not listed (the first %d are); %d blocks pass, %d fail in all", n, yamlx.MaxRecordNotes, passed, failed))
	}
	b.acc = nil
}

// test is the block test on a block's totals: (a) every contract passes,
// or (b) no calendar year after the first above 110% of the one before.
func (a *blockAcc) test(k blockKey) *blockResult {
	r := &blockResult{key: k, counted: a.counted, left: a.left, policies: a.policies, allPass: a.allPass}
	years := make([]int, 0, len(a.totals))
	for y := range a.totals {
		years = append(years, y)
	}
	sort.Ints(years)
	ratio := func(y int) float64 {
		prev, cur := a.totals[y-1], a.totals[y]
		if prev == 0 {
			return math.Inf(1)
		}
		return cur / prev
	}
	if len(years) > 0 {
		first, last := years[0], years[len(years)-1]
		// A partial first calendar year: its first payment one interval or
		// more after 1 January.
		partial := a.firstMonth%12 >= a.interval
		for y := first + 1; y <= last; y++ {
			if a.totals[y] == 0 && a.totals[y-1] == 0 {
				continue
			}
			if y == first+1 && partial && a.partialSkip {
				continue
			}
			if v := ratio(y); r.worstYear == 0 || v > r.worst {
				r.worst, r.worstYear = v, y
			}
		}
	}
	r.passes = a.counted > 0 && (a.allPass || r.worst <= ag9bBlockGrowth+ag9GrowthTolerance)
	return r
}

// solveCohort solves the block's X (ag9b_graded_cohort issue_year): its
// issues as one contract issued 1 July, on their expected payments.
func (a *blockAcc) solveCohort(r *blockResult) {
	band := a.cohortRate
	c := &payoutSetup{mp: a.cohortDate}
	// The rates of the issue year (not the contracts' rate years).
	tmp := *band
	pbCopy := *band.payout
	pbCopy.rateYear = rateYearIssue
	tmp.payout = &pbCopy
	level, after, xCap, err := c.gradedRates(&tmp, max(a.cohortFirst, 0))
	if err != nil {
		r.cohortErr = err
		return
	}
	pv := func(rate func(t int) float64) float64 {
		s := 0.0
		for i, x := range a.cohortPay {
			if x != 0 {
				s += x * rate(i-cohortOffset)
			}
		}
		return s
	}
	pv0 := pv(func(t int) float64 { return math.Pow(1+level, -float64(t)/12) })
	g := 12 * ag9bGradedYears
	r.xSolved = solveX(func(x float64) float64 {
		return pv(func(t int) float64 {
			if t <= g {
				return math.Pow(1+x, -float64(t)/12)
			}
			return math.Pow(1+x, -float64(g)/12) * math.Pow(1+after, -float64(t-g)/12)
		})
	}, pv0)
	r.x, r.capped, r.cohortSolved = min(r.xSolved, xCap), r.xSolved > xCap, true
}

// line is a block's run-log line.
func (r *blockResult) line() string {
	s := fmt.Sprintf("AG IX-B block (band %s, issued %d): %d model points (%.2f policies) in the 110%% test, %d left out (payments not at least annual or under five years)",
		r.key.band, r.key.year, r.counted, r.policies, r.left)
	if r.allPass {
		s += "; every contract passes the 115% test"
	}
	switch {
	case r.worstYear != 0 && math.IsInf(r.worst, 1):
		s += fmt.Sprintf("; worst ratio: payments in calendar year %d after a year without", r.worstYear)
	case r.worstYear != 0:
		s += fmt.Sprintf("; worst ratio %.6f in calendar year %d", r.worst, r.worstYear)
	}
	if r.passes {
		s += ": passes (contracts failing the immediate annuity test keep valuation_rate)"
	} else {
		s += ": fails (contracts failing the immediate annuity test take ag9b_method)"
	}
	if r.cohortSolved {
		s += fmt.Sprintf("; cohort X %.10f%%", 100*r.x)
		if r.capped {
			s += fmt.Sprintf(" (solved %.10f%%, capped at 115%%)", 100*r.xSolved)
		}
	}
	if r.cohortErr != nil {
		s += "; cohort X not solved: " + r.cohortErr.Error() + " (each contract solves its own)"
	}
	return s
}

// notes are the blocks' run-log lines (none before finish).
func (b *ag9bBlocks) notes() []string {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.lines...)
}
