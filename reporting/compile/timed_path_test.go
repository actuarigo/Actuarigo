package compile

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
)

func TestActualMaturityCostOfCapital(t *testing.T) {
	// Contractual outgo less premiums:110 at12,121 at18. No zero-rate
	// simplification:1.21^(1.5)=1.331, forward half-year factor1.1.
	cf := make([]float64, 24)
	cf[11] = 110
	cf[17] = 121
	scalar := 110.0/1.21 + 121.0/1.331
	monthly, err := pvMonthlyPath(cf, []float64{.21}, 0, scalar)
	if err != nil {
		t.Fatal(err)
	}
	driver := &Result{}
	setMonthlyPath(driver, monthly)
	if !reflect.DeepEqual(driver.PathMonths, []int{0, 12, 18}) || math.Abs(driver.Path[1]-110) > 1e-12 || driver.Path[2] != 0 || driver.Path[0] != scalar {
		t.Fatalf("driver %+v", driver)
	}
	zero := 0.0
	rm, err := timedCostOfCapital(driver, .06, 20, []float64{.21}, &zero, true)
	if err != nil {
		t.Fatal(err)
	}
	want := .06 * (20.0/1.21 + 12.1/1.331)
	old := .06 * (20.0/1.21 + 12.1/(1.21*1.21))
	unauthorized := .06 * (20.0/1.21 + .5*12.1/1.331)
	if math.Abs(rm.Scalars[0].Value-want) > 1e-13 || math.Abs(want-old) < .01 || math.Abs(want-unauthorized) < .1 {
		t.Fatalf("actual %g want %.17g; full-year %.17g; unauthorized prorated %.17g", rm.Scalars[0].Value, want, old, unauthorized)
	}
	meta := rm.CostOfCapitalReadback
	if !reflect.DeepEqual(meta.CapitalMonths, []int{0, 12}) || !reflect.DeepEqual(meta.PaymentMonths, []int{12, 18}) || !reflect.DeepEqual(meta.ChargeWeights, []float64{1, 1}) {
		t.Fatalf("metadata %+v", meta)
	}
	// A nonflat rate at18 must win over the old incorrect24-month lookup.
	spots := make([]float64, 25)
	for i := range spots {
		spots[i] = .21
	}
	spots[18] = .44
	spots[24] = .69
	rm, err = timedCostOfCapital(driver, .06, 20, spots, &zero, true)
	if err != nil {
		t.Fatal(err)
	}
	want = .06 * (20.0/1.21 + 12.1/math.Pow(1.44, 1.5))
	if math.Abs(rm.Scalars[0].Value-want) > 1e-13 {
		t.Fatalf("actual stub spot: %g != %g", rm.Scalars[0].Value, want)
	}
}

func TestActualMonthlyComposition(t *testing.T) {
	a, b := &Result{}, &Result{}
	setMonthlyPath(a, []float64{30, 25, 20, 15, 10, 5, 0})
	monthly := make([]float64, 19)
	for i := 0; i < 18; i++ {
		monthly[i] = float64(36 - 2*i)
	}
	setMonthlyPath(b, monthly)
	out := &Result{}
	composePaths(out, rungraph.Inputs{"a": a, "b": b}, []string{"a", "b"})
	if !reflect.DeepEqual(out.PathMonths, []int{0, 12, 18}) || !reflect.DeepEqual(out.Path, []float64{66, 12, 0}) {
		t.Fatalf("component maturity inserted phantom charge: %+v", out)
	}
	a.MonthlyPath[6] = 1
	a.Path[len(a.Path)-1] = 1
	composePaths(out, rungraph.Inputs{"a": a, "b": b}, []string{"a", "b"})
	if out.PathNotComputed == "" || out.Path != nil || out.MonthlyPath != nil || out.PathMonths != nil {
		t.Fatalf("nonzero uncovered terminal silently padded: %+v", out)
	}
	// Legacy annual data cannot fill holes in authoritative monthly evidence.
	composePaths(out, rungraph.Inputs{"a": &Result{Path: []float64{1, 0}}, "b": b}, []string{"a", "b"})
	if out.PathNotComputed == "" {
		t.Fatal("legacy monthly coverage invented")
	}
}

func TestActualSolvePathUsesObservedMonths(t *testing.T) {
	r := &assets.Result{MarketValue: make([]float64, 18), AccruedInterest: make([]float64, 18), Cash: make([]float64, 18), LiabilityCashFlow: make([]float64, 18)}
	for i := range r.MarketValue {
		r.MarketValue[i] = float64(17 - i)
		r.AccruedInterest[i] = float64(17-i) / 10
		r.Cash[i] = float64(17-i) / 5
	}
	r.LiabilityCashFlow[17] = -100
	out := &Result{}
	setMonthlyPath(out, solveMonthlyPath(runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{StartMarketValue: 100, Result: r}}}))
	if !reflect.DeepEqual(out.PathMonths, []int{0, 12, 18}) || out.Path[0] != 100 || out.Path[1] != 7.8 || out.Path[2] != 0 {
		t.Fatalf("observed asset path %+v", out)
	}
}

