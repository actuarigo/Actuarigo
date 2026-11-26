package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestSuccessfulNoScalarRequiresActualSuccessfulResult(t *testing.T) {
	g := &rungraph.Graph{}
	emptyDeficits := compile.StandaloneDeficits("empty", "basis", nil, nil, &compile.Result{})
	outputs := map[string]rungraph.Output{
		"empty_deficits": emptyDeficits,
		"base_sa":        &compile.Result{Lines: map[string][]*runner.LineValue{}},
		"zero":           &compile.Result{Scalars: []runner.Scalar{{Name: "zero", Level: runner.LevelBlock, Owner: "account", Value: 0}}},
		"unavailable":    &compile.Result{NotComputed: "not computed: missing curve"},
		"absent":         nil,
		"gate":           rungraph.Gate{Open: false, Reason: "not applicable"},
	}
	for id, output := range outputs {
		value := output
		if _, err := g.Add(rungraph.Node{ID: id, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return value, nil }}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := g.Add(rungraph.Node{ID: "not_needed", Deps: []string{"gate"}, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		t.Fatal("gated node ran")
		return nil, nil
	}}); err != nil {
		t.Fatal(err)
	}
	// A cached reader prunes its dependency; that pruning is never empty-success proof.
	key := store.Hash(strings.Repeat("b", 64))
	g.Lookup = func(k store.Hash) (rungraph.Output, bool) { return &compile.Result{}, k == key }
	if _, err := g.Add(rungraph.Node{ID: "pruned", Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		t.Fatal("pruned node ran")
		return nil, nil
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Add(rungraph.Node{ID: "cached_reader", Key: key, Deps: []string{"pruned"}, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		t.Fatal("cached reader ran")
		return nil, nil
	}}); err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := writeResults(dir, rep, "test"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"empty_deficits", "base_sa", "cached_reader"} {
		value, err := rungraph.ReadScalars(dir, id)
		if err != nil || !value.SuccessfulNoScalar {
			t.Fatal(id, value, err)
		}
	}
	for _, id := range []string{"zero", "unavailable", "pruned", "not_needed", "absent", "gate"} {
		value, err := rungraph.ReadScalars(dir, id)
		if err != nil || value.SuccessfulNoScalar {
			t.Fatal("status inferred without actual empty successful result", id, value, err)
		}
	}
}

func TestSuccessfulNoScalarSeparatesCurrentEmptyFromLegacyUnknown(t *testing.T) {
	view := &Inspection{Plans: []*plan.Plan{{Regime: "basis", Steps: []plan.Step{{ID: "empty", Kind: plan.KindCompose, Compose: &plan.ComposeStep{Fn: "standalone_deficits"}}}}}}
	node := NodeReadback{ID: "basis/empty/entity=entity", SuccessfulNoScalar: true}
	out := BuildResults(view, []NodeReadback{node}, nil)
	if len(out[0].Rows) != 0 || !out[0].Nodes[0].SuccessfulNoScalar || out[0].Nodes[0].NotComputed != "" {
		t.Fatal("healthy empty compose mislabeled", out)
	}
	node.SuccessfulNoScalar = false
	out = BuildResults(view, []NodeReadback{node}, nil)
	if len(out[0].Rows) != 1 || out[0].Rows[0].Value != nil || out[0].Rows[0].Reason == "" {
		t.Fatal("legacy unknown became a value", out)
	}
}

func TestSuccessfulNoScalarWarmSignVerify(t *testing.T) {
	model, setup := fixture(t, `format_version: 1
regime: t
steps:
  - {id: base_sa, kind: run}
  - {id: empty_deficits, kind: compose, per: entity, fn: standalone_deficits, level: entity, of: [base_sa]}
`)
	f := open(t, setup, model)
	p, err := f.New(model, "2026-01-31", "none")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := p.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := rungraph.ReadScalars(filepath.Join(p.Dir, ResultsFolder), "t/empty_deficits/entity=re_bm")
	if err != nil || !saved.SuccessfulNoScalar {
		t.Fatal("actual empty deficit output missing proof", saved, err)
	}
	results, err := p.ReadResults(ReadbackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, basis := range results {
		for _, row := range basis.Rows {
			if row.Step == "empty_deficits" {
				t.Fatal("healthy empty deficit acquired numerical row", row)
			}
		}
	}
	if err := p.Sign("test signer"); err != nil {
		t.Fatal(err)
	}
	verified, err := f.Verify(context.Background(), p.Date)
	if err != nil || len(verified.Differ) != 0 {
		t.Fatal("signed empty status failed warm reproduction", verified, err)
	}
}
