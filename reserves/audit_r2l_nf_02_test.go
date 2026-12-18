//go:build audit

package reserves

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// Audit (round 2, nf): an issue age below an attained-age valuation table's first age. The
// projection's own mortality refuses such a record (checkIssueAgeTables, QxStrict: "issue age
// 10 is outside the table"); the SNFL basis reads the table "as the mortality tables are"
// (preneed.md 5.6.2 step 1) but values it silently on the first age's rate.
func TestAuditSNFLIssueAgeBelowTable(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("# actuarigo table: 1\n# name: audit valuation mortality\n# kind: mortality\n# for: life\n# units: rate\n# between rows: step\n# past last row: hold\n# past last column: hold\nattained_age,rate\n")
	for a := 20; a <= 100; a++ {
		q := 0.001 * float64(a-19)
		if a == 100 {
			q = 1
		}
		fmt.Fprintf(&b, "%d,%g\n", a, q)
	}
	tbl := filepath.Join(dir, "val.csv")
	if err := os.WriteFile(tbl, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../testdata/nonforfeiture/preneed_us_snfl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg := strings.Replace(string(raw), "../../tables/USA_Mortality/1980_cso_ultimate_alb.csv", tbl, 1)
	path := filepath.Join(dir, "nf.yaml")
	if err := os.WriteFile(path, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	nf, err := LoadUSSNFL(path)
	if err != nil {
		t.Fatal(err)
	}
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	mp := projection.ModelPoint{ID: "kid", IssueAge: 10, IssueDate: val.AddDate(-1, 0, 0), Face: 1000, PolicyCount: 1,
		PremiumMode: projection.Annual, PayYears: 10, ModalPremium: 30, DurationMonths: 12}
	s := projection.NonforfeitureSchedule{CashValue: make([]float64, 13)}
	err = nf.PolicyValues(&mp, &s)
	t.Logf("SNFL issue age 10 on a table from age 20: err %v, adjusted premium %.6f, CV[0] %.6f", err, s.AdjustedPremium, s.CashValue[0])
	vt, _ := assumptions.LoadSelectUltimateCSV(tbl)
	_, serr := vt.QxStrict(10, 1)
	t.Logf("the projection's mortality check on the same table: %v", serr)
	if err == nil && serr != nil {
		t.Errorf("issue age 10 below the valuation table's first age 20: valued silently (CV %.6f), where the same table as mortality is refused (%v)", s.CashValue[0], serr)
	}
}
