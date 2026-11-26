package runner

import (
	"context"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

// projectedLines runs o and returns each line's result as written, and the
// run's shared state.
func projectedLines(t *testing.T, o Options) (shared, map[string]*lineResult) {
	t.Helper()
	results := map[string]*lineResult{}
	var sh0 shared
	lineWritten = func(pl *preparedLine, o Options, sh shared, dir string, lr *lineResult) error {
		results[pl.line.Name], sh0 = lr, sh
		return nil
	}
	defer func() { lineWritten = nil }()
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("no line written")
	}
	return sh0, results
}

// TestSolveBlockRunOff solves the default (pooled) block of the earned rate
// fixture under the starter strategy, which sells for its shortfalls: the
// solve settles with the least monthly value within the tolerance of 0,
// projects no line (engine.Run is not called during it) and reads the
// liabilities as the statements' asset projection does.
func TestSolveBlockRunOff(t *testing.T) {
	dir := earnedModel(t, nil)
	sh, results := projectedLines(t, earnedOptions(dir, filepath.Join(t.TempDir(), "out")))
	st := sh.settings.Structure
	if st == nil || len(st.Blocks) != 1 {
		t.Fatalf("structure %+v: want the one default block", st)
	}
	block := st.Blocks[0]
	block.Strategy = "starter_fixed"
	before := engineRuns.Load()
	res, err := solveBlockRunOff(sh, &block, 1, results)
	if err != nil {
		t.Fatal(err)
	}
	if n := engineRuns.Load() - before; n != 0 {
		t.Errorf("the solve projected %d lines", n)
	}
	if !res.Settled {
		t.Fatalf("not settled: %s", res.Reason)
	}
	if res.Result.OpeningCash != 0 {
		t.Errorf("a pooled block's opening cash %v, want 0", res.Result.OpeningCash)
	}
	total := projection.NewAggregate(results[block.Lines[0]].res.Groups[projection.TotalGroup].Len())
	for _, name := range block.Lines {
		total.Merge(results[name].res.Groups[projection.TotalGroup].Clone())
	}
	liab := financials.LiabilityNetCashFlows(total)
	for i, v := range res.Result.LiabilityCashFlow {
		if v != liab[i] {
			t.Fatalf("month %d: the solve's liability cash flow %v, want %v", i+1, v, liab[i])
		}
	}
	if v, err := (assets.RunOff{}).Value(res.Result, liab); err != nil || math.Abs(v) > 0.005 {
		t.Errorf("least monthly value %v (%v) at s = %v", v, err, res.Scale)
	}
	if !(res.Scale > 0 && res.StartMarketValue > 0) {
		t.Errorf("scale %v, start market value %v", res.Scale, res.StartMarketValue)
	}
	t.Logf("s = %v, start market value %.2f, %d iterations", res.Scale, res.StartMarketValue, res.Iterations)

	// Standalone: the segment's own opening cash, scaled with the holdings;
	// more cash at the start needs a smaller scale.
	seg := &st.Segments[0]
	seg.OpeningCash = 50000
	defer func() { seg.OpeningCash = 0 }()
	block.Fungibility = projection.FungibilityStandalone
	alone, err := solveBlockRunOff(sh, &block, 1, results)
	if err != nil {
		t.Fatal(err)
	}
	if !alone.Settled || alone.Result.OpeningCash != alone.Scale*50000 || !(alone.Scale < res.Scale) {
		t.Errorf("standalone: settled %v, s = %v (pooled %v), opening cash %v", alone.Settled, alone.Scale, res.Scale, alone.Result.OpeningCash)
	}
}

// A block whose strategy borrows is refused with the run-off sentence.
func TestSolveBlockRunOffRefusesBorrowing(t *testing.T) {
	strat := fileText(t, "strategies/starter_fixed.yaml", "shortfall: sell_shortest", "shortfall: borrow")
	dir := earnedModel(t, map[string]string{"strategies/starter_fixed.yaml": strat})
	sh, results := projectedLines(t, earnedOptions(dir, filepath.Join(t.TempDir(), "out")))
	block := sh.settings.Structure.Blocks[0]
	block.Strategy = "starter_fixed"
	_, err := solveBlockRunOff(sh, &block, 1, results)
	if err == nil || !strings.Contains(err.Error(), "the run-off solve funds shortfalls by selling: set a sale rule in the asset overlay") {
		t.Fatalf("%v", err)
	}
}

