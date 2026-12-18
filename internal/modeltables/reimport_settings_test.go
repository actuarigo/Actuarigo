package modeltables

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/tablebook"
)

func TestReimportProtectsLocallyEditedWorkbookTables(t *testing.T) {
	for _, tc := range []struct {
		name, local, after, rate, workbookSource string
		rowsOnly, newExport, wantStop            bool
	}{
		{name: "reading rule and another tab", local: "# past last column: hold\n", after: "# past last column: continue_by_attained_age\n", rate: "1.2", wantStop: true},
		{name: "same local rate formatted differently", local: "35,1,1.1\n", after: "35,1,1.1000\n", rate: "1.2"},
		{name: "local rate and a later workbook export", local: "35,1,1.1\n", after: "35,1,1.3\n", rate: "1.2", newExport: true, wantStop: true},
		{name: "older record with locally different settings", local: "# source: Company\n", after: "# source: Approved experience\n", rate: "1.2", rowsOnly: true, wantStop: true},
		{name: "older record with only incoming settings changed", workbookSource: "New experience study", rate: "1.2", rowsOnly: true, wantStop: true},
		{name: "unchanged settings with an older record", rate: "1.2", rowsOnly: true},
		{name: "only the workbook changes its settings", rate: "1.1", workbookSource: "2026 update"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, sheets := t.TempDir(), t.TempDir()
			path := filepath.Join(root, "tables", "premium_scale.csv")
			const initial = "# actuarigo table: 1\n# name: Premium scale\n# source: Company\n# past last column: hold\nissue_age,policy_year,rate\n35,1,1.1\n"
			premium := parse(t, write(t, filepath.Join(sheets, "initial.csv"), initial))
			q3 := book(t, sheets, "Q3.xlsx", tab{table: premium})
			got, err := ApplyImport(Disk, ImportRequest{Root: root, Workbook: q3}, false)
			if err != nil || len(got.Written) != 1 || got.Written[0] != path {
				t.Fatalf("prepare original workbook import: %+v %v", got, err)
			}
			local, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.rowsOnly {
				saved := parse(t, path)
				local = bytes.Replace(local, []byte(saved.Metadata.ImportedValues), []byte(tablebook.RowsSHA256(saved)), 1)
			}
			if tc.local != "" {
				if !bytes.Contains(local, []byte(tc.local)) {
					t.Fatalf("fixture does not contain %q", tc.local)
				}
				local = bytes.Replace(local, []byte(tc.local), []byte(tc.after), 1)
			}
			write(t, path, string(local))
			next := tab{table: setRate(premium, 0, tc.rate)}
			if tc.newExport {
				next = exported(t, root, "tables/premium_scale.csv")
				next.table = setRate(next.table, 0, tc.rate)
			}
			if tc.workbookSource != "" {
				next.table.Metadata.Source = tc.workbookSource
			}
			additional := *premium
			additional.Metadata.Name = "Extra"
			q4 := book(t, sheets, "Q4.xlsx", next, tab{table: &additional})
			req := ImportRequest{Root: root, Tables: []ModelTable{{File: path}}, Workbook: q4, Old: q3}
			got, err = ApplyImport(Disk, req, false)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantStop {
				edited := section(got.Report, SecEdited)
				if !got.Stopped || len(got.Written) != 0 || edited == nil || len(edited.Lines) != 1 || edited.Lines[0].File != path || !strings.Contains(got.Words, "Premium scale") {
					t.Fatalf("expected the report to name the edited table and write nothing: %+v", got)
				}
				if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, local) {
					t.Fatalf("original table changed: %v\n%s", err, after)
				}
				if _, err := os.Stat(filepath.Join(root, "tables", "extra.csv")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("the second table was written or cannot be checked: %v", err)
				}
				if tc.rowsOnly {
					preview, err := PlanImport(Disk, req)
					if err != nil {
						t.Fatal(err)
					}
					notice := section(preview, SecEdited)
					if !preview.HasUnverifiedChanges() || notice == nil || notice.Heading != "Review before overwriting these tables" ||
						!strings.Contains(strings.Join(notice.Lines[0].Sub, " "), "earlier import did not record this table's settings, so local changes cannot be verified") ||
						preview.Button != "Re-import and overwrite 1 table" {
						t.Fatalf("preview should request approval without claiming a local edit: %+v", preview)
					}
					if !strings.Contains(got.Words, "requires approval") || !strings.Contains(got.Words, "local changes cannot be verified") ||
						strings.Contains(got.Words, "edited in Actuarigo") {
						t.Fatalf("unverified settings incorrectly described as a confirmed edit: %q", got.Words)
					}
				}
				got, err = ApplyImport(Disk, req, true)
			}
			if err != nil || got.Stopped || len(got.Written) != 2 || parse(t, path).Rows[0][2] != tc.rate {
				t.Fatalf("expected both tables to apply: %+v %v", got, err)
			}
		})
	}
}
