package assets

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/scenarios"
)

// The scenarios of a per-scenario solve (RunOffSet, Sufficiency). The
// tests drive nine run-off scenarios of the trading block, each on its own
// interest rate scenario (par rates, so each projection's curve converts
// them under its own lock) and its own liability stream.

// parRates is an interest rate file of n scenarios of par yields,
// semiannual, flat in every month: scenario k at 3% plus a quarter point a
// scenario.
func parRates(n, months int) *scenarios.InterestRates {
	r := &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "1y", Months: 12}, {Label: "5y", Months: 60}, {Label: "20y", Months: 240}},
		Rates: scenarios.RateDefinition{Type: scenarios.RatePar, Compounding: scenarios.CompoundSemiannual}}
	for k := range n {
		rate := 0.03 + 0.0025*float64(k)
		rows := make([][]float64, months+1)
		for t := range rows {
			rows[t] = []float64{rate - 0.005, rate, rate + 0.005}
		}
		r.Scenarios = append(r.Scenarios, scenarios.Scenario{Number: k + 1, Rates: rows})
	}
	return r
}

// scenarioSet is n scenarios of the trading block (bonds holdings,
// months long), scenario k on its own rates with outflows of 500 + 50k a month,
// each with its own config (ForScenario), as the runner gives a solve.
func scenarioSet(t testing.TB, n, bonds, months int, strategy string) ([]*Config, []Options) {
	t.Helper()
	base := solveFixture(t, tradingRows(bonds), "", strategy)
	base.InterestRates, base.Scenario = parRates(n, months), 0
	cfgs, opts := make([]*Config, n), make([]Options, n)
	for k := range n {
		c, err := base.ForScenario(k + 1)
		if err != nil {
			t.Fatal(err)
		}
		liab := tradingLiab(months, 500+50*float64(k))
		cfgs[k] = c
		opts[k] = Options{ValuationDate: c.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, OpeningCash: 50}
	}
	return cfgs, opts
}

// flight records which scenarios' projections are in flight, on a clock of
// its own that ticks at every month-end of any scenario's projections
// (Options.MonthEndCashFlow, which adds nothing): a scenario is in flight
// from the tick of its first month-end to the tick of its last. No wall
// clock is read, so a busy machine changes nothing it records.
//
// It also holds the first scenarios at their first month-end until hold of
// them are there together, so that many are in flight at once whenever the
// solve runs that many side by side, on any number of cores, and never
// when it does not: stuck is set (and the held scenarios let go) when they
// have not gathered in flightWait.
type flight struct {
	mu          sync.Mutex
	tick        int
	first, last []int // each scenario's first and last tick, 0 before its first month-end
	hold, in    int
	gathered    chan struct{}
	letGo       sync.Once
	stuck       bool
}

// flightWait is how long the held scenarios wait for each other: reached
// only when the solve never has hold scenarios in flight at once, the
// failure the hold is there to show.
const flightWait = 30 * time.Second

func watch(opts []Options, hold int) *flight {
	f := &flight{first: make([]int, len(opts)), last: make([]int, len(opts)), hold: hold, gathered: make(chan struct{})}
	for k := range opts {
		opts[k].MonthEndCashFlow = func(int, *Result) float64 {
			f.mu.Lock()
			f.tick++
			arrived := f.first[k] == 0
			if arrived {
				f.first[k] = f.tick
				f.in++
				if f.in == f.hold {
					f.letGo.Do(func() { close(f.gathered) })
				}
			}
			f.last[k] = f.tick
			f.mu.Unlock()
			if !arrived {
				return 0
			}
			select {
			case <-f.gathered:
			case <-time.After(flightWait):
				f.letGo.Do(func() {
					f.mu.Lock()
					f.stuck = true
					f.mu.Unlock()
					close(f.gathered)
				})
			}
			f.mu.Lock()
			f.tick++
			f.last[k] = f.tick
			f.mu.Unlock()
			return 0
		}
	}
	return f
}

// most is the most scenarios in flight at one tick. Some scenario's first
// tick is such a tick.
func (f *flight) most() int {
	most := 0
	for i := range f.first {
		n := 0
		for j := range f.first {
			if f.first[j] <= f.first[i] && f.first[i] <= f.last[j] {
				n++
			}
		}
		most = max(most, n)
	}
	return most
}

// finishOrder is the scenarios (from 1) in the order their last projection
// ended.
func (f *flight) finishOrder() []int {
	order := make([]int, len(f.last))
	for k := range order {
		order[k] = k + 1
	}
	slices.SortFunc(order, func(a, b int) int { return f.last[a-1] - f.last[b-1] })
	return order
}

