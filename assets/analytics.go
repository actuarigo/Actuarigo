package assets

// Analytics for asset-liability management: present value, effective
// duration, convexity and key-rate durations of a cash flow stream on the
// scenario curve at a month t.
//
// A stream is CF[k] at the end of month t+1+k, discounted at the curve at t
// for that term plus the stream's spread:
//
//	PV = Σ CF[k] × (1 + r(t, k+1) + spread)^(−(k+1)/12)
//
// With PV(±b) the value with every rate moved by ±b (bump, default 10 bp):
//
//	effective duration = (PV(−b) − PV(+b)) / (2 b PV)
//	convexity          = (PV(+b) + PV(−b) − 2 PV) / (b² PV)
//
// and key-rate duration i the same duration with only tenor i bumped: the
// bump is b at tenor i, falls linearly to 0 at the neighboring tenors, and
// stays b beyond the first and last tenors, so the key-rate bumps add up to
// the parallel one (and the key-rate durations to about the effective
// duration). A zero-coupon bond of term T years has duration T / (1 + r):
// T on a zero curve.
//
// A stream is measured as a function of the curve (Stream): for each bump
// the flows are rebuilt on the bumped curve and discounted at it. Fixed
// bonds', external assets' and the liabilities' flows do not depend on the
// curve (Static); a floater's coupons that reset later follow the bumped
// curve's forwards, so a floater's duration is about its time to the next
// reset, not its term.
//
// Rates are annual effective, so these durations are modified durations.
// Holdings are discounted at the curve plus their calibrated market spread
// (so a holding's PV is its market value plus accrued interest);
// liabilities at the curve alone. These are ALM metrics, not a valuation of
// the liabilities.

// DefaultBump is the rate shift for the analytics: 10 bp.
const DefaultBump = 0.001

// Flows is a cash flow stream for the analytics: CF[k] at the end of month
// t+1+k, discounted at the curve plus Spread.
type Flows struct {
	CF     []float64
	Spread float64
}

// Stream is a cash flow stream for the analytics as a function of the
// curve it is measured on.
type Stream func(Curve) Flows

// Static is a stream whose flows do not depend on the curve: built once.
func Static(f Flows) Stream { return func(Curve) Flows { return f } }

// bumpedCurve is base with every rate moved by shift(term).
type bumpedCurve struct {
	base  Curve
	shift func(term int) float64
}

func (c bumpedCurve) Rate(month, term int) float64 { return c.base.Rate(month, term) + c.shift(term) }

// flowsOn builds the streams' flows on cv.
func flowsOn(cv Curve, st []Stream) []Flows {
	out := make([]Flows, len(st))
	for i, f := range st {
		out[i] = f(cv)
	}
	return out
}

// Analytics are a stream's (or several streams') measures. The dollar
// duration and dollar key-rate durations are PV × the durations, computed
// directly as (PV(−b) − PV(+b)) / 2b, so they are defined whatever the PV.
// With PV ≤ 0 the durations and convexity are 0 (undefined).
type Analytics struct {
	PV, Duration, Convexity float64
	KRD                     []float64 // by tenor of the curve
	DollarDuration          float64   // PV × Duration: the value change per unit change in rates
	DollarKRD               []float64 // PV × KRD, by tenor
}

// Defined reports whether the durations mean anything (PV > 0).
func (a Analytics) Defined() bool { return a.PV > 0 }

// curveTenors returns the tenors (in months) of a scenario curve, or nil.
func curveTenors(cv Curve) []int {
	if t, ok := cv.(interface{ Tenors() []int }); ok {
		return t.Tenors()
	}
	return nil
}

// krdWeight is the share of the bump at tenor i for a term in months.
func krdWeight(tenors []int, i, term int) float64 {
	n := len(tenors)
	if n == 1 {
		return 1
	}
	tm := float64(term)
	ti := float64(tenors[i])
	if term <= tenors[i] {
		if i == 0 {
			return 1
		}
		lo := float64(tenors[i-1])
		return max(0, (tm-lo)/(ti-lo))
	}
	if i == n-1 {
		return 1
	}
	hi := float64(tenors[i+1])
	return max(0, (hi-tm)/(hi-ti))
}

