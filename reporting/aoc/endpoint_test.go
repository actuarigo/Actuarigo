package aoc

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// stressPlan is blockPlan with a stress fan-out (a term expense stress)
// and a PV of it: a component valued at the period's ends only.
var stressPlan = strings.Replace(blockPlan, "  - {id: total,", "  - {id: stresses, kind: run, per: stress, stresses: [up]}\n  - {id: spv, kind: derived, per: block, fn: pv_at_curve, of: [stresses], args: {curve: market.flat_test}}\n  - {id: total,", 1)

var stressFiles = map[string]string{
	"regimes/t/stresses/up.yaml":      "format_version: 2\nsensitivities:\n  - name: up\n    lines:\n      term: ../overlays/term_up.yaml\n",
	"regimes/t/overlays/term_up.yaml": "format_version: 2\nextends: ../../../term.yaml\n" + termExpenses("90.00", "0.025"),
}

// stressNodes counts the nodes of the stress fan-out (and its PV) a rung
// has of its own.
func stressNodes(rep *rungraph.Report, rung string) int {
	n := 0
	for _, x := range rep.Nodes {
		if strings.HasPrefix(x.ID, "aoc/t/"+rung+"/") && (strings.Contains(x.ID, "overlay=") || strings.Contains(x.ID, "/stresses") || strings.Contains(x.ID, "/spv")) {
			n++
		}
	}
	return n
}

// With aoc_full_components off, the stress steps are left out of every rung
// but opening and closing (the cost report says so) and the movements are
// those of a ladder that computed them on every rung; on, they are there.
func TestEndpointComponentsLeftOut(t *testing.T) {
	c := newChainFiles(t, stressPlan, "", stressFiles)
	base, rungs, rep := c.ladder(t)
	for _, r := range rungs[1 : len(rungs)-1] {
		if strings.Join(r.Omitted, ",") != "spv,stresses" {
			t.Errorf("%s omits %v", r.Rung.Name, r.Omitted)
		}
		if n := stressNodes(rep, r.Rung.Name); n != 0 {
			t.Errorf("%s has %d stress nodes", r.Rung.Name, n)
		}
	}
	if n := len(rungs[0].Omitted) + len(rungs[len(rungs)-1].Omitted); n != 0 {
		t.Errorf("opening or closing omit %d steps", n)
	}
	costs, err := Costs(rungs, rep)
	if err != nil {
		t.Fatal(err)
	}
	if text := CostText(costs); !strings.Contains(text, "expected: ") || !strings.Contains(text, "2 steps valued at the period's ends only not computed (spv, stresses)") {
		t.Errorf("cost text %s", text)
	}
	l, err := base.Ladder("t")
	if err != nil {
		t.Fatal(err)
	}
	m, err := BuildMovements(base, l, rungs, rep)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Defects) != 0 {
		t.Fatalf("defects %+v", m.Defects)
	}
	if !strings.Contains(string(m.Bytes()), ",spv,other_endpoint,") {
		t.Fatalf("no endpoint component:\n%s", m.Bytes())
	}

	// The full ladder: the stress steps on every rung.
	full := newChainFiles(t, stressPlan, "settings:\n  aoc_full_components: true\n", stressFiles)
	fbase, frungs, frep := full.ladder(t)
	for _, r := range frungs[1 : len(frungs)-1] {
		if len(r.Omitted) != 0 {
			t.Errorf("full: %s omits %v", r.Rung.Name, r.Omitted)
		}
	}
	if n := stressNodes(frep, NonEconomic); n == 0 {
		t.Error("full: no stress node at non_economic")
	}
	// The same ladder's movements read as endpoint components (the
	// setting off at the table): the rows of the ladder that left them out.
	fbase.val.setup.Settings["t"][SettingFullComponents] = false
	fl, err := fbase.Ladder("t")
	if err != nil {
		t.Fatal(err)
	}
	fm, err := BuildMovements(fbase, fl, frungs, frep)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fm.Bytes(), m.Bytes()) {
		t.Errorf("movements differ:\n%s\nfull ladder:\n%s", m.Bytes(), fm.Bytes())
	}
}

// gatedPlan is stressPlan with a gate over the stress PV and a step gated
// on it: the gate's ref is a read, so the gated step is valued at the ends
// only too.
var gatedPlan = strings.Replace(stressPlan, "  - {id: total,", "  - {id: huge, kind: derived, fn: gate, of: [spv], args: {op: \"<\", than: 1.0e30}}\n  - {id: extra, kind: derived, per: block, fn: pv_at_curve, of: [base], args: {curve: market.flat_test}, when: \"huge\"}\n  - {id: total,", 1)

