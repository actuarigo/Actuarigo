package compile

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// US5: an exclusion test group elected over two blocks in the built-in
// VM-20 chapter. Its stochastic exclusion test solves each scenario as one
// solve across both blocks: the node is the same from either block (each
// block's runs of that scenario), so the run builds; before the fix the
// second block's emit of the scenario's subgroup node carried another key
// (the other block's runs of every scenario) and the run failed with "is
// already in the graph".
func TestExclusionGroupOverBlocksPerScenario(t *testing.T) {
	calls := solveHook(t, func(c solveCall) float64 { return 1000 })
	_, _, rep := vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "g_uw", Blocks: []string{"ub", "wb"}}}
	}), vm20Model(t))
	for _, n := range rep.Nodes {
		if strings.Contains(n.Error, "already in the graph") {
			t.Fatalf("%s: %s", n.ID, n.Error)
		}
	}
	one := map[bool]int{}
	for _, c := range *calls {
		if len(c.blocks) == 2 && len(c.bs.Scenarios) == 1 && strings.Contains(c.bs.Interest, "vm20_exclusion") {
			one[c.bs.Gross]++
			if c.lines[0] != "vm20_ulsg" || len(c.lines) != 3 {
				t.Errorf("scenario %v solved on %v", c.bs.Scenarios, c.lines)
			}
		}
	}
	// Neither block's lines cede (OT2b, US3b question 5): the test before
	// reinsurance solves on the runs after it, so each of the two steps'
	// 16 solves is after reinsurance.
	if one[false] != 32 || one[true] != 0 {
		t.Errorf("solves of one exclusion test scenario across both blocks, net and gross: %v, want 32 net (both steps) and none gross", one)
	}
	if r := excResult(t, rep, "us_stat/vm20.set_ok_gross/unit=g_uw"); r.NotComputed != "" {
		t.Errorf("the group's stochastic exclusion test before reinsurance: %s", r.NotComputed)
	}
	if r := excResult(t, rep, "us_stat/vm20.set_ok/unit=g_uw"); r.NotComputed != "" {
		t.Errorf("the group's stochastic exclusion test: %s", r.NotComputed)
	}
}

// US5 §2.6: an assumptions snapshot whose liability overlay gives a line
// nothing says so once in its information (the VM-20 fixture's
// prudent-estimate overlay names no file for the ULSG line); every other
// line it changes is not named.
func TestOverlayLeavesOutSaid(t *testing.T) {
	solveHook(t, func(c solveCall) float64 { return 1000 })
	_, _, rep := vm20Run(t, vm20Setup(t, nil), vm20Model(t))
	r := excResult(t, rep, "us_stat/vm20.pe")
	want := "Prudent-estimate assumptions: pe.yaml gives nothing for vm20_ulsg, so those projections use the product's own assumptions."
	if len(r.Information) != 1 || r.Information[0] != want {
		t.Errorf("information %q, want %q", r.Information, want)
	}
}