// TestSolveBlockCoupled: the strong feedback fixture's block (one FDA line
// crediting the asset pool's earned rate, method earned on asset_portfolio
// financials) solved for run-off over scenario 1. The solve projects the
// coupled line on the segment's starting guess, then again on each earned
// path the segment's solved projection gives, until the path moves less
// than 1 bp (the guess's projection is the run's first earned pass,
// already in the store); a second identical solve reads every one of those projections
// from the store (0 projections) and gives the same answer to the bit.
func TestSolveBlockCoupled(t *testing.T) {
	dir, _ := filepath.Abs("../../testdata/earned_strong_feedback")
	o := Options{Projection: filepath.Join(dir, "projection.yaml"), Financials: filepath.Join(dir, "financials.yaml"), Strategy: "starter_fixed",
		Reserves: "none", Nonforfeiture: "none", Workers: 1, Out: filepath.Join(t.TempDir(), "out"), Store: t.TempDir()}
	results := map[string]*lineResult{}
	var sh shared
	var coupled []*preparedLine
	var lo Options
	lineWritten = func(pl *preparedLine, o Options, s shared, dir string, lr *lineResult) error {
		results[pl.line.Name], sh, lo = lr, s, o
		if readsPool(pl.basis, s.finCfg) {
			coupled = append(coupled, pl)
		}
		return nil
	}
	defer func() { lineWritten = nil }()
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if len(coupled) != 1 || sh.lcf == nil {
		t.Fatalf("%d coupled lines, store %v: want the FDA and a store", len(coupled), sh.lcf != nil)
	}
	block := sh.settings.Structure.Blocks[0]
	block.Strategy = "starter_fixed"
	bs := blockSolve{Scenarios: []int{1}, Target: assets.RunOffSet{}}
	settings, scenario := coupled[0].engine.RunSettings(), coupled[0].engine.Scenario()
	before := engineRuns.Load()
	first, err := solveBlock(context.Background(), lo, sh, &block, bs, []map[string]*lineResult{results}, coupled)
	if err != nil {
		t.Fatal(err)
	}
	// The solve puts the coupled line's engine back on its own scenario and
	// earned path.
	if !reflect.DeepEqual(coupled[0].engine.RunSettings(), settings) || coupled[0].engine.Scenario() != scenario {
		t.Error("the solve left the coupled line's engine on its scenario or earned path")
	}
	projected := engineRuns.Load() - before
	if !first.Settled || !first.EarnedSettled || first.Move > earnedTolerance {
		t.Fatalf("settled %v, earned settled %v (%s), move %v", first.Settled, first.EarnedSettled, first.Reason, first.Move)
	}
	// The starting guess is read from the store: the run's own first
	// earned rate pass projected the line on the same guess, scenario 1,
	// and stored it keyed by that path (VB01_3a). Each re-projection on a
	// new path is one projection.
	if first.Reprojected < 1 || projected != int64(first.Reprojected) {
		t.Errorf("re-projected %d times, %d projections: want at least once, one projection a new path, and the guess from the store", first.Reprojected, projected)
	}
	t.Logf("%s; %d passes; s = %v; move %.6f (month %d)", first.ReadBack(), first.Passes, first.Scale, first.Move, first.Month)

	before = engineRuns.Load()
	second, err := solveBlock(context.Background(), lo, sh, &block, bs, []map[string]*lineResult{results}, coupled)
	if err != nil {
		t.Fatal(err)
	}
	if n := engineRuns.Load() - before; n != 0 {
		t.Errorf("the second solve projected %d times", n)
	}
	if second.Scale != first.Scale || second.Reprojected != first.Reprojected || second.Passes != first.Passes {
		t.Errorf("second solve s = %v, %d re-projections; first %v, %d", second.Scale, second.Reprojected, first.Scale, first.Reprojected)
	}
	if !strings.HasPrefix(first.ReadBack(), "Solve: on · ") || !strings.Contains(first.ReadBack(), "binding scenario 1 · coupled lines re-projected") {
		t.Errorf("read-back %q", first.ReadBack())
	}

	// With no coupled lines the block's liabilities are the results as
	// given, and nothing is projected.
	before = engineRuns.Load()
	plain, err := solveBlock(context.Background(), lo, sh, &block, bs, []map[string]*lineResult{results}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := engineRuns.Load() - before; n != 0 || plain.Passes != 1 || plain.Reprojected != 0 {
		t.Errorf("no coupled lines: %d projections, %d passes, %d re-projections", n, plain.Passes, plain.Reprojected)
	}
}