// A step gated on a gate over a component valued at the ends is left out
// of the intermediate rungs with it (no gate node there, never a gate
// taken as true), and the movements are the full ladder's read as
// endpoints.
func TestEndpointGateLeftOut(t *testing.T) {
	c := newChainFiles(t, gatedPlan, "", stressFiles)
	base, rungs, rep := c.ladder(t)
	for _, r := range rungs[1 : len(rungs)-1] {
		if got := strings.Join(r.Omitted, ","); got != "extra,huge,spv,stresses" {
			t.Errorf("%s omits %s", r.Rung.Name, got)
		}
		if !r.Requirements.Empty() {
			t.Errorf("%s: requirements %v", r.Rung.Name, r.Requirements.Sentences())
		}
	}
	for _, n := range rep.Nodes {
		for _, id := range append([]string{n.ID}, n.Aliases...) {
			if strings.HasPrefix(id, "aoc/") && (strings.Contains(id, "/extra") || strings.Contains(id, "/huge")) {
				t.Errorf("rung node %s", id)
			}
		}
	}
	if _, ok := rep.Output("t/extra/gate"); !ok {
		t.Error("the base has no gate node for extra")
	}
	l, err := base.Ladder("t")
	if err != nil {
		t.Fatal(err)
	}
	m, err := BuildMovements(base, l, rungs, rep)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Defects) != 0 {
		t.Fatalf("defects %+v", m.Defects)
	}
	if !strings.Contains(string(m.Bytes()), ",extra,other_endpoint,") {
		t.Fatalf("extra is not valued at the ends:\n%s", m.Bytes())
	}
	full := newChainFiles(t, gatedPlan, "settings:\n  aoc_full_components: true\n", stressFiles)
	fbase, frungs, frep := full.ladder(t)
	if _, ok := frep.Output(frungs[3].ID("t/extra/gate")); !ok {
		t.Errorf("full: no gate at %s", frungs[3].Rung.Name)
	}
	fbase.val.setup.Settings["t"][SettingFullComponents] = false
	fl, err := fbase.Ladder("t")
	if err != nil {
		t.Fatal(err)
	}
	fm, err := BuildMovements(fbase, fl, frungs, frep)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fm.Bytes(), m.Bytes()) {
		t.Errorf("movements differ:\n%s\nfull ladder:\n%s", m.Bytes(), fm.Bytes())
	}
}

// A read of a nested plan's step reads its result (the compiler's refStep):
// a step reading a nested plan whose result reads a stress fan-out is left
// out, as is one reading the stress step by id.part; the nested plan step
// itself stays while it has a step valued on every rung.
func TestEndpointNestedPlanReads(t *testing.T) {
	inner := &plan.Plan{Steps: []plan.Step{
		{ID: "base", Kind: plan.KindRun},
		{ID: "stresses", Kind: plan.KindRun, Per: "stress"},
		{ID: "spv", Kind: plan.KindDerived, Of: []string{"stresses"}, Derived: &plan.DerivedStep{Fn: "pv_at_curve"}},
	}}
	p := &plan.Plan{Steps: []plan.Step{
		{ID: "n", Kind: plan.KindPlan, Nested: &plan.NestedStep{Loaded: inner}},
		{ID: "of_n", Kind: plan.KindDerived, Of: []string{"n"}, Derived: &plan.DerivedStep{Fn: "scale"}},
		{ID: "of_part", Kind: plan.KindDerived, Of: []string{"n.stresses"}, Derived: &plan.DerivedStep{Fn: "scale"}},
		{ID: "of_base", Kind: plan.KindDerived, Of: []string{"n.base"}, Derived: &plan.DerivedStep{Fn: "scale"}},
	}}
	var got []string
	for id := range endpointSteps(p, Expected, false) {
		got = append(got, id)
	}
	slices.Sort(got)
	if strings.Join(got, ",") != "n.spv,n.stresses,of_n,of_part" {
		t.Errorf("left out %v", got)
	}
	// The rung's plan: the nested plan without its stress steps.
	q := withoutSteps(p, endpointSteps(p, Expected, false), "")
	if len(q.Steps) != 2 || q.Steps[0].ID != "n" || len(q.Steps[0].Nested.Loaded.Steps) != 1 || len(p.Steps[0].Nested.Loaded.Steps) != 3 {
		t.Errorf("rung plan %+v", q.Steps)
	}
}

// A selector's take inputs are actual dependencies, including endpoint-only stresses.
func TestEndpointSelectorTake(t *testing.T) {
	p := &plan.Plan{Steps: []plan.Step{
		{ID: "base", Kind: plan.KindDerived, Derived: &plan.DerivedStep{Fn: "scale", Args: map[string]any{"by": 1}}},
		{ID: "stress", Kind: plan.KindRun, Per: "stress", Run: &plan.RunStep{}},
		{ID: "selector", Kind: plan.KindDerived, Of: []string{"base"}, Derived: &plan.DerivedStep{Fn: "select_max", Args: map[string]any{"take": []any{"stress"}}}},
	}}
	dropped := endpointSteps(p, Expected, false)
	if !dropped["stress"] || !dropped["selector"] || dropped["base"] {
		t.Fatalf("endpoint closure: %v", dropped)
	}
}
