package assets

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The amendment to EB1b (2026-11-12): the table's axis, whether it
// is annualised and its rating columns are the table's own, not the BMA's,
// so VM-20 can reuse the machinery.

// writeTable writes a table in a temporary folder and returns its path.
func writeTable(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestDefaultCostByWAL: a table by wal_at_valuation reads each holding's
// WAL at the valuation date, frozen: the same rate in every projection year
// though the holding's remaining life shortens; a holding bought later
// reads its WAL at purchase. A blank *_annualised reads it plain; yes is a
// typed-table error.
func TestDefaultCostByWAL(t *testing.T) {
	tab := writeTable(t, "wal.csv", "rating,wal_at_valuation,rate\nBBB,0,0.001\nBBB,5,0.002\nBBB,8,0.003\n")
	holdings := costsHeader + "B10,fixed,1000,1000,1000,0.05,1,2036-12-31,,,BBB,\n"
	c, err := costsFixture(t, holdings, "defaults: {method: nominal_by_year, expected_loss_table: "+tab+"}", "")
	if err != nil {
		t.Fatal(err)
	}
	r := project(t, c, nil)
	// WAL 10 at the valuation date: 0.3% a year for every year, though its
	// WAL is below 8 from year 3 and below 5 from year 6.
	for y := 1; y <= 9; y++ {
		if want := 1000 * math.Pow(1-0.003, float64(y)); math.Abs(r.Par[12*y-1]-want) > 1e-9 {
			t.Errorf("year %d: par %.9f, want %.9f (0.3%% every year)", y, r.Par[12*y-1], want)
		}
	}
	// A holding of 6 years reads the 5-year row at the valuation date; the
	// same bond bought in month 40 (2.67 years left) the 0-year row.
	six := costsHeader + "B6,fixed,1000,1000,1000,0.05,1,2032-12-31,,,BBB,\n"
	c6, err := costsFixture(t, six, "defaults: {method: nominal_by_year, expected_loss_table: "+tab+"}", "")
	if err != nil {
		t.Fatal(err)
	}
	held := Holding{Bond: &c6.Bonds[0]}
	bought := c6.Bonds[0]
	bought.purchased = 40
	late := Holding{Bond: &bought}
	for _, month := range []int{1, 30, 60} {
		if got := c6.scaledDefault(&held, month); !near(got, monthlyOf(0.002), 1e-15) {
			t.Errorf("held, month %d: %v, want 0.2%%'s monthly rate", month, got)
		}
	}
	if got := c6.scaledDefault(&late, 41); !near(got, monthlyOf(0.001), 1e-15) {
		t.Errorf("bought in month 40, month 41: %v, want the 0-year row's 0.1%%", got)
	}
	if got := c6.scaledDefault(&late, 70); !near(got, monthlyOf(0.001), 1e-15) {
		t.Errorf("bought in month 40, month 70: %v, want its WAL at purchase kept", got)
	}
	// A WAL part sums with a projection-year part: the shipped expected
	// loss (annualised) plus the WAL table's rate.
	el, _ := filepath.Abs(ddTables + "dd_sr_unsecured_expected_loss.csv")
	mixed, err := costsFixture(t, holdings, "defaults: {method: nominal_by_year, expected_loss_table: "+el+", downgrade_table: "+tab+", downgrade_share: 1}", "")
	if err != nil {
		t.Fatal(err)
	}
	only, err := costsFixture(t, holdings, "defaults: {method: nominal_by_year, expected_loss_table: "+el+"}", "")
	if err != nil {
		t.Fatal(err)
	}
	a, b := mixed.DefaultCosts.AnnualRatesAt("BBB", 10, 12), only.DefaultCosts.AnnualRates("BBB", 12)
	for y := range a {
		if !near(a[y], b[y]+0.003, 1e-12) {
			t.Errorf("year %d: %v, want the expected loss's %v + 0.3%%", y+1, a[y], b[y])
		}
	}
	// Annualised: yes on a table by WAL is an error; no reads it as blank.
	if _, err := costsFixture(t, holdings, "defaults: {method: nominal_by_year, expected_loss_table: "+tab+", expected_loss_annualised: true}", ""); err == nil ||
		!strings.Contains(err.Error(), "expected_loss_annualised") || !strings.Contains(err.Error(), "wal_at_valuation") {
		t.Errorf("annualised WAL table: %v", err)
	}
	if _, err := costsFixture(t, holdings, "defaults: {method: nominal_by_year, expected_loss_table: "+tab+", expected_loss_annualised: false}", ""); err != nil {
		t.Errorf("a plain WAL table: %v", err)
	}
}

// TestDefaultCostPlainAnnual: a projection-year table marked not annualised
// holds each year's rate as given.
func TestDefaultCostPlainAnnual(t *testing.T) {
	el, _ := filepath.Abs(ddTables + "dd_sr_unsecured_expected_loss.csv")
	holdings := costsHeader + "B1,fixed,1000,1000,1000,0.05,1,2036-12-31,,,BBB,\n"
	c, err := costsFixture(t, holdings, "defaults: {method: nominal_by_year, expected_loss_table: "+el+", expected_loss_annualised: false}", "")
	if err != nil {
		t.Fatal(err)
	}
	got := c.DefaultCosts.AnnualRates("BBB", 25)
	for y, q := range got {
		if want := ddExpectedLoss[min(y+1, 10)-1][3] / 100; !near(q, want, 1e-12) {
			t.Errorf("year %d: %v, want the table's %v as given", y+1, q, want)
		}
	}
	// The same table annualised (blank) reads as the BMA's: year 2 differs.
	ann, err := costsFixture(t, holdings, "defaults: {method: nominal_by_year, expected_loss_table: "+el+"}", "")
	if err != nil {
		t.Fatal(err)
	}
	if a := ann.DefaultCosts.AnnualRates("BBB", 2); near(a[1], got[1], 1e-9) || !near(a[0], got[0], 1e-15) {
		t.Errorf("annualised %v, plain %v: year 1 should agree and year 2 differ", a, got[:2])
	}
	// One plain and one annualised: the downgrade as given is added to the
	// annualised expected loss's yearly rate.
	dg, _ := filepath.Abs(ddTables + "dd_sr_unsecured_downgrade.csv")
	sum, err := costsFixture(t, holdings, "defaults: {method: nominal_by_year, expected_loss_table: "+el+", downgrade_table: "+dg+", downgrade_annualised: false}", "")
	if err != nil {
		t.Fatal(err)
	}
	s, e := sum.DefaultCosts.AnnualRates("BBB", 10), ann.DefaultCosts.AnnualRates("BBB", 10)
	for y := range s {
		if want := e[y] + ddDowngrade[y][3]/100; !near(s[y], want, 1e-12) {
			t.Errorf("year %d: %v, want %v", y+1, s[y], want)
		}
	}
}

// TestDefaultCostAnyColumns: rating_columns maps any rating to any row of
// the table; nothing in the code ties a scale to a column.
func TestDefaultCostAnyColumns(t *testing.T) {
	tab := writeTable(t, "custom.csv", "# a made-up table\nrating,projection_year,rate\ngrade-7,1,0.004\nX1,1,0.009\nX1,3,0.001\n")
	cols := writeTable(t, "cols.csv", "rating,column\nAAA,X1\n3,grade-7\n,grade-7\nCM4,X1\n")
	holdings := costsHeader + "B1,fixed,1000,1000,1000,0.05,1,2036-12-31,,,AAA,\n"
	c, err := costsFixture(t, holdings, fmt.Sprintf("defaults: {method: nominal_by_year, expected_loss_table: %s, expected_loss_annualised: false, rating_columns: %s}", tab, cols), "")
	if err != nil {
		t.Fatal(err)
	}
	k := c.DefaultCosts
	for rating, want := range map[string][]float64{
		"AAA": {0.009, 0.009, 0.001, 0.001},
		"CM4": {0.009, 0.009, 0.001, 0.001},
		"3":   {0.004, 0.004, 0.004, 0.004},
		"":    {0.004, 0.004, 0.004, 0.004},
	} {
		got := k.AnnualRates(rating, 4)
		for y := range want {
			if got == nil || !near(got[y], want[y], 1e-12) {
				t.Errorf("rating %q: %v, want %v", rating, got, want)
				break
			}
		}
	}
	if k.AnnualRates("BBB", 1) != nil {
		t.Error("BBB, with no row of its reading or its own, has rates")
	}
	// A mapping to a row the table does not have is an error naming both.
	bad := writeTable(t, "bad.csv", "rating,column\nAAA,Z9\n")
	_, err = costsFixture(t, holdings, fmt.Sprintf("defaults: {method: nominal_by_year, expected_loss_table: %s, rating_columns: %s}", tab, bad), "")
	if err == nil || !strings.Contains(err.Error(), "reads the row Z9") {
		t.Errorf("a mapping to a missing row: %v", err)
	}
}
