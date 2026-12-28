package period

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting/adequacy"
)

const analysisNode = "us_stat/asset_adequacy/entity=us_legacy"

func TestAdequacyParity(t *testing.T) {
	m, s, _ := usStatFixture(t)
	path := s.File
	original := strings.Replace(readText(t, path), "horizon_years: 15", "horizon_years: 1", 1)
	write(t, path, original)
	f := open(t, s, m)
	ctx := context.Background()
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	var baseGraph string
	run := func(extra string) map[string]string {
		t.Helper()
		write(t, path, original+extra)
		if err := p.Refresh(nil); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Run(ctx); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{}
		for _, name := range []string{CloseResultsFile, RequirementsFile} {
			files[name] = readText(t, filepath.Join(p.Dir, name))
		}
		dir := filepath.Join(p.Dir, ResultsFolder)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !e.IsDir() {
				files[e.Name()] = readText(t, filepath.Join(dir, e.Name()))
			}
		}
		// The display graph is bound to the exact source YAML, including
		// edits that change no calculation. Check that binding independently.
		raw := files[DisplayGraphFile]
		delete(files, DisplayGraphFile)
		inputs, err := p.Inputs()
		if err != nil {
			t.Fatal(err)
		}
		key := DisplaySnapshotKey(inputs)
		if !strings.Contains(raw, "snapshot: "+key) {
			t.Fatal("wrong display snapshot")
		}
		if !strings.Contains(extra, "enabled: true") {
			graph := strings.Replace(raw, key, "", 1)
			if baseGraph != "" && graph != baseGraph {
				t.Error("disabled graph changed beyond the snapshot identity")
			}
			baseGraph = graph
		}
		return files
	}
	base := run("")
	before, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	checkOff := func(extra string) {
		t.Helper()
		got := run(extra)
		if !maps.Equal(base, got) {
			for k, v := range got {
				if base[k] != v {
					t.Errorf("different %s", k)
				}
			}
			t.Fatalf("result files %d vs %d", len(base), len(got))
		}
		after, err := p.Inputs()
		if err != nil || len(after) != len(before) {
			t.Fatalf("inputs %d vs %d: %v", len(after), len(before), err)
		}
		for i, b := range before {
			a := after[i]
			if a.File != b.File || a.Role != b.Role || a.Role != RoleSetup && a != b {
				t.Fatalf("input %v vs %v", b, a)
			}
		}
	}
	checkOff("us_stat: {asset_adequacy: {}}\n")
	off := "us_stat: {asset_adequacy: {us_legacy: {enabled: false}}}\nat_close: {2026-01-31: {asset_adequacy: {us_legacy: {ledger: absent.csv}}}}\n"
	checkOff(off)
	t.Logf("%d identical output files, %d inputs", len(base), len(before))
	ledger := filepath.Join(filepath.Dir(path), "ledger.csv")
	write(t, ledger, adequacy.Headers["ledger"]+"\nannuity,1,,,,,\n")
	on := "us_stat: {asset_adequacy: {us_legacy: {enabled: true, sets: [ny7]}}}\nat_close: {2026-01-31: {asset_adequacy: {us_legacy: {ledger: ledger.csv}}}}\n"
	enabled := run(on)
	for k, v := range base {
		if enabled[k] != v {
			t.Errorf("enabled changed %s", k)
		}
	}
	if len(enabled) != len(base)+1 {
		t.Fatalf("got %d files, expected one extra", len(enabled))
	}
	a, err := readNode(p.Dir, analysisNode)
	if err != nil || a.NotComputed == "" || a.SuccessfulNoScalar || len(a.Scalars) != 0 || len(a.Path) != 0 || a.Scenarios != nil {
		t.Fatalf("analysis: %+v %v", a, err)
	}
	for _, name := range regimes.Names() {
		if name == "aat" {
			t.Fatal("optional plan became a basis")
		}
	}
	write(t, ledger, adequacy.Headers["ledger"]+"\nannuity,2,,,,,\n")
	changed := run(on)
	b, err := readNode(p.Dir, analysisNode)
	if err != nil || a.Key == b.Key {
		t.Fatalf("unchanged analysis: %v", err)
	}
	for k, v := range base {
		if changed[k] != v {
			t.Errorf("refresh changed %s", k)
		}
	}
	checkOff(off)
}

func TestAdequacySigned(t *testing.T) {
	m, dir := twoEntities(t)
	shortened(t, dir)
	path := filepath.Join(dir, "b", "shortened.yaml")
	write(t, path, readText(t, path)+"\nus_stat: {asset_adequacy: {b: {enabled: true}}}\nat_close: {2026-01-31: {asset_adequacy: {b: {ledger: ledger.csv}}}}\n")
	ledger := filepath.Join(dir, "b", "ledger.csv")
	write(t, ledger, adequacy.Headers["ledger"]+"\n")
	f, p, _ := firstClose(t, m, "b_stat")
	reopened, err := f.Get(p.Date)
	if err != nil {
		t.Fatal(err)
	}
	node, err := readNode(reopened.Dir, "us_stat/asset_adequacy/entity=b")
	if err != nil || !strings.Contains(node.NotComputed, "No scenario sets") || node.SuccessfulNoScalar || len(node.Scalars) != 0 {
		t.Fatalf("reopened analysis: %+v, %v", node, err)
	}
	if err := reopened.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	write(t, ledger, "broken\n")
	write(t, path, "broken\n")
	old := f.StoreDir
	f.StoreDir = filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(old, f.StoreDir); err != nil {
		t.Fatal(err)
	}
	f.st, err = store.Open(f.StoreDir)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(f.StoreDir, "optional", "aat", "plan.yaml"), "broken\n")
	v, err := f.Verify(context.Background(), p.Date)
	if err != nil || len(v.Differ) > 0 {
		t.Fatalf("verify %+v %v", v, err)
	}
	t.Logf("replayed %d files", v.Files)
}
