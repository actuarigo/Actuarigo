package assets

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Balloon extension (AM2b): when rates are up at a mortgage's balloon, a
// share of the balloon fails to refinance and extends. Off by default
// (D15): on for a holding only when the portfolio assumptions'
// extension.trigger, .share and .months all resolve for it.
//
// At the holding's final principal month T (its maturity), if the balloon
// (the par left after the month's scheduled level-payment principal) is
// above 0 and, with R the refinance term in months and coupon the loan's
// rate for the period ending at T (D6),
//
//	cv.Rate(T, R) + marketSpread(T) − coupon ≥ trigger
//
// then share × balloon extends to T' = T + months; the rest is paid at T.
// The extended part keeps its coupon (a floater keeps resetting) on
// payment months every 12 / payment_frequency after T, keeps amortizing as
// its original schedule would have (the level payment on the original
// amortization term continued past T; interest only stays interest only)
// and pays off at T' (or at its last amortizing payment, if that is
// sooner). It is tested once only (D7): at T' it pays off whatever rates
// are then.
//
// At T its book value is its par (the schedule amortized to par at the
// balloon); a fixed loan's book yield for it is coupon / 12, at which par
// prices at par on monthly accruals; a floater's balance-weighted
// amortization has nothing left to amortize. No gain or loss at T.
//
// The extended schedule is the holding's own: the step clones its Bond
// (shared by every scenario and solve that projects the config) with the
// payment months, period rates, amortizing payments left, maturity and
// book yield continued to T', and points the holding at the clone, so the
// accrual, valuation, analytics, snapshot rows and strategies'
// remaining term (Holding.MaturityMonth) see the new schedule. Before T,
// valuation ignores the possibility of extension (not option-adjusted).
//
// CMBS windows (AM3a, spec choice 2): the rules may also reach a
// structured holding of structure cmbs (CLO and ABS are refused). Its test
// is the same, once, at the window end T (its final principal month), the
// balloon being the whole par left before T's principal; share of it
// extends, the rest is paid at T, and the extended part keeps its coupon
// and is paid straight-line on the payment dates in (T, T + months] (D16),
// the window's new end T' = T + months. A blank refinance_term_years is 10
// years for a tranche (cmbsRefinanceYears). The step is the same: only the
// continuation of the schedule past T differs (extendShape).

// extensionRule is a holding's extension rule, resolved at load (pool.go).
type extensionRule struct {
	trigger float64 // the rate gap, a decimal, at least 0
	share   float64 // the share of the balloon that extends, above 0, at most 1
	months  int     // how long it extends, above 0
	refi    int     // the refinance term R in months
}

// extensionTol is how far below trigger a rate gap still meets it: the
// rounding of a gap of rates (a curve's rate, a spread solved by
// bisection, a coupon) that is exactly the trigger in decimal. A
// hundred-millionth of a basis point.
const extensionTol = 1e-12

// extensionKeys are the portfolio assumptions file's extension keys, the
// three that switch it on first.
type extensionKeys struct {
	Trigger            assumptions.HoldingRules[float64] `yaml:"trigger" blank:"0" blankclass:"feature"`
	Share              assumptions.HoldingRules[float64] `yaml:"share" blank:"0" blankclass:"split"`
	Months             assumptions.HoldingRules[float64] `yaml:"months" blank:"0" blankclass:"feature"`
	RefinanceTermYears assumptions.HoldingRules[float64] `yaml:"refinance_term_years" blank:"the loan's original term" blankclass:"feature"` // optional; default the loan's original term
}

// loadExtension names and checks the file's extension keys into a.
func (a *ClassAssumptions) loadExtension(f *extensionKeys) []error {
	if !f.Trigger.IsSet() && !f.Share.IsSet() && !f.Months.IsSet() && !f.RefinanceTermYears.IsSet() {
		return []error{errors.New("extension is empty: give trigger, share and months (for example 0.01, 0.5 and 24), or remove extension")}
	}
	a.extension = *f
	x := &a.extension
	x.Trigger = x.Trigger.Named("extension.trigger")
	x.Share = x.Share.Named("extension.share")
	x.Months = x.Months.Named("extension.months")
	x.RefinanceTermYears = x.RefinanceTermYears.Named("extension.refinance_term_years")
	errs := x.Trigger.Validate(func(v float64) error {
		if !(v >= 0 && v < 1) {
			return fmt.Errorf("extension.trigger = %v looks wrong: the rate gap is a decimal (0.01 for 100 bps), at least 0", v)
		}
		return nil
	})
	errs = append(errs, x.Share.Validate(func(v float64) error {
		if !(v > 0 && v <= 1) {
			return fmt.Errorf("extension.share = %v must be above 0 and at most 1 (0.5 extends half the balloon)", v)
		}
		return nil
	})...)
	errs = append(errs, x.Months.Validate(wholeAbove0("extension.months", "months", yamlx.MaxBondTermYears*12))...)
	errs = append(errs, x.RefinanceTermYears.Validate(wholeAbove0("extension.refinance_term_years", "years", yamlx.MaxBondTermYears))...)
	return errs
}

