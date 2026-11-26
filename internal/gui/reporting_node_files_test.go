package gui

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/period"
)

type virtualNodeFiles struct {
	Files
	data fstest.MapFS
}

func (f virtualNodeFiles) name(path string) string {
	return strings.TrimPrefix(filepath.ToSlash(path), "/")
}
func (f virtualNodeFiles) Read(path string) ([]byte, error)        { return fs.ReadFile(f.data, f.name(path)) }
func (f virtualNodeFiles) Open(path string) (io.ReadCloser, error) { return f.data.Open(f.name(path)) }
func (f virtualNodeFiles) ReadDir(path string) ([]fs.DirEntry, error) {
	return fs.ReadDir(f.data, f.name(path))
}
func (f virtualNodeFiles) Stat(path string) (fs.FileInfo, error) {
	return fs.Stat(f.data, f.name(path))
}

func TestReportingNodeFilesVirtualScenarios(t *testing.T) {
	id := "ebs/bel_sba/block=deal_7"
	base := rungraph.FileName(id)
	root := "virtual/results/"
	output := &rungraph.NodeOutput{Engine: "virtual-engine", Scalars: []rungraph.Scalar{{Name: "bel", Level: "block", Owner: "deal_7", Value: 125}}, Notes: []string{"unvetted virtual fixture"}, Scenarios: &rungraph.ScenarioTable{Named: true, Note: yamlx.UnvettedNote, Columns: []string{"required_starting_assets", "binding"}, Rows: []rungraph.ScenarioRow{{Scenario: 0, Name: "Base", Values: []float64{123, 0}}, {Scenario: 4, Name: "Rate up", Values: []float64{125, 1}}}}}
	files := virtualWrittenNode(t, id, output)
	if _, err := os.Stat("/virtual"); !os.IsNotExist(err) {
		t.Fatalf("virtual fixture unexpectedly exists on disk: %v", err)
	}
	nodes, err := readReportingNodeFiles(files, &period.Period{Dir: "/virtual"})
	if err != nil || len(nodes) != 1 {
		t.Fatalf("virtual read: %v %v", nodes, err)
	}
	node := nodes[0]
	if node["engine"] != "virtual-engine" || node["scalars"].([]reportingScalar)[0].Value != 125 {
		t.Fatal(node)
	}
	// The drawer reads only the node it asks for.
	if only, err := readReportingNodeFiles(files, &period.Period{Dir: "/virtual"}, id); err != nil || len(only) != 1 {
		t.Fatalf("one node: %v %v", only, err)
	}
	if none, err := readReportingNodeFiles(files, &period.Period{Dir: "/virtual"}, "ebs/other"); err != nil || len(none) != 0 {
		t.Fatalf("another node: %v %v", none, err)
	}
	scenarios := node["scenarios"].(map[string]any)
	if scenarios["note"] != yamlx.UnvettedNote || scenarios["named"] != true {
		t.Fatal(scenarios)
	}
	rows := scenarios["rows"].([]any)
	row := rows[1].(map[string]any)
	values := row["values"].([]float64)
	if row["name"] != "Rate up" || row["scenario"] != 4 || len(values) != 2 || values[0] != 125 || values[1] != 1 {
		t.Fatal(row)
	}
	if len(node["parts"].(map[string]any)) != 0 {
		t.Fatal("absent path became a result", node)
	}
	nested := root + base + "/scenarios.csv"
	good := files.data[nested].Data
	files.data[nested] = &fstest.MapFile{Data: []byte(strings.Replace(string(good), ",125,1", ",125,NaN", 1))}
	if _, err := readReportingNodeFiles(files, &period.Period{Dir: "/virtual"}); err == nil || !strings.Contains(err.Error(), "not a finite number") {
		t.Fatalf("malformed binding accepted: %v", err)
	}
	output.Scenarios.Named = false
	output.Scenarios.Note = ""
	files = virtualWrittenNode(t, id, output)
	nodes, err = readReportingNodeFiles(files, &period.Period{Dir: "/virtual"})
	if err != nil || nodes[0]["scenarios"].(map[string]any)["named"] != false {
		t.Fatalf("legacy scenarios: %v %v", nodes, err)
	}
}

