package compile

import (
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

func TestVM20SubgroupPartitionSaid(t *testing.T) {
	calls := solveHook(t, func(c solveCall) float64 {
		k := vm20CallOf(t, c)
		if k.set == "sr" {
			return 2000000
		}
		return 100
	})
	run := func(subgroup, exclusion bool) float64 {
		setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
			c.Tests = map[string]bool{"run_set": false}
			c.AltDemonstrated = true
			c.PrudentEstimate = ""
			if subgroup {
				c.Subgroups = []reporting.BlockGroup{{Name: "srpool", Blocks: []string{"ub", "wb"}}}
			}
			if exclusion {
				c.ExclusionGroups = []reporting.BlockGroup{{Name: "exc", Blocks: []string{"ub", "wb"}}}
			}
		})
		m, err := runner.LoadModel(runner.Options{Projection: filepath.Join(vm20Dir, "projection.yaml"), Lines: "vm20_wl_u,vm20_wl", Reserves: "none", Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		_, req, rep := vm20Run(t, setup, m)
		if !req.Empty() {
			t.Fatalf("requirements: %v", req.Sentences())
		}
		value := 0.0
		if exclusion {
			// Inspect the joint SR solve directly; policy allocation is
			// covered by the real-solve acceptance tests.
			value = vm20Value(t, rep, "us_stat/vm20.sr/subgroup=exc")
		} else {
			for _, u := range []string{"ub/all_other", "wb/all_other"} {
				v, _ := vm20GroupOf(t, rep, "minimum", u)
				value += v
			}
		}
		note := "Blocks ub and wb are in different exclusion test groups, so their stochastic reserves were calculated separately, not together."
		count := strings.Count(strings.Join(RunInformation(rep), "\n"), note)
		want := 0
		if subgroup && !exclusion {
			want = 1
			r := vm20Out(t, rep, "us_stat/groups")
			if strings.Count(strings.Join(r.Notes, "\n"), note) != 1 {
				t.Errorf("valuation notes: %+v", r.Notes)
			}
		}
		if count != want {
			t.Errorf("partition notes=%d want=%d", count, want)
		}
		t.Logf("subgroup_joint=%v exclusion_joint=%v reserve=%.9f", subgroup, exclusion, value)
		return value
	}
	separate := run(false, false)
	*calls = nil
	poolOnly := run(true, false)
	joint := 0
	for _, c := range *calls {
		if vm20CallOf(t, c).set == "sr" && len(c.blocks) > 1 {
			joint++
		}
	}
	t.Logf("explicit accepted SR subgroup reserve=%.9f; separate reserve=%.9f; joint solver contract=2000000.000000000; joint_SR_calls=%d", poolOnly, separate, joint)
	if joint != 0 || math.Abs(poolOnly-4000000) > 1e-7 || poolOnly != separate {
		t.Errorf("separate calculation moved")
	}
	*calls = nil
	together := run(true, true)
	joint = 0
	for _, c := range *calls {
		if vm20CallOf(t, c).set == "sr" && len(c.blocks) > 1 {
			joint++
		}
	}
	// One joint solve on each of the net and pre-reinsurance paths.
	if joint != 2 || together != 2000000 {
		t.Errorf("compatible subgroup: reserve=%v joint calls=%d", together, joint)
	}
}

func TestVM20SubgroupPartitionUsesExclusionGroups(t *testing.T) {
	for _, tc := range []struct {
		name           string
		sub, exclusion []string
		wantJoint      string
		wantNote       string
	}{
		{
			name: "across exclusion groups",
			sub:  []string{"ub", "wb", "tb"}, exclusion: []string{"ub", "wb"},
			wantJoint: "ub,wb",
			wantNote:  "Subgroup srpool spans exclusion test groups, so its stochastic reserve calculations follow those groups. The exc group contains blocks ub and wb. Block tb uses its own reserving category groups.",
		},
		{
			name: "inside a larger exclusion group",
			sub:  []string{"ub", "wb"}, exclusion: []string{"ub", "wb", "tb"},
			wantJoint: "tb,ub,wb",
			wantNote:  "Subgroup srpool contains blocks ub and wb. The stochastic reserve calculation uses the larger exclusion test group exc, which contains blocks ub, wb and tb.",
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
			var joint []string
			sawTermAlone := false
			for _, c := range *calls {
				if vm20CallOf(t, c).set != "sr" {
					continue
				}
				blocks := strings.Join(slices.Sorted(slices.Values(c.blocks)), ",")
				if len(c.blocks) > 1 {
					joint = append(joint, blocks)
				}
				sawTermAlone = sawTermAlone || blocks == "tb"
			}
			// The all-category stochastic solve uses the whole exclusion group
			// on the net and gross paths. Its category solves may also be joint.
			jointCount := 0
			for _, blocks := range joint {
				if blocks == tc.wantJoint {
					jointCount++
				}
			}
			if jointCount < 2 {
				t.Errorf("joint SR solves = %v, want %s on the net and gross paths", joint, tc.wantJoint)
			}
			if tc.name == "across exclusion groups" && (jointCount != len(joint) || !sawTermAlone) {
				t.Errorf("joint SR solves = %v, term block solved separately = %v", joint, sawTermAlone)
			}
			for _, lines := range [][]string{RunInformation(rep), vm20Out(t, rep, "us_stat/groups").Notes} {
				if count := strings.Count(strings.Join(lines, "\n"), tc.wantNote); count != 1 {
					t.Errorf("note occurs %d times, want once: %q", count, tc.wantNote)
				}
			}
		})
	}
}

// A block with no elected exclusion group is separate. A subgroup that
// matches its exclusion group needs no note.
func TestVM20SubgroupPartitionNotes(t *testing.T) {
	st := &projection.Structure{Blocks: []projection.Block{{Name: "A", Entity: "co"}, {Name: "B", Entity: "co"}, {Name: "C", Entity: "co"}}}
	for _, tc := range []struct {
		name    string
		sub, ex []reporting.BlockGroup
		count   int
	}{
		{name: "absent"},
		{name: "default groups", sub: []reporting.BlockGroup{{Name: "s", Blocks: []string{"A", "B"}}}, count: 1},
		{name: "same group", sub: []reporting.BlockGroup{{Name: "s", Blocks: []string{"A", "B"}}}, ex: []reporting.BlockGroup{{Name: "e", Blocks: []string{"A", "B"}}}},
		{name: "different groups", sub: []reporting.BlockGroup{{Name: "s", Blocks: []string{"A", "B"}}}, ex: []reporting.BlockGroup{{Name: "one", Blocks: []string{"A"}}, {Name: "two", Blocks: []string{"B"}}}, count: 1},
		{name: "three blocks", sub: []reporting.BlockGroup{{Name: "s", Blocks: []string{"A", "B", "C"}}}, count: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup := reporting.Setup{USStat: reporting.USStat{Chapters: map[string]reporting.ChapterChoices{"vm20": {Subgroups: tc.sub, ExclusionGroups: tc.ex}}}}
			got := subgroupPartitionNotes(setup, st, "vm20")
			if len(got) != tc.count {
				t.Fatalf("notes=%v want count %d", got, tc.count)
			}
			if tc.name == "three blocks" && got[0] != "Blocks A, B and C are in different exclusion test groups, so their stochastic reserves were calculated separately, not together." {
				t.Fatal(got)
			}
		})
	}
}
