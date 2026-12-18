package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/tablebook"
	"github.com/actuarigo/actuarigo/internal/xlsx"
)

// packagedStarterCopy is a copy of the starter model as the package ships
// it (the repository's tables in its own tables/ folder, its links into
// them rewritten as tools/package_beta.sh rewrites them): the folder
// holding it and its projection file, relative to that folder.
func packagedStarterCopy(t *testing.T) (string, string) {
	t.Helper()
	dir, proj := starterCopy(t)
	model := filepath.Join(dir, "starter")
	if err := os.CopyFS(filepath.Join(model, "tables"), os.DirFS(filepath.Join("..", "..", "tables"))); err != nil {
		t.Fatal(err)
	}
	deep := regexp.MustCompile(`((?:\.\./){4,})tables/`)
	filepath.WalkDir(filepath.Join(model, "config"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".yaml" {
			return err
		}
		raw, _ := os.ReadFile(p)
		out := deep.ReplaceAllStringFunc(string(raw), func(m string) string { return m[9:] })
		if out != string(raw) {
			os.WriteFile(p, []byte(out), 0o644)
		}
		return nil
	})
	return dir, proj
}

// writeBook writes the tables as a workbook at p, each with a rate of its
// first row set to rate (when not "").
func writeBook(t *testing.T, p string, rates []string, tables ...*tablebook.Table) {
	t.Helper()
	var entries []tablebook.Entry
	for i, tb := range tables {
		c := *tb
		if i < len(rates) && rates[i] != "" {
			c.Rows = slices.Clone(tb.Rows)
			c.Rows[0] = slices.Clone(tb.Rows[0])
			c.Rows[0][len(c.Rows[0])-1] = rates[i]
		}
		entries = append(entries, tablebook.Entry{Table: &c})
	}
	var b bytes.Buffer
	if err := tablebook.WriteWorkbook(&b, entries); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func parseFile(t *testing.T, p string) *tablebook.Table {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	tb, err := tablebook.ParseTable(raw)
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

// XL2b item 7: actuarigo workbook import and reimport on a copy of the
// starter model: the report only (nothing written); --apply stopped by an
// edited table without --overwrite-edits (non-zero, nothing written); the
// overwrite, with the provenance lines, the file in its place and the line
// that uses it still running; reimport OLD NEW with OLD gone from the disk;
// a tab that cannot be read exits non-zero.
func TestWorkbookImportCLI(t *testing.T) {
	dir, proj := packagedStarterCopy(t)
	vbtPath := filepath.Join(dir, "starter", "tables", "USA_Mortality", "2015_vbt_anb.csv")
	vbt := parseFile(t, vbtPath)
	before, _ := os.ReadFile(vbtPath)
	extra := &tablebook.Table{Header: []string{"policy_year", "rate"}, Rows: [][]string{{"1", "0.05"}, {"2", "0.04"}}}
	extra.Metadata.Name, extra.Metadata.Source = "Q3 lapse", "Experience study"
	writeBook(t, filepath.Join(dir, "in", "Q3 assumptions.xlsx"), []string{"0.0009"}, vbt, extra)

	// The report: the model's own 2015 VBT matched by name is loud.
	out, code := xl1bRun(t, dir, "workbook", "import", "-model", proj, "in/Q3 assumptions.xlsx")
	if code != 0 || !strings.HasPrefix(out, "Import from Q3 assumptions.xlsx\n\nYOUR EDITS TO THESE TABLES WILL BE LOST\n  2015 VBT, age nearest birthday (tables/USA_Mortality/2015_vbt_anb.csv)\n") ||
		!strings.Contains(out, "\nNew\n  Q3 lapse, added as tables/q3_lapse.csv\n") || !strings.HasSuffix(out, "To import, run again with --apply --overwrite-edits: the edited tables above are overwritten.\n") {
		t.Errorf("report: %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "starter", "tables", "q3_lapse.csv")); err == nil {
		t.Error("the report wrote a file")
	}
	// --apply alone stops: nothing written, non-zero.
	out, code = xl1bRun(t, dir, "workbook", "import", "-model", proj, "--apply", "in/Q3 assumptions.xlsx")
	if code == 0 || !strings.Contains(out, "Nothing was imported: 1 table was edited in Actuarigo and would be overwritten (2015 VBT, age nearest birthday).") {
		t.Errorf("stop: %d\n%s", code, out)
	}
	if after, _ := os.ReadFile(vbtPath); !bytes.Equal(before, after) {
		t.Error("the stopped apply wrote the 2015 VBT")
	}
	if _, err := os.Stat(filepath.Join(dir, "starter", "tables", "q3_lapse.csv")); err == nil {
		t.Error("the stopped apply wrote a new table")
	}
	// With --overwrite-edits: both written, flags after the workbook too.
	out, code = xl1bRun(t, dir, "workbook", "import", "-model", proj, "in/Q3 assumptions.xlsx", "--apply", "--overwrite-edits")
	if code != 0 || !strings.Contains(out, "Imported from Q3 assumptions.xlsx: 1 new table added, 1 table updated.\n  tables/USA_Mortality/2015_vbt_anb.csv\n  tables/q3_lapse.csv\n") {
		t.Errorf("overwrite: %d\n%s", code, out)
	}
	got := parseFile(t, vbtPath)
	if got.Metadata.Workbook != "Q3 assumptions.xlsx" || len(got.Metadata.Imported) != len("2026-11-30") || !strings.HasPrefix(got.Metadata.ImportedValues, "v2:") || got.Rows[0][len(got.Rows[0])-1] != "0.0009" {
		t.Errorf("written: %+v", got.Metadata)
	}
	// The line that reads it still runs.
	if out, code := xl1bRun(t, filepath.Join(dir, "starter"), "-projection", "config/projections/all_blocks.projection.yaml", "-lines", "us_term", "-nonforfeiture", "none", "-out", filepath.Join(dir, "out")); code != 0 {
		t.Fatalf("the term line: %d\n%s", code, out)
	}

	// The next quarter: OLD is gone from the disk; NEW changes a rate.
	os.Remove(filepath.Join(dir, "in", "Q3 assumptions.xlsx"))
	writeBook(t, filepath.Join(dir, "in", "Q4 assumptions.xlsx"), []string{"0.001", "0.06"}, vbt, extra)
	out, code = xl1bRun(t, dir, "workbook", "reimport", "-model", proj, "-v", "in/Q3 assumptions.xlsx", "in/Q4 assumptions.xlsx")
	if code != 0 || strings.Contains(out, "WILL BE LOST") || !strings.Contains(out, "\nValues changed\n  2015 VBT, age nearest birthday (tables/USA_Mortality/2015_vbt_anb.csv)\n") ||
		!strings.Contains(out, "\n  Q3 lapse (tables/q3_lapse.csv)\n") || !strings.HasSuffix(out, "To import, run again with --apply.\n") {
		t.Errorf("reimport report: %d\n%s", code, out)
	}
	out, code = xl1bRun(t, dir, "workbook", "reimport", "-model", proj, "--apply", "in/Q3 assumptions.xlsx", "in/Q4 assumptions.xlsx")
	if code != 0 || !strings.Contains(out, "Imported from Q4 assumptions.xlsx: 2 tables updated.") {
		t.Errorf("reimport apply: %d\n%s", code, out)
	}
	if got := parseFile(t, vbtPath); got.Metadata.Workbook != "Q4 assumptions.xlsx" {
		t.Errorf("after the reimport: %+v", got.Metadata)
	}
	// An OLD no table records (a typo) is refused, naming those recorded.
	out, code = xl1bRun(t, dir, "workbook", "reimport", "-model", proj, "in/Q4 assumptions.xslx", "in/Q4 assumptions.xlsx")
	if code == 0 || !strings.Contains(out, "no table in this model records Q4 assumptions.xslx as the workbook it was imported from; the workbooks its tables record: Q4 assumptions.xlsx (2 tables, last imported ") {
		t.Errorf("reimport from an OLD not recorded: %d\n%s", code, out)
	}

	// An earlier rows-only record cannot verify whose settings changed.
	// Show the uncertainty in both the preview and the stopped apply.
	older := parseFile(t, vbtPath)
	oldBytes, err := os.ReadFile(vbtPath)
	if err != nil {
		t.Fatal(err)
	}
	oldBytes = bytes.Replace(oldBytes, []byte(older.Metadata.ImportedValues), []byte(tablebook.RowsSHA256(older)), 1)
	if err := os.WriteFile(vbtPath, oldBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	older.Metadata.Source = "Updated workbook settings"
	writeBook(t, filepath.Join(dir, "in", "Q5 assumptions.xlsx"), []string{"0.0008"}, older)
	out, code = xl1bRun(t, dir, "workbook", "reimport", "-model", proj, "in/Q4 assumptions.xlsx", "in/Q5 assumptions.xlsx")
	if code != 0 || !strings.Contains(out, "REVIEW BEFORE OVERWRITING THESE TABLES") ||
		!strings.Contains(out, "local changes cannot be verified") || !strings.Contains(out, "To approve overwriting the listed tables, run again with --apply --overwrite-edits.") {
		t.Errorf("unverified settings preview: %d\n%s", code, out)
	}
	out, code = xl1bRun(t, dir, "workbook", "reimport", "-model", proj, "--apply", "in/Q4 assumptions.xlsx", "in/Q5 assumptions.xlsx")
	if code == 0 || !strings.Contains(out, "overwriting requires approval") || strings.Contains(out, "was edited in Actuarigo") {
		t.Errorf("unverified settings apply: %d\n%s", code, out)
	}
	if after, err := os.ReadFile(vbtPath); err != nil || !bytes.Equal(after, oldBytes) {
		t.Fatalf("unapproved settings update wrote the file: %v", err)
	}

	// A tab that cannot be read: the report exits non-zero.
	sheet, _ := tablebook.WriteTab(extra, "Broken")
	sheet.Rows[2][0] = xlsx.Cell{Text: "Nom"}
	var b bytes.Buffer
	(&xlsx.Workbook{Sheets: []*xlsx.Sheet{sheet}}).Write(&b)
	os.WriteFile(filepath.Join(dir, "in", "broken.xlsx"), b.Bytes(), 0o644)
	out, code = xl1bRun(t, dir, "workbook", "import", "-model", proj, "in/broken.xlsx")
	if code == 0 || !strings.Contains(out, "\nCan't be read\n  Broken, cell A3: ") {
		t.Errorf("unreadable: %d\n%s", code, out)
	}
	// A table the model's documents name outside tables/ (the reserve
	// basis's rates) is matched as the GUI matches it.
	rates := parseFile(t, filepath.Join(dir, "starter", "config", "reserves", "table_a_valuation_rates.csv"))
	b.Reset()
	if err := tablebook.WriteWorkbook(&b, []tablebook.Entry{{Table: rates, File: "table_a_valuation_rates.csv"}}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "in", "rates.xlsx"), b.Bytes(), 0o644)
	out, code = xl1bRun(t, dir, "workbook", "import", "-model", proj, "-v", "in/rates.xlsx")
	if code != 0 || !strings.Contains(out, "\nUnchanged\n  1 table is the same as in the model.\n    table_a_valuation_rates (config/reserves/table_a_valuation_rates.csv)\n") {
		t.Errorf("a named table outside tables/: %d\n%s", code, out)
	}
	// Usage.
	if _, code := xl1bRun(t, dir, "workbook", "import", "-model", proj); code == 0 {
		t.Error("no workbook: exit 0")
	}
	if out, code := xl1bRun(t, dir, "workbook", "import", "-model", proj, "--overwrite-edits", "in/broken.xlsx"); code == 0 || !strings.Contains(out, "goes with --apply") {
		t.Errorf("--overwrite-edits alone: %d %q", code, out)
	}
}
