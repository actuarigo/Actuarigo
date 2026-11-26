package compile

import (
	"context"
	"errors"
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

func TestOnlyHeldBaseSolveFailureMarksBlock(t *testing.T) {
	o, stress := coupledFixture(t, t.TempDir())
	o.StatutoryValuation = true
	m := coupledModel(t, o)
	old := solveBlockHook
	t.Cleanup(func() { solveBlockHook = old })
	failure := errors.New("test solve failure")
	solveBlockHook = func(context.Context, *runner.Model, runner.BlockSolve) (runner.SolveOutcome, error) {
		return runner.SolveOutcome{}, failure
	}
	for _, tc := range []struct {
		name, prefix, stress string
		scenario             int
		base                 bool
	}{
		{name: "sensitivity", stress: stress},
		{name: "single scenario", scenario: 1},
		{name: "AoC rung", prefix: "aoc/us_stat/expected/"},
		{name: "held base", base: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &compiler{prefix: tc.prefix, model: m, scenarios: []int{1}}
			fs := &fstep{b: &basis{}, s: &plan.Step{Run: &plan.RunStep{}}, p: &plan.Plan{}, scenario: tc.scenario}
			run := c.solveRun(fs, []solveBlockRun{{block: "general"}}, nil, nil, nil, tc.stress)
			if _, err := run(context.Background(), nil); !errors.Is(err, failure) {
				t.Fatalf("solve returned %v, want %v", err, failure)
			}
			if reason := m.FailedBlocks()["general"]; (reason != "") != tc.base {
				t.Errorf("base block failure is %q, want recorded = %v", reason, tc.base)
			}
		})
	}
}

// coupledFixture is VB01_12a's model: the strong feedback fixture's FDA
// (crediting the asset pool's earned rate, 3b's coupled line) and the
// whole life line (reading no earned rate) in one pooled block on the
// starter portfolio under the starter strategy, with a stress file that
// raises the FDA's lapses by half and lowers whole life's by a fifth. It
// returns the model's options (store dir given) and the stress file.
func coupledFixture(t *testing.T, storeDir string) (runner.Options, string) {
	return coupledFixtureBlocks(t, storeDir, "  - {name: general, entity: company, fungibility: pooled, segment: general, strategy: starter_fixed, lines: [fda, whole_life]}\n")
}

// coupledFixtureBlocks is coupledFixture with the blocks file's blocks.
func coupledFixtureBlocks(t *testing.T, storeDir, blocks string) (runner.Options, string) {
	return coupledFixtureWith(t, storeDir, blocks, "")
}

// coupledFixtureWith is coupledFixtureBlocks with fdaExtra (keys, each
// "    key: value\n") added to the FDA line.
func coupledFixtureWith(t *testing.T, storeDir, blocks, fdaExtra string) (runner.Options, string) {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	ef := filepath.Join(td, "earned_strong_feedback")
	dir := t.TempDir()
	write(t, dir, "projection.yaml", `format_version: 2
valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
cash_flow_timing: 0.5
scenarios:
  interest: `+filepath.Join(ef, "assets", "interest_scenarios.yaml")+`
  run: 1
lines_of_business:
  - name: fda
    product: fda
    inforce: `+filepath.Join(ef, "fda_inforce.csv")+`
    inforce_layout: `+filepath.Join(td, "inforce", "actuarigo_fda.yaml")+`
    assumptions: `+filepath.Join(ef, "fda.yaml")+`
    reserves: `+filepath.Join(ef, "reserves.yaml")+`
`+fdaExtra+`  - name: whole_life
    product: whole_life
    inforce: `+filepath.Join(td, "modelpoints_wl.csv")+`
    inforce_layout: `+filepath.Join(td, "inforce", "actuarigo_standard.yaml")+`
    assumptions: `+filepath.Join(td, "liability_assumptions_wl.yaml")+`
asset_portfolios:
  - name: starter
    classes:
      - {name: starter, file: `+filepath.Join(ef, "assets", "holdings.csv")+`, layout: `+filepath.Join(ef, "formats", "assets", "starter_bonds.yaml")+`, assumptions: `+filepath.Join(ef, "assets", "bonds_assumptions.yaml")+`}
    assumptions: `+filepath.Join(ef, "assets", "portfolio_assumptions.yaml")+`
asset_strategies:
  - name: starter_fixed
    file: `+filepath.Join(ef, "strategies", "starter_fixed.yaml")+`
structure: {blocks: blocks.yaml, segments: segments.yaml}
`)
	write(t, dir, "blocks.yaml", "format_version: 1\nblocks:\n"+blocks)
	write(t, dir, "segments.yaml", "format_version: 1\nsegments:\n  - {name: general, entity: company, portfolios: [starter]}\n")
	write(t, dir, "fda_lapse_up.yaml", "format_version: 2\nextends: "+filepath.Join(ef, "fda.yaml")+"\nbasis_name: fda lapse up 50\nlapse:\n  scalar:\n    - {value: 1.5}\n")
	stress := write(t, dir, "lapse.yaml", "format_version: 2\nsensitivities:\n  - name: lapse\n    lines:\n      fda: fda_lapse_up.yaml\n      whole_life: "+filepath.Join(td, "sens", "whole_life_lapse_down_20.yaml")+"\n")
	return runner.Options{Projection: filepath.Join(dir, "projection.yaml"), Financials: filepath.Join(ef, "financials.yaml"),
		Reserves: "none", Nonforfeiture: "none", Workers: 1, Store: storeDir}, stress
}

