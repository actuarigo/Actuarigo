package plan

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const plansDir = "../../testdata/reporting/plans"

func m(step, name, kind string) Missing { return Missing{Step: step, Name: name, Kind: kind} }

// The seven regimes of VB01_0, written as files, load; and everything they
// name is Missing, because no regime phase has registered anything yet. A
// regime phase that registers a function sees its list shrink here.
func TestPaperPlansLoadAndMissing(t *testing.T) {
	pv := m("bel_sa", "pv_at_curve", MissingFunction)
	ebsTail := []Missing{
		m("lapc", "max_minus_base", MissingFunction),
		m("charges", "factor_charges", MissingFunction),
		m("bscr", "correlation", MissingFunction),
		m("rm", "cost_of_capital", MissingFunction),
		m("rm_by_block", "allocate", MissingFunction),
	}
	want := map[string][]Missing{
		"ebs": append(append([]Missing{
			m("", "solve_loop", MissingCapability),
			m("bel_sba", "run_off", MissingSolve), pv, m("stresses", "run_off", MissingSolve)}, ebsTail...),
			m("tp", "sum_no_offset", MissingFunction)),
		"solvency2": append(append([]Missing{m("", "solve_loop", MissingCapability), pv, m("stresses", "run_off", MissingSolve)}, ebsTail...),
			m("tp", "sum", MissingFunction)),
		"esr": append(append([]Missing{m("", "solve_loop", MissingCapability), pv, m("stresses", "run_off", MissingSolve)}, ebsTail...),
			m("tp", "sum", MissingFunction)),
		"us_stat": {
			m("", "solve_loop", MissingCapability),
			m("reserve", "sum", MissingFunction),
			m("aat", "sufficiency", MissingSolve),
			m("avr_imr", "rule_balance", MissingFunction),
			m("tax", "sum", MissingFunction),
			m("c1", "rbc_component", MissingFunction),
			m("c2", "rbc_component", MissingFunction),
			m("c3", "rbc_component", MissingFunction),
			m("c4", "rbc_component", MissingFunction),
			m("rbc", "correlation", MissingFunction),
			m("legacy.reserve", "formula_reserve", MissingFunction),
			m("legacy.tax", "formula_reserve", MissingFunction),
			m("vm20", "solve_loop", MissingCapability),
			m("vm20.cats", "group", MissingFunction),
			m("vm20.npr", "formula_reserve", MissingFunction),
			m("vm20.set_ok", "exclusion_ratio", MissingFunction),
			m("vm20.det_ok", "det_test", MissingFunction),
			m("vm20.dr", "collar", MissingSolve),
			m("vm20.sr", "collar", MissingSolve),
			m("vm20.res", "max", MissingFunction),
			m("vm22", "solve_loop", MissingCapability),
			m("vm22.sr", "collar", MissingSolve),
			m("vm22.res", "max", MissingFunction),
			m("carvm.reserve", "formula_reserve", MissingFunction),
			m("carvm.tax", "formula_reserve", MissingFunction),
		},
		"ifrs17": {
			m("profit", "pv_at_curve", MissingFunction),
			m("groups", "group", MissingFunction),
			m("fcf_cur", "pv_at_curve", MissingFunction),
			m("fcf_lck", "pv_at_curve", MissingFunction),
			m("ra", "cost_of_capital", MissingFunction),
			m("csm", "rule_balance", MissingFunction),
		},
		"ldti": {
			m("", "replay_with_history", MissingCapability),
			m("", "risk_neutral_scenarios", MissingCapability),
			m("new_this_period", "is_new_this_period", MissingFunction),
			m("cohorts", "group", MissingFunction),
			m("lfpb", "replay_npr", MissingFunction),
			m("fee", "solve", MissingFunction),
			m("dac", "dac_amortization", MissingFunction),
			m("comp", "sum", MissingFunction),
		},
		"jgaap": {
			m("", "solve_loop", MissingCapability),
			m("std_reserve", "formula_reserve", MissingFunction),
			m("fcfa_needed", "fcfa_required", MissingFunction),
			m("fcfa", "sufficiency", MissingSolve),
			m("contingency", "rule_balance", MissingFunction),
		},
	}
	if len(want) != 7 {
		t.Fatalf("%d plans pinned, want the seven regimes", len(want))
	}
	for name, missing := range want {
		p, err := Load(filepath.Join(plansDir, name, "plan.yaml"))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if p.Regime != name {
			t.Errorf("%s: regime %q", name, p.Regime)
		}
		if got := p.AllMissing(); !slices.Equal(got, missing) {
			t.Errorf("%s: missing\n got %v\nwant %v", name, got, missing)
		}
	}
}

