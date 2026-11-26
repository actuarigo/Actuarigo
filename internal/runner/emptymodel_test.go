package runner

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A model with no products and no valuation date or horizon (MF1a, P2)
// loads and runs: the run log says there is nothing to project, and the
// run finishes, writing what an empty selection writes (its empty totals
// and manifest, never a policy's results), not marked incomplete.
func TestRunEmptyModel(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config", "projection.yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("format_version: 1\ncreated_with: \"dev\"\nlines_of_business: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "output")
	log, err := runCapture(t, Options{Projection: p, Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: out})
	if err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	if !strings.Contains(log, "This projection selects no products: there is nothing to project.") {
		t.Errorf("the run log:\n%s", log)
	}
	if strings.Contains(log, "0001-01-01") {
		t.Errorf("the run log shows the zero date:\n%s", log)
	}
	if _, err := os.Stat(filepath.Join(out, IncompleteFile)); err == nil {
		t.Error("the run is marked incomplete")
	}
	var names []string
	des, _ := os.ReadDir(out)
	for _, de := range des {
		names = append(names, de.Name())
		if raw, _ := os.ReadFile(filepath.Join(out, de.Name())); strings.Contains(string(raw), "0001-01-01") {
			t.Errorf("%s shows the zero date:\n%s", de.Name(), raw)
		}
	}
	if !slices.Contains(names, "run_manifest.yaml") {
		t.Errorf("the output folder: %v", names)
	}
}
