package compile

import (
	"context"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"path/filepath"
	"testing"
)

func TestStandaloneDeficitUsesCompleteRequirementAndActualAssets(t *testing.T) {
	// The plan has already composed BEL100+LapC20. RM30 is excluded.
	// Pooled BEL500 cannot cover the standalone account's shortfall.
	r := &Result{Scalars: []runner.Scalar{{Owner: "standalone", Value: 120}, {Owner: "pooled", Value: 500}}}
	got := StandaloneDeficits("deficit", "ebs", []string{"standalone"}, map[string]float64{"standalone": 110}, r)
	if got.NotComputed != "" || len(got.Scalars) != 1 || got.Scalars[0].Owner != "standalone" || got.Scalars[0].Value != 10 {
		t.Fatalf("BEL100+LapC20-held110 must be10: %+v", got)
	}
	got = StandaloneDeficits("deficit", "ebs", []string{"standalone"}, map[string]float64{"standalone": 130}, r)
	if len(got.Scalars) != 1 || got.Scalars[0].Value != 0 {
		t.Fatalf("covered account deficit: %+v", got)
	}
	got = StandaloneDeficits("deficit", "ebs", []string{"standalone"}, nil, r)
	if got.NotComputed == "" || len(got.Scalars) != 0 {
		t.Fatalf("missing actual assets became zero: %+v", got)
	}
}

func TestStandaloneDeficitNodesDoNotAliasEqualHeldAssets(t *testing.T) {
	root, err := filepath.Abs("../../testdata/reporting/ebs")
	if err != nil {
		t.Fatal(err)
	}
	model, err := runner.LoadModel(runner.Options{Projection: filepath.Join(root, "projection.yaml"), Financials: filepath.Join(root, "financials.yaml"), Reserves: "none", Nonforfeiture: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: deficits
steps:
  - {id: requirement, kind: balances, per: block, read: [requirement]}
  - {id: higher, kind: derived, per: block, fn: scale, of: [requirement], args: {by: 2}}
  - {id: first, kind: compose, per: entity, level: entity, fn: standalone_deficits, of: [requirement]}
  - {id: second, kind: compose, per: entity, level: entity, fn: standalone_deficits, of: [higher]}
`))
	// The requirement against the fixture's held 240,000,000 (its deal_7
	// holdings, scaled 1,000 times for PF3).
	graph, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, model, Inputs{Balances: driverBalances{path: []float64{300_000_000, 0}}})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	rep, err := graph.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]float64{"deficits/first/entity=reinsurer_a": 60_000_000, "deficits/second/entity=reinsurer_a": 360_000_000} {
		out, ok := rep.Output(id)
		if !ok {
			t.Fatalf("missing distinct node %s", id)
		}
		result := out.(*Result)
		if result.NotComputed != "" || len(result.Scalars) != 1 || result.Scalars[0].Value != want {
			t.Fatalf("same-held different requirement %s: %+v want%g", id, result, want)
		}
	}
}
