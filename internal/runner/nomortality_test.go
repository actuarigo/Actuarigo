package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A line on the shipped no-mortality table gets a warning in the run log;
// the other lines do not.
func TestNoMortalityWarning(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	table, _ := filepath.Abs("../../tables/no_mortality.csv")
	body := "extends: " + filepath.ToSlash(filepath.Join(td, "liability_assumptions_fda.yaml")) + "\nmortality:\n  table: " + filepath.ToSlash(table) + "\n"
	basis := filepath.Join(t.TempDir(), "fda_no_mortality.yaml")
	if err := os.WriteFile(basis, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	if err := Run(context.Background(), Options{Projection: withFixtureScenarios(t, writeScenarioProjection(t, basis)), Nonforfeiture: "none", Financials: "none",
		Out: t.TempDir(), Log: &log}); err != nil {
		t.Fatal(err)
	}
	want := "warning     fda1: mortality table is no_mortality.csv (no deaths projected)"
	if !strings.Contains(log.String(), want) {
		t.Fatalf("no %q in the log:\n%s", want, log.String())
	}
	if strings.Count(log.String(), "no deaths projected") != 1 {
		t.Fatalf("the warning is not for fda1 only:\n%s", log.String())
	}
}