func TestNestedPlansLoadedNotFlattened(t *testing.T) {
	p, err := Load(filepath.Join(plansDir, "us_stat", "plan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Steps) != 17 {
		t.Errorf("%d steps: nested steps must not be flattened into the parent", len(p.Steps))
	}
	v, _ := p.Step("vm20")
	if v == nil || v.Nested == nil || v.Nested.Loaded == nil || v.Nested.Loaded.Regime != "vm20" {
		t.Fatalf("vm20 step %+v", v)
	}
	if got := v.Scope["product"]; fmt.Sprint(got) != "[term ulsg]" {
		t.Errorf("scope %v", v.Scope)
	}
	a, _ := p.Step("legacy")
	c, _ := p.Step("carvm")
	if a.Nested.Loaded != c.Nested.Loaded {
		t.Error("the same nested plan file is loaded once per load")
	}
	sr, _ := v.Nested.Loaded.Step("sr")
	if sr.Run.Solve.Target != "collar" || sr.Run.Solve.Statistic != "cte" || sr.Run.Solve.StatisticValue != 0.70 {
		t.Errorf("solve %+v", sr.Run.Solve)
	}
	if sr.WhenExpr == nil || sr.WhenExpr.Op != "not" {
		t.Errorf("when %+v", sr.WhenExpr)
	}
}

func TestRegisteredNamesAreNotMissing(t *testing.T) {
	reg := NewRegistry()
	for _, f := range []FuncSpec{
		{Name: "pv_at_curve", Use: UseDerived, Args: []ArgSpec{{Name: "curve", Kind: ArgString, Required: true}}},
		{Name: "max_minus_base", Use: UseDerived},
		{Name: "factor_charges", Use: UseDerived, Args: []ArgSpec{{Name: "table", Kind: ArgString}}},
		{Name: "cost_of_capital", Use: UseDerived, Args: []ArgSpec{{Name: "driver", Kind: ArgString}, {Name: "rate", Kind: ArgRate}}},
		{Name: "correlation", Use: UseCompose}, {Name: "allocate", Use: UseCompose}, {Name: "sum_no_offset", Use: UseCompose},
	} {
		if err := reg.RegisterFunction(f); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []string{"solve_loop"} {
		if err := reg.RegisterCapability(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := reg.RegisterSolveTarget("run_off"); err != nil {
		t.Fatal(err)
	}
	p, err := LoadWith(filepath.Join(plansDir, "ebs", "plan.yaml"), reg)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Missing) != 0 {
		t.Errorf("missing %v", p.Missing)
	}
}

func TestRegistryChecksRegisteredFunctions(t *testing.T) {
	reg := NewRegistry()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(reg.RegisterFunction(FuncSpec{Name: "pv_at_curve", Use: UseDerived, Args: []ArgSpec{{Name: "curve", Kind: ArgString, Required: true}}}))
	must(reg.RegisterFunction(FuncSpec{Name: "sum", Use: UseCompose}))
	if reg.RegisterFunction(FuncSpec{Name: "sum", Use: UseCompose}) == nil || reg.RegisterFunction(FuncSpec{Name: "x"}) == nil {
		t.Error("a duplicate or a use-less function registered")
	}
	cases := map[string]struct{ step, want string }{
		"unknown arg":    {"{id: a, kind: derived, fn: pv_at_curve, args: {curve: c, curv: d}}", `no argument "curv"`},
		"missing arg":    {"{id: a, kind: derived, fn: pv_at_curve}", `needs argument "curve"`},
		"wrong arg kind": {"{id: a, kind: derived, fn: pv_at_curve, args: {curve: 3}}", "takes a string"},
		"wrong use":      {"{id: a, kind: compose, fn: pv_at_curve}", "derived function, not a compose one"},
	}
	for name, c := range cases {
		dir := t.TempDir()
		path := writePlan(t, dir, "regime: r\nsteps:\n  - "+c.step+"\n")
		if _, err := LoadWith(path, reg); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	path := writePlan(t, t.TempDir(), "regime: r\nsteps:\n  - {id: a, kind: derived, fn: pv_at_curve, args: {curve: setting.c}}\nsettings:\n  - {name: c, kind: text}\n")
	if _, err := LoadWith(path, reg); err != nil {
		t.Errorf("a setting reference as an argument: %v", err)
	}
}

func writePlan(t *testing.T, dir, body string) string {
	t.Helper()
	return writeFile(t, dir, "plan.yaml", body)
}

func writeFile(t *testing.T, dir, name, body string) string {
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

func TestLoadRefusals(t *testing.T) {
	cases := map[string]struct{ body, want string }{
		"unknown top key":            {"regime: r\nbogus: 1\nsteps:\n  - {id: a, kind: pack, template: t}\n", "bogus"},
		"unknown step key":           {"regime: r\nsteps:\n  - {id: a, kind: snapshot, source: inforce, bogus: 1}\n", `"bogus" is not a key of a snapshot step`},
		"key of another kind":        {"regime: r\nsteps:\n  - {id: a, kind: snapshot, source: inforce, fn: sum}\n", `"fn" is not a key of a snapshot step`},
		"unknown kind":               {"regime: r\nsteps:\n  - {id: a, kind: simulate}\n", "step kind 'simulate' is not one of"},
		"no regime":                  {"steps:\n  - {id: a, kind: snapshot, source: inforce}\n", "regime"},
		"no steps":                   {"regime: r\n", "steps"},
		"duplicate id":               {"regime: r\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n  - {id: a, kind: snapshot, source: market}\n", `duplicate id "a"`},
		"bad id":                     {"regime: r\nsteps:\n  - {id: A-b, kind: snapshot, source: inforce}\n", "step id"},
		"of unknown step":            {"regime: r\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n  - {id: b, kind: derived, fn: f, of: [a, zz]}\n", `names "zz", which is not a step`},
		"uses unknown":               {"regime: r\nsteps:\n  - {id: b, kind: derived, fn: f, uses: [zz]}\n", `names "zz"`},
		"cycle in of":                {"regime: r\nsteps:\n  - {id: a, kind: derived, fn: f, of: [b]}\n  - {id: b, kind: derived, fn: f, of: [c]}\n  - {id: c, kind: derived, fn: f, of: [a]}\n", "cycle in of/uses/when: a -> b -> c -> a"},
		"self cycle":                 {"regime: r\nsteps:\n  - {id: a, kind: derived, fn: f, of: [a]}\n", "cycle in of/uses/when: a -> a"},
		"cycle via when":             {"regime: r\nsteps:\n  - {id: a, kind: derived, fn: f, when: b}\n  - {id: b, kind: derived, fn: f, of: [a]}\n", "cycle"},
		"bad per":                    {"regime: r\nsteps:\n  - {id: a, kind: snapshot, source: inforce, per: cohort}\n", "per:"},
		"bad source":                 {"regime: r\nsteps:\n  - {id: a, kind: snapshot, source: nowhere}\n", "source"},
		"rolled needs run":           {"regime: r\nsteps:\n  - {id: a, kind: snapshot, source: rolled}\n", "from:"},
		"rolled from non-run":        {"regime: r\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n  - {id: b, kind: snapshot, source: rolled, from: a, month: 3}\n", "must be a run step"},
		"from on inforce":            {"regime: r\nsteps:\n  - {id: a, kind: snapshot, source: inforce, month: 3}\n", "belong to source: rolled"},
		"bad flavor":                 {"regime: r\nsteps:\n  - {id: a, kind: run, flavor: lucky}\n", "flavor"},
		"bad reinsurance":            {"regime: r\nsteps:\n  - {id: a, kind: run, reinsurance: ceded}\n", "reinsurance"},
		"solve no target":            {"regime: r\nsteps:\n  - {id: a, kind: run, solve: {statistic: {cte: 0.7}}}\n", "target"},
		"solve statistic":            {"regime: r\nsteps:\n  - {id: a, kind: run, solve: {target: t, statistic: {cte: 0.7, mean: 1}}}\n", "one statistic"},
		"solve statistic not listed": {"regime: r\nsteps:\n  - {id: a, kind: run, solve: {target: t, statistic: {median: 0.5}}}\n", `statistic "median" is not one of max, mean, cte, tail_average`},
		"derived rules missing":      {"regime: r\nsteps:\n  - {id: a, kind: derived, fn: f, rules: groups/nope.yaml}\n", `rules "groups/nope.yaml" does not exist`},
		"derived no fn":              {"regime: r\nsteps:\n  - {id: a, kind: derived}\n", "fn"},
		"bad level":                  {"regime: r\nsteps:\n  - {id: a, kind: compose, fn: f, level: galaxy}\n", "level"},
		"balances both":              {"regime: r\nsteps:\n  - {id: a, kind: balances, read: [x], write: [y]}\n", "one of them"},
		"balance kind not listed":    {"regime: r\nsteps:\n  - {id: a, kind: balances, write: [{name: x, kind: ratio}]}\n", "kind one of amount, rate, curve, count"},
		"balance write twice":        {"regime: r\nsteps:\n  - {id: a, kind: balances, write: [x, {name: x, kind: rate}]}\n", "write:"},
		"reserved step id":           {"regime: r\nsteps:\n  - {id: balances, kind: snapshot, source: inforce}\n", `step id "balances" is reserved`},
		"compose reads no step":      {"regime: r\nsteps:\n  - {id: a, kind: compose, fn: f, reads: [zz]}\n", `reads names "zz", which is not a step`},
		"compose by no step":         {"regime: r\nsteps:\n  - {id: a, kind: compose, fn: f, by: zz}\n", `by names "zz", which is not a step`},
		"balance write no step":      {"regime: r\nsteps:\n  - {id: a, kind: balances, write: [zz]}\n", `write names "zz", which is not a step`},
		"balances neither":           {"regime: r\nsteps:\n  - {id: a, kind: balances}\n", "one of them"},
		"opening on a write":         {"regime: r\nsteps:\n  - {id: a, kind: balances, write: [x], opening: {x: zero_if_absent}}\n", "for a balances read"},
		"opening not read":           {"regime: r\nsteps:\n  - {id: a, kind: balances, read: [x], opening: {y: zero_if_absent}}\n", "y is not a balance this step reads"},
		"opening bad choice":         {"regime: r\nsteps:\n  - {id: a, kind: balances, read: [x], opening: {x: carry}}\n", "zero_if_absent"},
		"pack no template":           {"regime: r\nsteps:\n  - {id: a, kind: pack}\n", "template"},
		"missing file":               {"regime: r\nsteps:\n  - {id: a, kind: compose, fn: f, matrix: tables/nope.csv}\n", "does not exist"},
		"missing pack file":          {"regime: r\nsteps:\n  - {id: a, kind: pack, template: packs/nope.yaml}\n", "does not exist"},
		"missing nested":             {"regime: r\nsteps:\n  - {id: a, kind: plan, plan: ../nope/plan.yaml}\n", "nested plan"},
		"bad output":                 {"regime: r\noutput: cube\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n", "output"},
		"newer version":              {"format_version: 2\nregime: r\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n", "format_version"},
		"remove without extends":     {"regime: r\nremove: [a]\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n", "remove"},
		"undeclared setting in args": {"regime: r\nsteps:\n  - {id: a, kind: derived, fn: f, args: {x: setting.zz}}\n", "setting.zz"},
		"undeclared setting in when": {"regime: r\nsteps:\n  - {id: a, kind: derived, fn: f, when: \"setting.zz == 1\"}\n", "setting.zz is not a declared"},
		"when value not in choice":   {"regime: r\nsettings:\n  - {name: z, kind: choice, values: [p, q]}\nsteps:\n  - {id: a, kind: derived, fn: f, when: \"setting.z == r\"}\n", "not one of setting.z"},
		"setting bad kind":           {"regime: r\nsettings:\n  - {name: z, kind: wobble}\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n", "kind"},
		"choice no values":           {"regime: r\nsettings:\n  - {name: z, kind: choice}\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n", "values"},
		"setting dup":                {"regime: r\nsettings:\n  - {name: z, kind: text}\n  - {name: z, kind: text}\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n", `duplicate name "z"`},
		"values_from missing":        {"regime: r\nsettings:\n  - {name: z, kind: choice, values_from: tables/none}\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n", "does not exist"},
		"movement dup":               {"regime: r\nmovements:\n  - {name: a, row: x}\n  - {name: a, row: y}\nsteps:\n  - {id: b, kind: snapshot, source: inforce}\n", "mapped twice"},
		"movement rows repeated":     {"regime: r\nmovements:\n  - {name: a, row: [x, x]}\nsteps:\n  - {id: b, kind: snapshot, source: inforce}\n", "each named once"},
		"movement row not a name":    {"regime: r\nmovements:\n  - {name: a, row: {x: 1}}\nsteps:\n  - {id: b, kind: snapshot, source: inforce}\n", "a list of rows"},
		"infinite number":            {"regime: r\nsteps:\n  - {id: a, kind: derived, fn: f, args: {x: .inf}}\n", "finite"},
		"bad ladder":                 {"regime: r\nladder: after\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n", `ladder "after": the only value is in_close`},
		"rung read of no step":       {"regime: r\nladder: in_close\nsteps:\n  - {id: a, kind: compose, fn: f, of: [zz@expected]}\n", `names "zz@expected", which is not a step`},
		"rung read of no rung":       {"regime: r\nladder: in_close\nsteps:\n  - {id: a, kind: derived, fn: f}\n  - {id: b, kind: compose, fn: f, of: [a@middle]}\n", `"middle" is not a rung of the analysis of change`},
		"rung read in when":          {"regime: r\nladder: in_close\nsteps:\n  - {id: a, kind: derived, fn: f}\n  - {id: b, kind: compose, fn: f, when: \"a@sideways\"}\n", `"sideways" is not a rung`},
		"rung reader on a rung":      {"regime: r\nladder: in_close\nsteps:\n  - {id: a, kind: derived, fn: f}\n  - {id: b, kind: compose, fn: f, of: [a@expected]}\n  - {id: c, kind: compose, fn: f, of: [b@economic]}\n", `step "c" reads "b@economic", but b reads the analysis of change itself`},
		"rung reader on a rung, via": {"regime: r\nladder: in_close\nsteps:\n  - {id: a, kind: derived, fn: f}\n  - {id: b, kind: compose, fn: f, of: [a@expected]}\n  - {id: d, kind: derived, fn: f, of: [b]}\n  - {id: c, kind: compose, fn: f, of: [d@economic]}\n", `but b reads the analysis of change itself`},
	}
	for name, c := range cases {
		dir := t.TempDir()
		path := writePlan(t, dir, c.body)
		if _, err := Load(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want it to say %q", name, err, c.want)
		}
	}
}

// A bad when names the file, the step and the column.
func TestBadWhenNamesPosition(t *testing.T) {
	path := writePlan(t, t.TempDir(), "regime: r\nsteps:\n  - {id: a, kind: snapshot, source: inforce}\n  - id: b\n    kind: derived\n    fn: f\n    when: \"a and (b or\"\n")
	_, err := Load(path)
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"plan.yaml:7", `step "b"`, "column 12"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%v: missing %q", err, want)
		}
	}
}

func TestNestedPlanCycle(t *testing.T) {
	dir := t.TempDir()
	a := writeFile(t, dir, "a/plan.yaml", "regime: a\nsteps:\n  - {id: n, kind: plan, plan: ../b/plan.yaml}\n")
	writeFile(t, dir, "b/plan.yaml", "regime: b\nsteps:\n  - {id: n, kind: plan, plan: ../a/plan.yaml}\n")
	_, err := Load(a)
	if err == nil || !strings.Contains(err.Error(), "nested plan cycle") {
		t.Fatalf("%v", err)
	}
	for _, want := range []string{"a/plan.yaml", "b/plan.yaml"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("chain lacks %q: %v", want, err)
		}
	}
	// A plan that nests itself.
	self := writeFile(t, dir, "s/plan.yaml", "regime: s\nsteps:\n  - {id: n, kind: plan, plan: plan.yaml}\n")
	if _, err := Load(self); err == nil || !strings.Contains(err.Error(), "nested plan cycle") {
		t.Fatalf("self: %v", err)
	}
}

func TestNestedOverrides(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "n/plan.yaml", "regime: n\nsettings:\n  - {name: m, kind: choice, values: [x, y]}\nsteps:\n  - {id: s, kind: snapshot, source: inforce}\n")
	for body, want := range map[string]string{
		"{id: p, kind: plan, plan: ../n/plan.yaml, overrides: {m: x}}":  "",
		"{id: p, kind: plan, plan: ../n/plan.yaml, overrides: {zz: x}}": `"zz" is not a setting`,
		"{id: p, kind: plan, plan: ../n/plan.yaml, overrides: {m: q}}":  "not one of x, y",
	} {
		path := writeFile(t, dir, "top/plan.yaml", "regime: t\nsteps:\n  - "+body+"\n")
		_, err := Load(path)
		if (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
}

func stepIDs(p *Plan) string {
	var ids []string
	for _, s := range p.Steps {
		ids = append(ids, s.ID)
	}
	return strings.Join(ids, ",")
}

// extends: a child step with the same id replaces the parent's, a new one
// is added after, remove: drops one; maps merge, a path in the base keeps
// meaning the file next to the base.
func TestExtends(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "base/tables/m.csv", "x\n")
	writeFile(t, dir, "base/packs/p.yaml", "x: 1\n")
	writeFile(t, dir, "base/plan.yaml", `regime: base
label: Base
capabilities: [cap_a]
settings:
  - {name: k, kind: text, label: base k}
  - {name: j, kind: text}
scope: {product: [term]}
steps:
  - {id: a, kind: snapshot, source: inforce}
  - {id: b, kind: derived, fn: f, of: [a], label: base b}
  - {id: c, kind: compose, fn: g, of: [b], matrix: tables/m.csv}
  - {id: d, kind: pack, template: packs/p.yaml}
output: waterfall
`)
	child := writeFile(t, dir, "child/plan.yaml", `regime: child
extends: ../base/plan.yaml
remove: [d]
settings:
  - {name: k, kind: text, label: child k}
  - {name: n, kind: text}
steps:
  - {id: b, kind: derived, fn: f2, of: [a], label: child b}
  - {id: e, kind: derived, fn: f, of: [c]}
output: matrix
`)
	p, err := Load(child)
	if err != nil {
		t.Fatal(err)
	}
	if got := stepIDs(p); got != "a,b,c,e" {
		t.Errorf("steps %s: replace in place, add after, remove", got)
	}
	b, _ := p.Step("b")
	if b.Label != "child b" || b.Derived.Fn != "f2" {
		t.Errorf("b not replaced: %+v", b)
	}
	c, _ := p.Step("c")
	if want := filepath.Join(dir, "base", "tables", "m.csv"); c.Compose.Matrix != want {
		t.Errorf("matrix %q", c.Compose.Matrix)
	}
	if p.Regime != "child" || p.Label != "Base" || p.Output != "matrix" || !slices.Equal(p.Capabilities, []string{"cap_a"}) {
		t.Errorf("merged top %+v", p)
	}
	if p.Extends != filepath.Join(dir, "base", "plan.yaml") {
		t.Errorf("extends %q", p.Extends)
	}
	var names []string
	for _, s := range p.Settings {
		names = append(names, s.Name+"="+s.Label)
	}
	if strings.Join(names, ",") != "k=child k,j=,n=" {
		t.Errorf("settings %v", names)
	}
	if fmt.Sprint(p.Scope["product"]) != "[term]" {
		t.Errorf("scope %v", p.Scope)
	}

	// Removing a step something still reads is the loader's of check.
	bad := writeFile(t, dir, "bad/plan.yaml", "regime: bad\nextends: ../base/plan.yaml\nremove: [a]\n")
	if _, err := Load(bad); err == nil || !strings.Contains(err.Error(), `names "a"`) {
		t.Errorf("remove a read step: %v", err)
	}
	// remove: of an id the base lacks.
	bad = writeFile(t, dir, "bad/plan.yaml", "regime: bad\nextends: ../base/plan.yaml\nremove: [zz]\n")
	if _, err := Load(bad); err == nil || !strings.Contains(err.Error(), `"zz" is not a step`) {
		t.Errorf("remove an absent step: %v", err)
	}
}

func TestExtendsCycle(t *testing.T) {
	dir := t.TempDir()
	a := writeFile(t, dir, "a.yaml", "regime: a\nextends: b.yaml\nsteps:\n  - {id: s, kind: snapshot, source: inforce}\n")
	writeFile(t, dir, "b.yaml", "regime: b\nextends: a.yaml\nsteps:\n  - {id: s, kind: snapshot, source: inforce}\n")
	if _, err := Load(a); err == nil || !strings.Contains(err.Error(), "extends cycle") {
		t.Errorf("%v", err)
	}
}

func TestSnapshotRolled(t *testing.T) {
	path := writePlan(t, t.TempDir(), "regime: r\nsteps:\n  - {id: base, kind: run}\n  - {id: roll, kind: snapshot, source: rolled, from: base, month: 3}\n  - {id: next, kind: run, assumptions: roll, of: [roll]}\n")
	p, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := p.Step("roll")
	if r.Snapshot.From != "base" || r.Snapshot.Month != "3" {
		t.Errorf("%+v", r.Snapshot)
	}
}

func TestRegistryNames(t *testing.T) {
	reg := NewRegistry()
	if reg.RegisterCapability("") == nil || reg.RegisterSolveTarget("") == nil {
		t.Error("an empty name registered")
	}
	_ = reg.RegisterCapability("b")
	_ = reg.RegisterCapability("a")
	if reg.RegisterCapability("a") == nil {
		t.Error("a duplicate capability registered")
	}
	if got := reg.Capabilities(); !slices.Equal(got, []string{"a", "b"}) || !reg.HasCapability("a") || reg.HasCapability("z") {
		t.Errorf("capabilities %v", got)
	}
}

// A balances read's opening: zero_if_absent by name.
func TestBalancesOpening(t *testing.T) {
	path := writePlan(t, t.TempDir(), "regime: r\nsteps:\n  - {id: a, kind: balances, read: [csm, tp], opening: {csm: zero_if_absent}}\n")
	p, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if b := p.Steps[0].Balances; b == nil || len(b.Opening) != 1 || b.Opening["csm"] != OpeningZeroIfAbsent {
		t.Errorf("balances %+v", p.Steps[0].Balances)
	}
}

// A movement maps a name to one row or to several (VB01_9a).
func TestMovementRows(t *testing.T) {
	path := writePlan(t, t.TempDir(), "regime: r\nmovements:\n  - {name: Expected, row: expected_movement}\n  - {name: Retrospective unlock, row: [experience_liability, non_economic]}\nsteps:\n  - {id: b, kind: snapshot, source: inforce}\n")
	p, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []Movement{{Name: "Expected", Rows: []string{"expected_movement"}}, {Name: "Retrospective unlock", Rows: []string{"experience_liability", "non_economic"}}}
	if !reflect.DeepEqual(p.Movements, want) {
		t.Errorf("movements %+v, want %+v", p.Movements, want)
	}
}

// A movement's curves: (CL1c) name settings of the plan's whose values are
// the market snapshot's curves, each once.
func TestMovementCurves(t *testing.T) {
	const head = "regime: r\nsettings:\n  - {name: rf, kind: text, values_from: market.curves}\n  - {name: rate, kind: rate}\nsteps:\n  - {id: b, kind: snapshot, source: inforce}\nmovements:\n"
	p, err := Load(writePlan(t, t.TempDir(), head+"  - {name: Risk-free rate update, row: economic_risk_free, curves: [setting.rf]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []Movement{{Name: "Risk-free rate update", Rows: []string{"economic_risk_free"}, Curves: []string{"rf"}}}; !reflect.DeepEqual(p.Movements, want) {
		t.Errorf("movements %+v, want %+v", p.Movements, want)
	}
	for curves, want := range map[string]string{
		"[rf]":                     `"rf" is not setting.<name>`,
		"[setting.none]":           `"setting.none" names no setting of the plan`,
		"[setting.rate]":           `"setting.rate" is not a setting naming a market curve`,
		"[setting.rf, setting.rf]": `"setting.rf" is named twice`,
	} {
		_, err := Load(writePlan(t, t.TempDir(), head+"  - {name: Risk-free rate update, row: economic_risk_free, curves: "+curves+"}\n"))
		if err == nil || !strings.Contains(err.Error(), `movement "Risk-free rate update": curves: `+want) {
			t.Errorf("%s: %v", curves, err)
		}
	}
}

// A registered setting (VB01_12d) needs a name, a kind other than choice
// and a default, once; every plan loaded with the registry takes it.
func TestRegisterSetting(t *testing.T) {
	reg := NewRegistry()
	for _, d := range []SettingDecl{{Name: "Bad", Kind: "rate", Default: 1}, {Name: "x", Kind: "choice", Default: "a"}, {Name: "x", Kind: "rate"}} {
		if reg.RegisterSetting(d) == nil {
			t.Errorf("%+v registered", d)
		}
	}
	if err := reg.RegisterSetting(SettingDecl{Name: "x", Kind: "rate", Default: 0.5}); err != nil {
		t.Fatal(err)
	}
	if reg.RegisterSetting(SettingDecl{Name: "x", Kind: "rate", Default: 0.5}) == nil {
		t.Error("a duplicate setting registered")
	}
	p, err := LoadWith(writePlan(t, t.TempDir(), "regime: r\nsteps:\n  - {id: base, kind: run}\n"), reg)
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := p.RegisteredSetting("x"); !ok || d.Default != 0.5 || len(p.Settings) != 0 {
		t.Errorf("registered %+v %v, own %v", d, ok, p.Settings)
	}
}

// write: [{name, kind}] (VB01_13b, Q84): kinds by name, amount when bare.
func TestBalanceWriteKinds(t *testing.T) {
	p, err := Load(writePlan(t, t.TempDir(), "regime: r\nsteps:\n  - {id: tp, kind: run}\n  - {id: a, kind: balances, of: [tp], write: [tp, {name: lir, kind: rate}, {name: n}]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	ba := p.Steps[1].Balances
	if !slices.Equal(ba.Write, []string{"tp", "lir", "n"}) || len(ba.Kinds) != 1 || ba.Kinds["lir"] != "rate" {
		t.Errorf("write %v kinds %v", ba.Write, ba.Kinds)
	}
}

// Rung reads load: a step names another (or itself) on a rung, read
// kind rung, the unmarked step its closing value; a rung reader may be read
// at the opening.
func TestRungReads(t *testing.T) {
	path := writePlan(t, t.TempDir(), "regime: r\nladder: in_close\nsteps:\n  - {id: a, kind: derived, fn: f}\n  - {id: b, kind: compose, fn: f, of: [b@opening, a@expected, a]}\n  - {id: c, kind: compose, fn: f, of: [b@opening], when: \"a@expected\"}\n")
	p, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if p.Ladder != LadderInClose {
		t.Errorf("ladder %q", p.Ladder)
	}
	b := p.Steps[1]
	if got := b.RungReads(); !slices.Equal(got, []string{"b@opening", "a@expected"}) {
		t.Errorf("rung reads %v", got)
	}
	for _, r := range b.Reads() {
		if strings.Contains(r.Ref, "@") != (r.Kind == ReadRung) {
			t.Errorf("read %+v", r)
		}
	}
	for _, ref := range []string{"a@expected", "b@opening"} {
		step, rung, ok := SplitRungRef(ref)
		if !ok || step == "" || !slices.Contains(RungReadNames, rung) {
			t.Errorf("%s: %q %q %v", ref, step, rung, ok)
		}
	}
	if got := p.Steps[2].RungReads(); !slices.Equal(got, []string{"b@opening", "a@expected"}) {
		t.Errorf("rung reads with a when %v", got)
	}
	if _, _, ok := SplitRungRef("a"); ok {
		t.Error("a plain step is a rung read")
	}
}
