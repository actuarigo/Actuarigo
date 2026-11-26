package compile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
)

// UP2d §1.2: the asset rules a close's at_close entry names for VM-20 are
// the ones that close runs under and snapshots, with the tables they name;
// an earlier close keeps the standing file's; ForClose takes the entry's
// us_stat: key as no setting of the basis.
func TestCloseAssetRulesSnapshot(t *testing.T) {
	src, err := filepath.Abs("../../testdata/reporting/us_stat_two_entities")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "us_stat_two_entities")
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	// The close's own rules: the standing file's, on the 2027 tables.
	rules, _ := os.ReadFile(filepath.Join(dir, "a", "asset_rules.yaml"))
	own := filepath.Join(dir, "a", "a_stat", "asset_rules", "2027-01-31.yaml")
	if err := os.MkdirAll(filepath.Dir(own), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(own, []byte(strings.ReplaceAll(string(rules), "../naic/2026-01-31/", "../../../naic/2027-01-31/")), 0o644); err != nil {
		t.Fatal(err)
	}
	val := filepath.Join(dir, "a", "valuation.yaml")
	raw, _ := os.ReadFile(val)
	body := string(raw) + "  2027-01-31:\n    market: ../market/2027-01-31.yaml\n    us_stat:\n      vm20: {asset_rules: a_stat/asset_rules/2027-01-31.yaml}\n"
	if err := os.WriteFile(val, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	setup, err := reporting.LoadSetup(val, "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	plans, err := LoadPlans(setup, StoreBuiltins(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		date, rules, tables string
	}{
		{"2026-01-31", filepath.Join(dir, "a", "asset_rules.yaml"), filepath.Join(dir, "naic", "2026-01-31")},
		{"2027-01-31", own, filepath.Join(dir, "naic", "2027-01-31")},
		{"2027-12-31", own, filepath.Join(dir, "naic", "2027-01-31")},
	} {
		at, _, err := ForClose(setup, plans, c.date)
		if err != nil {
			t.Fatalf("%s: %v", c.date, err)
		}
		files := SettingFiles(at, plans[0])
		if !slices.Contains(files, c.rules) {
			t.Errorf("%s: the rules %s not among the files held: %q", c.date, c.rules, files)
		}
		for _, n := range []string{"table_a.csv", "tables_f_g.csv", "tables_h_i.csv"} {
			if !slices.Contains(files, filepath.Join(c.tables, n)) {
				t.Errorf("%s: the table %s not held: %q", c.date, filepath.Join(c.tables, n), files)
			}
		}
		other := map[string]string{"2026-01-31": "2027-01-31", "2027-01-31": "2026-01-31", "2027-12-31": "2026-01-31"}[c.date]
		if slices.Contains(files, filepath.Join(dir, "naic", other, "table_a.csv")) {
			t.Errorf("%s: holds the %s tables too: %q", c.date, other, files)
		}
	}
}

// UP2d §2: the chapters each block's records fall in, read from the model
// without a close: on the two-entity fixture a_term holds legacy formula
// reserves and VM-20 records, entity b's b_term VM-20 alone.
func TestBlockChapters(t *testing.T) {
	dir, err := filepath.Abs("../../testdata/reporting/us_stat_two_entities")
	if err != nil {
		t.Fatal(err)
	}
	setup, err := reporting.LoadSetup(filepath.Join(dir, "a", "valuation.yaml"), "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	plans, err := LoadPlans(setup, StoreBuiltins(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	model, err := PreviewModel(runner.Options{Projection: filepath.Join(dir, "projection.yaml"), Reserves: "none", Nonforfeiture: "none", Financials: "none"}, "2026-01-31", 3)
	if err != nil {
		t.Fatal(err)
	}
	got, err := BlockChapters(setup, plans[0], model)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got["a_term"], []string{"legacy", "vm20"}) || !slices.Equal(got["b_term"], []string{"vm20"}) {
		t.Errorf("the blocks' chapters: %v", got)
	}
	if none, err := BlockChapters(setup, nil, model); none != nil || err != nil {
		t.Errorf("no plan: %v %v", none, err)
	}
}
