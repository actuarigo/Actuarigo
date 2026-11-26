package gui

import (
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestReportingWaterfallAllocatedAncestor(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	plans, err := compile.LoadPlans(reporting.Setup{Bases: []string{filepath.Join(repo, "regimes/ebs")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Synthetic stored result values, deliberately different at each component.
	// Load the shipped declaration and actual engine scalar-file schema; no
	// projection or arithmetic is used to manufacture an ancestor's value.
	fixtures := []struct {
		step, level, owner string
		value              float64
	}{
		{"bel", "block", "deal_7", 100}, {"lapc", "block", "deal_7", 5}, {"rm", "block", "deal_7", 7}, {"tp", "block", "deal_7", 112},
		{"bel_entity", "entity", "company", 100}, {"lapc_entity", "entity", "company", 5}, {"rm_entity", "entity", "company", 7}, {"tp_entity", "entity", "company", 112},
	}
	files := virtualNodeFiles{data: fstest.MapFS{}}
	for _, fixture := range fixtures {
		id := "ebs/" + fixture.step + "/" + fixture.level + "=" + fixture.owner
		written := virtualWrittenNode(t, id, &rungraph.NodeOutput{Scalars: []rungraph.Scalar{{Name: fixture.step, Level: fixture.level, Owner: fixture.owner, Value: fixture.value}}})
		for path, file := range written.data {
			files.data[path] = file
		}
	}
	nodes, err := readReportingNodeFiles(files, &period.Period{Dir: "/virtual"})
	if err != nil {
		t.Fatal(err)
	}
	rows := []any{}
	for _, node := range nodes {
		step := strings.Split(node["id"].(string), "/")[1]
		for _, scalar := range node["scalars"].([]reportingScalar) {
			rows = append(rows, map[string]any{"step": step, "level": scalar.Level, "member": scalar.Owner, "value": scalar.Value, "node": node["id"]})
		}
	}
	groups := reportingWaterfall(plans[0], rows)
	if len(groups) != 2 {
		t.Fatalf("missing block/entity groups: %v", groups)
	}
	for _, item := range groups {
		group := item.(map[string]any)
		components := group["components"].([]any)
		if len(components) != 3 {
			t.Fatalf("allocated ancestor omitted: %v", group)
		}
		for i, want := range []float64{100, 5, 7} {
			if got := components[i].(map[string]any)["value"]; got != want {
				t.Fatalf("component %d got %v want stored %v: %v", i, got, want, group)
			}
		}
		if group["level"] == "entity" && components[2].(map[string]any)["step"] != "rm_entity" {
			t.Fatalf("allocation source changed quantity: %v", group)
		}
	}
	// Missing source remains absent rather than being replaced by a downstream
	// allocated value or by the derived node's BEL input.
	filtered := []any{}
	for _, item := range rows {
		if item.(map[string]any)["step"] != "rm_entity" {
			filtered = append(filtered, item)
		}
	}
	for _, item := range reportingWaterfall(plans[0], filtered) {
		group := item.(map[string]any)
		if group["level"] == "entity" && len(group["components"].([]any)) != 2 {
			t.Fatalf("missing ancestor invented: %v", group)
		}
	}
}

func TestReportingWaterfallGenericAllocation(t *testing.T) {
	declaration := &plan.Plan{Output: plan.OutputWaterfall, Steps: []plan.Step{
		{ID: "input", Per: "entity", Derived: &plan.DerivedStep{Fn: "scale"}},
		{ID: "charge", Per: "entity", Of: []string{"input"}, Derived: &plan.DerivedStep{Fn: "scale"}},
		{ID: "shares", Per: "entity", Of: []string{"charge"}, Compose: &plan.ComposeStep{Fn: "allocate", Level: "entity", AllocateTo: "block"}},
		{ID: "charge_total", Per: "block", Of: []string{"shares"}, Compose: &plan.ComposeStep{Fn: "sum", Level: "block"}},
		{ID: "total", Per: "block", Of: []string{"charge_total"}, Compose: &plan.ComposeStep{Fn: "sum", Level: "block"}},
		{ID: "entity_total", Per: "entity", Of: []string{"total"}, Compose: &plan.ComposeStep{Fn: "sum", Level: "entity"}},
	}}
	rows := []any{
		map[string]any{"step": "input", "level": "entity", "member": "owner", "value": 999.0},
		map[string]any{"step": "charge", "level": "entity", "member": "owner", "value": 9.0},
		map[string]any{"step": "entity_total", "level": "entity", "member": "owner", "value": 9.0},
		map[string]any{"step": "charge_total", "level": "block", "member": "deal", "value": 4.0},
		map[string]any{"step": "total", "level": "block", "member": "deal", "value": 4.0},
	}
	groups := reportingWaterfall(declaration, rows)
	if len(groups) != 2 {
		t.Fatal(groups)
	}
	for _, item := range groups {
		group := item.(map[string]any)
		components := group["components"].([]any)
		if len(components) != 1 {
			t.Fatal(group)
		}
		component := components[0].(map[string]any)
		if group["level"] == "entity" && (component["step"] != "charge" || component["value"] != 9.0) {
			t.Fatalf("did not use declared terminal quantity: %v", group)
		}
		if group["level"] == "block" && component["step"] != "charge_total" {
			t.Fatalf("block identity changed: %v", group)
		}
	}
}
