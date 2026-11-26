package assets

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/numeric"
	"github.com/actuarigo/actuarigo/scenarios"
)

// projectAt projects c scaled by s with the liability stream liab, as a
// solve does.
func projectAt(t *testing.T, c *Config, s float64, liab []float64) *Result {
	t.Helper()
	r, err := Project(c.Scale(s), Options{ValuationDate: c.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, Unscaled: true, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// setOpts is one projection option per liability stream.
func setOpts(c *Config, liabs ...[]float64) []Options {
	out := make([]Options, len(liabs))
	for k, l := range liabs {
		out[k] = Options{ValuationDate: c.ValuationDate, Months: len(l), LiabilityCashFlow: l}
	}
	return out
}

func repeatConfig(c *Config, n int) []*Config {
	out := make([]*Config, n)
	for k := range out {
		out[k] = c
	}
	return out
}

// TestCollarClosedForm: liabilities 100 at month 12, one zero-coupon bond
// paying 1,000 at month 12, cash 0%, discounted at the earned rate (0: a
// zero-coupon bond priced at par on a zero curve earns nothing). At scale s
// the portfolio is worth A = 1,000 s every month before 12 and 1,000 s −
// 100 after month 12's flows, so max_t −V(t) = 100 − A, unfloored (negative
// above A = 100), and R = A + 100 − A = 100 for every A. The solve
// settles at an A within 2% of R = 100: the search starts from the
// portfolio as held (1,000) and comes down, so from above.
func TestCollarClosedForm(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	liab := flowAt(12, map[int]float64{12: -100})
	col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault}
	if err := col.prepare([]*Config{c}, setOpts(c, liab)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ s, want float64 }{{0.05, 50}, {0.1, 0}, {0.2, -100}} {
		g, err := col.GPVAD(0, projectAt(t, c, tc.s, liab))
		if err != nil || math.Abs(g-tc.want) > 1e-9 {
			t.Errorf("s = %v: GPVAD (unfloored) %v (%v), want %v", tc.s, g, err, tc.want)
		}
	}
	res, err := SolveSet([]*Config{c}, setOpts(c, liab), col)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled {
		t.Fatalf("not settled: %s", res.Reason)
	}
	a := res.StartMarketValue
	if math.Abs(res.Reserve-100) > 1e-9 || !(a >= 98-1e-9 && a <= 102+1e-9) || math.Abs(a-res.Reserve) > 0.02*res.Reserve {
		t.Errorf("A = %v, R = %v: want R = 100 and A within 2%% of it", a, res.Reserve)
	}
	if len(res.PerScenario) != 1 || res.PerScenario[0] != res.Reserve || res.Binding.Scenario != 0 {
		t.Errorf("per scenario %v, binding %+v", res.PerScenario, res.Binding)
	}
}

// TestCollarMidTermDeficiency: the liability of 100 falls at month 6,
// before the bond matures at month 12; cash borrows at 5% a year. At s =
// 0.1 (A = 100): month 6 borrows 100; the debt grows at 1.05^(1/12) a month
// for months 7 to 12, to 100 × 1.05^(1/2) = 102.4695 at the end of month
// 12, when the bond pays 100. The bond is worth 100 at every month before
// (a zero curve), so V(t) = 100 − 100 × 1.05^((t−6)/12) for t = 6..11 and
// 100 − 102.4695 at month 12: the greatest deficiency is at month 12,
// GPVAD = 100 × (1.05^(1/2) − 1) = 2.4695, undiscounted (a flat 0% snapshot
// curve). The solve settles with R = 100 × 1.05^(1/2): GPVAD = 102.4695 − A
// for any A below it.
func TestCollarMidTermDeficiency(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\ncash: {borrowing_rate: 0.05}\n")
	liab := flowAt(12, map[int]float64{6: -100})
	zero, err := CurveDiscount(flatSnapshotCurve("zero", 0), 12)
	if err != nil {
		t.Fatal(err)
	}
	col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero}
	if err := col.prepare([]*Config{c}, setOpts(c, liab)); err != nil {
		t.Fatal(err)
	}
	want := 100 * (math.Sqrt(1.05) - 1)
	if g, err := col.GPVAD(0, projectAt(t, c, 0.1, liab)); err != nil || math.Abs(g-want) > 1e-9 {
		t.Errorf("GPVAD %v (%v), want %v", g, err, want)
	}
	res, err := SolveSet([]*Config{c}, setOpts(c, liab), col)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled || math.Abs(res.Reserve-100*math.Sqrt(1.05)) > 1e-6 || math.Abs(res.StartMarketValue-res.Reserve) > 0.02*res.Reserve {
		t.Errorf("settled %v (%s): A = %v, R = %v, want R = %v", res.Settled, res.Reason, res.StartMarketValue, res.Reserve, 100*math.Sqrt(1.05))
	}
}

// flatRates is an interest rate scenario file of one scenario, every
// tenor at rate in every month.
func flatRates(rate float64) *scenarios.InterestRates {
	rows := make([][]float64, 13)
	for t := range rows {
		rows[t] = []float64{rate, rate}
	}
	return &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "1y", Months: 12}, {Label: "5y", Months: 60}},
		Rates: scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual}, Scenarios: []scenarios.Scenario{{Number: 1, Rates: rows}}}
}

