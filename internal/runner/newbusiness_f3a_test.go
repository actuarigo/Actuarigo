package runner

import (
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// A valuation on 2026-01-30 (projection start 2026-01-31). A plan issuing
// 100 policies a month from 2026-02 to 2026-12, all inside a 24-month
// horizon, should issue 11 months x 100 = 1,100 policies, each plan month
// in the projection month that starts in it (or, failing one, somewhere),
// with no "past the projection horizon" warning.
func TestAuditPlanMonthsDayThirtyValuation(t *testing.T) {
	_, b := nbPreneed(t)
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductPreneed, HorizonMonths: 24,
		ValuationDate: time.Date(2026, 1, 30, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	starts := e.PeriodStarts()
	for i, d := range starts[:12] {
		t.Logf("projection month %d starts %s", i+1, d.Format("2006-01-02"))
	}
	p := &Plan{Path: "nb.yaml", Periods: []PlanPeriod{{
		From: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		PerMonth: 100, Monthly: true}}}
	issues, warns, err := p.schedule(starts)
	if err != nil {
		t.Fatal(err)
	}
	total := 0.0
	for _, is := range issues {
		total += is.total
		t.Logf("issue in projection month %d: %.0f", is.month+1, is.total)
	}
	for _, w := range warns {
		t.Logf("warning: %s", w)
	}
	if total != 1100 || len(warns) > 0 {
		t.Errorf("issued %.0f policies (want 1100), %d warnings (want 0)", total, len(warns))
	}
}

// A plan running 6 months past a 12-month horizon issues the in-horizon
// months and warns about the 6 past it only.
func TestPlanSixMonthsPastHorizon(t *testing.T) {
	starts := make([]time.Time, 12)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for m := range starts {
		starts[m] = projection.AddMonths(start, m)
	}
	p := &Plan{Path: "nb.yaml", Periods: []PlanPeriod{{
		From: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC),
		PerMonth: 10, Monthly: true}}}
	issues, warns, err := p.schedule(starts)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 6 || issues[0].month != 6 || issues[5].month != 11 {
		t.Errorf("issues %v, want projection months 6 to 11", issues)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "6 months past the projection horizon") {
		t.Errorf("warnings %v", warns)
	}
}

// For every valuation day of a year, a 12-month plan starting the month after
// the projection's first month, inside a 24-month horizon, issues all 12
// months, each in its own projection month, with no warning.
func TestPlanEveryValuationDay(t *testing.T) {
	for v := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC); v.Year() == 2026; v = v.AddDate(0, 0, 1) {
		start := projection.Config{ValuationDate: v}.ProjectionStart()
		starts := make([]time.Time, 24)
		for m := range starts {
			starts[m] = projection.AddMonths(start, m)
		}
		from := time.Date(start.Year(), start.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		p := &Plan{Path: "nb.yaml", Periods: []PlanPeriod{{From: from, To: from.AddDate(0, 11, 0), PerMonth: 1, Monthly: true}}}
		issues, warns, err := p.schedule(starts)
		if err != nil {
			t.Fatalf("valuation %s: %v", v.Format(time.DateOnly), err)
		}
		seen := map[int]bool{}
		for _, is := range issues {
			seen[is.month] = true
		}
		if len(issues) != 12 || len(seen) != 12 || len(warns) > 0 {
			t.Errorf("valuation %s: %d issues in %d projection months, warnings %v", v.Format(time.DateOnly), len(issues), len(seen), warns)
		}
	}
}

// A calendar that skips a month inside the horizon (Go's overflowing AddDate,
// before F2c) is an internal error naming the month, not a horizon warning.
func TestPlanSkippedMonthIsError(t *testing.T) {
	start := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	starts := make([]time.Time, 12)
	for m := range starts {
		starts[m] = start.AddDate(0, m, 0) // 01-31, 03-03, ...: no February
	}
	p := &Plan{Path: "nb.yaml", Periods: []PlanPeriod{{
		From: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		PerMonth: 100, Monthly: true}}}
	_, _, err := p.schedule(starts)
	if err == nil || !strings.Contains(err.Error(), "no projection month starts in Feb 2026") {
		t.Errorf("err %v", err)
	}
}
