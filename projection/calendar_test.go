package projection

import (
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// calendarEngine is an engine with only dates: a whole life line valued on
// val for n months.
func calendarEngine(t *testing.T, val time.Time, n int) *Engine {
	t.Helper()
	e, err := NewEngine(&assumptions.Basis{}, Config{Product: ProductWholeLife, HorizonMonths: n, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// A valuation on 30 January starts on the 31st: each month starts on the
// 31st or its month's last day, counted from the start (SPEC_F2c).
func TestPeriodStartsClampToMonthEnd(t *testing.T) {
	want := []string{"2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30", "2026-05-31", "2026-06-30", "2026-07-31",
		"2026-08-31", "2026-09-30", "2026-10-31", "2026-11-30", "2026-12-31", "2027-01-31", "2027-02-28"}
	starts := calendarEngine(t, date(2026, 1, 30), 14).PeriodStarts()
	if len(starts) != len(want) {
		t.Fatalf("%d period starts, want %d", len(starts), len(want))
	}
	for i, s := range starts {
		if got := s.Format(yamlx.DateLayout); got != want[i] {
			t.Errorf("month %d starts %s, want %s", i, got, want[i])
		}
	}
}

// For every valuation date in a year (a leap year's February included),
// the period starts increase and each calendar month of the horizon has
// exactly one.
func TestPeriodStartsOnePerCalendarMonth(t *testing.T) {
	const n = 30
	for val := date(2027, 1, 1); val.Year() == 2027; val = val.AddDate(0, 0, 1) {
		starts := calendarEngine(t, val, n).PeriodStarts()
		first := starts[0]
		for i, s := range starts {
			if i > 0 && !s.After(starts[i-1]) {
				t.Fatalf("valuation %s: month %d starts %s, not after %s", val.Format(yamlx.DateLayout), i, s.Format(yamlx.DateLayout), starts[i-1].Format(yamlx.DateLayout))
			}
			if k := (s.Year()-first.Year())*12 + int(s.Month()) - int(first.Month()); k != i {
				t.Fatalf("valuation %s: month %d starts %s, in calendar month %d of the horizon", val.Format(yamlx.DateLayout), i, s.Format(yamlx.DateLayout), k)
			}
		}
	}
}

// An engine seen from a later month (a future issue) keeps the run's
// calendar past its own first month, and a new issue on a clamped period
// start is placed in that month.
func TestFutureIssueCalendar(t *testing.T) {
	e := calendarEngine(t, date(2026, 1, 30), 14)
	s := e.from(1)
	if got := s.monthStart(1).Format(yamlx.DateLayout); got != "2026-03-31" {
		t.Errorf("month 1 seen from month 1 starts %s, want 2026-03-31", got)
	}
	if got := e.monthStart(14).Format(yamlx.DateLayout); got != "2027-03-31" {
		t.Errorf("the horizon ends at %s, want 2027-03-31", got)
	}
	for d, want := range map[string]int{"2026-02-28": 1, "2026-04-30": 3, "2027-02-28": 13} {
		day, _ := time.Parse(yamlx.DateLayout, d)
		if m, err := e.issueMonth(day); err != nil || m != want {
			t.Errorf("issueMonth %s = %d, %v; want %d", d, m, err, want)
		}
	}
	for _, d := range []string{"2026-03-03", "2026-02-27"} {
		day, _ := time.Parse(yamlx.DateLayout, d)
		if _, err := e.issueMonth(day); err == nil {
			t.Errorf("issueMonth %s: no error", d)
		}
	}
	day, _ := time.Parse(yamlx.DateLayout, "2027-03-31")
	if _, err := e.issueMonth(day); err == nil {
		t.Errorf("issueMonth at the horizon: no error")
	}
}