// flatSnapshotCurve is a snapshot curve at rate for every term.
func flatSnapshotCurve(name string, rate float64) *scenarios.NamedCurve {
	return &scenarios.NamedCurve{Name: name, StartingCurve: scenarios.StartingCurve{
		Tenors: []scenarios.Tenor{{Label: "1y", Months: 12}, {Label: "10y", Months: 120}}, Values: []float64{rate, rate},
		Rates: scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual}}}
}

// TestCollarDiscounts: one fixture, three discount paths. A zero-coupon
// bond of 1,000 × 0.05 = 50 matures at month 6 into a liability of 100 the
// same month; cash borrows at 5%, so the debt of 50 grows to 50 ×
// 1.05^((t−6)/12) at month t ≥ 6, and the portfolio is above 0 before
// month 6. PV(−V(t)) = 50 × 1.05^((t−6)/12) × D(t), largest at month 12
// for every discount below 5%:
//
//   - earned_rate: refused: from month 7 the portfolio is a debt, its
//     earned-rate base −50 is not positive, so there is no earned rate to
//     discount at (no substitute rate is read);
//   - scenario_column {tenor: 5y, factor: 0.5, spread: 0.01} on a flat 4%
//     file: 0.5 × 4% + 1% = 3%, D(12) = 1/1.03: GPVAD = 50 × 1.05^(1/2) / 1.03;
//   - curve: a flat 2% snapshot curve: D(12) = 1/1.02.
//
// A collar without discount is refused.
func TestCollarDiscounts(t *testing.T) {
	c := solveFixture(t, "Z1,,fixed,1000,1000,1000,0,1,2026-07-31,,,,,,,\n", "", "strategy: none\ncash: {borrowing_rate: 0.05}\n")
	liab := flowAt(12, map[int]float64{6: -100})
	r := projectAt(t, c, 0.05, liab)
	withRates := *c
	withRates.InterestRates, withRates.Scenario = flatRates(0.04), 1
	cd, err := CurveDiscount(flatSnapshotCurve("flat2", 0.02), 12)
	if err != nil {
		t.Fatal(err)
	}
	debt := 50 * math.Sqrt(1.05)
	for _, tc := range []struct {
		d    Discount
		cfg  *Config
		want float64
	}{
		{Discount{Kind: DiscountEarnedRate}, c, -1}, // refused
		{Discount{Kind: DiscountScenarioColumn, Column: scenarios.RateSource{Tenor: "5y", Scalar: 0.5, Spread: 0.01}}, &withRates, debt / 1.03},
		{cd, c, debt / 1.02},
	} {
		col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: tc.d, EarnedBaseShare: CollarEarnedBaseShareDefault}
		if err := col.prepare([]*Config{tc.cfg}, setOpts(c, liab)); err != nil {
			t.Fatal(err)
		}
		if tc.want < 0 {
			var ue *unsettledError
			if _, err := col.GPVAD(0, r); !errors.As(err, &ue) || !strings.Contains(ue.reason, "month 7: the portfolio's earned-rate base -50 is not positive") {
				t.Errorf("%s: %v, want the base at month 7 refused", tc.d.Kind, err)
			}
			continue
		}
		if g, err := col.GPVAD(0, r); err != nil || math.Abs(g-tc.want) > 1e-9 {
			t.Errorf("%s: GPVAD %v (%v), want %v", tc.d.Kind, g, err, tc.want)
		}
	}
	_, err = SolveSet([]*Config{c}, setOpts(c, liab), &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}})
	if err == nil || !strings.Contains(err.Error(), "discount is required") {
		t.Errorf("a collar without discount: %v", err)
	}
	_, err = SolveSet([]*Config{c}, setOpts(c, liab), &Collar{Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault})
	if err == nil || !strings.Contains(err.Error(), "no default") {
		t.Errorf("a collar without width: %v", err)
	}
	// The discount choice is in the solve's key; the overlay's hash too.
	k1 := SolveKey(&Collar{Width: 0.02, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault}, nil)
	k2 := SolveKey(&Collar{Width: 0.02, Discount: cd}, nil)
	if k1 == k2 || !strings.Contains(k2, "flat2") || !strings.Contains(k1, "asset_overlay none") {
		t.Errorf("keys %q and %q", k1, k2)
	}
}

// TestCollarCTE: ten scenarios, the same bond (1,000 at month 12) and cash
// at 0%, scenario k's liability 10k at month 12. Scenario k's GPVAD is
// 10k − A, unfloored (VB01_12d), so its reserve is R_k = 10k at every A,
// and CTE70 (the mean of the three largest) is 90 whatever A is. The collar
// (2%) holds for A from 88.2 to 91.8; the answer is within it. (With
// GPVAD floored at 0, VB01_3b, R_k was max(A, 10k) and the answer A 97.91,
// R 98.61.)
func TestCollarCTE(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	var liabs [][]float64
	for k := 1; k <= 10; k++ {
		liabs = append(liabs, flowAt(12, map[int]float64{12: -10 * float64(k)}))
	}
	col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticCTE, Level: 0.70}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault}
	res, err := SolveSet(repeatConfig(c, 10), setOpts(c, liabs...), col)
	if err != nil {
		t.Fatal(err)
	}
	a := res.StartMarketValue
	if !res.Settled {
		t.Fatalf("not settled: %s", res.Reason)
	}
	if math.Abs(res.Reserve-90) > 1e-9 || math.Abs(a-res.Reserve) > 0.02*res.Reserve {
		t.Errorf("A = %v, R = %v (want 90)", a, res.Reserve)
	}
	if len(res.PerScenario) != 10 || res.Binding.Scenario != 9 {
		t.Errorf("per scenario %v, binding %+v", res.PerScenario, res.Binding)
	}
	for k, r := range res.PerScenario {
		if math.Abs(r-10*float64(k+1)) > 1e-9 {
			t.Errorf("scenario %d: R = %v, want %v", k+1, r, 10*(k+1))
		}
	}
	// A statistic none over a set is refused.
	if _, err := SolveSet(repeatConfig(c, 10), setOpts(c, liabs...), &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault}); err == nil {
		t.Error("statistic none over 10 scenarios accepted")
	}
}

