package projection

// Future issues (new business). A policy issued on the first day of
// projection month m > 0 is projected by shifting the engine's calendar
// context, not its results: from(m) is the engine as seen from month m,
// whose month t is the true projection month m+t for every value the
// product code reads from the engine (period starts, calendar years,
// discount factors to the valuation date, the expense inflation index,
// earned rates, modco rates, and the interest rate and index scenario
// files, through assumptions.Basis.ShiftScenarios). On it the policy is an
// ordinary duration-0 policy, so every product's own issue-month mechanics
// apply unchanged, and its H−m months are then written into the line's
// buffer at projection months m..H−1 (place), with every column 0 before
// issue. A policy issued in month 0 needs no shift: it is the duration-0
// path itself.

import (
	"reflect"
	"time"
	"unsafe"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// from is the engine as seen from projection month m (0 < m < e.n): the
// same basis, bases and treaties, with every calendar value starting at m.
// It is built per policy; nothing in it is computed again but the shifted
// scenario views, which share the rate rows.
func (e *Engine) from(m int) *Engine {
	s := *e
	s.rollAt = 0 // a roll's state is the base engine's months'
	s.basis = e.basis.ShiftScenarios(m)
	s.n = e.n - m
	s.monthOffset = e.monthOffset + m
	s.cfg.HorizonMonths = s.n
	s.cfg.ValuationDate = e.periodStart[m].AddDate(0, 0, -1) // so the policy's issue date is the projection start
	s.periodStart, s.calYear = e.periodStart[m:], e.calYear[m:]
	s.disc, s.discBOM, s.expenseIdx = e.disc[m:], e.discBOM[m:], e.expenseIdx[m:]
	s.earnedPath = e.earnedPath.from(m)
	if e.modcoMonthly != nil {
		s.modcoMonthly = make([][]float64, len(e.modcoMonthly))
		for k, path := range e.modcoMonthly {
			if path != nil {
				s.modcoMonthly[k] = path[m:]
			}
		}
	}
	if e.treatyMonths != nil {
		s.treatyMonths = make([]reinsurance.Months, len(e.treatyMonths))
		for k, tm := range e.treatyMonths {
			s.treatyMonths[k] = tm.Shift(m)
		}
	}
	return &s
}

// projectFutureIssue projects a policy issued in projection month
// m = −mp.DurationMonths > 0 into cf: on from(m), reserves and treaties
// included, then placed at its true months.
func (e *Engine) projectFutureIssue(mp ModelPoint, cf *CashFlows) (Summary, error) {
	m := -mp.DurationMonths
	sub := e.from(m)
	scratch := sub.NewCashFlows()
	scratch.mayStop = cf.mayStop
	sum, err := sub.ProjectInto(mp, scratch)
	if err != nil {
		return Summary{}, err
	}
	e.place(cf, scratch, m)
	sum.ModelPoint.DurationMonths = -m
	// Months counted from the projection start (1 for the first).
	if g := cf.GLWB; g != nil && g.ExhaustedMonth > 0 {
		g.ExhaustedMonth += m
	}
	if sum.SG != nil && sum.SG.FirstZeroAVMonth > 0 {
		sum.SG.FirstZeroAVMonth += m
	}
	return sum, nil
}

// place writes src, a projection of e.n−m months from month m, into dst at
// months m..e.n−1, every monthly column 0 before m. Every slice in the
// cash flows whose length is src's month count is a monthly column, at any
// depth (the product's own flows, ceded flows, strategies, guarantees);
// other values are copied. dst's working space is kept. Period starts are
// the engine's in every month, and the discount factors before m follow
// the engine's monthly discount from the first month's.
func (e *Engine) place(dst, src *CashFlows, m int) {
	var out CashFlows
	placeValue(reflect.ValueOf(&out).Elem(), reflect.ValueOf(src).Elem(), m, e.n, src.Len(), true)
	out.nf, out.cvs, out.ann, out.steps, out.items, out.pools, out.mayStop = dst.nf, dst.cvs, dst.ann, dst.steps, dst.items, dst.pools, dst.mayStop
	// Every column may be written; but the US statutory adjustments, which
	// add output columns, only where the policy's reserve method wrote them.
	out.written = grpAll&^grpStatAdjust | src.written&grpStatAdjust
	copy(out.PeriodStart, e.periodStart)
	for _, col := range [][]float64{out.Discount, out.DiscountBOM, out.DiscountEOM} {
		for t := 0; t < m; t++ {
			col[t] = col[m] * e.discBOM[t] / e.discBOM[m]
		}
	}
	for i := range out.ExpenseFlows.Items { // placed: any month may be non-zero
		out.ExpenseFlows.Items[i].part = false
	}
	*dst = out
}

// workingSpace are the CashFlows fields that are scratch for the
// projection, not results.
var workingSpace = map[string]bool{"nf": true, "cvs": true, "ann": true, "steps": true, "items": true, "pools": true}

var timeType = reflect.TypeOf(time.Time{})

// placeValue sets dst (zero) from src, shifting monthly columns (slices of
// length months) by m into slices of length n.
func placeValue(dst, src reflect.Value, m, n, months int, top bool) {
	switch src.Kind() {
	case reflect.Struct:
		for i := 0; i < src.NumField(); i++ {
			if top && workingSpace[src.Type().Field(i).Name] {
				continue
			}
			placeValue(settable(dst.Field(i)), settable(src.Field(i)), m, n, months, false)
		}
	case reflect.Pointer:
		if src.IsNil() || src.Elem().Kind() != reflect.Struct {
			dst.Set(src)
			return
		}
		p := reflect.New(src.Elem().Type())
		placeValue(p.Elem(), src.Elem(), m, n, months, false)
		dst.Set(p)
	case reflect.Slice:
		if src.IsNil() {
			return
		}
		elem := src.Type().Elem()
		list := elem.Kind() == reflect.Struct && elem != timeType // strategies, guarantees, treaties
		if src.Len() == months && !list {
			out := reflect.MakeSlice(src.Type(), n, n)
			reflect.Copy(out.Slice(m, n), src)
			dst.Set(out)
			return
		}
		if list {
			out := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
			for i := 0; i < src.Len(); i++ {
				placeValue(out.Index(i), src.Index(i), m, n, months, false)
			}
			dst.Set(out)
			return
		}
		dst.Set(src)
	default:
		dst.Set(src)
	}
}

// settable is v, made settable when it is an unexported field (fullSurrenders
// and the like are results too).
func settable(v reflect.Value) reflect.Value {
	if v.CanSet() || !v.CanAddr() {
		return v
	}
	return reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
}

// NewBusinessAggregate is a group's new issues: the policies issued and
// their first premium (the premium of the issue month) in each month, and
// the first and last issue months (projection months, from 0; -1 with
// none).
type NewBusinessAggregate struct {
	Issued, FirstPremium  []float64
	FirstMonth, LastMonth int
}

// nbAggCols are NewBusinessAggregate's monthly columns.
var nbAggCols = colSet[NewBusinessAggregate]{
	{"Issued", func(n *NewBusinessAggregate) *[]float64 { return &n.Issued }, nil},
	{"FirstPremium", func(n *NewBusinessAggregate) *[]float64 { return &n.FirstPremium }, nil},
}

func newNewBusinessAggregate(n int) *NewBusinessAggregate {
	a := &NewBusinessAggregate{FirstMonth: -1, LastMonth: -1}
	nbAggCols.alloc(a, n)
	return a
}

// Issues is the number of policies issued over the projection.
func (a *NewBusinessAggregate) Issues() float64 {
	total := 0.0
	for _, x := range a.Issued {
		total += x
	}
	return total
}

func (a *NewBusinessAggregate) months(first, last int) {
	if first < 0 {
		return
	}
	if a.FirstMonth < 0 || first < a.FirstMonth {
		a.FirstMonth = first
	}
	a.LastMonth = max(a.LastMonth, last)
}

// addNewIssue adds a new issue's count and first premium; nothing for a
// policy in force at the valuation date.
func (a *Aggregate) addNewIssue(cf *CashFlows, s Summary) {
	if !s.ModelPoint.NewIssue {
		return
	}
	if a.NewBusiness == nil {
		a.NewBusiness = newNewBusinessAggregate(a.Len())
	}
	m := -s.ModelPoint.DurationMonths // by hand: one cell, the issue month
	a.NewBusiness.Issued[m] += s.ModelPoint.PolicyCount
	a.NewBusiness.FirstPremium[m] += cf.Premiums[m]
	a.NewBusiness.months(m, m)
}

func (a *Aggregate) mergeNewBusiness(o *NewBusinessAggregate) {
	if o == nil {
		return
	}
	if a.NewBusiness == nil {
		a.NewBusiness = newNewBusinessAggregate(a.Len())
	}
	nbAggCols.add(a.NewBusiness, o)
	a.NewBusiness.months(o.FirstMonth, o.LastMonth)
}
