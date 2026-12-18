package modeltables

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestAuditWorkbookPreservesTextPlanCodesWhenUpdatingRates(t *testing.T) {
	root, sheets := t.TempDir(), t.TempDir()
	const rel = "tables/premium_scale.csv"
	p := write(t, filepath.Join(root, rel), "# actuarigo table: 1\n# name: Premium scale\nplan_code,issue_age,policy_year,rate\n2.0,35,1,1.1\n3,35,1,1.2\n")
	check := func(plan string) float64 {
		t.Helper()
		tbl, err := assumptions.LoadPremiumRateCSV(p)
		if err != nil {
			t.Fatal(err)
		}
		rates, err := tbl.Rates("premium.rate_table", assumptions.Policy{PlanCode: plan, IssueAge: 35})
		if err != nil {
			t.Fatal(err)
		}
		return rates.At(0)
	}
	if got := check("2.0"); got != 1.1 {
		t.Fatalf("original rate for plan 2.0 = %g, want 1.1", got)
	}
	// Change only plan 3's first-year rate in the workbook. The unchanged
	// plan 2.0 is an identifier, not a number, and must still get 1.1 per
	// 1,000 of face. It contributes 110 on 100,000 of face, not zero.
	tab := exported(t, root, rel)
	tab.table = setRate(tab.table, 1, "1.3")
	wb := book(t, sheets, "Q4.xlsx", tab)
	done, err := ApplyImport(Disk, ImportRequest{Root: root, Tables: []ModelTable{{File: p}}, Workbook: wb}, false)
	if err != nil || done.Stopped || len(done.Written) != 1 {
		t.Fatalf("expected a normal one-table update: %+v %v", done, err)
	}
	if got := check("3"); got != 1.3 {
		t.Fatalf("updated rate for plan 3 = %g, want 1.3", got)
	}
	if got := check("2.0"); got != 1.1 {
		t.Fatalf("untouched rate for plan 2.0 = %g, want 1.1; imported rows = %v", got, parse(t, p).Rows)
	}
}
