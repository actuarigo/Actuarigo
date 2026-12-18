package compile

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
)

// srCalls are the stubbed stochastic reserve solves' blocks on the
// company's strategy, sorted and joined, one entry per solve.
func srCalls(t *testing.T, calls []solveCall) []string {
	t.Helper()
	var out []string
	for _, c := range calls {
		if k := vm20CallOf(t, c); k.set == "sr" && !k.alt {
			out = append(out, strings.Join(slices.Sorted(slices.Values(c.blocks)), ","))
		}
	}
	return out
}

// The two whole life blocks ub and wb (lines vm20_wl_u and vm20_wl), the
// stochastic exclusion test not run: an elected subgroup over both is one
// joint solve on each of the net and pre-reinsurance paths whether the
// blocks are in one exclusion test group or two (ACT-17), and the groups'
// minimum reserves take the pool's reserve, 2,000,000, not two solves'.
func TestVM20SubgroupPoolAcrossExclusionGroups(t *testing.T) {
	calls := solveHook(t, func(c solveCall) float64 {
		if vm20CallOf(t, c).set == "sr" {
			return 2000000
		}
		return 100
	})
	run := func(subgroup, exclusion bool) (map[string]float64, []string) {
		*calls = nil
		setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
			c.Tests = map[string]bool{"run_set": false}
			// With the alternative demonstrated, an exclusion test group
			// of two blocks has no deterministic reserve today (its blocks'
			// own nodes read the gated-out joint alternative solve), so
			// that layout runs both strategies.
			c.AltDemonstrated = !exclusion
			c.PrudentEstimate = ""
			if subgroup {
				c.Subgroups = []reporting.BlockGroup{{Name: "srpool", Blocks: []string{"ub", "wb"}}}
			}
			if exclusion {
				c.ExclusionGroups = []reporting.BlockGroup{{Name: "exc", Blocks: []string{"ub", "wb"}}}
			}
		})
		m, err := runner.LoadModel(runner.Options{Projection: filepath.Join(vm20Dir, "projection.yaml"), Lines: "vm20_wl_u,vm20_wl", Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		_, req, rep := vm20Run(t, setup, m)
		if !req.Empty() {
			t.Fatalf("requirements: %v", req.Sentences())
		}
		groups := []string{"ub/all_other", "wb/all_other"}
		if exclusion {
			groups = []string{"exc"}
		}
		out := map[string]float64{}
		for _, step := range []string{"minimum", "minimum_gross"} {
			for _, g := range groups {
				v, _ := vm20GroupOf(t, rep, step, g)
				out[step] += v
			}
		}
		if info := strings.Join(RunInformation(rep), "\n"); strings.Contains(info, "separately, not together") {
			t.Errorf("a partition note: %s", info)
		}
		return out, srCalls(t, *calls)
	}
	separate, sc := run(false, false)
	if separate["minimum"] != 4000000 || separate["minimum_gross"] != 4000000 || slices.ContainsFunc(sc, func(s string) bool { return strings.Contains(s, ",") }) {
		t.Errorf("no subgroup: minimum %v, SR solves %v, want 4,000,000 each path and no joint solve", separate, sc)
	}
	for _, exclusion := range []bool{false, true} {
		got, sc := run(true, exclusion)
		if got["minimum"] != 2000000 || got["minimum_gross"] != 2000000 {
			t.Errorf("exclusion group %v: minimum %v, want the pool's 2,000,000 on each path", exclusion, got)
		}
		if !slices.Equal(sc, []string{"ub,wb", "ub,wb"}) {
			t.Errorf("exclusion group %v: SR solves %v, want one joint ub,wb solve on each path", exclusion, sc)
		}
	}
}

