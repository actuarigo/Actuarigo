package compile

import (
	"context"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

var shocksMarket, _ = filepath.Abs("../../testdata/reporting/market/shocks.yaml")

// setsModel is a one-block model of an FDA line that reads the interest
// scenarios and a whole life line that reads none, with the earned rate
// fixture's starter portfolio as the block's segment. scenarios names the
// projection's interest file and run ("" for the earned fixture's file,
// scenario 1).
func setsModel(t *testing.T, interest string, run int) *runner.Model {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	esf := filepath.Join(td, "earned_strong_feedback")
	if interest == "" {
		interest, run = filepath.Join(esf, "assets", "interest_scenarios.yaml"), 1
	}
	dir := t.TempDir()
	body := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\ncash_flow_timing: 0.5\n" +
		"scenarios: {interest: " + interest + ", run: " + string(rune('0'+run)) + "}\n" +
		"lines_of_business:\n" +
		"  - {name: fda, product: fda, inforce: " + filepath.Join(td, "modelpoints_fda.csv") + ", inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_fda.yaml") +
		", assumptions: " + filepath.Join(td, "run_scenarios", "fda.yaml") + "}\n" +
		"  - {name: whole_life, product: whole_life, inforce: " + filepath.Join(td, "modelpoints_wl.csv") + ", inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_standard.yaml") +
		", assumptions: " + filepath.Join(td, "liability_assumptions_wl.yaml") + "}\n" +
		"asset_portfolios:\n  - name: starter\n    classes:\n      - {name: starter, file: " + filepath.Join(esf, "assets", "holdings.csv") + ", layout: " + filepath.Join(esf, "formats", "assets", "starter_bonds.yaml") +
		", assumptions: " + filepath.Join(esf, "assets", "bonds_assumptions.yaml") + "}\n" +
		"    assumptions: " + filepath.Join(esf, "assets", "portfolio_assumptions.yaml") + "\n" +
		"asset_strategies:\n  - {name: starter_fixed, file: " + filepath.Join(esf, "strategies", "starter_fixed.yaml") + "}\n" +
		"structure: {blocks: blocks.yaml, segments: segments.yaml}\n"
	write(t, dir, "blocks.yaml", "format_version: 1\nblocks:\n  - {name: main, entity: company, fungibility: pooled, segment: general, strategy: starter_fixed, lines: [fda, whole_life]}\n")
	write(t, dir, "segments.yaml", "format_version: 1\nsegments:\n  - {name: general, entity: company, portfolios: [starter]}\n")
	p := write(t, dir, "projection.yaml", body)
	m, err := runner.LoadModel(runner.Options{Projection: p, Reserves: "none", Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func setsInputs(t *testing.T) Inputs {
	return Inputs{Files: map[string][]string{"market": {shocksMarket}}, ScenarioSets: t.TempDir()}
}

// A run step on market.shocks (the base curve and its two shocks): three
// LCF nodes for the line that reads the scenarios, one for the line that
// reads none (the base run's node); the set's node keyed on the snapshot
// and the set; each scenario's numbers equal a plain run of a projection
// naming the set's file; a run-off solve over the set is the max of the
// single-scenario solves, binding at the scenario that gives it.
func TestScenarioSetShocks(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	m := setsModel(t, "", 0)
	if reads, err := m.ReadsScenarios("fda"); err != nil || !reads {
		t.Fatalf("the fixture's fda reads scenarios: %v %v", reads, err)
	}
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
steps:
  - {id: market, kind: snapshot, source: market, curves: [rf]}
  - {id: base, kind: run, scenarios: market.shocks}
  - {id: bel, kind: run, per: block, scenarios: market.shocks, solve: {target: run_off}}
  - {id: bel_rf, kind: run, per: block, scenarios: market.rf, solve: {target: run_off}}
  - {id: bel_up, kind: run, per: block, scenarios: market.up, solve: {target: run_off}}
  - {id: bel_down, kind: run, per: block, scenarios: market.down, solve: {target: run_off}}
`))
	in := setsInputs(t)
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	var fda, wl []string
	for _, n := range g.Nodes() {
		switch {
		case strings.HasPrefix(n.ID, "lcf/fda/") && strings.HasSuffix(n.ID, "/set=market.shocks"):
			fda = append(fda, n.ID)
		case strings.HasPrefix(n.ID, "lcf/whole_life/"):
			wl = append(wl, n.ID)
		}
	}
	if len(fda) != 3 || !slices.Equal(wl, []string{"lcf/whole_life/scenario=0"}) {
		t.Errorf("LCF nodes: fda %v, whole_life %v", fda, wl)
	}
	base, ok := nodeByID(g, "s/base")
	if !ok || !slices.Contains(base.Deps, "s/scenarios=market.shocks") {
		t.Fatalf("s/base does not read the set's node: %+v", base)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range rep.Nodes {
		if n.State != rungraph.Done {
			t.Errorf("%s: %s %s", n.ID, n.State, n.Error)
		}
	}
	so, _ := rep.Output("s/scenarios=market.shocks")
	if r := so.(*Result); len(r.Files) != 2 {
		t.Errorf("the set's node outputs %v", r.Files)
	}
	// Each scenario's numbers: a plain run of a projection naming the set's
	// file, on that scenario.
	layout := in.ScenarioSets
	sets, _ := filepath.Glob(filepath.Join(layout, "*", "market_shocks.yaml"))
	if len(sets) != 1 {
		t.Fatalf("the set's files: %v", sets)
	}
	for k := 1; k <= 3; k++ {
		out, _ := rep.Output("lcf/fda/scenario=" + string(rune('0'+k)) + "/set=market.shocks")
		got := out.(*Result).Line
		plain, err := setsModel(t, sets[0], k).ProjectLine(context.Background(), runner.LineRun{Line: "fda"})
		if err != nil {
			t.Fatal(err)
		}
		g, w := got.NetCashFlows(), plain.NetCashFlows()
		if !slices.Equal(g, w) {
			t.Errorf("scenario %d: the set's line is not the plain run's", k)
		}
		if k > 1 {
			prev, _ := rep.Output("lcf/fda/scenario=" + string(rune('0'+k-1)) + "/set=market.shocks")
			if slices.Equal(g, prev.(*Result).Line.NetCashFlows()) {
				t.Errorf("scenarios %d and %d give the same cash flows: the fixture does not read the rates", k-1, k)
			}
		}
	}
	// The run-off solve over the set: the largest of the three.
	sv := func(id string) *runner.SolveOutcome {
		o, _ := rep.Output(id)
		r := o.(*Result)
		if r.Solve == nil {
			t.Fatalf("%s: %+v", id, r)
		}
		return r.Solve
	}
	set := sv("s/bel/block=main")
	singles := []float64{sv("s/bel_rf/block=main").StartMarketValue, sv("s/bel_up/block=main").StartMarketValue, sv("s/bel_down/block=main").StartMarketValue}
	hi := 0
	for i, v := range singles {
		if v > singles[hi] {
			hi = i
		}
	}
	if math.Abs(set.StartMarketValue-singles[hi]) > 1e-9*math.Abs(singles[hi]) || !slices.Equal(set.Scenarios, []int{1, 2, 3}) {
		t.Errorf("the set's solve %v on %v, the single solves %v", set.StartMarketValue, set.Scenarios, singles)
	}
	if set.Binding.Scenario != hi { // an index into the set
		t.Errorf("binding scenario index %d, the largest single solve is index %d (%v)", set.Binding.Scenario, hi, singles)
	}
	t.Logf("single solves %v, set %v binding %d", singles, set.StartMarketValue, set.Binding.Scenario)
}

// A set the snapshot cannot build stays a requirement naming it: an unknown
// shock, a set of no market snapshot step (a generator), no folder to write
// sets in. The step's own nodes say not computed.
func TestScenarioSetRequirements(t *testing.T) {
	m := setsModel(t, "", 0)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: sideways, kind: run, scenarios: market.sideways}
  - {id: airg, kind: run, scenarios: airg_1000}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, setsInputs(t))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"scenario set market.sideways: sideways is neither a curve nor a shock of the market snapshot shocks.yaml":                                                                                 "s/sideways",
		"scenario set airg_1000 is not built: only a set of the market snapshot (<market step>.shocks, <market step>.<curve or shock>) is built; a generator or a package's set is not configured": "s/airg",
	}
	if len(req.Inputs) != len(want) {
		t.Errorf("requirements %v", req.Sentences())
	}
	for _, in := range req.Inputs {
		if id, ok := want[in.What]; !ok || !slices.Equal(in.Nodes, []string{id}) {
			t.Errorf("requirement %q lists %v", in.What, in.Nodes)
		}
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if o, _ := rep.Output("s/sideways"); !strings.Contains(o.(*Result).NotComputed, "sideways is neither a curve nor a shock") {
		t.Errorf("s/sideways: %+v", o)
	}
	// Outside a period (no folder): a requirement, not an error.
	q := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: s\nsteps:\n  - {id: market, kind: snapshot, source: market}\n  - {id: base, kind: run, scenarios: market.rf}\n"))
	_, req, err = Compile(reporting.Setup{}, []*plan.Plan{q}, m, Inputs{Files: map[string][]string{"market": {shocksMarket}}})
	if err != nil || len(req.Inputs) != 1 || !strings.Contains(req.Inputs[0].What, "no folder to write scenario sets in") {
		t.Errorf("no folder: %v %v", err, req.Sentences())
	}
}

// A gated and an ungated solve over the same lines: two solve nodes (the
// gate is in the gated one's key) on one set of LCF nodes; the gate closed,
// the gated one is not needed while the ungated one runs.
func TestGatedSolve(t *testing.T) {
	m := setsModel(t, "", 0)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: g
steps:
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: ok, kind: derived, fn: gate, of: [pv], args: {op: "<", than: 1.0e30}}
  - {id: sv, kind: run, per: block, solve: {target: run_off}}
  - {id: sv_gated, kind: run, per: block, solve: {target: run_off}, when: "not ok"}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}}})
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Errorf("requirements %v", req.Sentences())
	}
	if a, ok := g.Aliases()["g/sv_gated/block=main"]; ok {
		t.Fatalf("the gated solve is an alias of %s", a)
	}
	sv, ok1 := nodeByID(g, "g/sv/block=main")
	gated, ok2 := nodeByID(g, "g/sv_gated/block=main")
	if !ok1 || !ok2 || sv.Key == gated.Key || !slices.Contains(gated.Deps, "g/sv_gated/gate") {
		t.Fatalf("solves: %+v, gated %+v", sv, gated)
	}
	if k := kinds(g); k["lcf"] != 2 {
		t.Errorf("LCF nodes %v, want one set of 2", k)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := rep.Node("g/sv_gated/block=main"); n.State != rungraph.NotNeeded {
		t.Errorf("g/sv_gated: %s %q", n.State, n.Error)
	}
	if n, _ := rep.Node("g/sv/block=main"); n.State != rungraph.Done {
		t.Errorf("g/sv: %s %q", n.State, n.Error)
	}
}

// A gated and an ungated run step over the same lines: two collectors (the
// gate is in the gated one's key) on one set of LCF nodes; the gate closed,
// the gated one is not needed while the ungated one runs.
func TestGatedRunCollector(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: g
steps:
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: ok, kind: derived, fn: gate, of: [pv], args: {op: "<", than: 1.0e30}}
  - {id: rerun, kind: run, when: "not ok"}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}}})
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Errorf("requirements %v", req.Sentences())
	}
	if a, ok := g.Aliases()["g/rerun"]; ok {
		t.Fatalf("the gated collector is an alias of %s", a)
	}
	base, ok1 := nodeByID(g, "g/base")
	rerun, ok2 := nodeByID(g, "g/rerun")
	if !ok1 || !ok2 || base.Key == rerun.Key || !slices.Contains(rerun.Deps, "g/rerun/gate") {
		t.Fatalf("collectors: base %+v, rerun %+v", base, rerun)
	}
	if k := kinds(g); k["lcf"] != 3 {
		t.Errorf("LCF nodes %v, want one set of 3", k)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := rep.Node("g/rerun"); n.State != rungraph.NotNeeded {
		t.Errorf("g/rerun: %s %q", n.State, n.Error)
	}
	if n, _ := rep.Node("g/base"); n.State != rungraph.Done {
		t.Errorf("g/base: %s %q", n.State, n.Error)
	}
}
