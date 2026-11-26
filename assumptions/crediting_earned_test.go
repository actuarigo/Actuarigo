package assumptions

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// A crediting source may read the asset pool's earned rate (SPEC_V15):
// earned_rate: portfolio, or {portfolio: ALL, income: net | gross}, with
// the source's scalar and spread, on renewal and issue; never on the stub.
func TestCreditingEarnedRateSource(t *testing.T) {
	load := func(crediting string) (*Basis, error) {
		return LoadBasis(writeBasis(t, validYAML+"account_value:\n  crediting: "+crediting+"\n  surrender_charge_by_policy_year: [0.07]\n"))
	}
	b, err := load("{guarantee_months: 12, stub: {rate: 0.0425}, issue: {earned_rate: {portfolio: ALL, income: gross}, spread: 0}, renewal: {earned_rate: portfolio, scalar: 0.9, spread: -0.015}, floor: 0.01}")
	if err != nil {
		t.Fatal(err)
	}
	c := b.AccountValue.Crediting.Values()[0]
	if want := (scenarios.RateSource{Portfolio: true, Scalar: 0.9, Spread: -0.015}); c.Renewal != want {
		t.Errorf("renewal %+v, want %+v", c.Renewal, want)
	}
	if want := (scenarios.RateSource{Portfolio: true, Gross: true, Scalar: 1}); c.Issue != want {
		t.Errorf("issue %+v, want %+v", c.Issue, want)
	}
	if !b.ReadsEarnedRate() || b.ReadsPortfolio() {
		t.Errorf("reads the earned rate %v, the portfolio (an FIA's or IUL's) %v; want true, false", b.ReadsEarnedRate(), b.ReadsPortfolio())
	}
	if b, err := load("{guarantee_months: 12, stub: {rate: 0.0425}, renewal: {tenor: 5y, spread: -0.01}, floor: 0.01}"); err != nil && !strings.Contains(err.Error(), "tenor") || err == nil && b.ReadsEarnedRate() {
		t.Errorf("a scenario renewal reads the earned rate: %v", err)
	}
	for _, tc := range []struct{ crediting, want string }{
		{"{guarantee_months: 12, stub: {earned_rate: portfolio}, renewal: {rate: 0.03}, floor: 0.01}",
			"account_value.crediting.stub: earned_rate: the current (stub) rate is a declared rate or a scenario rate; give each policy's own rate in the in-force file (credited_rate) to start it from the company's records"},
		{"{guarantee_months: 12, stub: {rate: 0.04}, renewal: {earned_rate: portfolio, rate: 0.03}, floor: 0.01}", "account_value.crediting.renewal: give earned_rate, a rate or a tenor, not more than one"},
		{"{guarantee_months: 12, stub: {rate: 0.04}, renewal: {earned_rate: portfolio, tenor: 5y}, floor: 0.01}", "account_value.crediting.renewal: give earned_rate, a rate or a tenor, not more than one"},
		{"{guarantee_months: 12, stub: {rate: 0.04}, renewal: {earned_rate: 0.05}, floor: 0.01}", "account_value.crediting.renewal.earned_rate: give portfolio, or {portfolio: ALL, income: net | gross}"},
		{"{guarantee_months: 12, stub: {rate: 0.04}, renewal: {earned_rate: {portfolio: OTHER}}, floor: 0.01}", "earned rate portfolio OTHER: only ALL in this release"},
		{"{guarantee_months: 12, stub: {rate: 0.04}, renewal: {earned_rate: {portfolio: ALL, income: both}}, floor: 0.01}", "income"},
		{"{guarantee_months: 12, stub: {rate: 0.04}, renewal: {earned_rate: portfolio, scalar: -1}, floor: 0.01}", "account_value.crediting.renewal.scalar"},
		{"{guarantee_months: 12, stub: {rate: 0.04}, renewal: {earned_rate: portfolio}, hold_stub: true, floor: 0.01}", "renewal: hold_stub holds the current rate for the whole projection"},
	} {
		if _, err := load(tc.crediting); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.crediting, err, tc.want)
		}
	}
	// crediting.method and crediting.earned are gone: refused, with the way
	// to write it now.
	for _, c := range []string{"{guarantee_months: 12, method: scenario, stub: {tenor: 3m}, renewal: {tenor: 5y}, floor: 0.01}",
		"{guarantee_months: 12, earned: {spread: -0.01}, stub: {rate: 0.04}, renewal: {rate: 0.04}, floor: 0.01}"} {
		if _, err := load(c); err == nil || !strings.Contains(err.Error(), "crediting.method is gone: give each rate its own source (rate, tenor, or earned_rate: portfolio); for example renewal: {earned_rate: portfolio, spread: -0.01}") {
			t.Errorf("%s: err = %v", c, err)
		}
	}
	// hold_stub with an earned issue rate: the issue rate is set once, at issue.
	if _, err := load("{guarantee_months: 12, stub: {rate: 0.04}, issue: {earned_rate: portfolio}, hold_stub: true, floor: 0.01}"); err != nil {
		t.Errorf("hold_stub with an earned issue rate: %v", err)
	}
	// The MVA's market rate is a rate source, not a crediting source.
	if _, err := LoadBasis(writeBasis(t, validYAML+"account_value:\n  crediting: {guarantee_months: 12, stub: {rate: 0.04}, renewal: {rate: 0.04}, floor: 0.01}\n  surrender_charge_by_policy_year: [0.07]\n"+
		"  market_value_adjustment: {period_months: 12, market_rate: {earned_rate: portfolio}}\n")); err == nil || !strings.Contains(err.Error(), "earned_rate") {
		t.Errorf("an MVA market rate on the earned rate: %v", err)
	}
}