// TestSufficiency: the requirement is the run-off's every-month condition:
// one bond of 1,000 at month 12 and a liability of 100 at month 12 need A =
// 100. Held 90: additional 10, not sufficient; held 110: 0, sufficient.
func TestSufficiency(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	liab := flowAt(12, map[int]float64{12: -100})
	for _, tc := range []struct {
		held, additional float64
		sufficient       bool
	}{{90, 10, false}, {110, 0, true}} {
		res, err := SolveSet([]*Config{c}, setOpts(c, liab), Sufficiency{Held: tc.held, Statistic: Statistic{Kind: StatisticNone}})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Settled || math.Abs(res.Required-100) > runOffTolerance || math.Abs(res.Additional-tc.additional) > runOffTolerance || res.Sufficient != tc.sufficient {
			t.Errorf("held %v: settled %v (%s), required %v, additional %v, sufficient %v", tc.held, res.Settled, res.Reason, res.Required, res.Additional, res.Sufficient)
		}
	}
}

// TestRunOffSet: per-scenario run-off solves then the max; the binding
// scenario is the argmax.
func TestRunOffSet(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	liabs := [][]float64{flowAt(12, map[int]float64{12: -50}), flowAt(12, map[int]float64{12: -100}), flowAt(12, map[int]float64{12: -70})}
	res, err := SolveSet(repeatConfig(c, 3), setOpts(c, liabs...), RunOffSet{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled || res.Binding.Scenario != 1 || math.Abs(res.StartMarketValue-100) > runOffTolerance || math.Abs(res.Scale-0.1) > 1e-9 {
		t.Fatalf("settled %v (%s), binding %+v, A %v, s %v", res.Settled, res.Reason, res.Binding, res.StartMarketValue, res.Scale)
	}
	for k, want := range []float64{50, 100, 70} {
		if math.Abs(res.PerScenario[k]-want) > runOffTolerance {
			t.Errorf("scenario %d: %v, want %v", k+1, res.PerScenario[k], want)
		}
	}
	// A scenario with net inflows in every month needs no starting assets
	// (VB01_11f): it settles at 0 and counts as 0 in the max, which is the
	// other scenarios'.
	in := make([]float64, 12)
	for m := range in {
		in[m] = 50
	}
	res, err = SolveSet(repeatConfig(c, 2), setOpts(c, liabs[1], in), RunOffSet{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled || res.Binding.Scenario != 0 || math.Abs(res.StartMarketValue-100) > runOffTolerance || res.PerScenario[1] != 0 {
		t.Errorf("base and net inflows: settled %v (%s), binding %+v, A %v", res.Settled, res.Reason, res.Binding, res.StartMarketValue)
	}
	// Sufficiency maps the same scenario to a requirement of 0.
	sres, err := SolveSet(repeatConfig(c, 2), setOpts(c, in, in), Sufficiency{Held: 0, Statistic: Statistic{Kind: StatisticMax}})
	if err != nil {
		t.Fatal(err)
	}
	if !sres.Settled || sres.Required != 0 || !sres.Sufficient {
		t.Errorf("sufficiency on net inflows: settled %v (%s), required %v, sufficient %v", sres.Settled, sres.Reason, sres.Required, sres.Sufficient)
	}
	// The run-off's refusal of borrowing holds over a set.
	b := solveFixture(t, zero12, "", "strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow}\ncash: {rate: 0.01}\n")
	if _, err := SolveSet(repeatConfig(b, 3), setOpts(b, liabs...), RunOffSet{}); err == nil || !strings.Contains(err.Error(), errRunOffBorrows) {
		t.Errorf("borrowing over a set: %v", err)
	}
}

// TestSolveOverlay (carried from VB01_2h): an overlay with higher default
// rates than the segment's own raises the run-off's required starting
// assets against the same solve without it.
func TestSolveOverlay(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	liab := flowAt(12, map[int]float64{12: -500})
	ov, err := LoadOverlay(writeOverlay(t, t.TempDir(), "replace:\n  defaults: {method: par_decrement, rate: 0.05}\n"))
	if err != nil {
		t.Fatal(err)
	}
	in := SolveInput{Config: c, Options: Options{ValuationDate: c.ValuationDate, Months: 12, LiabilityCashFlow: liab}, Target: RunOff{}}
	plain, err := Solve(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Overlay = ov
	over, err := Solve(in)
	if err != nil {
		t.Fatal(err)
	}
	if !plain.Settled || !over.Settled || !(over.StartMarketValue > plain.StartMarketValue) {
		t.Errorf("without the overlay %v (%v), with it %v (%v): want more with it", plain.StartMarketValue, plain.Settled, over.StartMarketValue, over.Settled)
	}
	if c.DefaultRate != 0 || c.DefaultMethod != "haircut" {
		t.Errorf("the config changed: %v %v", c.DefaultRate, c.DefaultMethod)
	}
	if SolveKey(single{RunOff{}}, ov) == SolveKey(single{RunOff{}}, nil) {
		t.Error("the overlay's hash is not in the solve key")
	}
}

// TestCollarEarnedRateBase is the near-zero earned-rate base (QA probe):
// one bond of 1,000 at 6% (semiannual) maturing at month 24, cash at 1%,
// borrowing at 5%, strategy none; liabilities L at month 6 and 20 at month
// 12. At s = 1 month 6's coupon of 30 and the liability leave cash at
// 30 − L, so month 7's earned-rate base (book value plus cash: cash earns)
// is 1,030 − L: 0.1, about 0 and −0.1. None of these can be discounted at
// the earned rate: the collar's value at s = 1 says so, naming the scenario
// and month. The solve reads that as too few assets and tries more: it
// settles on starting assets whose earned-rate base is above the floor in
// every month, never on an R read through a factor of a base near 0. With
// a floor no scale clears (a base of 99.9% of the starting assets in every
// month) it ends unsettled with the reason.
func TestCollarEarnedRateBase(t *testing.T) {
	c := solveFixture(t, "B1,,fixed,1000,1000,1000,0.06,2,2028-01-31,,,,,,,\n", "", "strategy: none\ncash: {rate: 0.01, borrowing_rate: 0.05}\n")
	for _, l := range []float64{1029.9, 1030.0, 1030.1} {
		liab := flowAt(24, map[int]float64{6: -l, 12: -20})
		col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault}
		if err := col.prepare([]*Config{c}, setOpts(c, liab)); err != nil {
			t.Fatal(err)
		}
		r := projectAt(t, c, 1, liab)
		if base := r.EarnedRateBase(6); math.Abs(base-(1030-l)) > 0.05 {
			t.Fatalf("L = %v: month 7's base %v, want about %v", l, base, 1030-l)
		}
		_, err := col.Value([]*Result{r}, [][]float64{liab})
		var ue *unsettledError
		if !errors.As(err, &ue) || !strings.Contains(ue.reason, "scenario 1 of the set, month 7") || !strings.Contains(ue.reason, "earned-rate base") {
			t.Errorf("L = %v: value at s = 1: %v, want the earned-rate base refused at month 7", l, err)
		}
		res, err := SolveSet([]*Config{c}, setOpts(c, liab), col)
		if err != nil {
			t.Fatalf("L = %v: %v", l, err)
		}
		if !res.Settled || !col.within(res.StartValue, res.Reserve) || !(res.StartValue > 1030) {
			t.Fatalf("L = %v: settled %v (A = %v, R = %v), reason %q: want settled on more than the 1,030 the month 6 liability takes", l, res.Settled, res.StartValue, res.Reserve, res.Reason)
		}
		for mo := 0; mo < res.Result.Len(); mo++ {
			if base := res.Result.EarnedRateBase(mo); !(base > CollarEarnedBaseShareDefault*res.StartValue) {
				t.Errorf("L = %v: month %d's earned-rate base %v at the answer is not above the floor", l, mo+1, base)
			}
		}
		never := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: 0.999}
		res, err = SolveSet([]*Config{c}, setOpts(c, liab), never)
		if err != nil {
			t.Fatalf("L = %v: %v", l, err)
		}
		if res.Settled || !strings.Contains(res.Reason, "earned-rate base") || !strings.Contains(res.Reason, "scenario_column or curve") {
			t.Errorf("L = %v, a floor no scale clears: settled %v, reason %q: want unsettled on the earned-rate base", l, res.Settled, res.Reason)
		}
	}
}

// TestCollarLevelPremiumBlock is the shape the earned-rate collar could
// not solve when its search started from no portfolio (US4 open question
// 13): net outflows in the months before each annual premium, premiums
// above the claims for years, and the claims that need the assets late. One
// bond of 1,000 at 6% maturing at month 60, cash at 1%, borrowing at 5%;
// 4 a month out, 60 in at the end of each year, and 700 out at month 54.
// With no assets the undiscounted deficiency is small beside the reserve
// until month 54, and a portfolio that small is spent by month 3. The solve
// starts from the 1,000 held and settles, with every month's earned-rate
// base above the floor; held at 5,000 or at 50 it settles on the same
// reserve to within the collar.
func TestCollarLevelPremiumBlock(t *testing.T) {
	flows := map[int]float64{}
	for m := 1; m <= 60; m++ {
		flows[m] = -4
		if m%12 == 0 {
			flows[m] += 60
		}
	}
	flows[54] -= 700
	liab := flowAt(60, flows)
	var first float64
	for i, par := range []string{"1000", "5000", "50"} {
		c := solveFixture(t, "B1,,fixed,"+par+","+par+","+par+",0.06,2,2031-01-31,,,,,,,\n", "", "strategy: none\ncash: {rate: 0.01, borrowing_rate: 0.05}\n")
		col := &Collar{Low: 0.98, High: 1.02, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault}
		res, err := SolveSet([]*Config{c}, setOpts(c, liab), col)
		if err != nil {
			t.Fatal(err)
		}
		if !res.Settled || !col.within(res.StartValue, res.Reserve) || !(res.Reserve > 100) {
			t.Fatalf("held %s: settled %v (A = %v, R = %v), reason %q", par, res.Settled, res.StartValue, res.Reserve, res.Reason)
		}
		for mo := 0; mo < res.Result.Len(); mo++ {
			if base := res.Result.EarnedRateBase(mo); !(base > CollarEarnedBaseShareDefault*res.StartValue) {
				t.Errorf("held %s: month %d's earned-rate base %v at the answer is not above the floor", par, mo+1, base)
			}
		}
		if i == 0 {
			first = res.Reserve
		} else if math.Abs(res.Reserve-first) > 0.04*first {
			t.Errorf("held %s: reserve %v, held 1,000: %v: want the same to within the collar", par, res.Reserve, first)
		}
		t.Logf("held %s: A = %.2f, R = %.2f, scale %.4f, %d iterations", par, res.StartValue, res.Reserve, res.Scale, res.Iterations)
	}
}

// TestCollarStartValues: the collar's A is one number for the set, so a
// set whose scenarios start from different portfolio values ends unsettled.
// The values are the collar's basis: market values 1,000 and 1,001 differ
// at market and are the same book value 1,000; book values 1,000 and 999
// differ at book.
func TestCollarStartValues(t *testing.T) {
	c1 := solveFixture(t, zero12, "", "strategy: none\n")
	c2 := solveFixture(t, "Z1,,fixed,1000,1000,1001,0,1,2027-01-31,,,,,,,\n", "", "strategy: none\n")
	c3 := solveFixture(t, "Z1,,fixed,1000,999,1000,0,1,2027-01-31,,,,,,,\n", "", "strategy: none\n")
	liab := flowAt(12, map[int]float64{12: -100})
	zero, err := CurveDiscount(flatSnapshotCurve("zero", 0), 12)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		basis   string
		other   *Config
		settled bool
	}{{ValueMarket, c2, false}, {ValueBook, c2, true}, {ValueBook, c3, false}} {
		col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticCTE, Level: 0.5}, Discount: zero, Basis: tc.basis}
		res, err := SolveSet([]*Config{c1, tc.other}, setOpts(c1, liab, liab), col)
		if err != nil {
			t.Fatal(err)
		}
		if res.Settled != tc.settled || !tc.settled && !strings.Contains(res.Reason, "scenario 2 of the set starts from") {
			t.Errorf("%s: settled %v, reason %q: want settled %v", tc.basis, res.Settled, res.Reason, tc.settled)
		}
	}
}

