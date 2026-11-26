package compile

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// VB01_12c: unit rules reading a per-record run result (IFRS 17 table E,
// profitability at initial recognition).

// tableE is an IFRS 17 profitability grouping: portfolio (the line) ×
// annual cohort × profitability, from each record's PV of net cash flow at
// issue (policy_summary's pv_outgo_less_premiums): onerous above 0, no
// significant risk of becoming onerous at or below -50000, other between.
const tableE = `format_version: 1
units:
  name: ifrs17_group
  sticky: true
  key:
    - {line: name}
    - {issue_year: calendar}
    - {result: pv_outgo_less_premiums, from: base, edges: [-50000, 0], labels: [no_significant_risk, other, onerous]}
`

const tableEPlan = `format_version: 1
regime: ifrs17
steps:
  - {id: inforce, kind: snapshot, source: inforce, scope: {product: [term]}}
  - {id: base, kind: run, scope: {product: [term]}}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: groups, kind: derived, fn: group, of: [inforce], sticky: true, args: {rules: rules.yaml}, scope: {product: [term]}}
`

func unitsFixture(t *testing.T, name string) (*runner.Model, runner.Options) {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("../../testdata/reporting/units", name))
	if err != nil {
		t.Fatal(err)
	}
	o := fixtureOptions(t, p, false, "")
	m, err := runner.LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	return m, o
}

