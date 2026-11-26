package projection

import (
	"slices"
	"testing"
)

// ST1a: with two or more entities, the lines and portfolios no declared
// block or segment holds are in the built unassigned block and segment, in
// no entity, and the model loads.

const twoEntities = "format_version: 1\nentities:\n  - {name: a}\n  - {name: b}\n"

func TestStructureUnassigned(t *testing.T) {
	s, err := structureModel(t, fullStructure, map[string]string{
		"entities.yaml": twoEntities,
		"segments.yaml": "format_version: 1\nsegments:\n  - {name: sa, entity: a, portfolios: [tr07]}\n",
		"blocks.yaml":   "format_version: 1\nblocks:\n  - {name: ba, entity: a, fungibility: pooled, segment: sa, lines: [deal7_wl, deal7_term]}\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	st := s.Structure
	b := st.BlockOf("other")
	if b == nil || b.Name != UnassignedBlock || b.Entity != "" || !b.InNoEntity() || b.Fungibility != FungibilityPooled ||
		b.LinesFrom != LinesUnassigned || b.Segment != UnassignedSegment || !slices.Equal(b.Lines, []string{"other"}) {
		t.Errorf("unassigned block %+v", b)
	}
	if st.EntityOf(b) != nil {
		t.Error("EntityOf the unassigned block")
	}
	g := st.SegmentOf("main")
	if len(g) != 1 || g[0].Name != UnassignedSegment || g[0].Entity != "" || !g[0].Default {
		t.Errorf("main's segments %+v", g)
	}
	if st.BlockOf("deal7_wl").InNoEntity() {
		t.Error("a declared block is in no entity")
	}
}

// With no blocks or segments file, everything is unassigned; with every
// portfolio in a segment, the unassigned block has no segment.
func TestStructureUnassignedNoFiles(t *testing.T) {
	s, err := structureModel(t, "structure: {entities: structure/entities.yaml}\n", map[string]string{"entities.yaml": twoEntities})
	if err != nil {
		t.Fatal(err)
	}
	st := s.Structure
	if len(st.Blocks) != 1 || st.Blocks[0].Name != UnassignedBlock || len(st.Blocks[0].Lines) != 3 || st.Blocks[0].Segment != UnassignedSegment {
		t.Errorf("blocks %+v", st.Blocks)
	}
	if len(st.Segments) != 1 || st.Segments[0].Name != UnassignedSegment || len(st.Segments[0].Portfolios) != 2 {
		t.Errorf("segments %+v", st.Segments)
	}
	s, err = structureModel(t, "structure: {entities: structure/entities.yaml, segments: structure/segments.yaml}\n", map[string]string{
		"entities.yaml": twoEntities,
		"segments.yaml": "format_version: 1\nsegments:\n  - {name: sa, entity: a, portfolios: [tr07, main]}\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if b := s.Structure.BlockOf("other"); b == nil || b.Name != UnassignedBlock || b.Segment != "" {
		t.Errorf("block %+v", b)
	}
}

// A user's own block and segment named unassigned keep the name: the built
// ones are unassigned_default.
func TestStructureUnassignedNameTaken(t *testing.T) {
	s, err := structureModel(t, fullStructure, map[string]string{
		"entities.yaml": twoEntities,
		"segments.yaml": "format_version: 1\nsegments:\n  - {name: unassigned, entity: a, portfolios: [tr07]}\n",
		"blocks.yaml":   "format_version: 1\nblocks:\n  - {name: unassigned, entity: a, fungibility: pooled, segment: unassigned, lines: [deal7_wl]}\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	st := s.Structure
	if b := st.BlockOf("deal7_wl"); b.Name != "unassigned" || b.Entity != "a" {
		t.Errorf("own block %+v", b)
	}
	if b := st.BlockOf("other"); b == nil || b.Name != "unassigned_default" || !b.InNoEntity() || b.Segment != "unassigned_default" {
		t.Errorf("built block %+v", b)
	}
	if g := st.SegmentOf("main"); len(g) != 1 || g[0].Name != "unassigned_default" {
		t.Errorf("built segment %+v", g)
	}
}

// One entity: loose lines and portfolios are in the general block and
// segment of that entity, as before.
func TestStructureOneEntityUnchanged(t *testing.T) {
	s, err := structureModel(t, fullStructure, fullFiles)
	if err != nil {
		t.Fatal(err)
	}
	if b := s.Structure.BlockOf("other"); b == nil || b.Name != DefaultBlock || b.Entity != "re_bm" || b.LinesFrom != LinesDefault {
		t.Errorf("block %+v", b)
	}
}