// TestCollarEarnedRatePositive (VB01_11f): the earned-rate discount where
// the portfolio earns a positive rate and its earned-rate base stays above
// the floor, hand-checked on three scenarios. Each scenario's portfolio is
// a zero-coupon bond B = 30 maturing at month 1 (at par on the zero curve:
// it earns nothing) and cash C = 120 earning an annual rate i, monthly
// m = (1+i)^(1/12) − 1; one liability L falls at month n ≥ 2, the last
// month of the scenario, below what the portfolio has grown to (at the
// collar's answer the binding scenario ends at 0, with no month after it
// whose base would be 0). Month 1 earns r1 = Cm/(B+C) on B+C and ends
// at W = C(1+m) + B, all cash; from month 2 the earned rate is m. So
// V(t) = W(1+m)^(t−1) before month n and (W(1+m)^(n−1) − L)(1+m)^(t−n)
// from it, and the discount factor of month t is (1+r1)^−1 (1+m)^−(t−1):
// PV(−V(t)) is −W/(1+r1) before month n and that plus L/((1+r1)(1+m)^(n−1))
// from it. W/(1+r1) = B+C = A, the starting assets, so
//
//	GPVAD = L/((1+r1)(1+m)^(n−1)) − A
//
// (negative: the portfolio is above 0 in every month). The base, the
// portfolio at the start of each month, stays above the floor (0.1% of A).
// Scaling scales B and C alike (r1 unchanged), so at starting assets A the
// reserve is R = A + CTE70_k (P_k − A), P_k = L_k/((1+r1_k)(1+m_k)^(n_k−1)),
// and the collar over the three settles within 2% of it. GPVAD is
// unfloored (VB01_12d): R_k = A + P_k − A = P_k, so R = CTE70_k P_k at
// every A (about 145.75, as with the floor of VB01_3b, whose tail had no
// negative GPVAD at the answer; the answer A moves within the collar, from
// about 145.74 to 147.82, as the value above the collar is now
// A − (1 + width) R).
func TestCollarEarnedRatePositive(t *testing.T) {
	const b0, c0 = 30.0, 120.0
	cases := []struct {
		rate, liab float64
		month      int
	}{{0.02, 100, 6}, {0.04, 150, 9}, {0.06, 80, 3}}
	cfgs := make([]*Config, len(cases))
	opts := make([]Options, len(cases))
	for k, tc := range cases {
		cfgs[k] = solveFixture(t, "Z1,,fixed,30,30,30,0,1,2026-02-28,,,,,,,\n", "", "strategy: none\ncash: {rate: "+strconv.FormatFloat(tc.rate, 'g', -1, 64)+"}\n")
		opts[k] = Options{ValuationDate: cfgs[k].ValuationDate, Months: tc.month, LiabilityCashFlow: flowAt(tc.month, map[int]float64{tc.month: -tc.liab}), OpeningCash: c0}
	}
	col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticCTE, Level: 0.7}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault}
	if err := col.prepare(cfgs, opts); err != nil {
		t.Fatal(err)
	}
	pvs := make([]float64, len(cases))
	for k, tc := range cases {
		o := opts[k]
		o.Unscaled, o.MarketValues = true, true
		r, err := Project(cfgs[k], o)
		if err != nil {
			t.Fatal(err)
		}
		m := math.Pow(1+tc.rate, 1.0/12) - 1
		r1 := c0 * m / (b0 + c0)
		for mo := range tc.month {
			want := m
			if mo == 0 {
				want = r1
			}
			if base := r.EarnedRateBase(mo); !(base > CollarEarnedBaseShareDefault*(b0+c0)) {
				t.Fatalf("scenario %d month %d: base %v at or below the floor", k+1, mo+1, base)
			}
			if er := r.EarnedRate(mo); !(er > 0) || math.Abs(er-want) > 1e-12 {
				t.Fatalf("scenario %d month %d: earned rate %v, want %v", k+1, mo+1, er, want)
			}
		}
		pv := tc.liab / ((1 + r1) * math.Pow(1+m, float64(tc.month-1)))
		pvs[k] = pv
		if g, err := col.GPVAD(k, r); err != nil || math.Abs(g-(pv-b0-c0)) > 1e-9 {
			t.Errorf("scenario %d: GPVAD %v (%v), want %v", k+1, g, err, pv-b0-c0)
		}
	}
	res, err := SolveSet(cfgs, opts, col)
	if err != nil {
		t.Fatal(err)
	}
	reserve, err := numeric.CTE(pvs, 0.7)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled || math.Abs(res.Reserve-reserve) > 1e-9 || math.Abs(res.StartMarketValue-res.Reserve) > 0.02*res.Reserve {
		t.Errorf("settled %v (%s): A = %v, R = %v, want R = %v", res.Settled, res.Reason, res.StartMarketValue, res.Reserve, reserve)
	}
}

