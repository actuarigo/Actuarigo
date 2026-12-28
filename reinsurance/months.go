package reinsurance

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// A treaty's dates in projection months, the one rule for when a treaty
// cedes: the projection's ceded flows and layer check read it, and so do the
// band checks when a line loads (bands.go, shares.go).

// Calendar is a projection's months: Valuation its valuation date, Starts
// the first day of each month and End the day after the last.
type Calendar struct {
	Valuation time.Time
	Starts    []time.Time
	End       time.Time
}

// MonthOf is the month containing a date after the valuation date: the
// number of months when it is past the horizon.
func (c *Calendar) MonthOf(d time.Time) int {
	n := len(c.Starts)
	k, _ := slices.BinarySearchFunc(c.Starts, d, func(start, d time.Time) int {
		if start.After(d) {
			return 1
		}
		return -1
	})
	if k == n && !d.Before(c.End) {
		return n
	}
	return k - 1
}

// Months are a treaty's dates as projection months: Effective, the month it
// takes effect (NoEffective: always in force), and Recapture, the month from
// which every share is 0 (NoRecaptureDate: no recapture_date).
type Months struct{ Effective, Recapture int }

const (
	NoEffective     = math.MinInt
	NoRecaptureDate = math.MaxInt
)

// Months are the months containing the treaty's dates (an effective date on
// the valuation date is month 0). A start before the valuation date means
// the treaty is already in force, as one with no date: its inception
// settled before the projection. A recapture on or before the valuation
// date leaves no cover (month -1: month 0 would pay a settlement).
func (c *Calendar) Months(t *Treaty) Months {
	m := Months{NoEffective, NoRecaptureDate}
	if e := t.Effective; e != nil {
		switch {
		case e.ValuationDate || e.Date.Equal(c.Valuation):
			m.Effective = 0
		case !e.Date.Before(c.Valuation):
			m.Effective = c.MonthOf(e.Date)
		}
	}
	if d := t.RecaptureDate; !d.IsZero() {
		if m.Recapture = -1; d.After(c.Valuation) {
			m.Recapture = c.MonthOf(d)
		}
	}
	return m
}

// On returns the treaties with their band checks in the months of the
// projection (nil: unknown, each date a month of its own); the treaties
// themselves when no date is given.
func (ts *Treaties) On(c *Calendar) *Treaties {
	if c == nil || ts.recordLadders != nil || !ts.Dated() {
		return ts
	}
	out := *ts
	out.calendar = c
	return &out
}

// Dated reports whether a treaty takes effect or is recaptured at a date.
func (ts *Treaties) Dated() bool {
	return slices.ContainsFunc(ts.Treaties, func(t *Treaty) bool { return t.Effective != nil || !t.RecaptureDate.IsZero() })
}

// months are the treaty's months in the band checks. With no calendar a
// month is a day, counted from 1970, and no treaty has yet taken effect or
// been recaptured.
func (ts *Treaties) months(t *Treaty) Months {
	if ts.calendar != nil {
		return ts.calendar.Months(t)
	}
	day := func(d time.Time) int { return int(d.Unix() / (24 * 60 * 60)) }
	m := Months{NoEffective, NoRecaptureDate}
	if e := t.Effective; e != nil && !e.ValuationDate {
		m.Effective = day(e.Date)
	}
	if !t.RecaptureDate.IsZero() {
		m.Recapture = day(t.RecaptureDate)
	}
	return m
}

// cut is a month in which a treaty starts or stops ceding, and the first of
// the dates in it.
type cut struct {
	month int
	date  time.Time
}

// cuts are the months in which the treaties a band check compares change,
// in order: start, the first, then each later one within the projection.
func (ts *Treaties) cuts() []cut {
	start, end := NoEffective, NoRecaptureDate
	if ts.calendar != nil {
		start, end = 0, len(ts.calendar.Starts)
	}
	out := []cut{{month: start}}
	add := func(month int, date time.Time) {
		if month <= start || month >= end {
			return
		}
		i, ok := slices.BinarySearchFunc(out, month, func(c cut, m int) int { return cmp.Compare(c.month, m) })
		if !ok {
			out = slices.Insert(out, i, cut{month, date})
		} else if date.Before(out[i].date) {
			out[i].date = date
		}
	}
	for _, t := range ts.Treaties {
		m := ts.months(t)
		if t.Effective != nil {
			add(m.Effective, t.Effective.Date)
		}
		add(m.Recapture, t.RecaptureDate)
	}
	return out
}

// Shift is the months as seen from projection month by.
func (m Months) Shift(by int) Months {
	if m.Effective != NoEffective {
		m.Effective -= by
	}
	if m.Recapture != NoRecaptureDate {
		m.Recapture -= by
	}
	return m
}

// Cedes reports whether the treaty's dates have it ceding in month t: in
// effect, and not recaptured at a date.
func (m Months) Cedes(t int) bool { return t >= m.Effective && t < m.Recapture }