func TestActualCapitalUnavailableAndFutureFloor(t *testing.T) {
	zero := 0.0
	driver := &Result{}
	monthly := make([]float64, 25)
	monthly[0] = 70
	monthly[12] = -10
	setMonthlyPath(driver, monthly)
	rm, err := timedCostOfCapital(driver, .06, 20, []float64{.05}, &zero, true)
	if err != nil || math.Abs(rm.Scalars[0].Value-1.2/1.05) > 1e-13 || rm.Path[1] != 0 {
		t.Fatalf("future floor %+v %v", rm, err)
	}
	monthly[0] = 0
	setMonthlyPath(driver, monthly)
	if _, err := timedCostOfCapital(driver, .06, 20, []float64{.05}, &zero, true); err == nil {
		t.Fatal("nonpositive driver available")
	}
	monthly[0] = 70
	monthly[24] = 2
	setMonthlyPath(driver, monthly)
	if _, err := timedCostOfCapital(driver, .06, 20, []float64{.05}, &zero, true); err == nil || !strings.Contains(err.Error(), "nonzero terminal") {
		t.Fatalf("unbounded terminal: %v", err)
	}
}

func TestActualTerminalDeclaredFloor(t *testing.T) {
	monthly := make([]float64, 19)
	monthly[0] = 100
	monthly[12] = 30
	monthly[18] = -0.00003086784983352686
	driver := &Result{}
	setMonthlyPath(driver, monthly)
	zero := 0.0
	rm, err := timedCostOfCapital(driver, .06, 20, []float64{.05}, &zero, true)
	if _, err := timedCostOfCapital(driver, .06, 20, []float64{.05}, nil, true); err == nil {
		t.Fatal("negative terminal without declared floor supplied bounded capital")
	}
	if err != nil || rm.Path[len(rm.Path)-1] != 0 || driver.Path[len(driver.Path)-1] != monthly[18] {
		t.Fatalf("declared capital floor changed observed BEL or failed: %+v %v", rm, err)
	}
}

func TestActualMonthlyScalarEqualityAndUnavailableReason(t *testing.T) {
	a, b := &Result{}, &Result{}
	setMonthlyPath(a, []float64{100, 0})
	setMonthlyPath(b, []float64{-30, 0})
	out := &Result{Scalars: []runner.Scalar{{Value: 70}}}
	composePaths(out, rungraph.Inputs{"a": a, "b": b}, []string{"a", "b"})
	if out.Path[0] != 70 || out.MonthlyPath[0] != 70 {
		t.Fatalf("signed scalar/monthly/path disagree: %+v", out)
	}
	unavailablePath(b, "missing observed maturity")
	composePaths(out, rungraph.Inputs{"a": a, "b": b}, []string{"a", "b"})
	if out.Scalars[0].Value != 70 || out.PathNotComputed != "missing observed maturity" || out.Path != nil || out.PathMonths != nil || out.MonthlyPath != nil {
		t.Fatalf("temporal failure hid scalar or invented coverage: %+v", out)
	}
}

func TestActualAnnualAnchorsPreserveLegacyBits(t *testing.T) {
	cf := make([]float64, 43)
	spots := make([]float64, 44)
	for i := range cf {
		cf[i] = -float64((i*17)%23+1) / 7
	}
	for m := range spots {
		spots[m] = .017 + float64((m*7)%19)*.00037
	}
	pv, err := PVAtCurveSpread(cf, spots, .004)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := pvBELPath(cf, spots, .004, pv)
	if err != nil {
		t.Fatal(err)
	}
	monthly, err := pvMonthlyPath(cf, spots, .004, pv)
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m < len(monthly); m += 12 {
		if math.Float64bits(monthly[m]) != math.Float64bits(legacy[m/12]) {
			t.Fatalf("month%d changed legacy bits: %x != %x", m, math.Float64bits(monthly[m]), math.Float64bits(legacy[m/12]))
		}
	}
}

func TestActualTimingRejectsExplicitInvalidValues(t *testing.T) {
	for _, v := range []any{nil, 0, 1.0, true, []any{"actual"}, map[string]any{"actual": true}, "", "annual"} {
		if actual, why := actualPathTiming(map[string]any{"path_timing": v}); actual || why == "" {
			t.Fatalf("invalid explicit timing %T(%v) selected a method", v, v)
		}
	}
	if actual, why := actualPathTiming(nil); actual || why != "" {
		t.Fatal("absent opt-in did not preserve generic legacy")
	}
	if actual, why := actualPathTiming(map[string]any{"path_timing": "actual"}); !actual || why != "" {
		t.Fatal("valid actual timing rejected")
	}
}
