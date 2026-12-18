package runner

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/actuarigo/actuarigo/assets"
)

func TestReportingKeyContextFootprints(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("64-bit baseline footprint")
	}
	t.Logf("Options=%d Bond=%d", unsafe.Sizeof(Options{}), unsafe.Sizeof(assets.Bond{}))
	if n := unsafe.Sizeof(Options{}); n != 376 {
		t.Errorf("Options stride %d, baseline 376 (368 before ValuationIndex; 384 before PJ1b removed the run-wide reserve file)", n)
	}
	if n := unsafe.Sizeof(assets.Bond{}); n != 592 {
		t.Errorf("Bond stride %d, baseline 592 (600 before US2a packed its bools)", n)
	}
}

func TestReportingKeyContextSharedAndIsolated(t *testing.T) {
	o := heldFixtureOptions(t)
	raw, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := raw.line("term", variant{})
	if err != nil {
		t.Fatal(err)
	}
	if raw.reportingKeys != nil || plain.reportingKeys != nil {
		t.Fatal("ordinary model allocated reporting key context")
	}
	// Ordinary Model and plain runner preparation retain identical raw keys.
	direct, err := prepareLine(plain.line, raw.sh)
	if err != nil {
		t.Fatal(err)
	}
	a, err := plain.lcfKey(raw.o, raw.sh, "none", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := direct.lcfKey(o, raw.sh, "none", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.String() != b.String() {
		t.Fatal("ordinary model changed the raw runner key")
	}
	o.ReportingProjectionKeys = true
	model, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	if model.reportingKeys == nil || model.reportingKeys.block == "" {
		t.Fatal("reporting model has no cached projection topology")
	}
	for _, item := range []struct {
		name string
		v    variant
	}{{"term", variant{}}, {"wl", variant{}}, {"term", variant{gross: true}}} {
		pl, err := model.line(item.name, item.v)
		if err != nil {
			t.Fatal(err)
		}
		if pl.reportingKeys != model.reportingKeys {
			t.Fatal("prepared line or variant did not share its model's cold context")
		}
	}
	coupled, err := model.line("fda", variant{})
	if err != nil {
		t.Fatal(err)
	}
	first, err := coupled.lcfKey(model.o, model.sh, "none", []float64{.04, .04}, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := coupled.lcfKey(model.o, model.sh, "none", []float64{.04, .05}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Earned == second.Earned || first.Hash() == second.Hash() || first.Block != second.Block {
		t.Fatal("shared topology context lost earned-path key isolation")
	}
}

// Sensitivity fingerprints are comparison-only: their base and stress both
// read the same raw structure. Moving published-key context off Options must
// keep changed-line decisions and uncoupled public cache reuse identical.
func TestReportingKeyContextSensitivityDecisions(t *testing.T) {
	o := heldFixtureOptions(t)
	dir := t.TempDir()
	base := filepath.Join(filepath.Dir(o.Projection), "term.yaml")
	if err := os.WriteFile(filepath.Join(dir, "term_lapse.yaml"), []byte("format_version: 2\nextends: "+base+"\nlapse:\n  scalar:\n    - {value: 1.2}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stress := filepath.Join(dir, "stress.yaml")
	if err := os.WriteFile(stress, []byte("format_version: 2\nsensitivities:\n  - name: term_lapse\n    lines:\n      term: term_lapse.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"term": true, "fda": true, "spia": false, "wl": false}
	for _, reporting := range []bool{false, true} {
		o.ReportingProjectionKeys = reporting
		m, err := LoadModel(o)
		if err != nil {
			t.Fatal(err)
		}
		for name, expected := range want {
			changed, err := m.Changes(stress, name)
			if err != nil || changed != expected {
				t.Fatalf("reporting %v line %s changed %v, want %v: %v", reporting, name, changed, expected, err)
			}
			if expected {
				continue
			}
			base, _, err := m.LineKey(LineRun{Line: name, Scenario: 1})
			if err != nil {
				t.Fatal(err)
			}
			stressed, _, err := m.LineKey(LineRun{Line: name, Scenario: 1, Sensitivity: stress})
			if err != nil || stressed != base {
				t.Fatalf("reporting %v unchanged %s lost published cache reuse: %v", reporting, name, err)
			}
		}
	}
}
