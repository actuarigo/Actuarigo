package compile

// VB01_13b: the small confirmed items on the compiler's side.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// TestDerivedRulesKey (Q32): rules: is a derived-step key, checked to exist
// at load like any path key (args: rules: was found missing only at
// compile time); it acts as the grouping step's rule set, the same graph
// as args: rules:; given twice it is an error; extends rewrites a base's.
func TestDerivedRulesKey(t *testing.T) {
	reg := registry(t)
	m := fixture(t)
	dir := t.TempDir()
	steps := func(g string) string {
		return "format_version: 1\nregime: k\nsteps:\n  - {id: inforce, kind: snapshot, source: inforce}\n  - {id: g, kind: derived, fn: group, of: [inforce], sticky: true, " + g + "}\n"
	}
	if _, err := plan.LoadWith(write(t, dir, "missing.yaml", steps("rules: groups/r.yaml")), reg); err == nil || !strings.Contains(err.Error(), `rules "groups/r.yaml" does not exist`) {
		t.Fatalf("missing rules: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "groups"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "groups"), "r.yaml", "units:\n  name: r\n  key:\n    - {line: name}\n")
	if _, err := plan.LoadWith(write(t, dir, "both.yaml", steps("rules: groups/r.yaml, args: {rules: groups/r.yaml}")), reg); err == nil || !strings.Contains(err.Error(), "rules is given twice") {
		t.Fatalf("both: %v", err)
	}
	key := load(t, reg, write(t, dir, "key.yaml", steps("rules: groups/r.yaml")))
	arg := load(t, reg, write(t, dir, "arg.yaml", steps("args: {rules: groups/r.yaml}")))
	if got := key.Steps[1].Derived.Rules; got != filepath.Join(dir, "groups", "r.yaml") {
		t.Errorf("Rules = %q", got)
	}
	hashes := map[string]string{}
	for name, p := range map[string]*plan.Plan{"key": key, "arg": arg} {
		g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
		if err != nil {
			t.Fatal(err)
		}
		// The rule set was read: it is not sticky, which the compiler names.
		if !slices.ContainsFunc(req.Missing, func(x Missing) bool { return strings.HasPrefix(x.Name, "sticky: true (the rule set r is not sticky") }) {
			t.Errorf("%s: the rule set was not read: %v", name, req.Sentences())
		}
		hashes[name] = string(GraphHash(g))
	}
	if hashes["key"] != hashes["arg"] {
		t.Errorf("rules: and args: rules: compile differently")
	}
	// A child in another folder extends the base: its rules: is rewritten.
	sub := filepath.Join(dir, "child")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	child := load(t, reg, write(t, sub, "plan.yaml", "format_version: 1\nextends: ../key.yaml\n"))
	if got := child.Steps[1].Derived.Rules; got != filepath.Join(dir, "groups", "r.yaml") {
		t.Errorf("extended Rules = %q", got)
	}
}

// TestNestedPlanGate (13, found by 11b's QA): a dynamic when on a plan step
// gates every step of the nested plan, which depend on its gate node: a
// closed gate leaves them not needed, an open one runs them.
func TestNestedPlanGate(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	for _, c := range []struct {
		when string
		want rungraph.State
	}{{"not ok", rungraph.NotNeeded}, {"ok", rungraph.Done}} {
		dir := t.TempDir()
		write(t, dir, "inner/plan.yaml", "format_version: 1\nregime: inner\nsteps:\n  - {id: base, kind: run}\n  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}\n")
		p := load(t, reg, write(t, dir, "top/plan.yaml", `format_version: 1
regime: g
steps:
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: ok, kind: derived, fn: gate, of: [pv], args: {op: "<", than: 1.0e30}}
  - {id: inner, kind: plan, plan: ../inner/plan.yaml, when: "`+c.when+`"}
`))
		g, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}}})
		if err != nil {
			t.Fatal(err)
		}
		gated := 0
		for _, n := range g.Nodes() {
			if strings.HasPrefix(n.ID, "g/inner.") && !slices.Contains(n.Deps, "g/inner/gate") {
				t.Errorf("%s: nested node %s does not depend on the plan step's gate (deps %v)", c.when, n.ID, n.Deps)
			}
			if strings.HasPrefix(n.ID, "g/inner.") {
				gated++
			}
		}
		if gated == 0 {
			t.Fatalf("%s: no nested nodes", c.when)
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range rep.Nodes {
			if strings.HasPrefix(n.ID, "g/inner.pv") && n.State != c.want {
				t.Errorf("%s: %s is %s, want %s", c.when, n.ID, n.State, c.want)
			}
		}
	}
}

