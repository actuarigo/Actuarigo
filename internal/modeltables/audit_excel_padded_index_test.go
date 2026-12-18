package modeltables

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestAuditWorkbookAcceptsEngineValidPaddedPolicyYears(t *testing.T) {
	root, sheets := t.TempDir(), t.TempDir()
	const rel = "tables/premium_scale.csv"
	p := write(t, filepath.Join(root, rel), "# actuarigo table: 1\n# name: Premium scale\nissue_age,policy_year,rate\n35,01,1.1\n35,02,1.2\n")
	if _, err := assumptions.LoadPremiumRateCSV(p); err != nil {
		t.Fatalf("test fixture must be a working engine table: %v", err)
	}
	wb := book(t, sheets, "actuarigo-export.xlsx", exported(t, root, rel))
	// 01 and 02 are the decimal policy-year indexes 1 and 2. Nothing
	// was changed in the workbook, so its table must be readable and unchanged.
	report := plan1(t, root, []ModelTable{{File: p}}, wb, "")
	if tab := category(t, report, "Premium scale"); tab.Category != CatUnchanged {
		t.Fatalf("expected Unchanged after re-reading own workbook, got %s: %s", tab.Category, tab.Why)
	}
}
