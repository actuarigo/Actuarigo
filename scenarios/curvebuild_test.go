package scenarios

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.12g, want %.12g (±%g)", what, got, want, tol)
	}
}

// The Smith-Wilson kernel, hand-checkable case: one liquid tenor, u = 10y,
// annual spot 3% there, UFR 4.2% (ω = ln 1.042), alpha fixed at 0.1.
// Expected values come from an independent implementation of the published
// formula (Wilson kernel with sinh, as in EIOPA's technical documentation of
// the risk-free rate term structure, §Smith-Wilson), the forward by a central
// difference of ln P:
//
//	t=5   P=0.868364625195406 f=0.029274191071237965
//	t=10  P=0.7440939148967249 f=0.03281203458938009
//	t=20  P=0.5190828109749673 f=0.03823082628251484
//	t=40  P=0.23371078346272783 f=0.0407576398187004
//
// No numeric worked example with stated inputs from the regulator's own
// documentation was available to this build: the match against a regulator's
// published curve is still to be done (an open item).
func TestSmithWilsonHandExample(t *testing.T) {
	omega := math.Log(1.042)
	u := 10.0
	f, err := swFitAlpha(omega, 0.1, []float64{u}, []float64{math.Pow(1.03, -u)})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ t, p, fwd float64 }{
		{5, 0.868364625195406, 0.029274191071237965},
		{10, 0.7440939148967249, 0.03281203458938009},
		{20, 0.5190828109749673, 0.03823082628251484},
		{40, 0.23371078346272783, 0.0407576398187004},
	} {
		near(t, "price", f.Price(c.t), c.p, 1e-12)
		near(t, "forward", f.Forward(c.t), c.fwd, 1e-8)
	}
}

func swCurve(t *testing.T) (*NamedCurve, *Snapshot) {
	t.Helper()
	p := writeMarket(t, `valuation_date: 2026-09-30
curves:
  - name: sw
    values: {1y: 0.030, 2y: 0.031, 5y: 0.033, 10y: 0.035, 20y: 0.036, 30y: 0.0365}
    extrapolation:
      method: smith_wilson
      last_liquid_point: 20y
      ultimate_forward_rate: 0.033
      convergence_point: 60y
      convergence_tolerance: 0.0001
  - name: ff
    values: {1y: 0.030, 2y: 0.031, 5y: 0.033, 10y: 0.035, 20y: 0.036}
    extrapolation: {method: flat_forward, last_liquid_point: 20y}
  - name: plain
    values: {1y: 0.030, 5y: 0.033, 10y: 0.035}
shocks:
  - {name: up, base: sw, kind: parallel, shift: 0.01}
  - {name: bt, base: plain, kind: by_tenor, shifts: {1y: 0.01, 10y: 0.005}}
  - {name: tw, base: plain, kind: twist, short: 0.02, long: -0.01, pivot: 10y}
  - {name: fl, base: plain, kind: parallel, shift: -0.05, floor: {absolute: 0.001}}
`)
	s, err := LoadSnapshot(p)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := s.Curve("sw")
	return c, s
}

