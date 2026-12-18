package compile

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// Run with -race. The shipped VM-20 plan expands the exclusion-test groups
// and groups by reserving category on separate workers in the same graph.
func TestAuditVM20ParallelExpansion(t *testing.T) {
	p := load(t, registry(t), "../../regimes/us_stat/plan.yaml")
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
		// One exclusion group contains both ULSG and whole life, so its
		// category expander also has solves to build.
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "g_ub", Blocks: []string{"ub"}}}
	})
	g, req, err := Compile(setup, []*plan.Plan{p}, vm20Model(t), Inputs{
		Files:        map[string][]string{"market": {goesSetsMarket}},
		ScenarioSets: t.TempDir(),
		Balances:     openings{},
	})
	if err != nil || !req.Empty() {
		t.Fatalf("compiling the VM-20 fixture: %v, requirements %v", err, req.Sentences())
	}
	const groups = "us_stat/vm20.units=groups"
	const categories = "us_stat/vm20.units=group_categories"
	expanders := []string{groups, categories}
	var deps []string
	for _, n := range g.Nodes() {
		if slices.Contains(expanders, n.ID) {
			deps = append(deps, n.Deps...)
		}
	}
	if len(deps) != 2 {
		t.Fatalf("expected both expanders and their grouping inputs, got %v", deps)
	}
	// Make both expansions eligible on the same scheduler pass. Their
	// original grouping inputs and production Run callbacks are unchanged.
	if _, err := g.Expand(rungraph.Expansion{
		Feed: map[string][]string{groups: deps, categories: deps},
	}); err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(t.Context(), rungraph.Budget{Workers: 4}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{
		"us_stat/vm20.dr/unit=g_ub",
		"us_stat/vm20.dr_category/unit=g_ub/ulsg",
		"us_stat/vm20.minimum",
	} {
		if _, ok := rep.Output(id); !ok {
			node, _ := rep.Node(id)
			t.Errorf("%s did not finish: %+v", id, node)
		}
	}
}