func TestReportingNodeFilesRejectUnsafeID(t *testing.T) {
	files := virtualNodeFiles{data: fstest.MapFS{"virtual/results/safe.scalars.yaml": {Data: []byte("format_version: 1\nnode: ../outside\nscalars: []\n")}}}
	if _, err := readReportingNodeFiles(files, &period.Period{Dir: "/virtual"}); err == nil || !strings.Contains(err.Error(), "does not make a file name") {
		t.Fatalf("unsafe node accepted: %v", err)
	}
}

// Populate only a virtual filesystem with actual engine-writer output. The
// handler receives no usable disk fallback for any result part.
func virtualWrittenNode(t *testing.T, id string, output *rungraph.NodeOutput) virtualNodeFiles {
	t.Helper()
	folder := t.TempDir()
	if err := rungraph.WriteOutput(folder, id, output); err != nil {
		t.Fatal(err)
	}
	files := virtualNodeFiles{data: fstest.MapFS{}}
	if err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(folder, path)
		if err != nil {
			return err
		}
		files.data["virtual/results/"+filepath.ToSlash(rel)] = &fstest.MapFile{Data: raw}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return files
}

func TestReportingNodeFilesVirtualPath(t *testing.T) {
	id := "ebs/coc_path/entity=re"
	notice := yamlx.UnvettedNote
	files := virtualWrittenNode(t, id, &rungraph.NodeOutput{Path: []float64{125, 100.5, 0}, Notes: []string{notice}})
	nodes, err := readReportingNodeFiles(files, &period.Period{Dir: "/virtual"})
	if err != nil || len(nodes) != 1 {
		t.Fatalf("virtual path: %v %v", nodes, err)
	}
	parts := nodes[0]["parts"].(map[string]any)
	rows := parts["path.csv"].([][]string)
	if len(parts) != 1 || len(rows) != 4 || strings.Join(rows[0], ",") != "year,value" || strings.Join(rows[1], ",") != "0,125" || strings.Join(rows[2], ",") != "1,100.5" || strings.Join(rows[3], ",") != "2,0" {
		t.Fatal(parts)
	}
	if nodes[0]["notes"].([]string)[0] != notice {
		t.Fatal("unvetted notice lost", nodes)
	}
	nested := "virtual/results/" + rungraph.FileName(id) + "/path.csv"
	body := files.data[nested].Data
	for _, change := range []struct{ old, new string }{{"1,100.5", "2,100.5"}, {"1,100.5", "1,NaN"}, {"year,value", "year,assumed"}} {
		files.data[nested] = &fstest.MapFile{Data: []byte(strings.Replace(string(body), change.old, change.new, 1))}
		if _, err := readReportingNodeFiles(files, &period.Period{Dir: "/virtual"}); err == nil {
			t.Fatalf("malformed path accepted: %s", change.new)
		}
	}
	delete(files.data, nested)
	legacy := "virtual/results/" + rungraph.FileName(id) + ".path.csv"
	files.data[legacy] = &fstest.MapFile{Data: body}
	nodes, err = readReportingNodeFiles(files, &period.Period{Dir: "/virtual"})
	if err != nil || len(nodes[0]["parts"].(map[string]any)[filepath.Base(legacy)].([][]string)) != 4 {
		t.Fatalf("legacy path: %v %v", nodes, err)
	}
	delete(files.data, legacy)
	nodes, err = readReportingNodeFiles(files, &period.Period{Dir: "/virtual"})
	if err != nil || len(nodes[0]["parts"].(map[string]any)) != 0 {
		t.Fatalf("missing path became zero: %v %v", nodes, err)
	}
}
