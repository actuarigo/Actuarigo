package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// A change to what a signed close's results are named by (a block or an
// entity renamed or removed, a product put in another block) is said before
// it is saved, for the valuations that cover it; nothing else is.
func TestStructureWarnsOfASignedClose(t *testing.T) {
	const warned = "Valuation v has a signed close."
	entities := func(changes ...entityChange) func(*testing.T, *Server) (map[string]map[string]any, []entityEdit) {
		return func(t *testing.T, s *Server) (map[string]map[string]any, []entityEdit) {
			docs := readStructure(t, s).Documents
			var edits []entityEdit
			for _, ch := range changes {
				r := entityChangeOn(t, s, docs, ch)
				docs, edits = r.Documents, append(edits, r.Edits...)
			}
			return docs, edits
		}
	}
	mapping := func(ch mappingChange) func(*testing.T, *Server) (map[string]map[string]any, []entityEdit) {
		return func(t *testing.T, s *Server) (map[string]map[string]any, []entityEdit) {
			body, _ := json.Marshal(map[string]any{"changes": []mappingChange{ch}})
			v, err := s.postStructureMapping(httptest.NewRequest("POST", "/api/structure/mapping", bytes.NewReader(body)))
			if err != nil {
				t.Fatal(err)
			}
			return v.(structureResponse).Documents, nil
		}
	}
	for name, c := range map[string]struct {
		covers   string // the valuation's entities
		unsigned bool
		change   func(*testing.T, *Server) (map[string]map[string]any, []entityEdit)
		warns    bool
	}{
		"block renamed":            {"[A, B]", false, entities(entityChange{Op: "rename_block", Name: "a1", To: "a2"}), true},
		"entity renamed":           {"[A, B]", false, entities(entityChange{Op: "rename_entity", Name: "A", To: "Ark"}), true},
		"block removed":            {"[A, B]", false, entities(entityChange{Op: "remove_block", Name: "a1"}), true},
		"product moved":            {"[A, B]", false, mapping(mappingChange{Item: "term", Kind: mapProduct, Entity: "A"}), true},
		"product moved to another": {"[A]", false, mapping(mappingChange{Item: "term", Kind: mapProduct, Entity: "B", Block: "b1"}), true},
		"two blocks swapped":       {"[A, B]", false, entities(entityChange{Op: "rename_block", Name: "a1", To: "t"}, entityChange{Op: "rename_block", Name: "b1", To: "a1"}, entityChange{Op: "rename_block", Name: "t", To: "b1"}), true},
		"of an entity not covered": {"[B]", false, entities(entityChange{Op: "rename_block", Name: "a1", To: "a2"}), false},
		"product moved into it":    {"[B]", false, mapping(mappingChange{Item: "term", Kind: mapProduct, Entity: "B", Block: "b1"}), true},
		"block renamed and back":   {"[A, B]", false, entities(entityChange{Op: "rename_block", Name: "a1", To: "a2"}, entityChange{Op: "rename_block", Name: "a2", To: "a1"}), false},
		"entity renamed and back":  {"[A, B]", false, entities(entityChange{Op: "rename_entity", Name: "A", To: "Ark"}, entityChange{Op: "rename_entity", Name: "Ark", To: "A"}), false},
		"no signed close":          {"[A, B]", true, entities(entityChange{Op: "rename_block", Name: "a1", To: "a2"}), false},
		"a jurisdiction":           {"[A, B]", false, entities(jurisdictionOfA), false},
		"an entity added":          {"[A, B]", false, entities(entityChange{Op: "add_entity", Name: "C"}), false},
		"a block added":            {"[A, B]", false, entities(entityChange{Op: "add_block", Name: "a3", Entity: "A"}), false},
		"a portfolio's block":      {"[A, B]", false, mapping(mappingChange{Item: "pa", Kind: mapPortfolio, Entity: "A", Block: "a1"}), false},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir := entitiesModel(t)
			write := func(rel, text string) {
				p := filepath.Join(dir, rel)
				os.MkdirAll(filepath.Dir(p), 0o755)
				if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("reporting.yaml", strings.Replace(fileText(t, dir, "reporting.yaml"), "entities: [A, B] # covered", "basis: ifrs17\nentities: "+c.covers, 1))
			write("periods/2026-01-31/period.yaml", "format_version: 1\nvaluation: v\nvaluation_date: 2026-01-31\nprior: none\n")
			if !c.unsigned {
				write("periods/2026-01-31/SIGNED", strings.Repeat("a", 64)+"\n")
			}
			if idx, err := period.Scan(filepath.Join(dir, "periods")); err != nil || len(idx.Periods) != 1 || (idx.Periods[0].Signed == "") != c.unsigned {
				t.Fatalf("the close as written: %+v %v", idx, err)
			}
			docs, edits := c.change(t, s)
			body, _ := json.Marshal(map[string]any{"documents": docs, "edits": edits, "dry": true})
			v, err := s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body)))
			if err != nil {
				t.Fatal(err)
			}
			if also := v.(structureResponse).Plan.Also; strings.Contains(also, warned) != c.warns {
				t.Errorf("before saving the page says %q", also)
			}
		})
	}
}

