package projection

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const structureBase = `valuation_date: 2026-09-30
horizon_years: 5
time_step: monthly
lines_of_business:
  - {name: deal7_wl, product: whole_life, inforce: a.csv, inforce_layout: l.yaml, assumptions: x.yaml}
  - {name: deal7_term, product: term, inforce: b.csv, inforce_layout: l.yaml, assumptions: x.yaml}
  - {name: other, product: term, inforce: c.csv, inforce_layout: l.yaml, assumptions: x.yaml}
asset_portfolios:
  - {name: tr07, classes: [], assumptions: pa.yaml}
  - {name: main, classes: [], assumptions: pa.yaml}
asset_strategies:
  - {name: tr07_reinvest, file: s.yaml}
`

// structureModel writes the base projection with the structure block and
// the named files, and loads it.
func structureModel(t *testing.T, block string, files map[string]string) (Settings, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "structure"), 0o755); err != nil {
		t.Fatal(err)
	}
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(dir, "structure", n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(structureBase+block), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadSettings(p)
}

func TestStructureDefaults(t *testing.T) {
	s, err := structureModel(t, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	st := s.Structure
	if st == nil || st.Declared {
		t.Fatalf("want undeclared defaults, got %+v", st)
	}
	if len(st.Entities) != 1 || st.Entities[0].Name != "company" || st.Entities[0].YearEnd != "12-31" || st.Entities[0].Currency != "" {
		t.Errorf("entities %+v", st.Entities)
	}
	if len(st.Segments) != 1 || st.Segments[0].Name != "general" || len(st.Segments[0].Portfolios) != 2 {
		t.Errorf("segments %+v", st.Segments)
	}
	if len(st.Blocks) != 1 {
		t.Fatalf("blocks %+v", st.Blocks)
	}
	b := st.Blocks[0]
	if b.Name != "general" || b.Fungibility != "pooled" || b.Segment != "general" || len(b.Lines) != 3 || b.LinesFrom != "default" {
		t.Errorf("block %+v", b)
	}
	if st.BlockOf("other") != &st.Blocks[0] || st.BlockOf("nope") != nil {
		t.Error("BlockOf")
	}
	if g := st.SegmentOf("tr07"); len(g) != 1 || g[0].Name != "general" {
		t.Error("SegmentOf")
	}
	if e := st.EntityOf(&st.Blocks[0]); e == nil || e.Name != "company" {
		t.Error("EntityOf")
	}
}

const fullStructure = "structure: {entities: structure/entities.yaml, blocks: structure/blocks.yaml, segments: structure/segments.yaml}\n"

var fullFiles = map[string]string{
	"entities.yaml": "format_version: 1\nentities:\n  - {name: re_bm, label: Reinsurer A Ltd, year_end: 06-30, currency: USD}\n",
	"segments.yaml": "format_version: 1\nsegments:\n  - {name: trust_tr07, entity: re_bm, portfolios: [tr07], opening_cash: 2500000}\n",
	"blocks.yaml": "format_version: 1\nblocks:\n  - {name: deal7, entity: re_bm, fungibility: standalone, segment: trust_tr07, strategy: tr07_reinvest, lines: [deal7_wl, deal7_term]}\n",
}

func TestStructureDeclared(t *testing.T) {
	s, err := structureModel(t, fullStructure, fullFiles)
	if err != nil {
		t.Fatal(err)
	}
	st := s.Structure
	if !st.Declared || st.Entities[0].Label != "Reinsurer A Ltd" || st.Entities[0].YearEnd != "06-30" || st.Entities[0].Currency != "USD" {
		t.Errorf("%+v", st.Entities)
	}
	// Leftovers: the line `other` and the portfolio `main` fall to defaults.
	if len(st.Blocks) != 2 || st.Blocks[0].LinesFrom != "set here" || st.Blocks[1].LinesFrom != "default" || st.Blocks[1].Lines[0] != "other" {
		t.Errorf("blocks %+v", st.Blocks)
	}
	if len(st.Segments) != 2 || st.Segments[0].OpeningCash != 2500000 || st.Segments[1].Portfolios[0] != "main" || st.Segments[1].Entity != "re_bm" {
		t.Errorf("segments %+v", st.Segments)
	}
	if e := st.EntityOf(st.BlockOf("deal7_wl")); e == nil || e.Name != "re_bm" {
		t.Error("EntityOf")
	}
}

func withFile(files map[string]string, name, content string) map[string]string {
	out := map[string]string{}
	for k, v := range files {
		out[k] = v
	}
	out[name] = content
	return out
}

func TestStructureChecks(t *testing.T) {
	ent := func(body string) string { return "format_version: 1\nentities:\n" + body }
	cases := []struct {
		name, block string
		files       map[string]string
		want        []string
	}{
		{"duplicate entity", fullStructure, withFile(fullFiles, "entities.yaml", ent("  - {name: a}\n  - {name: a}\n")), []string{`entity name "a" is used twice`}},
		{"bad name", fullStructure, withFile(fullFiles, "entities.yaml", ent("  - {name: \"a b\"}\n")), []string{"may use only letters"}},
		{"leap day", fullStructure, withFile(fullFiles, "entities.yaml", ent("  - {name: re_bm, year_end: 02-29}\n")), []string{"02-29 is not allowed"}},
		{"bad year end", fullStructure, withFile(fullFiles, "entities.yaml", ent("  - {name: re_bm, year_end: 13-01}\n")), []string{"year_end"}},
		{"unknown entity", fullStructure, withFile(fullFiles, "segments.yaml", "segments:\n  - {name: s, entity: nope, portfolios: [tr07]}\n"), []string{`entity "nope" is not one of the entities`}},
		{"segment other entity", fullStructure, map[string]string{
			"entities.yaml": ent("  - {name: a}\n  - {name: b}\n"),
			"segments.yaml": "segments:\n  - {name: s, entity: a, portfolios: [tr07, main]}\n",
			"blocks.yaml":   "blocks:\n  - {name: k, entity: b, fungibility: pooled, segment: s}\n  - {name: g, entity: a, fungibility: pooled, lines: [deal7_wl, deal7_term, other]}\n"},
			[]string{"a block's segment is in the same entity"}},
		{"unknown line", fullStructure, withFile(fullFiles, "blocks.yaml", "blocks:\n  - {name: d, entity: re_bm, fungibility: pooled, lines: [ghost]}\n"), []string{`line "ghost" is not one of the model's lines_of_business`}},
		{"line in two blocks", fullStructure, withFile(fullFiles, "blocks.yaml", "blocks:\n  - {name: deal7, entity: re_bm, fungibility: pooled, lines: [deal7_wl]}\n  - {name: general, entity: re_bm, fungibility: pooled, lines: [deal7_wl, other]}\n"),
			[]string{"line deal7_wl is in blocks deal7 and general: a line is in exactly one block"}},
		{"unknown portfolio", fullStructure, withFile(fullFiles, "segments.yaml", "segments:\n  - {name: s, entity: re_bm, portfolios: [ghost]}\n"), []string{`portfolio "ghost" is not one of the model's asset_portfolios`}},
		{"portfolio in two segments", fullStructure, withFile(fullFiles, "segments.yaml", "segments:\n  - {name: s1, entity: re_bm, portfolios: [tr07], where: {segment: a}}\n  - {name: s2, entity: re_bm, portfolios: [tr07]}\n"),
			[]string{"portfolio tr07 is in segments s1 and s2", "s2 has none"}},
		{"unknown strategy", fullStructure, withFile(fullFiles, "blocks.yaml", "blocks:\n  - {name: d, entity: re_bm, fungibility: pooled, strategy: ghost}\n"), []string{`strategy "ghost" is not one of the model's asset_strategies`}},
		{"fungibility missing", fullStructure, withFile(fullFiles, "blocks.yaml", "blocks:\n  - {name: d, entity: re_bm}\n"), []string{"fungibility"}},
		{"fungibility bad", fullStructure, withFile(fullFiles, "blocks.yaml", "blocks:\n  - {name: d, entity: re_bm, fungibility: hook}\n"), []string{"fungibility"}},
		{"opening cash on pooled", fullStructure, withFile(fullFiles, "blocks.yaml", "blocks:\n  - {name: d, entity: re_bm, fungibility: pooled, segment: trust_tr07}\n"), []string{"opening_cash, which only a standalone block reads"}},
		{"unknown key", fullStructure, withFile(fullFiles, "entities.yaml", ent("  - {name: a, colour: red}\n")), []string{"colour"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := structureModel(t, c.block, c.files)
			if err == nil {
				t.Fatal("want an error")
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
		})
	}
}

func TestStructureCollectsErrors(t *testing.T) {
	_, err := structureModel(t, fullStructure, map[string]string{
		"entities.yaml": "entities:\n  - {name: a, year_end: 02-29}\n",
		"segments.yaml": "segments:\n  - {name: s, entity: a, portfolios: [ghost]}\n",
		"blocks.yaml":   "blocks:\n  - {name: b, entity: a, fungibility: pooled, lines: [ghost]}\n"})
	if err == nil || !strings.Contains(err.Error(), "02-29") || !strings.Contains(err.Error(), `"ghost" is not one of the model's asset_portfolios`) || !strings.Contains(err.Error(), `"ghost" is not one of the model's lines_of_business`) {
		t.Errorf("want all three errors, got %v", err)
	}
}

func TestStructureEntitiesOnly(t *testing.T) {
	s, err := structureModel(t, "structure: {entities: structure/entities.yaml}\n", map[string]string{"entities.yaml": "entities:\n  - {name: re_bm}\n"})
	if err != nil {
		t.Fatal(err)
	}
	st := s.Structure
	if !st.Declared || len(st.Blocks) != 1 || st.Blocks[0].Entity != "re_bm" || st.Blocks[0].LinesFrom != "default" || len(st.Blocks[0].Lines) != 3 ||
		len(st.Segments) != 1 || st.Segments[0].Entity != "re_bm" || st.Blocks[0].Segment != "general" {
		t.Errorf("%+v", st)
	}
}

func TestStructureExtends(t *testing.T) {
	files := withFile(fullFiles, "base.yaml", "format_version: 1\nblocks:\n  - {name: deal7, entity: re_bm, fungibility: standalone, segment: trust_tr07, lines: [deal7_wl]}\n")
	files["blocks.yaml"] = "format_version: 1\nextends: base.yaml\nblocks:\n  - {name: deal7, entity: re_bm, fungibility: standalone, segment: trust_tr07, lines: [deal7_wl]}\n  - {name: deal8, entity: re_bm, fungibility: pooled, lines: [deal7_term]}\n"
	s, err := structureModel(t, fullStructure, files)
	if err != nil {
		t.Fatal(err)
	}
	// deal7, deal8, and the default block for `other`.
	if len(s.Structure.Blocks) != 3 || s.Structure.Blocks[1].Name != "deal8" {
		t.Errorf("%+v", s.Structure.Blocks)
	}
}