func TestSmithWilsonFit(t *testing.T) {
	c, _ := swCurve(t)
	ex := c.Extrapolation
	base, _ := c.Spots()
	var months []int
	for _, tn := range c.Tenors {
		if tn.Months <= 240 {
			months = append(months, tn.Months)
		}
	}
	fit, err := FitSmithWilson(base[:241], months, ex.UltimateForwardRate, ex.ConvergenceMonths, ex.ConvergenceTolerance)
	if err != nil {
		t.Fatal(err)
	}
	if fit.Alpha < MinAlpha {
		t.Errorf("alpha %g below %g", fit.Alpha, MinAlpha)
	}
	omega := math.Log1p(ex.UltimateForwardRate)
	if g := math.Abs(fit.Forward(60) - omega); g > ex.ConvergenceTolerance+1e-9 {
		t.Errorf("forward at the convergence point is %g from the UFR, over %g", g, ex.ConvergenceTolerance)
	}
	for _, m := range months {
		want := math.Pow(1+base[m], -float64(m)/12)
		near(t, "price", fit.Price(float64(m)/12), want, 1e-10)
	}
	// smallest alpha: a bit less misses the tolerance (unless at the floor)
	if fit.Alpha > MinAlpha+1e-9 {
		smaller, _ := swFitAlpha(omega, fit.Alpha*0.99, fit.u, fit.priceAt())
		if math.Abs(smaller.Forward(60)-omega) <= ex.ConvergenceTolerance {
			t.Error("a smaller alpha also meets the tolerance")
		}
	}
	// SpotsTo carries the extension; the liquid part is the curve's own
	sp, err := c.SpotsTo(720)
	if err != nil {
		t.Fatal(err)
	}
	if len(sp) != 721 {
		t.Fatalf("%d spots", len(sp))
	}
	near(t, "liquid spot", sp[100], base[100], 0)
	near(t, "extended spot", sp[600], math.Pow(fit.Price(50), -1.0/50)-1, 1e-12)
}

func (f *SmithWilson) priceAt() []float64 {
	p := make([]float64, len(f.u))
	for i, u := range f.u {
		p[i] = f.Price(u)
	}
	return p
}

func TestFlatForwardIsTheGeneratorRule(t *testing.T) {
	p := writeMarket(t, `valuation_date: 2026-09-30
curves:
  - name: ff
    values: {1y: 0.030, 5y: 0.035, 10y: 0.04}
    extrapolation: {method: flat_forward, last_liquid_point: 10y}
`)
	s, err := LoadSnapshot(p)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := s.Curve("ff")
	sp, err := c.SpotsTo(240)
	if err != nil {
		t.Fatal(err)
	}
	base, _ := c.Spots()
	d := Discounts(base, 240) // the generator's discounts: flat forward past the last term
	for m := 1; m <= 240; m++ {
		near(t, "spot", math.Pow(1+sp[m], -float64(m)/12), d[m], 1e-14)
	}
	// the last one-month forward holds
	f := func(m int) float64 { return d[m-1]/d[m] - 1 }
	near(t, "forward", f(200), f(121), 1e-14)
}

func TestShockKinds(t *testing.T) {
	_, s := swCurve(t)
	plain, _ := s.Curve("plain")
	base, _ := plain.Spots()
	get := func(name string) []float64 {
		sp, order, err := s.ShockedSpots(name, 0)
		if err != nil {
			t.Fatal(err)
		}
		if order != "after extrapolation" {
			t.Errorf("%s order %q", name, order)
		}
		return sp
	}
	bt := get("bt") // by hand: 1y +0.01, 10y +0.005, linear between (5y: +0.01 − 0.005·48/108)
	near(t, "bt 6m", bt[6]-base[6], 0.01, 1e-15)
	near(t, "bt 12m", bt[12]-base[12], 0.01, 1e-15)
	near(t, "bt 60m", bt[60]-base[60], 0.01-0.005*48.0/108, 1e-15)
	near(t, "bt 120m", bt[120]-base[120], 0.005, 1e-15)
	tw := get("tw") // 0.02 at 0, −0.01 at 10y: at 5y 0.005, at 10y −0.01
	near(t, "tw 60m", tw[60]-base[60], 0.005, 1e-15)
	near(t, "tw 120m", tw[120]-base[120], -0.01, 1e-15)
	fl := get("fl") // −5% with a floor of 0.001
	for m := 1; m < len(fl); m++ {
		near(t, "floor", fl[m], 0.001, 1e-15)
	}
	// parallel on a curve with extrapolation shocks before it
	up, order, err := s.ShockedSpots("up", 720)
	if err != nil || order != "before extrapolation" {
		t.Fatalf("%v %q", err, order)
	}
	sw, _ := s.Curve("sw")
	b, _ := sw.Spots()
	near(t, "up liquid", up[100], b[100]+0.01, 1e-15)
	if _, _, err := s.ShockedSpots("nope", 0); err == nil {
		t.Error("unknown shock accepted")
	}
}

