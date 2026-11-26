package period

import (
	"github.com/actuarigo/actuarigo/reporting/plan"
	"reflect"
	"testing"
)

func TestWaterfallAllocationMethodsReadOriginalEntityAncestor(t *testing.T) {
	value := func(step, level, member, node string, v float64) DisplayScalar {
		return DisplayScalar{Step: step, Level: level, Member: member, Node: node, Value: &v, Computed: true}
	}
	rows := []DisplayScalar{
		value("bel", "block", "account", "basis/bel/block=account", 80),
		value("rm", "block", "account", "basis/rm/block=account", 20),
		value("tp", "block", "account", "basis/tp/block=account", 100),
		value("bel_entity", "entity", "company", "basis/bel_entity/entity=company", 800),
		value("rm_entity", "entity", "company", "basis/rm_entity/entity=company", 200),
		value("tp_entity", "entity", "company", "basis/tp_entity/entity=company", 1000),
		// The allocation's actual output belongs to blocks, not the entity total.
		value("rm_by_block", "block", "account", "basis/rm_by_block/entity=company", 20),
	}
	makePlan := func(method, target string) *plan.Plan {
		return &plan.Plan{Regime: "basis", Output: plan.OutputWaterfall, Steps: []plan.Step{
			{ID: "bel", Kind: plan.KindRun, Per: "block", Run: &plan.RunStep{}},
			{ID: "bel_entity", Kind: plan.KindCompose, Compose: &plan.ComposeStep{Fn: "sum", Level: "entity"}, Of: []string{"bel"}},
			{ID: "rm_entity", Kind: plan.KindDerived, Per: "entity", Derived: &plan.DerivedStep{Fn: "cost_of_capital"}},
			{ID: "rm_by_block", Kind: plan.KindCompose, Per: "entity", Compose: &plan.ComposeStep{Fn: method, Level: "entity", AllocateTo: target, By: "bel"}, Of: []string{"rm_entity"}},
			{ID: "rm", Kind: plan.KindCompose, Per: "block", Compose: &plan.ComposeStep{Fn: "sum", Level: "block"}, Of: []string{"rm_by_block"}},
			{ID: "tp", Kind: plan.KindCompose, Per: "block", Compose: &plan.ComposeStep{Fn: "sum", Level: "block"}, Of: []string{"bel", "rm"}},
			{ID: "tp_entity", Kind: plan.KindCompose, Per: "entity", Compose: &plan.ComposeStep{Fn: "sum", Level: "entity"}, Of: []string{"tp"}},
		}}
	}
	baseline := BuildWaterfall(makePlan("allocate", "block"), rows, nil)
	for _, test := range []struct{ method, target string }{{"allocate", "block"}, {"allocate_nonnegative", "block"}, {"allocate", ""}, {"allocate_nonnegative", ""}} {
		t.Run(test.method+"/"+test.target, func(t *testing.T) {
			declaration := makePlan(test.method, test.target)
			got := BuildWaterfall(declaration, rows, nil)
			if !reflect.DeepEqual(got, baseline) {
				t.Fatalf("allocation method changed declared waterfall identities: %+v", got)
			}
			found := false
			for _, group := range got {
				if group.Level == "entity" {
					found = true
					if len(group.Components) != 2 || group.Components[1].Step != "rm_entity" || group.Components[1].Node != "basis/rm_entity/entity=company" || group.Components[1].Value == nil || *group.Components[1].Value != 200 {
						t.Fatal("entity component read from allocated blocks", group)
					}
				}
			}
			if !found {
				t.Fatal("entity waterfall missing")
			}
			legacyRows := []any{}
			for _, row := range rows {
				legacyRows = append(legacyRows, map[string]any{"step": row.Step, "level": row.Level, "member": row.Member, "node": row.Node, "value": row.Value})
			}
			for _, item := range Waterfall(declaration, legacyRows) {
				group := item.(map[string]any)
				if group["level"] == "entity" {
					components := group["components"].([]any)
					if len(components) != 2 || components[1].(map[string]any)["node"] != "basis/rm_entity/entity=company" {
						t.Fatal("legacy adapter diverged", group)
					}
				}
			}
		})
	}
}