// wholeAbove0 checks a value is a whole number of unit, above 0 and at
// most limit.
func wholeAbove0(key, unit string, limit int) func(float64) error {
	return func(v float64) error {
		if !(v > 0) || v != math.Trunc(v) {
			return fmt.Errorf("%s = %v must be a whole number of %s, above 0", key, v, unit)
		}
		if v > float64(limit) {
			return yamlx.OverLimit(key, fmt.Sprint(v), fmt.Sprint(limit), "check the "+unit)
		}
		return nil
	}
}

// extensionFor resolves the extension rule for a holding: nil when none of
// trigger, share and months has a value for it; an error when some do and
// another is not given for it (D15; a rule with no value is a trigger of 0,
// and no extension for a share or months), or when they reach a holding that is neither a mortgage
// nor a CMBS tranche. b is the holding (for the default refinance term).
func (a *ClassAssumptions) extensionFor(h assumptions.Holding, b *Bond, misses *assumptions.HoldingMisses) (*extensionRule, error) {
	x := &a.extension
	keys := []struct {
		name string
		r    *assumptions.HoldingRules[float64]
	}{{"trigger", &x.Trigger}, {"share", &x.Share}, {"months", &x.Months}}
	var on, off []string
	none := false // its share or months blank: nothing extends
	for _, k := range keys {
		switch {
		case !k.r.IsSet() || k.r.NoRow(h, misses): // a table with no row: as the key not given (TB1b)
			off = append(off, k.name)
		case k.r.Matches(h):
			on = append(on, k.name)
		case !k.r.LeftOut(h):
			off = append(off, k.name)
		default: // a rule with no value: a trigger of 0, no share or months
			none = none || k.name != "trigger"
		}
	}
	refi := x.RefinanceTermYears.IsSet() && !x.RefinanceTermYears.NoRow(h, misses) && x.RefinanceTermYears.Matches(h)
	cmbs := b.Structured != nil && b.Structured.Structure == "cmbs"
	switch {
	case len(on) == 0 && !refi:
		return nil, nil
	case h.Kind != KindMortgages && !cmbs:
		what := "a " + strings.TrimSuffix(h.Kind, "s") + " holding"
		if b.Structured != nil {
			what = map[string]string{"clo": "a CLO tranche", "abs": "an ABS tranche"}[b.Structured.Structure]
		}
		return nil, fmt.Errorf("extension: %s is %s, and the extension rules reach it: extension applies to mortgage and CMBS holdings (give the rules kind: mortgages, or sector: cmbs)", holdingName(h), what)
	case len(on) == 0:
		return nil, nil // refinance_term_years alone: the rule is off
	case len(off) > 0:
		verb := map[bool]string{true: "does", false: "do"}
		return nil, fmt.Errorf("extension: %s: %s resolve%s for it but %s %s not: an extension rule needs trigger, share and months together, or none of them",
			holdingName(h), strings.Join(on, " and "), map[bool]string{true: "s", false: ""}[len(on) == 1], strings.Join(off, " and "), verb[len(off) == 1])
	case none:
		return nil, nil
	}
	rule := &extensionRule{}
	var months float64
	var errs []error
	for _, v := range []struct {
		r   *assumptions.HoldingRules[float64]
		dst *float64
	}{{&x.Trigger, &rule.trigger}, {&x.Share, &rule.share}, {&x.Months, &months}} {
		got, err := v.r.ForHolding(h)
		errs = append(errs, err)
		*v.dst = got
	}
	rule.months = int(months)
	switch {
	case refi:
		years, err := x.RefinanceTermYears.ForHolding(h)
		errs = append(errs, err)
		rule.refi = int(years) * 12
	case cmbs:
		rule.refi = cmbsRefinanceYears * 12
	default:
		rule.refi = originalTermMonths(b)
	}
	return rule, errors.Join(errs...)
}

// cmbsRefinanceYears is a CMBS tranche's refinance term when
// extension.refinance_term_years is blank: the conduit loans' usual term
// (the tranche has no origination date). A method default, not an
// assumption: a rule overrides it.
const cmbsRefinanceYears = 10

// originalTermMonths is a loan's original term, maturity_date −
// origination_date rounded to whole years (at least 1), in months: the
// refinance term when extension.refinance_term_years is blank (a method
// default, not an assumption).
func originalTermMonths(b *Bond) int {
	years := b.Maturity.Sub(b.Mortgage.Origination).Hours() / 24 / 365.25
	return max(int(math.Round(years)), 1) * 12
}

