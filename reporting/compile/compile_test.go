package compile

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

var plansDir, _ = filepath.Abs("../../testdata/reporting/plans")

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// fixture is a two-block model of three shipped test lines: trad (pooled:
// term, preneed) and wl (standalone: whole_life), one entity.
func fixture(t *testing.T) *runner.Model {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	return fixtureWith(t, filepath.Join(td, "modelpoints_term.csv"), false)
}

// fixtureWith is fixture with the term line's in-force file, and rows
// rejected rather than stopping the run when rejectRows.
func fixtureWith(t *testing.T, termInforce string, rejectRows bool) *runner.Model {
	t.Helper()
	m, err := runner.LoadModel(fixtureOptions(t, termInforce, rejectRows, ""))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// fixtureOptions are fixtureWith's model's options; yearEnd, when set, is
// the entity's year_end.
func fixtureOptions(t *testing.T, termInforce string, rejectRows bool, yearEnd string) runner.Options {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	line := func(name, product, inforce, basis string) string {
		return "  - name: " + name + "\n    product: " + product + "\n    inforce: " + inforce +
			"\n    inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_standard.yaml") + "\n    assumptions: " + filepath.Join(td, basis) +
			"\n    reserve_method: pv_cash_flows\n"
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		line("preneed", "preneed", filepath.Join(td, "modelpoints.csv"), "liability_assumptions.yaml") +
		line("whole_life", "whole_life", filepath.Join(td, "modelpoints_wl.csv"), "liability_assumptions_wl.yaml") +
		line("term", "term", termInforce, "liability_assumptions_term.yaml") +
		"structure: {entities: entities.yaml, blocks: blocks.yaml}\n"
	ent := "  - {name: re_bm}\n"
	if yearEnd != "" {
		ent = "  - {name: re_bm, year_end: \"" + yearEnd + "\"}\n"
	}
	write(t, dir, "entities.yaml", "format_version: 1\nentities:\n"+ent)
	write(t, dir, "blocks.yaml", "format_version: 1\nblocks:\n"+
		"  - {name: trad, entity: re_bm, fungibility: pooled, lines: [term, preneed]}\n"+
		"  - {name: wl, entity: re_bm, fungibility: standalone, lines: [whole_life]}\n")
	p := write(t, dir, "projection.yaml", body)
	return runner.Options{Projection: p, Nonforfeiture: "none", Financials: "none",
		Workers: 1, Store: t.TempDir(), RejectRows: rejectRows}
}

func registry(t *testing.T) *plan.Registry {
	t.Helper()
	reg := plan.NewRegistry()
	if err := Register(reg); err != nil {
		t.Fatal(err)
	}
	return reg
}

func load(t *testing.T, reg *plan.Registry, path string) *plan.Plan {
	t.Helper()
	p, err := plan.LoadWith(path, reg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var stressDir, _ = filepath.Abs("../../testdata/reporting/stresses")

func ebsInputs(t *testing.T) Inputs {
	td, _ := filepath.Abs("../../testdata")
	up := filepath.Join(stressDir, "preneed_mort_up.yaml")
	return Inputs{
		Files: map[string][]string{
			"holdings": {filepath.Join(td, "golden", "inputs", "financials.yaml")},
			"market":   {filepath.Join(td, "reporting", "market", "snapshot.yaml")},
			"tables":   {filepath.Join(plansDir, "ebs", "tables", "bscr_correlation.csv")},
		},
		// Two stresses with the same file share their LCF node.
		Stresses: map[string]map[string]string{"ebs": {"lapse_up": up, "lapse_down": filepath.Join(stressDir, "whole_life_lapse_down.yaml"), "mass_lapse": up}},
	}
}

var ebsSettings = map[string]any{"bel_method": "sba", "coc_rate": 0.06, "rm_driver": "bscr", "factor_year": "2026"}

// nodeKinds sorts a graph's nodes by kind: LCF (base and stressed) by ID,
// gates and expanders by ID, a node a compile-time requirement lists as
// missing, the rest by their step's kind (a run step's per-block nodes
// solve, its own collector run).
func nodeKinds(t *testing.T, g *rungraph.Graph, req Requirements, plans ...*plan.Plan) map[string]int {
	t.Helper()
	listed := map[string]bool{}
	for _, m := range req.Missing {
		for _, n := range m.Nodes {
			listed[n] = true
		}
	}
	for _, in := range req.Inputs {
		for _, n := range in.Nodes {
			listed[n] = true
		}
	}
	stepKind := func(id string) string {
		parts := strings.Split(id, "/")
		var p *plan.Plan
		for _, x := range plans {
			if x.Regime == parts[0] {
				p = x
			}
		}
		if p == nil || len(parts) < 2 {
			return "?"
		}
		ids := strings.Split(parts[1], ".")
		for i, sid := range ids {
			var st *plan.Step
			for j := range p.Steps {
				if p.Steps[j].ID == sid {
					st = &p.Steps[j]
				}
			}
			if st == nil {
				return "?"
			}
			if i == len(ids)-1 {
				if st.Kind == plan.KindRun && st.Run.Solve != nil && strings.Contains(id, "/block=") {
					return "solve"
				}
				return st.Kind
			}
			p = st.Nested.Loaded
		}
		return "?"
	}
	out := map[string]int{}
	for _, n := range g.Nodes() {
		switch {
		case strings.HasPrefix(n.ID, "lcf/") && strings.Contains(n.ID, "/overlay="):
			out["stress_lcf"]++
		case strings.HasPrefix(n.ID, "lcf/"):
			out["lcf"]++
		case strings.HasSuffix(n.ID, "/gate"):
			out["gate"]++
		case strings.Contains(n.ID, "/units="):
			out["expander"]++
		case strings.HasSuffix(n.ID, "/excluded_assets"):
			out["part"]++
		case listed[n.ID]:
			out["missing"]++
		default:
			out[stepKind(n.ID)]++
		}
	}
	return out
}

func kinds(g *rungraph.Graph) map[string]int {
	out := map[string]int{}
	for _, n := range g.Nodes() {
		switch {
		case strings.HasPrefix(n.ID, "lcf/") && strings.Contains(n.ID, "/overlay="):
			out["stress_lcf"]++
		case strings.HasPrefix(n.ID, "lcf/"):
			out["lcf"]++
		}
	}
	return out
}

// The paper EBS and VM-20 plans on the two-block fixture: node counts by
// every kind pinned; the base LCF nodes appear once although the base run,
// the BEL solve and the stresses need them, and the BEL solve and the
// stress solves read the same base LCF node IDs for the lines a stress
// does not change; two compiles hash the same; the rest executes.
func TestCompilePaperPlans(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	ebs := load(t, reg, filepath.Join(plansDir, "ebs", "plan.yaml"))
	vm20 := load(t, reg, filepath.Join(plansDir, "vm20", "plan.yaml"))
	f := ebsInputs(t)
	setup := reporting.Setup{Settings: map[string]map[string]any{"ebs": ebsSettings}}
	g, req, err := Compile(setup, []*plan.Plan{ebs, vm20}, m, f)
	if err != nil {
		t.Fatal(err)
	}
	got := nodeKinds(t, g, req, ebs, vm20)
	t.Logf("kinds %v", got)
	for _, s := range req.Sentences() {
		t.Log(s)
	}
	// LCF: 3 lines × 1 scenario (the model's own); the stresses' own LCF
	// nodes: lapse_up and mass_lapse (one file) change preneed, lapse_down
	// whole_life. Snapshots: ebs's inforce and vm20's holdings (vm20's
	// inforce has ebs's key: an alias; ebs's holdings, market and factors
	// name keys the compiler does not act on, filter, shocks and set:
	// missing, VB01_11d). Solve: the stresses × two blocks, mass_lapse's an
	// alias of lapse_up's (one key). Run: the three stress members'
	// collectors. Compose: bscr, rm_by_block, tp and tp's deficits
	// (sum_no_offset). Gates: vm20's dr and sr. Derived: none computed.
	// Holdings now acts; two excluded-assets parts are separate auxiliary nodes.
	// Missing (20): market, factors (plan keys), base and bel_sba
	// × 2 (scenario set market.shocks: the fixture's snapshot has no shocks, and
	// bel_sba's assets: key; their LCF nodes still run), lapc, charges × 2, rm, close, bma (registry or
	// step kind), vm20's cats (its rules file is not in the paper
	// package), pe (no assumptions snapshot), npr, set, set_ok, det_ok, dr,
	// sr, res.
	want := map[string]int{"lcf": 3, "stress_lcf": 2, "gate": 2, "expander": 0,
		"snapshot": 3, "derived": 0, "compose": 4, "solve": 4, "part": 2, "run": 3, "missing": 20}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s nodes: %d, want %d", k, got[k], v)
		}
	}
	base, ok := nodeByID(g, "ebs/base")
	if !ok {
		t.Fatal("no ebs/base node")
	}
	baseLCF := map[string]string{} // line → base LCF node
	for _, d := range base.Deps {
		if !strings.HasPrefix(d, "lcf/") || strings.Contains(d, "overlay=") {
			t.Errorf("base reads %s", d)
		}
		line := strings.Split(d, "/")[1]
		baseLCF[line] = d
	}
	if len(baseLCF) != 3 {
		t.Errorf("base reads %d LCF nodes, want 3", len(baseLCF))
	}
	// The BEL solve and each stress solve of a block read the base LCF
	// node of every line the stress does not change.
	for _, blk := range []string{"trad", "wl"} {
		bel, ok := nodeByID(g, "ebs/bel_sba/block="+blk)
		if !ok {
			t.Fatalf("no bel_sba node of %s", blk)
		}
		for _, d := range bel.Deps {
			if strings.HasPrefix(d, "lcf/") && baseLCF[strings.Split(d, "/")[1]] != d {
				t.Errorf("bel_sba %s reads %s, not the base node", blk, d)
			}
		}
		for _, st := range []string{"lapse_up", "lapse_down", "mass_lapse"} {
			id := "ebs/stresses/stress=" + st + "/block=" + blk
			if a, ok := g.Aliases()[id]; ok {
				id = a
			}
			n, ok := nodeByID(g, id)
			if !ok {
				t.Fatalf("no %s solve of %s", st, blk)
			}
			for _, d := range n.Deps {
				if !strings.HasPrefix(d, "lcf/") {
					continue
				}
				line := strings.Split(d, "/")[1]
				stressed := st == "lapse_down" && line == "whole_life" || st != "lapse_down" && line == "preneed"
				if stressed != strings.Contains(d, "overlay=") || !stressed && baseLCF[line] != d {
					t.Errorf("stress %s %s reads %s", st, blk, d)
				}
			}
		}
	}
	if _, ok := nodeByID(g, "ebs/bel_sa"); ok {
		t.Error("bel_sa compiled with bel_method sba")
	}
	// Missing regime functions are requirements with their nodes;
	// exclusion_ratio is built (US3b), and the paper plan's run it reads has
	// no assumption cells nor a solve: a requirement naming its node.
	if !slices.ContainsFunc(req.Inputs, func(in MissingInput) bool {
		return in.Basis == "vm20" && strings.HasPrefix(in.What, "exclusion_ratio reads one run step with assumption_cells:") && slices.Equal(in.Nodes, []string{"vm20/set_ok"})
	}) {
		t.Errorf("exclusion_ratio over the paper plan's set: no requirement naming vm20/set_ok: %+v", req.Inputs)
	}
	for _, fn := range []string{"max_minus_base", "factor_charges", "det_test"} {
		found := false
		for _, mi := range req.Missing {
			if mi.Name == fn && len(mi.Nodes) > 0 {
				found = true
			}
		}
		if !found {
			t.Errorf("function %s is not a requirement with nodes: %+v", fn, req.Missing)
		}
	}
	// A named scenario set the snapshot cannot build: a requirement naming
	// it and listing its nodes, which say not computed.
	var shocks *MissingInput
	for i, in := range req.Inputs {
		if in.Basis == "ebs" && in.What == "scenario set market.shocks: the market snapshot snapshot.yaml has no shocks on bma_risk_free" {
			shocks = &req.Inputs[i]
		}
	}
	if shocks == nil || !slices.Equal(shocks.Nodes, []string{"ebs/base", "ebs/bel_sba/block=trad", "ebs/bel_sba/block=wl"}) {
		t.Errorf("scenario set requirement %+v", shocks)
	}
	g2, _, err := Compile(setup, []*plan.Plan{ebs, vm20}, m, f)
	if err != nil {
		t.Fatal(err)
	}
	if GraphHash(g) != GraphHash(g2) {
		t.Error("two compiles of the same inputs give different graphs")
	}
	// The rest executes: the LCF nodes (base and stressed) run, the
	// missing nodes say why. (The solves fail on this fixture: it has no
	// asset segments.)
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range rep.Nodes {
		if strings.HasPrefix(n.ID, "lcf/") && n.State != rungraph.Done {
			t.Errorf("%s: %s %s", n.ID, n.State, n.Error)
		}
	}
	if a := g.Aliases()["ebs/stresses/stress=mass_lapse/block=trad"]; a != "ebs/stresses/stress=lapse_up/block=trad" {
		t.Errorf("mass_lapse's solve is not lapse_up's (one file): %q", a)
	}
	out, _ := rep.Output("ebs/lapc")
	if r, ok := out.(*Result); !ok || !strings.HasPrefix(r.NotComputed, "not computed: function max_minus_base") || len(r.Scalars) != 1 {
		t.Errorf("lapc's output %#v", out)
	}
	out, _ = rep.Output("ebs/bel_sba/block=trad")
	if r, ok := out.(*Result); !ok || !strings.Contains(r.NotComputed, "scenario set market.shocks: the market snapshot snapshot.yaml has no shocks") {
		t.Errorf("bel_sba's output %#v", out)
	}
	// Every node not computed at run time is in the requirements note.
	for _, in := range RunNotComputed(rep, req) {
		t.Logf("run: %s %v", in.What, in.Nodes)
	}
}

func nodeByID(g *rungraph.Graph, id string) (rungraph.Node, bool) {
	for _, n := range g.Nodes() {
		if n.ID == id {
			return n, true
		}
	}
	return rungraph.Node{}, false
}

// Two bases needing the same stress share one stress node; it computes
// (its line on the stressed basis), and an asset-only stress adds no LCF
// node, as none of the fixture's lines reads an earned rate (a line
// crediting the NIER is re-projected under a financials stress:
// runner.TestStressNIERCreditingLine).
func TestSharedStress(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	dir := t.TempDir()
	stress := filepath.Join(stressDir, "preneed_mort_up.yaml")
	body := "format_version: 1\nregime: REGIME\nsteps:\n  - {id: inforce, kind: snapshot, source: inforce}\n  - {id: stresses, kind: run, per: stress, stresses: [mort_up, assets]}\n"
	a := load(t, reg, write(t, dir, "a/plan.yaml", strings.Replace(body, "REGIME", "a", 1)))
	b := load(t, reg, write(t, dir, "b/plan.yaml", strings.Replace(body, "REGIME", "b", 1)))
	assets := filepath.Join(stressDir, "assets_only.yaml")
	in := Inputs{Stresses: map[string]map[string]string{"a": {"mort_up": stress, "assets": assets}, "b": {"mort_up": stress, "assets": assets}}}
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{a, b}, m, in)
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Errorf("requirements %v", req.Sentences())
	}
	k := kinds(g)
	if k["stress_lcf"] != 1 || k["lcf"] != 3 {
		t.Errorf("LCF nodes %v, want one stress node (preneed) and the 3 base nodes", k)
	}
	al := g.Aliases()
	if len(al) != 3 { // b's in-force snapshot and its two stress members
		t.Errorf("aliases %v", al)
	}
	// The stress node's key is the runner's key of the sensitivity run.
	var sn rungraph.Node
	for _, n := range g.Nodes() {
		if strings.Contains(n.ID, "overlay=") {
			sn = n
		}
	}
	key, _, err := m.LineKey(runner.LineRun{Line: "preneed", Sensitivity: stress})
	if err != nil {
		t.Fatal(err)
	}
	if sn.Key != key {
		t.Errorf("stress node %s key %s, the runner's %s", sn.ID, sn.Key, key)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	so, ok := rep.Output(sn.ID)
	bo, _ := rep.Output("lcf/preneed/scenario=0")
	if !ok || so.(*Result).Line == nil || bo == nil {
		n, _ := rep.Node(sn.ID)
		t.Fatalf("stress node: %s %s", n.State, n.Error)
	}
	if slices.Equal(so.(*Result).Line.NetCashFlows(), bo.(*Result).Line.NetCashFlows()) {
		t.Error("the stress node's cash flows are the base's")
	}
}

