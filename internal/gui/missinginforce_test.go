package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// missingFor writes files under a folder and returns missingInforce's
// errors for a run file there over projection.yaml.
func missingFor(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	err := missingInforce(filepath.Join(dir, "run.yaml"), runner.RunFile{Projection: "projection.yaml"})
	if err == nil {
		return ""
	}
	return err.Error()
}

const missingHead = "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n"

const missingLines = `lines_of_business:
  - {name: wl, product: whole_life, inforce: wl.csv, inforce_layout: builtin:standard, assumptions: basis.yaml}
  - {name: sunset, product: preneed, assumptions: basis.yaml}
`

// The warning that a product has no in-force file reaches a projection
// with a scenarios block and one that extends a base, which the strict
// read of the Settings form refused, so the warning was dropped.
func TestMissingInforceScenariosAndExtends(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	const want = "product sunset has no in-force file"
	scen := missingFor(t, map[string]string{
		"projection.yaml": missingHead + "scenarios:\n  interest: " + td + "/interest_scenarios.yaml\n" + missingLines,
	})
	if !strings.Contains(scen, want) {
		t.Errorf("with scenarios: %q", scen)
	}
	ext := missingFor(t, map[string]string{
		"base.yaml":       missingHead + missingLines,
		"projection.yaml": "extends: base.yaml\nhorizon_years: 20\n",
	})
	if !strings.Contains(ext, want) {
		t.Errorf("with extends: %q", ext)
	}
}

// A projection the engine refuses for another reason is its error, shown
// rather than dropped.
func TestMissingInforceShowsLoadError(t *testing.T) {
	got := missingFor(t, map[string]string{
		"projection.yaml": "valuation_date: 2026-13-45\nhorizon_years: 10\ntime_step: monthly\n" +
			"lines_of_business:\n  - {name: wl, product: whole_life, inforce: wl.csv, inforce_layout: builtin:standard, assumptions: basis.yaml}\n",
	})
	if !strings.Contains(got, "valuation_date") {
		t.Errorf("got %q", got)
	}
}
