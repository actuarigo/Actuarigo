package assets

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The shipped default and downgrade cost tables (EB1b §3), typed a second
// time from the BMA's tab D&D Costs, Sr. Unsecured Bonds, in percentage
// points: rows years 1 to 9, then the one row for years 10 to 20.
var (
	ddRatings      = []string{"AAA", "AA", "A", "BBB", "BB", "B", "CCC", "CC/C"}
	ddExpectedLoss = [10][8]float64{
		{0.00, 0.01, 0.03, 0.11, 0.50, 2.07, 6.42, 22.54},
		{0.01, 0.01, 0.04, 0.13, 0.71, 2.56, 5.81, 15.90},
		{0.01, 0.02, 0.06, 0.16, 0.85, 2.77, 5.40, 12.65},
		{0.02, 0.03, 0.07, 0.19, 0.94, 2.80, 4.84, 9.95},
		{0.03, 0.04, 0.08, 0.21, 1.01, 2.75, 4.44, 8.04},
		{0.03, 0.04, 0.09, 0.23, 1.05, 2.68, 4.11, 6.75},
		{0.03, 0.04, 0.10, 0.24, 1.08, 2.60, 3.84, 5.81},
		{0.03, 0.04, 0.11, 0.26, 1.09, 2.50, 3.60, 5.11},
		{0.03, 0.04, 0.11, 0.27, 1.10, 2.41, 3.42, 4.55},
		{0.03, 0.05, 0.12, 0.28, 1.11, 2.34, 3.26, 4.11},
	}
	ddDowngrade = [10][8]float64{
		{0.03, 0.03, 0.06, 0.17, 0.72, 2.51, 6.27, 15.10},
		{0.03, 0.03, 0.06, 0.18, 0.94, 2.57, 4.64, 11.09},
		{0.04, 0.04, 0.06, 0.18, 1.03, 2.41, 3.63, 8.71},
		{0.04, 0.04, 0.06, 0.18, 1.04, 2.19, 3.05, 6.86},
		{0.04, 0.05, 0.07, 0.18, 1.03, 1.95, 2.64, 5.65},
		{0.04, 0.05, 0.07, 0.18, 1.00, 1.72, 2.25, 4.80},
		{0.04, 0.05, 0.07, 0.17, 0.94, 1.54, 1.97, 4.18},
		{0.04, 0.05, 0.07, 0.17, 0.89, 1.43, 1.81, 3.70},
		{0.04, 0.05, 0.07, 0.17, 0.86, 1.35, 1.69, 3.32},
		{0.04, 0.05, 0.07, 0.16, 0.82, 1.28, 1.56, 3.06},
	}
)

const ddTables = "../regimes/ebs/tables/"

// TestShippedCostTables reads both shipped tables back through the table
// reader and compares every cell, years 1 to 20, with the tables above; the
// files have 160 rows each and their header comments.
func TestShippedCostTables(t *testing.T) {
	for file, want := range map[string]*[10][8]float64{
		"dd_sr_unsecured_expected_loss.csv": &ddExpectedLoss,
		"dd_sr_unsecured_downgrade.csv":     &ddDowngrade,
	} {
		path := ddTables + file
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		for _, s := range []string{yamlx.UnvettedNote,
			"Bermuda Monetary Authority, Default and Downgrade Costs for the Scenario-Based Approach, tab D&D Costs, Sr. Unsecured Bonds; a copy of the file dated 2026-02-18; transcribed 2026-11-12",
			"Percentage points in the source; decimals here"} {
			if !strings.Contains(strings.ToLower(text), strings.ToLower(s)) {
				t.Errorf("%s: header comment lacks %q", file, s)
			}
		}
		rows := 0
		for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
			if !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "rating,") {
				rows++
			}
		}
		if rows != 160 {
			t.Errorf("%s: %d rows, want 160", file, rows)
		}
		tab, err := assumptions.LoadHoldingTable(path, file, "rate", []string{assumptions.IndexProjectionYear})
		if err != nil {
			t.Fatal(err)
		}
		for j, r := range ddRatings {
			s := tab.Schedule(assumptions.Holding{Rating: r})
			if s == nil || len(s.At) != 20 {
				t.Fatalf("%s: rating %s: schedule %+v", file, r, s)
			}
			for y := 1; y <= 20; y++ {
				if got, w := s.Value(float64(y)), want[min(y, 10)-1][j]/100; math.Abs(got-w) > 1e-12 {
					t.Errorf("%s: %s year %d = %v, want %v", file, r, y, got, w)
				}
			}
		}
	}
}

// TestShippedRatingColumns checks the rating reading's rows (P5).
func TestShippedRatingColumns(t *testing.T) {
	body, err := os.ReadFile(ddTables + "dd_rating_columns.csv")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "Actuarigo's own reading, not a BMA table.") {
		t.Error("dd_rating_columns.csv: header comment lacks the reading's note")
	}
	want := map[string]string{"AAA": "AAA", "AA": "AA", "A": "A", "BBB": "BBB", "BB": "BB", "B": "B", "CCC": "CCC", "NR": "B", "": "B",
		"1": "A", "2": "BBB", "3": "BB", "4": "B", "5": "CCC", "6": "CC/C",
		"CM1": "A", "CM2": "BBB", "CM3": "BB", "CM4": "B", "CM5": "CCC"}
	got := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		if strings.HasPrefix(l, "#") || l == "rating,column" {
			continue
		}
		k, v, _ := strings.Cut(l, ",")
		got[k] = v
	}
	if len(got) != len(want) {
		t.Errorf("%d rows, want %d", len(got), len(want))
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("rating %q reads %q, want %q", k, got[k], v)
		}
	}
}
