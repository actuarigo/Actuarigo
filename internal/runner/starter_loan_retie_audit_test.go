//go:build audit

package runner

import (
	"context"
	"io"
	"path/filepath"
	"testing"
)

func TestAuditStarterUniversalLifeExercisesLoanExits(t *testing.T) {
	// The accepted loan exit calculation has a separate numerical regression.
	// This witness checks the expectation that it moves the shipped starter.
	model, err := LoadModel(Options{
		Projection:    filepath.Join("..", "..", "examples", "starter", "model", "config", "projections", "all_blocks.projection.yaml"),
		Nonforfeiture: "none", Financials: "none", Log: io.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := model.ProjectLine(context.Background(), LineRun{Line: "us_ulsg"})
	if err != nil {
		t.Fatal(err)
	}
	total := value.Total()
	if total.Records == 0 {
		t.Fatal("no starter universal life records projected")
	}
	if total.Loans == nil || total.Loans.PVNetting == 0 {
		t.Errorf("starter universal life has no loan recoveries across %d records, so the exit-interest change cannot move it", total.Records)
	}
}
