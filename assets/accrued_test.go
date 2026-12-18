package assets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// accruedFixture loads one 1,000,000 6% semiannual bond, next coupon
// 2026-03-15 (valuation 2026-01-31), with accrued (blank for the
// whole-month rule), no defaults or expenses.
func accruedFixture(t *testing.T, accrued string) *Config {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "h.csv"), []byte("asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,accrued_interest\n"+
		"A,fixed,1000000,1010000,1005000,0.06,2,2031-03-15,,,"+accrued+"\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("inforce: h.csv\nvaluation_date: \"2026-01-31\"\ninvestment_expense: 0\ndefaults: {rate: 0, method: par_decrement}\nstrategy: none\n"), 0o644)
	c, err := legacyPool(filepath.Join(dir, "a.yaml"), LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestBondAccruedInterestColumn(t *testing.T) {
	given := accruedFixture(t, "22666.67")
	b := &given.Bonds[0]
	if b.AccruedInterest() != 22666.67 {
		t.Fatalf("accrued %v, want the row's 22666.67", b.AccruedInterest())
	}
	r := project(t, given, nil)
	// Month 2 holds 2026-03-15: the first coupon is still the contractual 30,000.
	if !near(r.Coupons[1], 30000, 1e-12) || r.Coupons[0] != 0 {
		t.Fatalf("first coupon %v (month 1 %v), want 30,000", r.Coupons[1], r.Coupons[0])
	}
	// Book value still reaches par at maturity, and the opening dirty
	// value is the market value + the given accrued.
	n := b.MaturityMonth()
	if got := r.BookValue[n-2]*(1+b.bookYield) - 1e6*0.06/12; !near(got, 1e6, 1e-9) {
		t.Fatalf("the book yield rolls the book value to %v at maturity, not par", got)
	}
	if got := b.dirtyValue(0, b.MarketSpread(), b.Par, configCurve(given)); !near(got, 1005000+22666.67, 1e-9) {
		t.Fatalf("dirty value %v", got)
	}
	// Blank: the whole-month rule (4 months since 2025-09-15: 20,000).
	whole := accruedFixture(t, "")
	if whole.Bonds[0].AccruedInterest() != 20000 {
		t.Fatalf("whole months: accrued %v, want 20,000", whole.Bonds[0].AccruedInterest())
	}
	if r := project(t, whole, nil); !near(r.Coupons[1], 30000, 1e-12) {
		t.Fatalf("whole months: first coupon %v", r.Coupons[1])
	}
	// More than the first coupon is an error.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "h.csv"), []byte("asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,accrued_interest\nA,fixed,1000000,1010000,1005000,0.06,2,2031-03-15,,,40000\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("inforce: h.csv\nvaluation_date: \"2026-01-31\"\ninvestment_expense: 0\ndefaults: {rate: 0, method: par_decrement}\nstrategy: none\n"), 0o644)
	if _, err := legacyPool(filepath.Join(dir, "a.yaml"), LoadOptions{}); err == nil || !strings.Contains(err.Error(), "more than the first coupon") {
		t.Fatalf("accrued above the coupon: %v", err)
	}
}
