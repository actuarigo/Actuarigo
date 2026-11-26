package projection

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// testRates is one scenario on 3m, 5y and 10y tenors whose rates rise each
// month: tenor k at time t is 0.01×(k+1) + 0.001×t, for t = 0 to 47.
func testRates() *scenarios.InterestRates {
	r := &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "3m", Months: 3}, {Label: "5y", Months: 60}, {Label: "10y", Months: 120}}}
	s := scenarios.Scenario{Number: 1}
	for t := 0; t < 48; t++ {
		s.Rates = append(s.Rates, []float64{0.01 + 0.001*float64(t), 0.02 + 0.001*float64(t), 0.03 + 0.001*float64(t)})
	}
	r.Scenarios = []scenarios.Scenario{s}
	return r
}

func ctxAt(dur, months int) CreditingContext {
	return CreditingContext{DurationMonths: dur, Months: months, Rates: testRates(), Scenario: 1}
}

func wantRates(t *testing.T, c CreditingRate, ctx CreditingContext, want map[int]float64) {
	t.Helper()
	got, err := c.Rates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for m, w := range want {
		if !near(got[m], w, 1e-12) {
			t.Errorf("month %d: rate %v, want %v", m, got[m], w)
		}
	}
}

// A policy 5 months into a 12-month guarantee at the valuation date takes
// the stub rate for 7 months, then renews every 12 months.
func TestCreditingRateSpecified(t *testing.T) {
	c := CreditingRate{GuaranteeMonths: 12, Stub: scenarios.RateSource{Rate: 0.045}, Renewal: scenarios.RateSource{Rate: 0.03}}
	wantRates(t, c, ctxAt(5, 30), map[int]float64{0: 0.045, 6: 0.045, 7: 0.03, 29: 0.03})
}

// Each period's rate is read from the scenario when the period starts, as
// scalar × rate + spread, and held for the whole period.
func TestCreditingRateFromScenario(t *testing.T) {
	c := CreditingRate{
		GuaranteeMonths: 12,
		Stub:            scenarios.RateSource{Tenor: "3m", Scalar: 1, Spread: 0.005},
		Renewal:         scenarios.RateSource{Tenor: "60m", Scalar: 0.9, Spread: -0.002}, // 60m is 5y
	}
	stub := 0.01 + 0.005
	r7 := 0.9*(0.02+0.007) - 0.002  // period starting month 7
	r19 := 0.9*(0.02+0.019) - 0.002 // month 19
	wantRates(t, c, ctxAt(5, 30), map[int]float64{0: stub, 6: stub, 7: r7, 18: r7, 19: r19, 29: r19})
}

// Months past the end of the scenario use its last rates.
func TestCreditingRatePastScenarioEnd(t *testing.T) {
	c := CreditingRate{GuaranteeMonths: 12, Renewal: scenarios.RateSource{Tenor: "10y", Scalar: 1}}
	wantRates(t, c, ctxAt(12, 72), map[int]float64{0: 0.03, 60: 0.03 + 0.047})
}

// A policy issued at the valuation date takes the issue rate; one whose
// period starts at the valuation date renews, with no stub.
func TestCreditingRateIssueAndRenewalAtValuation(t *testing.T) {
	c := CreditingRate{GuaranteeMonths: 36,
		Stub:    scenarios.RateSource{Rate: 0.09},
		Issue:   scenarios.RateSource{Rate: 0.05},
		Renewal: scenarios.RateSource{Tenor: "5y", Scalar: 1},
	}
	wantRates(t, c, ctxAt(0, 40), map[int]float64{0: 0.05, 35: 0.05, 36: 0.02 + 0.036})
	wantRates(t, c, ctxAt(36, 40), map[int]float64{0: 0.02, 35: 0.02, 36: 0.02 + 0.036})
}

func TestCreditingRateFloorAndCeiling(t *testing.T) {
	c := CreditingRate{GuaranteeMonths: 1, Floor: 0.02, Ceiling: fp(0.025),
		Renewal: scenarios.RateSource{Tenor: "5y", Scalar: 1}}
	wantRates(t, c, ctxAt(12, 10), map[int]float64{0: 0.02, 3: 0.023, 6: 0.025, 9: 0.025})
	// The ceiling left out is 1.00, and binds on specified rates too.
	c = CreditingRate{GuaranteeMonths: 12, Stub: scenarios.RateSource{Rate: 1.25}, Renewal: scenarios.RateSource{Rate: -0.01}}
	wantRates(t, c, ctxAt(6, 12), map[int]float64{0: DefaultCreditingCeiling, 6: 0})
	// A ceiling of 0 given is a ceiling of 0: with a floor of 0 nothing is credited.
	c = CreditingRate{GuaranteeMonths: 12, Ceiling: fp(0), Stub: scenarios.RateSource{Rate: 0.04}, Renewal: scenarios.RateSource{Rate: 0.03}}
	wantRates(t, c, ctxAt(6, 12), map[int]float64{0: 0, 6: 0, 11: 0})
}