// TestCollarNegativeGPVAD (VB01_12d, Q41): GPVAD is not floored at 0 per
// scenario, and the CTE runs over the unfloored values. TestCollarCTE's
// fixture at s = 0.15: A = 150, and scenario k's portfolio is 150 every
// month to 11 and 150 − 10k after month 12's flows, so (a zero curve, an
// earned rate of 0, undiscounted) GPVAD_k = max_t −V(t) = 10k − 150:
// scenario 1's is −140 and scenario 10's −50, both negative (every
// scenario's is). R_k = A + GPVAD_k = 10k, and R = CTE70 = (80 + 90 +
// 100)/3 = 90, below A: floored at 0 per scenario every R_k would be A =
// 150. The regime's floor applies to the final reserve, a plan step.
func TestCollarNegativeGPVAD(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	var liabs [][]float64
	var rs []*Result
	for k := 1; k <= 10; k++ {
		liabs = append(liabs, flowAt(12, map[int]float64{12: -10 * float64(k)}))
		rs = append(rs, projectAt(t, c, 0.15, liabs[k-1]))
	}
	col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticCTE, Level: 0.70}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault}
	if err := col.prepare(repeatConfig(c, 10), setOpts(c, liabs...)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		k    int
		want float64
	}{{0, -140}, {9, -50}} {
		if g, err := col.GPVAD(tc.k, rs[tc.k]); err != nil || math.Abs(g-tc.want) > 1e-9 {
			t.Errorf("scenario %d: GPVAD %v (%v), want %v", tc.k+1, g, err, tc.want)
		}
	}
	r, err := col.reserve(rs)
	if err != nil || math.Abs(r-90) > 1e-9 {
		t.Errorf("R = %v (%v), want CTE70 of the unfloored R_k = 90", r, err)
	}
	if b := col.Explain(rs); math.Abs(b.PerScenario[0]-10) > 1e-9 || math.Abs(b.PerScenario[9]-100) > 1e-9 {
		t.Errorf("per scenario %v: want R_1 = 10, R_10 = 100", b.PerScenario)
	}
	// Above the collar the root finder's value is A − (1 + width) R > 0.
	if v, err := col.Value(rs, liabs); err != nil || math.Abs(v-(150-1.02*90)) > 1e-9 {
		t.Errorf("value %v (%v), want %v", v, err, 150-1.02*90)
	}
}

