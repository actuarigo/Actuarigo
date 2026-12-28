package gui

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// An entity's rename or removal follows into the initial surplus the
// statements files give by entity, in each file a projection or a
// valuation reads or extends: with the old name there the next run was
// refused.
func TestEntityEditsFollowInitialSurplus(t *testing.T) {
	const flowMap = "# statements\nformat_version: 2\nnier: 0.05\ninitial_surplus: {A: 100, B: 200} # by entity\n"
	const block = "format_version: 2\nnier: 0.05\ninitial_surplus:\n  A: 100 # A's\n  # B's own\n  B: 200\n"
	for name, c := range map[string]struct {
		text    string
		changes []entityChange
		want    map[string]float64
		has     []string
		also    string
	}{
		"rename, flow":  {flowMap, []entityChange{{Op: "rename_entity", Name: "A", To: "Ark"}}, map[string]float64{"Ark": 100, "B": 200}, []string{"# statements", "# by entity"}, "the initial surplus in the financial statements"},
		"rename, block": {block, []entityChange{{Op: "rename_entity", Name: "A", To: "Ark"}}, map[string]float64{"Ark": 100, "B": 200}, []string{"# A's", "# B's own"}, "the initial surplus in the financial statements"},
		"two swapped": {flowMap, []entityChange{{Op: "rename_entity", Name: "A", To: "T"}, {Op: "rename_entity", Name: "B", To: "A"}, {Op: "rename_entity", Name: "T", To: "B"}},
			map[string]float64{"B": 100, "A": 200}, []string{"# statements"}, ""},
		"remove":       {block, []entityChange{{Op: "remove_entity", Name: "B"}}, map[string]float64{"A": 100}, []string{"# A's"}, "The initial surplus given for B (200) is removed."},
		"remove, flow": {flowMap, []entityChange{{Op: "remove_entity", Name: "B"}}, map[string]float64{"A": 100}, []string{"# statements", "# by entity"}, "The initial surplus given for B (200) is removed."},
		"one takes the other's name": {flowMap, []entityChange{{Op: "rename_entity", Name: "B", To: "C"}, {Op: "rename_entity", Name: "A", To: "B"}},
			map[string]float64{"B": 100, "C": 200}, []string{"# statements"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir := entitiesModel(t)
			// p2 reads child.yaml, which extends base.yaml; p5 gives one number.
			write := func(rel, text string) {
				if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("base.yaml", c.text)
			write("child.yaml", "format_version: 2\nextends: base.yaml\nnier: 0.04\n")
			const plain = "format_version: 2\nnier: 0.05\ninitial_surplus: 50\n"
			write("plain.yaml", plain)
			for run, fin := range map[string]string{"projections/p2.yaml": "child.yaml", "projections/p5.yaml": "plain.yaml"} {
				write(run, fileText(t, dir, run)+"financials: ../"+fin+"\n")
			}
			_, plan, err := s.structureEditFiles(editsOf(t, s, c.changes...), nil)
			if err != nil {
				t.Fatal(err)
			}
			mustHave(t, "the plan", plan.Also, []string{c.also}, nil)
			if _, err := saveEntities(t, s, c.changes...); err != nil {
				t.Fatal(err)
			}
			text := fileText(t, dir, "base.yaml")
			mustHave(t, "base.yaml", text, c.has, nil)
			fin, err := financials.LoadConfig(filepath.Join(dir, "child.yaml"))
			if err != nil {
				t.Fatalf("%v\n%s", err, text)
			}
			if len(fin.InitialSurplusByEntity) != len(c.want) {
				t.Errorf("the surplus: %v, want %v", fin.InitialSurplusByEntity, c.want)
			}
			for e, x := range c.want {
				if fin.InitialSurplusByEntity[e] != x {
					t.Errorf("%s's surplus: %v, want %v\n%s", e, fin.InitialSurplusByEntity[e], x, text)
				}
			}
			if got := fileText(t, dir, "plain.yaml"); got != plain {
				t.Errorf("one number for the company was changed:\n%s", got)
			}
		})
	}
}

// Removing the only entity a file gives an amount for never brings back
// what the file under it says: one number for the company there is a
// surplus the projection was not reading. Amounts by entity there still
// count, as they did.
func TestRemovedSurplusLeavesTheBaseUnread(t *testing.T) {
	for name, c := range map[string]struct {
		under string
		total float64
		by    map[string]float64
	}{
		"one number under it":   {"initial_surplus: 1000\n", 0, nil},
		"by entity under it":    {"initial_surplus: {A: 100}\n", 100, map[string]float64{"A": 100}},
		"the entity under too":  {"initial_surplus: {B: 7}\n", 0, nil},
		"nothing under it":      {"", 0, nil},
		"a blank under it":      {"initial_surplus: ~\n", 0, nil},
		"one number two deeper": {"extends: deeper.yaml\n", 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir := entitiesModel(t)
			for rel, text := range map[string]string{
				"deeper.yaml":         "format_version: 2\nnier: 0.05\ninitial_surplus: 1000\n",
				"base.yaml":           "format_version: 2\nnier: 0.05\n" + c.under,
				"child.yaml":          "format_version: 2\nextends: base.yaml\ninitial_surplus: {B: 200} # B's\n",
				"projections/p2.yaml": fileText(t, dir, "projections/p2.yaml") + "financials: ../child.yaml\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := saveEntities(t, s, entityChange{Op: "remove_entity", Name: "B"}); err != nil {
				t.Fatal(err)
			}
			fin, err := financials.LoadConfig(filepath.Join(dir, "child.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if fin.InitialSurplus != c.total || !maps.Equal(fin.InitialSurplusByEntity, c.by) {
				t.Errorf("reads %v %v, want %v %v:\n%s", fin.InitialSurplus, fin.InitialSurplusByEntity, c.total, c.by, fileText(t, dir, "child.yaml"))
			}
		})
	}
}

// Windows line endings and the comments stay.
func TestSurplusRenameKeepsWindowsLines(t *testing.T) {
	const text = "nier: 0.05\r\ninitial_surplus:\r\n  A: 100 # A's\r\n  B: 200\r\n"
	got, err := surplusText([]byte(text), "initial_surplus", nil, []yamlx.Move{{From: "initial_surplus.A", To: "initial_surplus.Ark"}}, map[string]any{"Ark": 100, "B": 200})
	if want := strings.Replace(text, "  A: 100", "  Ark: 100", 1); err != nil || string(got) != want {
		t.Errorf("%v: %q, want %q", err, got, want)
	}
}

// So they do where an entity is removed.
func TestSurplusRemovalKeepsWindowsLines(t *testing.T) {
	const text = "nier: 0.05\r\ninitial_surplus:\r\n  A: 100 # A's\r\n  B: 200\r\nhorizon: ~\r\n"
	got, err := surplusText([]byte(text), "initial_surplus", []string{"B"}, nil, map[string]any{"A": 100})
	if want := strings.Replace(text, "  B: 200\r\n", "", 1); err != nil || string(got) != want {
		t.Errorf("%v: %q, want %q", err, got, want)
	}
}

// An amount removed is said as it was given, once for each amount the files
// give.
func TestRemovedSurplusSaysTheAmount(t *testing.T) {
	s, dir := entitiesModel(t)
	for rel, text := range map[string]string{
		"one.yaml":            "format_version: 2\nnier: 0.05\ninitial_surplus: {A: 100, B: 1250000}\n",
		"two.yaml":            "format_version: 2\nnier: 0.05\ninitial_surplus: {A: 100, B: 300.5}\n",
		"projections/p2.yaml": fileText(t, dir, "projections/p2.yaml") + "financials: ../one.yaml\n",
		"projections/p5.yaml": fileText(t, dir, "projections/p5.yaml") + "financials: ../two.yaml\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, plan, err := s.structureEditFiles(editsOf(t, s, entityChange{Op: "remove_entity", Name: "B"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	mustHave(t, "the plan", plan.Also, []string{"The initial surplus given for B (1,250,000 and 300.5) is removed."}, nil)
}

// A statements file only a valuation reads, named in its own file or in one
// that file extends.
func TestEntityEditsFollowAValuationsSurplus(t *testing.T) {
	for name, inherited := range map[string]bool{"its own": false, "from a base": true} {
		t.Run(name, func(t *testing.T) {
			s, dir := entitiesModel(t)
			files := map[string]string{
				"shared/own.yaml": "format_version: 2\nnier: 0.05\ninitial_surplus: {A: 100, B: 200}\n",
				"reporting.yaml":  fileText(t, dir, "reporting.yaml") + "financials: shared/own.yaml\n",
			}
			if inherited {
				// The path is relative to the file that gives it.
				files["shared/base.yaml"] = "financials: own.yaml\n"
				files["reporting.yaml"] = "extends: shared/base.yaml\n" + fileText(t, dir, "reporting.yaml")
			}
			if err := os.Mkdir(filepath.Join(dir, "shared"), 0o755); err != nil {
				t.Fatal(err)
			}
			for rel, text := range files {
				if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := saveEntities(t, s, entityChange{Op: "rename_entity", Name: "A", To: "Ark"}); err != nil {
				t.Fatal(err)
			}
			mustHave(t, "own.yaml", fileText(t, dir, "shared/own.yaml"), []string{"Ark: 100", "B: 200"}, []string{"A: 100"})
		})
	}
}

// editsOf are the renames and removals the changes make, saving nothing.
func editsOf(t *testing.T, s *Server, changes ...entityChange) []entityEdit {
	t.Helper()
	docs := readStructure(t, s).Documents
	var edits []entityEdit
	for _, ch := range changes {
		r := entityChangeOn(t, s, docs, ch)
		docs, edits = r.Documents, append(edits, r.Edits...)
	}
	return edits
}
