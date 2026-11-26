package projection

import (
	"encoding/json"
	"strings"
	"testing"
)

// ST1a: the entities file's group and an entity's jurisdiction.

func TestStructureGroupAndJurisdiction(t *testing.T) {
	files := withFile(fullFiles, "entities.yaml", "format_version: 1\ngroup: {name: holdco, label: HoldCo}\nentities:\n  - {name: re_bm, jurisdiction: \"  Bermuda \"}\n")
	s, err := structureModel(t, fullStructure, files)
	if err != nil {
		t.Fatal(err)
	}
	st := s.Structure
	if st.Group == nil || st.Group.Name != "holdco" || st.Group.Label != "HoldCo" {
		t.Errorf("group %+v", st.Group)
	}
	if st.Entities[0].Jurisdiction != "Bermuda" {
		t.Errorf("jurisdiction %q", st.Entities[0].Jurisdiction)
	}
	// The label defaults to the name.
	files = withFile(fullFiles, "entities.yaml", "format_version: 1\ngroup: {name: holdco}\nentities:\n  - {name: re_bm}\n")
	if s, err = structureModel(t, fullStructure, files); err != nil {
		t.Fatal(err)
	}
	if g := s.Structure.Group; g == nil || g.Label != "holdco" {
		t.Errorf("group %+v", g)
	}
}

// A model naming no group and no jurisdiction marshals as before: the
// reporting structure key over it does not move.
func TestStructureNoGroupJSONUnchanged(t *testing.T) {
	s, err := structureModel(t, fullStructure, fullFiles)
	if err != nil {
		t.Fatal(err)
	}
	if s.Structure.Group != nil {
		t.Errorf("group %+v", s.Structure.Group)
	}
	body, err := json.Marshal(s.Structure)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), `"Group"`) || strings.Contains(string(body), `"Jurisdiction"`) {
		t.Errorf("JSON names the new fields: %s", body)
	}
}

func TestStructureGroupChecks(t *testing.T) {
	ent := func(body string) map[string]string {
		return withFile(fullFiles, "entities.yaml", "format_version: 1\n"+body)
	}
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"group named as an entity", ent("group: {name: re_bm}\nentities:\n  - {name: re_bm}\n"), `group name "re_bm" is also the name of an entity`},
		{"group named as a block", ent("group: {name: deal7}\nentities:\n  - {name: re_bm}\n"), `group name "deal7" is also the name of a block`},
		{"group named as a segment", ent("group: {name: trust_tr07}\nentities:\n  - {name: re_bm}\n"), `group name "trust_tr07" is also the name of a segment`},
		{"bad group name", ent("group: {name: \"a b\"}\nentities:\n  - {name: re_bm}\n"), "group name \"a b\" may use only letters"},
		{"group without a name", ent("group: {label: HoldCo}\nentities:\n  - {name: re_bm}\n"), "structure.entities.group.name"},
		{"unknown group key", ent("group: {name: g, colour: red}\nentities:\n  - {name: re_bm}\n"), "colour"},
		{"long jurisdiction", ent("entities:\n  - {name: re_bm, jurisdiction: " + strings.Repeat("x", 101) + "}\n"), "jurisdiction"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := structureModel(t, fullStructure, c.files)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %v lacks %q", err, c.want)
			}
		})
	}
	// A built block never takes the group's name.
	files := map[string]string{"entities.yaml": "format_version: 1\ngroup: {name: general}\nentities:\n  - {name: re_bm}\n"}
	s, err := structureModel(t, "structure: {entities: structure/entities.yaml}\n", files)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Structure.Blocks) != 1 || s.Structure.Blocks[0].Name != "general_default" || s.Structure.Segments[0].Name != "general_default" {
		t.Errorf("blocks %+v segments %+v", s.Structure.Blocks, s.Structure.Segments)
	}
}
