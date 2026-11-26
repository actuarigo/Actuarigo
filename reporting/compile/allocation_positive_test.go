package compile

import (
	"context"
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestPositiveBELAllocation(t *testing.T) {
	const text = `format_version: 1
regime: positive
steps:
  - {id: bel, kind: balances, per: block, read: [bel]}
  - {id: bel_entity, kind: compose, per: entity, fn: sum, level: entity, of: [bel]}
  - {id: rm_entity, kind: derived, per: entity, fn: cost_of_capital, of: [bel_entity], args: {rate: 0.06, capital: 1000, curve: flat, floor: 0, positive_driver: true}}
  - {id: allocation, kind: compose, per: entity, fn: allocate_positive, level: entity, allocate_to: block, of: [rm_entity], by: bel}
  - {id: rm, kind: compose, per: block, fn: sum, level: block, of: [allocation]}
  - {id: tp, kind: compose, per: block, fn: sum, level: block, of: [bel, rm]}
`
	for _, tt := range []struct {
		name string
		a, b float64
	}{{"positive", 100, 30}, {"signed70", 100, -30}, {"zero_positive", 0, 100}, {"zero", 0, 0}, {"nonpositive_entity", 30, -100}} {
		t.Run(tt.name, func(t *testing.T) {
			m, reg := fixture(t), registry(t)
			p := load(t, reg, write(t, t.TempDir(), "plan.yaml", text))
			graph, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Balances: allocationBalances{"block=trad": tt.a, "block=wl": tt.b}, Curves: map[string][]float64{"flat": {.03}}})
			if err != nil || !req.Empty() {
				t.Fatalf("%v %v", err, req.Sentences())
			}
			rep, err := graph.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			output := func(id string) *Result {
				out, ok := rep.Output("positive/" + id)
				if !ok {
					t.Fatal(id)
				}
				return out.(*Result)
			}
			bel := output("bel_entity/entity=re_bm")
			if bel.Scalars[0].Value != tt.a+tt.b || bel.Path[0] != tt.a+tt.b {
				t.Fatalf("signed BEL changed: %+v", bel)
			}
			rm := output("rm_entity/entity=re_bm")
			allocation := output("allocation/entity=re_bm")
			if tt.a+tt.b <= 0 {
				if rm.NotComputed == "" || allocation.NotComputed == "" || len(allocation.Scalars) != 0 || len(RunNotComputed(rep, req)) == 0 {
					t.Fatal("nonpositive entity supplied allocation")
				}
				return
			}
			wantRM := 60.0 / 1.03
			if len(rm.Scalars) != 1 || math.Abs(rm.Scalars[0].Value-wantRM) > 1e-12 || len(allocation.Scalars) != 2 {
				t.Fatalf("RM/allocation %+v %+v", rm, allocation)
			}
			denom := math.Max(tt.a, 0) + math.Max(tt.b, 0)
			for _, part := range allocation.Scalars {
				bel := tt.a
				if part.Owner == "wl" {
					bel = tt.b
				}
				share := wantRM * math.Max(bel, 0) / denom
				if math.Abs(part.Value-share) > 1e-12 {
					t.Fatalf("share %+v != %g", part, share)
				}
				blockRM := output("rm/block=" + part.Owner)
				tp := output("tp/block=" + part.Owner)
				if blockRM.NotComputed != "" || len(blockRM.Scalars) != 1 || math.Abs(tp.Scalars[0].Value-(bel+share)) > 1e-12 {
					t.Fatalf("negative-block known0 share or TP lost: %+v %+v", blockRM, tp)
				}
			}
		})
	}
	weights, why := positiveAllocationWeights([]string{"a", "b"}, map[string]float64{"a": -100, "b": 0}, "bel")
	if why == "" || weights != nil {
		t.Fatal("allzero positive weights available")
	}
}
