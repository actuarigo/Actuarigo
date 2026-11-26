package upgrade

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/xlsx"
)

// runModel runs a fixture model's run file into out and returns its log.
func runModel(t *testing.T, dir, out string) string {
	t.Helper()
	run := filepath.Join(dir, "run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out = out
	var log bytes.Buffer
	o.Log = &log
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("%s: %v\n%s", dir, err, log.String())
	}
	return log.String()
}

// sha256s are hex SHA-256s: the provenance columns (the model's own hash
// moves, as the upgrade adds its portfolio and strategy).
var sha256s = regexp.MustCompile(`[0-9a-f]{64}|sha256 [0-9a-f]{12}`)

// content is an output file as compared: its bytes, a workbook's cell
// dump, with the SHA-256s masked.
func content(t *testing.T, path string) []byte {
	t.Helper()
	if filepath.Ext(path) == ".xlsx" {
		c, err := xlsx.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return sha256s.ReplaceAll([]byte(c.Dump()), []byte("SHA"))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return sha256s.ReplaceAll(raw, []byte("SHA"))
}

// sameTree fails unless two output folders hold the same files, byte for
// byte but for the SHA-256s.
func sameTree(t *testing.T, a, b string) {
	t.Helper()
	n := 0
	err := filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(a, p)
		if d.Name() == "run_inputs.csv" || d.Name() == "run_manifest.yaml" { // the files each run read, by absolute path: the upgrade rewrote them
			return nil
		}
		x := content(t, p)
		if _, err := os.Stat(filepath.Join(b, rel)); err != nil {
			t.Errorf("%s: not in the upgraded run's output", rel)
			return nil
		}
		y := content(t, filepath.Join(b, rel))
		if !bytes.Equal(x, y) {
			xl, yl := strings.Split(string(x), "\n"), strings.Split(string(y), "\n")
			for i := range min(len(xl), len(yl)) {
				if xl[i] != yl[i] {
					t.Errorf("%s differs at line %d:\n%.400s\n%.400s", rel, i+1, xl[i], yl[i])
					return nil
				}
			}
			t.Errorf("%s differs", rel)
		}
		n++
		return nil
	})
	if err != nil || n < 10 {
		t.Fatalf("%d files (%v)", n, err)
	}
}

// The cross-file step on the fixture models (testdata/upgrade_assets): the
// legacy run and the upgraded one write the same bytes (the golden ALM
// model with external assets and rules by rating; a trading model whose
// sensitivities name other legacy files, which become a strategy swap and a
// portfolio override; a buy-and-hold model scaled to its liabilities), the
// upgraded run warns of no deprecated key, and upgrading again changes
// nothing.
func TestSplitAssetsRunsTheSame(t *testing.T) {
	td := copyTestdata(t)
	for _, model := range []string{"alm", "trading", "scaled"} {
		t.Run(model, func(t *testing.T) {
			dir := filepath.Join(td, "upgrade_assets", model)
			legacy := t.TempDir()
			log := runModel(t, dir, legacy)
			if !strings.Contains(log, `"assets" (a legacy asset file) is deprecated`) {
				t.Errorf("legacy run without the deprecation warning:\n%s", log)
			}
			changes, err := SplitAssets(ModelAssets{Model: filepath.Join(dir, "projection.yaml"), Financials: []string{filepath.Join(dir, "financials.yaml")},
				Runs: []string{filepath.Join(dir, "run.yaml")}})
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range changes {
				if err := c.WriteNew(); err != nil {
					t.Fatal(err)
				}
			}
			upgraded := t.TempDir()
			log = runModel(t, dir, upgraded)
			if strings.Contains(log, "deprecated") {
				t.Errorf("upgraded run warns:\n%s", log)
			}
			if !strings.Contains(log, "strategy    "+LegacyName(model)) && !strings.Contains(log, "strategy    ") {
				t.Errorf("log has no strategy line:\n%s", log)
			}
			sameTree(t, legacy, upgraded)
			again, err := SplitAssets(ModelAssets{Model: filepath.Join(dir, "projection.yaml"), Financials: []string{filepath.Join(dir, "financials.yaml")},
				Runs: []string{filepath.Join(dir, "run.yaml")}})
			if err != nil || len(again) != 0 {
				t.Errorf("upgrading again: %d changes, %v", len(again), err)
			}
		})
	}
}

// The step refuses a legacy file that still names its scenario keys, and
// -check writes nothing (SplitAssets only plans).
func TestSplitAssetsRefusesScenarioKeys(t *testing.T) {
	td := copyTestdata(t)
	dir := filepath.Join(td, "upgrade_assets", "scaled")
	legacy := filepath.Join(dir, "legacy", "assets.yaml")
	raw, _ := os.ReadFile(legacy)
	os.WriteFile(legacy, append(raw, []byte("interest_scenarios: ../../shared/interest_scenarios.yaml\n")...), 0o644)
	_, err := SplitAssets(ModelAssets{Model: filepath.Join(dir, "projection.yaml"), Financials: []string{filepath.Join(dir, "financials.yaml")}})
	if err == nil || !strings.Contains(err.Error(), "run actuarigo upgrade-scenarios") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "assets")); !os.IsNotExist(err) {
		t.Errorf("the plan wrote files")
	}
}

// LegacyName is the legacy path's name for its portfolio.
func TestLegacyNameMatchesTheLoader(t *testing.T) {
	for _, p := range []string{"assets.yaml", "a/b/assets trading.v2.yml", "x-y_z.yaml"} {
		if got, want := LegacyName(p), assets.LegacyPortfolioName(p); got != want {
			t.Errorf("%s: %q, loader %q", p, got, want)
		}
	}
}

// Kind tells the model's new files and a run file naming a sensitivities
// file apart.
func TestKindsOfAssetFiles(t *testing.T) {
	for text, want := range map[string]string{
		"projection: p.yaml\nout: o\nlines: []\nsensitivities: s.yaml\n":                  KindRun,
		"sensitivities:\n  - name: a\n    financials: f.yaml\n":                           KindSensitivities,
		"inforce: a.csv\nvaluation_date: 2026-01-31\ninvestment_expense: 0.001\n":         KindAssets,
		"investment_expense: 0.001\ndefaults: {method: haircut, rate: 0.002}\n":           KindPortfolio,
		"kind: invest_new_money\nweights: {a: 1}\nshortfall: borrow\nbought_assets: {}\n": KindStrategy,
		"kind: none\n": "",
		"asset_overlay: sba\nreplace:\n  investment_expense: 0.001\ncash: {borrowing_limit_pct: 0}\n": KindAssetOverlay,
	} {
		if got := Kind([]byte(text)); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// An asset overlay is written at format version 1.
func TestAssetOverlayVersion(t *testing.T) {
	out, _, err := Text([]byte("asset_overlay: sba\nforbid: [borrowing]\n"), KindAssetOverlay)
	if err != nil || !strings.Contains(string(out), "format_version: 1") {
		t.Fatalf("%s %v", out, err)
	}
}
