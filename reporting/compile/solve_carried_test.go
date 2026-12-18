package compile

import (
	"reflect"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// outcomeFields are the fields of t, its embedded structs' fields in their
// place.
func outcomeFields(t reflect.Type) []string {
	var out []string
	for f := range t.Fields() {
		if f.Anonymous {
			out = append(out, outcomeFields(f.Type)...)
			continue
		}
		out = append(out, f.Name)
	}
	return out
}

// Every field of a solve's outcome is either carried by the node cache or
// named as dropped, never both, and CachedSolve holds exactly the carried.
func TestSolveCarriedCoversOutcome(t *testing.T) {
	all := outcomeFields(reflect.TypeFor[runner.SolveOutcome]())
	named := append(slices.Clone(SolveCarried), SolveDropped...)
	slices.Sort(all)
	slices.Sort(named)
	if !slices.Equal(all, named) {
		t.Errorf("SolveOutcome's fields %v, SolveCarried and SolveDropped name %v", all, named)
	}
	cached := outcomeFields(reflect.TypeFor[CachedSolve]())
	carried := slices.Clone(SolveCarried)
	slices.Sort(cached)
	slices.Sort(carried)
	if !slices.Equal(cached, carried) {
		t.Errorf("CachedSolve's fields %v, SolveCarried %v", cached, carried)
	}
}

// A solve is portable when each coupled line's value is in the LCF store
// on disk (the cache carries its key), not when one is not.
func TestSolvePortable(t *testing.T) {
	r := &Result{Scalars: []runner.Scalar{{Name: "reserve", Value: 100}}, Solve: &runner.SolveOutcome{}, Held: map[string]float64{"b": 1}, ScenarioScalars: []runner.Scalar{{Name: "reserve.scenario_reserve", Value: 1}}}
	if !Portable(r) {
		t.Error("a solve with held amounts and kept scenarios is not portable")
	}
	r.Solve.Lines = []map[string]*runner.LineValue{{"fda": {Key: "abc", Line: "fda"}}}
	if !Portable(r) {
		t.Error("a solve whose coupled lines' values are in the LCF store is not portable")
	}
	r.Solve.Lines[0]["fda"].Key = ""
	if Portable(r) {
		t.Error("a solve with a coupled line's value not in the LCF store is portable")
	}
	if Portable(&Result{Held: map[string]float64{"b": 1}}) {
		t.Error("held amounts of another node are portable")
	}
}
