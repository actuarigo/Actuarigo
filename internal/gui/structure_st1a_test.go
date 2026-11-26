package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// ST1a: the structure API reads back the group and each entity's
// jurisdiction.
func TestStructureGroupAndJurisdictionReadback(t *testing.T) {
	s, dir := structureServer(t)
	if err := os.WriteFile(filepath.Join(dir, "entities.yaml"), []byte("group: {name: holdco, label: HoldCo}\nentities:\n  - {name: company, jurisdiction: Bermuda}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	if err := os.WriteFile(p, append(raw, []byte("structure: {entities: entities.yaml}\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	v := readStructure(t, s)
	if v.Group == nil || v.Group.Name != "holdco" || v.Group.Label != "HoldCo" {
		t.Errorf("group %+v", v.Group)
	}
	if len(v.Entities) != 1 || v.Entities[0].Jurisdiction != "Bermuda" {
		t.Errorf("entities %+v", v.Entities)
	}
	// No group: none is sent.
	if err := os.WriteFile(filepath.Join(dir, "entities.yaml"), []byte("entities:\n  - {name: company}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v = readStructure(t, s); v.Group != nil {
		t.Errorf("group %+v", v.Group)
	}
}

// ST1a: with two entities and no blocks file, every product is in no entity:
// the page lists them as unassigned, the model's findings warn and nothing
// stops a run, and the built block is not offered as a row of the blocks
// file (saving it would name no entity).
func TestStructureInNoEntityReadback(t *testing.T) {
	s, dir := structureServer(t)
	if err := os.WriteFile(filepath.Join(dir, "entities.yaml"), []byte("entities:\n  - {name: a}\n  - {name: b}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	if err := os.WriteFile(p, append(raw, []byte("structure: {entities: entities.yaml}\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	v := readStructure(t, s)
	if len(v.UnassignedLines) != 3 {
		t.Errorf("unassigned lines %v", v.UnassignedLines)
	}
	if len(v.Blocks) != 1 || v.Blocks[0].Entity != "" || v.Blocks[0].Source != projection.LinesUnassigned {
		t.Errorf("blocks %+v", v.Blocks)
	}
	if rows := v.Documents["blocks"]["blocks"].([]any); len(rows) != 0 {
		t.Errorf("built block offered as a file row: %v", rows)
	}
	if v.StopNote != "" {
		t.Errorf("stop note %q", v.StopNote)
	}
	warned := false
	for _, f := range v.Findings {
		if f.Level == "error" {
			t.Errorf("error finding %+v", f)
		}
		if f.Level == "warn" && strings.Contains(f.Text, "is in no entity: projections run it, valuations leave it out") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("findings %+v", v.Findings)
	}
}
