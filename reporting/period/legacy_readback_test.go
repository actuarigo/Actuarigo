package period

import (
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"testing"
)

func TestSavedNumericalReadbackUnavailableWithoutScalar(t *testing.T) {
	steps := []plan.Step{
		{ID: "value", Kind: plan.KindDerived, Derived: &plan.DerivedStep{Fn: "scale"}},
		{ID: "cashflows", Kind: plan.KindRun, Run: &plan.RunStep{}},
		{ID: "snapshot", Kind: plan.KindSnapshot, Snapshot: &plan.SnapshotStep{Source: "market"}},
		{ID: "gate", Kind: plan.KindDerived, Derived: &plan.DerivedStep{Fn: "gate"}},
		{ID: "group", Kind: plan.KindDerived, Derived: &plan.DerivedStep{Fn: "group"}},
	}
	view := &Inspection{Plans: []*plan.Plan{{Regime: "basis", Steps: steps}}, Notices: map[string]string{"basis": yamlx.UnvettedNote}}
	nodes := []NodeReadback{{ID: "basis/value/block=account"}, {ID: "basis/value/block=account/gate"}, {ID: "basis/cashflows"}, {ID: "basis/snapshot"}, {ID: "basis/gate"}, {ID: "basis/group"}}
	result := BuildResults(view, nodes, nil)
	if len(result[0].Rows) != 1 {
		t.Fatalf("non-numerical outputs mislabeled: %+v", result[0].Rows)
	}
	row := result[0].Rows[0]
	if row.Computed || row.Value != nil || row.Reason != "This saved result does not retain a numerical value/status" {
		t.Fatal(row)
	}
	if !result[0].Unvetted {
		t.Fatal("notice lost")
	}
	nodes[0].Scalars = []rungraph.Scalar{{Name: "value", Level: "block", Owner: "account", Value: 0}}
	nodes[0].Notes = []string{"not computed: old note must not reinterpret a retained number"}
	result = BuildResults(view, nodes, nil)
	if len(result[0].Rows) != 1 || !result[0].Rows[0].Computed || result[0].Rows[0].Value == nil || *result[0].Rows[0].Value != 0 {
		t.Fatal("real zero overridden", result[0].Rows)
	}
}

func TestScalarlessCashflowCollectorVersusDeclaredSolve(t *testing.T) {
	view := &Inspection{Plans: []*plan.Plan{{Regime: "basis", Steps: []plan.Step{
		{ID: "cashflows", Kind: plan.KindRun, Run: &plan.RunStep{}},
		{ID: "solve", Kind: plan.KindRun, Run: &plan.RunStep{Solve: &plan.Solve{Target: "run_off"}}},
		{ID: "gate", Kind: plan.KindDerived, Derived: &plan.DerivedStep{Fn: "gate"}},
	}}}}
	nodes := []NodeReadback{{ID: "basis/cashflows"}, {ID: "basis/solve/block=account"}, {ID: "basis/gate"}}
	result := BuildResults(view, nodes, nil)
	if len(result[0].Rows) != 1 || result[0].Rows[0].Step != "solve" || result[0].Rows[0].Reason == "" {
		t.Fatal("collector/gate became numerical or solve missing", result[0].Rows)
	}
	for _, node := range result[0].Nodes {
		if node.ID == "basis/cashflows" && node.NotComputed != "" {
			t.Fatal("healthy collector became unavailable", node)
		}
	}
	nodes[0].NotComputed = "not computed: actual cashflow input unavailable"
	result = BuildResults(view, nodes, nil)
	if len(result[0].Rows) != 1 {
		t.Fatal("collector status invented a scalar row", result[0].Rows)
	}
	for _, node := range result[0].Nodes {
		if node.ID == "basis/cashflows" && node.NotComputed != nodes[0].NotComputed {
			t.Fatal("actual collector status lost", node)
		}
	}
}
