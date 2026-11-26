package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFiles writes name → text under dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// wantUpgraded fails unless each file now carries a format_version.
func wantUpgraded(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "format_version:") {
			t.Errorf("%s was not upgraded:\n%s", name, raw)
		}
	}
}

const upgradeLine = `lines_of_business:
  - name: wl
    product: whole_life
    inforce: inforce.csv
    inforce_layout: builtin:standard
    assumptions: basis.yaml
`

// A line whose reinsurance is a list of treaty files has both upgraded.
func TestUpgradeTreatyList(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n" + upgradeLine +
			"    reinsurance:\n      - file: a.yaml\n      - b.yaml\n",
		"basis.yaml": "basis_name: wl\n",
		"a.yaml":     "treaties:\n  - name: a\n    form: yrt\n",
		"b.yaml":     "treaties:\n  - name: b\n    form: yrt\n",
	})
	if err := upgradeFiles([]string{filepath.Join(dir, "projection.yaml")}); err != nil {
		t.Fatal(err)
	}
	wantUpgraded(t, dir, "basis.yaml", "a.yaml", "b.yaml")
}

// A projection that extends a base has the base's lines' files upgraded.
func TestUpgradeFollowsExtends(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"base.yaml":       "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n" + upgradeLine + "    reinsurance: a.yaml\n",
		"projection.yaml": "extends: base.yaml\nhorizon_years: 20\n",
		"basis.yaml":      "basis_name: wl\n",
		"a.yaml":          "treaties:\n  - name: a\n    form: yrt\n",
	})
	if err := upgradeFiles([]string{filepath.Join(dir, "projection.yaml")}); err != nil {
		t.Fatal(err)
	}
	wantUpgraded(t, dir, "basis.yaml", "a.yaml")
}