// TestCollarValueBasis (VB01_12d, Q42): a bond of par 1,000 with book value
// 950 and market value 1,000 (a zero-coupon bond on the zero curve, at par)
// maturing at month 12 into a liability of 100, undiscounted. At market,
// A = 1,000 s and V(12) = 1,000 s − 100, so R = A + 100 − A = 100. At book
// (the default), A = 950 s, the book value accretes to par by month 12,
// V(12) = 1,000 s − 100 and every earlier month is above it, so GPVAD =
// 100 − 1,000 s and R = 950 s + 100 − 1,000 s = 100 − 50 s: about 95. A
// holding without a book value is a requirement naming the file at book,
// not a silent market value.
func TestCollarValueBasis(t *testing.T) {
	c := solveFixture(t, "Z1,,fixed,1000,950,1000,0,1,2027-01-31,,,,,,,\n", "", "strategy: none\n")
	liab := flowAt(12, map[int]float64{12: -100})
	zero, err := CurveDiscount(flatSnapshotCurve("zero", 0), 12)
	if err != nil {
		t.Fatal(err)
	}
	for _, basis := range []string{"", ValueBook, ValueMarket} {
		col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero, Basis: basis}
		res, err := SolveSet([]*Config{c}, setOpts(c, liab), col)
		if err != nil {
			t.Fatal(err)
		}
		a, want := 950*res.Scale, 100-50*res.Scale
		if basis == ValueMarket {
			a, want = 1000*res.Scale, 100
		}
		if !res.Settled || math.Abs(res.Reserve-want) > 1e-6 || math.Abs(a-res.Reserve) > 0.02*res.Reserve {
			t.Errorf("value %q: settled %v (%s), s = %v, R = %v, want %v and A = %v within 2%%", basis, res.Settled, res.Reason, res.Scale, res.Reserve, want, a)
		}
		if math.Abs(res.StartMarketValue-1000*res.Scale) > 1e-6 {
			t.Errorf("value %q: StartMarketValue %v, want the market value %v", basis, res.StartMarketValue, 1000*res.Scale)
		}
	}
	if !strings.Contains((&Collar{Discount: zero}).Key(), "value book") || !strings.Contains((&Collar{Discount: zero, Basis: ValueMarket}).Key(), "value market") {
		t.Error("the value basis is not in the collar's key")
	}
	if _, err := SolveSet([]*Config{c}, setOpts(c, liab), &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero, Basis: "fair"}); err == nil || !strings.Contains(err.Error(), `value "fair"`) {
		t.Errorf("value fair: %v", err)
	}
	// A holding with no book value (set in Go: the holdings loader requires
	// book_value): unsettled at book, naming the file; market solves.
	nb := *c
	nb.Bonds = slices.Clone(c.Bonds)
	nb.Bonds[0].BookValue = 0
	res, err := SolveSet([]*Config{&nb}, setOpts(c, liab), &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero})
	if err != nil {
		t.Fatal(err)
	}
	if res.Settled || !strings.Contains(res.Reason, "holding Z1 in "+c.InforceFile+" has no book value") {
		t.Errorf("no book value: settled %v, reason %q", res.Settled, res.Reason)
	}
	res, err = SolveSet([]*Config{&nb}, setOpts(c, liab), &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero, Basis: ValueMarket})
	if err != nil || !res.Settled {
		t.Errorf("no book value at market: %v, settled %v (%s)", err, res.Settled, res.Reason)
	}
}

