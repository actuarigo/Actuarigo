package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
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
		// The old single asset file the financials name (no loader reads it
		// now: the upgrade works on the text).
		doc, _, err := yamlx.ParseFile(fin)
		if err != nil {
			t.Fatal(err)
		}
		assets = append(assets, yamlx.Rel(fin, doc.Get("assets").Str))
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

	// The same results, single and multi-scenario, as the legacy fixtures'
	// own run, which no run reads now (TD1b: a product file names no
	// scenario file of its own), saved from it on the code before
	// (run_scenarios/legacy_outputs.sha256).
	sums := savedSums(t, filepath.Join(moved, "legacy_outputs.sha256"))
	run := func(proj, fin, sc string) Options {
		// The whole life line elects reduced paid-up: the SNFL nonforfeiture basis.
		o := Options{Projection: proj, Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: fin, Out: t.TempDir(), PolicySummary: true, Scenarios: sc}
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	b := run(filepath.Join(moved, "projection.yaml"), "none", "")
	for _, line := range []string{"fda", "fia", "iul", "whole_life"} {
		for _, f := range []string{"aggregate_cashflows.csv", "policy_summary.csv"} {
			sameSum(t, sums, line+"/"+f, fileSum(t, filepath.Join(b.Out, line, f)))
		}
	}
	sameSum(t, sums, "aggregate_summary.csv (but the columns naming the files read)", summaryDigest(t, filepath.Join(b.Out, "aggregate_summary.csv")))
	b = run(filepath.Join(moved, "projection.yaml"), "none", "all")
	sameSum(t, sums, "all/scenario_summary.csv", fileSum(t, filepath.Join(b.Out, "scenario_summary.csv")))
	// The trading model: its moved files still name the old single asset
	// file, which no run reads now (TD1c), so it is converted as actuarigo
	// upgrade's cross-file step does, and run on its portfolio and strategy:
	// the same results as the old file's run on the legacy fixtures, saved
	// from it (run_scenarios/legacy_trading_outputs.sha256).
	root3 := copyTree(t)
	moved3 := filepath.Join(root3, "testdata", "run_scenarios")
	changes, err := upgrade.SplitAssets(upgrade.ModelAssets{Model: filepath.Join(moved3, "projection_trading.yaml"), Financials: []string{filepath.Join(moved3, "financials_trading.yaml")}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		if err := c.WriteNew(); err != nil {
			t.Fatal(err)
		}
	}
	b = Options{Projection: filepath.Join(moved3, "projection_trading.yaml"), Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml",
		Financials: filepath.Join(moved3, "financials_trading.yaml"), Strategy: upgrade.LegacyName("assets_trading.yaml"), Out: t.TempDir(), PolicySummary: true, Scenarios: "1-3"}
	if err := Run(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(moved, "legacy_trading_outputs.sha256"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(saved)), "\n") {
		f, want, _ := strings.Cut(l, "  ")
		raw, err := os.ReadFile(filepath.Join(b.Out, f))
		if err != nil {
			t.Fatal(err)
		}
		if got := sha256.Sum256(withoutItemColumns(raw)); hex.EncodeToString(got[:]) != want { // as saved: before the items had columns
			t.Errorf("%s differs from the old file's run", f)
		}
	}

	// The three-scenario FDA as a projection: every scenario, as the old
	// file run on its own keys with -scenarios all (saved, as above).
	td, _ := filepath.Abs("../../testdata")
	three := run(filepath.Join(td, "projection_three_scenarios.yaml"), "none", "")
	sameSum(t, sums, "three/scenario_summary.csv", fileSum(t, filepath.Join(three.Out, "scenario_summary.csv")))
}

// savedSums reads a list of "name  sha256" lines.
func savedSums(t *testing.T, path string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sums := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		i := strings.LastIndex(l, "  ")
		sums[l[:i]] = l[i+2:]
	}
	return sums
}

// sameSum reports a file whose SHA-256 is not the one saved under name.
func sameSum(t *testing.T, sums map[string]string, name, got string) {
	t.Helper()
	if want, ok := sums[name]; !ok || got != want {
		t.Errorf("%s differs from the legacy fixtures' run (%s, saved %s)", name, got, want)
	}
}

// fileSum is a file's SHA-256 with the checkout's own path (a table named
// by an absolute path, as policy_summary.csv writes it) read as <root>, so
// the sums saved from one checkout hold in another, and without the
// expense and commission items' columns (withoutItemColumns), so the sums
// saved before the items had columns hold.
func fileSum(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return rootedSum(withoutItemColumns(raw))
}

func rootedSum(raw []byte) string {
	root, _ := filepath.Abs("../..")
	s := sha256.Sum256([]byte(strings.ReplaceAll(string(raw), root+string(filepath.Separator), "<root>/")))
	return hex.EncodeToString(s[:])
}

// summaryDigest is the SHA-256 of an aggregate_summary.csv with the columns
// that name the files read blanked, as sameSummary compares it.
func summaryDigest(t *testing.T, path string) string {
	t.Helper()
	rows := readCSV(t, path)
	skip := map[string]bool{"basis_sha256": true, "projection_sha256": true, "basis_sources": true,
		"scenario_interest_file": true, "scenario_index_file": true, "basis_format_version": true}
	var b strings.Builder
	head := slices.Clone(rows[0])
	for _, r := range rows {
		for j, col := range head {
			if skip[col] {
				r[j] = ""
			}
		}
		b.WriteString(strings.Join(r, ",") + "\n")
	}
	return rootedSum([]byte(b.String()))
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
	// The converter's input: the product files as they named their own
	// scenarios, the shape no loader reads now (TD1b), in the copy.
	for name, keys := range map[string][2]string{
		"liability_assumptions_fda.yaml": {"  premium_type: single", "  interest_scenarios: interest_scenarios.yaml\n  scenario: 1\n"},
		"fda_three_scenarios.yaml":       {"  premium_type: single", "  interest_scenarios: interest_scenarios_3.yaml\n  scenario: 1\n"},
		"wl_loans_variable.yaml":         {"  charged_rate: {tenor: 5y", "  interest_scenarios: interest_scenarios_3.yaml\n  scenario: 3\n"},
	} {
		p := filepath.Join(td, name)
		raw, err := os.ReadFile(p)
		i := strings.Index(string(raw), keys[0])
		if err != nil || i < 0 {
			t.Fatalf("%s: %v, no %q", name, err, keys[0])
		}
		i += strings.IndexByte(string(raw[i:]), '\n') + 1
		if err := os.WriteFile(p, []byte(string(raw[:i])+keys[1]+string(raw[i:])), 0o644); err != nil {
			t.Fatal(err)
		}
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
