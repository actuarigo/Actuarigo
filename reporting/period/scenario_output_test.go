package period

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

// Named scenario values and labels are permanent signed output, so Verify
// compares their nested files as well as the existing flat scalar files.
func TestNamedScenarioFilesCompared(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	id := "basis/solve/block=one"
	out := &rungraph.NodeOutput{Scenarios: &rungraph.ScenarioTable{Named: true, Columns: []string{"required_starting_assets"}, Rows: []rungraph.ScenarioRow{{Scenario: 1, Name: "base", Values: []float64{123}}}}}
	for _, dir := range []string{first, second} {
		if err := rungraph.WriteOutput(dir, id, out); err != nil {
			t.Fatal(err)
		}
	}
	if differ, n, err := sameFiles(first, second); err != nil || len(differ) != 0 || n != 2 {
		t.Fatalf("identical named files: %v %d %v", differ, n, err)
	}
	out.Scenarios.Rows[0].Name = "different"
	if err := rungraph.WriteOutput(second, id, out); err != nil {
		t.Fatal(err)
	}
	differ, _, err := sameFiles(first, second)
	want := filepath.Join(rungraph.FileName(id), "scenarios.csv")
	if err != nil || len(differ) != 1 || differ[0] != want {
		t.Fatalf("named scenario change not compared: %v %v", differ, err)
	}
}
