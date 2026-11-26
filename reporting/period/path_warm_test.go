package period

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
)

func TestAnnualPathsSurviveWarmCacheAndVerify(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	defer runner.StoreAnyBuild(was)
	model, setup := fixture(t, testPlan+"  - {id: rm, kind: derived, fn: cost_of_capital, of: [total], args: {rate: 0.06, capital: 1000, curve: market.flat_test}}\n")
	folder := open(t, setup, model)
	p, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	cold, err := p.Run(context.Background())
	if err != nil || len(cold.Open) > 0 || len(cold.Failed) > 0 {
		t.Fatalf("cold: %+v %v", cold, err)
	}
	before := map[string]string{}
	for _, node := range []string{"t/pv", "t/total", "t/rm"} {
		body, err := os.ReadFile(filepath.Join(p.Dir, ResultsFolder, rungraph.FileName(node), "path.csv"))
		if err != nil {
			t.Fatal(err)
		}
		before[node] = string(body)
	}
	projected := runner.EngineRuns()
	warm, err := p.Run(context.Background())
	if err != nil || len(warm.Open) > 0 || len(warm.Failed) > 0 {
		t.Fatalf("warm: %+v %v", warm, err)
	}
	if runner.EngineRuns() != projected {
		t.Fatal("warm portable-path restoration reprojected a liability line")
	}
	if node, _ := warm.Report.Node("t/rm"); node.State != rungraph.Cached {
		t.Fatalf("regression requires cached CoC reader, got %s", node.State)
	}
	if node, _ := warm.Report.Node("t/total"); node.State == rungraph.Pruned {
		t.Fatal("unkeyed complete BEL path was pruned below its cached reader")
	}
	for node, body := range before {
		got, err := os.ReadFile(filepath.Join(p.Dir, ResultsFolder, rungraph.FileName(node), "path.csv"))
		if err != nil || string(got) != body {
			t.Fatalf("warm %s path changed/disappeared: %v", node, err)
		}
	}
	if err := p.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	verified, err := folder.Verify(context.Background(), "2026-01-31")
	if err != nil || len(verified.Differ) > 0 {
		t.Fatalf("warm sign/cold verify: %+v %v", verified, err)
	}
}

func TestScalarOnlyCompositionStillPrunesUnderCachedReader(t *testing.T) {
	model, setup := fixture(t, `format_version: 1
regime: t
settings:
  - {name: factor, kind: number, per: entity}
steps:
  - {id: amount, kind: derived, fn: scale, args: {by: 10}}
  - {id: total, kind: compose, fn: sum, level: entity, of: [amount]}
  - {id: cached, kind: derived, per: entity, fn: scale, of: [total], args: {by: setting.factor}}
`)
	write(t, setup.File, readText(t, setup.File)+"settings:\n  factor: 2\n")
	var err error
	setup, err = reporting.LoadSetup(setup.File, setup.Name)
	if err != nil {
		t.Fatal(err)
	}
	folder := open(t, setup, model)
	p, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	warm, err := p.Run(context.Background())
	if err != nil || len(warm.Open) > 0 || len(warm.Failed) > 0 {
		t.Fatalf("%+v %v", warm, err)
	}
	if n, _ := warm.Report.Node("t/cached/entity=re_bm"); n.State != rungraph.Cached {
		t.Fatalf("scalar reader not cached: %s", n.State)
	}
	if n, _ := warm.Report.Node("t/total"); n.State != rungraph.Pruned {
		t.Fatalf("scalar-only sum unexpectedly kept: %s", n.State)
	}
	if err := p.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	verified, err := folder.Verify(context.Background(), "2026-01-31")
	if err != nil || len(verified.Differ) > 0 {
		t.Fatalf("scalar pruning contract changed: %+v %v", verified, err)
	}
}
