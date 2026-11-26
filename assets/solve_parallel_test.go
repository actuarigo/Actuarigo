package assets

import (
	"context"
	"errors"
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
func scenarioSet(t *testing.T, n, bonds, months int, strategy string) ([]*Config, []Options) {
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

// spans records when each scenario's projections run: the first and the
// last month-end of any of its projections (Options.MonthEndCashFlow, which
// adds nothing).
type spans struct {
	mu          sync.Mutex
	first, last []time.Time
}

func watch(opts []Options) *spans {
	s := &spans{first: make([]time.Time, len(opts)), last: make([]time.Time, len(opts))}
	for k := range opts {
		opts[k].MonthEndCashFlow = func(int, *Result) float64 {
			now := time.Now()
			s.mu.Lock()
			if s.first[k].IsZero() {
				s.first[k] = now
			}
			s.last[k] = now
			s.mu.Unlock()
			return 0
		}
	}
	return s
}

// overlaps reports whether some two scenarios' spans overlap.
func (s *spans) overlaps() bool {
	for i := range s.first {
		for j := i + 1; j < len(s.first); j++ {
			if s.first[i].Before(s.last[j]) && s.first[j].Before(s.last[i]) {
				return true
			}
		}
	}
	return false
}

// finishOrder is the scenarios (from 1) in the order their last projection
// ended.
func (s *spans) finishOrder() []int {
	order := make([]int, len(s.last))
	for k := range order {
		order[k] = k + 1
	}
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && s.last[order[j]-1].Before(s.last[order[j-1]-1]); j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
	return order
}

// TestScenarioSolvesSideBySide: with a bound of 4 the nine scenarios of
// a run-off set run side by side (their projections overlap) and the set
// finishes well inside the time it takes one after another (bound 1), the
// same answer either way. A loose ratio, so a busy machine does not fail
// it; skipped on one core.
func TestScenarioSolvesSideBySide(t *testing.T) {
	if runtime.NumCPU() < 2 {
		t.Skip("one core: nothing runs side by side")
	}
	timed := func(workers int) (time.Duration, *spans, SetResult) {
		cfgs, opts := scenarioSet(t, 9, 60, 180, tradingStrategy+noBorrowing)
		sp := watch(opts)
		start := time.Now()
		res, err := SolveRun{Workers: workers}.SolveSet(cfgs, opts, RunOffSet{})
		wall := time.Since(start)
		if err != nil {
			t.Fatal(err)
		}
		if !res.Settled {
			t.Fatalf("bound %d: not settled: %s", workers, res.Reason)
		}
		return wall, sp, res
	}
	serial, ssp, sres := timed(1)
	parallel, psp, pres := timed(4)
	t.Logf("one after another %v, finish order %v; bound 4 %v, finish order %v", serial, ssp.finishOrder(), parallel, psp.finishOrder())
	if ssp.overlaps() {
		t.Error("bound 1: two scenarios' projections overlap")
	}
	if !psp.overlaps() {
		t.Error("bound 4: no two scenarios' projections overlap")
	}
	if sres.StartMarketValue != pres.StartMarketValue || !slices.Equal(sres.PerScenario, pres.PerScenario) || sres.Iterations != pres.Iterations {
		t.Errorf("bound 1: %v %v (%d iterations); bound 4: %v %v (%d)", sres.StartMarketValue, sres.PerScenario, sres.Iterations, pres.StartMarketValue, pres.PerScenario, pres.Iterations)
	}
	if parallel > serial*4/5 {
		t.Errorf("bound 4 took %v, one after another %v: want well under", parallel, serial)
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
// scenario's error, not a crash; a cancelled run stops every scenario at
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
		t.Errorf("cancelled: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Errorf("%d goroutines after the solves, %d before", n, before)
	}
}
