package runner

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/scenarios"
)

// subgroupFeedback is TestSolveBlockCoupled's model run once: its block, the
// lines' results, the run's options and shared state.
func subgroupFeedback(t *testing.T) (shared, Options, map[string]*lineResult, blockPart) {
	t.Helper()
	dir, _ := filepath.Abs("../../testdata/earned_strong_feedback")
	o := Options{Projection: filepath.Join(dir, "projection.yaml"), Financials: filepath.Join(dir, "financials.yaml"), Strategy: "starter_fixed",
		Nonforfeiture: "none", Workers: 1, Out: filepath.Join(t.TempDir(), "out"), Store: t.TempDir()}
	results := map[string]*lineResult{}
	var sh shared
	var lo Options
	lineWritten = func(pl *preparedLine, o Options, s shared, dir string, lr *lineResult) error {
		results[pl.line.Name], sh, lo = lr, s, o
		return nil
	}
	defer func() { lineWritten = nil }()
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	block := sh.settings.Structure.Blocks[0]
	block.Strategy = "starter_fixed"
	return sh, lo, results, blockPart{block: &block, results: []map[string]*lineResult{results}}
}

// US3a §3: a solve across two blocks under one scale (solveBlocks). Two
// copies of one block (no coupled lines: the lines' results as given) on a
// fixed discount: at every scale the copies' starting assets and summed
// deficiencies are exactly twice the one block's, so the collar finds the
// same scale and the subgroup's reserve is exactly twice the block's.
func TestSolveBlocksAcrossCopies(t *testing.T) {
	sh, lo, _, part := subgroupFeedback(t)
	curve := &scenarios.NamedCurve{Name: "flat", StartingCurve: scenarios.StartingCurve{
		Tenors: []scenarios.Tenor{{Label: "1y", Months: 12}, {Label: "10y", Months: 120}}, Values: []float64{0.03, 0.03},
		Rates: scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual}}}
	d, err := assets.CurveDiscount(curve, sh.settings.RunConfig().HorizonMonths+1)
	if err != nil {
		t.Fatal(err)
	}
	collar := func() *assets.Collar {
		return &assets.Collar{Width: 0.02, Statistic: assets.Statistic{Kind: assets.StatisticNone}, Discount: d, Basis: assets.ValueMarket, KeepResults: true}
	}
	one, err := solveBlocks(context.Background(), lo, sh, []blockPart{part}, blockSolve{Scenarios: []int{1}, Target: collar()})
	if err != nil {
		t.Fatal(err)
	}
	if !one.Settled {
		t.Fatalf("one block: %s", one.Reason)
	}
	two, err := solveBlocks(context.Background(), lo, sh, []blockPart{part, part}, blockSolve{Scenarios: []int{1}, Target: collar()})
	if err != nil {
		t.Fatal(err)
	}
	if !two.Settled || two.Scale != one.Scale || two.Reserve != 2*one.Reserve || len(two.Segments) != 2 {
		t.Errorf("two copies: settled %v (%s), s %v (one %v), R %v (one %v), %d segments", two.Settled, two.Reason, two.Scale, one.Scale, two.Reserve, one.Reserve, len(two.Segments))
	}
	if own := two.SegmentReserves; len(own) != 2 || own[0][0].Reserve != one.Reserve || own[1][0].Reserve != one.Reserve {
		t.Errorf("each copy's own reserve %+v, want %v", own, one.Reserve)
	}
}

// US3a §3.1: a block's share of its segment (US2b's split) scales the
// holdings and opening cash the solve starts from: a run-off needs the
// same starting assets from half the segment, at twice the scale.
func TestSolveBlocksShare(t *testing.T) {
	sh, lo, _, part := subgroupFeedback(t)
	bs := blockSolve{Scenarios: []int{1}, Target: assets.RunOffSet{}}
	whole, err := solveBlocks(context.Background(), lo, sh, []blockPart{part}, bs)
	if err != nil {
		t.Fatal(err)
	}
	half := part
	half.share, half.split = 0.5, true
	split, err := solveBlocks(context.Background(), lo, sh, []blockPart{half}, bs)
	if err != nil {
		t.Fatal(err)
	}
	if !whole.Settled || !split.Settled {
		t.Fatalf("settled %v %v", whole.Settled, split.Settled)
	}
	if math.Abs(split.StartMarketValue-whole.StartMarketValue) > 1e-6*whole.StartMarketValue || math.Abs(split.Scale-2*whole.Scale) > 1e-6*whole.Scale {
		t.Errorf("half the segment: A %v s %v; whole: A %v s %v", split.StartMarketValue, split.Scale, whole.StartMarketValue, whole.Scale)
	}
}

// A split share of 0 is no starting assets, never the whole segment
// (US2b §5: a chapter with no share holds none of the block's assets):
// every scale of nothing is nothing, so the run-off cannot be met and the
// solve ends unsettled from 0 assets. A share of 1 is the whole segment,
// as no split.
func TestSolveBlocksZeroShare(t *testing.T) {
	sh, lo, _, part := subgroupFeedback(t)
	bs := blockSolve{Scenarios: []int{1}, Target: assets.RunOffSet{}}
	whole, err := solveBlocks(context.Background(), lo, sh, []blockPart{part}, bs)
	if err != nil {
		t.Fatal(err)
	}
	none := part
	none.share, none.split = 0, true
	zero, err := solveBlocks(context.Background(), lo, sh, []blockPart{none}, bs)
	if err != nil {
		t.Fatal(err)
	}
	if zero.Settled || zero.StartMarketValue != 0 || zero.Result == nil || zero.Result.OpeningMarketValue != 0 {
		t.Errorf("share 0: settled %v (%s), starting assets %v; want none and unsettled", zero.Settled, zero.Reason, zero.StartMarketValue)
	}
	one := part
	one.share, one.split = 1, true
	all, err := solveBlocks(context.Background(), lo, sh, []blockPart{one}, bs)
	if err != nil {
		t.Fatal(err)
	}
	if all.Scale != whole.Scale || all.StartMarketValue != whole.StartMarketValue {
		t.Errorf("share 1: s %v A %v; whole: s %v A %v", all.Scale, all.StartMarketValue, whole.Scale, whole.StartMarketValue)
	}
}