// A specified stub or issue rate, or a current rate, that the floor or
// ceiling moves at the projection start is reported; a renewal rate or a
// scenario rate is not.
func TestCreditingRateClamped(t *testing.T) {
	spec := func(r float64) scenarios.RateSource { return scenarios.RateSource{Rate: r} }
	cur := 0.30
	for _, tc := range []struct {
		name string
		c    CreditingRate
		dur  int
		want bool
	}{
		{"issue above the ceiling", CreditingRate{GuaranteeMonths: 12, Issue: spec(1.25), Renewal: spec(0.03)}, 0, true},
		{"issue above 0.20, no ceiling given", CreditingRate{GuaranteeMonths: 12, Issue: spec(0.25), Renewal: spec(0.03)}, 0, false},
		{"stub below the floor", CreditingRate{GuaranteeMonths: 12, Floor: 0.01, Stub: spec(0.005), Renewal: spec(0.03)}, 6, true},
		{"current above the ceiling", CreditingRate{GuaranteeMonths: 12, Ceiling: fp(0.20), Stub: spec(0.03), Renewal: spec(0.03), Current: &cur}, 6, true},
		{"renewal above the ceiling", CreditingRate{GuaranteeMonths: 12, Stub: spec(0.03), Renewal: spec(0.25)}, 12, false},
		{"scenario stub below the floor", CreditingRate{GuaranteeMonths: 12, Floor: 0.05, Stub: scenarios.RateSource{Tenor: "5y", Scalar: 1}, Renewal: spec(0.05)}, 6, false},
		{"within", CreditingRate{GuaranteeMonths: 12, Issue: spec(0.045), Renewal: spec(0.03)}, 0, false},
	} {
		got := false
		ctx := ctxAt(tc.dur, 24)
		ctx.Clamped = &got
		r, err := tc.c.Rates(ctx)
		if err != nil || got != tc.want {
			t.Errorf("%s: clamped %v (%v), want %v", tc.name, got, err, tc.want)
		}
		if tc.name == "issue above the ceiling" && r[0] != DefaultCreditingCeiling {
			t.Errorf("issue rate 1.25: credits %v, want the ceiling left out, 1.00", r[0])
		}
	}
}

func TestCreditingRateErrors(t *testing.T) {
	scen := func(tenor string, scalar float64) scenarios.RateSource {
		return scenarios.RateSource{Tenor: tenor, Scalar: scalar}
	}
	for _, tc := range []struct {
		c    CreditingRate
		ctx  CreditingContext
		want string
	}{
		{CreditingRate{}, ctxAt(0, 12), "guarantee period months = 0 must be at least 1"},
		{CreditingRate{GuaranteeMonths: 12, Floor: 0.03, Ceiling: fp(0.02)}, ctxAt(0, 12), "floor 0.03 is above the ceiling 0.02"},
		{CreditingRate{GuaranteeMonths: 12, Renewal: scen("7w", 1)}, ctxAt(0, 12), `renewal: tenor "7w"`},
		{CreditingRate{GuaranteeMonths: 12, Stub: scen("5y", 0)}, ctxAt(0, 12), "stub: scalar = 0 must be positive"},
		{CreditingRate{GuaranteeMonths: 12, Issue: scenarios.RateSource{Rate: 0.03, Tenor: "5y", Scalar: 1}}, ctxAt(0, 12), "not both"},
		{CreditingRate{GuaranteeMonths: 12, Renewal: scen("2y", 1)}, ctxAt(12, 12), "tenor 2y is not in the interest rate scenarios"},
		{CreditingRate{GuaranteeMonths: 12, Renewal: scen("5y", 1)}, CreditingContext{DurationMonths: 12, Months: 12}, "the projection has none"},
		{CreditingRate{GuaranteeMonths: 12, Renewal: scen("5y", 1)}, CreditingContext{DurationMonths: 12, Months: 12, Rates: testRates(), Scenario: 2}, "scenario 2 is not in the interest rate scenarios (1 to 1)"},
	} {
		_, err := tc.c.Rates(tc.ctx)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("error = %v, want it to mention %q", err, tc.want)
		}
	}
}

