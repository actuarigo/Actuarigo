package projection

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// A contract issued in the projection with an issue rate and an earned
// renewal credits the issue rate for its first guarantee period (12
// months), then the earned path at each reset; with an earned issue rate,
// the earned path from issue. A contract in force at the start is
// unaffected by issue.
func TestCreditingRateEarnedIssue(t *testing.T) {
	earned := make([]float64, 40)
	for i := range earned {
		earned[i] = 0.05 + 0.001*float64(i)
	}
	ctx := CreditingContext{DurationMonths: 0, Months: 40, EarnedPath: EarnedPaths{Net: earned}}
	e := earnedSource(1, -0.01)
	c := CreditingRate{GuaranteeMonths: 12, Stub: e, Issue: e, Renewal: e, Floor: 0}
	withIssue := c
	withIssue.Issue = scenarios.RateSource{Rate: 0.03, Scalar: 1}
	wantRates(t, withIssue, ctx, map[int]float64{0: 0.03, 11: 0.03, 12: earned[12] - 0.01, 24: earned[24] - 0.01})
	wantRates(t, c, ctx, map[int]float64{0: earned[0] - 0.01, 11: earned[0] - 0.01, 12: earned[12] - 0.01})
	inForce := ctx
	inForce.DurationMonths = 5
	a, _ := withIssue.Rates(inForce)
	b, _ := c.Rates(inForce)
	for t0 := range a {
		if a[t0] != b[t0] {
			t.Fatalf("in force: issue moves month %d: %v, %v", t0, a[t0], b[t0])
		}
	}
	bad := withIssue
	bad.Issue = scenarios.RateSource{Tenor: "nonsense"}
	if _, err := bad.Rates(ctx); err == nil {
		t.Error("a bad issue source is not refused")
	}
}

// The fixed strategy's declared rate stops at its ceiling, 20% by default,
// whatever its source: a pool path rising past it is held there.
func TestDeclaredCreditCeiling(t *testing.T) {
	path := make([]float64, 30)
	for i := range path {
		path[i] = 0.10 + 0.02*float64(i)
	}
	ctx := CreditingContext{DurationMonths: 0, Months: 30, EarnedPath: EarnedPaths{Net: path}}
	src := scenarios.RateSource{Scalar: 1, Portfolio: true, Spread: -0.01}
	got, err := DeclaredCredit{Source: &src}.Rates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := DefaultDeclaredCeiling; !near(got[24], want, 1e-15) || !near(got[0], 0.09, 1e-15) {
		t.Errorf("declared %v at month 0 and %v at month 24, want 0.09 and the default ceiling %v", got[0], got[24], want)
	}
	ceiling := 0.15
	if got, _ := (DeclaredCredit{Source: &src, Ceiling: &ceiling}).Rates(ctx); !near(got[12], 0.15, 1e-15) {
		t.Errorf("declared %v at month 12, want the ceiling 0.15", got[12])
	}
}

// The fixed strategy (FIA and IUL, buildStrategies) and the earned method
// read the earned path on one alignment (Engine.SetEarnedPath): month 0
// reads index 0 (the pool's book yield), and a period starting at time
// index t reads path[t]. A policy issued on a month-end valuation date has
// completed one month (ValuationDuration), so its anniversaries are at
// t = 11, 23, ... and read path[11], path[23].
func TestEarnedPathAlignment(t *testing.T) {
	path := make([]float64, 40)
	for i := range path {
		path[i] = 0.04 + 0.001*float64(i)
	}
	for _, dur := range []int{0, 1} {
		ctx := CreditingContext{DurationMonths: dur, Months: 40, EarnedPath: EarnedPaths{Net: path}}
		src := scenarios.RateSource{Scalar: 1, Portfolio: true, Spread: -0.01}
		fixed, err := DeclaredCredit{Source: &src}.Rates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		e := earnedSource(1, -0.01)
		earned, err := CreditingRate{GuaranteeMonths: 12, Stub: e, Issue: e, Renewal: e}.Rates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for m := range fixed {
			start := 0 // the time index the period holding month m started at
			if a := (12 - dur%12) % 12; m >= a && a+12*((m-a)/12) > 0 {
				start = a + 12*((m-a)/12)
			}
			want := path[start] - 0.01
			if !near(fixed[m], want, 1e-15) || !near(earned[m], want, 1e-15) {
				t.Fatalf("duration %d month %d: fixed strategy %v, earned method %v, want path[%d] less the spread %v", dur, m, fixed[m], earned[m], start, want)
			}
		}
	}
}

// A new-business contract with a declared issue rate and an earned renewal
// (SPEC_V15) credits the issue rate 0.045 for its first 12 months, then the
// earned rate less the spread at each reset.
func TestCreditingRateDeclaredIssueEarnedRenewal(t *testing.T) {
	earned := make([]float64, 40)
	for i := range earned {
		earned[i] = 0.05
	}
	ctx := CreditingContext{DurationMonths: 0, Months: 40, EarnedPath: EarnedPaths{Net: earned}}
	c := CreditingRate{GuaranteeMonths: 12, Stub: scenarios.RateSource{Rate: 0.0425}, Issue: scenarios.RateSource{Rate: 0.045}, Renewal: earnedSource(1, -0.015), Floor: 0.01}
	wantRates(t, c, ctx, map[int]float64{0: 0.045, 11: 0.045, 12: 0.035, 24: 0.035, 39: 0.035})
	if _, err := c.Rates(CreditingContext{DurationMonths: 0, Months: 40}); err == nil || !strings.Contains(err.Error(), "renewal: earned_rate: portfolio needs the portfolio's earned rate") {
		t.Errorf("no earned path: err = %v", err)
	}
}
