//go:build starter

package runner

import (
	"context"
	"path/filepath"
	"testing"
)

// TestStarterRunInputs runs the starter model over a short horizon: every
// file the run opens is in run_inputs.csv (verifyInputs), as the frozen
// examples' runs check for theirs (TestLegacyExamplesRun).
func TestStarterRunInputs(t *testing.T) {
	config, err := filepath.Abs("../../examples/starter/model/config")
	if err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(t.TempDir(), "projection.yaml")
	writeTable(t, proj, "extends: "+filepath.Join(config, "projection.yaml")+"\nvaluation_date: 2025-12-31\nhorizon_years: 1\ntime_step: monthly\n")
	o := Options{Projection: proj, Nonforfeiture: "none", Financials: filepath.Join(config, "financials.yaml"), Out: t.TempDir()}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	readInputs(t, o.Out)
}
