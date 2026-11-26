package reserves

import (
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// fdaBasisWith is a basis whose FDA minimum cash value has the Model 805 rate m.
func fdaBasisWith(m *assumptions.Model805Rate) *assumptions.Basis {
	av := &assumptions.AccountValue{}
	av.MinimumCashValue = *assumptions.MinimumTerms(assumptions.AVMinimumCashValue{PremiumPct: 0.875, AnnualFee: 50, Model805: m})
	return &assumptions.Basis{AccountValue: av}
}

func fixedCMT(x float64) *float64 { return &x }

// Appendix A D7 step 1 (and step 4's indexed reduction): the Model 805 rate
// from a fixed CMT through ResolveMinimumRates and Model805Rate.
func TestUSStatD7Model805Rates(t *testing.T) {
	issue := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		cmt, floor, extra, want float64
	}{
		{0.04, 0.0015, 0, 0.0275},
		{0.012, 0.0015, 0, 0.0015},
		{0.012, 0.01, 0, 0.0100},
		{0.065, 0.0015, 0, 0.0300},
		{0.0, 0.0015, 0, 0.0015},
		{0.0, 0.01, 0, 0.0100},
		{0.04, 0.0015, 0.01, 0.0175},
		{0.012, 0.0015, 0.01, 0.0015},
	} {
		m := &assumptions.Model805Rate{CMT: fixedCMT(tc.cmt), Floor: tc.floor, IndexedExtra: tc.extra}
		if err := ResolveMinimumRates(fdaBasisWith(m)); err != nil {
			t.Fatal(err)
		}
		got, err := m.RateAt(issue)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("CMT %v, floor %v, extra %v: rate %v, want %v (exact)", tc.cmt, tc.floor, tc.extra, got, tc.want)
		}
	}
}

// The CMT from a year-keyed series, read months_before_issue months before
// the issue date, and the redetermined rate from its own series (D7 step 5:
// CMT 2.00% gives 0.75%); a year the series lacks holds the rate.
func TestUSStatD7Model805Series(t *testing.T) {
	m := &assumptions.Model805Rate{CMTSeries: "../testdata/us_stat/d7_cmt_issue.csv", MonthsBeforeIssue: 3, Floor: 0.0015,
		Redetermination: &assumptions.Model805Redetermination{EveryYears: assumptions.Flat(5.0), CMTSeries: "../testdata/us_stat/d7_cmt_redetermination.csv"}}
	if err := ResolveMinimumRates(fdaBasisWith(m)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		issue string
		want  float64
	}{{"2026-03-01", 0.0275}, {"2026-04-01", 0.0015}, {"2025-02-01", 0.0015}, {"2024-01-15", 0.0300}} {
		d, _ := time.Parse("2006-01-02", tc.issue)
		got, err := m.RateAt(d)
		if err != nil || got != tc.want {
			t.Errorf("issued %s: rate %v (%v), want %v", tc.issue, got, err, tc.want)
		}
	}
	if r, ok := m.RedeterminedAt(time.Date(2031, 3, 1, 0, 0, 0, 0, time.UTC)); !ok || r != 0.0075 {
		t.Errorf("redetermined 2031-03-01: %v %v, want 0.0075", r, ok)
	}
	if _, ok := m.RedeterminedAt(time.Date(2036, 3, 1, 0, 0, 0, 0, time.UTC)); ok {
		t.Error("2036: the series has no 2035, want the rate held")
	}
	if _, err := m.RateAt(time.Date(2030, 3, 1, 0, 0, 0, 0, time.UTC)); err == nil || !strings.Contains(err.Error(), "no year 2029") {
		t.Errorf("an issue year the series lacks: %v", err)
	}
}

// Before the runner resolves it, the rate is an error, never a default; a
// floor that is not whole basis points is refused.
func TestModel805Unresolved(t *testing.T) {
	m := &assumptions.Model805Rate{CMT: fixedCMT(0.04), Floor: 0.0015}
	if _, err := m.RateAt(time.Now()); err == nil || !strings.Contains(err.Error(), "not been resolved") {
		t.Errorf("unresolved: %v", err)
	}
	m = &assumptions.Model805Rate{CMT: fixedCMT(0.04), Floor: 0.00155}
	if err := ResolveMinimumRates(fdaBasisWith(m)); err == nil || !strings.Contains(err.Error(), "floor") {
		t.Errorf("a floor of 0.00155: %v", err)
	}
}
