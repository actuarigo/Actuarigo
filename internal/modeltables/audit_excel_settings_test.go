package modeltables

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditReimportProtectsTableSettings(t *testing.T) {
	root, sheets := t.TempDir(), t.TempDir()
	tblPath := filepath.Join(root, "tables", "premium_scale.csv")
	const initial = "# actuarigo table: 1\n# name: Premium scale\n# for: Retail\nissue_age,policy_year,rate\n35,1,1.1\n"
	csv := parse(t, write(t, filepath.Join(sheets, "initial.csv"), initial))
	q3 := book(t, sheets, "Q3.xlsx", tab{table: csv})
	got, err := ApplyImport(Disk, ImportRequest{Root: root, Workbook: q3}, false)
	if err != nil || len(got.Written) != 1 || got.Written[0] != tblPath {
		t.Fatalf("prepare original workbook import: %+v %v", got, err)
	}
	raw, err := os.ReadFile(tblPath)
	if err != nil {
		t.Fatal(err)
	}
	// A local For edit changes how the table is grouped without changing the rate.
	// A Q4 rate of 1.2 with the old For tag would destroy that edit, so Apply
	// alone must stop and preserve the original 1.1 and the new tag.
	local := bytes.Replace(raw, []byte("# for: Retail"), []byte("# for: Approved retail pricing"), 1)
	if bytes.Equal(local, raw) {
		t.Fatal("test fixture did not change the tag")
	}
	write(t, tblPath, string(local))
	q4 := book(t, sheets, "Q4.xlsx", tab{table: setRate(csv, 0, "1.2")})
	req := ImportRequest{Root: root, Tables: []ModelTable{{File: tblPath}}, Workbook: q4, Old: "Q3.xlsx"}
	got, err = ApplyImport(Disk, req, false)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(tblPath)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Stopped || !bytes.Equal(after, local) {
		t.Fatalf("expected no write and loud warning without overwrite-edits; got stopped=%t category=%s; file now:\n%s", got.Stopped, got.Report.Tabs[0].Category, after)
	}
}