// In the account value engine, a specified CreditingRate that renews every
// policy year at the same rate credits exactly as FixedRate does, and a
// scenario rate reaches the engine through the basis.
func TestAccountValueCreditingRate(t *testing.T) {
	e := avEngine(t, 0.01, 0.05)
	c := avContract()
	c.AccountValues, c.Face = map[string]float64{"fixed": 10000}, 0
	want, err := e.ProjectAccountValue(c, fixedOnly(0.04))
	if err != nil {
		t.Fatal(err)
	}
	b := fixedOnly()
	b.Accounts[0].Crediting = CreditingRate{GuaranteeMonths: 12, Stub: scenarios.RateSource{Rate: 0.04}, Renewal: scenarios.RateSource{Rate: 0.04}}
	got, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	if got.EndAV != want.EndAV {
		t.Errorf("end AV %v, want %v as with FixedRate", got.EndAV, want.EndAV)
	}

	b.Accounts[0].Crediting = CreditingRate{GuaranteeMonths: 12, Stub: scenarios.RateSource{Rate: 0.04},
		Renewal: scenarios.RateSource{Tenor: "5y", Scalar: 1, Spread: 0.01}}
	if _, err := e.ProjectAccountValue(c, b); err == nil || !strings.Contains(err.Error(), "the projection has none") {
		t.Fatalf("error = %v, want no scenario", err)
	}
	b.InterestRates, b.Scenario = testRates(), 1
	got, err = e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	// DurationMonths 30: the stub runs 6 months, then the rate renews at month 6.
	cr := got.Flows.Accounts[0].CreditedRate
	if cr[5] != 0.04 || !near(cr[6], 0.02+0.006+0.01, 1e-12) || !near(cr[18], 0.02+0.018+0.01, 1e-12) {
		t.Errorf("credited rates %v, %v, %v; want 0.04, 0.036, 0.048", cr[5], cr[6], cr[18])
	}
}

func TestAccountValueCreditingRateValidation(t *testing.T) {
	b := fixedOnly()
	b.Accounts[0].Crediting = CreditingRate{}
	if err := b.Validate(); err == nil || !strings.Contains(err.Error(), "crediting rate: guarantee period") {
		t.Errorf("error = %v", err)
	}
}

// An earned source (earned_rate: portfolio) credits Scalar × the earned
// rate credited in the month each period starts (the path read at the time
// index it starts at, SetEarnedPath) + Spread, between the floor and
// ceiling; it needs no scenario.
func TestCreditingRateEarned(t *testing.T) {
	earned := make([]float64, 30)
	for i := range earned {
		earned[i] = 0.04 + 0.001*float64(max(i-1, 0))
	}
	e := earnedSource(0.9, -0.005)
	c := CreditingRate{GuaranteeMonths: 12, Stub: e, Issue: e, Renewal: e, Floor: 0.01}
	ctx := CreditingContext{DurationMonths: 5, Months: 30, EarnedPath: EarnedPaths{Net: earned}}
	// stub set at month 0 from earned[0]; renewals at months 7 and 19 from earned[6] and [18]
	wantRates(t, c, ctx, map[int]float64{0: 0.9*0.04 - 0.005, 6: 0.9*0.04 - 0.005, 7: 0.9*0.046 - 0.005, 19: 0.9*0.058 - 0.005})

	e = earnedSource(1, 0)
	c.Floor, c.Stub, c.Issue, c.Renewal = 0.05, e, e, e
	wantRates(t, c, ctx, map[int]float64{0: 0.05, 7: 0.05, 19: 0.058})

	if _, err := c.Rates(CreditingContext{DurationMonths: 5, Months: 30}); err == nil || !strings.Contains(err.Error(), "earned") {
		t.Errorf("no earned rates: err = %v", err)
	}
}

