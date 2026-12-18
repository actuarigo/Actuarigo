package assets

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// solveDecreasing fails on a NaN at either end or at a midpoint, instead of
// returning a bracket's midpoint.
func TestSolveDecreasingNaN(t *testing.T) {
	f := func(x float64) float64 { return 1 - x }
	if x, ok := solveDecreasing(f, 0.5, 0, 1); !ok || math.Abs(x-0.5) > 1e-12 {
		t.Fatalf("solve: %v %v", x, ok)
	}
	for name, g := range map[string]func(float64) float64{
		"low end":  func(x float64) float64 { return map[bool]float64{true: math.NaN(), false: 1 - x}[x == 0] },
		"high end": func(x float64) float64 { return map[bool]float64{true: math.NaN(), false: 1 - x}[x == 1] },
		"midpoint": func(x float64) float64 { return map[bool]float64{true: math.NaN(), false: 1 - x}[x > 0.2 && x < 0.8] },
	} {
		if x, ok := solveDecreasing(g, 0.5, 0, 1); ok {
			t.Errorf("NaN at the %s: solved %v", name, x)
		}
	}
}

// solveFixture writes holdings (rows after holdingsHead), an optional
// external cash flow file and an assets.yaml (valuation 2026-01-31, no
// interest scenarios: a zero curve; no defaults, no expenses; extra
// appended) into a folder and loads it.
func solveFixture(t *testing.T, rows, flows, extra string) *Config {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("holdings.csv", holdingsHead+rows)
	body := "inforce: holdings.csv\nvaluation_date: \"2026-01-31\"\ninvestment_expense: 0\n"
	method := "haircut"
	if strings.Contains(extra, "invest_new_money") {
		method = "par_decrement" // a strategy that sells
	}
	body += "defaults: {rate: 0, method: " + method + "}\n"
	if strings.Contains(extra, "invest_new_money") {
		// invest_new_money needs a template, though these keep new money in cash.
		body += "ratings: {scheme: letters}\ntemplates:\n  - {name: t5, term_years: 5, frequency: 2, rating: A, spread: 0.01}\n"
	}
	if flows != "" {
		write("flows.csv", "cashflow_id,month,principal,interest\n"+flows)
		body += "external_cashflows: {file: flows.csv}\n"
	}
	write("assets.yaml", body+extra)
	c, err := legacyPool(filepath.Join(dir, "assets.yaml"), LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// flowAt is a months-long liability stream with the given flows (month → amount).
func flowAt(months int, at map[int]float64) []float64 {
	out := make([]float64, months)
	for m, v := range at {
		out[m-1] = v
	}
	return out
}

// zero12 is one zero-coupon bond of par 1,000 maturing at month 12.
const zero12 = "Z1,,fixed,1000,1000,1000,0,1,2027-01-31,,,,,,,\n"

func runOffSolve(t *testing.T, c *Config, liab []float64, cash float64) SolveResult {
	t.Helper()
	res, err := Solve(SolveInput{Config: c, Options: Options{ValuationDate: c.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, OpeningCash: cash}, Target: RunOff{}})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// TestRunOffClosedForm: one zero-coupon bond paying 1,000 at month 12, no
// defaults, no expenses, cash earning 0 and a liability outflow of 500 at
// month 12. Before month 12 the portfolio is worth 1,000 s (a zero curve
// prices the bond at par); at month 12 the bond pays 1,000 s into cash and
// the liability takes 500, leaving 1,000 s − 500, the least monthly value.
// It is 0 at s = 0.5 exactly. With a 2% annual cash rate and the liability
// at month 24 only, the maturity proceeds roll in cash for 12 months at
// (1.02)^(1/12) − 1 a month, so month 24 holds 1,000 s × 1.02 − 500: s =
// 500 / (1,000 × 1.02).
func TestRunOffClosedForm(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	res := runOffSolve(t, c, flowAt(12, map[int]float64{12: -500}), 0)
	if !res.Settled || res.Scale != 0.5 {
		t.Fatalf("s = %v (settled %v: %s), want 0.5 exactly", res.Scale, res.Settled, res.Reason)
	}
	if math.Abs(res.StartMarketValue-500) > 1e-9 {
		t.Errorf("start market value %v, want 500", res.StartMarketValue)
	}

	c = solveFixture(t, zero12, "", "strategy: none\ncash: {rate: 0.02}\n")
	res = runOffSolve(t, c, flowAt(24, map[int]float64{24: -500}), 0)
	want := 500 / (1000 * 1.02)
	if !res.Settled || math.Abs(res.Scale*1000*1.02-500) > runOffTolerance {
		t.Fatalf("s = %v (settled %v: %s), want %v", res.Scale, res.Settled, res.Reason, want)
	}
	if v, _ := (RunOff{}).Value(res.Result, flowAt(24, map[int]float64{24: -500})); math.Abs(v) > runOffTolerance {
		t.Errorf("least monthly value %v at the answer", v)
	}
}

// TestRunOffSellsMidway: two bonds, a sell_pro_rata strategy and a
// liability at month 6 that forces a sale before either matures. The solved
// portfolio's terminal value is within the tolerance of 0; s ± 1% gives
// terminal values of the right signs. The opening cash is scaled with the
// holdings.
func TestRunOffSellsMidway(t *testing.T) {
	rows := zero12 + "Z2,,fixed,1000,1000,1000,0.04,2,2029-01-31,,,,,,,\n"
	c := solveFixture(t, rows, "", "strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: sell_pro_rata}\ncash: {borrowing_rate: 0}\n")
	liab := flowAt(36, map[int]float64{6: -300, 24: -500, 36: -900})
	res := runOffSolve(t, c, liab, 100)
	if !res.Settled {
		t.Fatalf("not settled: %s", res.Reason)
	}
	sold := 0.0
	for _, p := range res.Result.SalesProceeds[:6] {
		sold += p
	}
	if !(sold > 0) {
		t.Fatal("no sale by month 6")
	}
	terminal := func(r *Result) float64 { return r.MarketValue[35] + r.AccruedInterest[35] + r.Cash[35] }
	if v := terminal(res.Result); math.Abs(v) > runOffTolerance {
		t.Errorf("terminal value %v at s = %v", v, res.Scale)
	}
	if got := res.Result.OpeningCash; math.Abs(got-100*res.Scale) > 1e-12 {
		t.Errorf("opening cash %v, want %v", got, 100*res.Scale)
	}
	for _, k := range []float64{0.99, 1.01} {
		s := res.Scale * k
		r, err := Project(c.Scale(s), Options{ValuationDate: c.ValuationDate, Months: 36, LiabilityCashFlow: liab, OpeningCash: 100 * s, Unscaled: true, MarketValues: true})
		if err != nil {
			t.Fatal(err)
		}
		if v := terminal(r); (k < 1) != (v < 0) {
			t.Errorf("s × %v: terminal value %v has the wrong sign", k, v)
		}
	}
}

// TestRunOffEveryMonth: a liability at month 6 and the only holding a
// hold-only external asset paying 1,000 at month 12: nothing can be sold
// before month 12. Valued as market value + accrued interest + cash, month 6
// would be 0 at some scale (that root would be accepted); but the month-6
// flow is never funded, whatever the scale, so the solve does not settle
// and its reason names month 6.
func TestRunOffEveryMonth(t *testing.T) {
	c := solveFixture(t, "X1,external,,1000,1000,1000,,,,,,,,0,,\n", "X1,12,1000,0\n",
		"strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: sell_pro_rata}\ncash: {borrowing_rate: 0}\n")
	liab := flowAt(12, map[int]float64{6: -500})
	naive := func(s float64) float64 {
		r, err := Project(c.Scale(s), Options{ValuationDate: c.ValuationDate, Months: 12, LiabilityCashFlow: liab, Unscaled: true, MarketValues: true})
		if err != nil {
			t.Fatal(err)
		}
		return r.MarketValue[5] + r.AccruedInterest[5] + r.Cash[5]
	}
	if !(naive(0.1) < 0 && naive(2) > 0) {
		t.Fatalf("month 6 at market: %v at 0.1, %v at 2; want a sign change", naive(0.1), naive(2))
	}
	res := runOffSolve(t, c, liab, 0)
	if res.Settled {
		t.Fatalf("settled at %v", res.Scale)
	}
	if !strings.Contains(res.Reason, "month 6") {
		t.Errorf("reason %q does not name month 6", res.Reason)
	}
}

// TestRunOffRefusesBorrowing: a strategy that borrows for its shortfalls
// (with or without a borrowing limit) is refused with the sentence.
func TestRunOffRefusesBorrowing(t *testing.T) {
	for _, extra := range []string{
		"strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow}\ncash: {rate: 0.01}\n",
		"strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow, beyond_limit: sell_pro_rata}\ncash: {rate: 0.01, borrowing_limit_pct: 0.1}\n",
	} {
		c := solveFixture(t, zero12, "", extra)
		liab := flowAt(12, map[int]float64{12: -500})
		_, err := Solve(SolveInput{Config: c, Options: Options{ValuationDate: c.ValuationDate, Months: 12, LiabilityCashFlow: liab}, Target: RunOff{}})
		if err == nil || !strings.Contains(err.Error(), "the run-off solve funds shortfalls by selling: set a sale rule in the asset overlay") {
			t.Errorf("%s: %v", extra, err)
		}
	}
}

// TestSolveLeavesConfig: the solve never changes the portfolio it is given.
func TestSolveLeavesConfig(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	before := c.Bonds[0]
	runOffSolve(t, c, flowAt(12, map[int]float64{12: -500}), 0)
	if c.Bonds[0].Par != before.Par || c.Bonds[0].MarketValue != before.MarketValue || c.OpeningScale != 0 {
		t.Errorf("the config changed: %+v", c.Bonds[0])
	}
}

// TestSolveNoLiabilityFlow (OT2d; VB01_11f's question): a liability
// stream that is zero in every month needs no starting assets: the
// run-off settles at scale 0 with starting assets 0, as net inflows do,
// and so does each scenario of a run-off set. The collar, which is no
// run-off, still ends unsettled naming the missing flow.
func TestSolveNoLiabilityFlow(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	res := runOffSolve(t, c, make([]float64, 12), 0)
	if !res.Settled || res.Scale != 0 || res.StartMarketValue != 0 || res.Result == nil {
		t.Fatalf("settled %v (%s), scale %v, A %v, result %v: want settled at 0", res.Settled, res.Reason, res.Scale, res.StartMarketValue, res.Result != nil)
	}
	opts := []Options{{ValuationDate: c.ValuationDate, Months: 12, LiabilityCashFlow: make([]float64, 12)},
		{ValuationDate: c.ValuationDate, Months: 12, LiabilityCashFlow: flowAt(12, map[int]float64{12: -500})}}
	set, err := SolveSet([]*Config{c, c}, opts, RunOffSet{})
	if err != nil {
		t.Fatal(err)
	}
	if !set.Settled || set.PerScenario[0] != 0 || set.Binding.Scenario != 1 {
		t.Errorf("run-off set: settled %v (%s), per scenario %v, binding %d: want settled, scenario 1 at 0, scenario 2 binding", set.Settled, set.Reason, set.PerScenario, set.Binding.Scenario+1)
	}
	set, err = SolveSet([]*Config{c, c}, []Options{opts[0], opts[0]}, RunOffSet{})
	if err != nil {
		t.Fatal(err)
	}
	if !set.Settled || set.StartMarketValue != 0 {
		t.Errorf("run-off set with no flow: settled %v (%s), starting assets %v: want settled at 0", set.Settled, set.Reason, set.StartMarketValue)
	}
	col, err := SolveSet([]*Config{c}, opts[:1], &Collar{Width: 0.02, Discount: Discount{Kind: DiscountEarnedRate}, Statistic: Statistic{Kind: StatisticNone}, EarnedBaseShare: CollarEarnedBaseShareDefault})
	if err != nil {
		t.Fatal(err)
	}
	if col.Settled || !strings.Contains(col.Reason, "no liability cash flow") {
		t.Errorf("collar: settled %v, reason %q: want unsettled naming the missing liability cash flow", col.Settled, col.Reason)
	}
}

// TestRunOffNetInflows (VB01_11f): liabilities with net inflows in every
// month need no starting assets: the run-off settles at scale 0 with
// starting assets 0 (it used to end unsettled).
func TestRunOffNetInflows(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	in := make([]float64, 12)
	for m := range in {
		in[m] = 50
	}
	res := runOffSolve(t, c, in, 0)
	if !res.Settled || res.Scale != 0 || res.StartMarketValue != 0 || res.Result == nil {
		t.Fatalf("settled %v (%s), scale %v, A %v, result %v: want settled at 0", res.Settled, res.Reason, res.Scale, res.StartMarketValue, res.Result != nil)
	}
}

// TestRunOffBorrowZeroLimit (VB01_11f, owner answers 27 and 35): borrow
// with cash.borrowing_limit_pct: 0 is no borrowing. The run-off accepts it,
// every shortfall goes to beyond_limit, and the solve settles by selling
// with the same result as the sale rule itself. A limit above 0 is still
// refused.
func TestRunOffBorrowZeroLimit(t *testing.T) {
	rows := zero12 + "Z2,,fixed,1000,1000,1000,0.04,2,2029-01-31,,,,,,,\n"
	liab := flowAt(36, map[int]float64{6: -300, 24: -500, 36: -900})
	sell := solveFixture(t, rows, "", "strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: sell_pro_rata}\ncash: {borrowing_rate: 0}\n")
	borrow := solveFixture(t, rows, "", "strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow, beyond_limit: sell_pro_rata}\ncash: {borrowing_rate: 0, borrowing_limit_pct: 0}\n")
	want, got := runOffSolve(t, sell, liab, 100), runOffSolve(t, borrow, liab, 100)
	if !want.Settled || !got.Settled {
		t.Fatalf("settled: sale rule %v (%s), borrow at 0%% %v (%s)", want.Settled, want.Reason, got.Settled, got.Reason)
	}
	sold := 0.0
	for _, p := range got.Result.SalesProceeds[:6] {
		sold += p
	}
	if !(sold > 0) {
		t.Fatal("borrow at 0%: no sale by month 6")
	}
	if got.Scale != want.Scale || got.StartMarketValue != want.StartMarketValue || got.Iterations != want.Iterations {
		t.Errorf("borrow at 0%%: s %v, A %v, %d iterations; the sale rule: s %v, A %v, %d iterations",
			got.Scale, got.StartMarketValue, got.Iterations, want.Scale, want.StartMarketValue, want.Iterations)
	}
	for m := range 36 {
		if got.Result.Cash[m] != want.Result.Cash[m] || got.Result.MarketValue[m] != want.Result.MarketValue[m] {
			t.Fatalf("month %d: cash %v / %v, market value %v / %v", m+1, got.Result.Cash[m], want.Result.Cash[m], got.Result.MarketValue[m], want.Result.MarketValue[m])
		}
	}
	limited := solveFixture(t, rows, "", "strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow, beyond_limit: sell_pro_rata}\ncash: {borrowing_rate: 0, borrowing_limit_pct: 0.1}\n")
	_, err := Solve(SolveInput{Config: limited, Options: Options{ValuationDate: limited.ValuationDate, Months: 36, LiabilityCashFlow: liab}, Target: RunOff{}})
	if err == nil || !strings.Contains(err.Error(), errRunOffBorrows) {
		t.Errorf("a 10%% limit: %v", err)
	}
}
