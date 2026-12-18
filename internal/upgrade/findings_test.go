package upgrade

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// tradingBeside is the trading fixture model with its legacy asset files
// beside the model, not in legacy/: a relative path in one, rebased to the
// strategies folder, then reads differently from the legacy file's folder.
func tradingBeside(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(copyTestdata(t), "upgrade_assets", "trading")
	edit := func(path string, from, to string) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(raw), from, to)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"assets_trading.yaml", "assets_mix.yaml", "assets_trading_defaults_up.yaml"} {
		if err := os.Rename(filepath.Join(dir, "legacy", f), filepath.Join(dir, f)); err != nil {
			t.Fatal(err)
		}
		edit(filepath.Join(dir, f), "../../shared/", "../shared/")
	}
	edit(filepath.Join(dir, "financials.yaml"), "legacy/", "")
	for _, f := range []string{"financials_mix.yaml", "financials_defaults_up.yaml"} {
		edit(filepath.Join(dir, "sens", f), "../legacy/", "../")
	}
	return dir
}

// Each strategy file the step writes, a sensitivity's included, names the
// spread table its legacy file named (group 128, LIM-DATA-018): rendering
// a strategy to compare it does not move the path the written file reads.
func TestSplitAssetsKeepsSpreadTables(t *testing.T) {
	dir := tradingBeside(t)
	changes, err := SplitAssets(ModelAssets{Model: filepath.Join(dir, "projection.yaml"), Financials: []string{filepath.Join(dir, "financials.yaml")},
		Runs: []string{filepath.Join(dir, "run.yaml")}})
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.Abs(filepath.Join(dir, "..", "shared", "spreads_by_rating_term.csv"))
	n := 0
	for _, c := range changes {
		if c.Kind != KindStrategy {
			continue
		}
		doc, err := yamlx.ParseText(c.New, c.Path)
		if err != nil {
			t.Fatal(err)
		}
		table := doc.At("spreads.table")
		if table == nil {
			t.Fatalf("%s: no spread table:\n%s", c.Path, c.New)
		}
		if got := yamlx.Rel(c.Path, table.Str); got != want {
			t.Errorf("%s: spread table %s reads %s, want %s", filepath.Base(c.Path), table.Str, got, want)
		}
		n++
	}
	if n < 2 {
		t.Fatalf("%d strategy files, want the model's and a sensitivity's", n)
	}
}

// The crediting rules' retired method (group 127, LIM-DATA-016): the
// upgrade drops a method: specified, after which the basis loads as it did
// without it; any other method, or earned, stops the upgrade with the way
// to write it now, instead of calling the file current.
func TestUpgradeRetiredCreditingMethod(t *testing.T) {
	td := copyTestdata(t)
	orig := filepath.Join(td, "liability_assumptions_fda.yaml")
	raw, err := os.ReadFile(orig)
	if err != nil {
		t.Fatal(err)
	}
	with := func(name, add string) string {
		if !strings.Contains(string(raw), "  crediting:\n") {
			t.Fatal("fixture has no crediting block")
		}
		p := filepath.Join(td, name)
		if err := os.WriteFile(p, []byte(strings.Replace(string(raw), "  crediting:\n", "  crediting:\n"+add, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	specified := with("fda_specified.yaml", "    method: specified      # the old selector\n")
	if _, err := load(t, KindLiability, specified); err == nil || !strings.Contains(err.Error(), "method is gone") {
		t.Fatalf("the loader should refuse the old method: %v", err)
	}
	c, err := File(specified, KindLiability)
	if err != nil || c == nil {
		t.Fatalf("upgrade: %v, change %v", err, c)
	}
	if err := c.Write(); err != nil {
		t.Fatal(err)
	}
	want, err := load(t, KindLiability, orig)
	if err != nil {
		t.Fatal(err)
	}
	// The upgraded text, read where the original is (the same file name).
	if err := os.WriteFile(orig, c.New, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := load(t, KindLiability, orig)
	if err != nil {
		t.Fatalf("upgraded basis does not load: %v\n%s", err, c.New)
	}
	zeroHashes(got)
	zeroHashes(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("upgraded basis loads differently from the basis without the method:\n%s", c.New)
	}
	if err := os.WriteFile(orig, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	for name, add := range map[string]string{
		"fda_earned.yaml":      "    method: earned\n",
		"fda_earned_key.yaml":  "    method: specified\n    earned: {spread: -0.01}\n",
		"fda_other_value.yaml": "    method: scenario\n",
	} {
		p := with(name, add)
		before, _ := os.ReadFile(p)
		_, err := File(p, KindLiability)
		if err == nil || !strings.Contains(err.Error(), "earned_rate: portfolio") {
			t.Errorf("%s: got %v, want the way to write it now", name, err)
		}
		if after, _ := os.ReadFile(p); string(after) != string(before) {
			t.Errorf("%s was changed", name)
		}
	}
}