// pv discounts the streams at the curve at month, each rate moved by
// shift(term).
func pv(month int, cv Curve, shift func(term int) float64, fl []Flows) float64 {
	var d discountSeries
	total := 0.0
	for _, f := range fl {
		for k, cf := range f.CF {
			if cf == 0 {
				continue
			}
			term := k + 1
			base := 1 + cv.Rate(month, term) + f.Spread + shift(term)
			total += cf * d.factor(base, term)
		}
	}
	return total
}

// Analyze measures the streams together at month on the curve, with
// key-rate durations at tenors (months; nil for none) and rate shift bump:
// each bumped value rebuilds the streams on the bumped curve.
func Analyze(month int, cv Curve, tenors []int, bump float64, st ...Stream) Analytics {
	none := func(int) float64 { return 0 }
	at := func(shift func(int) float64) float64 {
		return pv(month, cv, shift, flowsOn(bumpedCurve{cv, shift}, st))
	}
	a := Analytics{PV: pv(month, cv, none, flowsOn(cv, st)), KRD: make([]float64, len(tenors)), DollarKRD: make([]float64, len(tenors))}
	up := at(func(int) float64 { return bump })
	down := at(func(int) float64 { return -bump })
	a.DollarDuration = (down - up) / (2 * bump)
	for i := range tenors {
		up := at(func(term int) float64 { return bump * krdWeight(tenors, i, term) })
		down := at(func(term int) float64 { return -bump * krdWeight(tenors, i, term) })
		a.DollarKRD[i] = (down - up) / (2 * bump)
	}
	if !a.Defined() {
		return a
	}
	a.Duration = a.DollarDuration / a.PV
	a.Convexity = (up + down - 2*a.PV) / (bump * bump * a.PV)
	for i := range tenors {
		a.KRD[i] = a.DollarKRD[i] / a.PV
	}
	return a
}

// remainingFlows are a holding's contractual cash flows after the end of
// month (coupons and principal on its current par, before defaults; for a
// scheduled bond the expected ones along its schedule, Bond.schedFlows), with
// floater coupons that reset later at the curve's forward index rates, as
// in its market value (Bond.valuedRate).
func (h *Holding) remainingFlows(month int, cv Curve) Flows {
	if h.External != nil {
		return h.External.remainingFlows(h, month)
	}
	b := h.Bond
	f := Flows{Spread: b.marketSpread(month)}
	if h.Matured || h.Par == 0 {
		return f
	}
	f.CF = make([]float64, h.MaturityMonth()-month)
	if sch := h.ev.schedOf(b); sch != nil {
		// The expected flows along the schedule from the current par.
		b.schedFlows(sch, month, h.Par, h.AccruedInterest, cv, func(u int, cf float64) { f.CF[u-month-1] += cf })
		return f
	}
	for i, u := range b.couponMonths {
		if u <= month {
			continue
		}
		cf := h.Par * b.valuedRate(i, month, cv) / float64(b.Frequency)
		if i == len(b.couponMonths)-1 {
			cf += h.Par
		}
		f.CF[u-month-1] += cf
	}
	return f
}

// stream is a holding's remaining cash flows after the end of month as a
// stream: a live floater's rebuilt on each curve, any other's built once on
// cv.
func (h *Holding) stream(month int, cv Curve) Stream {
	if h.External == nil && h.Bond.Floating && !h.Matured && h.Par != 0 {
		return func(c Curve) Flows { return h.remainingFlows(month, c) }
	}
	return Static(h.remainingFlows(month, cv))
}

// CashFlowGapBuckets are the upper ends, in years, of the cash flow gap
// buckets; flows after the last fall in a final bucket.
var CashFlowGapBuckets = []int{1, 3, 5, 10, 20, 30}

// cashFlowGaps sums asset cash flows plus liability net cash flows (both
// undiscounted, after month) in the buckets of CashFlowGapBuckets plus the
// rest: positive where the assets bring in more than the liabilities pay.
func cashFlowGaps(assets []Flows, liabNet []float64) []float64 {
	out := make([]float64, len(CashFlowGapBuckets)+1)
	bucket := func(k int) int {
		term := k + 1
		for i, y := range CashFlowGapBuckets {
			if term <= 12*y {
				return i
			}
		}
		return len(CashFlowGapBuckets)
	}
	for _, f := range assets {
		for k, cf := range f.CF {
			out[bucket(k)] += cf
		}
	}
	for k, cf := range liabNet {
		out[bucket(k)] += cf
	}
	return out
}
