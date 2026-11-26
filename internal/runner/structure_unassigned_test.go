package runner

import (
	"bytes"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// ST1a: with two entities, a line in no block is in no entity. The run
// runs; the structure says so in a warning, never an error; and the line's
// results are those of the same model with the line mapped.
func TestUnassignedLineRuns(t *testing.T) {
	mapped, _, err := icRun(t, map[string]string{"deal7.yaml": icPlainDeal}, "75.00", "reserves.yaml")
	if err != nil {
		t.Fatal(err)
	}
	loose, log, err := icRun(t, map[string]string{"deal7.yaml": icPlainDeal,
		"blocks.yaml": "format_version: 1\nblocks:\n  - {name: direct, entity: cedant, fungibility: pooled, lines: [whole_life]}\n"}, "75.00", "reserves.yaml")
	if err != nil {
		t.Fatalf("a line in no entity stops the run: %v\n%s", err, log)
	}
	a, b := sameDir(t, mapped), sameDir(t, loose)
	delete(a, "run_inputs.csv") // its files' modification times are the runs' own
	delete(b, "run_inputs.csv")
	var differ []string
	for f, w := range a {
		if g, ok := b[f]; !ok {
			t.Errorf("%s: not written with the line unassigned", f)
		} else if !bytes.Equal(w, g) {
			differ = append(differ, f)
		}
	}
	sort.Strings(differ)
	// Only the structure's own summary moves: wl_assumed's block is now the
	// unassigned one, in no entity, and out of re_bm and the consolidation.
	if strings.Join(differ, ",") != "structure_summary.csv" {
		t.Errorf("files that differ: %v", differ)
	}
	for f := range a {
		if strings.Contains(f, "wl_assumed") {
			if !bytes.Equal(a[f], b[f]) {
				t.Errorf("%s: the line's results moved", f)
			}
		}
	}
	rows := readCSV(t, filepath.Join(loose, "structure_summary.csv"))
	var blockRow []string
	for _, r := range rows {
		if r[0] == "block" && r[1] == projection.UnassignedBlock {
			blockRow = r
		}
		if r[0] == "entity" && r[1] == "re_bm" && r[4] != "" {
			t.Errorf("re_bm holds lines %q", r[4])
		}
		if r[0] == "consolidation" && strings.Contains(r[4], "wl_assumed") {
			t.Errorf("the consolidation holds wl_assumed: %v", r)
		}
	}
	if blockRow == nil || blockRow[2] != "" || blockRow[4] != "wl_assumed" {
		t.Errorf("unassigned block row %v in %v", blockRow, rows)
	}
}

func TestUnassignedFindingsWarnOnly(t *testing.T) {
	set, tr := structFixture()
	set.Structure.Declared = true
	set.Structure.Entities = []projection.Entity{{Name: "a"}, {Name: "b"}}
	set.Structure.Blocks = []projection.Block{
		{Name: "ba", Entity: "a", Fungibility: projection.FungibilityPooled, Lines: []string{"wl8"}, LinesFrom: projection.LinesSetHere},
		{Name: projection.UnassignedBlock, Fungibility: projection.FungibilityPooled, Segment: projection.UnassignedSegment, Lines: []string{"wl7", "wl9"}, LinesFrom: projection.LinesUnassigned},
	}
	set.Structure.Segments = []projection.Segment{{Name: projection.UnassignedSegment, Portfolios: []string{"gen", "tr07"}, Default: true}}
	delete(tr, "wl7") // no deal with assets
	st, fs := deriveStructure(set, tr, nil)
	for _, want := range []string{
		"line wl7 is in no entity: projections run it, valuations leave it out",
		"line wl9 is in no entity: projections run it, valuations leave it out",
		"portfolio gen is in no entity: projections run it, valuations leave it out",
	} {
		if !hasFinding(fs, FindingWarn, want) {
			t.Errorf("no warning %q in %+v", want, fs)
		}
	}
	for _, f := range fs {
		if f.Level == FindingError {
			t.Errorf("error finding %+v", f)
		}
	}
	if err := structureFailure(set, nil, fs); err != nil {
		t.Errorf("the run fails: %v", err)
	}
	if b := st.BlockOf("wl7"); b == nil || b.Name != projection.UnassignedBlock || !b.InNoEntity() || b.LinesFrom != projection.LinesUnassigned {
		t.Errorf("wl7's block %+v", b)
	}
}

// sameDir is the CSVs of an icRun output folder with the run's own folder
// and the projection file's SHA-256 (which hold that folder's path) written
// as DIR and SHA, so two runs in two folders compare.
func sameDir(t *testing.T, out string) map[string][]byte {
	t.Helper()
	dir := filepath.Dir(out)
	tree := csvTree(t, out)
	sha := ""
	for _, r := range readCSV(t, filepath.Join(out, "run_inputs.csv")) {
		if len(r) > 0 && r[0] == "projection" {
			sha = r[len(r)-1]
		}
	}
	for f, b := range tree {
		b = bytes.ReplaceAll(b, []byte(dir), []byte("DIR"))
		if sha != "" {
			b = bytes.ReplaceAll(b, []byte(sha), []byte("SHA"))
		}
		tree[f] = b
	}
	return tree
}

// A deal whose assumed line is in no entity is refused in plain words.
func TestIntercompanyAssumedInNoEntity(t *testing.T) {
	_, _, err := icRun(t, map[string]string{
		"blocks.yaml": "format_version: 1\nblocks:\n  - {name: direct, entity: cedant, fungibility: pooled, lines: [whole_life]}\n",
	}, "75.00", "reserves.yaml")
	if err == nil || !strings.Contains(err.Error(), "deal deal7: line wl_assumed is in no entity, and an intercompany deal is between two entities of the model") {
		t.Errorf("assumed line in no entity: %v", err)
	}
}

// ST1a: new sales follow their product through the deal derivation too. A
// product ceding to a deal with assets is in the deal's block with its new
// sales (which take its treaties); a product in a declared block keeps its
// new sales there (the loader put them in it).
func TestDeriveNewSalesFollowTheirProduct(t *testing.T) {
	set, tr := structFixture()
	set.Lines = append(set.Lines, projection.Line{Name: "wl7_nb", NewSalesOf: "wl7"})
	set.Structure.Blocks[0].Lines = append(set.Structure.Blocks[0].Lines, "wl7_nb") // the loader's general block
	tr["wl7_nb"] = tr["wl7"]
	st, _ := deriveStructure(set, tr, nil)
	if a, b := st.BlockOf("wl7"), st.BlockOf("wl7_nb"); a == nil || a.Name != "deal7" || a != b {
		t.Errorf("wl7 in %+v, wl7_nb in %+v", a, b)
	}

	set, tr = structFixture()
	set.Structure.Declared = true
	set.Lines = append(set.Lines, projection.Line{Name: "wl7_nb", NewSalesOf: "wl7"})
	set.Structure.Blocks[0].Lines = []string{"wl8", "wl9"}
	set.Structure.Blocks = append(set.Structure.Blocks, projection.Block{Name: "mine", Entity: "company", Fungibility: projection.FungibilityPooled,
		Segment: "general", Lines: []string{"wl7", "wl7_nb"}, LinesFrom: projection.LinesSetHere})
	tr["wl7_nb"] = tr["wl7"]
	st, _ = deriveStructure(set, tr, nil)
	if a, b := st.BlockOf("wl7"), st.BlockOf("wl7_nb"); a == nil || a.Name != "mine" || a != b {
		t.Errorf("wl7 in %+v, wl7_nb in %+v", a, b)
	}
}
