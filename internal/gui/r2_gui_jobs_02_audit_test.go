package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Attach once rewrote a line's own format when no other line named it as
// its inforce_layout, though a sales plan of another line reads its cells
// in it (cells_layout). A line that has a format now keeps it: the format
// the plan reads is never written.
func TestAuditAttachRewritesPlanCellsLayout(t *testing.T) {
	s, dir := attachModel(t)
	shared := filepath.Join(dir, "inforce", "fia_format.yaml")
	os.WriteFile(shared, []byte("name: shared\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n  issue_date: {column: issue_date}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "sales.yaml"), []byte("extends: sales_base.yaml\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "sales_base.yaml"), []byte("format_version: 2\ncells: cells.csv\ncells_layout: inforce/fia_format.yaml\nissues:\n  - {from: 2027-01, to: 2027-12, policies_per_year: 100}\n"), 0o644)
	proj := "valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: fia\n    product: fia\n    inforce: inforce/fia.csv\n    inforce_layout: inforce/fia_format.yaml\n    assumptions: x.yaml\n" +
		"  - name: fia_sales\n    product: fia\n    assumptions: x.yaml\n    new_business: sales.yaml\n"
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644)
	before, _ := os.ReadFile(shared)
	out, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: filepath.Join(dir, "inforce", "fia.csv"), Fields: fiaInputs})
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if after, _ := os.ReadFile(shared); !out.Kept || !bytes.Equal(before, after) {
		t.Errorf("attach wrote over %s, which fia_sales' plan reads its cells in (cells_layout)", out.Layout)
	}
}
