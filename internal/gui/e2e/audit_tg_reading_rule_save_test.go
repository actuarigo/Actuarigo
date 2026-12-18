//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestAuditTGReadingRuleSavedWhenOpenedByFile(t *testing.T) {
	e := newEnv(t)
	csv := filepath.Join(e.td, "audit_mortality.csv")
	basis := filepath.Join(e.td, "liability_assumptions_term.yaml")
	if err := os.WriteFile(csv, []byte("# actuarigo table: 1\n# units: rate\nissue_age,policy_year,rate\n40,1,0.001\n40,2,0.002\n41,1,0.003\n41,2,0.004\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(basis)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(original), "table: ../tables/USA_Mortality/2015_preneed_basic_alb.csv", "table: {file: .//audit_mortality.csv, past_last_column: hold}", 1)
	if updated == string(original) {
		t.Fatal("fixture mortality reference not found")
	}
	if err := os.WriteFile(basis, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := assumptions.LoadBasis(basis); err != nil {
		t.Fatalf("basis with repeated path separator should load: %v", err)
	}
	e.open("/liabilities/tables")
	e.browserShow("model", "/audit_mortality.csv")
	e.wait(`document.querySelector(".kbrowser [data-browser-open]")?.disabled === false`)
	e.clickSel(".kbrowser [data-browser-open]")
	e.wait(`location.hash.startsWith("#/product/term/mortality/table:mortality.table?file=")`)
	e.wait(`document.querySelector("[data-shape-past-column]")?.value === "hold"`)
	e.typeIn("[data-shape-past-column]", "continue_by_attained_age")
	e.save()
	b, err := assumptions.LoadBasis(basis)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(assumptions.Policy{IssueAge: 40})
	if err != nil {
		t.Fatal(err)
	}
	// At issue age 40, year 3, continuation takes row x+(y-lastCol)=41,
	// column 2 (the ultimate column), so the rate is .004, not .002.
	if q := pb.Mortality.Table.Qx(40, 3); q != .004 {
		t.Fatalf("unsaved continuation edit: issue age 40, year 3 rate = %g, want .004", q)
	}
}