// The warning says what its basis does, and stays true of a save that puts
// the names back as they were at the signed close: it never says to keep
// them as they are.
func TestSignedCloseWarningWords(t *testing.T) {
	const group, opening = "in groups of their own, and the next close may not be possible to sign.", "Where a product is in a different block, its opening balance stays with the block it was in."
	for basis, c := range map[string]struct{ says, not string }{"ifrs17": {group, opening}, "ebs": {opening, group}, "us_stat": {opening, group}} {
		t.Run(basis, func(t *testing.T) {
			s, dir := entitiesModel(t)
			for rel, text := range map[string]string{
				"reporting.yaml":                 "format_version: 1\nbasis: " + basis + "\ncloses: periods\nentities: [A, B]\n",
				"periods/2026-01-31/period.yaml": "format_version: 1\nvaluation: v\nvaluation_date: 2026-01-31\nprior: none\n",
				"periods/2026-01-31/SIGNED":      strings.Repeat("a", 64) + "\n",
			} {
				p := filepath.Join(dir, rel)
				os.MkdirAll(filepath.Dir(p), 0o755)
				if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for _, ch := range []entityChange{{Op: "rename_block", Name: "a1", To: "a2"}, {Op: "rename_block", Name: "a2", To: "a1"}} {
				r := entityChangeOn(t, s, readStructure(t, s).Documents, ch)
				body, _ := json.Marshal(map[string]any{"documents": r.Documents, "edits": r.Edits, "dry": true})
				v, err := s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body)))
				if err != nil {
					t.Fatal(err)
				}
				mustHave(t, ch.Name+" to "+ch.To, v.(structureResponse).Plan.Also, []string{"Valuation v has a signed close.", "the next close may not be possible to sign.", c.says, "Check that they match before the next close."}, []string{c.not, "as they are"})
				if _, err := saveEntities(t, s, ch); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	if got := signedCloseText([]string{"v", "w"}, opening); !strings.HasPrefix(got, "Valuations v and w have signed closes. The next close finds") {
		t.Errorf("two valuations: %q", got)
	}
}

// A valuation file a run refuses for something its page puts right (two
// exclusion test groups of one name) still has its signed closes: the
// warning shows.
func TestSignedCloseWarningOfAFileARunRefuses(t *testing.T) {
	for second, refused := range map[string]bool{"g2": false, "g1": true} {
		t.Run("groups g1 and "+second, func(t *testing.T) {
			s, dir := entitiesModel(t)
			for rel, text := range map[string]string{
				"reporting.yaml":                 "format_version: 1\nbasis: us_stat\ncloses: periods\nentities: [A, B]\nus_stat:\n  vm20:\n    exclusion_groups:\n      - {name: g1, blocks: [a1]}\n      - {name: " + second + ", blocks: [b1]}\n",
				"periods/2026-01-31/period.yaml": "format_version: 1\nvaluation: v\nvaluation_date: 2026-01-31\nprior: none\n",
				"periods/2026-01-31/SIGNED":      strings.Repeat("a", 64) + "\n",
			} {
				p := filepath.Join(dir, rel)
				os.MkdirAll(filepath.Dir(p), 0o755)
				if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := reporting.LoadSetup(filepath.Join(dir, "reporting.yaml"), "v"); (err != nil) != refused {
				t.Fatalf("a run reads the file: %v, want refused %v", err, refused)
			}
			r := entityChangeOn(t, s, readStructure(t, s).Documents, entityChange{Op: "rename_block", Name: "a1", To: "a2"})
			body, _ := json.Marshal(map[string]any{"documents": r.Documents, "edits": r.Edits, "dry": true})
			v, err := s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body)))
			if err != nil {
				t.Fatal(err)
			}
			mustHave(t, "the dialog", v.(structureResponse).Plan.Also, []string{"Valuation v has a signed close."}, nil)
		})
	}
}

var jurisdictionOfA = entityChange{Op: "set_entity", Name: "A", Field: "jurisdiction", Value: "US"}