// TestCollarEarnedBaseShare (VB01_12d, Q45): the earned-rate base floor is
// the setting collar_earned_base_share, not a constant. TestCollarEarnedRateBase's
// fixture with L = 1,029.9: month 7's base is about 0.1 on starting assets
// of 1,000, a share of about 1e-4: refused at the default 0.001, read as a
// rate at a share of 1e-5. A share outside (0, 1) is refused, and the share
// is in the collar's key.
func TestCollarEarnedBaseShare(t *testing.T) {
	c := solveFixture(t, "B1,,fixed,1000,1000,1000,0.06,2,2028-01-31,,,,,,,\n", "", "strategy: none\ncash: {rate: 0.01, borrowing_rate: 0.05}\n")
	liab := flowAt(24, map[int]float64{6: -1029.9, 12: -20})
	r := projectAt(t, c, 1, liab)
	for _, tc := range []struct {
		share   float64
		refused bool
	}{{CollarEarnedBaseShareDefault, true}, {1e-5, false}} {
		col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: tc.share}
		if err := col.prepare([]*Config{c}, setOpts(c, liab)); err != nil {
			t.Fatal(err)
		}
		_, err := col.GPVAD(0, r)
		var ue *unsettledError
		if refused := errors.As(err, &ue) && strings.Contains(ue.reason, "month 7"); refused != tc.refused {
			t.Errorf("share %v: %v, want refused %v", tc.share, err, tc.refused)
		}
	}
	for _, share := range []float64{0, 1, -0.1} {
		col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: share}
		if err := col.prepare([]*Config{c}, setOpts(c, liab)); err == nil || !strings.Contains(err.Error(), "collar_earned_base_share") {
			t.Errorf("share %v: %v", share, err)
		}
	}
	k1 := (&Collar{Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: 0.001}).Key()
	k2 := (&Collar{Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: 0.002}).Key()
	if k1 == k2 {
		t.Errorf("the share is not in the key: %q", k1)
	}
}

// TestSufficiencyBorrowing (VB01_12d, Q43): sufficiency nets loans like
// the collar, capped by the strategy's borrowing_limit_pct, beyond it
// following beyond_limit. One zero-coupon bond of 1,000 at month 12 (at par
// on the zero curve), liabilities 10 at month 6 and 90 at month 12, cash
// borrowing at 5% a year, shortfall: borrow.
//
//   - Within the cap (50% of total assets): month 6 borrows 10, which grows
//     to 10 × 1.05^(1/2) by month 12, when the bond pays 1,000 s. Netted,
//     V(t) = 1,000 s − 10 × 1.05^((t−6)/12) to month 11 and 1,000 s − 90 −
//     10 × 1.05^(1/2) at month 12, the least: Required = 90 + 10 × 1.05^(1/2)
//     = 100.247.
//   - Beyond the cap (1%): month 6 borrows 1% of total assets, about
//     0.90 on 90.02, and sells the bond (beyond_limit: sell_pro_rata, at
//     market, no gain) for the rest; the loan is held at the cap, its
//     interest met by further sales, to month 12. By hand the requirement
//     is 100 + 0.90 × (1.05^(1/2) − 1) ≈ 100.0222 (QA's value), to the
//     run-off's tolerance.
//
// Without borrowing (TestSufficiency) the rule is the run-off's, and the
// run-off target still refuses a borrowing strategy (TestRunOffSet).
func TestSufficiencyBorrowing(t *testing.T) {
	liab := flowAt(12, map[int]float64{6: -10, 12: -90})
	within := 90 + 10*math.Sqrt(1.05)
	for _, tc := range []struct {
		pct      string
		want     float64
		capBinds bool
	}{{"0.5", within, false}, {"0.01", 100.0222, true}} {
		c := solveFixture(t, zero12, "", "strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow, beyond_limit: sell_pro_rata}\ncash: {borrowing_rate: 0.05, borrowing_limit_pct: "+tc.pct+"}\n")
		res, err := SolveSet([]*Config{c}, setOpts(c, liab), Sufficiency{Held: 100, Statistic: Statistic{Kind: StatisticNone}})
		if err != nil {
			t.Fatalf("limit %s: %v", tc.pct, err)
		}
		req := res.Required
		if !res.Settled || math.Abs(req-tc.want) > runOffTolerance {
			t.Errorf("limit %s: settled %v (%s), required %v, want %v", tc.pct, res.Settled, res.Reason, req, tc.want)
		}
		if res.Sufficient || math.Abs(res.Additional-(req-100)) > 1e-9 {
			t.Errorf("limit %s: additional %v, sufficient %v", tc.pct, res.Additional, res.Sufficient)
		}
		r := res.Result
		sold := 0.0
		for _, p := range r.SalesProceeds {
			sold += p
		}
		if loan := -r.Cash[5]; tc.capBinds != (sold > 0) || !(loan > 0) || tc.capBinds && loan > 0.01*(r.TotalAssets(4)+1) {
			t.Errorf("limit %s: month 6's loan %v, sales %v", tc.pct, loan, sold)
		}
	}
}

