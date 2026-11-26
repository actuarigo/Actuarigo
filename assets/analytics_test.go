package assets

import (
	"strings"
	"testing"
)

type flatCurve struct {
	r      float64
	tenors []int
}

func (c flatCurve) Rate(int, int) float64 { return c.r }
func (c flatCurve) Tenors() []int         { return c.tenors }

func zero(termMonths int, amount float64) Stream {
	cf := make([]float64, termMonths)
	cf[termMonths-1] = amount
	return Static(Flows{CF: cf})
}

func TestZeroCouponAnalytics(t *testing.T) {
	tenors := []int{12, 60, 120, 360}
	for _, r := range []float64{0, 0.04} {
		cv := flatCurve{r, tenors}
		for _, term := range []int{12, 60, 120, 360} {
			T := float64(term) / 12
			a := Analyse(0, cv, curveTenors(cv), 1e-5, zero(term, 100))
			// Modified duration of a zero: T / (1 + r); T on a zero curve.
			if !near(a.Duration, T/(1+r), 1e-7) {
				t.Errorf("r %v, %vy zero: duration %v, want %v", r, T, a.Duration, T/(1+r))
			}
			if want := T * (T + 1) / ((1 + r) * (1 + r)); !near(a.Convexity, want, 1e-4) {
				t.Errorf("r %v, %vy zero: convexity %v, want %v", r, T, a.Convexity, want)
			}
			// A zero at a tenor has all its key-rate duration at that tenor.
			for i, tn := range tenors {
				want := 0.0
				if tn == term {
					want = a.Duration
				}
				if !near(a.KRD[i], want, 1e-9) {
					t.Errorf("r %v, %vy zero: KRD at %dm %v, want %v", r, T, tn, a.KRD[i], want)
				}
			}
		}
		// Between tenors the key-rate durations split linearly and add up
		// to the duration.
		a := Analyse(0, cv, tenors, 1e-5, zero(84, 100)) // 7y: 60% at 5y, 40% at 10y
		if !near(a.KRD[1]+a.KRD[2], a.Duration, 1e-9) || !near(a.KRD[1]/a.Duration, 0.6, 1e-6) || a.KRD[0] != 0 || a.KRD[3] != 0 {
			t.Errorf("7y zero KRDs %v, duration %v", a.KRD, a.Duration)
		}
	}
	// A stream with no value has no duration.
	if a := Analyse(0, flatCurve{0.03, nil}, nil, DefaultBump, Static(Flows{CF: []float64{-5}})); a.Defined() || a.Duration != 0 {
		t.Errorf("negative PV: %+v", a)
	}
}

func TestHoldingAnalyticsMatchMarketValue(t *testing.T) {
	c := load(t)
	cv := configCurve(c)
	if len(curveTenors(cv)) != 3 {
		t.Fatalf("tenors %v", curveTenors(cv))
	}
	for i := range c.Bonds {
		b := &c.Bonds[i]
		h := Holding{Bond: b, Par: b.Par}
		a := Analyse(0, cv, curveTenors(cv), DefaultBump, h.stream(0, cv))
		if !near(a.PV, b.MarketValue+b.AccruedInterest(), 1e-9) {
			t.Errorf("%s: PV %v, market value + accrued %v", b.ID, a.PV, b.MarketValue+b.AccruedInterest())
		}
		sum := 0.0
		for _, k := range a.KRD {
			sum += k
		}
		if !near(sum, a.Duration, 1e-5) { // equal to first order
			t.Errorf("%s: KRDs add to %v, duration %v", b.ID, sum, a.Duration)
		}
	}
}

func TestContextSeesRemainingLiabilities(t *testing.T) {
	c := tradingFixture(t, "")
	liab := make([]float64, 24)
	for k := range liab {
		liab[k] = float64(k + 1)
	}
	var seen [][]float64
	var portfolio []Analytics
	spy := ctxSpy{fn: func(s *State, x *Context) {
		seen = append(seen, x.LiabilityCashFlows)
		portfolio = append(portfolio, x.Portfolio(s))
		if x.Month == 1 && (x.Bump != DefaultBump || len(x.Tenors) != 3) {
			t.Errorf("bump %v, tenors %v", x.Bump, x.Tenors)
		}
	}}
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 24, LiabilityCashFlow: liab, Strategy: spy, OpeningCash: 1000})
	if err != nil {
		t.Fatal(err)
	}
	// At the end of month 5, the flows of months 6 to 24.
	if len(seen[4]) != 19 || seen[4][0] != 6 {
		t.Fatalf("month 5 sees %v", seen[4])
	}
	if len(seen[23]) != 0 {
		t.Fatalf("the last month sees %v", seen[23])
	}
	// The portfolio's PV is its market value plus accrued plus cash.
	if want := r.MarketValue[2] + r.AccruedInterest[2] + r.Cash[2]; !near(portfolio[2].PV, want, 1e-9) {
		t.Fatalf("portfolio PV %v, want %v", portfolio[2].PV, want)
	}
}

type ctxSpy struct {
	NoTrades
	fn func(*State, *Context)
}

func (c ctxSpy) Sales(_ int, s *State, x *Context) []Sale { c.fn(s, x); return nil }

func TestMatchingHooksAreNotYetSupported(t *testing.T) {
	for _, tc := range []struct{ extra, want string }{
		{"strategy: {kind: duration_match, target: liabilities, tolerance_years: 0.25, weights: {cash: 1}, shortfall: borrow}\n", "not yet supported"},
		{"strategy: {kind: key_rate_match, target: liabilities, tolerance_years: 0.25, tenors: [5y, 10y], weights: {cash: 1}, shortfall: borrow}\n", "not yet supported"},
		{"strategy: {kind: duration_match, target: assets, tolerance_years: 0.25, weights: {cash: 1}, shortfall: borrow}\n", "must be liabilities"},
		{"strategy: {kind: duration_match, target: liabilities, weights: {cash: 1}, shortfall: borrow}\n", "tolerance_years"},
		{"strategy: {kind: key_rate_match, target: liabilities, tolerance_years: 0.25, weights: {cash: 1}, shortfall: borrow}\n", `"tenors"`},
		{"strategy: {kind: key_rate_match, target: liabilities, tolerance_years: 0.25, tenors: [5x], weights: {cash: 1}, shortfall: borrow}\n", "tenor"},
		{"strategy: {kind: duration_match, target: liabilities, tolerance_years: 0.25, tenors: [5y], weights: {cash: 1}, shortfall: borrow}\n", "tenors is not used"},
	} {
		_, err := loadTrading(tc.extra)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want %q", tc.extra, err, tc.want)
		}
	}
}
