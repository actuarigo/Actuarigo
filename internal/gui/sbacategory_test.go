package gui

import (
	"encoding/json"
	"strings"
	"testing"
)

// The File formats wizard offers the SBA category only with reporting on,
// like the other SBA controls; its choices read in plain words.
func TestSBACategoryGatedAndInWords(t *testing.T) {
	offers := func(s *Server) bool {
		t.Helper()
		res, err := s.layoutCatalogues(nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(res)
		var v struct {
			Catalogues []struct {
				Fields []struct{ Name string }
			}
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		for _, c := range v.Catalogues {
			for _, f := range c.Fields {
				if f.Name == "sba_category" {
					return true
				}
			}
		}
		return false
	}
	off, _ := projectionsModel(t)
	if offers(off) {
		t.Error("the wizard offers the SBA category with reporting off")
	}
	on, _ := structureServer(t)
	if !offers(on) {
		t.Error("the wizard does not offer the SBA category with reporting on")
	}
	for _, c := range sbaCategoryChoices() {
		if c.Label == "" || strings.Contains(c.Label, "_") || c.Label[:1] != strings.ToUpper(c.Label[:1]) {
			t.Errorf("SBA category %q reads %q", c.ID, c.Label)
		}
	}
	if got := sbaCategoryWord("not_eligible"); got != "Not eligible" {
		t.Errorf("not_eligible reads %q", got)
	}
}
