package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// modelLoads fails unless the model loads through the engine's loader.
func modelLoads(t *testing.T, dir, after string) {
	t.Helper()
	if _, err := projection.LoadSettings(filepath.Join(dir, "projection.yaml")); err != nil {
		t.Fatalf("%s: the model does not load: %v", after, err)
	}
}

// Adding a second entity moves nothing: on a model with no structure
// files, or with only a blocks file, every product and portfolio stays in
// the entity it was in (the defaults a one-entity model reads are written
// with the save).
func TestAddEntityMovesNothing(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"no structure files": nil,
		"a blocks file only": {"blocks": "blocks:\n  - {name: annuities, entity: company, fungibility: pooled, lines: [fda]}\n"},
	} {
		s, dir := mappingServer(t, files)
		before := mappingText(readStructure(t, s).Rows)
		if strings.Contains(before, " /") {
			t.Fatalf("%s: an item starts in no entity: %s", name, before)
		}
		if _, err := saveEntities(t, s, entityChange{Op: "add_entity", Name: "us"}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		modelLoads(t, dir, name)
		after := readStructure(t, s)
		for _, r := range after.Rows {
			if r.Entity != "company" {
				t.Errorf("%s: %s %s is in entity %q after a second entity is added (before: %s)", name, r.Kind, r.Item, r.Entity, before)
			}
		}
		if len(after.EntitiesView.Entities) != 2 {
			t.Errorf("%s: entities %+v", name, after.EntitiesView.Entities)
		}
	}
}

// An import naming a new entity keeps every other item where it was, and
// the model loads; a row giving a new entity or block a name the loader
// refuses is skipped and counted.
func TestMappingImportNewEntity(t *testing.T) {
	s, dir := mappingServer(t, nil)
	p := filepath.Join(dir, "mapping.csv")
	os.WriteFile(p, []byte("item,kind,entity,block\nterm,product,us,\nspia,product,New Co,\nfda,product,company,my block!\n"), 0o644)
	v := postMapping(t, s, map[string]any{"documents": readStructure(t, s).Documents, "csv": p})
	if v.Note != "2 rows were skipped: 2 give a new entity or block a name that is not letters, digits, _ and -." {
		t.Errorf("note %q", v.Note)
	}
	after := saveMapping(t, s, v) // fails unless the engine reads the rows the import said
	modelLoads(t, dir, "the import")
	for _, r := range after.Rows {
		want := "company"
		if r.Item == "term" {
			want = "us"
		}
		if r.Entity != want {
			t.Errorf("%s %s is in entity %q, want %q", r.Kind, r.Item, r.Entity, want)
		}
	}
}

// Removing one of two entities leaves a model of one entity, which holds
// everything: the save's plan says what moves, before anything is written.
func TestRemoveEntityLeavingOneSaysWhatMoves(t *testing.T) {
	s, _ := entitiesModel(t)
	docs := readStructure(t, s).Documents
	r := entityChangeOn(t, s, docs, entityChange{Op: "remove_entity", Name: "B"})
	body, _ := json.Marshal(map[string]any{"documents": map[string]any{"entities": r.Documents["entities"], "blocks": r.Documents["blocks"]}, "edits": r.Edits, "dry": true})
	v, err := s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body)))
	if err != nil {
		t.Fatal(err)
	}
	plan := v.(structureResponse).Plan
	if plan == nil || !strings.Contains(plan.Also, "fda moves to A, the one entity left, and its valuations then include it.") {
		t.Fatalf("plan %+v", plan)
	}
	// A rename moves nothing and says nothing of the kind.
	r = entityChangeOn(t, s, docs, entityChange{Op: "rename_entity", Name: "B", To: "Bee2"})
	body, _ = json.Marshal(map[string]any{"documents": map[string]any{"entities": r.Documents["entities"], "blocks": r.Documents["blocks"]}, "edits": r.Edits, "dry": true})
	if v, err = s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body))); err != nil || strings.Contains(v.(structureResponse).Plan.Also, "moves to") {
		t.Errorf("a rename: %v %+v", err, v)
	}
}

