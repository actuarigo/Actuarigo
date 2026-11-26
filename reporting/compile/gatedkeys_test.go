package compile

import (
	"context"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// memBalances is a BalancesRuntime in memory: a read keyed on its names
// only (as the period's is on the opening and the names, not the step)
// gives 1 per name; a write does nothing.
type memBalances struct{}

func (memBalances) Read(r BalancesRead) (store.Hash, RunFunc, string) {
	names := slices.Clone(r.Names)
	return hashText(append([]string{"read"}, names...)...), func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		out := &Result{}
		for _, n := range names {
			out.Scalars = append(out.Scalars, runner.Scalar{Name: n, Value: 1})
		}
		return out, nil
	}, ""
}

func (memBalances) Write(BalancesWrite) RunFunc {
	return func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return &Result{}, nil }
}

// Every keyed node kind behind a closed dynamic gate, with the gated step
// first and an ungated twin after it (the same key without the gate): a
// balances read, a grouping node and a snapshot. Neither is the other's
// alias; the gated one is not needed and the ungated one runs, so no
// needed value is lost to the gated one's gate and no gated node runs on
// the ungated one's account.
func TestGatedKeyedNodes(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	dir := t.TempDir()
	write(t, dir, "rules.yaml", "units:\n  name: plans\n  key:\n    - map: {field: plan_code, values: {T10: ten}, default: other}\n")
	p := load(t, reg, write(t, dir, "plan.yaml", `format_version: 1
regime: g
steps:
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: ok, kind: derived, fn: gate, of: [pv], args: {op: "<", than: 1.0e30}}
  - {id: inf_g, kind: snapshot, source: inforce, scope: {product: [term]}, when: "not ok"}
  - {id: inf_u, kind: snapshot, source: inforce, scope: {product: [term]}}
  - {id: cats_g, kind: derived, fn: group, of: [inf_u], args: {rules: rules.yaml}, scope: {product: [term]}, when: "not ok"}
  - {id: cats_u, kind: derived, fn: group, of: [inf_u], args: {rules: rules.yaml}, scope: {product: [term]}}
  - {id: open_g, kind: balances, read: [tp], when: "not ok"}
  - {id: open_u, kind: balances, read: [tp]}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {0.03}}, Balances: memBalances{}})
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
	for _, kind := range []string{"inf", "cats", "open"} {
		gid, uid := "g/"+kind+"_g", "g/"+kind+"_u"
		for _, id := range []string{gid, uid} {
			if a, ok := g.Aliases()[id]; ok {
				t.Errorf("%s is an alias of %s", id, a)
			}
		}
		gn, ok1 := nodeByID(g, gid)
		un, ok2 := nodeByID(g, uid)
		if !ok1 || !ok2 || gn.Key == "" || un.Key == "" || gn.Key == un.Key || !slices.Contains(gn.Deps, gid+"/gate") {
			t.Errorf("%s: gated %+v, ungated %+v", kind, gn, un)
			continue
		}
		if n, _ := rep.Node(gid); n.State != rungraph.NotNeeded {
			t.Errorf("%s: %s %q, want not needed", gid, n.State, n.Error)
		}
		if n, _ := rep.Node(uid); n.State != rungraph.Done {
			t.Errorf("%s: %s %q, want done", uid, n.State, n.Error)
		}
	}
	// Ungated keys are as before: the snapshot's key is its input hashes.
	un, _ := nodeByID(g, "g/inf_u")
	out, _ := rep.Output("g/inf_u")
	if r := out.(*Result); r.Snapshot != un.Key {
		t.Errorf("the ungated snapshot's key %s, its result %s", un.Key, r.Snapshot)
	}
}