func TestShockKeysChecked(t *testing.T) {
	for _, bad := range []string{
		"{name: x, base: c, kind: parallel}",
		"{name: x, base: c, kind: parallel, shift: 0.01, extra: 1}",
		"{name: x, base: c, kind: by_tenor, shifts: {abc: 1}}",
		"{name: x, base: c, kind: twist, short: 0.01, long: 0.02}",
		"{name: x, base: c, kind: parallel, shift: 0.01, floor: {bad: 1}}",
	} {
		p := writeMarket(t, "valuation_date: 2026-09-30\ncurves:\n  - {name: c, values: {1y: 0.03}}\nshocks:\n  - "+bad+"\n")
		if _, err := LoadSnapshot(p); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	p := writeMarket(t, "valuation_date: 2026-09-30\ncurves:\n  - {name: c, values: {1y: 0.03}}\nshocks:\n  - {name: x, base: c, kind: cube}\n")
	if _, err := LoadSnapshot(p); err == nil || !strings.Contains(err.Error(), "parallel") {
		t.Errorf("kinds known message: %v", err)
	}
}

func TestExtrapolationKeysChecked(t *testing.T) {
	for _, bad := range []string{
		"{method: smith_wilson, last_liquid_point: 5y, convergence_point: 60y, convergence_tolerance: 0.0001}", // no UFR
		"{method: smith_wilson, last_liquid_point: 5y, ultimate_forward_rate: 0.03, convergence_point: 2y, convergence_tolerance: 0.0001}",
		"{method: smith_wilson, last_liquid_point: 7y, ultimate_forward_rate: 0.03, convergence_point: 60y, convergence_tolerance: 0.0001}",
		"{method: flat_forward, last_liquid_point: 5y, ultimate_forward_rate: 0.03}",
		"{method: other, last_liquid_point: 5y}",
	} {
		p := writeMarket(t, "valuation_date: 2026-09-30\ncurves:\n  - name: c\n    values: {1y: 0.03, 5y: 0.031, 10y: 0.032}\n    extrapolation: "+bad+"\n")
		if _, err := LoadSnapshot(p); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestRollForward(t *testing.T) {
	_, s := swCurve(t)
	c, _ := s.Curve("plain")
	spots, _ := c.Spots()
	r := RollForward(spots, 12)
	// 1y spot of the rolled curve = the 1y forward in 1y from the base
	d := Discounts(spots, len(spots)+12)
	want := math.Pow(d[24]/d[12], -1.0) - 1
	near(t, "1y in 1y", r[12], want, 1e-14)
	near(t, "same via spots", r[12], math.Pow((1+spots[24])*(1+spots[24])/(1+spots[12]), 1)-1, 1e-12)
	if z := RollForward(spots, 0); z[60] != spots[60] && math.Abs(z[60]-spots[60]) > 1e-14 {
		t.Error("roll 0 moves the curve")
	}
}

func TestWriteScenarioSet(t *testing.T) {
	_, s := swCurve(t)
	dir := t.TempDir()
	names := []string{"sw", "up", "bt"}
	set, err := WriteScenarioSet(s, names, 24, dir, SetOptions{Name: "market"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := LoadInterestRates(set.Layout)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Scenarios) != 3 || len(r.Scenarios[0].Rates) != 1 {
		t.Fatalf("%d scenarios, %d rows: held level writes month 0 only", len(r.Scenarios), len(r.Scenarios[0].Rates))
	}
	for k, n := range names {
		want, _, err := func() ([]float64, string, error) {
			if k == 0 {
				sp, err := mustCurve(t, s, "sw").SpotsTo(set.Tenors[len(set.Tenors)-1].Months)
				return sp, "", err
			}
			return s.ShockedSpots(n, set.Tenors[len(set.Tenors)-1].Months)
		}()
		if err != nil {
			t.Fatal(err)
		}
		for _, month := range []int{0, 7, 24} {
			got, err := AnnualSpots(r.Tenors, r.Scenarios[k].Rates[min(month, len(r.Scenarios[k].Rates)-1)], r.Rates)
			if err != nil {
				t.Fatal(err)
			}
			for _, tn := range r.Tenors {
				near(t, n+" "+tn.Label, got[tn.Months], want[tn.Months], 1e-12)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "market.csv")); err != nil {
		t.Error(err)
	}
	// deterministic bytes
	a, _ := os.ReadFile(set.Data)
	dir2 := t.TempDir()
	set2, _ := WriteScenarioSet(s, names, 24, dir2, SetOptions{Name: "market"})
	b, _ := os.ReadFile(set2.Data)
	if string(a) != string(b) {
		t.Error("two writes differ")
	}
}

func mustCurve(t *testing.T, s *Snapshot, n string) *NamedCurve {
	c, err := s.Curve(n)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestWriteScenarioSetRoll(t *testing.T) {
	_, s := swCurve(t)
	set, err := WriteScenarioSet(s, []string{"plain"}, 36, t.TempDir(), SetOptions{Roll: RollForwardMode})
	if err != nil {
		t.Fatal(err)
	}
	r, err := LoadInterestRates(set.Layout)
	if err != nil {
		t.Fatal(err)
	}
	c := mustCurve(t, s, "plain")
	base, _ := c.Spots()
	d := Discounts(base, 200)
	for _, month := range []int{0, 12, 36} {
		got, _ := AnnualSpots(r.Tenors, r.Scenarios[0].Rates[month], r.Rates)
		near(t, "rolled 12m", got[12], math.Pow(d[month+12]/d[month], -1.0)-1, 1e-12)
	}
	if _, err := WriteScenarioSet(s, []string{"missing"}, 12, t.TempDir(), SetOptions{}); err == nil {
		t.Error("unknown name accepted")
	}
}

// A written scenario file carries exactly the curves' own tenors, each the
// built spot at that tenor, whatever the horizon (VB01_13a,
// decision): a held-level scenario is one row, which the engine's reader
// repeats at every month; roll: forward writes a row per month at the same
// tenors.
func TestWriteScenarioSetCurveTenors(t *testing.T) {
	_, s := swCurve(t)
	c := mustCurve(t, s, "sw")
	var want []int
	for _, tn := range c.Tenors {
		want = append(want, tn.Months)
	}
	for _, horizon := range []int{0, 24, 400} {
		set, err := WriteScenarioSet(s, []string{"sw"}, horizon, t.TempDir(), SetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, tn := range set.Tenors {
			got = append(got, tn.Months)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("horizon %d: tenors %v, want the curve's %v", horizon, got, want)
		}
		spots, err := c.SpotsTo(want[len(want)-1])
		if err != nil {
			t.Fatal(err)
		}
		r, err := LoadInterestRates(set.Layout)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(r.Scenarios[0].Rates); n != 1 {
			t.Fatalf("horizon %d: %d rows, want month 0 only", horizon, n)
		}
		for _, month := range []int{0, 1, 100, 1800} {
			for i, tn := range r.Tenors {
				if got := r.Rate(1, month, i); got != spots[tn.Months] {
					t.Fatalf("horizon %d month %d tenor %s: %v, want the built spot %v", horizon, month, tn.Label, got, spots[tn.Months])
				}
			}
		}
	}
	// roll: forward, a row per month at the curve's tenors.
	set, err := WriteScenarioSet(s, []string{"sw"}, 36, t.TempDir(), SetOptions{Roll: RollForwardMode})
	if err != nil {
		t.Fatal(err)
	}
	r, err := LoadInterestRates(set.Layout)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tenors) != len(want) || len(r.Scenarios[0].Rates) != 37 {
		t.Errorf("forward: %d tenors, %d rows; want %d and 37", len(r.Tenors), len(r.Scenarios[0].Rates), len(want))
	}
}
