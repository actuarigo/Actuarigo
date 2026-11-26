package compile

import (
	"context"
	"fmt"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// mapCache is a Cache in memory, filled from a run's portable outputs.
type mapCache map[store.Hash]*Result

func (m mapCache) Get(k store.Hash) (*Result, bool) { r, ok := m[k]; return r, ok }

func (m mapCache) put(rep *rungraph.Report) {
	for _, n := range rep.Nodes {
		if n.State != rungraph.Done || n.Key == "" {
			continue
		}
		if out, ok := rep.Output(n.ID); ok {
			if r, ok := out.(*Result); ok && Portable(r) {
				m[n.Key] = r
			}
		}
	}
}

// A node behind a closed dynamic gate is "not needed" with a cache as
// without one: never served from the cache or the LCF store (QA round 2).
func TestGatedNodesNotLookedUp(t *testing.T) {
	m := fixture(t) // the model's LCF store keeps the first run's lines
	reg := registry(t)
	dir := t.TempDir()
	write(t, dir, "rules.yaml", "units:\n  name: plans\n  key:\n    - map: {field: plan_code, values: {T10: ten}, default: other}\n")
	const steps = `format_version: 1
regime: g
steps:
  - {id: inforce, kind: snapshot, source: inforce, scope: {product: [term]}}
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: ok, kind: derived, fn: gate, of: [pv], args: {op: "<", than: 1.0e30}}
  - {id: alt, kind: run, scope: {product: [term]}, when: "not ok"}
  - {id: altpv, kind: derived, fn: pv_at_curve, of: [alt], args: {curve: flat}}
  - {id: res, kind: compose, fn: sum, of: [pv, altpv]}
  - {id: cats, kind: derived, fn: group, of: [inforce], args: {rules: rules.yaml}, scope: {product: [term]}, when: "%s"}
`
	in := Inputs{Curves: map[string][]float64{"flat": {0.03}}}
	exec := func(when string, cache Cache) *rungraph.Report {
		t.Helper()
		p := load(t, reg, write(t, dir, "plan.yaml", fmt.Sprintf(steps, when)))
		in.Cache = cache
		g, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
		if err != nil {
			t.Fatal(err)
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	value := func(rep *rungraph.Report, id string) float64 {
		t.Helper()
		out, ok := rep.Output(id)
		r, _ := out.(*Result)
		if !ok || r == nil || len(r.Scalars) != 1 {
			t.Fatalf("%s: %#v", id, out)
		}
		return r.Scalars[0].Value
	}
	state := func(rep *rungraph.Report, id string) rungraph.State {
		n, _ := rep.Node(id)
		return n.State
	}

	// Without a cache: the gate is open (ok true), alt not needed; cats,
	// gated on "ok", runs and fills the cache.
	cache := mapCache{}
	first := exec("ok", nil)
	if s := state(first, "g/alt"); s != rungraph.NotNeeded {
		t.Fatalf("alt without a cache: %s", s)
	}
	if s := state(first, "g/cats"); s != rungraph.Done {
		t.Fatalf("cats without a cache: %s", s)
	}
	cache.put(first)
	want := value(first, "g/res")

	// With the cache, the plan's gate on cats turned round: alt and cats
	// stay not needed, res is the run without a cache.
	rep := exec("not ok", cache)
	for _, id := range []string{"g/alt", "g/cats"} {
		if s := state(rep, id); s != rungraph.NotNeeded {
			t.Errorf("%s with a cache: %s, want not needed", id, s)
		}
	}
	if got := value(rep, "g/res"); got != want {
		t.Errorf("res with a cache %v, without %v", got, want)
	}
	// The ungated nodes are still served.
	if s := state(rep, "g/base"); s != rungraph.Cached {
		t.Errorf("base with a cache: %s", s)
	}
}
