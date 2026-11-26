package compile

import (
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

// US2b §4.1, §4.2, §7.4: VM-20 subgroups keep what the chapter's rule allows
// and say once what they left out. One spanning two blocks of one entity is
// kept; one naming a standalone block keeps the others; one naming two
// entities keeps the first entity's blocks; a block in two subgroups is the
// first's.
func TestVM20Subgroups(t *testing.T) {
	st := &projection.Structure{Entities: []projection.Entity{{Name: "a"}, {Name: "b"}}, Blocks: []projection.Block{
		{Name: "term_block", Entity: "a", Fungibility: projection.FungibilityPooled},
		{Name: "ul_block", Entity: "a", Fungibility: projection.FungibilityPooled},
		{Name: "funds", Entity: "a", Fungibility: projection.FungibilityStandalone},
		{Name: "b_block", Entity: "b", Fungibility: projection.FungibilityPooled},
		{Name: "x_block", Entity: "a", Fungibility: projection.FungibilityPooled},
	}}
	setup := reporting.Setup{Regime: "us_stat", USStat: reporting.USStat{Chapters: map[string]reporting.ChapterChoices{"vm20": {
		Subgroups: []reporting.BlockGroup{
			{Name: "life_pool", Blocks: []string{"term_block", "ul_block"}},
			{Name: "with_funds", Blocks: []string{"funds", "term_block"}},
			{Name: "two", Blocks: []string{"b_block", "x_block", "nope"}},
		},
		ExclusionGroups: []reporting.BlockGroup{{Name: "all", Blocks: []string{"funds", "term_block", "b_block"}}},
	}}}}
	kept, lines := GroupsOf(setup, st, "vm20", "subgroups")
	want := []reporting.BlockGroup{{Name: "life_pool", Blocks: []string{"term_block", "ul_block"}}, {Name: "with_funds", Blocks: []string{"funds"}}, {Name: "two", Blocks: []string{"b_block"}}}
	if len(kept) != len(want) {
		t.Fatalf("kept %+v", kept)
	}
	for i := range want {
		if kept[i].Name != want[i].Name || !slices.Equal(kept[i].Blocks, want[i].Blocks) {
			t.Errorf("subgroup %d: %+v, want %+v", i, kept[i], want[i])
		}
	}
	text := strings.Join(lines, "\n")
	for _, line := range []string{
		"Subgroup with_funds: term_block is already in Subgroup life_pool, so it is left out here.",
		"Subgroup two keeps the blocks of b: x_block is in a, so it is left out (a group lies within one entity).",
		"Subgroup two: nope is not a block of the model, so it is left out.",
	} {
		if !strings.Contains(text, line) {
			t.Errorf("no line %q in:\n%s", line, text)
		}
	}
	// A standalone block among others is left out of a subgroup, not of an
	// exclusion-test group; another entity's block is left out of either.
	setup.USStat.Chapters["vm20"] = reporting.ChapterChoices{Subgroups: []reporting.BlockGroup{{Name: "with_funds", Blocks: []string{"funds", "term_block", "ul_block"}}},
		ExclusionGroups: []reporting.BlockGroup{{Name: "all", Blocks: []string{"funds", "term_block", "b_block"}}}}
	kept, lines = GroupsOf(setup, st, "vm20", "subgroups")
	if len(kept) != 1 || !slices.Equal(kept[0].Blocks, []string{"term_block", "ul_block"}) || len(lines) != 1 ||
		lines[0] != "Subgroup with_funds: funds is a standalone block, which never offsets another, so it is left out and valued alone." {
		t.Errorf("standalone: %+v %q", kept, lines)
	}
	kept, lines = GroupsOf(setup, st, "vm20", "exclusion_groups")
	if len(kept) != 1 || !slices.Equal(kept[0].Blocks, []string{"funds", "term_block"}) || len(lines) != 1 || !strings.Contains(lines[0], "b_block is in b") {
		t.Errorf("exclusion groups: %+v %q", kept, lines)
	}
	// An entity another valuation holds: its blocks are left out.
	setup.HeldElsewhere = map[string]string{"a": "other"}
	if kept, lines = GroupsOf(setup, st, "vm20", "subgroups"); len(kept[0].Blocks) != 0 || len(lines) != 3 || !strings.Contains(lines[0], "which this valuation does not value") {
		t.Errorf("held elsewhere: %+v %q", kept, lines)
	}
	// Blank: no groups, no lines (each block alone).
	if kept, lines := GroupsOf(reporting.Setup{}, st, "vm20", "subgroups"); kept != nil || lines != nil {
		t.Errorf("blank: %+v %q", kept, lines)
	}
}
