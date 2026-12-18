package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/tablebook"
)

// XL2a item 5: actuarigo workbook export on a copy of the starter model:
// one line per tab (its name, the model's file or "prescribed"), the named
// files not found, then the count; the workbook reads back; an existing
// workbook is refused without -force and overwritten with it; a usage line
// without -out.
func TestWorkbookExportCLI(t *testing.T) {
	dir, proj := starterCopy(t)
	out, code := xl1bRun(t, dir, "workbook", "export", "-model", proj, "-out", "tables.xlsx")
	if code != 0 {
		t.Fatalf("export: %d %q", code, out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "14 tables written to tables.xlsx in ") {
		t.Errorf("the count line %q", last)
	}
	for _, want := range []string{"VM-20 Table K, rating conversio  prescribed", "yrt rates", "config/reinsurance/yrt_rates.csv"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q not in the output:\n%s", want, out)
		}
	}
	// The starter's links to the program's own tables lead outside this copy:
	// each is said, and left out.
	if !strings.Contains(out, "is named by the model but is not on the disk: left out.") {
		t.Errorf("no note on the files not found:\n%s", out)
	}
	wb, err := tablebook.ReadWorkbook(filepath.Join(dir, "tables.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	if len(wb.Tabs) != 14 {
		t.Errorf("%d tabs", len(wb.Tabs))
	}
	for _, tab := range wb.Tabs {
		if tab.Err != nil {
			t.Errorf("%s: %v", tab.Sheet, tab.Err)
		}
	}
	before, _ := os.ReadFile(filepath.Join(dir, "tables.xlsx"))
	out, code = xl1bRun(t, dir, "workbook", "export", "-model", proj, "-out", "tables.xlsx")
	if code != 1 || !strings.HasSuffix(out, "actuarigo: tables.xlsx is already there: give -force to overwrite it\n") {
		t.Errorf("over an existing workbook: %d %q", code, out)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "tables.xlsx")); string(after) != string(before) {
		t.Error("the refused export changed the workbook")
	}
	if out, code = xl1bRun(t, dir, "workbook", "export", "-model", proj, "-out", "tables.xlsx", "-force"); code != 0 {
		t.Errorf("-force: %d %q", code, out)
	}
	if out, code = xl1bRun(t, dir, "workbook", "export", "-model", proj); code != 1 || !strings.Contains(out, workbookUsage) {
		t.Errorf("no -out: %d %q", code, out)
	}
	// A model that uses no tables writes nothing and exits non-zero.
	empty := filepath.Join(dir, "empty.yaml")
	os.WriteFile(empty, []byte("format_version: 2\nvaluation_date: 2025-12-31\nlines_of_business: []\n"), 0o644)
	if out, code = xl1bRun(t, dir, "workbook", "export", "-model", "empty.yaml", "-out", "none.xlsx"); code != 1 || !strings.Contains(out, "the model uses no tables") {
		t.Errorf("no tables: %d %q", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "none.xlsx")); err == nil {
		t.Error("a workbook was written for a model with no tables")
	}
}
