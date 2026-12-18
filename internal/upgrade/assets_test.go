package upgrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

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
	if filepath.Ext(path) == ".csv" {
		raw = withoutItemColumns(raw)
	}
	return sha256s.ReplaceAll(raw, []byte("SHA"))
}

// withoutItemColumns is a CSV file's bytes without its trailing expense
// and commission item columns (internal/runner/costitem_output.go: after
// every other column, named expense_, commission_ or item_), in the header
// and in every row as long: the file as the old run wrote it, before the
// items had columns. A file without them is returned as is.
func withoutItemColumns(raw []byte) []byte {
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return raw
	}
	width, keep := len(rows[0]), len(rows[0])
	for keep > 0 {
		h := rows[0][keep-1]
		if h == "commission_chargebacks" || h == "commission_base_per_policy" ||
			!(strings.HasPrefix(h, "expense_") || strings.HasPrefix(h, "commission_") || strings.HasPrefix(h, "item_")) {
			break
		}
		keep--
	}
	if keep == width {
		return raw
	}
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	for _, row := range rows {
		if len(row) == width {
			row = row[:keep]
		}
		_ = w.Write(row)
	}
	w.Flush()
	return out.Bytes()
}

// savedTree fails unless an output folder holds every file a saved list
// names (legacy_outputs.sha256: each file's path and the SHA-256 of its
// content as compared, its SHA-256s masked and the copied tree's root as
// ROOT), byte for byte.
func savedTree(t *testing.T, out, list, root string) {
	t.Helper()
	raw, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		rel, want, _ := strings.Cut(l, "  ")
		if _, err := os.Stat(filepath.Join(out, rel)); err != nil {
			t.Errorf("%s: not in the upgraded run's output", rel)
			continue
		}
		got := sha256.Sum256([]byte(strings.ReplaceAll(string(content(t, filepath.Join(out, rel))), root, "ROOT")))
		if hex.EncodeToString(got[:]) != want {
			t.Errorf("%s differs from the old file's run", rel)
		}
		n++
	}
	if n < 10 {
		t.Fatalf("%d files", n)
	}
}

// The cross-file step on the fixture models (testdata/upgrade_assets): the
// upgraded run writes what the old single asset file's run wrote, saved
// from it before that file stopped being read (TD1c; each model's
// legacy_outputs.sha256, run_inputs.csv and run_manifest.yaml left out, as
// they name the files each run read): the golden ALM model with external
// assets and rules by rating; a trading model whose sensitivities name
// other legacy files, which become a strategy swap and a portfolio
// override; a buy-and-hold model scaled to its liabilities. The upgraded
// run warns of no deprecated key, and upgrading again changes nothing.
func TestSplitAssetsRunsTheSame(t *testing.T) {
	td := copyTestdata(t)
	for _, model := range []string{"alm", "trading", "scaled"} {
		t.Run(model, func(t *testing.T) {
			dir := filepath.Join(td, "upgrade_assets", model)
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
			log := runModel(t, dir, upgraded)
			if strings.Contains(log, "deprecated") {
				t.Errorf("upgraded run warns:\n%s", log)
			}
			if !strings.Contains(log, "strategy    "+LegacyName(model)) && !strings.Contains(log, "strategy    ") {
				t.Errorf("log has no strategy line:\n%s", log)
			}
			savedTree(t, upgraded, filepath.Join(dir, "legacy_outputs.sha256"), filepath.Dir(td))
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

// LegacyName is the name the old single asset file's loader gave its
// portfolio (assets.LegacyPortfolioName, written out here since that loader
// is gone, TD1c), which the outputs carry.
func TestLegacyNameMatchesTheLoader(t *testing.T) {
	for p, want := range map[string]string{"assets.yaml": "assets", "a/b/assets trading.v2.yml": "assets_trading_v2", "x-y_z.yaml": "x-y_z"} {
		if got := LegacyName(p); got != want {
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
