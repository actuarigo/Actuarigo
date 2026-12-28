package compile

import (
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestSnapshotFilesAndBindings(t *testing.T) {
	model := setsModel(t, "", 1)
	provided := map[string][]string{"market": {"/explicit/market.yaml"}}
	if got := SnapshotFiles(model, "market", provided, nil); !reflect.DeepEqual(got, provided["market"]) {
		t.Fatal(got)
	}
	inforce := SnapshotFiles(model, "inforce", nil, func(line projection.Line) bool { return line.Name == "whole_life" })
	if len(inforce) != 1 {
		t.Fatal(inforce)
	}
	expected := []string{}
	for _, portfolio := range model.Settings().Portfolios {
		for _, class := range portfolio.Classes {
			for _, holding := range append([]projection.AssetFile{{File: class.File, Layout: class.Layout}}, class.Companions...) {
				expected = append(expected, holding.File)
				if holding.Layout != "" {
					expected = append(expected, holding.Layout)
				}
			}
		}
	}
	if got := SnapshotFiles(model, "holdings", nil, nil); !reflect.DeepEqual(got, expected) {
		t.Fatalf("holdings defaults differ: %v %v", got, expected)
	}
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: sources\nsteps:\n - {id: policies, kind: snapshot, source: inforce}\n - {id: assets, kind: snapshot, source: holdings}\n - {id: market, kind: snapshot, source: market}\n"))
	bindings := SourceBindings([]*plan.Plan{p}, model, nil)
	for _, binding := range bindings {
		if binding.Role == "market" && (binding.Origin != "unbound" || !binding.CanBind || len(binding.Files) != 0) {
			t.Fatal(binding)
		}
		if binding.Role == "inforce" || binding.Role == "holdings" {
			if binding.Origin != "model" || binding.CanBind || len(binding.Files) == 0 {
				t.Fatal(binding)
			}
		}
	}
	bindings = SourceBindings([]*plan.Plan{p}, model, provided)
	for _, binding := range bindings {
		if binding.Role == "market" && (binding.Origin != "period" || !reflect.DeepEqual(binding.Files, provided["market"])) {
			t.Fatal(binding)
		}
	}
}

// A class's holdings files leave out a layout that is built in, the class's
// or a companion's: it is no file (ACT-360).
func TestHoldingsFilesBuiltinLayout(t *testing.T) {
	got := holdingsFiles(projection.AssetClass{File: "/m/bonds.csv", Layout: "builtin:legacy_holdings",
		Companions: []projection.AssetFile{{File: "/m/calls.csv", Layout: "/m/calls.yaml"}, {File: "/m/more.csv", Layout: "builtin:legacy_holdings"}}})
	if want := []string{"/m/bonds.csv", "/m/calls.csv", "/m/calls.yaml", "/m/more.csv"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("files %v, want %v", got, want)
	}
}