// The page's own changes leave a model that loads: a block moved to
// another entity leaves a pool another block shares rather than taking it
// along, and the group takes no pool's name.
func TestEntitiesChangesKeepTheModelLoading(t *testing.T) {
	s, dir := mappingServer(t, map[string]string{
		"entities": "entities:\n  - {name: A}\n  - {name: B}\n",
		"blocks": "blocks:\n  - {name: a1, entity: A, fungibility: pooled, segment: s1, lines: [fda]}\n" +
			"  - {name: a2, entity: A, fungibility: pooled, segment: s1, lines: [spia]}\n  - {name: a3, entity: A, fungibility: pooled, segment: fund, lines: [term]}\n",
		"segments": "segments:\n  - {name: s1, entity: A, portfolios: [pa]}\n  - {name: fund, entity: A, portfolios: [pb]}\n",
	})
	modelLoads(t, dir, "the fixture")
	if _, err := saveEntities(t, s, entityChange{Op: "set_block", Name: "a1", Field: "entity", Value: "B"}); err != nil {
		t.Fatal(err)
	}
	modelLoads(t, dir, "moving a1, which shares s1 with a2, to B")
	blocks := fileText(t, dir, "blocks.yaml")
	if !strings.Contains(blocks, "name: a2, entity: A, fungibility: pooled, segment: s1") || strings.Contains(fileText(t, dir, "segments.yaml"), "name: s1, entity: B") {
		t.Errorf("s1 left a2:\n%s", blocks)
	}
	// A block alone on its pool takes it along, as before.
	if _, err := saveEntities(t, s, entityChange{Op: "set_block", Name: "a3", Field: "entity", Value: "B"}); err != nil {
		t.Fatal(err)
	}
	modelLoads(t, dir, "moving a3 with its own pool")
	if !strings.Contains(fileText(t, dir, "segments.yaml"), "name: fund, entity: B") {
		t.Errorf("fund did not move with a3:\n%s", fileText(t, dir, "segments.yaml"))
	}
	docs := readStructure(t, s).Documents
	body, _ := json.Marshal(map[string]any{"documents": docs, "change": entityChange{Op: "group", Name: "fund"}})
	if _, err := s.postStructureEntities(httptest.NewRequest("POST", "/api/structure/entities", bytes.NewReader(body))); err == nil || !strings.Contains(err.Error(), "fund is already the name of a pool of assets") {
		t.Errorf("a group named as a pool: %v", err)
	}
}

// Unassigning a product's in-force file leaves a projection on an entity
// or block as it is: no lines: is written beside entities: or blocks:
// (the union would run other entities' products, and the selection would
// stop following Structure › Mapping). A projection of every line still
// names the others.
func TestUnassignLeavesStructureSelections(t *testing.T) {
	s, dir := entitiesModel(t)
	byEntity := "projection: ../projection.yaml\nentities: [B]\nout: ../../output/byentity\n"
	everything := "projection: ../projection.yaml\nout: ../../output/all\n"
	os.WriteFile(filepath.Join(dir, "projections/byentity.yaml"), []byte(byEntity), 0o644)
	os.WriteFile(filepath.Join(dir, "projections/all.yaml"), []byte(everything), 0o644)
	p5 := fileText(t, dir, "projections/p5.yaml") // blocks: [a1, b1]
	plan := removeP(t, s, removeReq{Kind: "inforce", Name: "term"})
	if len(plan.Refused) != 0 {
		t.Fatalf("refused: %v", plan.Refused)
	}
	if got := fileText(t, dir, "projections/byentity.yaml"); got != byEntity {
		t.Errorf("the entity projection was rewritten:\n%s", got)
	}
	if got := fileText(t, dir, "projections/p5.yaml"); got != p5 {
		t.Errorf("the block projection was rewritten:\n%s", got)
	}
	if got := fileText(t, dir, "projections/all.yaml"); !strings.Contains(got, "lines:") || strings.Contains(got, "term") {
		t.Errorf("the projection of every line does not name the others:\n%s", got)
	}
}
