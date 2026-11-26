package compile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

func TestRolledBMASBAShockSet(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
steps:
  - {id: market, kind: snapshot, source: market, shocks: bma_sba}
  - {id: bma, kind: run, scenarios: market.shocks}
`))
	src := write(t, t.TempDir(), "market.yaml", `format_version: 1
valuation_date: 2026-01-31
curves:
  - {name: rf, values: {1y: 0.03, 5y: 0.035, 10y: 0.04}}
shock_sets:
  bma_sba: {curve: rf, deterministic: bma_sba}
`)
	snap, err := scenarios.LoadSnapshot(src)
	if err != nil {
		t.Fatal(err)
	}
	body, err := scenarios.RolledSnapshot(snap, 3, time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "rolled.yaml")
	if err := os.WriteFile(dst, body, 0o644); err != nil {
		t.Fatal(err)
	}
	in := Inputs{Files: map[string][]string{"market": {dst}}, ScenarioSets: t.TempDir()}
	_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
	if err != nil || !req.Empty() {
		t.Fatalf("rolled BMA: %v %v", err, req.Sentences())
	}
	if rows := scenarioRows(t, setFile(t, in.ScenarioSets, "market_shocks", ".csv")); len(rows) != 9 {
		t.Fatalf("%d rolled SBA scenarios", len(rows))
	}
}
