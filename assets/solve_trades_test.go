package assets

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// A solve's trial projections keep no trade records; every projection a
// solve returns keeps them (PF1b). The tests here drive a run-off block that
// sells pro rata in every short month and buys with what comes in.

// tradingRows are n semiannual bonds of par 1,000, maturing one a year from
// 2027, coupons from 3% up.
func tradingRows(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "B%d,,fixed,1000,1000,1000,%.4f,2,%d-01-31,,,,,,,\n", i+1, 0.03+0.001*float64(i%10), 2027+i%15)
	}
	return b.String()
}

// tradingStrategy sells pro rata on a shortfall and keeps a fifth of new
// money in a five-year bond (template t5, solveFixture's).
const tradingStrategy = "strategy: {kind: invest_new_money, weights: {t5: 0.2, cash: 0.8}, shortfall: sell_pro_rata}\n"

// noBorrowing and earning are the cash blocks: the run-off solves', and
// the collar's (cash earning 1%, borrowing at 5%).
const (
	noBorrowing = "cash: {borrowing_rate: 0}\n"
	earning     = "cash: {rate: 0.01, borrowing_rate: 0.05}\n"
)

// tradingLiab is months of outflows, with an inflow every sixth month (so
// the strategy both sells and buys).
func tradingLiab(months int, out float64) []float64 {
	l := make([]float64, months)
	for m := range l {
		l[m] = -out
		if m%6 == 5 {
			l[m] = 3 * out
		}
	}
	return l
}

// plainAt is the projection a solve makes at scale s, with its trades.
func plainAt(t *testing.T, c *Config, s float64, o Options) *Result {
	t.Helper()
	o.OpeningCash *= s
	o.Unscaled, o.MarketValues = true, true
	r, err := Project(c.Scale(s), o)
	if err != nil {
		t.Fatal(err)
	}
	r.trialScale = 0
	return r
}

// checkLeaves fails unless every projection res holds was recorded (none a
// trial) and each scenario's trades are those of a plain projection at the
// result's scale; with some, at least one has trades.
func checkLeaves(t *testing.T, name string, res SetResult, cfgs []*Config, opts []Options, some bool) {
	t.Helper()
	if len(res.Results) != len(cfgs) {
		t.Fatalf("%s: %d projections, want %d", name, len(res.Results), len(cfgs))
	}
	traded := false
	for k, r := range res.Results {
		if r == nil || r.trial {
			t.Errorf("%s: scenario %d's projection is a trial's", name, k+1)
			continue
		}
		want := plainAt(t, cfgs[k], res.Scale, opts[k])
		if !reflect.DeepEqual(r.Trades, want.Trades) {
			t.Errorf("%s: scenario %d: %d trades, a plain projection at scale %v has %d", name, k+1, len(r.Trades), res.Scale, len(want.Trades))
		}
		traded = traded || len(r.Trades) > 0
	}
	if res.Result == nil || res.Result.trial {
		t.Errorf("%s: the binding projection is a trial's", name)
	}
	if some && !traded {
		t.Errorf("%s: no trades: the test does not reach the case", name)
	}
}

// TestTrialKeepsNoTrades: a trial projection and a recorded one of the same
// portfolio at the same amount have every monthly series identical to the
// last digit; the trial's trade list is empty and the recorded one's is a
// plain projection's.
func TestTrialKeepsNoTrades(t *testing.T) {
	c := solveFixture(t, tradingRows(12), "", tradingStrategy+noBorrowing)
	liab := tradingLiab(120, 150)
	o := Options{ValuationDate: c.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, OpeningCash: 50, Unscaled: true, MarketValues: true}
	rec, err := Project(c.Scale(0.7), o)
	if err != nil {
		t.Fatal(err)
	}
	o.trial = true
	tri, err := Project(c.Scale(0.7), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(tri.Trades) != 0 || !tri.trial {
		t.Fatalf("trial: %d trades kept", len(tri.Trades))
	}
	sells, buys := 0, 0
	for _, tr := range rec.Trades {
		if tr.Kind == KindSell {
			sells++
		} else {
			buys++
		}
	}
	if sells == 0 || buys == 0 {
		t.Fatalf("recorded: %d sales, %d purchases: the test needs both", sells, buys)
	}
	// Every field but the trade list and the trial mark, exactly.
	a, b := *rec, *tri
	a.Trades, a.trial, b.trial = nil, false, false
	if !reflect.DeepEqual(a, b) {
		va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
		for i := range va.NumField() {
			if va.Type().Field(i).IsExported() && !reflect.DeepEqual(va.Field(i).Interface(), vb.Field(i).Interface()) {
				t.Errorf("field %s differs between the trial and the recorded projection", va.Type().Field(i).Name)
			}
		}
		t.Fatal("the trial and the recorded projection differ")
	}
	o.trial = false
	again, err := Project(c.Scale(0.7), o)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rec.Trades, again.Trades) {
		t.Error("the recorded projection's trades differ from a plain projection's")
	}
}

