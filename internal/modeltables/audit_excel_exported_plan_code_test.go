package modeltables

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/tablebook"
)

func TestAuditWorkbookRoundTripKeepsExportedPlanCode(t *testing.T) {
	root := t.TempDir()
	const rel = "tables/premium_scale.csv"
	write(t, filepath.Join(root, rel), "# actuarigo table: 1\n# name: Premium scale\nplan_code,issue_age,policy_year,rate\n2.0,35,1,1.1\n3,35,1,1.2\n")
	tab := exported(t, root, rel)
	path := book(t, t.TempDir(), "export.xlsx", tab)
	wb, err := tablebook.ReadWorkbook(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(wb.Tabs) != 1 || wb.Tabs[0].Err != nil || wb.Tabs[0].Table == nil {
		t.Fatalf("expected one readable table, got %+v", wb.Tabs)
	}
	rows := wb.Tabs[0].Table.Rows
	if len(rows) != 2 || len(rows[0]) != 4 || rows[0][0] != "2.0" {
		t.Fatalf("workbook round trip did not preserve the plan identifier %q: got %v", "2.0", rows)
	}
}
