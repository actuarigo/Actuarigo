package period

// The old period page's presentation read-backs, tested here since its GUI
// wrappers went with the page (CL1b, P11).

import (
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestPeriodScenarioDisplayUsesWrittenBinding(t *testing.T) {
	// Binding is an engine result, deliberately different from this column's
	// largest value. Presentation must never redo the engine's selection.
	node := map[string]any{"scenarios": map[string]any{"columns": []string{"value", "binding"}, "note": "synthetic", "rows": []any{
		map[string]any{"scenario": 1, "name": "First", "values": []float64{10, 0}},
		map[string]any{"scenario": 2, "name": "Second", "values": []float64{5, 1}},
	}}}
	v := ScenarioDisplay(node)
	rows := v["rows"].([]any)
	if v["summary"] != "synthetic" || rows[0].(map[string]any)["binding"] != false || rows[1].(map[string]any)["binding"] != true || rows[1].(map[string]any)["name"] != "Second" {
		t.Fatal(v)
	}
}

func TestPeriodDeclarationPrefersExactThenLongest(t *testing.T) {
	p := &plan.Plan{Regime: "fixture", Steps: []plan.Step{{ID: "bel", Label: "short", Nested: &plan.NestedStep{Loaded: &plan.Plan{Steps: []plan.Step{{ID: "entity", Label: "exact"}}}}}}}
	if got := Declaration([]*plan.Plan{p}, "fixture/bel.entity/block=one"); got == nil || got.Label != "exact" {
		t.Fatalf("exact declaration lost: %v", got)
	}
	if got := Declaration([]*plan.Plan{p}, "fixture/bel.entity.expanded/block=one"); got == nil || got.Label != "exact" {
		t.Fatalf("longest expansion lost: %v", got)
	}
}

func TestPeriodInactiveComponentIsNotAZero(t *testing.T) {
	p := &plan.Plan{Regime: "fixture", Steps: []plan.Step{{ID: "bel", Label: "BEL"}, {ID: "cost"}, {ID: "cost_entity", Label: "Lapse cost", Compose: &plan.ComposeStep{Fn: "sum", Level: "entity"}, Of: []string{"cost"}}, {ID: "tp", Compose: &plan.ComposeStep{Fn: "sum", Level: "block"}, Of: []string{"bel", "cost"}}}}
	group := map[string]any{"member": "general", "level": "block", "components": []any{map[string]any{"step": "bel", "label": "BEL", "value": 10.0}}}
	closed := compile.InactiveStep{Basis: "fixture", Step: "cost", Member: "block=general", Node: "fixture/cost/block=general", Reason: "proven false gate"}
	groups := InactiveWaterfall(p, []any{group}, []compile.InactiveStep{closed})
	rows := groups[0].(map[string]any)["components"].([]any)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	row := rows[1].(map[string]any)
	if row["value"] != nil || row["computed"] != false || row["note"] != closed.Reason || row["label"] != "Lapse cost" {
		t.Fatal(row)
	}
	group["components"] = rows[:1]
	if got := InactiveWaterfall(p, []any{group}, nil)[0].(map[string]any)["components"].([]any); len(got) != 1 {
		t.Fatalf("unresolved component invented a value: %v", got)
	}
}

func TestPeriodInactiveLeafPreservesComputedEmptyAggregate(t *testing.T) {
	p := &plan.Plan{Regime: "fixture", Steps: []plan.Step{{ID: "bel"}, {ID: "cost"}, {ID: "tp", Compose: &plan.ComposeStep{Fn: "sum", Level: "block"}, Of: []string{"bel", "cost"}}}}
	// The generic engine's all-gated sum is explicitly zero with a note
	// (TestWhenPerMember). Preserve that actual aggregate, while its absent
	// false-gated block leaf is a nil, uncomputed presentation row.
	entity := map[string]any{"level": "entity", "member": "company", "components": []any{map[string]any{"step": "cost_entity", "computed": true, "value": 0.0}}}
	block := map[string]any{"level": "block", "member": "general", "components": []any{}}
	closed := compile.InactiveStep{Basis: "fixture", Step: "cost", Member: "block=general", Node: "fixture/cost/block=general", Reason: "proven false"}
	groups := InactiveWaterfall(p, []any{entity, block}, []compile.InactiveStep{closed})
	aggregate := groups[0].(map[string]any)["components"].([]any)[0].(map[string]any)
	leaf := groups[1].(map[string]any)["components"].([]any)[0].(map[string]any)
	if aggregate["value"] != 0.0 || aggregate["computed"] != true || leaf["value"] != nil || leaf["computed"] != false {
		t.Fatalf("aggregate %v leaf %v", aggregate, leaf)
	}
}
