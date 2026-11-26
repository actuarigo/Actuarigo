package runner

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// copyTree copies the testdata and tables folders into a temporary root,
// so files can be upgraded in place.
func copyTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"testdata", "tables"} {
		src, _ := filepath.Abs(filepath.Join("../..", dir))
		err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(src, p)
			dst := filepath.Join(root, dir, rel)
			if d.IsDir() {
				return os.MkdirAll(dst, 0o755)
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(dst, raw, 0o644)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// upgradeTree upgrades a projection (and its financials' asset portfolio)
// as actuarigo upgrade-scenarios does, writing the files, and returns the
// names of the files changed.
func upgradeTree(t *testing.T, proj, fin string) []string {
	t.Helper()
	s, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	var products, assets []string
	for _, l := range s.Lines {
		products = append(products, l.Assumptions)
	}
	if fin != "" {
		c, err := financials.LoadConfig(fin)
		if err != nil {
			t.Fatal(err)
		}
		assets = append(assets, c.Assets.SourceFile)
	}
	changed, err := scenarios.UpgradeProjectionTree(proj, products, assets)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for p, text := range changed {
		if err := os.WriteFile(p, text, 0o644); err != nil {
			t.Fatal(err)
		}
		names = append(names, filepath.Base(p))
	}
	sort.Strings(names)
	return names
}

// Upgrading the legacy fixtures gives the moved fixtures, file for file,
// and both give the same results.
func TestUpgradeScenarios(t *testing.T) {
	root := copyTree(t)
	legacy := filepath.Join(root, "testdata", "legacy_scenarios")
	got := upgradeTree(t, filepath.Join(legacy, "projection.yaml"), "")
	if want := "fda.yaml fia.yaml iul.yaml projection.yaml"; strings.Join(got, " ") != want {
		t.Errorf("upgraded %v, want %s (the whole life line's file names no scenario key)", got, want)
	}
	root2 := copyTree(t)
	legacy2 := filepath.Join(root2, "testdata", "legacy_scenarios")
	got = upgradeTree(t, filepath.Join(legacy2, "projection_trading.yaml"), filepath.Join(legacy2, "financials_trading.yaml"))
	if want := "assets_trading.yaml fda.yaml fda_trading.yaml projection_trading.yaml"; strings.Join(got, " ") != want {
		t.Errorf("upgraded %v, want %s", got, want)
	}
	moved, _ := filepath.Abs("../../testdata/run_scenarios")
	for _, f := range []string{"projection.yaml", "fda.yaml", "fia.yaml", "iul.yaml"} {
		sameFile(t, filepath.Join(legacy, f), filepath.Join(moved, f))
	}
	for _, f := range []string{"projection_trading.yaml", "fda.yaml", "fda_trading.yaml", "assets_trading.yaml", "financials_trading.yaml"} {
		sameFile(t, filepath.Join(legacy2, f), filepath.Join(moved, f))
	}
	// A second upgrade has nothing to do.
	s, err := projection.LoadSettings(filepath.Join(moved, "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var products []string
	for _, l := range s.Lines {
		products = append(products, l.Assumptions)
	}
	if again, err := scenarios.UpgradeProjectionTree(filepath.Join(moved, "projection.yaml"), products, nil); err != nil || len(again) != 0 {
		t.Errorf("upgrading the moved tree again: %d files, %v", len(again), err)
	}

	// The same results, single and multi-scenario.
	old, _ := filepath.Abs("../../testdata/legacy_scenarios")
	run := func(proj, fin, sc string) Options {
		// The whole life line elects reduced paid-up: the SNFL nonforfeiture basis.
		o := Options{Projection: proj, Reserves: "none", Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: fin, Out: t.TempDir(), PolicySummary: true, Scenarios: sc}
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	a, b := run(filepath.Join(old, "projection.yaml"), "none", ""), run(filepath.Join(moved, "projection.yaml"), "none", "")
	for _, line := range []string{"fda", "fia", "iul", "whole_life"} {
		sameFile(t, filepath.Join(a.Out, line, "aggregate_cashflows.csv"), filepath.Join(b.Out, line, "aggregate_cashflows.csv"))
		sameFile(t, filepath.Join(a.Out, line, "policy_summary.csv"), filepath.Join(b.Out, line, "policy_summary.csv"))
	}
	sameSummary(t, filepath.Join(a.Out, "aggregate_summary.csv"), filepath.Join(b.Out, "aggregate_summary.csv"))
	a, b = run(filepath.Join(old, "projection.yaml"), "none", "all"), run(filepath.Join(moved, "projection.yaml"), "none", "all")
	sameFile(t, filepath.Join(a.Out, "scenario_summary.csv"), filepath.Join(b.Out, "scenario_summary.csv"))
	a, b = run(filepath.Join(old, "projection_trading.yaml"), filepath.Join(old, "financials_trading.yaml"), "1-3"),
		run(filepath.Join(moved, "projection_trading.yaml"), filepath.Join(moved, "financials_trading.yaml"), "1-3")
	sameFile(t, filepath.Join(a.Out, "scenario_summary.csv"), filepath.Join(b.Out, "scenario_summary.csv"))
	for _, f := range []string{"income_statement_monthly.csv", "asset_cashflows.csv", "alm_metrics.csv"} {
		sameFile(t, filepath.Join(a.Out, "scenario_3", f), filepath.Join(b.Out, "scenario_3", f))
	}

	// The three-scenario FDA as a projection: every scenario, as the old
	// file run with -scenarios all.
	td, _ := filepath.Abs("../../testdata")
	three := run(filepath.Join(td, "projection_three_scenarios.yaml"), "none", "")
	legacyThree := filepath.Join(t.TempDir(), "p.yaml")
	if err := os.WriteFile(legacyThree, []byte("valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: fda_3, product: fda, inforce: "+filepath.Join(td, "modelpoints_fda.csv")+", inforce_layout: "+filepath.Join(td, "inforce/actuarigo_fda.yaml")+
		", assumptions: "+filepath.Join(td, "fda_three_scenarios.yaml")+"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old3 := run(legacyThree, "none", "all")
	sameFile(t, filepath.Join(old3.Out, "scenario_summary.csv"), filepath.Join(three.Out, "scenario_summary.csv"))
}

// Files that name different worlds are an error listing every key, and
// nothing changes.
func TestUpgradeScenariosDisagree(t *testing.T) {
	root := copyTree(t)
	td := filepath.Join(root, "testdata")
	write := func(lines ...string) string {
		body := "valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nlines_of_business:\n"
		for i, a := range lines {
			body += "  - {name: l" + string(rune('1'+i)) + ", product: x, inforce: x.csv, inforce_layout: x.yaml, assumptions: " + a + "}\n"
		}
		p := filepath.Join(td, "upgrade_me.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	files := func(names ...string) []string {
		var out []string
		for _, n := range names {
			out = append(out, filepath.Join(td, n))
		}
		return out
	}
	_, err := scenarios.UpgradeProjectionTree(write(), files("liability_assumptions_fda.yaml", "fda_three_scenarios.yaml"), nil)
	if err == nil || !strings.Contains(err.Error(), "the files name 2 different interest rate scenario files") ||
		!strings.Contains(err.Error(), "liability_assumptions_fda.yaml: account_value.interest_scenarios = interest_scenarios.yaml") ||
		!strings.Contains(err.Error(), "fda_three_scenarios.yaml: account_value.interest_scenarios = interest_scenarios_3.yaml") {
		t.Errorf("two files: %v", err)
	}
	_, err = scenarios.UpgradeProjectionTree(write(), files("wl_loans_variable.yaml", "fda_three_scenarios.yaml"), nil)
	if err == nil || !strings.Contains(err.Error(), "the files run 2 different scenario numbers") ||
		!strings.Contains(err.Error(), "wl_loans_variable.yaml: policy_loans.scenario = 3") || !strings.Contains(err.Error(), "account_value.scenario = 1") {
		t.Errorf("two numbers: %v", err)
	}
	// A projection that already names its scenarios is not upgraded again.
	p := write()
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, append(raw, []byte("scenarios: {interest: interest_scenarios_3.yaml}\n")...), 0o644)
	if _, err := scenarios.UpgradeProjectionTree(p, files("fda_three_scenarios.yaml"), nil); err == nil || !strings.Contains(err.Error(), "already has a scenarios block") {
		t.Errorf("already upgraded: %v", err)
	}
}