// TestSolveAnswerKeepsTrades: a settled run-off solve's recorded trades
// match a projection under the same funding policy at the answer.
func TestSolveAnswerKeepsTrades(t *testing.T) {
	c := solveFixture(t, tradingRows(12), "", tradingStrategy+noBorrowing)
	liab := tradingLiab(120, 150)
	opts := []Options{{ValuationDate: c.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, OpeningCash: 50}}
	res, err := SolveSet([]*Config{c}, opts, single{RunOff{}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled {
		t.Fatalf("not settled: %s", res.Reason)
	}
	// An ordinary strategy can skip trades that a non-borrowing run-off
	// makes to cover a shortfall. Compare the same execution rules.
	opts[0].runOff = true
	checkLeaves(t, "settled run-off", res, []*Config{c}, opts, true)
}

// TestSolveUnsettledKeepsTrades: every other way out of a solve returns
// projections with their trades. A collar on inflows only is not settled
// on a trial of its search (scale 0, whose inflows buy); a collar whose
// earned-rate base no scale clears is not settled at the answer; a set
// whose scenarios start from different values stops at its first trial; a
// run-off solve of inflows only settles at 0 on its first trial; a stream
// zero in every month settles at 0, projected once; and a collar that
// settles returns its answer.
func TestSolveUnsettledKeepsTrades(t *testing.T) {
	c := solveFixture(t, tradingRows(12), "", tradingStrategy+earning)
	liab := tradingLiab(120, 150)
	opt := func(l []float64, cash float64) Options {
		return Options{ValuationDate: c.ValuationDate, Months: len(l), LiabilityCashFlow: l, OpeningCash: cash}
	}
	zero, err := CurveDiscount(flatSnapshotCurve("zero", 0), len(liab))
	if err != nil {
		t.Fatal(err)
	}

	inflows := make([]float64, len(liab))
	for m := range inflows {
		inflows[m] = 100
	}
	col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero, KeepResults: true}
	opts := []Options{opt(inflows, 50)}
	res, err := SolveSet([]*Config{c}, opts, col)
	if err != nil {
		t.Fatal(err)
	}
	if res.Settled || !strings.Contains(res.Reason, "need no starting assets") {
		t.Fatalf("collar, inflows only: settled %v, reason %q", res.Settled, res.Reason)
	}
	checkLeaves(t, "not settled, on a trial", res, []*Config{c}, opts, true)

	never := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: 0.999, KeepResults: true}
	opts = []Options{opt(liab, 50)}
	res, err = SolveSet([]*Config{c}, opts, never)
	if err != nil {
		t.Fatal(err)
	}
	if res.Settled || !strings.Contains(res.Reason, "earned-rate base") {
		t.Fatalf("collar, a floor no scale clears: settled %v, reason %q", res.Settled, res.Reason)
	}
	checkLeaves(t, "not settled, at the answer", res, []*Config{c}, opts, true)

	other := solveFixture(t, tradingRows(11)+"B12,,fixed,1000,1000,1001,0.0310,2,2038-01-31,,,,,,,\n", "", tradingStrategy+earning)
	col = &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticCTE, Level: 0.5}, Discount: zero, Basis: ValueMarket, KeepResults: true}
	opts = []Options{opt(liab, 50), opt(liab, 50)}
	res, err = SolveSet([]*Config{c, other}, opts, col)
	if err != nil {
		t.Fatal(err)
	}
	if res.Settled || !strings.Contains(res.Reason, "scenario 2 of the set starts from") {
		t.Fatalf("collar, different starting values: settled %v, reason %q", res.Settled, res.Reason)
	}
	checkLeaves(t, "stopped", res, []*Config{c, other}, opts, true)

	opts = []Options{opt(inflows, 50)}
	res, err = SolveSet([]*Config{c}, opts, single{RunOff{}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled || res.Scale != 0 {
		t.Fatalf("inflows only: settled %v at %v (%s), want settled at 0", res.Settled, res.Scale, res.Reason)
	}
	checkLeaves(t, "inflows only", res, []*Config{c}, opts, true)

	opts = []Options{opt(make([]float64, len(liab)), 50)}
	res, err = SolveSet([]*Config{c}, opts, single{RunOff{}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled || res.Scale != 0 {
		t.Fatalf("nothing to fund: settled %v at %v (%s), want settled at 0", res.Settled, res.Scale, res.Reason)
	}
	checkLeaves(t, "nothing to fund", res, []*Config{c}, opts, false)

	col = &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero, KeepResults: true}
	opts = []Options{opt(liab, 50)}
	res, err = SolveSet([]*Config{c}, opts, col)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled {
		t.Fatalf("collar: not settled: %s", res.Reason)
	}
	checkLeaves(t, "collar", res, []*Config{c}, opts, true)
}

// solveAllocCeiling is the bytes a run-off solve of tradingRows(60) over
// 180 months allocates (TestSolveAllocations) with its trials keeping no
// trade records, 10.44 MB, plus a tenth. With every trial keeping them it
// allocated 14.68 MB, 47% of it the trade records.
const solveAllocCeiling = 11_480_000

// TestSolveAllocations guards the bytes a run-off solve that sells pro rata
// in every short month allocates: its trials keep no trade records, so the
// bytes may not rise above the ceiling.
func TestSolveAllocations(t *testing.T) {
	c := solveFixture(t, tradingRows(60), "", tradingStrategy+noBorrowing)
	liab := tradingLiab(180, 600)
	opts := []Options{{ValuationDate: c.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, OpeningCash: 50}}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	res, err := SolveSet([]*Config{c}, opts, single{RunOff{}})
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled {
		t.Fatalf("not settled: %s", res.Reason)
	}
	bytes := after.TotalAlloc - before.TotalAlloc
	t.Logf("%d bytes allocated, %d iterations, %d trades at the answer", bytes, res.Iterations, len(res.Result.Trades))
	if bytes > solveAllocCeiling {
		t.Errorf("the solve allocated %d bytes, above the ceiling %d", bytes, solveAllocCeiling)
	}
}
