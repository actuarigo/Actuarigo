package compile

import (
	"context"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

func TestInputConsequences(t *testing.T) {
	graph := &rungraph.Graph{}
	for _, id := range []string{"missing", "missing_second", "reader", "independent", "same_words"} {
		reason := "missing user setting"
		deps := []string(nil)
		if id == "reader" {
			deps = []string{"missing", "missing_second"}
		}
		if id == "independent" {
			reason = "other runtime failure"
		}
		if _, err := graph.Add(rungraph.Node{ID: id, Deps: deps, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
			return &Result{NotComputed: reason}, nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := graph.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := Requirements{Inputs: []MissingInput{{Basis: "generic", Kind: "setting", Ref: "sigma", Member: "block=b", What: "supply sigma", Nodes: []string{"missing"}}, {Basis: "generic", Kind: "setting", Ref: "other", Member: "block=b", What: "supply other", Nodes: []string{"missing_second"}}}}
	expanded := WithInputConsequences(req, rep)
	if len(expanded.Inputs) != 2 || !slices.Contains(expanded.Inputs[0].Nodes, "reader") || len(req.Inputs[0].Nodes) != 1 {
		t.Fatalf("expanded %+v original %+v", expanded, req)
	}
	if !slices.Contains(expanded.Inputs[1].Nodes, "reader") || slices.Contains(expanded.Inputs[0].Nodes, "missing_second") || slices.Contains(expanded.Inputs[0].Nodes, "same_words") {
		t.Fatalf("causal sources %+v", expanded)
	}
	dependencies := rep.Dependencies("reader")
	dependencies[0] = "mutated"
	if rep.Dependencies("reader")[0] != "missing" {
		t.Fatal("dependencies leaked mutable graph state")
	}
	extra := RunNotComputed(rep, req)
	if len(extra) != 2 {
		t.Fatalf("runtime causes %+v", extra)
	}
}
