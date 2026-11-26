package projection

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A refund life annuity that has paid out more than its premium has no
// refund left: issued in 2000, 320,000 paid on a 100,000 premium, a cash or
// installment refund record loads and projects exactly as the same record
// with no refund (no death refund, no refund payments in any month), while
// its policy summary keeps the record's refund_type.
func TestRefundExhausted(t *testing.T) {
	b := sexBasis(t, 0.05, 0.05)
	cfg := Config{Product: ProductSPIA, HorizonMonths: 360, ValuationDate: date(2025, 12, 31)}
	record := func(refund RefundType, paid float64) ModelPoint {
		mp := spia(AnnuityLife, 0, 0)
		mp.IssueDate = date(2000, 1, 1)
		mp.Annuity.Refund = refund
		if refund != RefundNone {
			mp.Annuity.PaymentsToDate, mp.Annuity.PaymentsToDateGiven = paid, true
		}
		return mp
	}
	project := func(mp ModelPoint) Result {
		t.Helper()
		if err := checkRecord(mp, ProductSPIA); err != nil {
			t.Fatal(err)
		}
		r, err := Project(mp, b, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	none := project(record(RefundNone, 0))
	for _, refund := range []RefundType{RefundCash, RefundInstallment} {
		for _, paid := range []float64{320000, 100000} {
			mp := record(refund, paid)
			if !mp.RefundExhausted() {
				t.Fatalf("%s, %v paid: not exhausted", refund, paid)
			}
			r := project(mp)
			if !reflect.DeepEqual(r.Flows, none.Flows) || r.PV != none.PV || r.EndInForce != none.EndInForce {
				t.Errorf("%s, %v paid: projection differs from no refund (PV %+v, want %+v)", refund, paid, r.PV, none.PV)
			}
			a := r.Annuity()
			if sum(a.RefundLumpSums) != 0 || sum(a.RefundPayments) != 0 || sum(a.RefundInForce) != 0 || sum(r.Flows.DeathBenefits) != 0 {
				t.Errorf("%s, %v paid: a refund in some month", refund, paid)
			}
			if got := r.ModelPoint.Annuity.RefundLabel(); got != string(refund) {
				t.Errorf("%s: summary refund_type %q", refund, got)
			}
		}
	}
	// Short of the premium, the refund is still there.
	if mp := record(RefundCash, 99999); mp.RefundExhausted() {
		t.Fatal("99,999 of 100,000 paid: exhausted")
	}
}

// A mortality table whose last rate is below 1 ends the lives that outlive
// it: past the table's last age q is 1 (ExperienceMortality.Qx), so a life
// annuity does not run to the horizon on such a table (the shipped SSA 2023
// period table ends at 119 with q = 0.9266).
func TestSPIAMortalityTableEndsBelowOne(t *testing.T) {
	dir := t.TempDir()
	var tbl strings.Builder
	tbl.WriteString("attained_age,rate\n")
	for a := 0; a <= 100; a++ {
		tbl.WriteString(strconv.Itoa(a) + ",0.2\n")
	}
	p := filepath.Join(dir, "short.csv")
	if err := os.WriteFile(p, []byte(tbl.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("../testdata/liability_assumptions_spia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	y := string(src[:strings.Index(string(src), "mortality:")]) + "mortality:\n  table: " + p +
		"\n  scalar: 1.00\n  additive: 0.00\n  improvement: {rate: 0.00, type: generational, base_year: 2000}\n"
	bp := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(bp, []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(bp)
	if err != nil {
		t.Fatal(err)
	}
	mp := spia(AnnuityLife, 0, 0)
	mp.IssueAge = 95 // ages 95..100 on the table, 101 past it
	r := projectSPIA(t, mp, b, 120)
	for m := 0; m < 120; m++ {
		switch q := r.Flows.QxAnnual[m]; {
		case m < 72 && q != 0.2:
			t.Fatalf("month %d (age %d): q %v, want the table's 0.2", m, 95+m/12, q)
		case m >= 72 && q != 0 && q != 1:
			t.Fatalf("month %d (age %d): q %v, want 1 past the table", m, 95+m/12, q)
		}
	}
	if r.Flows.InForce[84] != 0 || r.EndInForce != 0 {
		t.Fatalf("in force past the table: %v at age 102, %v at the horizon", r.Flows.InForce[84], r.EndInForce)
	}
}