// extension is a holding's extension in its step (events.x): the rule,
// its shape's continuation (chosen at build), and whether it has been
// tested and taken. nil when no rule is on.
type extension struct {
	extensionRule
	*extendShape
	tested, extended bool
}

// extendShape is what an extension does that depends on the holding's
// schedule shape, chosen once when the step is built (newExtension): a
// mortgage's level payment (levelExtension) or a CMBS tranche's window
// (windowExtension, AM3a). The test, the clone and the series are the
// step's own (extend).
type extendShape struct {
	// scheduled is the share of the par outstanding the final principal
	// month repays on schedule, the balloon apart (j its payment, coupon
	// its period rate): what is left, 1 − scheduled, is the balloon.
	scheduled func(b *Bond, j int, coupon float64) float64
	// cont fills the extended schedule run from month (k its index) on, for
	// the extended loan nb cloned from b, run[k] already the share repaid at
	// month; it returns run (shortened when the loan ends sooner) and its
	// prepayment vector (nil: none).
	cont func(e *events, b, nb *Bond, month, k int, run []float64) (sched, prepay []float64)
	// resolves reports a floater valued on its own copy of the schedule,
	// re-solved at each reset (a level-payment loan's, events.resolve).
	resolves bool
}

// levelExtension continues a mortgage's level-payment amortization past its
// balloon (AM2b).
var levelExtension = &extendShape{
	scheduled: func(b *Bond, j int, coupon float64) float64 { return b.levelPrincipal(b.levelN[j], coupon) },
	cont:      (*events).continueLevel,
	resolves:  true,
}

// windowExtension continues a CMBS tranche's window (AM3a): the whole par
// left before the window end's principal is the balloon, and the extended
// part is paid straight-line on the payment dates after the old window end
// (D16).
var windowExtension = &extendShape{
	scheduled: func(*Bond, int, float64) float64 { return 0 },
	cont:      (*events).continueWindow,
}

// newExtension is b's extension state for its step: nil without a rule,
// or for a holding with neither a level-payment schedule nor a window. A
// holding already extended (its row's extended: 1, AM4a) is in extension
// from the start, tested: no rule is applied to it again (D7).
func newExtension(b *Bond) *extension {
	if b.alreadyExtended() {
		return &extension{tested: true, extended: true}
	}
	if b.extension == nil {
		return nil
	}
	x := &extension{extensionRule: *b.extension}
	switch {
	case b.Mortgage != nil && b.levelN != nil:
		x.extendShape = levelExtension
	case b.Structured != nil:
		x.extendShape = windowExtension
	default:
		return nil
	}
	return x
}

// extend is the step's slot 3 at month (t = month − 1), after the coupon
// and before the scheduled principal: once, at the final principal month,
// it tests the trigger and, when it is met, extends share × balloon (the
// file comment), rewriting the step's schedule from this month so that
// slot 4 repays the rest. A no-op without an extension, after the test, or
// for a loan whose final principal month is not its maturity (fully
// amortized: nothing to extend).
func (e *events) extend(h *Holding, month, t int, cv Curve, r *Result) {
	x := e.x
	if x == nil || x.tested || month != e.final {
		return
	}
	x.tested = true
	b := h.Bond
	j := len(b.couponMonths) - 1
	if b.couponMonths[j] != month {
		return
	}
	coupon := b.periodRates[j]
	reg := x.scheduled(b, j, coupon) // the month's scheduled principal, the balloon apart
	if reg >= 1 {
		return
	}
	// A structured holding's legal final date inside the extension: the
	// extension pays as it would up to that date, and the rest on it
	// (owner decision on group 85); on the window end, nothing extends.
	legal, capped := b.legalFinalMonths()
	capped = capped && legal < x.months
	if capped && legal <= 0 {
		return
	}
	if cv.Rate(month, x.refi)+b.marketSpread(month)-coupon < x.trigger-extensionTol {
		return
	}
	extended := x.share * (1 - reg) // of the par outstanding
	x.extended = true
	if r.ExtendedPrincipal != nil {
		r.ExtendedPrincipal[t] += extended * h.Par
	}

	nb := b.extendedTo(month, month+x.months, cv)
	k := month - e.from - 1
	run := make([]float64, nb.MaturityMonth()-e.from)
	copy(run, e.sched[:k])
	run[k] = 1 - extended
	run, prepay := x.cont(e, b, nb, month, k, run)
	if capped {
		end := k + legal // the legal final month's index
		run = run[:end+1]
		run[end] = 1
		if prepay != nil {
			prepay = prepay[:end+1]
		}
		nb = b.extendedTo(month, month+legal, cv)
	}
	val := &schedule{sched: run, prepay: prepay, from: e.from, balSum: make([]float64, len(run))}
	resolve := b.Floating && x.resolves
	if resolve {
		// Projected on run at the scenario's reset rates; valued on its own
		// copy, the payment re-solved at each reset (resolve).
		val.sched, val.run = slices.Clone(run), run
	}
	val.setBalSum(k)
	nb.sch = val
	h.Bond = nb
	e.sched, e.prepay, e.balSum, e.final = run, prepay, val.balSum, nb.MaturityMonth()
	if resolve {
		e.val = val
		e.resolve(h, month)
	}
}

