package main

import (
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Two files that extend each other are refused with a message, not a crash
// (group 104, gui-io-04): the upgrade tells a file's kind before it reads
// the chain.
func TestUpgradeRefusesExtendsCycle(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"a.yaml": "extends: b.yaml\nbasis_name: a\n",
		"b.yaml": "extends: a.yaml\nmortality: {table: t.csv}\n",
	})
	err := upgradeFiles([]string{dir + "/a.yaml"})
	if err == nil || !strings.Contains(err.Error(), "extends cycle") {
		t.Fatalf("got %v, want an extends cycle refusal", err)
	}
}

// copyTestdata copies testdata and tables to a temporary folder and returns
// its testdata.
func copyTestdata(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{"testdata", "tables"} {
		if out, err := exec.Command("cp", "-R", filepath.Join("../..", d), dir).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	return filepath.Join(dir, "testdata")
}

// tree is every file under dir and its text.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(p)
		out[p] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The preview of an upgrade that moves an old asset file's scenario keys
// into the projection and then splits that file passes, as the upgrade
// itself does, and writes nothing (group 200, LIM-DATA-019).
func TestUpgradeCheckSeesTheScenarioMove(t *testing.T) {
	td := copyTestdata(t)
	dir := filepath.Join(td, "upgrade_assets", "scaled")
	proj, fin, legacy := filepath.Join(dir, "projection.yaml"), filepath.Join(dir, "financials.yaml"), filepath.Join(dir, "legacy", "assets.yaml")
	edit := func(path, from, to string) {
		raw, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(raw), from) {
			t.Fatalf("%s: %v, or no %q", path, err, from)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(raw), from, to, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The model as before the scenario move: the keys in the asset file.
	edit(proj, "scenarios:\n  interest: ../shared/interest_scenarios.yaml\n  run: 1\n", "")
	edit(legacy, "strategy: none\n", "strategy: none\ninterest_scenarios: ../../shared/interest_scenarios.yaml\nscenario: 1\n")
	before := tree(t, td)
	if err := upgradeFiles([]string{"-check", "-financials", fin, proj}); err != nil {
		t.Fatalf("preview: %v", err)
	}
	if after := tree(t, td); !maps.Equal(before, after) {
		t.Errorf("the preview wrote files")
	}
	if err := upgradeFiles([]string{"-financials", fin, proj}); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	p, _ := os.ReadFile(proj)
	if !strings.Contains(string(p), "scenarios:") || !strings.Contains(string(p), "asset_portfolios:") {
		t.Errorf("the upgrade did not move the scenarios and split the asset file:\n%s", p)
	}
}

// A pool named only in a financials file's base takes part in the scenario
// move (group 162, Audit 17): when its interest file differs from the
// basis's, the upgrade refuses before it rewrites any file, as it does for
// a pool the financials names itself.
func TestUpgradeInheritedPoolConflictWritesNothing(t *testing.T) {
	dir := t.TempDir()
	a, _ := filepath.Abs("../../testdata/assets/interest_scenarios.yaml")
	b, _ := filepath.Abs("../../testdata/assets/interest_scenarios_trading.yaml")
	if err := os.Mkdir(filepath.Join(dir, "base"), 0o755); err != nil {
		t.Fatal(err)
	}
	line := strings.NewReplacer("name: wl", "name: fda", "product: whole_life", "product: fda").Replace(upgradeLine)
	writeFiles(t, dir, map[string]string{
		"projection.yaml":      "valuation_date: 2026-01-31\nhorizon_years: 1\ntime_step: monthly\n" + line,
		"basis.yaml":           "basis_name: fda\naccount_value:\n  interest_scenarios: " + filepath.ToSlash(a) + "\n  scenario: 1\n",
		"financials.yaml":      "extends: base/financials.yaml\ninitial_surplus: 100\n",
		"base/financials.yaml": "format_version: 2\ninvestment_income: asset_portfolio\nassets: pool.yaml\ninitial_surplus: 0\n",
		"base/pool.yaml":       "format_version: 2\ninforce: holdings.csv\nvaluation_date: 2026-01-31\ninvestment_expense: 0.001\ndefaults: {rate: 0.002, method: haircut}\ninterest_scenarios: " + filepath.ToSlash(b) + "\nscenario: 1\nstrategy: none\n",
	})
	before := tree(t, dir)
	err := upgradeFiles([]string{"-financials", filepath.Join(dir, "financials.yaml"), filepath.Join(dir, "projection.yaml")})
	if err == nil || !strings.Contains(err.Error(), "different interest rate scenario files") {
		t.Fatalf("got %v, want the two interest files refused", err)
	}
	if after := tree(t, dir); !maps.Equal(before, after) {
		t.Errorf("the refused upgrade rewrote files")
	}
}