// TestScenarioSolvesSideBySide: the nine scenarios of a run-off set run
// one after another in the set's order under a bound of 1, and exactly as
// many at once as the bound allows under a bound of 2, of 4, of more than
// the set has (all nine) and of 0 (the machine's cores), the same answer
// in the same number of iterations every time. Nothing here reads a wall
// clock, so it holds on one core and on a busy machine; how much sooner a
// set finishes side by side is BenchmarkScenarioSolves's to measure.
func TestScenarioSolvesSideBySide(t *testing.T) {
	const n = 9
	var serial SetResult
	for _, workers := range []int{1, 2, 4, 16, 0} {
		atOnce := min(workers, n)
		if workers == 0 {
			atOnce = min(runtime.NumCPU(), n)
		}
		cfgs, opts := scenarioSet(t, n, 10, 60, tradingStrategy+noBorrowing)
		f := watch(opts, atOnce)
		start := time.Now()
		res, err := SolveRun{Workers: workers}.SolveSet(cfgs, opts, RunOffSet{})
		wall := time.Since(start)
		if err != nil {
			t.Fatalf("bound %d: %v", workers, err)
		}
		if !res.Settled {
			t.Fatalf("bound %d: not settled: %s", workers, res.Reason)
		}
		t.Logf("bound %d: at most %d scenarios at once, finish order %v, %v (not checked)", workers, f.most(), f.finishOrder(), wall)
		if f.stuck {
			t.Errorf("bound %d: %d scenarios were never in flight at once", workers, atOnce)
		}
		for k, tick := range f.first {
			if tick == 0 {
				t.Errorf("bound %d: scenario %d projected nothing", workers, k+1)
			}
		}
		if got := f.most(); got != atOnce {
			t.Errorf("bound %d: at most %d scenarios' projections in flight at once, want %d", workers, got, atOnce)
		}
		if workers == 1 {
			serial = res
			if order := f.finishOrder(); !slices.IsSorted(order) {
				t.Errorf("bound 1: finish order %v, want the set's", order)
			}
			continue
		}
		if serial.StartMarketValue != res.StartMarketValue || !slices.Equal(serial.PerScenario, res.PerScenario) || serial.Iterations != res.Iterations {
			t.Errorf("bound 1: %v %v (%d iterations); bound %d: %v %v (%d)", serial.StartMarketValue, serial.PerScenario, serial.Iterations, workers, res.StartMarketValue, res.PerScenario, res.Iterations)
		}
	}
}

// BenchmarkScenarioSolves is the speed of a nine-scenario run-off set one
// after another (workers=1) and side by side under a bound of 4
// (workers=4). tools/perf_check.sh runs it at a release, on an idle machine,
// and fails unless workers=4 takes at most 80% of workers=1's time: the
// requirement TestScenarioSolvesSideBySide held to until 2026-12-22, when
// two hosted runs failed it at 81% and 85% for want of a free second
// processor, not for anything in the solve.
func BenchmarkScenarioSolves(b *testing.B) {
	for _, workers := range []int{1, 4} {
		b.Run(fmt.Sprintf("workers=%d", workers), func(b *testing.B) {
			for range b.N {
				b.StopTimer()
				cfgs, opts := scenarioSet(b, 9, 60, 180, tradingStrategy+noBorrowing)
				b.StartTimer()
				res, err := SolveRun{Workers: workers}.SolveSet(cfgs, opts, RunOffSet{})
				if err != nil {
					b.Fatal(err)
				}
				if !res.Settled {
					b.Fatalf("not settled: %s", res.Reason)
				}
			}
		})
	}
}