// Each source is checked on its own: an earned rate's scalar may not be
// negative; a scenario's needs a tenor it can parse.
func TestCreditingChecksSources(t *testing.T) {
	scen := scenarios.RateSource{Tenor: "5y", Scalar: 1}
	spec := scenarios.RateSource{Rate: 0.03}
	cases := map[string]CreditingRate{
		"must not be negative": {GuaranteeMonths: 12, Stub: spec, Issue: spec, Renewal: earnedSource(-1, 0)},
		"renewal":              {GuaranteeMonths: 12, Stub: spec, Issue: spec, Renewal: scenarios.RateSource{Tenor: "nonsense", Scalar: 1}},
	}
	for want, c := range cases {
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v", want, err)
		}
	}
	ok := CreditingRate{GuaranteeMonths: 12, Stub: scen, Issue: spec, Renewal: earnedSource(1, -0.01)}
	if err := ok.Validate(); err != nil {
		t.Error(err)
	}
}

// Holding the stub rate: the rate set at the valuation date (the stub, or
// the record's current rate, or the issue rate for a policy issued then)
// is never reset, within the floor and ceiling, and renewal is not read
// (it may be left out). Without it the rate renews after the first period.
func TestCreditingRateHoldStub(t *testing.T) {
	c := CreditingRate{GuaranteeMonths: 12, Stub: scenarios.RateSource{Rate: 0.045}, Issue: scenarios.RateSource{Rate: 0.05}, Renewal: scenarios.RateSource{Rate: 0.03}}
	wantRates(t, c, ctxAt(5, 300), map[int]float64{0: 0.045, 6: 0.045, 7: 0.03, 239: 0.03})
	c.HoldStub = true
	wantRates(t, c, ctxAt(5, 300), map[int]float64{0: 0.045, 6: 0.045, 7: 0.045, 239: 0.045, 299: 0.045})
	wantRates(t, c, ctxAt(12, 60), map[int]float64{0: 0.045, 12: 0.045, 59: 0.045}) // a period starting at the valuation date holds the stub too
	wantRates(t, c, ctxAt(0, 60), map[int]float64{0: 0.05, 12: 0.05, 59: 0.05})     // issued then: the issue rate, held
	cur := 0.045
	c.Current, c.Stub = &cur, scenarios.RateSource{Rate: 0.02}
	wantRates(t, c, ctxAt(5, 300), map[int]float64{0: 0.045, 7: 0.045, 239: 0.045})
	c.Current = nil
	c.Renewal = scenarios.RateSource{}
	c.Stub, c.Floor, c.Ceiling = scenarios.RateSource{Rate: 0.005}, 0.01, fp(0.04)
	wantRates(t, c, ctxAt(5, 60), map[int]float64{0: 0.01, 59: 0.01})
	c.Stub = scenarios.RateSource{Rate: 0.06}
	wantRates(t, c, ctxAt(5, 60), map[int]float64{0: 0.04, 59: 0.04})
	// A scenario stub rate is read at the valuation date and held; renewal
	// is not read.
	c = CreditingRate{GuaranteeMonths: 12, HoldStub: true, Stub: scenarios.RateSource{Tenor: "5y", Scalar: 1}, Issue: scenarios.RateSource{Tenor: "5y", Scalar: 1}}
	wantRates(t, c, ctxAt(5, 40), map[int]float64{0: 0.02, 7: 0.02, 39: 0.02})
	c = CreditingRate{GuaranteeMonths: 12, HoldStub: true, Stub: earnedSource(1, 0), Issue: earnedSource(1, 0)}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "hold_stub holds a declared or scenario rate") {
		t.Errorf("an earned stub held: %v", err)
	}
}

// With no issue rate (crediting.issue left out, a held stub rate and no
// renewal), a policy issued in the projection is refused, by its id; one
// issued before the valuation date runs.
func TestCreditingRateNoIssue(t *testing.T) {
	c := CreditingRate{GuaranteeMonths: 12, Stub: scenarios.RateSource{Rate: 0.04}, HoldStub: true, NoIssue: true}
	if _, err := c.Rates(CreditingContext{DurationMonths: 0, Months: 12}); err == nil || !strings.Contains(err.Error(), "give crediting.issue or crediting.renewal") {
		t.Errorf("issued in the projection: %v", err)
	}
	r, err := c.Rates(CreditingContext{DurationMonths: 7, Months: 24})
	if err != nil || r[0] != 0.04 || r[23] != 0.04 {
		t.Errorf("in force: %v, %v", r, err)
	}
}

// earnedSource is the asset pool's net earned rate, times scalar plus
// spread.
func earnedSource(scalar, spread float64) scenarios.RateSource {
	return scenarios.RateSource{Portfolio: true, Scalar: scalar, Spread: spread}
}
