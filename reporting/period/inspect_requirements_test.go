package period

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviewRequirementsBeforeFirstRun(t *testing.T) {
	// SYNTHETIC TEST FIXTURE: a declared input, not an assumed lapse rate.
	pl := strings.Replace(testPlan, "steps:", "settings:\n  - {name: sigma, kind: rate, per: block}\nsteps:", 1)
	pl += "  - {id: charge, kind: derived, per: block, fn: scale, of: [pv], args: {by: setting.sigma}}\n"
	m, setup := fixture(t, pl)
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "none")
	if err != nil {
		t.Fatal(err)
	}
	before, err := Hash(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := p.PreviewRequirementEntries()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if e.Kind == "setting" && e.Ref == "sigma" && e.Member == "block=general" {
			found = true
			if e.Category != "open" || e.Basis != "t" || len(e.Nodes) == 0 {
				t.Fatalf("missing metadata: %+v", e)
			}
		}
		if strings.Contains(e.Ref, "actuarigo-period-inspect-") || strings.Contains(e.File, "actuarigo-period-inspect-") {
			t.Fatalf("scratch path exposed: %+v", e)
		}
	}
	if !found {
		t.Fatalf("no typed draft requirement: %+v", entries)
	}
	after, err := Hash(p.Dir)
	if err != nil || before != after {
		t.Fatalf("inspection changed period: %s %s %v", before, after, err)
	}
	for _, name := range []string{RequirementsFile, RunLogFile, ResultsFolder} {
		if _, err := os.Stat(filepath.Join(p.Dir, name)); !os.IsNotExist(err) {
			t.Fatalf("inspection wrote %s: %v", name, err)
		}
	}
}