// TestShocksWithoutShockSets (14, found by 12f's QA): a market snapshot
// step's shocks: <name> against a snapshot file with no shock_sets: is a
// requirement naming it, not silently ignored (12f's merge gate made it so;
// this pins it with a snapshot file present).
func TestShocksWithoutShockSets(t *testing.T) {
	reg := registry(t)
	snap, _ := filepath.Abs("../../testdata/reporting/market/shocks.yaml")
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: k\nsteps:\n  - {id: m, kind: snapshot, source: market, shocks: bma_sba_9}\n"))
	_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, fixture(t), Inputs{Files: map[string][]string{"market": {snap}}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(req.Sentences(), func(s string) bool {
		return strings.Contains(s, "shocks: bma_sba_9 (the market snapshot has no shock_sets")
	}) {
		t.Errorf("requirements %v", req.Sentences())
	}
}

// TestMemberOwnerRule (15, found by 12e's QA): one member→(level, owner)
// rule. A per: stress pv_at_curve and scale are entity-level with no owner
// (MemberOwner), never a block owned by "stress=up".
func TestMemberOwnerRule(t *testing.T) {
	for m, want := range map[string]struct {
		level runner.Level
		owner string
	}{"block=b": {runner.LevelBlock, "b"}, "entity=e": {runner.LevelEntity, "e"}, "unit=u": {runner.LevelEntity, "u"}, "stress=up": {runner.LevelEntity, ""}, "": {runner.LevelEntity, ""}} {
		if l, o := MemberOwner(m); l != want.level || o != want.owner {
			t.Errorf("MemberOwner(%q) = %v %q", m, l, o)
		}
	}
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: k
steps:
  - {id: base, kind: run, per: stress, stresses: [up]}
  - {id: pv, kind: derived, per: stress, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: sc, kind: derived, per: stress, fn: scale, of: [pv], args: {by: 2}}
  - {id: tot, kind: compose, per: stress, fn: sum, of: [pv]}
`))
	m := fixture(t)
	g, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}},
		Stresses: map[string]map[string]string{"k": {"up": filepath.Join(stressDir, "preneed_mort_up.yaml")}}})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"k/pv/stress=up", "k/sc/stress=up"} {
		out, _ := rep.Output(id)
		r, ok := out.(*Result)
		if !ok || r.NotComputed != "" || len(r.Scalars) == 0 {
			t.Fatalf("%s: %#v", id, out)
		}
		for _, s := range r.Scalars {
			if s.Level != runner.LevelEntity || s.Owner != "" {
				t.Errorf("%s: scalar at %v owned by %q, want entity level, no owner", id, s.Level, s.Owner)
			}
		}
	}
	// A per: stress compose is owned by the basis, or the model's one
	// entity: never by "stress=up".
	want := "k"
	if st := m.Structure(); st != nil && len(st.Entities) == 1 {
		want = st.Entities[0].Name
	}
	out, _ := rep.Output("k/tot/stress=up")
	if r, ok := out.(*Result); !ok || len(r.Scalars) != 1 || r.Scalars[0].Owner != want {
		t.Errorf("compose per stress: %#v, want owner %q", out, want)
	}
}

// The same nested plan under two different outer gates (13): its keyed
// nodes are keyed on their gate, so they are two nodes, never one alias.
func TestNestedPlanGateKeys(t *testing.T) {
	reg := registry(t)
	dir := t.TempDir()
	write(t, dir, "inner/plan.yaml", "format_version: 1\nregime: inner\nsteps:\n  - {id: base, kind: run}\n")
	p := load(t, reg, write(t, dir, "top/plan.yaml", `format_version: 1
regime: g
steps:
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: ok, kind: derived, fn: gate, of: [pv], args: {op: "<", than: 1.0e30}}
  - {id: ok2, kind: derived, fn: gate, of: [pv], args: {op: ">", than: -1.0e30}}
  - {id: one, kind: plan, plan: ../inner/plan.yaml, when: ok}
  - {id: two, kind: plan, plan: ../inner/plan.yaml, when: ok2}
`))
	g, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, fixture(t), Inputs{Curves: map[string][]float64{"flat": {0.03}}})
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for _, n := range g.Nodes() {
		if n.ID == "g/one.base" || n.ID == "g/two.base" {
			keys[n.ID] = string(n.Key)
		}
	}
	if len(keys) != 2 || keys["g/one.base"] == "" || keys["g/one.base"] == keys["g/two.base"] {
		t.Errorf("the nested collectors under two gates: %v (aliases %v)", keys, g.Aliases())
	}
}

// TestSolveStatisticNamed (item 2, QA round 1): a solve statistic its
// target does not take is a requirement naming the target and what it
// takes, and the step is not computed; one it takes compiles.
func TestSolveStatisticNamed(t *testing.T) {
	reg := registry(t)
	m := fixture(t)
	for _, c := range []struct {
		target, args string
		bad          []string
		good         string
		takes        string
	}{
		{"sufficiency", "args: {held: 1000}", []string{"mean", "tail_average"}, "cte", "max or cte"},
		{"collar", "args: {width: 0.02, discount: earned_rate}", []string{"max", "mean", "tail_average"}, "cte", "cte"},
		{"run_off", "", []string{"cte", "mean", "tail_average"}, "max", "max"},
	} {
		for _, st := range append(c.bad, c.good) {
			p := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: k\nsteps:\n  - {id: s, kind: run, per: block, solve: {target: "+c.target+", statistic: {"+st+": 0.7}, "+c.args+"}}\n"))
			_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
			if err != nil {
				t.Fatal(err)
			}
			want := "statistic: " + st + " on " + c.target + " (a " + c.target + " solve takes " + c.takes + ")"
			named := slices.ContainsFunc(req.Missing, func(x Missing) bool { return x.Name == want && len(x.Nodes) > 0 })
			if st == c.good && slices.ContainsFunc(req.Missing, func(x Missing) bool { return strings.HasPrefix(x.Name, "statistic:") }) {
				t.Errorf("%s %s: named though the target takes it: %v", c.target, st, req.Sentences())
			}
			if st != c.good && !named {
				t.Errorf("%s %s: not named %q: %v", c.target, st, want, req.Sentences())
			}
		}
	}
}
