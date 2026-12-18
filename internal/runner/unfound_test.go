package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The one thing that stops a run (UI02_2a, "Unfound files"): a file the
// run points at that cannot be found or read, a table path or the in-force
// file. The run stops with a message naming the file in plain words, not
// led by an engine key name (mortality.table).
func TestUnfoundFilesStopTheRun(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(td, "liability_assumptions_fda.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's own table paths are relative to testdata: an extends
	// keeps them, and the missing table is this file's own.
	table := filepath.Join(dir, "no_such_table.csv")
	basis := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(basis, []byte("extends: "+filepath.Join(td, "liability_assumptions_fda.yaml")+"\nmortality: {table: no_such_table.csv}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = raw
	for _, c := range []struct {
		name, basis, inforce, file string
	}{
		{"table", basis, filepath.Join(td, "modelpoints_fda.csv"), table},
		{"in-force file", filepath.Join(td, "liability_assumptions_fda.yaml"), filepath.Join(dir, "no_such_inforce.csv"), filepath.Join(dir, "no_such_inforce.csv")},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n  - name: annuities\n    product: fda\n" +
				"    inforce: " + c.inforce + "\n    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_fda.yaml") + "\n    assumptions: " + c.basis + "\n"
			p := filepath.Join(t.TempDir(), "projection.yaml")
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			o := Options{Projection: withFixtureScenarios(t, p), Nonforfeiture: "none", Financials: "none", Out: t.TempDir()}
			err := Run(context.Background(), o)
			if err == nil {
				t.Fatal("the run did not stop")
			}
			msg := err.Error()
			if !strings.Contains(msg, filepath.Base(c.file)) || !strings.Contains(msg, "cannot be found") {
				t.Errorf("the message does not name the file in plain words: %s", msg)
			}
			if strings.Contains(msg, "mortality.table") || strings.Contains(msg, "inforce:") {
				t.Errorf("the message leads with an engine key: %s", msg)
			}
		})
	}
}
