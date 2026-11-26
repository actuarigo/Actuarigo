package drift

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestLineFolderStatementsF1b checks the golden alm run (investment_income:
// asset_portfolio, lines fda and spia): each line folder's ALL statement
// earns what the company file gives that line's row, the line's reserves at
// the start of each month times the stand-alone portfolio's earned rate, in
// every month of every scenario. Only the company's ALL projects the
// portfolio, so a line folder's balance sheet carries no bond holdings.
//
// spia reads no scenario, so its folder is written once (<out>/spia/), on
// the asset portfolio's own scenario (the asset file's scenario, 1 here):
// it matches the company file's spia row in scenario 1 only, as the pool's
// earned rate differs by scenario.
//
// Before SPEC_F1b the line folders' ALL projected the whole company
// portfolio against the one line: month 1 of scenario 1 gave 31,291.68 in
// the fda folder against the company file's 49,662.43 for fda, and 62,494.52
// in the spia folder against 113,124.03.
func TestLineFolderStatementsF1b(t *testing.T) {
	alm := filepath.Join(goldenOutputs(t), "alm")
	tol := 0.0
	if !exact {
		tol = relTol
	}
	for _, sc := range []string{"scenario_1", "scenario_2"} {
		company := readStatement(t, filepath.Join(alm, sc, "income_statement_monthly.csv"))
		for _, line := range []string{"fda", "spia"} {
			dir := filepath.Join(alm, sc, line)
			if _, err := os.Stat(dir); err != nil {
				if sc != "scenario_1" {
					continue
				}
				dir = filepath.Join(alm, line) // a line that reads no scenario is written once
			}
			want := column(t, company, line, "investment_income")
			got := column(t, readStatement(t, filepath.Join(dir, "income_statement_monthly.csv")), "ALL", "investment_income")
			if len(got) != len(want) || len(want) == 0 {
				t.Fatalf("%s %s: %d months in the line folder, %d in the company file", sc, line, len(got), len(want))
			}
			for m := range want {
				if !cellEqual(want[m], got[m], tol) {
					t.Errorf("%s %s month %d: the line folder's ALL earns %s, the company file's %s row %s", sc, line, m+1, got[m], line, want[m])
					break
				}
			}
			bs := readStatement(t, filepath.Join(dir, "balance_sheet_monthly.csv"))
			if slices.Contains(bs[0], "bonds_book") {
				t.Errorf("%s %s: the line folder's balance sheet carries bonds_book", sc, line)
			}
		}
	}
}

func readStatement(t *testing.T, path string) [][]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := readCSV(b)
	if err != nil || len(rows) == 0 {
		t.Fatalf("%s: %v", path, err)
	}
	return rows
}

// column is the cells of col in the rows of group, in order.
func column(t *testing.T, rows [][]string, group, col string) []string {
	t.Helper()
	j := slices.Index(rows[0], col)
	if j < 0 {
		t.Fatalf("no column %s", col)
	}
	var out []string
	for _, r := range rows[1:] {
		if r[0] == group {
			out = append(out, r[j])
		}
	}
	return out
}
