package aoc

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestExpectedRollsSinkingFundSchedule(t *testing.T) {
	f, model, dir := productOracleInputs(t)
	holdings := filepath.Join(dir, "assets/holdings.csv")
	body := strings.TrimSpace(ebsRead(t, holdings))
	lines := strings.Split(body, "\n")
	lines[0] += ",sink_start_date,sink_amount,sink_frequency"
	lines[1] += ",,,"
	lines[2] += ",2026-02-28,10,12"
	write(t, holdings, strings.Join(lines, "\n")+"\n")
	layout := filepath.Join(dir, "assets/layout.yaml")
	write(t, layout, ebsRead(t, layout)+"  sink_start_date: {column: sink_start_date}\n  sink_amount: {column: sink_amount}\n  sink_frequency: {column: sink_frequency}\n")
	p := runExpectedSegmentClose(t, f, model, dir)
	got := expectedHoldings(t, f, p)
	if !strings.Contains(got["holdings.csv"], "\nretained,fixed,220,") {
		t.Errorf("expected the sinking fund's first three payments to run off: %s", got["holdings.csv"])
	}
	found := false
	for file, b := range got {
		if strings.Contains(file, "principal_schedule") && strings.Contains(b, "\nretained,2026-05-31,") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected the sinking fund's later payments in the rolled schedule: %v", got)
	}
}
