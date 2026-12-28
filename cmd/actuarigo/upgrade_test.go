package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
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

// upgrade-scenarios with -financials moves the scenario keys of the asset
// file an old financials file names (assets:) too, read from its text.
func TestUpgradeScenariosMovesTheAssetFilesKeys(t *testing.T) {
	dir := t.TempDir()
	scen, err := filepath.Abs("../../testdata/interest_scenarios.yaml")
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, map[string]string{
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n" +
			"lines_of_business:\n  - name: fda\n    product: fda\n    inforce: inforce.csv\n    inforce_layout: builtin:standard\n    assumptions: basis.yaml\n",
		"basis.yaml":      "account_value:\n  interest_scenarios: " + scen + "\n  scenario: 1\n",
		"financials.yaml": "investment_income: asset_portfolio\nassets: assets.yaml\ninitial_surplus: 0\n",
		"assets.yaml":     "inforce: holdings.csv\ninterest_scenarios: " + scen + "\nscenario: 1\n",
	})
	if err := upgradeScenarios([]string{"-financials", filepath.Join(dir, "financials.yaml"), filepath.Join(dir, "projection.yaml")}); err != nil {
		t.Fatal(err)
	}
	for name, gone := range map[string]string{"assets.yaml": "interest_scenarios", "basis.yaml": "interest_scenarios"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), gone) {
			t.Errorf("%s still names %s:\n%s", name, gone, raw)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "projection.yaml"))
	if !strings.Contains(string(raw), "scenarios:") {
		t.Errorf("projection has no scenarios block:\n%s", raw)
	}
}

// The upgrade reads files that start with a byte-order mark (the
// projection, its base and what they name), keeps the mark in the file and
// in the backup, and leaves files that still load.
func TestUpgradeByteOrderMark(t *testing.T) {
	const mark = "\ufeff"
	dir := t.TempDir()
	files := map[string]string{
		"base.yaml":       mark + "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n" + upgradeLine + "    reinsurance: a.yaml\n",
		"projection.yaml": mark + "extends: base.yaml\nhorizon_years: 20\n",
		"basis.yaml":      mark + "basis_name: wl\n",
		"a.yaml":          mark + "# a treaty\ntreaties:\n  - name: a\n    form: yrt\n",
	}
	writeFiles(t, dir, files)
	if err := upgradeFiles([]string{filepath.Join(dir, "projection.yaml")}); err != nil {
		t.Fatal(err)
	}
	wantUpgraded(t, dir, "basis.yaml", "a.yaml")
	for _, name := range []string{"basis.yaml", "a.yaml"} {
		raw, _ := os.ReadFile(filepath.Join(dir, name))
		if !strings.HasPrefix(string(raw), mark) || strings.Count(string(raw), mark) != 1 {
			t.Errorf("%s: %q", name, raw)
		}
		if _, err := yamlx.ParseText(raw[len(mark):], name); err != nil {
			t.Error(err)
		}
		if bak, _ := os.ReadFile(filepath.Join(dir, name+".v1.bak")); string(bak) != files[name] {
			t.Errorf("%s's backup: %q", name, bak)
		}
	}
	// Again: nothing left to do, and everything still reads.
	before, _ := os.ReadFile(filepath.Join(dir, "a.yaml"))
	if err := upgradeFiles([]string{filepath.Join(dir, "projection.yaml")}); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "a.yaml")); string(after) != string(before) {
		t.Errorf("a second upgrade changed the file: %q", after)
	}
}
