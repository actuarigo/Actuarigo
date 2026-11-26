package compile

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// pooledFixture is fixture's model with both blocks pooled (trad: term and
// preneed; wl: whole life), so a VM-20 subgroup may hold them together.
func pooledFixture(t *testing.T) *runner.Model {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	o := fixtureOptions(t, filepath.Join(td, "modelpoints_term.csv"), false, "")
	write(t, filepath.Dir(o.Projection), "blocks.yaml", "format_version: 1\nblocks:\n"+
		"  - {name: trad, entity: re_bm, fungibility: pooled, lines: [term, preneed]}\n"+
		"  - {name: wl, entity: re_bm, fungibility: pooled, lines: [whole_life]}\n")
	m, err := runner.LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// chapterPlan is a plan whose rule table sends every record of the
// fixture's products to chapter vm20, with steps (under steps:).
func chapterPlan(t *testing.T, steps string) *plan.Plan {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "methods.csv", "product,issued_from,issued_before,chapter,election\nterm,,,vm20,\nwhole_life,,,vm20,\npreneed,,,vm20,\n")
	return load(t, registry(t), write(t, dir, "plan.yaml", "format_version: 1\nregime: us_stat\nmethods: {table: methods.csv}\nsteps:\n"+steps))
}

// reserves are made-up scenario values: reserve k = 10k floored at floor
// (0: none), in a scrambled order, scenario numbers 1 to n.
func madeUpReserves(n int, floor float64) ([]assets.ScenarioReserve, []int) {
	rs := make([]assets.ScenarioReserve, n)
	scens := make([]int, n)
	for i := range n {
		k := (7*i)%n + 1 // a permutation of 1..n (7 and 20 coprime)
		u := 10 * float64(k)
		rs[i] = assets.ScenarioReserve{Reserve: max(u, floor), Unfloored: u, GPVAD: u - 50, Month: k}
		scens[i] = i + 1
	}
	return rs, scens
}

