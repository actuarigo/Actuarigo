package aoc

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// EF1c §7: a change of the scenarios' source between two closes lands on
// the economic and market row, as a curve change does. January names a
// scenario file of three level scenarios; April names none, so its nine
// are built from its risk-free curve. Every rung up to the economic one
// still runs January's file as given (the expected rung's rolled curves
// file keeps it, never rolled); the economic rung is the first on the nine.
func TestEBSScenarioFileSourceChange(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	defer runner.StoreAnyBuild(was)
	f, model, dir := ebsChain(t, false)
	market := filepath.Join(dir, "reporting/market.yaml")
	curves := ebsRead(t, market)
	write(t, filepath.Join(dir, "reporting/scenarios/three.csv"), "scenario,time,1y,10y,30y\n1,0,0.03,0.04,0.045\n2,0,0.02,0.03,0.035\n3,0,0.04,0.05,0.055\n")
	write(t, filepath.Join(dir, "reporting/scenarios/three.yaml"), "name: three\nfile: {path: three.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 1y, column: 1y}\n  - {tenor: 10y, column: 10y}\n  - {tenor: 30y, column: 30y}\n")
	write(t, market, curves+"shock_sets:\n  bma_sba: {file: scenarios/three.yaml}\n")
	ctx := context.Background()
	jan, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if first, err := jan.Run(ctx); err != nil || len(first.Open) > 0 || len(first.Failed) > 0 {
		t.Fatalf("January %+v %v", first, err)
	}
	if err := jan.Sign("scenario file"); err != nil {
		t.Fatal(err)
	}
	write(t, market, curves)
	apr, err := f.New(model, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	run, err := apr.Run(ctx)
	if err != nil || len(run.Failed) > 0 {
		t.Fatalf("April %+v %v", run, err)
	}
	const sba = "ebs/bel_sba/block=deal_7"
	value := map[string]float64{}
	for _, row := range []string{Expected, NonEconomic, Economic} {
		r := ebsResult(t, run.Report, "aoc/ebs/"+row+"/"+sba)
		if r.NotComputed != "" || len(r.Scalars) == 0 {
			t.Fatalf("the %s rung: %+v", row, r)
		}
		value[row] = r.Scalars[0].Value
		given := len(r.ScenarioNames) == 3 && strings.HasSuffix(r.ScenarioNames[0], " of three.csv")
		built := len(r.ScenarioNames) == 9 && r.ScenarioNames[0] == "(a) base"
		if row == Economic && !built || row != Economic && !given {
			t.Errorf("the %s rung's scenarios: %q", row, r.ScenarioNames)
		}
	}
	closing := ebsResult(t, run.Report, sba)
	if len(closing.ScenarioNames) != 9 || closing.Scalars[0].Value != value[Economic] {
		t.Errorf("closing %.17g on %d scenarios; the economic rung %.17g", closing.Scalars[0].Value, len(closing.ScenarioNames), value[Economic])
	}
	if value[NonEconomic] == value[Economic] {
		t.Errorf("the change of source moved nothing on the economic row: %.17g", value[Economic])
	}
	t.Logf("deal_7's SBA BEL: expected %.17g, before the economic row %.17g, after %.17g", value[Expected], value[NonEconomic], value[Economic])
}
