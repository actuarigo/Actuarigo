package assets

import "slices"

// The per-holding event step (AM0a): a bond's principal events in the
// month loop, built once per holding when the projection sets it up (or a
// purchase adds it), nil when the bond has none: no expected-principal
// schedule (Bond.sch) and no Go hook. Project calls apply, a nil-receiver
// method, for every live bond; a nil step runs the bullet's arithmetic as
// written (bullet), so a portfolio of bullets projects exactly as before.
//
// The step owns the month's amortisation, coupon and principal for its
// holding, in this fixed order (later specs fill the marked slots):
//
//  1. amortisation: fixed, BookValue × bookYield − accrual; floating, the
//     balance-weighted (Par − BookValue) / balSum[k]; at the final
//     principal month exactly Par − BookValue
//  2. coupon on coupon months
//  3. balloon extension at the final principal month (extend,
//     extension.go; a mortgage's level payment, AM2b, or a CMBS window,
//     AM3a)
//  4. scheduled principal sched[k] × Par, repaid at par
//  5. prepayment prepay[k] × the par left, the same way, to
//     Result.Prepayment too, and its penalty (prepayment.go, AM2a)
//  6. call: the CallRule, the Go hook's or the one built from the bond's
//     call fields (parCall, calls.go)
//
// It has two principal modes. hook: a bond whose only feature is a call
// rule (a Go CallRule, or the one its call fields build, calls.go) keeps
// the bullet's arithmetic and then the call as hooks.go describes it. vector: a bond with a schedule, which a PrincipalSchedule
// (a Go hook, or the one a sinking fund or principal schedule rows build,
// sinks.go) becomes at calibration (AM1a).

// principalMode is how a step repays principal.
type principalMode int

const (
	principalHook   principalMode = iota // the bullet, then the call rule (hooks.go)
	principalVector                      // the expected-principal schedule (Bond.sch)
)

// events is one holding's event step; nil for a bullet without hooks.
type events struct {
	mode     principalMode
	floating bool // vector: balance-weighted amortisation, else the book yield
	// from is the month before sched[0]'s (the bond's calibration month);
	// final is the final principal month (vector), 0 in hook mode.
	from, final int
	// sched, prepay and balSum are the bond's (read-only, shared by every
	// copy of the config); a spec that re-solves a schedule per projection
	// keeps its own copy here.
	sched, prepay, balSum []float64
	call                  CallRule
	// penalty is the loan's prepayment penalty (prepayment.go), chosen once:
	// nil for none or a holding that never prepays; penaltyRate is a
	// step_down loan's rate by schedule month.
	penalty     penaltyFunc
	penaltyRate []float64
	// val is the schedule the holding is valued on (market value,
	// analytics) when it is its own (a floating level-payment loan's, AM1c);
	// nil: the bond's.
	val *schedule
	// x is the balloon extension (extension.go); nil when no rule is on.
	x *extension
}

// newEvents builds b's step, every formula choice made once: nil when b
// has no schedule, no hook and no call (and for an external asset, which
// steps itself). A bond with call fields gets the built rule, parCall; the
// Go CallRule otherwise (Project refuses a bond with both).
func newEvents(b *Bond) *events {
	if b.ext != nil {
		return nil
	}
	call := b.CallRule
	if b.callPrices != nil {
		call = parCall
	}
	if x := b.sch; x != nil {
		e := &events{mode: principalVector, floating: b.Floating, from: x.from,
			sched: x.sched, prepay: x.prepay, balSum: x.balSum, call: call,
			penalty: newPenalty(b), penaltyRate: x.penalty}
		if x.run != nil {
			// A floating level-payment loan (mortgage.go): projected on
			// run, valued on its own copy of sched, re-solved at each
			// reset (resolve).
			val := *x
			val.sched, val.balSum, val.run = slices.Clone(x.sched), slices.Clone(x.balSum), nil
			e.sched, e.val, e.balSum = x.run, &val, val.balSum
		}
		// The final principal month: the first share of 1 (a schedule that
		// repays all of par before maturity ends there, coupons too; a
		// fully amortising loan's last payment).
		end := len(e.sched)
		if k := slices.Index(e.sched, 1); k >= 0 {
			end = k + 1
		}
		e.final = x.from + end
		e.x = newExtension(b)
		return e
	}
	// A PrincipalSchedule is in sch (calibrateAt expands it), or repays
	// nothing before maturity: a bullet.
	if call != nil {
		return &events{mode: principalHook, call: call}
	}
	return nil
}

// apply runs h's month: its amortisation, coupon and principal after the
// month's accrual (already on Par), and a prepayment's penalty (AM2a; 0
// but for a prepaying loan), returned for the month's totals. h's par,
// book value and accrued interest move with them. survival is the share of
// each payment received (the haircut's; 1 otherwise), which the caller
// applies to the cash: the step needs it only for the parts of Principal
// and the penalties it writes to their own series (Result.CalledPrincipal,
// Prepayment, PrepaymentPenalties).
func (e *events) apply(h *Holding, month, t int, cv Curve, r *Result, accrual, survival float64) (amort, coupon, principal, penalty float64) {
	if e == nil || e.mode == principalHook {
		amort, coupon, principal = h.bullet(month, accrual)
		if e == nil || h.Matured {
			return amort, coupon, principal, 0
		}
		amort, coupon, principal = h.hooks(month, t, cv, r, survival, amort, coupon, principal)
		return amort, coupon, principal, 0
	}
	return e.vector(h, month, t, cv, r, accrual, survival)
}