// A false static when drops the node; a false dynamic gate skips its
// dependants at run time ("not needed") and the step reading them runs.
func TestWhen(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	dir := t.TempDir()
	p := load(t, reg, write(t, dir, "plan.yaml", `format_version: 1
regime: g
settings:
  - {name: method, kind: choice, values: [a, b]}
steps:
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: ok, kind: derived, fn: gate, of: [pv], args: {op: "<", than: 1.0e30}}
  - {id: alt, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}, when: "not ok"}
  - {id: only_b, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}, when: "setting.method == b"}
  - {id: res, kind: compose, fn: sum, of: [pv, alt]}
`))
	in := Inputs{Curves: map[string][]float64{"flat": {0.03}}}
	g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"g": {"method": "a"}}}, []*plan.Plan{p}, m, in)
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Errorf("requirements %v", req.Sentences())
	}
	if _, ok := nodeByID(g, "g/only_b"); ok {
		t.Error("a false static when compiled its node")
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := rep.Node("g/alt")
	if n.State != rungraph.NotNeeded || n.Error != "gate: ok is true" {
		t.Errorf("alt: %s %q", n.State, n.Error)
	}
	res, _ := rep.Output("g/res")
	pv, _ := rep.Output("g/pv")
	r, ok := res.(*Result)
	if !ok || len(r.Scalars) != 1 || r.Scalars[0].Value != pv.(*Result).Scalars[0].Value || r.Scalars[0].Value == 0 {
		t.Errorf("res %#v, pv %#v", res, pv)
	}
}

