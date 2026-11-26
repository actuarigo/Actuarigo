package period

import (
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"testing"
)

func TestTimedReadbackPreservesScalarAndActualMonths(t *testing.T) {
	declaration := &plan.Plan{Regime: "fixture", Steps: []plan.Step{{ID: "bel", Kind: plan.KindDerived, Per: "block", Derived: &plan.DerivedStep{Fn: "pv_at_curve"}}, {ID: "capital", Kind: plan.KindDerived, Per: "entity", Derived: &plan.DerivedStep{Fn: "cost_of_capital"}}}}
	view := &Inspection{Plans: []*plan.Plan{declaration}}
	nodes := []NodeReadback{{ID: "fixture/bel/block=deal", Scalars: []rungraph.Scalar{{Name: "bel", Level: "block", Owner: "deal", Value: -10}}, PathNotComputed: "authoritative monthly coverage unavailable"}, {ID: "fixture/capital/entity=owner", Path: []float64{20, 12, 0}, PathMonths: []int{0, 12, 18}, CostOfCapitalReadback: &rungraph.CostOfCapitalReadback{Rate: 0.06, Capital: 20, ModifiedCapital: []float64{20, 12, 0}, CapitalMonths: []int{0, 12}, PaymentMonths: []int{12, 18}, DiscountFactors: []float64{0.9, 0.8}, ChargeWeights: []float64{1, 1}}}}
	result := BuildResults(view, nodes, nil)
	row := result[0].Rows[0]
	if !row.Computed || row.Value == nil || *row.Value != -10 {
		t.Fatalf("temporal-only reason hid signed scalar: %+v", row)
	}
	details := BuildResultDetails(declaration, nodes, nil)
	if len(details) != 1 || details[0].Readback != nodes[1].CostOfCapitalReadback {
		t.Fatal(details)
	}
	path := details[0].Parts["path.csv"]
	if len(path) != 3 || path[2].Month == nil || *path[2].Month != 18 || path[2].Label != "Month 18" || path[2].Value != 0 {
		t.Fatalf("stub displayed as array-index year: %+v", path)
	}
}