// TestSolveSetBoundsAgree: a nine-scenario run-off set, and a sufficiency set
// on a portfolio that borrows, solved with a bound of 1 and of 8: every
// field of the results identical, exact (every projection at every answer
// included, its trades too).
func TestSolveSetBoundsAgree(t *testing.T) {
	borrowing := "strategy: {kind: invest_new_money, weights: {t5: 0.2, cash: 0.8}, shortfall: borrow, beyond_limit: sell_pro_rata}\ncash: {borrowing_rate: 0.05, borrowing_limit_pct: 0.05}\n"
	for _, tc := range []struct {
		name, strategy string
		target         SetTarget
	}{
		{"run-off", tradingStrategy + noBorrowing, RunOffSet{}},
		{"sufficiency, borrowing", borrowing, Sufficiency{Held: 20000, Statistic: Statistic{Kind: StatisticCTE, Level: 0.7}}},
	} {
		var got [2]SetResult
		for i, w := range []int{1, 8} {
			cfgs, opts := scenarioSet(t, 9, 30, 180, tc.strategy)
			res, err := SolveRun{Workers: w}.SolveSet(cfgs, opts, tc.target)
			if err != nil {
				t.Fatalf("%s, bound %d: %v", tc.name, w, err)
			}
			got[i] = res
		}
		if !got[0].Settled {
			t.Errorf("%s: not settled: %s", tc.name, got[0].Reason)
		}
		if tc.name != "run-off" && got[0].Result.BeyondLimit == nil {
			t.Errorf("%s: no borrowing at the answer", tc.name)
		}
		if !reflect.DeepEqual(got[0], got[1]) {
			t.Errorf("%s: bound 1 and bound 8 differ: required %v and %v, binding %+v and %+v, iterations %d and %d", tc.name,
				got[0].StartMarketValue, got[1].StartMarketValue, got[0].Binding, got[1].Binding, got[0].Iterations, got[1].Iterations)
		}
	}
}

// TestSolveSetLowestError: scenarios 4 and 7 of the set fail at their first
// projection: the error is scenario 4's, worded exactly as one after
// another words it, over 20 runs. And with 7 failing at once and 4 only
// late in its search (a panic, its error): scenario 4's, every run.
func TestSolveSetLowestError(t *testing.T) {
	failAt := func(opts []Options, k int) { opts[k].Months++ } // its liability stream is a month short: Project refuses it
	cfgs, opts := scenarioSet(t, 9, 10, 60, tradingStrategy+noBorrowing)
	failAt(opts, 3)
	failAt(opts, 6)
	_, err := SolveRun{Workers: 1}.SolveSet(cfgs, opts, RunOffSet{})
	if err == nil || !strings.HasPrefix(err.Error(), "scenario 4 of the set: ") {
		t.Fatalf("one after another: %v", err)
	}
	want := err.Error()
	for run := range 20 {
		cfgs, opts := scenarioSet(t, 9, 10, 60, tradingStrategy+noBorrowing)
		failAt(opts, 6)
		late := 0
		opts[3].MonthEndCashFlow = func(int, *Result) float64 {
			if late++; late == 150 { // in its third projection, long after 7 has failed
				panic("late")
			}
			return 0
		}
		_, err := SolveRun{Workers: 8}.SolveSet(cfgs, opts, RunOffSet{})
		if err == nil || !strings.HasPrefix(err.Error(), "scenario 4 of the set: internal error: late") {
			t.Fatalf("run %d: %v, want scenario 4's error", run+1, err)
		}
		cfgs, opts = scenarioSet(t, 9, 10, 60, tradingStrategy+noBorrowing)
		failAt(opts, 3)
		failAt(opts, 6)
		if _, err := (SolveRun{Workers: 8}).SolveSet(cfgs, opts, RunOffSet{}); err == nil || err.Error() != want {
			t.Fatalf("run %d: %v, want %q", run+1, err, want)
		}
	}
}

// TestSolveSetPanicAndCancel: a panic in one scenario's projection is that
// scenario's error, not a crash; a canceled run stops every scenario at
// its next trial with the context's error. Either way no goroutine is left
// running once the solve returns.
func TestSolveSetPanicAndCancel(t *testing.T) {
	before := runtime.NumGoroutine()
	cfgs, opts := scenarioSet(t, 9, 10, 60, tradingStrategy+noBorrowing)
	calls := 0
	opts[4].MonthEndCashFlow = func(int, *Result) float64 {
		if calls++; calls == 100 {
			panic("injected")
		}
		return 0
	}
	_, err := SolveRun{Workers: 8}.SolveSet(cfgs, opts, RunOffSet{})
	if err == nil || !strings.HasPrefix(err.Error(), "scenario 5 of the set: internal error: injected") {
		t.Errorf("a panic in scenario 5: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfgs, opts = scenarioSet(t, 9, 10, 60, tradingStrategy+noBorrowing)
	var once sync.Once
	for k := range opts {
		opts[k].MonthEndCashFlow = func(int, *Result) float64 { once.Do(cancel); return 0 }
	}
	if _, err := (SolveRun{Context: ctx, Workers: 8}).SolveSet(cfgs, opts, RunOffSet{}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Errorf("%d goroutines after the solves, %d before", n, before)
	}
}