// US3a §3, §5.5, §2, §5.4: a VM-20 subgroup of two blocks solved as one
// (aggregate: subgroups, the valuation file's subgroups of the step's
// chapter): one solve across both blocks (solveBlocksHook, a stub: the
// fixture has no asset segment), its reserve an entity scalar read once by
// <step>.subgroup; each block's own reserve at the subgroup's answer on its
// member; every scenario's values kept (keep: scenarios) and read by the
// compose statistics. The stub's made-up 20 scenarios are reserve 10k
// floored at 185; by hand, CTE 70 of the floored (the 6 largest: 200, 190,
// then 185 four times) is 1130/6 and CTE 65 of the unfloored (the 7
// largest, 200 to 140) is 1190/7 = 170; the largest is 200 at the
// scenario holding k = 20.
func TestSubgroupSolve(t *testing.T) {
	m := pooledFixture(t)
	p := chapterPlan(t, `  - id: sr
    kind: run
    per: block
    scope: {chapter: vm20}
    solve: {target: collar, statistic: {cte: 0.70}, args: {width: 0.02}, floor: 185, aggregate: subgroups, keep: scenarios}
  - {id: total, kind: compose, per: entity, level: entity, fn: sum, of: [sr.subgroup]}
  - {id: cte70, kind: compose, per: entity, level: entity, fn: cte, of: [sr.subgroup], args: {level: 0.70}}
  - {id: cte65u, kind: compose, per: entity, level: entity, fn: cte, of: [sr.subgroup], args: {level: 0.65, value: unfloored}}
  - {id: worst, kind: compose, per: entity, level: entity, fn: max_over_scenarios, of: [sr.subgroup]}
  - {id: own, kind: compose, per: block, level: block, fn: sum, of: [sr]}
`)
	setup := reporting.Setup{Regime: "us_stat", USStat: reporting.USStat{Chapters: map[string]reporting.ChapterChoices{"vm20": {
		Subgroups: []reporting.BlockGroup{{Name: "pool", Blocks: []string{"trad", "wl"}}}}}}}
	rs, scens := madeUpReserves(20, 185)
	own := [][]assets.ScenarioReserve{make([]assets.ScenarioReserve, 20), make([]assets.ScenarioReserve, 20)}
	for k := range 20 {
		own[0][k] = assets.ScenarioReserve{Reserve: float64(k + 1), Unfloored: float64(k + 1)}     // trad: 1..20
		own[1][k] = assets.ScenarioReserve{Reserve: 100 + float64(k), Unfloored: 100 + float64(k)} // wl: 100..119
	}
	var calls [][]runner.BlockSolve
	var floors []float64
	oldOne, oldMany := solveBlockHook, solveBlocksHook
	defer func() { solveBlockHook, solveBlocksHook = oldOne, oldMany }()
	solveBlockHook = func(context.Context, *runner.Model, runner.BlockSolve) (runner.SolveOutcome, error) {
		t.Fatal("a subgroup's block solved alone")
		return runner.SolveOutcome{}, nil
	}
	solveBlocksHook = func(_ context.Context, _ *runner.Model, bss []runner.BlockSolve, shares []float64) (runner.SolveOutcome, error) {
		calls = append(calls, bss)
		if c, ok := bss[0].Target.(*assets.Collar); ok && c.Floor != nil {
			floors = append(floors, *c.Floor)
		}
		r := assets.SetResult{SolveResult: assets.SolveResult{Settled: true}, Reserve: 1130.0 / 6, ScenarioReserves: rs, SegmentReserves: own}
		return runner.SolveOutcome{SetResult: r, Scenarios: scens}, nil
	}
	g, req, err := Compile(setup, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || len(calls[0]) != 2 || calls[0][0].Block != "trad" || calls[0][1].Block != "wl" {
		t.Fatalf("solves %+v: want one across trad and wl", calls)
	}
	if len(floors) != 1 || floors[0] != 185 {
		t.Errorf("floors %v", floors)
	}
	scalar := func(id string) runner.Scalar {
		t.Helper()
		out, _ := rep.Output(id)
		r, ok := out.(*Result)
		if !ok || len(r.Scalars) != 1 {
			n, _ := rep.Node(id)
			t.Fatalf("%s: %#v (%s)", id, out, n.Error)
		}
		return r.Scalars[0]
	}
	if s := scalar("us_stat/total/entity=re_bm"); math.Abs(s.Value-1130.0/6) > 1e-12 {
		t.Errorf("the entity's sum of subgroups %+v, want the subgroup's reserve once", s)
	}
	if s := scalar("us_stat/cte70/entity=re_bm"); math.Abs(s.Value-1130.0/6) > 1e-12 {
		t.Errorf("CTE 70 floored %v, want %v", s.Value, 1130.0/6)
	}
	if s := scalar("us_stat/cte65u/entity=re_bm"); math.Abs(s.Value-170) > 1e-12 {
		t.Errorf("CTE 65 unfloored %v, want 170", s.Value)
	}
	if s := scalar("us_stat/worst/entity=re_bm"); s.Value != 200 {
		t.Errorf("largest %v, want 200", s.Value)
	}
	// Each block's own: CTE 70 of its own values (trad 15..20: 17.5; wl
	// 114..119: 116.5), a block scalar on its member.
	for blk, want := range map[string]float64{"trad": 17.5, "wl": 116.5} {
		if s := scalar("us_stat/sr/block=" + blk); s.Level != runner.LevelBlock || s.Owner != blk || math.Abs(s.Value-want) > 1e-12 {
			t.Errorf("block %s own %+v, want %v", blk, s, want)
		}
		if s := scalar("us_stat/own/block=" + blk); math.Abs(s.Value-want) > 1e-12 {
			t.Errorf("block %s compose over its own %v", blk, s.Value)
		}
	}
	out, _ := rep.Output("us_stat/sr/subgroup=pool")
	sub := out.(*Result)
	if s := sub.Scalars[0]; s.Level != runner.LevelEntity || s.Owner != "re_bm" {
		t.Errorf("subgroup scalar %+v", s)
	}
	if len(sub.ScenarioScalars) != 80 || sub.ScenarioScalars[0].Scenario != 1 || sub.ScenarioScalars[0].Name != "sr"+KeptReserve {
		t.Errorf("kept %d scenario scalars, first %+v", len(sub.ScenarioScalars), sub.ScenarioScalars[0])
	}
}

// A blank subgroup (no subgroups in the valuation file) is each block
// alone: exactly the per-block solve (D5).
func TestSubgroupBlank(t *testing.T) {
	m := pooledFixture(t)
	p := chapterPlan(t, "  - {id: sr, kind: run, per: block, scope: {chapter: vm20}, solve: {target: collar, args: {width: 0.02}, aggregate: subgroups}}\n")
	q := chapterPlan(t, "  - {id: sr, kind: run, per: block, scope: {chapter: vm20}, solve: {target: collar, args: {width: 0.02}}}\n")
	var blocks []string
	old := solveBlockHook
	defer func() { solveBlockHook = old }()
	solveBlockHook = func(_ context.Context, _ *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
		blocks = append(blocks, bs.Block)
		return runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{Settled: true}, Reserve: 5}, Scenarios: bs.Scenarios}, nil
	}
	ga, _, err := Compile(reporting.Setup{Regime: "us_stat"}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ga.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(blocks, []string{"trad", "wl"}) {
		t.Errorf("solves %v: want each block alone", blocks)
	}
	// The same nodes as the step without aggregate, but for the args text.
	gb, _, err := Compile(reporting.Setup{Regime: "us_stat"}, []*plan.Plan{q}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(g *rungraph.Graph) (out []string) {
		for _, n := range g.Nodes() {
			out = append(out, n.ID)
		}
		slices.Sort(out)
		return out
	}
	if !slices.Equal(ids(ga), ids(gb)) {
		t.Errorf("nodes %v and %v", ids(ga), ids(gb))
	}
}

// US3a §1: the solve's choices reach the collar: a scenario column discount
// (VM-20 7.H.4: the one-year Treasury × 1.05), stated starting assets from
// a step, a floor from a setting; a blank discount is the earned rate.
func TestSolveChoicesReachTheCollar(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: k
settings:
  - {name: f, kind: number, default: 7}
steps:
  - {id: held, kind: derived, per: block, fn: scale, args: {by: 500}}
  - {id: sr, kind: run, per: block, solve: {target: collar, discount: {scenario_column: {tenor: 1y, factor: 1.05}}, starting_assets: {amount: held}, floor: setting.f}}
  - {id: dr, kind: run, per: block, solve: {target: collar, starting_assets: {collar: {low: 0.98, high: 1.02}}}}
`))
	got := map[string][]*assets.Collar{}
	old := solveBlockHook
	defer func() { solveBlockHook = old }()
	solveBlockHook = func(_ context.Context, _ *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
		c := bs.Target.(*assets.Collar)
		key := "dr"
		if c.Amount != nil {
			key = "sr"
		}
		got[key] = append(got[key], c)
		return runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{Settled: true}, Reserve: 1}, Scenarios: bs.Scenarios}, nil
	}
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	if _, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil); err != nil {
		t.Fatal(err)
	}
	if len(got["sr"]) != 2 || len(got["dr"]) != 2 {
		t.Fatalf("collars %v", got)
	}
	for _, c := range got["sr"] {
		d := c.Discount
		if d.Kind != assets.DiscountScenarioColumn || d.Column.Tenor != "1y" || d.Column.Scalar != 1.05 || d.Column.Spread != 0 {
			t.Errorf("discount %+v", d)
		}
		if *c.Amount != 500 || c.Floor == nil || *c.Floor != 7 {
			t.Errorf("amount %v, floor %v", *c.Amount, c.Floor)
		}
	}
	for _, c := range got["dr"] {
		if c.Discount.Kind != assets.DiscountEarnedRate || c.Low != 0.98 || c.High != 1.02 || c.Amount != nil || c.Floor != nil {
			t.Errorf("collar %+v", c)
		}
	}
	// A choice a run-off does not take is a requirement naming it.
	q := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: run_off, floor: 3}}\n"))
	_, req, err = Compile(reporting.Setup{}, []*plan.Plan{q}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Missing) != 1 || req.Missing[0].Name != "run_off (a run_off solve takes no floor (a collar's choice))" {
		t.Errorf("requirements %+v", req.Missing)
	}
}

// US3a §4, §5.6: max_of_solves over the same solve on two asset overlays
// (the company's rules and a prescribed alternative) takes the larger and
// says which binds; each variant's own value stays on its step.
func TestMaxOfSolves(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	dir := t.TempDir()
	write(t, dir, "ov1.yaml", "format_version: 1\nasset_overlay: company\nforbid: [borrowing]\n")
	write(t, dir, "ov2.yaml", "format_version: 1\nasset_overlay: alternative\nforbid: [borrowing, external_sales]\n")
	p := load(t, reg, write(t, dir, "plan.yaml", `format_version: 1
regime: k
steps:
  - {id: company, kind: run, per: block, asset_overlay: ov1.yaml, solve: {target: run_off}}
  - {id: alternative, kind: run, per: block, asset_overlay: ov2.yaml, solve: {target: run_off}}
  - {id: modelled, kind: compose, per: block, fn: max_of_solves, of: [company, alternative]}
`))
	old := solveBlockHook
	defer func() { solveBlockHook = old }()
	solveBlockHook = func(_ context.Context, _ *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
		v := 100.0 // the company's
		if len(bs.Overlay.Forbid) == 2 {
			v = 120 // the alternative's, larger on trad
			if bs.Block == "wl" {
				v = 80
			}
		}
		return runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{Settled: true, StartMarketValue: v}}, Scenarios: bs.Scenarios}, nil
	}
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for blk, want := range map[string]struct {
		v       float64
		binding string
	}{"trad": {120, "alternative"}, "wl": {100, "company"}} {
		out, _ := rep.Output("k/modelled/block=" + blk)
		r, ok := out.(*Result)
		if !ok || len(r.Scalars) != 1 || r.Scalars[0].Value != want.v || r.Scalars[0].Owner != blk || len(r.Notes) != 1 || !strings.HasPrefix(r.Notes[0], "binding variant: "+want.binding+" ") {
			t.Errorf("block %s: %#v, want %v binding %s", blk, out, want.v, want.binding)
		}
	}
	// Fewer than two solves, or a step that is no solve, is a requirement.
	q := load(t, reg, write(t, dir, "plan2.yaml", "format_version: 1\nregime: k\nsteps:\n  - {id: a, kind: run, per: block, solve: {target: run_off}}\n  - {id: x, kind: derived, per: block, fn: scale, args: {by: 1}}\n  - {id: c, kind: compose, per: block, fn: max_of_solves, of: [a, x]}\n"))
	_, req, err = Compile(reporting.Setup{}, []*plan.Plan{q}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Inputs) != 1 || !strings.HasPrefix(req.Inputs[0].What, "max_of_solves compares solves, and x is not a run step with a solve") {
		t.Errorf("requirements %+v", req.Inputs)
	}
}

// US3a §2.2: weighted, a weighted pair of two statistics (VM-22 9.C.3):
// first + E × max(0, second − first); blank E is 1.
func TestWeightedPair(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: k
steps:
  - {id: best, kind: derived, per: block, fn: scale, args: {by: 100}}
  - {id: adjusted, kind: derived, per: block, fn: scale, args: {by: 140}}
  - {id: sr, kind: compose, per: block, level: block, fn: weighted, of: [best, adjusted], args: {weight: 0.25}}
  - {id: whole, kind: compose, per: block, level: block, fn: weighted, of: [best, adjusted]}
  - {id: below, kind: compose, per: block, level: block, fn: weighted, of: [adjusted, best], args: {weight: 0.25}}
`))
	g, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]float64{"sr": 110, "whole": 140, "below": 140} {
		out, _ := rep.Output("k/" + id + "/block=trad")
		if r, ok := out.(*Result); !ok || len(r.Scalars) != 1 || r.Scalars[0].Value != want {
			t.Errorf("%s: %#v, want %v", id, out, want)
		}
	}
}