// handUnits are the units by hand: the term line projected seriatim with
// policy_summary.csv by the command-line runner, each record banded on its
// pv_outgo_less_premiums.
func handUnits(t *testing.T, o runner.Options) map[string]string {
	t.Helper()
	o.Out, o.Lines, o.Seriatim, o.PolicySummary = t.TempDir(), "term", true, true
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(o.Out, "term", "policy_summary.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	id, pv := slices.Index(rows[0], "id"), slices.Index(rows[0], "pv_outgo_less_premiums")
	out := map[string]string{}
	for _, r := range rows[1:] {
		x, err := strconv.ParseFloat(r[pv], 64)
		if err != nil {
			t.Fatal(err)
		}
		band := "no_significant_risk"
		switch {
		case x > 0:
			band = "onerous"
		case x > -50000:
			band = "other"
		}
		out[r[id]] = "term/2026/" + band
	}
	return out
}

func groupsOf(t *testing.T, rep *rungraph.Report, id string) map[string]projection.UnitRow {
	t.Helper()
	out, ok := rep.Output(id)
	r, _ := out.(*Result)
	if !ok || r == nil || r.NotComputed != "" {
		t.Fatalf("%s: %#v", id, out)
	}
	rows := map[string]projection.UnitRow{}
	for _, g := range r.Groups {
		rows[g.ID] = g
	}
	return rows
}

func runTableE(t *testing.T, m *runner.Model, in Inputs) (*rungraph.Graph, Requirements, *rungraph.Report) {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "rules.yaml", tableE)
	p := load(t, registry(t), write(t, dir, "plan.yaml", tableEPlan))
	in.Curves = map[string][]float64{"flat": {0.03}}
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

// TestResultPartUnits: a table-E rule set on new issues compiles with no
// requirement, its grouping node depends on the run step it reads, and
// each record's unit is the hand computation from policy_summary. In the
// next period (the carried groups.csv, 7a), carried records keep their unit
// though their result changed; new records are grouped on their result.
func TestResultPartUnits(t *testing.T) {
	m, o := unitsFixture(t, "term_new_issues.csv")
	g, req, rep := runTableE(t, m, Inputs{})
	if len(req.Missing)+len(req.Inputs) != 0 {
		t.Fatalf("requirements: %+v", req)
	}
	for _, n := range g.Nodes() {
		if n.ID == "ifrs17/groups" && !slices.Contains(n.Deps, "ifrs17/base") {
			t.Errorf("groups depends on %v, not on the run it reads", n.Deps)
		}
	}
	want := handUnits(t, o)
	got := groupsOf(t, rep, "ifrs17/groups")
	if len(got) != len(want) || len(want) != 6 {
		t.Fatalf("got %v, want %v", got, want)
	}
	bands := map[string]bool{}
	for id, u := range want {
		if got[id].Unit != u || got[id].Formed != "2026-01-31" || got[id].Basis != "result:base" {
			t.Errorf("%s: %+v, want %s", id, got[id], u)
		}
		bands[u] = true
	}
	if len(bands) != 3 {
		t.Errorf("the fixture covers bands %v, want all three", bands)
	}
	// Every record has a unit: no run requirement, and the hole computes.
	if rr := RunRequirements(rep); len(rr) != 0 {
		t.Errorf("run requirements %+v", rr)
	}
	if out, _ := rep.Output("ifrs17/groups/no_unit"); out == nil || out.(*Result).NotComputed != "" {
		t.Errorf("hole with every record grouped: %#v", out)
	}

	// The next period: groups.csv carried, N1 now profitable, N7 and N8 new.
	tab := projection.NewUnitTable()
	for _, r := range got {
		if err := tab.Put(r); err != nil {
			t.Fatal(err)
		}
	}
	var b strings.Builder
	if err := projection.WriteUnits(&b, tab); err != nil {
		t.Fatal(err)
	}
	carried := write(t, t.TempDir(), "groups.csv", b.String())
	m2, o2 := unitsFixture(t, "term_next_period.csv")
	_, req, rep = runTableE(t, m2, Inputs{Files: map[string][]string{GroupsRole: {carried}}})
	if len(req.Missing)+len(req.Inputs) != 0 {
		t.Fatalf("requirements: %+v", req)
	}
	now := handUnits(t, o2)
	if now["N1"] == want["N1"] {
		t.Fatalf("N1's result did not change band (%s): the fixture does not test stickiness", now["N1"])
	}
	next := groupsOf(t, rep, "ifrs17/groups")
	for id, u := range want {
		if next[id].Unit != u {
			t.Errorf("carried %s: %s, want its first unit %s", id, next[id].Unit, u)
		}
	}
	for _, id := range []string{"N7", "N8"} {
		if next[id].Unit != now[id] || next[id].Formed != "2026-01-31" {
			t.Errorf("new %s: %+v, want %s", id, next[id], now[id])
		}
	}
}

// TestResultPartRequirements: a result part that does not read a run step's
// per-record value is a compile requirement naming the part, and the
// grouping node is not computed.
func TestResultPartRequirements(t *testing.T) {
	m, _ := unitsFixture(t, "term_new_issues.csv")
	for name, c := range map[string]struct{ from, steps, want string }{
		"block scalar": {"pv", "", "{result: pv_outgo_less_premiums, from: pv} reads step pv (kind derived), which gives no per-record value (a block scalar)"},
		"no step":      {"nowhere", "", "{result: pv_outgo_less_premiums, from: nowhere} names no step of the plan"},
		"after":        {"late", "  - {id: late, kind: run, scope: {product: [term]}}\n", "{result: pv_outgo_less_premiums, from: late} reads step late, which the plan lists after grouping step groups: list it before"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "rules.yaml", strings.Replace(tableE, "from: base", "from: "+c.from, 1))
			p := load(t, registry(t), write(t, dir, "plan.yaml", tableEPlan+c.steps))
			g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}}})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, x := range req.Inputs {
				if strings.Contains(x.What, c.want) && strings.Contains(x.What, "unit rules ifrs17_group") {
					found = true
				}
			}
			if !found {
				t.Fatalf("no requirement %q in %+v", c.want, req.Inputs)
			}
			rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if out, _ := rep.Output("ifrs17/groups"); out == nil || out.(*Result).NotComputed == "" {
				t.Errorf("groups computed: %#v", out)
			}
		})
	}
}

// tableEPlanWith is tableEPlan with base's line replaced.
func tableEPlanWith(base string) string {
	return strings.Replace(tableEPlan, "  - {id: base, kind: run, scope: {product: [term]}}\n", base, 1)
}

