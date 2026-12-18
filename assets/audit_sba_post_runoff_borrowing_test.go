package assets

import (
	"math"
	"testing"
)

func TestAuditSBAForbidBorrowingDoesNotChargePostRunoffResidual(t *testing.T) {
	c := solveFixture(t, "Z1,,fixed,1000,1000,1000,0,1,2026-02-28,,,,,,,\n", "",
		"strategy: {kind: invest_new_money, weights: {t5: 1}, shortfall: sell_pro_rata}\ncash: {rate: 0.02}\n")
	o, err := LoadOverlay(writeOverlay(t, t.TempDir(), "forbid: [borrowing]\n"))
	if err != nil {
		t.Fatal(err)
	}
	withoutOverlay := c
	c, err = o.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	// The $1,000 bond matures in month 1 and the last liability pays
	// $1,010, leaving a $10 unfunded balance. There are no remaining
	// liabilities or holdings in month 2. Financing that balance at the
	// 4% annual fallback would charge 10 × [(1.04)^(1/12) − 1] =
	// $0.032737398 in month 2. The SBA tail must charge exactly zero.
	flows := []float64{-1010, 0}
	opts := Options{ValuationDate: c.ValuationDate, Months: 2, LiabilityCashFlow: flows}
	r, err := Project(c, opts)
	if err != nil {
		t.Fatal(err)
	}
	if r.Cash[0] != -10 {
		t.Fatalf("month 1 cash = %.9f, want -10", r.Cash[0])
	}
	least, err := (RunOff{Tolerance: 1000}).Value(r, flows)
	if err != nil || least != -10 {
		t.Fatalf("run-off objective = %.9f, want -10 unfunded (error %v)", least, err)
	}
	if got := r.BorrowingCost[1]; got != 0 || r.Cash[1] != -10 {
		t.Errorf("forbidden borrowing: month 2 borrowing cost %.9f and cash %.9f, want 0 and -10", got, r.Cash[1])
	}
	want := 10 * (math.Pow(1.04, 1.0/12) - 1)
	control, err := Project(withoutOverlay, opts)
	if err != nil || math.Abs(control.BorrowingCost[1]-want) > 1e-12 {
		t.Fatalf("ordinary projection did not retain its borrowing interest: %v, err %v", control, err)
	}
	opts.LiabilityCashFlow = []float64{-1010, 1, 0}
	opts.Months = 3
	extended, err := Project(c, opts)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(extended.BorrowingCost[1]-want) > 1e-12 || extended.BorrowingCost[2] != 0 {
		t.Fatalf("moving the last liability to month 2: borrowing costs %v, want [0 %g 0]", extended.BorrowingCost, want)
	}
}
