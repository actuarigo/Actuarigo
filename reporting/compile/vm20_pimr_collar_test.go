package compile

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/reporting"
)

// Finding group 45 (LIM-VMS-002): each collar solve of a group with an
// allocated PIMR measures the starting assets and the reserve less its part
// of it (VM-20 7.D.3): a solve of the whole group the group's PIMR, a solve
// of one of its categories the group's PIMR split by the categories' NPR on
// the solve's basis, as the minimum reserve splits it (vm20Group). A group
// with none, and every group without amounts, takes none.
func TestVM20CollarAllocatedPIMR(t *testing.T) {
	const pimr = 600.
	type seen struct {
		gross bool
		lines string
		pimr  float64
	}
	var calls []seen
	solveHook(t, func(c solveCall) float64 {
		col, ok := c.bs.Target.(*assets.Collar)
		if !ok {
			t.Fatalf("not a collar: %T", c.bs.Target)
		}
		k := vm20CallOf(t, c)
		calls = append(calls, seen{gross: c.bs.Gross, lines: k.lines, pimr: col.PIMR})
		if k.set == "sr" {
			return 2000
		}
		return 100
	})
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.Tests = map[string]bool{"run_set": false}
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "auditmix", Blocks: []string{"ub"}}}
		c.Amounts = map[string]reporting.GroupAmounts{"auditmix": {PIMR: pimr}}
	})
	_, req, rep := vm20Run(t, setup, vm20Model(t))
	if !req.Empty() {
		t.Fatalf("requirements: %v", req.Sentences())
	}
	// Each category's part of the PIMR, as the minimum reserve takes it.
	share := map[bool]map[string]float64{}
	for _, gross := range []bool{false, true} {
		step := "minimum"
		if gross {
			step = "minimum_gross"
		}
		_, parts := vm20GroupOf(t, rep, step, "auditmix")
		if len(parts) != 2 {
			t.Fatalf("%s: want two categories, got %+v", step, parts)
		}
		total := 0.0
		for _, p := range parts {
			total += p.NPR
		}
		share[gross] = map[string]float64{}
		for _, p := range parts {
			share[gross][p.Category] = p.NPR / total
		}
	}
	lines := map[string]string{"vm20_ulsg": "ulsg", "vm20_wl_u": "all_other"}
	var whole, byCat int
	for _, c := range calls {
		var want float64
		switch cat, one := lines[c.lines]; {
		case c.lines == "vm20_ulsg,vm20_wl_u":
			want = pimr
			whole++
		case one:
			want = pimr * share[c.gross][cat]
			byCat++
		default:
			want = 0 // another group's solve
		}
		if math.Abs(c.pimr-want) > 1e-9*pimr {
			t.Errorf("gross %t, lines %s: collar PIMR %v, want %v", c.gross, c.lines, c.pimr, want)
		}
	}
	if whole == 0 || byCat == 0 {
		t.Fatalf("expected solves of the whole group and of its categories: %d, %d (%+v)", whole, byCat, calls)
	}
}
