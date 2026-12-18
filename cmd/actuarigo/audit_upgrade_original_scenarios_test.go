//go:build audit

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditUpgradeBacksUpOriginalScenarioFiles(t *testing.T) {
	dir := t.TempDir()
	interest, err := filepath.Abs("../../testdata/assets/interest_scenarios.yaml")
	if err != nil {
		t.Fatal(err)
	}
	line := strings.NewReplacer("name: wl", "name: fda", "product: whole_life", "product: fda").Replace(upgradeLine)
	files := map[string]string{
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 1\ntime_step: monthly\n" + line,
		"basis.yaml":      "basis_name: fda\naccount_value:\n  interest_scenarios: " + filepath.ToSlash(interest) + "\n  scenario: 1\n",
	}
	writeFiles(t, dir, files)
	if err := upgradeFiles([]string{filepath.Join(dir, "projection.yaml")}); err != nil {
		t.Fatal(err)
	}
	live, err := os.ReadFile(filepath.Join(dir, "basis.yaml"))
	if err != nil || strings.Contains(string(live), "interest_scenarios:") {
		t.Fatalf("fixture did not complete the scenario move: %v\n%s", err, live)
	}
	for _, name := range []string{"projection.yaml", "basis.yaml"} {
		raw, err := os.ReadFile(filepath.Join(dir, name+".v1.bak"))
		if err != nil {
			t.Errorf("%s: original backup missing: %v", name, err)
		} else if string(raw) != files[name] {
			t.Errorf("%s: backup differs from original before the scenario move\ngot:\n%s\nwant:\n%s", name, raw, files[name])
		}
	}
}
