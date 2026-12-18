package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// An unchanged close run again serves its solves from the node cache, a
// unit's as the static ones, and the per-record net premium reserves, and
// writes the same results as the cold run: the VM-20 fixture's per-unit
// solves and NPR, the EBS fixture's solves over coupled lines (their values
// read back from the LCF store).
func TestUnchangedCloseServesSolves(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	t.Run("vm20", func(t *testing.T) {
		model, _ := vm20Fixture(t, `format_version: 1
basis: us_stat
horizon_years: 15
closes: closes
us_stat:
  vm20:
    npr_rates: {series: ../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}
    prudent_estimate: pe.yaml
    asset_rules: vm20_rules.yaml
`)
		settings, err := projection.LoadSettings(model.Projection)
		if err != nil {
			t.Fatal(err)
		}
		setup, err := LoadValuation(settings, "")
		if err != nil {
			t.Fatal(err)
		}
		solves, records := warmClose(t, model, setup, nil)
		if solves == 0 || records == 0 {
			t.Errorf("the unchanged close served %d solves and %d per-record reserves from the cache", solves, records)
		}
	})
	t.Run("ebs", func(t *testing.T) {
		was := runner.StoreAnyBuild(true) // the coupled lines' values are read back from the LCF store
		t.Cleanup(func() { runner.StoreAnyBuild(was) })
		model, setup, _ := ebsFixture(t)
		if solves, _ := warmClose(t, model, setup, nil); solves == 0 {
			t.Error("the unchanged close served none of its solves from the cache")
		}
	})
	t.Run("ebs coupled values swept", func(t *testing.T) {
		// A coupled line's value no longer in the LCF store: the solve
		// reading it is not served, it runs again (and stores it again).
		was := runner.StoreAnyBuild(true)
		t.Cleanup(func() { runner.StoreAnyBuild(was) })
		model, setup, _ := ebsFixture(t)
		sweep := func(f *Folder, cold *RunResult) {
			gone := map[string]bool{}
			for _, n := range cold.Report.Nodes {
				out, _ := cold.Report.Output(n.ID)
				if r, ok := out.(*compile.Result); ok && r.Solve != nil {
					for _, byLine := range r.Solve.Lines {
						for _, v := range byLine {
							gone[string(v.Key)+".gob.gz"] = true
						}
					}
				}
			}
			removed := 0
			err := filepath.WalkDir(f.StoreDir, func(path string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() && gone[d.Name()] {
					removed++
					return os.Remove(path)
				}
				return err
			})
			if err != nil || removed == 0 {
				t.Fatalf("swept %d LCF entries: %v", removed, err)
			}
		}
		if solves, _ := warmClose(t, model, setup, sweep); solves != 0 {
			t.Errorf("%d solves served with their coupled lines' values swept", solves)
		}
	})
}

// warmClose runs a close of model twice, unchanged, and checks the second
// run's results are the first's, as Verify compares them (between, when
// given, runs between the two); it is the solves and the per-record
// reserves the second served from the cache.
func warmClose(t *testing.T, model Model, setup reporting.Setup, between func(*Folder, *RunResult)) (solves, records int) {
	t.Helper()
	ctx := context.Background()
	folder := open(t, setup, model)
	p, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	cold, err := p.Run(ctx)
	if err != nil || len(cold.Failed) > 0 {
		t.Fatalf("cold run %+v %v", cold, err)
	}
	coldResults := filepath.Join(t.TempDir(), "cold")
	if err := os.CopyFS(coldResults, os.DirFS(filepath.Join(p.Dir, ResultsFolder))); err != nil {
		t.Fatal(err)
	}
	if between != nil {
		between(folder, cold)
	}
	warm, err := p.Run(ctx)
	if err != nil || len(warm.Failed) > 0 {
		t.Fatalf("warm run %+v %v", warm, err)
	}
	for _, n := range warm.Report.Nodes {
		out, ok := cold.Report.Output(n.ID)
		r, isResult := out.(*compile.Result)
		if !ok || !isResult || n.State != rungraph.Cached {
			continue
		}
		switch {
		case r.Solve != nil:
			solves++
		case r.Records != nil:
			records++
		}
	}
	// A node only cached nodes read is pruned (VB01_13a): its file holds
	// its key, which Verify takes as reproduced (withoutPruned).
	warmResults := filepath.Join(p.Dir, ResultsFolder)
	differ, _, err := sameFiles(coldResults, warmResults)
	if differ = withoutPruned(differ, warmResults, cold.Report); err != nil || len(differ) > 0 {
		t.Errorf("the warm close's results differ from the cold close's: %s %v", strings.Join(differ, ", "), err)
	}
	return solves, records
}
