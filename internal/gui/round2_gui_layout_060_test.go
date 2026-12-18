//go:build audit

package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

func TestR1AISWLRequired(t *testing.T) {
	dir := t.TempDir()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(td, "liability_assumptions_iswl.yaml")
	blank := filepath.Join(dir, "blank.yaml")
	if err := os.WriteFile(blank, []byte("format_version: 2\nextends: "+filepath.ToSlash(base)+"\nbasis_name: blank\ninterest_sensitive_whole_life:\n  premium_load_by_policy_year: []\n  surrender_charge_by_policy_year: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(td, "docs", "iswl")
	model, err := os.ReadFile(filepath.Join(fixture, "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(td, "iswl_per_1000.yaml"), blank} {
		if _, err := loadFixture(t, p); err != nil {
			t.Fatal(err)
		}
		repl := strings.NewReplacer("inforce.csv", filepath.ToSlash(filepath.Join(fixture, "inforce.csv")), "layout.yaml", filepath.ToSlash(filepath.Join(fixture, "layout.yaml")), "assumptions.yaml", filepath.ToSlash(p))
		proj := filepath.Join(dir, "projection.yaml")
		modelWithRates := "scenarios: {interest: " + filepath.ToSlash(filepath.Join(td, "interest_scenarios_3.yaml")) + "}\n" + repl.Replace(string(model))
		if err := os.WriteFile(proj, []byte(modelWithRates), 0600); err != nil {
			t.Fatal(err)
		}
		if err := missingInforce(filepath.Join(dir, "run.yaml"), runner.RunFile{Projection: proj}); err != nil {
			t.Errorf("valid ISWL assumptions %s stopped by GUI Run pre-check: %v", p, err)
		}
	}
}
