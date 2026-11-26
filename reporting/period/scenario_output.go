package period

import (
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A package declares its vetting status in its plan header. The GUI and
// outputs consume that declaration without identifying a regulatory basis.
func planNotices(plans []*plan.Plan) []string {
	var out []string
	for _, p := range plans {
		if unvetted, note := p.Notice(); unvetted && note != "" {
			out = append(out, note)
		}
	}
	return out
}

func solveScenarios(r *compile.Result) *rungraph.ScenarioTable {
	var table *rungraph.ScenarioTable
	if r.Solve != nil && len(r.Solve.PerScenario) > 0 {
		table = &rungraph.ScenarioTable{Named: len(r.ScenarioNames) > 0, Columns: []string{"required_starting_assets", "binding"}}
		for i, value := range r.Solve.PerScenario {
			scenario := i + 1
			if i < len(r.Solve.Scenarios) {
				scenario = r.Solve.Scenarios[i]
			}
			row := rungraph.ScenarioRow{Scenario: scenario, Values: []float64{value, 0}}
			if i == r.Solve.Binding.Scenario {
				row.Values[1] = 1
			}
			if i < len(r.ScenarioNames) {
				row.Name = r.ScenarioNames[i]
			}
			table.Rows = append(table.Rows, row)
		}
	}
	return keptColumns(table, r)
}

// keptColumns adds a solve's kept scenario scalars (keep: scenarios, US3a
// P6) to its scenario table as columns, one per kept value in the order
// first seen (scenario_reserve, scenario_reserve_unfloored, gpvad,
// binding_month), each row its scenario's; a node with kept scalars and
// no table of its own (a subgrouped block's own node) gets a table of
// them alone. Without kept scalars the table is as it was.
func keptColumns(table *rungraph.ScenarioTable, r *compile.Result) *rungraph.ScenarioTable {
	if len(r.ScenarioScalars) == 0 {
		return table
	}
	var cols []string
	values := map[int]map[string]float64{}
	var order []int
	for _, s := range r.ScenarioScalars {
		col := s.Name[strings.LastIndex(s.Name, ".")+1:] // the solve's name, then the kept value's
		if !slices.Contains(cols, col) {
			cols = append(cols, col)
		}
		if values[s.Scenario] == nil {
			values[s.Scenario] = map[string]float64{}
			order = append(order, s.Scenario)
		}
		values[s.Scenario][col] = s.Value
	}
	if table == nil {
		table = &rungraph.ScenarioTable{}
		for _, sc := range order {
			table.Rows = append(table.Rows, rungraph.ScenarioRow{Scenario: sc})
		}
	}
	table.Columns = append(table.Columns, cols...)
	for i := range table.Rows {
		row := &table.Rows[i]
		for _, col := range cols {
			row.Values = append(row.Values, values[row.Scenario][col])
		}
	}
	return table
}
