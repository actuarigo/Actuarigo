package modeltables

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/tablebook"
)

func TestReimportProtectsTextPlanCodes(t *testing.T) {
	for _, prior := range []string{"current record", "earlier rows-only record"} {
		t.Run(prior, func(t *testing.T) {
			root, sheets := t.TempDir(), t.TempDir()
			path := filepath.Join(root, "tables", "premium_scale.csv")
			const initial = "# actuarigo table: 1\n# name: Premium scale\nplan_code,issue_age,policy_year,rate\n2,35,1,1.1\n3,35,1,1.2\n"
			csv := parse(t, write(t, filepath.Join(sheets, "initial.csv"), initial))
			q3 := book(t, sheets, "Q3.xlsx", tab{table: csv})
			out, err := ApplyImport(Disk, ImportRequest{Root: root, Workbook: q3}, false)
			if err != nil || out.Stopped || len(out.Written) != 1 {
				t.Fatalf("prepare: %+v %v", out, err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			saved := parse(t, path)
			older := prior == "earlier rows-only record"
			if older {
				raw = bytes.Replace(raw, []byte(saved.Metadata.ImportedValues), []byte(tablebook.RowsSHA256(saved)), 1)
			}
			local := bytes.Replace(raw, []byte("\n2,35,1,1.1"), []byte("\n2.0,35,1,1.1"), 1)
			if bytes.Equal(raw, local) {
				t.Fatal("did not edit the plan code")
			}
			write(t, path, string(local))
			rate := func(plan string) float64 {
				t.Helper()
				r, err := assumptions.LoadPremiumRateCSV(path)
				if err != nil {
					t.Fatal(err)
				}
				values, err := r.Rates("premium.rate_table", assumptions.Policy{PlanCode: plan, IssueAge: 35})
				if err != nil {
					t.Fatal(err)
				}
				return values.At(0)
			}
			if n := rate("2.0"); n != 1.1 {
				t.Fatalf("local plan rate %g", n)
			}
			for _, next := range []*tablebook.Table{csv, setRate(csv, 1, "1.3")} {
				q4 := book(t, sheets, "Q4.xlsx", tab{table: next})
				req := ImportRequest{Root: root, Workbook: q4, Old: q3, Tables: []ModelTable{{File: path}}}
				out, err := ApplyImport(Disk, req, false)
				after, readErr := os.ReadFile(path)
				if err != nil || readErr != nil || !out.Stopped || len(out.Written) != 0 || !bytes.Equal(local, after) || rate("2.0") != 1.1 {
					t.Fatalf("local plan code was not protected: %+v %v %v", out, err, readErr)
				}
				if older && (!out.Report.HasUnverifiedChanges() || !strings.Contains(out.Words, "text codes as numbers")) {
					t.Fatalf("expected the older-record reason: %s", out.Words)
				}
			}
		})
	}
}

// An export written before exports recorded text codes as written
// (its record is tablebook.RowsSHA256, which reads plan 2.0 as 2) cannot
// verify that plan 2.0 was not edited since: the import still stops for
// approval and says why.
func TestImportFromOlderExportCannotVerifyTextCodes(t *testing.T) {
	root, sheets := t.TempDir(), t.TempDir()
	const rel = "tables/premium_scale.csv"
	p := write(t, filepath.Join(root, rel), "# actuarigo table: 1\n# name: Premium scale\nplan_code,issue_age,policy_year,rate\n2.0,35,1,1.1\n3,35,1,1.2\n")
	before, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	tab := exported(t, root, rel)
	if tab.rows == tablebook.RowsSHA256(tab.table) {
		t.Fatal("an export must record plan 2.0 as written")
	}
	tab.rows = tablebook.RowsSHA256(tab.table)
	tab.table = setRate(tab.table, 1, "1.3")
	wb := book(t, sheets, "Q4.xlsx", tab)
	done, err := ApplyImport(Disk, ImportRequest{Root: root, Tables: []ModelTable{{File: p}}, Workbook: wb}, false)
	after, readErr := os.ReadFile(p)
	if err != nil || readErr != nil || !done.Stopped || len(done.Written) != 0 || !bytes.Equal(before, after) {
		t.Fatalf("expected the import to stop for approval: %+v %v %v", done, err, readErr)
	}
	if !strings.Contains(done.Words, "text codes as numbers") {
		t.Fatalf("expected the older-record reason: %s", done.Words)
	}
}
