package compile

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A gated step's line projections wait on its gate (PF1c). The gates here
// read a number that no projection gives (scale by:), so a gate never
// waits on the projections it turns off: "shut" is true, "open" false.
const gatedLCFSteps = `  - {id: one, kind: derived, fn: scale, args: {by: 1}}
  - {id: shut, kind: derived, fn: gate, of: [one], args: {op: "<", than: 2}}
  - {id: open, kind: derived, fn: gate, of: [one], args: {op: ">", than: 2}}
`

// gatedLCFRun compiles and runs plan steps over the fixture, and returns
// the report and the line projections' nodes (one per key).
func gatedLCFRun(t *testing.T, steps string) (*rungraph.Report, Requirements, []rungraph.NodeReport) {
	t.Helper()
	m := fixture(t)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: g\nsettings:\n  - {name: method, kind: choice, values: [a, b]}\nsteps:\n"+gatedLCFSteps+steps))
	g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"g": {"method": "a"}}}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var lcf []rungraph.NodeReport
	for _, n := range rep.Nodes {
		if strings.HasPrefix(n.ID, "lcf/") {
			lcf = append(lcf, n)
		}
	}
	if len(lcf) == 0 {
		t.Fatal("no line projection in the graph")
	}
	return rep, req, lcf
}

// Every step reading the projections is turned off: none is projected, each
// not needed with the gate's reason.
func TestGatedLCFClosed(t *testing.T) {
	_, _, lcf := gatedLCFRun(t, `  - {id: a, kind: run, when: "not shut"}
`)
	for _, n := range lcf {
		if n.State != rungraph.NotNeeded || n.Error != "gate: shut is true" || !n.Start.IsZero() {
			t.Errorf("%s: %s %q", n.ID, n.State, n.Error)
		}
	}
}

// A line read by a gated step and by a step with no gate, on the same
// scenario: one node, projected, whatever the gate says.
func TestGatedLCFWithUngatedReader(t *testing.T) {
	rep, _, lcf := gatedLCFRun(t, `  - {id: a, kind: run, when: "not shut"}
  - {id: b, kind: run}
`)
	for _, n := range lcf {
		if n.State != rungraph.Done || n.Start.IsZero() {
			t.Errorf("%s: %s %q, want projected", n.ID, n.State, n.Error)
		}
	}
	if n := state(t, rep, "g/a"); n.State != rungraph.NotNeeded {
		t.Errorf("a: %s", n.State)
	}
	if n := state(t, rep, "g/b"); n.State != rungraph.Done {
		t.Errorf("b: %s", n.State)
	}
}

// A line read by two gated steps, one open and one closed: one node,
// projected once.
func TestGatedLCFOneReaderOpen(t *testing.T) {
	rep, _, lcf := gatedLCFRun(t, `  - {id: a, kind: run, when: "not shut"}
  - {id: b, kind: run, when: "not open"}
`)
	for _, n := range lcf {
		if n.State != rungraph.Done || n.Start.IsZero() {
			t.Errorf("%s: %s %q, want projected", n.ID, n.State, n.Error)
		}
	}
	if n := state(t, rep, "g/a"); n.State != rungraph.NotNeeded {
		t.Errorf("a: %s", n.State)
	}
	if n := state(t, rep, "g/b"); n.State != rungraph.Done {
		t.Errorf("b: %s", n.State)
	}
}

// A gate that cannot decide (it reads a step a false static when turned
// off): its step's projections are not run and carry the gate's "not
// computed", and the run's not-computed requirements list them with the
// step, under the gate's reason.
func TestGatedLCFUndecided(t *testing.T) {
	rep, req, lcf := gatedLCFRun(t, `  - {id: off, kind: derived, fn: gate, of: [one], args: {op: "<", than: 2}, when: "setting.method == b"}
  - {id: a, kind: run, when: "not off"}
`)
	const why = "not computed: the gate not off: off is not computed, so the step is not run"
	for _, n := range lcf {
		out, _ := rep.Output(n.ID)
		r, _ := out.(*Result)
		if n.State != rungraph.Done || !n.Start.IsZero() || r == nil || r.NotComputed != why {
			t.Errorf("%s: %s %q, output %#v", n.ID, n.State, n.Error, out)
		}
	}
	var listed []string
	for _, in := range RunNotComputed(rep, req) {
		if in.What == why {
			listed = in.Nodes
		}
	}
	if !slices.Contains(listed, "g/a") || !slices.Contains(listed, lcf[0].ID) {
		t.Errorf("not computed %v", listed)
	}
}

func state(t *testing.T, rep *rungraph.Report, id string) rungraph.NodeReport {
	t.Helper()
	n, ok := rep.Node(id)
	if !ok {
		t.Fatalf("no node %s", id)
	}
	return n
}
