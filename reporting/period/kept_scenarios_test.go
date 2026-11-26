package period

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// US3a §2.1 (P6): a solve's kept scenario scalars are columns of its node's
// scenario tier, after the solve's own two; without kept scalars the table
// is as before; a subgrouped block's own node (no solve of its own) gets a
// table of its kept values alone.
func TestKeptScenarioColumns(t *testing.T) {
	sol := &runner.SolveOutcome{SetResult: assets.SetResult{PerScenario: []float64{10, 30}, Binding: assets.Binding{Scenario: 1}}, Scenarios: []int{4, 9}}
	plain := solveScenarios(&compile.Result{Solve: sol})
	if !slices.Equal(plain.Columns, []string{"required_starting_assets", "binding"}) || len(plain.Rows) != 2 || !slices.Equal(plain.Rows[1].Values, []float64{30, 1}) {
		t.Fatalf("without kept scalars %+v", plain)
	}
	kept := []runner.Scalar{
		{Name: "vm20.sr.scenario_reserve", Scenario: 4, Value: 10}, {Name: "vm20.sr.scenario_reserve_unfloored", Scenario: 4, Value: 8},
		{Name: "vm20.sr.scenario_reserve", Scenario: 9, Value: 30}, {Name: "vm20.sr.scenario_reserve_unfloored", Scenario: 9, Value: 30},
	}
	table := solveScenarios(&compile.Result{Solve: sol, ScenarioScalars: kept})
	if !slices.Equal(table.Columns, []string{"required_starting_assets", "binding", "scenario_reserve", "scenario_reserve_unfloored"}) {
		t.Fatalf("columns %v", table.Columns)
	}
	if table.Rows[0].Scenario != 4 || !slices.Equal(table.Rows[0].Values, []float64{10, 0, 10, 8}) || !slices.Equal(table.Rows[1].Values, []float64{30, 1, 30, 30}) {
		t.Errorf("rows %+v", table.Rows)
	}
	own := solveScenarios(&compile.Result{ScenarioScalars: kept})
	if !slices.Equal(own.Columns, []string{"scenario_reserve", "scenario_reserve_unfloored"}) || len(own.Rows) != 2 || own.Rows[1].Scenario != 9 || !slices.Equal(own.Rows[0].Values, []float64{10, 8}) {
		t.Errorf("own node's table %+v", own)
	}
	if solveScenarios(&compile.Result{}) != nil {
		t.Error("a node with no solve and nothing kept has a table")
	}
}