// continueLevel is the level-payment continuation (AM2b): the loan keeps
// amortizing past T on its level payment, pays off at T' or at its last
// amortizing payment if that is sooner, and a prepaying loan goes on
// prepaying.
func (e *events) continueLevel(b, nb *Bond, month, k int, run []float64) (sched, prepay []float64) {
	nb.fillLevel(run, e.from, month, func(i int) float64 { return nb.periodRates[i] })
	if end := k + 1 + slices.Index(run[k+1:], 1) + 1; end < len(run) {
		// The amortization ends before T': the loan pays off at its last
		// payment.
		nb.truncate(e.from + end)
		run = run[:end]
	}
	// A prepaying loan goes on prepaying over the extended months, at its
	// CPR by loan year (prepayment.go).
	prepay, rates := e.extendPrepay(b, nb, month, k, run)
	if rates != nil {
		e.penaltyRate = rates
	}
	return run, prepay
}

// continueWindow is the window continuation (AM3a): the extended part is
// paid straight-line on nb's payment months after month (the old window
// end), w_1 < … < w_n = T', the share of the par outstanding at w_i being
// 1 / (n − i + 1), as the window's own (windowSchedule).
func (e *events) continueWindow(_, nb *Bond, month, _ int, run []float64) (sched, prepay []float64) {
	n := 0
	for _, u := range nb.couponMonths {
		if u > month {
			n++
		}
	}
	i := 0
	for _, u := range nb.couponMonths {
		if u > month {
			run[u-e.from-1] = 1 / float64(n-i)
			i++
		}
	}
	return run, nil
}

// extendedTo is a copy of the loan b extended from its maturity month to
// month end: payment months continuing every step months after it, and end;
// each new period's rate (fixed: the coupon; floating: the scenario's index
// rate at the period's start plus the margin, bounded); the amortizing
// payments left counting on down (interest only stays interest only); the
// maturity date moved by the extension's months; a fixed loan's book yield
// coupon / 12 (par prices at par). The copy owns its slices.
func (b *Bond) extendedTo(from, end int, cv Curve) *Bond {
	nb := *b
	step := b.step()
	j := len(b.couponMonths) - 1
	nb.couponMonths = slices.Clone(b.couponMonths)
	for m := from + step; m < end; m += step {
		nb.couponMonths = append(nb.couponMonths, m)
	}
	nb.couponMonths = append(nb.couponMonths, end)
	n := len(nb.couponMonths)
	nb.periodRates = make([]float64, n)
	copy(nb.periodRates, b.periodRates)
	if b.levelN != nil { // a window (AM3a) has no level payment
		nb.levelN = make([]int, n)
		copy(nb.levelN, b.levelN)
	}
	for i := j + 1; i < n; i++ {
		nb.periodRates[i] = b.CouponRate
		if b.Floating {
			nb.periodRates[i] = b.bounded(cv.Rate(nb.couponMonths[i-1], b.IndexMonths) + b.Spread)
		}
		if b.levelN != nil && b.levelN[j] > 0 {
			nb.levelN[i] = max(b.levelN[j]-(i-j), 1)
		}
	}
	nb.Maturity = addMonths(b.Maturity, end-from)
	if !b.Floating {
		nb.bookYield = b.CouponRate / 12
	}
	return &nb
}

// truncate ends the extended loan nb at month end, one of its payment
// months (its last amortizing payment).
func (b *Bond) truncate(end int) {
	i := slices.Index(b.couponMonths, end) + 1
	b.couponMonths, b.periodRates, b.levelN = b.couponMonths[:i], b.periodRates[:i], b.levelN[:i]
}

// extendedPar is the par of h outstanding in extension: its par once its
// balloon has extended, else 0 (and for a holding without an extension).
func (e *events) extendedPar(h *Holding) float64 {
	if e == nil || e.x == nil || !e.x.extended {
		return 0
	}
	return h.Par
}

// alreadyExtended reports a mortgage or CMBS tranche whose row says it is
// already in extension (extended: 1).
func (b *Bond) alreadyExtended() bool {
	return b.Mortgage != nil && b.Mortgage.Extended || b.Structured != nil && b.Structured.Extended
}
