package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// Both layouts read a table relative to their own file. A rerun with
// the store enabled must use the new values even when no YAML changed.
func TestMappingTableInputs(t *testing.T) {
	was := StoreAnyBuild(true)
	t.Cleanup(func() { StoreAnyBuild(was) })
	const bonds = "formats/assets/starter_bonds.yaml"
	const life = "iul_inforce_layout.yaml"
	const defaults = "assets/defaults.csv"
	const faces = "faces.csv"
	dir := earnedModel(t, map[string]string{
		bonds:    fileText(t, bonds, "{column: default_rate}", "{from_table: ../../assets/defaults.csv}"),
		life:     fileText(t, life, "{column: face}", "{from_table: faces.csv}"),
		defaults: "rating,value\nAAA,0\nAA,0\nA,0.0005\nBBB,0.003\nBB,0.005\n",
		faces:    "plan_code,value\nIUL1,250000\n",
	})
	run := func() string {
		o := earnedOptions(dir, t.TempDir())
		runLogged(t, o)
		rows := readCSV(t, filepath.Join(o.Out, "run_inputs.csv"))
		for _, file := range []string{defaults, faces} {
			path := filepath.Join(dir, file)
			want, err := fileSHA256(path)
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			for _, row := range rows {
				if row[1] == path {
					n++
					if row[0] != "table" || row[4] != want {
						t.Errorf("wrong role or hash for %s: %v", file, row)
					}
				}
			}
			if n != 1 {
				t.Errorf("%s recorded %d times, want once", file, n)
			}
		}
		return o.Out
	}
	before := run()
	for _, edit := range []struct{ file, old, new, output, group, column string }{
		{defaults, "0.0005", "0.05", "asset_cashflows.csv", "", "default_losses"},
		{faces, "250000", "300000", "iul/aggregate_cashflows.csv", "ALL", "death_benefits"},
	} {
		path := filepath.Join(dir, edit.file)
		data := strings.Replace(readFile(t, path), edit.old, edit.new, 1)
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		after := run()
		values := func(out string) []float64 {
			return colValues(t, filepath.Join(out, edit.output), edit.group, edit.column)
		}
		a, b := values(before), values(after)
		if len(a) < 2 || len(a) != len(b) || !(b[1] > a[1]) {
			t.Fatalf("%s did not increase after editing %s", edit.column, edit.file)
		}
		t.Logf("%s row 2: %g -> %g", edit.column, a[1], b[1])
		before = after
	}
}

func TestUniverseMappingInputs(t *testing.T) {
	const strategy = "strategies/starter_fixed.yaml"
	raw := fileText(t, strategy)
	i, j := strings.Index(raw, "weights:"), strings.Index(raw, "spreads:")
	if i < 0 || j < i {
		t.Fatal("missing weights or spreads in starter strategy")
	}
	raw = raw[:i] + "shortfall: sell_shortest\nuniverse: {file: universe.csv, layout: format.yaml}\n" + raw[j:]
	dir := earnedModel(t, map[string]string{
		strategy:                  raw,
		"strategies/universe.csv": "name,term_years,frequency,rating,weight\ncorp_a_10y,10,2,A,0.6\ncorp_bbb_5y,5,2,BBB,0.4\n",
		"strategies/format.yaml": `name: universe
record: purchase_universe
file: {type: delimited, delimiter: ",", header: true}
fields:
  name: {column: name}
  term_years: {column: term_years}
  frequency: {column: frequency}
  rating: {column: rating}
  spread: {from_table: ../rates.csv}
  weight: {column: weight}
`,
		"rates.csv": "rating,value\nA,0.01\nBBB,0.015\n",
	})
	o := earnedOptions(dir, t.TempDir())
	runLogged(t, o)
	path := filepath.Join(dir, "rates.csv")
	if !strings.Contains(readFile(t, filepath.Join(o.Out, "run_inputs.csv")), "\ntable,"+path+",") {
		t.Fatal("missing purchase universe table")
	}
	m, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	entry := preparedEntry{files: stamps(m.sh.finCfg.Assets)}
	if err := os.WriteFile(path, []byte("rating,value\nA,0.023\nBBB,0.015\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !entry.stale() {
		t.Fatal("universe edit did not invalidate prepared holdings")
	}
}

func TestPoolFilesDeferTableHashes(t *testing.T) {
	dir := t.TempDir()
	spreads := filepath.Join(dir, "spreads.csv")
	costs := filepath.Join(dir, "loss.csv")
	for _, path := range []string{spreads, costs} {
		if err := os.WriteFile(path, []byte("test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := newRunInputs()
	r.recordAssets(&assets.Config{
		Pool:         &assets.PoolInfo{},
		Spreads:      &assets.SpreadTable{File: spreads},
		DefaultCosts: &assets.DefaultCosts{ExpectedLossTable: costs},
	})
	for _, path := range []string{spreads, costs} {
		i, ok := r.at[path]
		if !ok || r.files[i].role != "table" || r.files[i].sha != "" || r.files[i].read != nil {
			t.Errorf("expected only the table path during enumeration for %s, got %+v", path, r.files)
		}
	}
}
