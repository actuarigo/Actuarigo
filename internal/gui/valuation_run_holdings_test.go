package gui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A portfolio nothing in the valuation reads (no scenario-based block's
// segment holds it) whose holdings file cannot be found does not stop the
// run; the holdings of the scenario-based block's segment, missing, still
// do: the one red stop, naming the file.
func TestValuationRunUnreadPortfolioMissing(t *testing.T) {
	s, dir := valuationServer(t, false)
	model := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(model)
	spare := "  - name: spare\n    assumptions: assets/assumptions.yaml\n    classes:\n      - {name: spare, file: assets/spare_holdings.csv, layout: assets/layout.yaml, assumptions: assets/class_assumptions.yaml}\nasset_strategies:\n"
	next := strings.Replace(string(raw), "asset_strategies:\n", spare, 1)
	if next == string(raw) {
		t.Fatal("the fixture's asset strategies moved")
	}
	if err := os.WriteFile(model, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
	ebsCloseMade(t, dir, "ebs")
	end := runValuationOf(t, s, "ebs")
	if end.Error != "" || end.FileError {
		t.Fatalf("an unread portfolio's missing file stopped the run: %+v", end)
	}
	if r := homeRows(homeOf(t, s))[0]; r["state"] != "up_to_date" {
		t.Fatalf("Home after the run: %v\n%s", r, end.Log)
	}
	if err := os.Remove(filepath.Join(dir, "assets/holdings.csv")); err != nil {
		t.Fatal(err)
	}
	end = runValuationOf(t, s, "ebs")
	if end.Error != "The holdings file assets/holdings.csv (portfolio fw_7) cannot be found" || !end.FileError {
		t.Fatalf("the scenario-based block's holdings missing: %+v", end)
	}
}

// A standalone block the valuation covers reads its segment's holdings for
// its deficit even when its method is not scenario-based, so its missing
// holdings file is the run's one stop too; a pooled block's covering reads
// none.
func TestValuationRunStandaloneHoldingsMissing(t *testing.T) {
	_, dir := valuationServer(t, false)
	model := filepath.Join(dir, "projection.yaml")
	m, err := runner.LoadModel(runner.Options{Projection: model, Reserves: "none", Nonforfeiture: "none", Financials: "none"})
	if err != nil {
		t.Fatal(err)
	}
	st := m.Settings()
	if err := os.Remove(filepath.Join(dir, "assets/holdings.csv")); err != nil {
		t.Fatal(err)
	}
	var stop *runFileStop
	if err := missingHoldings(st, model, nil, []string{"deal_7", "general"}); !errors.As(err, &stop) {
		t.Fatalf("the standalone block's holdings missing: %v", err)
	}
	if err := missingHoldings(st, model, nil, []string{"general"}); err != nil {
		t.Fatalf("a pooled block alone stopped the run: %v", err)
	}
}
