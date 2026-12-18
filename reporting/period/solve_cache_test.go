package period

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// fill sets every field of v (a struct, embedded structs' fields in their
// place) named in names to a value that is not its zero.
func fill(t *testing.T, v reflect.Value, names []string) {
	for i := range v.NumField() {
		f, fv := v.Type().Field(i), v.Field(i)
		if f.Anonymous {
			fill(t, fv, names)
			continue
		}
		if !slices.Contains(names, f.Name) {
			continue
		}
		switch fv.Kind() {
		case reflect.Float64:
			fv.SetFloat(float64(i) + 0.25)
		case reflect.Int:
			fv.SetInt(int64(i) + 1)
		case reflect.Bool:
			fv.SetBool(true)
		case reflect.String:
			fv.SetString(f.Name + " text")
		default:
			switch x := fv.Addr().Interface().(type) {
			case *[]string:
				*x = []string{f.Name + " a", f.Name + " b"}
			case *[]float64:
				*x = []float64{1.5, -2.25}
			case *[]int:
				*x = []int{3, 7}
			case *[]assets.ScenarioReserve:
				*x = []assets.ScenarioReserve{{Reserve: 1, Unfloored: 2, GPVAD: 3, Month: 4}}
			case *[][]assets.ScenarioReserve:
				*x = [][]assets.ScenarioReserve{{{Reserve: 5, Unfloored: 6, GPVAD: 7, Month: 8}}}
			case *assets.Binding:
				*x = assets.Binding{Scenario: 1, Value: 9.5, PerScenario: []float64{1, 9.5}}
			case **runner.EarnedRecoveryReadback:
				*x = &runner.EarnedRecoveryReadback{RawResidual: &runner.EarnedResidualReadback{MaximumAnnualRateDifference: 0.001, Month: 12}, Declared: "d", Used: true, Passes: 3, InitialPasses: 1, RecoveryPasses: 2}
			case *[]store.Hash:
				*x = []store.Hash{store.Hash(strings.Repeat("c", 64))}
			default:
				t.Fatalf("field %s (%s): give the test a value for its type", f.Name, fv.Type())
			}
		}
	}
}

// A solve's result comes back from the node cache as it went in, but for
// the projections at the answer, which the cache does not carry
// (compile.SolveDropped), and its coupled lines' values, which come back as
// their keys in the LCF store (read back by the compiler's lookup): what a
// warm close reads equals the cold close's.
func TestSolveCacheRoundTrip(t *testing.T) {
	var o runner.SolveOutcome
	byHand := []string{"Lines", "LinesRun"} // set below: the lines' scenarios are Scenarios'
	fill(t, reflect.ValueOf(&o).Elem(), slices.DeleteFunc(slices.Clone(compile.SolveCarried), func(f string) bool { return slices.Contains(byHand, f) }))
	o.Lines = []map[string]*runner.LineValue{{"fda": {Key: store.Hash(strings.Repeat("f", 64)), Line: "fda", Scenario: o.Scenarios[0]}},
		{"fda": {Key: store.Hash(strings.Repeat("9", 64)), Line: "fda", Scenario: o.Scenarios[1]}}}
	o.LinesRun = runner.LineRun{Sensitivity: "stress.yaml", Interest: "set.yaml", Index: runner.ScenarioIndexPair, Gross: true}
	o.Result = &assets.Result{MarketValue: []float64{1}}
	o.Results = []*assets.Result{o.Result}
	o.Segments = [][]*assets.Result{o.Results}
	binding := 1
	r := &compile.Result{Scalars: []runner.Scalar{{Name: "reserve", Level: runner.LevelBlock, Owner: "b", Value: 123.5}}, Solve: &o,
		SolverReadback: &compile.SolverReadback{Iterations: 4, Binding: &binding}, Notes: []string{"binding scenario 2: up"}, NotesPortable: true,
		ScenarioNames: []string{"base", "up"}, Held: map[string]float64{"b": 99}, Scenarios: []int{1, 2},
		ScenarioScalars: []runner.Scalar{{Name: "reserve.scenario_reserve", Level: runner.LevelBlock, Owner: "b", Value: 7, Scenario: 2}},
		Path:            []float64{3, 2, 0}}
	if !compile.Portable(r) {
		t.Fatal("the solve's result is not portable")
	}
	key := store.Hash(strings.Repeat("d", 64))
	g := &rungraph.Graph{}
	if _, err := g.Add(rungraph.Node{ID: "solve", Key: key, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return r, nil }}); err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cache := nodeCache{dir: t.TempDir()}
	if err := cache.put(rep); err != nil {
		t.Fatal(err)
	}
	got, ok := cache.Get(key)
	if !ok {
		t.Fatal("the solve's result was not cached")
	}
	want := *r
	wo := o
	wo.Result, wo.Results, wo.Segments = nil, nil, nil
	want.Solve = &wo
	if !reflect.DeepEqual(&want, got) {
		t.Errorf("the cache changed the solve's result:\nwant %+v\n got %+v\nsolve want %+v\n      got %+v", &want, got, want.Solve, got.Solve)
	}
}
