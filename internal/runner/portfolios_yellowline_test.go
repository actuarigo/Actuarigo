package runner

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
)

// AM3d: a portfolio with structured holdings below A gets a yellow_line
// row per holding (its rating, or blank) and a summary row with the count
// and the message in asset_load_report.csv, and one run log line; a
// portfolio with none gets neither.
func TestYellowLineReportAndLog(t *testing.T) {
	pool := &assets.PoolInfo{Portfolios: []assets.PortfolioInfo{
		{Name: "a", Assumptions: &assets.PortfolioAssumptions{}, Structured: 3,
			YellowLine: []assets.YellowLineHolding{{ID: "S1", Rating: "BBB"}, {ID: "S2"}}},
		{Name: "b", Assumptions: &assets.PortfolioAssumptions{}, Bonds: 1},
	}, YellowLine: []string{"S1", "S2"}}
	dir := t.TempDir()
	if err := writeAssetLoadReport(dir, &financials.Config{Assets: &assets.Config{Pool: pool}}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range readCSV(t, filepath.Join(dir, "asset_load_report.csv"))[1:] {
		if r[1] == "yellow_line" {
			got = append(got, r[0]+"|"+r[2]+"|"+r[9])
		}
	}
	want := []string{"a|BBB|S1", "a|blank|S2", "a|2 structured|" + assets.YellowLineMessage}
	if !slices.Equal(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
	var log bytes.Buffer
	printPool(&log, &assets.Config{Pool: pool}, nil)
	var lines []string
	for _, l := range strings.Split(log.String(), "\n") {
		if strings.Contains(l, assets.YellowLineMessage) {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "a: 2 structured holdings rated below A") {
		t.Errorf("run log lines %q", lines)
	}
}