// TestSufficiencyUnfundedBeyondLimit (OT2d, VB01_12d): a loan beyond the
// borrowing limit that the beyond_limit rule cannot fund counts as
// unfunded, never netted against what is left unsold. The fixture is
// TestSufficiencyBorrowing's at a 1% limit with the bond never sold
// (sale_priority never): month 6's 10 of liabilities is a loan, of which
// only 1% of total assets is within the limit, until the bond pays at
// month 12. Netted, the bond's value would cover the loan from a scale of
// about 0.01 (a requirement near 100); unfunded, the limit itself must
// cover the loan, 0.01 × (1,000 s − loan) ≥ loan, so the requirement is
// above 1,000, and at the answer no month is left beyond the limit.
func TestSufficiencyUnfundedBeyondLimit(t *testing.T) {
	liab := flowAt(12, map[int]float64{6: -10, 12: -90})
	c := solveFixture(t, zero12, "", "strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow, beyond_limit: sell_pro_rata}\ncash: {borrowing_rate: 0.05, borrowing_limit_pct: 0.01}\n")
	a := holdingAssumptions{}
	if c.Bonds[0].assumed != nil {
		a = *c.Bonds[0].assumed
	}
	a.tier = saleNever
	c.Bonds[0].assumed = &a
	res, err := SolveSet([]*Config{c}, setOpts(c, liab), Sufficiency{Held: 100, Statistic: Statistic{Kind: StatisticNone}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled || res.Required < 1000 || res.Required > 1100 {
		t.Fatalf("settled %v (%s), required %v: want settled, above 1,000", res.Settled, res.Reason, res.Required)
	}
	r := res.Result
	if r.BeyondLimit == nil {
		t.Fatal("no beyond-limit series on a borrowing strategy with a limit")
	}
	for m := range 12 {
		if r.BeyondLimit[m] > runOffTolerance {
			t.Errorf("month %d: %v beyond the limit at the answer", m+1, r.BeyondLimit[m])
		}
		if r.SalesProceeds[m] != 0 {
			t.Errorf("month %d: the never-sold bond was sold", m+1)
		}
	}
	if -r.Cash[5] < 9.99 {
		t.Errorf("month 6's loan %v, want the liability's 10", -r.Cash[5])
	}
	t.Logf("required %.4f", res.Required)
}

func TestCollarRefusesInvalidScenarioDiscount(t *testing.T) {
	c := solveFixture(t, "Z1,,fixed,1000,1000,1000,0,1,2026-07-31,,,,,,,\n", "", "strategy: none\n")
	c.Scenario = 1
	liab := flowAt(12, map[int]float64{6: -100})
	for _, scenarioRate := range []float64{-1.14, -1.04, math.NaN(), math.Inf(1), math.Inf(-1)} {
		c.InterestRates = dropRates(1, scenarioRate)
		col := &Collar{
			Width: .02, Statistic: Statistic{Kind: StatisticNone},
			Discount: Discount{Kind: DiscountScenarioColumn, Column: scenarios.RateSource{Tenor: "1y", Scalar: 1, Spread: .04}},
		}
		if _, err := SolveSet([]*Config{c}, setOpts(c, liab), col); err == nil || !strings.Contains(err.Error(), "scenario 1, month 2: the annual rate must be finite and greater than minus 100 percent") {
			t.Errorf("scenario rate %g: expected the month 2 discount to be refused, got %v", scenarioRate, err)
		}
	}

	// A finite rate plus the review's spread also crosses the boundary.
	c.InterestRates = flatRates(.05)
	col := &Collar{
		Width: .02, Statistic: Statistic{Kind: StatisticNone},
		Discount: Discount{Kind: DiscountScenarioColumn, Column: scenarios.RateSource{Tenor: "5y", Scalar: 1, Spread: -1.10}},
	}
	if _, err := SolveSet([]*Config{c}, setOpts(c, liab), col); err == nil || !strings.Contains(err.Error(), "scenario 1, month 1: the annual rate must be finite and greater than minus 100 percent") {
		t.Errorf("spread -1.10: expected the month 1 discount to be refused, got %v", err)
	}
}
