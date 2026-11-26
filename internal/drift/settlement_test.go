package drift

import (
	"os"
	"path/filepath"
	"testing"
)

// A small dedicated golden retains every stream's detail, including repeated
// IDs and rated mortality ages. Updating it never rewrites existing goldens.
func TestGoldenStructuredSettlements(t *testing.T) {
	r := goldenRun{name: "structured_settlements", projection: "projection_structured_settlement.yaml", financials: "none"}
	out := t.TempDir()
	o := r.options(inputsDir, out)
	o.Detail, o.Nonforfeiture = "all", "none"
	if err := run(o); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(expectedDir, r.name)
	if *update {
		if err := os.RemoveAll(want); err != nil {
			t.Fatal(err)
		}
		if err := copyTree(out, want); err != nil {
			t.Fatal(err)
		}
		if err := removeNotKept(want); err != nil {
			t.Fatal(err)
		}
		return
	}
	tol := 0.0
	if !exact {
		tol = relTol
	}
	if d, err := treeDiff(want, out, comparison{tol: tol, skip: notKept, scaled: true}); err != nil {
		t.Fatal(err)
	} else if d != "" {
		t.Errorf("structured settlement golden differs:\n%s", d)
	}
}
