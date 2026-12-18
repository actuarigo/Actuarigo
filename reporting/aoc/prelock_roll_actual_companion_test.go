package aoc

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestExpectedRollsAndRestoresCurrentCompanionSchedule(t *testing.T) {
	f, model, dir := productOracleInputs(t)
	hp := filepath.Join(dir, "assets/holdings.csv")
	sp := filepath.Join(dir, "assets/principal.yaml")
	write(t, sp, "name: principal\nrecord: bond_principal_schedule\nfile: {type: delimited, header: true}\nfields:\n  asset_id: {column: asset_id}\n  date: {column: date}\n  amount: {column: amount}\n")
	write(t, filepath.Join(dir, "assets/old_principal.csv"), "asset_id,date,amount\nretained,2026-04-30,10\nretained,2026-05-31,10\n")
	write(t, filepath.Join(dir, "assets/new_principal.csv"), "asset_id,date,amount\nnew_bond,2026-05-31,12\n")
	write(t, model.Projection, strings.Replace(ebsRead(t, model.Projection), "layout: assets/layout.yaml, assumptions:", "layout: assets/layout.yaml, companions: [{file: assets/old_principal.csv, layout: assets/principal.yaml}], assumptions:", 1))
	p := runExpectedSegmentClose(t, f, model, dir, func() {
		write(t, hp, strings.Replace(ebsRead(t, hp), "retained,", "new_bond,", 1))
		write(t, model.Projection, strings.Replace(ebsRead(t, model.Projection), "assets/old_principal.csv", "assets/new_principal.csv", 1))
	})
	got := expectedHoldings(t, f, p)
	if !strings.Contains(got["holdings.csv"], "\nretained,") {
		t.Fatalf("prior holding was not rolled: %v", got)
	}
	const rolledName = ".holdings.csv.aoc-principal_schedule_t3.csv"
	if rolled := got[rolledName]; !strings.Contains(rolled, "\nretained,2026-05-31,") || strings.Contains(rolled, "2026-04-30") {
		t.Fatalf("expected run-off has the wrong remaining schedule: %q", rolled)
	}
	for _, row := range []string{ExperienceAsset, EconomicSpreads} {
		got := rungHoldings(t, f, p, row)
		if !strings.Contains(got["holdings.csv"], "\nnew_bond,") || got["new_principal.csv"] != "asset_id,date,amount\nnew_bond,2026-05-31,12\n" {
			t.Fatalf("%s did not restore the current holding and its schedule: %v", row, got)
		}
		if _, ok := got[rolledName]; ok {
			t.Fatalf("%s contains the expected run-off schedule", row)
		}
	}
}