// A gate over a step the graph does not compute (here one a false static
// when turned off) is never taken as true: it is a requirement naming the
// read, and the gate is undecided, saying so (VB01_11b).
func TestGateOverAStepNotComputed(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: g
settings:
  - {name: method, kind: choice, values: [a, b]}
steps:
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: off, kind: derived, fn: gate, of: [pv], args: {op: "<", than: 1.0e30}, when: "setting.method == b"}
  - {id: alt, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}, when: "not off"}
`))
	g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"g": {"method": "a"}}}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}}})
	if err != nil {
		t.Fatal(err)
	}
	var found *MissingInput
	for i, in := range req.Inputs {
		if in.What == "the when of step alt reads off, which this plan does not compute: the gate is undecided (alt)" {
			found = &req.Inputs[i]
		}
	}
	if found == nil || !slices.Equal(found.Nodes, []string{"g/alt/gate"}) {
		t.Fatalf("requirements %v (%+v)", req.Sentences(), found)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, ok := rep.Output("g/alt/gate")
	gt, isGate := out.(rungraph.Gate)
	if !ok || !isGate || gt.Reason != "not off: off is not computed, so the step is not run" {
		t.Errorf("gate %#v", out)
	}
	// Undecided: the gated step is not run, and is not computed with the
	// gate's reason (VB01_13b, Q73), never run silently.
	alt, _ := rep.Output("g/alt")
	r, isResult := alt.(*Result)
	if !isResult || r.NotComputed != "not computed: the gate not off: off is not computed, so the step is not run" {
		t.Errorf("gated step %#v", alt)
	}
	nc := RunNotComputed(rep, req)
	if !slices.ContainsFunc(nc, func(in MissingInput) bool { return slices.Contains(in.Nodes, "g/alt") }) {
		t.Errorf("not computed %+v", nc)
	}
}

// An issue-date scope splits a line's records: the scoped runs' aggregates
// sum to the unscoped run's; without a filter the key is VB01_1c's; a
// nine-month gap between the nested plans' scopes (issues from 2016-01-01
// to 2016-09-30, in neither old nor new) is reported, as a missing node a
// step reading the nested plans reads.
func TestScopes(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	dir := t.TempDir()
	write(t, dir, "inner/plan.yaml", "format_version: 1\nregime: inner\nsteps:\n  - {id: base, kind: run}\n")
	p := load(t, reg, write(t, dir, "top/plan.yaml", `format_version: 1
