package aoc

import (
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"testing"
)

func TestStandaloneDeficitUsesMixedRequirementAndActualRungAssets(t *testing.T) {
	scalar := func(name string) runner.Scalar {
		return runner.Scalar{Name: name, Level: runner.LevelBlock, Owner: "account"}
	}
	bel := &component{step: "bel", scal: scalar("bel"), own: owner{block: "account", entity: "entity"}, vals: []float64{100, 120, 80, 80}, has: []bool{true, true, true, true}}
	lapc := &component{step: "lapc", scal: scalar("lapc"), own: bel.own, end: true, vals: []float64{20, 0, 0, 30}, has: []bool{true, false, false, true}}
	requirement := &component{step: "requirement", scal: scalar("requirement"), own: bel.own, end: true, sum: true, vals: []float64{120, 0, 0, 110}, has: []bool{true, false, false, true}, prov: make([][]string, 4)}
	requirement.scal.Provenance = []string{bel.scal.ID(), lapc.scal.ID()}
	deficit := &component{step: "deficits", scal: scalar("deficits"), own: bel.own, end: true, vals: []float64{10, 0, 0, 0}, has: []bool{true, false, false, true}}
	lv := &ladderValues{basis: "basis", rungs: []string{Opening, Expected, Economic, Closing}, comps: []*component{bel, lapc, requirement, deficit}}
	rungs := []RungGraph{{}, {held: map[string]float64{"account": 100}}, {held: map[string]float64{"account": 125}}, {}}
	for i := range rungs {
		rungs[i].Rung.Name = lv.rungs[i]
	}
	steps := map[string]*plan.Step{"deficits": {ID: "deficits", Of: []string{"requirement"}, Compose: &plan.ComposeStep{Fn: "standalone_deficits"}}}
	lv.resolveEndpointSums()
	lv.resolveStandaloneDeficits(steps, rungs)
	if !deficit.has[1] || deficit.vals[1] != 40 || !deficit.has[2] || deficit.vals[2] != 0 || deficit.end || !deficit.carriedEndpoint {
		t.Fatalf("wrong rung deficit: %+v", deficit)
	}
	if lapc.has[1] || lapc.has[2] {
		t.Fatal("invented intermediate LapC valuation")
	}
}
