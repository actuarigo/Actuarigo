package period

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestAOCViewsUseActualLevelsAndMovements(t *testing.T) {
	p, err := plan.Load(filepath.Join("../..", "regimes/ebs/plan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// SYNTHETIC STORED EVIDENCE: totals and movements intentionally differ from
	// a sum or subtraction. Presentation must retain the engine's numbers.
	value := func(v float64) *float64 { return &v }
	opening := LadderRung{Row: "opening", Name: "Opening", Levels: []LadderLevel{{Step: "tp_entity", Component: "tp_entity", Entity: "company", Node: "ebs/tp_entity/entity=company", Value: value(100)}}}
	closing := LadderRung{Row: "closing", Name: "Closing", Levels: []LadderLevel{
		{Step: "bel_entity", Component: "bel_entity", Entity: "company", Value: value(80)},
		{Step: "lapc_entity", Component: "lapc_entity", Entity: "company", Value: nil, EndpointOnly: true},
		{Step: "rm_entity", Component: "rm_entity", Entity: "company", Value: value(0)},
		{Step: "tp_entity", Component: "tp_entity", Entity: "company", Value: value(123), Residual: value(0.001)},
	}}
	economic := closing
	economic.Row = "economic"
	economic.Name = "Economic change"
	graph := &DisplayGraph{Ladders: []LadderReadback{{Basis: p.Regime, Label: p.Label, Rungs: []LadderRung{opening, economic, closing}}}}
	records := []map[string]string{
		{"basis": "ebs", "entity": "company", "component": "tp_entity", "row": "opening", "name": "Opening", "value": "100"},
		{"basis": "ebs", "entity": "company", "component": "tp_entity", "row": "economic", "name": "Economic", "value": "5"},
		{"basis": "ebs", "entity": "company", "component": "tp_entity", "row": "closing", "name": "Closing", "value": "123"},
	}
	views, err := AOCViews([]*plan.Plan{p}, graph, records)
	if err != nil {
		t.Fatal(err)
	}
	basis := views[0].(map[string]any)
	rows := basis["rows"].([]any)
	total := rows[1].(map[string]any)["totals"].([]any)[0].(map[string]any)
	if total["value"] != 123.0 || total["movement"] != 5.0 || *total["residual"].(*float64) != 0.001 {
		t.Fatalf("invented arithmetic: %v", total)
	}
	groups := basis["groups"].([]any)
	if len(groups) != 1 {
		t.Fatal(groups)
	}
	componentRows := groups[0].(map[string]any)["rows"].([]any)
	if componentRows[2].(map[string]any)["residual"] != 0.001 {
		t.Fatal(componentRows)
	}
	levels := LadderLevelRows(p, closing)
	if levels[1].(map[string]any)["value"] != nil || levels[2].(map[string]any)["value"] != 0.0 {
		t.Fatal("missing became zero", levels)
	}
}

func TestAOCLanesRetainSharedAliasesAndRuntimeObservations(t *testing.T) {
	g := &DisplayGraph{Nodes: []DisplayGraphNode{{ID: "shared/actual"}, {ID: "ebs/base"}, {ID: "aoc/ebs/economic/ebs/value"}}, Aliases: map[string]string{"aoc/ebs/experience_asset/lcf/general": "shared/actual"}}
	ids := LadderNodeIDs(g, "ebs", "experience_asset", "aoc/ebs/experience_asset/")
	if len(ids) != 1 || ids[0] != "shared/actual" {
		t.Fatal(ids)
	}
	if got := LadderNodeIDs(g, "ebs", "opening", ""); len(got) != 0 {
		t.Fatal("invented opening execution", got)
	}

}

func TestAOCRoleReadbacksUseActualHashes(t *testing.T) {
	opening := LadderRung{Row: "opening", Inputs: []LadderInput{{File: "holdings.csv", Hash: "prior", Roles: []string{"holdings"}}, {File: "assumptions.yaml", Hash: "same", Roles: []string{"assumptions"}}}}
	closing := LadderRung{Row: "closing", Inputs: []LadderInput{{File: "holdings.csv", Hash: "current", Roles: []string{"holdings"}}, {File: "assumptions.yaml", Hash: "same", Roles: []string{"assumptions"}}}}
	rung := closing
	rung.Row = "experience_asset"
	rung.ChangedRoles = []string{"holdings"}
	rung.SelectedRoles = []string{"holdings"}
	rows := AOCRoleReadbacks(LadderReadback{Rungs: []LadderRung{opening, closing}}, rung, []string{"Assets", "Assumptions"})
	assets := rows[0].(map[string]any)
	assumptions := rows[1].(map[string]any)
	if assets["summary"] != "current" || assets["changed"] != true || assets["selected"] != true || assumptions["summary"] != "unchanged" || assumptions["changed"] != false {
		t.Fatal(rows)
	}
	actual := assets["inputs"].([]any)[0].(map[string]any)
	if actual["hash"] != closing.Inputs[0].Hash || actual["file"] != "holdings.csv" {
		t.Fatal(actual)
	}
}

func TestAOCPlannedLanesPrecedeCompletedMovements(t *testing.T) {
	// Planned execution evidence is already available while the first job is
	// running. No completed component levels or movements exist yet.
	graph := &DisplayGraph{Complete: false, Nodes: []DisplayGraphNode{{ID: "shared/actual", State: "waiting"}}, Aliases: map[string]string{"aoc/fixture/economic/fixture/value": "shared/actual"}, Ladders: []LadderReadback{{Basis: "fixture", Label: "Fixture", Rungs: []LadderRung{{Row: "economic", Name: "Market change", Prefix: "aoc/fixture/economic/"}}}}}
	lanes := AOCLanes(graph)
	row := lanes[0].(map[string]any)["rows"].([]any)[0].(map[string]any)
	ids := row["node_ids"].([]string)
	if row["name"] != "Market change" || len(ids) != 1 || ids[0] != "shared/actual" {
		t.Fatal(lanes)
	}
}

func TestAOCRepeatedLabelsKeepDistinctQuantities(t *testing.T) {
	components := []any{
		map[string]any{"label": "Same label", "readback": LadderLevel{Step: "first", Component: "first", Node: "fixture/first"}},
		map[string]any{"label": "Same label", "readback": LadderLevel{Step: "second", Component: "second", Node: "fixture/second"}},
	}
	columns := AOCComponentColumns(components)
	if len(columns) != 2 || columns[0] == columns[1] || components[0].(map[string]any)["column"] == components[1].(map[string]any)["column"] {
		t.Fatal(columns, components)
	}
}

func TestAOCNamedOnlyInputsRetainProvenance(t *testing.T) {
	rung := LadderRung{Row: "economic", Inputs: []LadderInput{{File: "curves/spot.csv", Hash: "actual-curve-blob", Roles: []string{"named"}}}}
	roles := AOCRoleReadbacks(LadderReadback{Rungs: []LadderRung{rung}}, rung, []string{AOCRoleLabel("named")})
	inputs := roles[0].(map[string]any)["inputs"].([]any)
	if len(inputs) != 1 || inputs[0].(map[string]any)["file"] != "curves/spot.csv" || inputs[0].(map[string]any)["hash"] != rung.Inputs[0].Hash {
		t.Fatal(roles)
	}
}

func TestAOCBindingDisplayUsesBaseSolveOnce(t *testing.T) {
	p := &plan.Plan{Regime: "fixture", Steps: []plan.Step{{ID: "base", Per: "block"}, {ID: "stress", Per: "stress"}}}
	baseBinding, stressBinding, priorBinding := 5, 2, 3
	rung := LadderRung{Row: "economic", Levels: []LadderLevel{
		{Node: "fixture/base/block=b", Step: "base", Component: "base", Entity: "company", Block: "b", Binding: &baseBinding},
		{Node: "fixture/base/block=b", Step: "base", Component: "base#1", Entity: "company", Block: "b", Binding: &baseBinding},
		{Node: "fixture/stress.up/block=b", Step: "stress.up", Component: "stress.up", Entity: "company", Block: "b", Binding: &stressBinding},
	}}
	prior := LadderRung{Row: "opening", Levels: []LadderLevel{{Node: "fixture/base/block=b", Step: "base", Component: "base", Entity: "company", Block: "b", Binding: &priorBinding}}}
	graph := &DisplayGraph{Ladders: []LadderReadback{{Basis: "fixture", Rungs: []LadderRung{prior, rung}}}}
	view, err := AOCViews([]*plan.Plan{p}, graph, []map[string]string{{"basis": "fixture", "entity": "company", "block": "b", "component": "base", "row": "economic", "note": "binding scenario changed from 7 to 8; deliberately misleading diagnostic"}})
	if err != nil {
		t.Fatal(err)
	}
	bindings := view[0].(map[string]any)["rows"].([]any)[1].(map[string]any)["bindings"].([]any)
	if len(bindings) != 1 || bindings[0].(map[string]any)["text"] != "3 → 5" || bindings[0].(map[string]any)["entity"] != "company" {
		t.Fatal(bindings)
	}
}

func TestAOCClosingInactiveIsNeitherMissingNorComputedZero(t *testing.T) {
	p, err := plan.Load(filepath.Join("../..", "regimes/ebs/plan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	value := func(v float64) *float64 { return &v }
	closing := LadderRung{Row: "closing", Levels: []LadderLevel{
		{Step: "bel", Component: "bel", Entity: "company", Block: "general", Value: value(80)},
		{Step: "rm", Component: "rm", Entity: "company", Block: "general", Value: value(0)},
		{Step: "tp", Component: "tp", Entity: "company", Block: "general", Value: value(80)},
	}}
	graph := &DisplayGraph{Ladders: []LadderReadback{{Basis: "ebs", Rungs: []LadderRung{closing}}}}
	records := []map[string]string{{"basis": "ebs", "entity": "company", "block": "general", "component": "tp", "row": "closing", "value": "80"}}
	read := func() map[string]any {
		t.Helper()
		views, err := AOCViews([]*plan.Plan{p}, graph, records)
		if err != nil {
			t.Fatal(err)
		}
		return views[0].(map[string]any)["groups"].([]any)[0].(map[string]any)
	}
	missing := read()
	if len(missing["not_applicable"].([]any)) != 0 || len(missing["components"].([]string)) != 3 {
		t.Fatal("missing became an inactive gate", missing)
	}
	graph.Inactive = []compile.InactiveStep{{Basis: "ebs", Step: "lapc", Member: "block=general", Node: "ebs/lapc/block=general", Reason: "proven false fixture gate"}}
	inactive := read()
	if len(inactive["not_applicable"].([]any)) != 1 || len(inactive["components"].([]string)) != 4 {
		t.Fatal(inactive)
	}
	for _, row := range inactive["rows"].([]any) {
		for key, value := range row.(map[string]any)["values"].(map[string]any) {
			if strings.Contains(key, "N/A") && value != nil {
				t.Fatal("invented inactive scalar", row)
			}
		}
	}
	graph.Ladders[0].Rungs[0].Levels = append(closing.Levels, LadderLevel{Step: "lapc", Component: "lapc", Entity: "company", Block: "general", Value: value(0)})
	records = append(records, map[string]string{"basis": "ebs", "entity": "company", "block": "general", "component": "lapc", "row": "closing", "value": "0"})
	computed := read()
	if len(computed["not_applicable"].([]any)) != 0 || computed["rows"].([]any)[0].(map[string]any)["values"].(map[string]any)["lapc"] != 0.0 {
		t.Fatal("actual computed zero was replaced", computed)
	}
}

func TestAOCMovementValueRejectsNonFinite(t *testing.T) {
	for _, value := range []string{"NaN", "+Inf", "-Infinity", "1e400"} {
		if _, err := MovementValue(map[string]string{"value": value}); err == nil {
			t.Fatalf("accepted nonfinite movement %s", value)
		}
	}
	if value, err := MovementValue(map[string]string{"value": "0"}); err != nil || value != 0.0 {
		t.Fatal(value, err)
	}
}

func TestAOCMovementOrderUsesExecutedRungs(t *testing.T) {
	ladder := LadderReadback{Basis: "fixture", Rungs: []LadderRung{{Row: "opening"}, {Row: "economic"}, {Row: "non_economic"}, {Row: "closing"}}}
	records := []map[string]string{{"basis": "fixture", "row": "closing"}, {"basis": "fixture", "row": "unwind"}, {"basis": "fixture", "row": "other_endpoint"}}
	order := AOCMovementOrder(ladder, records)
	for i, row := range []string{"opening", "economic", "non_economic", "unwind", "other_endpoint", "closing"} {
		if order[row] != i {
			t.Fatal(order)
		}
	}
}
