package compile

import (
	"context"
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

type allocationBalances map[string]float64

func (b allocationBalances) Read(read BalancesRead) (store.Hash, RunFunc, string) {
	return driverBalances{path: []float64{b[read.Member], 0}}.Read(read)
}
func (b allocationBalances) Write(read BalancesWrite) RunFunc { return driverBalances{}.Write(read) }

func TestNonnegativeAllocationPolicy(t *testing.T) {
	const text = `format_version: 1
regime: allocation
steps:
  - {id: bel, kind: balances, per: block, read: [bel]}
  - {id: bel_entity, kind: compose, per: entity, fn: sum, level: entity, of: [bel]}
  - {id: rm_entity, kind: derived, per: entity, fn: cost_of_capital, of: [bel_entity], args: {rate: 0.06, capital: 1000, curve: flat, floor: 0, positive_driver: true}}
  - {id: allocation, kind: compose, per: entity, fn: allocate_nonnegative, level: entity, allocate_to: block, of: [rm_entity], by: bel}
  - {id: rm, kind: compose, per: block, fn: sum, level: block, of: [allocation]}
  - {id: tp, kind: compose, per: block, fn: sum, level: block, of: [bel, rm]}
  - {id: amount, kind: derived, per: entity, fn: scale, args: {by: 120}}
  - {id: direct, kind: compose, per: entity, fn: allocate_nonnegative, level: entity, allocate_to: block, of: [amount], by: bel}
`
	for _, test := range []struct {
		name      string
		a, b      float64
		available bool
	}{{"positive", 100, 30, true}, {"mixed_signed70", 100, -30, false}, {"all_zero", 0, 0, false}, {"zero_and_positive", 0, 100, true}} {
		t.Run(test.name, func(t *testing.T) {
			m, reg := fixture(t), registry(t)
			p := load(t, reg, write(t, t.TempDir(), "plan.yaml", text))
			graph, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Balances: allocationBalances{"block=trad": test.a, "block=wl": test.b}, Curves: map[string][]float64{"flat": {0.03}}})
			if err != nil || !req.Empty() {
				t.Fatalf("%v %v", err, req.Sentences())
			}
			rep, err := graph.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			output := func(id string) *Result {
				out, ok := rep.Output("allocation/" + id)
				if !ok {
					t.Fatalf("missing %s", id)
				}
				return out.(*Result)
			}
			bel := output("bel_entity/entity=re_bm")
			if len(bel.Scalars) != 1 || len(bel.Path) != 2 || bel.Scalars[0].Value != test.a+test.b || bel.Path[0] != test.a+test.b {
				t.Fatalf("signed BEL/path changed: %+v", bel)
			}
			rm := output("rm_entity/entity=re_bm")
			if test.a+test.b > 0 && (rm.NotComputed != "" || len(rm.Scalars) != 1 || math.Abs(rm.Scalars[0].Value-60/1.03) > 1e-12) {
				t.Fatalf("positive entity RM unavailable: %+v", rm)
			}
			for _, id := range []string{"allocation/entity=re_bm", "direct/entity=re_bm"} {
				got := output(id)
				if test.available {
					if got.NotComputed != "" || len(got.Scalars) != 2 {
						t.Fatalf("nonnegative allocation unavailable: %+v", got)
					}
					total := 120.0
					if id == "allocation/entity=re_bm" {
						total = rm.Scalars[0].Value
					}
					for _, part := range got.Scalars {
						weight := test.a
						if part.Owner == "wl" {
							weight = test.b
						}
						if math.Abs(part.Value-total*weight/(test.a+test.b)) > 1e-12 {
							t.Fatalf("wrong declared share: %+v", part)
						}
					}
				} else if got.NotComputed == "" || len(got.Scalars) != 0 {
					t.Fatalf("invalid driver supplied share: %+v", got)
				}
			}
			if !test.available {
				for _, block := range []string{"trad", "wl"} {
					if got := output("tp/block=" + block); got.NotComputed == "" || len(got.Scalars) != 0 {
						t.Fatalf("unavailable allocation supplied TP: %+v", got)
					}
				}
				if len(RunNotComputed(rep, req)) == 0 {
					t.Fatal("unavailable allocation escaped requirements")
				}
			}
		})
	}
}