// bullet is a bullet bond's month: amortisation to par at maturity
// (fixed on the book yield, floating straight-line), the coupon on its
// coupon months and par at maturity.
func (h *Holding) bullet(month int, accrual float64) (amort, coupon, principal float64) {
	b := h.Bond
	mat := b.MaturityMonth()
	if b.Floating {
		amort = (h.Par - h.BookValue) / float64(mat-month+1)
	} else {
		amort = h.BookValue*b.bookYield - accrual
	}
	if month == mat {
		amort = h.Par - h.BookValue // exactly par at maturity
	}
	h.BookValue += amort
	h.AccruedInterest += accrual

	if b.couponMonths[h.next] == month {
		coupon = h.AccruedInterest
		h.AccruedInterest = 0
		h.next++
	}
	if month == mat {
		principal = h.Par
		h.Par, h.BookValue, h.Matured = 0, 0, true
	}
	return amort, coupon, principal
}

// vector is a scheduled bond's month (the order in the file comment).
func (e *events) vector(h *Holding, month, t int, cv Curve, r *Result, accrual, survival float64) (amort, coupon, principal, penalty float64) {
	b := h.Bond
	k := month - e.from - 1
	// 1. Amortisation.
	switch {
	case month == e.final:
		amort = h.Par - h.BookValue
	case e.floating:
		amort = (h.Par - h.BookValue) / e.balSum[k]
	default:
		amort = h.BookValue*b.bookYield - accrual
	}
	h.BookValue += amort
	h.AccruedInterest += accrual

	// 2. Coupon.
	if h.next < len(b.couponMonths) && b.couponMonths[h.next] == month {
		coupon = h.AccruedInterest
		h.AccruedInterest = 0
		h.next++
		if e.val != nil {
			e.resolve(h, month) // the payment re-solved at the reset
		}
	}

	// 3. Balloon extension, at the final principal month (extension.go):
	// it rewrites the step's schedule from this month.
	e.extend(h, month, t, cv, r)

	// 4. Scheduled principal, repaid at par: the book yield (or the
	// balance weighting) already carries the discount or premium.
	if s := e.sched[k]; s > 0 {
		repaid := s * h.Par
		principal += repaid
		h.Par -= repaid
		h.BookValue -= repaid
		if s == 1 {
			return amort, e.retire(h, coupon), principal, 0
		}
	}

	// 5. Prepayment on the par left, its own series (Result.Prepayment,
	// allocated when some holding prepays) and its penalty (prepayment.go).
	if e.prepay != nil {
		if p := e.prepay[k]; p > 0 {
			repaid := p * h.Par
			principal += repaid
			h.Par -= repaid
			h.BookValue -= repaid
			if r.Prepayment != nil {
				r.Prepayment[t] += repaid * survival
			}
			if e.penalty != nil {
				penalty = e.penalty(e, h, month, k, cv, repaid)
				if r.PrepaymentPenalties != nil {
					r.PrepaymentPenalties[t] += penalty * survival
				}
			}
			if p == 1 {
				return amort, e.retire(h, coupon), principal, penalty
			}
		}
	}

	// 6. Call.
	if e.call != nil {
		if called, price := e.call(month, cv, h); called {
			c, p := h.called(t, r, price, survival)
			coupon += c
			principal += p
		}
	}
	return amort, coupon, principal, penalty
}

// called retires h, called at price in month t (t is month − 1): the
// proceeds par × price as principal and the accrued interest as a coupon,
// returned to be added to the month's; par × price − book value is a
// realised gain, recognised as a sale's is. The called part of Principal
// (× survival, as the caller pays it) and the gain go to CalledPrincipal
// and CallGains, which the set-up allocated when some holding is callable.
func (h *Holding) called(t int, r *Result, price, survival float64) (coupon, principal float64) {
	proceeds := h.Par * price
	gain := proceeds - h.BookValue
	r.RealisedGains[t] += gain
	if r.CalledPrincipal != nil {
		r.CalledPrincipal[t] += proceeds * survival
		r.CallGains[t] += gain
	}
	coupon = h.AccruedInterest
	h.Par, h.BookValue, h.AccruedInterest, h.Matured = 0, 0, 0, true
	return coupon, proceeds
}

// retire ends a holding whose par is all repaid: what it has accrued is
// paid with the principal, on top of the month's coupon.
func (e *events) retire(h *Holding, coupon float64) float64 {
	coupon += h.AccruedInterest
	h.Par, h.BookValue, h.AccruedInterest, h.Matured = 0, 0, 0, true
	return coupon
}

// MaturityMonth is the holding's final principal month: its step's when
// the step has one (an extension moves it to T', extension.go), else the
// bond's maturity month.
func (h *Holding) MaturityMonth() int {
	if h.ev != nil && h.ev.final > 0 {
		return h.ev.final
	}
	return h.Bond.MaturityMonth()
}

// schedOf is the schedule h's bond is valued on: the step's own when it
// keeps one, else the bond's (nil for a bullet). A nil step is the bond's.
func (e *events) schedOf(b *Bond) *schedule {
	if e != nil && e.val != nil {
		return e.val
	}
	return b.sch
}

// value is the dirty value at the end of month t of the holding's remaining
// flows at spread s on its par: along its schedule (schedOf) when it has
// one, else the bullet's (dirtyValue).
func (h *Holding) value(t int, s float64, cv Curve) float64 {
	if sch := h.ev.schedOf(h.Bond); sch != nil {
		return h.Bond.dirtyValueSched(sch, t, s, h.Par, h.AccruedInterest, cv)
	}
	return h.Bond.dirtyValue(t, s, h.Par, cv)
}