// QA round 1: records a result-reading rule set leaves with no unit (here
// the T10 records, outside the T20 run the result is read from) are a run
// requirement naming the basis, rule set, line and count, reaching a
// period's requirements through RunRequirements; the steps per unit read
// them as a hole, so their total is not computed with the same sentence.
func TestResultPartNoUnitRequirement(t *testing.T) {
	m, _ := unitsFixture(t, "term_new_issues.csv")
	dir := t.TempDir()
	write(t, dir, "rules.yaml", tableE)
	p := load(t, registry(t), write(t, dir, "plan.yaml", tableEPlanWith("  - {id: base, kind: run, scope: {product: [term], plan_code: [T20]}}\n")+
		`  - {id: unitrun, kind: run, per: "unit:rules", scope: {product: [term]}}
  - {id: unitpv, kind: derived, per: "unit:rules", fn: pv_at_curve, of: [unitrun], args: {curve: flat}, scope: {product: [term]}}
  - {id: total, kind: compose, fn: sum, of: [unitpv], scope: {product: [term]}}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Missing)+len(req.Inputs) != 0 {
		t.Fatalf("compile requirements: %+v", req) // known only when it runs
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	const what = "4 records of term have no ifrs17_group unit (no run result, or a part with no value): not valued"
	// One requirement for the cause, naming the grouping node, its hole and
	// the hole's reader; nothing else not computed is listed (QA round 2).
	nodes := []string{"ifrs17/groups", "ifrs17/groups/no_unit", "ifrs17/total"}
	rr := RunRequirements(rep)
	if len(rr) != 1 || rr[0].Basis != "ifrs17" || rr[0].Count != 4 || rr[0].What != what+" ("+strings.Join(nodes, ", ")+")" || !slices.Equal(rr[0].Nodes, nodes) {
		t.Fatalf("run requirements %+v", rr)
	}
	if extra := RunNotComputed(rep, req); len(extra) != 0 {
		t.Errorf("listed twice: %+v", extra)
	}
	if got := groupsOf(t, rep, "ifrs17/groups"); len(got) != 2 || got["N4"].Unit == "" || got["N5"].Unit == "" {
		t.Errorf("grouped %v, want the T20 records N4 and N5", got)
	}
	out, _ := rep.Output("ifrs17/total")
	if r, _ := out.(*Result); r == nil || r.NotComputed != "not computed: "+what {
		t.Errorf("total %#v", out)
	}
	// The grouping result is not cached (its requirement would be lost).
	g0, _ := rep.Output("ifrs17/groups")
	if Portable(g0.(*Result)) {
		t.Error("a grouping result with records with no unit is portable")
	}
}

// QA round 1: the grouping node's key moves when only the result it reads
// changes (the run read gross: same records, same rules, same carried
// table), and carried records keep their first unit whatever the result.
func TestResultPartKeyFollowsResult(t *testing.T) {
	// The term line ceded, so its run before reinsurance differs from its
	// run after it (a line that cedes nothing has one run of both, OT2b).
	_, o := unitsFixture(t, "term_new_issues.csv")
	td, _ := filepath.Abs("../../testdata")
	raw, err := os.ReadFile(o.Projection)
	if err != nil {
		t.Fatal(err)
	}
	termBasis := "    assumptions: " + filepath.Join(td, "liability_assumptions_term.yaml") + "\n"
	if !strings.Contains(string(raw), termBasis) {
		t.Fatalf("no term line in %s", raw)
	}
	body := strings.Replace(string(raw), termBasis, termBasis+"    reinsurance: "+filepath.Join(td, "reinsurance_term_nb.yaml")+"\n", 1)
	if err := os.WriteFile(o.Projection, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := runner.LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	groupKey := func(g *rungraph.Graph) string {
		for _, n := range g.Nodes() {
			if n.ID == "ifrs17/groups" {
				return string(n.Key)
			}
		}
		t.Fatal("no grouping node")
		return ""
	}
	compileOn := func(planBody string, in Inputs) (*rungraph.Graph, *rungraph.Report) {
		t.Helper()
		dir := t.TempDir()
		write(t, dir, "rules.yaml", tableE)
		p := load(t, registry(t), write(t, dir, "plan.yaml", planBody))
		in.Curves = map[string][]float64{"flat": {0.03}}
		g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
		if err != nil || len(req.Missing)+len(req.Inputs) != 0 {
			t.Fatalf("%v %+v", err, req)
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return g, rep
	}
	gross := tableEPlanWith("  - {id: base, kind: run, reinsurance: gross, scope: {product: [term]}}\n")
	gNet, rep := compileOn(tableEPlan, Inputs{})
	gGross, _ := compileOn(gross, Inputs{})
	if groupKey(gNet) == groupKey(gGross) {
		t.Error("the grouping key did not move with the result it reads")
	}
	gAgain, _ := compileOn(tableEPlan, Inputs{})
	if groupKey(gNet) != groupKey(gAgain) {
		t.Error("the grouping key is not deterministic")
	}
	// Carried: every record's first unit is one the result would not give.
	tab := projection.NewUnitTable()
	for _, r := range groupsOf(t, rep, "ifrs17/groups") {
		r.Unit, r.Formed = "term/2026/first", "2025-12-31"
		if err := tab.Put(r); err != nil {
			t.Fatal(err)
		}
	}
	var b strings.Builder
	if err := projection.WriteUnits(&b, tab); err != nil {
		t.Fatal(err)
	}
	carried := write(t, t.TempDir(), "groups.csv", b.String())
	_, rep = compileOn(gross, Inputs{Files: map[string][]string{GroupsRole: {carried}}})
	got := groupsOf(t, rep, "ifrs17/groups")
	if len(got) != 6 {
		t.Fatalf("rows %v", got)
	}
	for id, r := range got {
		if r.Unit != "term/2026/first" || r.Formed != "2025-12-31" {
			t.Errorf("carried %s: %+v, want its first unit", id, r)
		}
	}
}

// OT2d (VB01_12c's question): a result part reading a run step over
// several scenarios (market.shocks: three) names the one it reads; with
// none it is a requirement naming the part and the step's scenarios, not
// the first scenario's value, and so is a scenario the step does not run.
// A part naming a scenario of the step compiles with no requirement, and
// the grouping node's key follows the scenario it names.
func TestResultPartScenario(t *testing.T) {
	m := setsModel(t, "", 0)
	const steps = `format_version: 1
regime: s
steps:
  - {id: market, kind: snapshot, source: market, curves: [rf]}
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: base, kind: run, scenarios: market.shocks}
  - {id: groups, kind: derived, fn: group, of: [inforce], args: {rules: rules.yaml}}
`
	compile := func(part string) (*rungraph.Graph, Requirements) {
		t.Helper()
		dir := t.TempDir()
		write(t, dir, "rules.yaml", "format_version: 1\nunits:\n  name: g\n  key:\n    - {line: name}\n    - "+part+"\n")
		p := load(t, registry(t), write(t, dir, "plan.yaml", steps))
		g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, setsInputs(t))
		if err != nil {
			t.Fatal(err)
		}
		return g, req
	}
	has := func(req Requirements, want string) bool {
		for _, x := range req.Inputs {
			if strings.Contains(x.What, "unit rules g: the result part ") && strings.Contains(x.What, want) {
				return true
			}
		}
		return false
	}
	for part, want := range map[string]string{
		"{result: pv_outgo_less_premiums, from: base}":              "reads step base, which runs 3 scenarios (1, 2, 3): name the one to read with scenario:",
		"{result: pv_outgo_less_premiums, from: base, scenario: 7}": "names scenario 7, which step base does not run (it runs 1, 2, 3)",
	} {
		if _, req := compile(part); !has(req, want) {
			t.Errorf("%s: no requirement %q in %+v", part, want, req.Inputs)
		}
	}
	keys := map[int]string{}
	for _, k := range []int{2, 3} {
		g, req := compile("{result: pv_outgo_less_premiums, from: base, scenario: " + strconv.Itoa(k) + "}")
		if !req.Empty() {
			t.Fatalf("scenario %d: requirements %v", k, req.Sentences())
		}
		n, ok := nodeByID(g, "s/groups")
		if !ok || n.Key == "" {
			t.Fatalf("scenario %d: grouping node %+v", k, n)
		}
		keys[k] = string(n.Key)
	}
	if keys[2] == keys[3] {
		t.Error("the grouping node's key does not follow the scenario its part names")
	}
}