// US3a §3.1 (US2b §5, VM-20 7.D.2): a chapter's solve on a block of two
// chapters' records starts from the chapter's share of the segment, the
// block's asset split scalar asset_split.vm20. The built-in US stat basis
// with its VM-20 chapter's steps replaced by one collar.
func TestChapterSolveReadsSplitShare(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	proj, err := filepath.Abs("../../testdata/reporting/us_stat/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, err := runner.LoadModel(runner.Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../regimes/us_stat")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "vm20/plan.yaml", "format_version: 1\nregime: us_stat_vm20\nsteps:\n  - {id: sr, kind: run, per: block, solve: {target: collar, args: {width: 0.02}}}\n")
	p := load(t, registry(t), filepath.Join(dir, "plan.yaml"))
	var shares [][]float64
	var blocks []string
	oldOne, oldMany := solveBlockHook, solveBlocksHook
	defer func() { solveBlockHook, solveBlocksHook = oldOne, oldMany }()
	solveBlockHook = func(_ context.Context, _ *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
		t.Errorf("block %s solved without its share", bs.Block)
		return runner.SolveOutcome{}, nil
	}
	solveBlocksHook = func(_ context.Context, _ *runner.Model, bss []runner.BlockSolve, s []float64) (runner.SolveOutcome, error) {
		shares, blocks = append(shares, s), append(blocks, bss[0].Block)
		return runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{Settled: true}, Reserve: 1}, Scenarios: bss[0].Scenarios}, nil
	}
	g, _, err := Compile(reporting.Setup{Regime: "us_stat"}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := rep.Output("us_stat/asset_split/block=life")
	want := math.NaN()
	for _, s := range out.(*Result).Scalars {
		if s.Name == "asset_split.vm20" {
			want = s.Value
		}
	}
	if !(want > 0 && want < 1) || len(shares) != 1 || blocks[0] != "life" || len(shares[0]) != 1 || shares[0][0] != want {
		t.Errorf("shares %v on %v, want the life block's VM-20 share %v", shares, blocks, want)
	}
}

// A chapter's split share of 0 (no opening reserve under statutory_reserve,
// a specified 0) reaches the solve as 0, never as the whole segment; a
// block with no split node takes its whole segment, 1.
func TestSplitShareZero(t *testing.T) {
	in := rungraph.Inputs{"split/block=a": &Result{Scalars: []runner.Scalar{{Name: "asset_split.vm20", Level: runner.LevelBlock, Owner: "a", Value: 0}}}}
	got, why := splitShares(in, []solveBlockRun{{block: "a", shareID: "split/block=a", shareName: "asset_split.vm20"}, {block: "b"}})
	if why != "" || !slices.Equal(got, []float64{0, 1}) {
		t.Errorf("shares %v (%s), want [0 1]", got, why)
	}
	if got, _ := splitShares(in, []solveBlockRun{{block: "b"}}); got != nil {
		t.Errorf("no split read: %v, want nil", got)
	}
}