// A subgroup is neither enlarged to its exclusion test group nor split
// at the groups' boundaries: the subgroup's records of each reserving
// category are one pool (VM-20 5.G), and the blocks of an exclusion test
// group no subgroup lists are solved without it (ACT-17).
func TestVM20SubgroupPoolNotEnlargedOrSplit(t *testing.T) {
	for _, tc := range []struct {
		name           string
		sub, exclusion []string
		want           []string // the SR solves, each path
	}{
		{
			// ub holds ULSG and whole life, wb whole life, tb term.
			name: "across exclusion groups",
			sub:  []string{"ub", "wb", "tb"}, exclusion: []string{"ub", "wb"},
			want: []string{"tb", "ub", "ub,wb"},
		},
		{
			name: "inside a larger exclusion group",
			sub:  []string{"ub", "wb"}, exclusion: []string{"ub", "wb", "tb"},
			want: []string{"tb", "ub", "ub,wb"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := solveHook(t, func(c solveCall) float64 { return 2000000 })
			setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
				c.Tests = map[string]bool{"run_set": false}
				c.AltDemonstrated = true
				c.PrudentEstimate = ""
				c.Subgroups = []reporting.BlockGroup{{Name: "srpool", Blocks: tc.sub}}
				c.ExclusionGroups = []reporting.BlockGroup{{Name: "exc", Blocks: tc.exclusion}}
			})
			_, req, rep := vm20Run(t, setup, vm20Model(t))
			if !req.Empty() {
				t.Fatalf("requirements: %v", req.Sentences())
			}
			// The group's SR (sr, its pre-reinsurance twin); the by-category
			// steps solve each category of a group of several on its own.
			var got []string
			for _, c := range *calls {
				if k := vm20CallOf(t, c); k.set == "sr" {
					got = append(got, strings.Join(slices.Sorted(slices.Values(c.blocks)), ","))
				}
			}
			for _, w := range tc.want {
				if n := strings.Count(","+strings.Join(got, ",,")+",", ","+w+","); n < 2 {
					t.Errorf("SR solves %v: %s solved %d times, want on the net and gross paths", got, w, n)
				}
			}
			if slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "tb,") || strings.Contains(s, ",tb") }) {
				t.Errorf("SR solves %v: the term block is pooled with another", got)
			}
			note := "Subgroup srpool holds more than one reserving category: its stochastic reserve is calculated for each category on its own, across the subgroup's blocks (VM-20 5.G)."
			if n := strings.Count(strings.Join(RunInformation(rep), "\n"), note); n != 1 {
				t.Errorf("category note said %d times, want once", n)
			}
		})
	}
}

// A unit of the pool whose gate is closed (its group certified as passing
// the stochastic exclusion test) adds nothing to the pool: the other is
// solved alone, and the certified group has no stochastic reserve.
func TestVM20SubgroupPoolOnlyGroupsNeedingSR(t *testing.T) {
	calls := solveHook(t, func(c solveCall) float64 {
		if vm20CallOf(t, c).set == "sr" {
			return 2000000
		}
		return 100
	})
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.Tests = map[string]bool{"run_set": false}
		c.AltDemonstrated = true
		c.PrudentEstimate = ""
		c.SetCertified = []string{"wb/all_other"}
		c.Subgroups = []reporting.BlockGroup{{Name: "srpool", Blocks: []string{"ub", "wb"}}}
	})
	m, err := runner.LoadModel(runner.Options{Projection: filepath.Join(vm20Dir, "projection.yaml"), Lines: "vm20_wl_u,vm20_wl", Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	_, req, rep := vm20Run(t, setup, m)
	if !req.Empty() {
		t.Fatalf("requirements: %v", req.Sentences())
	}
	sc := srCalls(t, *calls)
	if len(sc) == 0 || slices.ContainsFunc(sc, func(s string) bool { return s != "ub" }) {
		t.Errorf("SR solves %v, want ub alone", sc)
	}
	_, ub := vm20GroupOf(t, rep, "minimum", "ub/all_other")
	_, wb := vm20GroupOf(t, rep, "minimum", "wb/all_other")
	if len(ub) != 1 || !ub[0].HasSR || ub[0].SR != 2000000 || len(wb) != 1 || wb[0].HasSR {
		t.Errorf("ub %+v, wb %+v: want ub's SR the pool's 2,000,000 and none for wb", ub, wb)
	}
}