func coupledModel(t *testing.T, o runner.Options) *runner.Model {
	t.Helper()
	m, err := runner.LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// relClose reports whether a and b agree to 1e-9 relative.
func relClose(a, b float64) bool {
	return a == b || math.Abs(a-b) <= 1e-9*math.Max(math.Abs(a), math.Abs(b))
}

// A stress on a block whose line reads the asset pool's earned rate is the
// block's solve under the stress (VB01_12a), with no requirement: a step
// without solve: settles the earned path on the segment as held, a step
// with solve: run_off solves the block's starting assets under the stress.
// Each stressed FDA node is the solve's final pass, equal to the runner's
// own stressed block solve (whose final pass TestSolveBlockUnderStress
// checks against a hand-driven loop); the whole life line, which reads no
// pool, is projected once under the stress, its node shared by both
// solves and the collector; and a second run on the warm store projects
// nothing.
func TestStressedPoolLineSolved(t *testing.T) {
	defer runner.StoreAnyBuild(runner.StoreAnyBuild(true))
	storeDir := t.TempDir()
	o, stress := coupledFixture(t, storeDir)
	m := coupledModel(t, o)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
steps:
  - {id: held, kind: run, per: stress, stresses: [up]}
  - {id: solved, kind: run, per: stress, stresses: [up], solve: {target: run_off}}
`))
	in := Inputs{Stresses: map[string]map[string]string{"s": {"up": stress}}}
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v, want none", req.Sentences())
	}
	var heldSolve, wl string
	var fda []string
	for _, n := range g.Nodes() {
		switch {
		case n.ID == "s/held/stress=up/solve/block=general":
			heldSolve = n.ID
		case strings.HasPrefix(n.ID, "lcf/whole_life/") && strings.Contains(n.ID, "/overlay="):
			if wl != "" {
				t.Errorf("two stressed whole life nodes: %s, %s", wl, n.ID)
			}
			wl = n.ID
		case strings.HasPrefix(n.ID, "lcf/fda/") && strings.Contains(n.ID, "/overlay="):
			fda = append(fda, n.ID)
			if !strings.Contains(n.ID, "/solved=") {
				t.Errorf("stressed fda node %s does not name its solve", n.ID)
			}
		}
	}
	if heldSolve == "" || wl == "" || len(fda) != 2 {
		t.Fatalf("held solve %q, stressed whole life %q, stressed fda %v: want one, one, two (one per solve)\n%v", heldSolve, wl, fda, kinds(g))
	}
	for _, id := range []string{heldSolve, "s/solved/stress=up/block=general"} {
		n := nodeOf(g, id)
		if !slices.Contains(n.Deps, wl) {
			t.Errorf("solve %s does not read the stressed whole life node %s: %v", id, wl, n.Deps)
		}
		for _, d := range n.Deps {
			if strings.HasPrefix(d, "lcf/fda/") {
				t.Errorf("solve %s reads the coupled line's node %s", id, d)
			}
		}
	}

	before := runner.EngineRuns()
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := runner.EngineRuns() - before
	if nc := RunNotComputed(rep, req); len(nc) != 0 {
		t.Fatalf("not computed: %+v", nc)
	}
	// The runner's stressed solves, on the same model (from its store).
	wlOut, _ := rep.Output(wl)
	wlVal := wlOut.(*Result).Line
	for _, tc := range []struct {
		name   string
		id     string
		target bool
	}{{"held", heldSolve, false}, {"solved", "s/solved/stress=up/block=general", true}} {
		bs := runner.BlockSolve{Block: "general", Scenarios: []int{1}, Sensitivity: stress,
			Results: []map[string]*runner.LineValue{{"whole_life": wlVal}}}
		if tc.target {
			bs.Target = assets.RunOffSet{}
		}
		want, err := m.SolveBlock(context.Background(), bs)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := rep.Output(tc.id)
		got := out.(*Result).Solve
		if got == nil || !got.Settled || !relClose(got.StartMarketValue, want.StartMarketValue) {
			t.Fatalf("%s: solve %+v, want start %v", tc.name, got, want.StartMarketValue)
		}
		var node string
		for _, id := range fda {
			if n := nodeOf(g, id); slices.Contains(n.Deps, tc.id) {
				node = id
			}
		}
		o, _ := rep.Output(node)
		v := o.(*Result).Line
		w := want.Lines[0]["fda"]
		if v == nil || w == nil {
			t.Fatalf("%s: stressed fda %v, solve's %v", tc.name, v, w)
		}
		gt, wt := v.Total(), w.Total()
		for mo := 0; mo < gt.Len(); mo++ {
			if !relClose(gt.Surrenders[mo], wt.Surrenders[mo]) || !relClose(gt.AccountValue[mo], wt.AccountValue[mo]) {
				t.Fatalf("%s: month %d: surrenders %v / %v, account value %v / %v", tc.name, mo, gt.Surrenders[mo], wt.Surrenders[mo], gt.AccountValue[mo], wt.AccountValue[mo])
			}
		}
		t.Logf("%s: %s; start %.2f", tc.name, got.ReadBack, got.StartMarketValue)
	}
	// The stress moved the FDA: its stressed surrenders are not the base's.
	month12 := func(rep *rungraph.Report, collector string) float64 {
		t.Helper()
		o, ok := rep.Output(collector)
		r, _ := o.(*Result)
		if !ok || r == nil || len(r.Lines["fda"]) != 1 {
			t.Fatalf("%s: %v %#v", collector, ok, o)
		}
		return r.Lines["fda"][0].Total().Surrenders[11]
	}
	stressed := month12(rep, "s/held/stress=up")
	baseWL, err := m.ProjectLine(context.Background(), runner.LineRun{Line: "whole_life"})
	if err != nil {
		t.Fatal(err)
	}
	unstressed, err := m.SolveBlock(context.Background(), runner.BlockSolve{Block: "general", Scenarios: []int{1},
		Results: []map[string]*runner.LineValue{{"whole_life": baseWL}}})
	if err != nil {
		t.Fatal(err)
	}
	if b := unstressed.Lines[0]["fda"].Total().Surrenders[11]; b == stressed {
		t.Errorf("the stressed fda's surrenders in month 12 equal the unstressed solve's (%v)", b)
	}
	if first == 0 {
		t.Fatal("the first run projected nothing")
	}

	// A second run, on a new model over the warm store, projects nothing.
	m2 := coupledModel(t, o)
	g2, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m2, in)
	if err != nil {
		t.Fatal(err)
	}
	before = runner.EngineRuns()
	rep2, err := g2.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := runner.EngineRuns() - before; n != 0 {
		t.Errorf("the second run projected %d times (the first %d)", n, first)
	}
	if again := month12(rep2, "s/held/stress=up"); again != stressed {
		t.Errorf("the stressed fda moved on the second run: %v, first %v", again, stressed)
	}
}

// A block with a reader and a non-reader under a stress with no other
// step: the non-reader is projected once (the solve's input, the
// collector's line), the reader as many times as the solve's passes.
func TestStressedSolveProjectsNonReaderOnce(t *testing.T) {
	o, stress := coupledFixture(t, t.TempDir())
	m := coupledModel(t, o)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: s\nsteps:\n  - {id: held, kind: run, per: stress, stresses: [up]}\n"))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Stresses: map[string]map[string]string{"s": {"up": stress}}})
	if err != nil {
		t.Fatal(err)
	}
	before := runner.EngineRuns()
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := runner.EngineRuns() - before
	if nc := RunNotComputed(rep, req); len(nc) != 0 {
		t.Fatalf("not computed: %+v", nc)
	}
	out, _ := rep.Output("s/held/stress=up/solve/block=general")
	s := out.(*Result).Solve
	// The coupled line's projections (the guess's and each re-projection)
	// and one whole life projection.
	if want := int64(1 + s.Reprojected + 1); n != want {
		t.Errorf("%d projections, want %d (%s)", n, want, s.ReadBack)
	}
	col, _ := rep.Output("s/held/stress=up")
	if lines := col.(*Result).Lines; len(lines["fda"]) != 1 || len(lines["whole_life"]) != 1 {
		t.Errorf("collector lines %v", lines)
	}
}

func nodeOf(g *rungraph.Graph, id string) rungraph.Node {
	for _, n := range g.Nodes() {
		if n.ID == id {
			return n
		}
	}
	return rungraph.Node{}
}

// A stressed block solve whose earned path does not settle is not
// computed with the solve's reason ("not settled: …"), listed by
// RunNotComputed; the stressed line that reads no pool and a step on the
// base are computed as before.
func TestStressedSolveNotSettled(t *testing.T) {
	defer runner.EarnedTolerance(runner.EarnedTolerance(-1))
	o, stress := coupledFixture(t, t.TempDir())
	m := coupledModel(t, o)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
steps:
  - {id: base, kind: run, scope: {product: [whole_life]}}
  - {id: held, kind: run, per: stress, stresses: [up]}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Stresses: map[string]map[string]string{"s": {"up": stress}}})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	nc := RunNotComputed(rep, req)
	if len(nc) != 1 || !strings.HasPrefix(nc[0].What, "not settled: block general under stress lapse.yaml: the earned rate did not settle in 20 passes") {
		t.Fatalf("not computed %+v, want one reason: the solve's", nc)
	}
	for _, id := range []string{"s/held/stress=up/solve/block=general", "s/held/stress=up"} {
		if !slices.Contains(nc[0].Nodes, id) {
			t.Errorf("%s is not listed: %v", id, nc[0].Nodes)
		}
	}
	if o, ok := rep.Output("s/base"); !ok || o.(*Result).NotComputed != "" || len(o.(*Result).Lines["whole_life"]) != 1 {
		t.Errorf("the base step: %v %#v", ok, o)
	}
	for _, n := range g.Nodes() {
		if strings.HasPrefix(n.ID, "lcf/whole_life/") {
			if o, ok := rep.Output(n.ID); !ok || o.(*Result).Line == nil {
				t.Errorf("%s not computed: %v %#v", n.ID, ok, o)
			}
		}
	}
}

// A stressed solve over a block whose only line reads the pool: the solve
// has no other line's node to read, and settles.
func TestStressedSolveCoupledOnly(t *testing.T) {
	o, stress := coupledFixtureBlocks(t, t.TempDir(),
		"  - {name: general, entity: company, fungibility: pooled, segment: general, strategy: starter_fixed, lines: [fda]}\n"+
			"  - {name: trad, entity: company, fungibility: pooled, segment: general, strategy: starter_fixed, lines: [whole_life]}\n")
	m := coupledModel(t, o)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: s\nsteps:\n  - {id: solved, kind: run, per: stress, stresses: [up], solve: {target: run_off}}\n"))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Stresses: map[string]map[string]string{"s": {"up": stress}}})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if nc := RunNotComputed(rep, req); len(nc) != 0 || !req.Empty() {
		t.Fatalf("not computed %+v, requirements %v", nc, req.Sentences())
	}
	out, ok := rep.Output("s/solved/stress=up/block=general")
	if r, _ := out.(*Result); !ok || r.Solve == nil || len(r.Solve.Lines) != 1 || r.Solve.Lines[0]["fda"] == nil || len(r.Scalars) != 1 {
		n, _ := rep.Node("s/solved/stress=up/block=general")
		t.Fatalf("solve %v %#v %+v", ok, out, n)
	}
}

const generalBlock = "  - {name: general, entity: company, fungibility: pooled, segment: general, strategy: starter_fixed, lines: [fda, whole_life]}\n"

// runPlan compiles and executes a plan's text on the model, failing on a
// compile or execute error.
func runPlan(t *testing.T, m *runner.Model, text string, in Inputs) (*rungraph.Graph, Requirements, *rungraph.Report) {
	t.Helper()
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", text))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return g, req, rep
}

// A base step over a block with a line reading the pool's earned rate
// (VB01_12a): with no solve: the line is the base held solve's final
// pass; with solve: run_off the block's solve settles with the line
// re-projected; both computed, with no requirement, and equal to the
// runner's own solves.
func TestBaseStepOverCoupledLine(t *testing.T) {
	o, _ := coupledFixture(t, t.TempDir())
	m := coupledModel(t, o)
	g, req, rep := runPlan(t, m, "format_version: 1\nregime: s\nsteps:\n  - {id: base, kind: run}\n  - {id: bel, kind: run, solve: {target: run_off}}\n", Inputs{})
	if nc := RunNotComputed(rep, req); len(nc) != 0 || !req.Empty() {
		t.Fatalf("not computed %+v, requirements %v", nc, req.Sentences())
	}
	if nodeOf(g, "s/base/solve/block=general").ID == "" {
		t.Fatalf("no held solve for the base step: %v", kinds(g))
	}
	wl, err := m.ProjectLine(context.Background(), runner.LineRun{Line: "whole_life"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id     string
		target assets.SetTarget
	}{{"s/base/solve/block=general", nil}, {"s/bel/block=general", assets.RunOffSet{}}} {
		want, err := m.SolveBlock(context.Background(), runner.BlockSolve{Block: "general", Scenarios: []int{1}, Target: tc.target,
			Results: []map[string]*runner.LineValue{{"whole_life": wl}}})
		if err != nil {
			t.Fatal(err)
		}
		out, _ := rep.Output(tc.id)
		got := out.(*Result).Solve
		if got == nil || !got.Settled || got.StartMarketValue != want.StartMarketValue ||
			got.Lines[0]["fda"].Total().Surrenders[11] != want.Lines[0]["fda"].Total().Surrenders[11] {
			t.Errorf("%s: %+v, want start %v", tc.id, got, want.StartMarketValue)
		}
	}
	col, _ := rep.Output("s/base")
	if r := col.(*Result); len(r.Lines["fda"]) != 1 || len(r.Lines["whole_life"]) != 1 {
		t.Errorf("the base collector's lines %v", r.Lines)
	}
}

// A base solve that does not settle is not computed with its reason, as a
// stressed one is.
func TestBaseSolveNotSettled(t *testing.T) {
	defer runner.EarnedTolerance(runner.EarnedTolerance(-1))
	o, _ := coupledFixture(t, t.TempDir())
	_, req, rep := runPlan(t, coupledModel(t, o), "format_version: 1\nregime: s\nsteps:\n  - {id: bel, kind: run, solve: {target: run_off}}\n", Inputs{})
	nc := RunNotComputed(rep, req)
	if len(nc) != 1 || !strings.HasPrefix(nc[0].What, "not settled: block general: the earned rate did not settle in 20 passes") || !slices.Contains(nc[0].Nodes, "s/bel/block=general") {
		t.Fatalf("not computed %+v", nc)
	}
}

// A scope that keeps some of a solved block's lines (the {fda, whole_life}
// block scoped to fda), or filters a coupled line's records (a plan_code
// field), leaves the block's solve not computed with a requirement naming
// the block and the dropped or filtered lines: never a failure, never a
// solve on part of the block. A scope keeping whole blocks solves.
func TestPartialBlockSolve(t *testing.T) {
	o, _ := coupledFixture(t, t.TempDir())
	m := coupledModel(t, o)
	for _, tc := range []struct{ scope, want string }{
		{"{product: [fda]}", "block general is solved whole, and the step's scope keeps only some of its lines (drops whole_life) (bel)"},
		{"{plan_code: [SPDA5]}", "block general's solve projects fda (reading the asset pool's earned rate) on every record, and the step's scope filters its records (bel)"},
	} {
		_, req, rep := runPlan(t, m, "format_version: 1\nregime: s\nsteps:\n  - {id: bel, kind: run, scope: "+tc.scope+", solve: {target: run_off}}\n", Inputs{})
		if len(req.Inputs) != 1 || req.Inputs[0].What != tc.want || !slices.Contains(req.Inputs[0].Nodes, "s/bel/block=general") {
			t.Errorf("scope %s: requirements %+v, want %q", tc.scope, req.Inputs, tc.want)
		}
		if n, ok := rep.Node("s/bel/block=general"); !ok || n.Error != "" {
			t.Errorf("scope %s: the solve failed: %+v", tc.scope, n)
		}
		out, _ := rep.Output("s/bel/block=general")
		if r, _ := out.(*Result); r == nil || !strings.HasPrefix(r.NotComputed, "not computed: block general") {
			t.Errorf("scope %s: solve output %#v", tc.scope, out)
		}
	}
	_, req, rep := runPlan(t, m, "format_version: 1\nregime: s\nsteps:\n  - {id: bel, kind: run, scope: {product: [fda, whole_life]}, solve: {target: run_off}}\n", Inputs{})
	if nc := RunNotComputed(rep, req); len(nc) != 0 || !req.Empty() {
		t.Errorf("a whole-block scope: not computed %+v, requirements %v", nc, req.Sentences())
	}
}

// A gross step over a block with a coupled line (the FDA under a modco
// treaty): the solve projects the coupled line without its treaties, so its
// value is the gross one, unlike the net step's, and equals the runner's
// gross solve.
func TestGrossStepOverCoupledLine(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	o, _ := coupledFixtureWith(t, t.TempDir(), generalBlock, "    reinsurance: "+filepath.Join(td, "reinsurance_fda.yaml")+"\n")
	m := coupledModel(t, o)
	_, req, rep := runPlan(t, m, "format_version: 1\nregime: s\nsteps:\n  - {id: net, kind: run}\n  - {id: gross, kind: run, reinsurance: gross}\n", Inputs{})
	if nc := RunNotComputed(rep, req); len(nc) != 0 || !req.Empty() {
		t.Fatalf("not computed %+v, requirements %v", nc, req.Sentences())
	}
	fda := func(id string) *runner.LineValue {
		out, _ := rep.Output(id)
		return out.(*Result).Lines["fda"][0]
	}
	net, gross := fda("s/net"), fda("s/gross")
	if net.NetCashFlows()[11] == gross.NetCashFlows()[11] {
		t.Errorf("the gross fda's net cash flow in month 12 equals the net one's (%v)", net.NetCashFlows()[11])
	}
	wl, err := m.ProjectLine(context.Background(), runner.LineRun{Line: "whole_life", Gross: true})
	if err != nil {
		t.Fatal(err)
	}
	want, err := m.SolveBlock(context.Background(), runner.BlockSolve{Block: "general", Scenarios: []int{1}, Gross: true,
		Results: []map[string]*runner.LineValue{{"whole_life": wl}}})
	if err != nil {
		t.Fatal(err)
	}
	if w := want.Lines[0]["fda"].NetCashFlows()[11]; w != gross.NetCashFlows()[11] {
		t.Errorf("gross fda month 12 %v, the runner's gross solve %v", gross.NetCashFlows()[11], w)
	}
}

// An anchored coupled FDA (pv_cash_flows anchored to its ledger) under a
// lapse stress compiles and runs: its stressed key takes the base held
// solve's factors (runner's TestSolveBlockAnchoredUnderStress checks which).
func TestAnchoredCoupledUnderStress(t *testing.T) {
	dir := t.TempDir()
	res := write(t, dir, "pv_anchored.yaml", "method: pv_cash_flows\nanchor: ledger\n")
	led := write(t, dir, "ledger_fda.csv", "group,policies,face,reserve,cash_value\nSPDA5,1,0,1200000.00,0\nSPDA7,1,0,900000.00,0\n")
	o, stress := coupledFixtureWith(t, t.TempDir(), generalBlock, "    ledger: "+led+"\n")
	o.Projection = rewrite(t, o.Projection, "reserves: "+filepath.Join(filepath.Dir(filepath.Dir(stressDir)), "earned_strong_feedback", "reserves.yaml"), "reserves: "+res)
	m := coupledModel(t, o)
	_, req, rep := runPlan(t, m, "format_version: 1\nregime: s\nsteps:\n  - {id: held, kind: run, per: stress, stresses: [up]}\n",
		Inputs{Stresses: map[string]map[string]string{"s": {"up": stress}}})
	if nc := RunNotComputed(rep, req); len(nc) != 0 || !req.Empty() {
		t.Fatalf("not computed %+v, requirements %v", nc, req.Sentences())
	}
}

// rewrite replaces old with new in the file at path (once, which must be
// there) and returns the path.
func rewrite(t *testing.T, path, old, new string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), old) {
		t.Fatalf("%s has no %q", path, old)
	}
	write(t, filepath.Dir(path), filepath.Base(path), strings.Replace(string(raw), old, new, 1))
	return path
}