regime: top
steps:
  - {id: all, kind: run, scope: {product: [term]}}
  - {id: old, kind: plan, plan: ../inner/plan.yaml, scope: {product: [term], issue_date: {before: 2016-01-01}}}
  - {id: new, kind: plan, plan: ../inner/plan.yaml, scope: {product: [term], issue_date: {from: 2016-10-01}}}
  - {id: none, kind: plan, plan: ../inner/plan.yaml, scope: {product: [fda]}}
  - {id: pv_old, kind: derived, fn: pv_at_curve, of: [old], args: {curve: flat}}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}}})
	if err != nil {
		t.Fatal(err)
	}
	var gap *MissingInput
	var empty bool
	for i, in := range req.Inputs {
		if strings.Contains(in.What, "1 records of term issued 2016-09-01 to 2016-09-01 are in no nested plan's scope") && in.Count == 1 {
			gap = &req.Inputs[i]
		}
		if strings.Contains(in.What, "scope of none is empty") {
			empty = true
		}
	}
	if gap == nil || !empty {
		t.Fatalf("requirements %v", req.Sentences())
	}
	if !slices.Equal(gap.Nodes, []string{"top/not_valued/term/uncovered", "top/pv_old"}) {
		t.Errorf("the gap's nodes %v", gap.Nodes)
	}
	all, _ := nodeByID(g, "top/all")
	key, _, err := m.LineKey(runner.LineRun{Line: "term"})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Deps) != 1 || !strings.HasPrefix(all.Deps[0], "lcf/term/scenario=0") {
		t.Fatalf("all reads %v", all.Deps)
	}
	if n, _ := nodeByID(g, all.Deps[0]); n.Key != key {
		t.Errorf("unscoped node key %s, VB01_1c's %s", n.Key, key)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	get := func(rep *rungraph.Report, id string) *runner.LineValue {
		out, ok := rep.Output(id)
		if !ok {
			n, _ := rep.Node(id)
			t.Fatalf("%s: %s %s", id, n.State, n.Error)
		}
		return out.(*Result).Lines["term"][0]
	}
	whole, old, nw := get(rep, "top/all"), get(rep, "top/old.base"), get(rep, "top/new.base")
	if old.Total().Records+nw.Total().Records != whole.Total().Records-1 {
		t.Errorf("records %d + %d + 1 gap, all %d", old.Total().Records, nw.Total().Records, whole.Total().Records)
	}
	if out, _ := rep.Output("top/pv_old"); !strings.Contains(out.(*Result).NotComputed, "are in no nested plan's scope") {
		t.Errorf("pv_old reads the gap's hole: %#v", out)
	}
	// With the gap's record in its own scope, the three sum to the whole.
	gp := load(t, reg, write(t, dir, "gap/plan.yaml", `format_version: 1
regime: gap
steps:
  - {id: mid, kind: plan, plan: ../inner/plan.yaml, scope: {product: [term], issue_date: {from: 2016-01-01, before: 2016-10-01}}}
`))
	g2, _, err := Compile(reporting.Setup{}, []*plan.Plan{gp}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	rep2, err := g2.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	mid := get(rep2, "gap/mid.base")
	// The term line reads no scenario: one projection. Each scoped run's
	// groups (plan codes) are the unscoped run's records split, and a
	// group's aggregate adds its policies in the same order in each, but
	// the total adds the groups' aggregates, and the three totals add
	// different subsets of them: a sum in another order can move the last
	// bits. So the check is to 1e-12 relative, not to the bit.
	a, b, c, w := old.NetCashFlows(), nw.NetCashFlows(), mid.NetCashFlows(), whole.NetCashFlows()
	for i := range w {
		if d := a[i] + b[i] + c[i] - w[i]; math.Abs(d) > 1e-12*math.Max(1, math.Abs(w[i])) {
			t.Fatalf("month %d: %v + %v + %v != %v", i, a[i], b[i], c[i], w[i])
		}
	}
}

// A record with no unit value is a requirement naming the line and count,
// compiled as a missing node the step reading the units reads (its result
// says not computed); the expander adds the per-unit nodes when it runs and
// they compute.
func TestUnits(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	dir := t.TempDir()
	write(t, dir, "rules.yaml", "units:\n  name: tens\n  key:\n    - map: {field: plan_code, values: {T10: ten, T20: twenty}}\n")
	p := load(t, reg, write(t, dir, "plan.yaml", `format_version: 1
regime: u
steps:
  - {id: inforce, kind: snapshot, source: inforce, scope: {product: [term]}}
  - {id: cats, kind: derived, fn: group, of: [inforce], args: {rules: rules.yaml}, scope: {product: [term]}}
  - {id: base, kind: run, per: "unit:rules", scope: {product: [term]}}
  - {id: pv, kind: derived, per: "unit:rules", fn: pv_at_curve, of: [base], args: {curve: flat}, scope: {product: [term]}}
  - {id: total, kind: compose, fn: sum, of: [pv], scope: {product: [term]}}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}}})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, in := range req.Inputs {
		if in.What == "6 records of term have no rules unit: not valued" && in.Count == 6 && slices.Equal(in.Nodes, []string{"u/cats/no_unit=term", "u/total"}) {
			found = true
		}
	}
	if !found {
		t.Errorf("requirements %v %+v", req.Sentences(), req.Inputs)
	}
	if lcf := kinds(g)["lcf"]; lcf != 0 {
		t.Errorf("%d LCF nodes before the expansion", lcf)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"u/base/unit=ten", "u/base/unit=twenty", "u/pv/unit=ten", "u/pv/unit=twenty", "u/total"} {
		if n, ok := rep.Node(id); !ok || n.State != rungraph.Done {
			t.Errorf("%s: %+v", id, n)
		}
	}
	for _, id := range []string{"u/pv/unit=ten", "u/pv/unit=twenty"} {
		if out, _ := rep.Output(id); len(out.(*Result).Scalars) != 1 || out.(*Result).NotComputed != "" {
			t.Errorf("%s: %#v", id, out)
		}
	}
	out, _ := rep.Output("u/total")
	if r := out.(*Result); r.NotComputed != "not computed: 6 records of term have no rules unit: not valued" {
		t.Errorf("total %#v", r)
	}
	hole, _ := rep.Output("u/cats/no_unit=term")
	if r := hole.(*Result); len(r.Scalars) != 1 || r.NotComputed == "" {
		t.Errorf("the hole's output %#v", r)
	}
	if len(RunRequirements(rep)) != 0 {
		t.Errorf("run requirements %v", RunRequirements(rep))
	}
	if extra := RunNotComputed(rep, req); len(extra) != 0 {
		t.Errorf("not computed and not listed: %+v", extra)
	}
}

// Records the reader rejects are a compile-time requirement by reason (here
// not "no unit"), a missing node the run step reading the line reads; a
// record the projection refuses (reject_rows) is a run requirement from
// the LCF node's result.
func TestRejectedRecords(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(td, "modelpoints_term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimRight(string(src), "\n"), "\n")
	header := strings.Split(rows[0], ",")
	edit := func(id string, set map[string]string) string {
		r := strings.Split(rows[1], ",")
		for i, h := range header {
			if h == "id" {
				r[i] = id
			}
			if v, ok := set[h]; ok {
				r[i] = v
			}
		}
		return strings.Join(r, ",")
	}
	// BAD1: a face of 0 (the reader's product check, at compile time too;
	// a blank cover end runs to age 121, UI02_2a). ENDED: cover ended before the valuation date (the projection
	// refuses it: only a run with reject_rows sees it).
	bad := edit("BAD1", map[string]string{"face": "0"})
	ended := edit("ENDED", map[string]string{"issue_date": "2010-03-01", "coverage_years": "5", "pay_years": "5"})
	inforce := write(t, t.TempDir(), "mp.csv", strings.Join(append(rows, bad, ended), "\n")+"\n")
	m := fixtureWith(t, inforce, true)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: r\nsteps:\n  - {id: base, kind: run, scope: {product: [term]}}\n"))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	var rej *MissingInput
	for i, in := range req.Inputs {
		if strings.HasPrefix(in.What, "1 records of term are rejected (") && in.Count == 1 {
			rej = &req.Inputs[i]
		}
	}
	n := 0
	for _, in := range req.Inputs {
		if strings.Contains(in.What, " are rejected (") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("compile-time rejections %v: the projection's refusal is a run's only", req.Sentences())
	}
	if rej == nil || strings.Contains(rej.What, "unit") || !slices.Equal(rej.Nodes, []string{"model/not_valued/term/rejected=1", "r/base"}) {
		t.Fatalf("requirements %v %+v", req.Sentences(), req.Inputs)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := rep.Output("r/base"); !strings.Contains(out.(*Result).NotComputed, "1 records of term are rejected") {
		t.Errorf("base %#v", out)
	}
	run := RunRequirements(rep)
	if len(run) != 2 {
		t.Fatalf("run requirements %+v", run)
	}
	var projected bool
	for _, in := range run {
		if in.Count != 1 || len(in.Nodes) != 1 || in.Nodes[0] != "lcf/term/scenario=0" {
			t.Errorf("run requirement %+v", in)
		}
		if in.What != rej.What {
			projected = true // the record only the projection refuses
		}
	}
	if !projected {
		t.Errorf("no run requirement for the record the projection refuses: %+v", run)
	}
}

// Carried from VB01_2h: a run step's asset_overlay hash changes the solve
// node's key and no LCF key.
func TestOverlayMovesOnlySolveKey(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	dir := t.TempDir()
	ov := write(t, dir, "ov.yaml", "format_version: 1\nasset_overlay: prescribed\nforbid: [borrowing]\n")
	p := load(t, reg, write(t, dir, "plan.yaml", `format_version: 1
regime: o
steps:
  - {id: bel, kind: run, per: block, asset_overlay: ov.yaml, solve: {target: run_off}}
`))
	keys := func() map[string]string {
		g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
		if err != nil {
			t.Fatal(err)
		}
		if !req.Empty() {
			t.Fatalf("requirements %v", req.Sentences())
		}
		out := map[string]string{}
		for _, n := range g.Nodes() {
			out[n.ID] = string(n.Key)
		}
		return out
	}
	before := keys()
	write(t, dir, "ov.yaml", "format_version: 1\nasset_overlay: prescribed\nforbid: [borrowing, external_sales]\n")
	if _, err := os.Stat(ov); err != nil {
		t.Fatal(err)
	}
	after := keys()
	var moved []string
	for id, k := range before {
		if after[id] != k {
			moved = append(moved, id)
		}
	}
	slices.Sort(moved)
	if !slices.Equal(moved, []string{"o/bel/block=trad", "o/bel/block=wl"}) {
		t.Errorf("keys moved: %v", moved)
	}
}

// A setting the plan does not declare is an error (strict).
func TestUndeclaredSetting(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	ebs := load(t, reg, filepath.Join(plansDir, "ebs", "plan.yaml"))
	_, _, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"ebs": {"nope": 1}}}, []*plan.Plan{ebs}, m, Inputs{})
	if err == nil || !strings.Contains(err.Error(), `"nope" is not a setting`) {
		t.Errorf("err = %v", err)
	}
}

func TestPVAtCurve(t *testing.T) {
	pv, err := PVAtCurve([]float64{100, 100}, []float64{0.05})
	if err != nil {
		t.Fatal(err)
	}
	want := 100*math.Pow(1.05, -1.0/12) + 100*math.Pow(1.05, -2.0/12)
	if math.Abs(pv-want) > 1e-12 {
		t.Errorf("pv %v, want %v", pv, want)
	}
}

// formula_reserve runs the of step's lines on the named reserves/ file, a
// legacy US statutory settings file, as a reserve basis override: its own
// LCF nodes (a key change, listing reserve_override), the base nodes
// unchanged, and the opening reserve by line. The settings here are made
// up (one CRVM band a product, fixed rates), so the legacy reserves differ
// from the base run's present values.
func TestFormulaReserve(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	dir := t.TempDir()
	cso, err := filepath.Abs("../../tables/USA_Mortality/2017_cso_loaded_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	band := func(product string) string {
		return "  " + product + ":\n    bands:\n      - {name: A, issued_from: 1900-01-01, issued_to: 2099-12-31, mortality: " + cso +
			", valuation_rate: {fixed: 0.04}, nonforfeiture_rate: {fixed: 0.05}, options: {method: crvm, table_age_basis: anb, policy_age_basis: anb}}\n"
	}
	write(t, dir, "reserves/cv.yaml", "# test settings, made up\nlabel: {valuation_basis: test, regulatory_regime: test}\nproducts:\n"+band("term")+band("whole_life"))
	p := load(t, reg, write(t, dir, "plan.yaml", `format_version: 1
regime: f
steps:
  - {id: base, kind: run, scope: {product: [term, whole_life]}}
  - {id: npr, kind: derived, fn: formula_reserve, of: [base], args: {method: cv}, scope: {product: [term, whole_life]}}
  - {id: gone, kind: derived, fn: formula_reserve, of: [base], args: {method: nope}}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Inputs) != 1 || !strings.Contains(req.Inputs[0].What, "reserve method nope is not in the package") || len(req.Missing) != 0 {
		t.Errorf("requirements %v", req.Sentences())
	}
	npr, _ := nodeByID(g, "f/npr")
	var overridden []string
	for _, d := range npr.Deps {
		if strings.HasSuffix(d, "/reserve=cv") {
			overridden = append(overridden, d)
			n, _ := nodeByID(g, d)
			line := strings.Split(d, "/")[1]
			key, listing, err := m.LineKey(runner.LineRun{Line: line, ReserveBasis: filepath.Join(dir, "reserves", "cv.yaml")})
			if err != nil {
				t.Fatal(err)
			}
			base, _, _ := m.LineKey(runner.LineRun{Line: line})
			if n.Key != key || key == base || !strings.Contains(listing, "\nreserve_override ") {
				t.Errorf("%s: key %s, the runner's %s (base %s)", d, n.Key, key, base)
			}
		}
	}
	if len(overridden) != 2 {
		t.Fatalf("npr reads %v", npr.Deps)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, ok := rep.Output("f/npr")
	if !ok {
		n, _ := rep.Node("f/npr")
		t.Fatalf("npr: %s %s", n.State, n.Error)
	}
	r := out.(*Result)
	base, _ := rep.Output("f/base")
	if r.NotComputed != "" || len(r.Scalars) != 2 {
		t.Fatalf("npr %#v", r)
	}
	for _, sc := range r.Scalars {
		if b := base.(*Result).Lines[sc.Owner][0].Total().OpeningReserve; sc.Value == b || sc.Value <= 0 || b == 0 {
			t.Errorf("%s: legacy reserve %v, the base run's present value %v", sc.Owner, sc.Value, b)
		}
	}
}

// pv_at_curve reads a curve from the market snapshot the plan's market step
// names (scenarios.LoadSnapshot, NamedCurve.SpotsTo); a curve not in the
// snapshot is a requirement.
func TestPVAtSnapshotCurve(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	snap, err := filepath.Abs("../../testdata/reporting/market/snapshot.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: c
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: base, kind: run, scope: {product: [term]}}
  - {id: flat, kind: derived, fn: pv_at_curve, of: [base], args: {curve: market.flat_test}}
  - {id: up, kind: derived, fn: pv_at_curve, of: [base], args: {curve: market.upward_test}}
  - {id: absent, kind: derived, fn: pv_at_curve, of: [base], args: {curve: market.nope}}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Files: map[string][]string{"market": {snap}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Inputs) != 1 || req.Inputs[0].What != "curve market.nope is not in the market snapshot snapshot.yaml (absent)" || !slices.Equal(req.Inputs[0].Nodes, []string{"c/absent"}) {
		t.Errorf("requirements %+v", req.Inputs)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	base, _ := rep.Output("c/base")
	cf := base.(*Result).Lines["term"][0].NetCashFlows()
	want, err := PVAtCurve(cf, []float64{0.04})
	if err != nil {
		t.Fatal(err)
	}
	flat, _ := rep.Output("c/flat")
	if r := flat.(*Result); len(r.Scalars) != 1 || math.Abs(r.Scalars[0].Value-want) > 1e-9*math.Abs(want) {
		t.Errorf("flat %#v, want %v", r, want)
	}
	up, _ := rep.Output("c/up")
	if r := up.(*Result); len(r.Scalars) != 1 || r.Scalars[0].Value == flat.(*Result).Scalars[0].Value {
		t.Errorf("up %#v", r)
	}
	if out, _ := rep.Output("c/absent"); !strings.Contains(out.(*Result).NotComputed, "market.nope") {
		t.Errorf("absent %#v", out)
	}
}

// A collar the plan gives no width, or a discount that is none of the
// earned rate, a scenario column and a market curve (US3a), is a
// compile-time requirement listing its solve nodes.
func TestCollarArgs(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: k
steps:
  - {id: nowidth, kind: run, per: block, solve: {target: collar}}
  - {id: curve, kind: run, per: block, solve: {target: collar, args: {width: 0.02, discount: curve}}}
`))
	_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Missing) != 2 {
		t.Fatalf("requirements %v", req.Sentences())
	}
	for _, mi := range req.Missing {
		if !strings.HasPrefix(mi.Name, "collar (") || !slices.Equal(mi.Nodes, []string{"k/" + mi.Step + "/block=trad", "k/" + mi.Step + "/block=wl"}) {
			t.Errorf("%+v", mi)
		}
	}
	if !strings.Contains(req.Missing[0].Name, "width") || !strings.Contains(req.Missing[1].Name, "the discount is earned_rate, {scenario_column") {
		t.Errorf("%+v", req.Missing)
	}
}

// A settings: entry for a regime no active plan names is kept, not refused
// (a basis turned off keeps its settings), and said once as information.
func TestSettingsForNoPlan(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	ebs := load(t, reg, filepath.Join(plansDir, "ebs", "plan.yaml"))
	g, _, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"ebs": ebsSettings, "solvency2": {"x": 1}}}, []*plan.Plan{ebs}, m, Inputs{})
	if err != nil {
		t.Fatalf("settings of an unused regime refused: %v", err)
	}
	found := false
	for _, n := range g.Nodes() {
		found = found || n.ID == "setup/unused_settings"
	}
	if !found {
		t.Error("unused settings not said as information")
	}
}

// pv_at_curve's spread is added to every spot before discounting; scale is
// the read scalar times a number (a setting or a literal), or the number
// alone when it reads nothing (VB01_10a).
func TestPVSpreadAndScale(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	snap, err := filepath.Abs("../../testdata/reporting/market/snapshot.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: c
settings:
  - {name: spread, kind: rate}
  - {name: share, kind: number}
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: base, kind: run, scope: {product: [term]}}
  - {id: flat, kind: derived, fn: pv_at_curve, of: [base], args: {curve: market.flat_test}}
  - {id: wide, kind: derived, fn: pv_at_curve, of: [base], args: {curve: market.flat_test, spread: setting.spread}}
  - {id: lit, kind: derived, fn: pv_at_curve, of: [base], args: {curve: market.flat_test, spread: 0.01}}
  - {id: part, kind: derived, fn: scale, of: [flat], args: {by: setting.share}}
  - {id: alone, kind: derived, fn: scale, args: {by: 250}}
`))
	setup := reporting.Setup{Settings: map[string]map[string]any{"c": {"spread": 0.01, "share": 0.5}}}
	g, req, err := Compile(setup, []*plan.Plan{p}, m, Inputs{Files: map[string][]string{"market": {snap}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Inputs) != 0 {
		t.Errorf("requirements %+v", req.Inputs)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	base, _ := rep.Output("c/base")
	cf := base.(*Result).Lines["term"][0].NetCashFlows()
	want, err := PVAtCurve(cf, []float64{0.05})
	if err != nil {
		t.Fatal(err)
	}
	got := func(id string) float64 {
		o, _ := rep.Output("c/" + id)
		r := o.(*Result)
		if len(r.Scalars) != 1 {
			t.Fatalf("%s: %#v", id, r)
		}
		return r.Scalars[0].Value
	}
	flat := got("flat")
	for _, id := range []string{"wide", "lit"} {
		if v := got(id); math.Abs(v-want) > 1e-9*math.Abs(want) || v == flat {
			t.Errorf("%s %v, want the PV at the curve + 1%%: %v (level %v)", id, v, want, flat)
		}
	}
	if v := got("part"); v != flat*0.5 {
		t.Errorf("part %v, want %v", v, flat*0.5)
	}
	if v := got("alone"); v != 250 {
		t.Errorf("alone %v", v)
	}
}

// The collar's earned-rate base floor is the registered setting
// collar_earned_base_share (VB01_12d): every plan takes it with its default,
// the setup's settings may give it, and its value is in the collar solve
// nodes' keys (the default's key is the same as the default given). A plan
// may not declare it, and a collar's value: is book or market.
func TestCollarEarnedBaseShareSetting(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	if d, ok := reg.Setting(SettingCollarEarnedBaseShare); !ok || d.Default != assets.CollarEarnedBaseShareDefault {
		t.Fatalf("registered %+v %v", d, ok)
	}
	dir := t.TempDir()
	p := load(t, reg, write(t, dir, "plan.yaml", `format_version: 1
regime: k
steps:
  - {id: dr, kind: run, per: block, solve: {target: collar, args: {width: 0.02, discount: earned_rate}}}
  - {id: mv, kind: run, per: block, solve: {target: collar, args: {width: 0.02, discount: earned_rate, value: market}}}
`))
	keys := func(settings map[string]any) map[string]string {
		t.Helper()
		setup := reporting.Setup{}
		if settings != nil {
			setup.Settings = map[string]map[string]any{"k": settings}
		}
		g, req, err := Compile(setup, []*plan.Plan{p}, m, Inputs{})
		if err != nil {
			t.Fatal(err)
		}
		if len(req.Missing) != 0 {
			t.Fatalf("requirements %v", req.Sentences())
		}
		out := map[string]string{}
		for _, n := range g.Nodes() {
			if strings.HasPrefix(n.ID, "k/dr/") || strings.HasPrefix(n.ID, "k/mv/") {
				out[n.ID] = string(n.Key)
			}
		}
		return out
	}
	def, given, other := keys(nil), keys(map[string]any{SettingCollarEarnedBaseShare: 0.001}), keys(map[string]any{SettingCollarEarnedBaseShare: 0.01})
	if len(def) != 4 {
		t.Fatalf("solve nodes %v", def)
	}
	for id, k := range def {
		if given[id] != k || other[id] == k {
			t.Errorf("%s: default %s, 0.001 %s, 0.01 %s: want the default's key at 0.001 and another at 0.01", id, k, given[id], other[id])
		}
	}
	if def["k/dr/block=trad"] == def["k/mv/block=trad"] {
		t.Error("the value basis is not in the key")
	}
	if _, err := plan.LoadWith(write(t, dir, "own.yaml", `format_version: 1
regime: k
settings:
  - {name: collar_earned_base_share, kind: rate}
steps:
  - {id: dr, kind: run, per: block, solve: {target: collar, args: {width: 0.02, discount: earned_rate}}}
`), reg); err == nil || !strings.Contains(err.Error(), "is the engine's") {
		t.Errorf("a plan declaring the setting: %v", err)
	}
	bad := load(t, reg, write(t, dir, "bad.yaml", `format_version: 1
regime: k
steps:
  - {id: dr, kind: run, per: block, solve: {target: collar, args: {width: 0.02, discount: earned_rate, value: fair}}}
`))
	_, req, err := Compile(reporting.Setup{}, []*plan.Plan{bad}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Missing) != 1 || !strings.Contains(req.Missing[0].Name, "value is book") {
		t.Errorf("value fair: %v", req.Sentences())
	}
}

// A collar step's scalar is its reserve R on the collar's basis
// (SetResult.Reserve, VB01_12d), not the starting market value: the collar
// the solve node builds (earned rate discount, book value, the registered
// share) on a bond with book value 950 and market value 1,000 and a
// liability of 100 at month 12. The starting assets at book (StartValue,
// 950 s) and at market (StartMarketValue, 1,000 s) stay on the result's
// Solve. Every other target's scalar is its starting assets.
func TestCollarScalarIsReserve(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "holdings.csv", "asset_id,source,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate,accrued_interest,apply_defaults,cashflow_id\nZ1,,fixed,1000,950,1000,0,1,2027-01-31,,,,,,,\n")
	cfg, err := assets.LoadPool(assets.PoolSpec{Source: dir, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), Portfolios: []assets.PortfolioSpec{{Name: "holdings", Assumptions: write(t, dir, "portfolio.yaml", "defaults: {method: haircut}\n"), Classes: []assets.ClassSpec{{Name: "holdings", Holdings: assets.FileRef{File: dir + "/holdings.csv", Layout: assets.BuiltinLegacyHoldings}, Assumptions: write(t, dir, "class.yaml", "investment_expense: 0\ndefaults: {rate: 0}\n")}}}}}, assets.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	liab := make([]float64, 12)
	liab[11] = -100
	sv := &plan.Solve{Target: "collar", Args: map[string]any{"width": 0.02, "discount": assets.DiscountEarnedRate}}
	basis, why := collarBasis(sv)
	if why != "" || basis != assets.ValueBook {
		t.Fatalf("basis %q (%s)", basis, why)
	}
	col := &assets.Collar{Width: 0.02, Statistic: assets.Statistic{Kind: assets.StatisticNone}, Discount: assets.Discount{Kind: assets.DiscountEarnedRate}, Basis: basis, EarnedBaseShare: assets.CollarEarnedBaseShareDefault}
	res, err := assets.SolveSet([]*assets.Config{cfg}, []assets.Options{{ValuationDate: cfg.ValuationDate, Months: 12, LiabilityCashFlow: liab}}, col)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled {
		t.Fatalf("not settled: %s", res.Reason)
	}
	if v := solveValue(col, res); v != res.Reserve || math.Abs(v-res.StartMarketValue) < 1 {
		t.Errorf("scalar %v, reserve %v, starting market value %v: want the reserve, apart from the market value", v, res.Reserve, res.StartMarketValue)
	}
	if math.Abs(res.StartValue-950*res.Scale) > 1e-6 || math.Abs(res.StartMarketValue-1000*res.Scale) > 1e-6 {
		t.Errorf("s %v: StartValue %v, StartMarketValue %v", res.Scale, res.StartValue, res.StartMarketValue)
	}
	if math.Abs(res.StartValue-res.Reserve) > 0.02*res.Reserve {
		t.Errorf("A at book %v not within the collar of R %v", res.StartValue, res.Reserve)
	}
	ro := assets.SetResult{SolveResult: assets.SolveResult{StartMarketValue: 42}, Reserve: 7}
	if v := solveValue(assets.RunOffSet{}, ro); v != 42 {
		t.Errorf("run-off scalar %v, want its starting assets", v)
	}
}

// The collar solve node publishes its reserve R as its one scalar
// (VB01_12d), executed through a compiled plan: the block solve (the
// fixture has no asset segment) is a stub returning a collar result on a
// bond of book value 950 and market value 1,000, A at book 95.0, at market
// 100.0, R 96.0. A compose max reading the step sees R too; a run-off
// step's scalar is still its starting assets.
func TestCollarNodeScalarIsReserve(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: k
steps:
  - {id: dr, kind: run, per: block, solve: {target: collar, args: {width: 0.02, discount: earned_rate}}}
  - {id: bel, kind: run, per: block, solve: {target: run_off}}
  - {id: res, kind: compose, per: block, fn: max, of: [dr]}
`))
	var targets []assets.SetTarget
	old := solveBlockHook
	defer func() { solveBlockHook = old }()
	solveBlockHook = func(_ context.Context, _ *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
		targets = append(targets, bs.Target)
		r := assets.SetResult{SolveResult: assets.SolveResult{Scale: 0.1, StartMarketValue: 100, Settled: true}, StartValue: 95, Reserve: 96}
		return runner.SolveOutcome{SetResult: r, Scenarios: bs.Scenarios}, nil
	}
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Missing) != 0 {
		t.Fatalf("requirements %v", req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, blk := range []string{"trad", "wl"} {
		out, _ := rep.Output("k/dr/block=" + blk)
		r, ok := out.(*Result)
		if !ok || r.Solve == nil || len(r.Scalars) != 1 {
			nr, _ := rep.Node("k/dr/block=" + blk)
			t.Fatalf("block %s: %#v (%s)", blk, out, nr.Error)
		}
		if v := r.Scalars[0].Value; v != r.Solve.Reserve || v == r.Solve.StartMarketValue || v != 96 {
			t.Errorf("block %s: collar scalar %v, reserve %v, starting market value %v: want the reserve", blk, v, r.Solve.Reserve, r.Solve.StartMarketValue)
		}
		if r.Solve.StartValue != 95 {
			t.Errorf("block %s: StartValue %v", blk, r.Solve.StartValue)
		}
		bel, _ := rep.Output("k/bel/block=" + blk)
		if b, ok := bel.(*Result); !ok || len(b.Scalars) != 1 || b.Scalars[0].Value != 100 {
			t.Errorf("block %s: run-off %#v, want its starting assets 100", blk, bel)
		}
		res, _ := rep.Output("k/res/block=" + blk)
		if c, ok := res.(*Result); !ok || len(c.Scalars) != 1 || c.Scalars[0].Value != 96 {
			t.Errorf("block %s: compose max over the collar %#v, want R 96", blk, res)
		}
	}
	collars := 0
	for _, tg := range targets {
		if c, ok := tg.(*assets.Collar); ok {
			collars++
			if c.Basis != assets.ValueBook || c.EarnedBaseShare != assets.CollarEarnedBaseShareDefault {
				t.Errorf("collar built %+v", c)
			}
		}
	}
	if collars != 2 {
		t.Errorf("%d collar solves, want one per block", collars)
	}
}
