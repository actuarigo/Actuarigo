package assets

import (
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// An unfloored floater whose index resets below 0 rolls and reloads from
// its own holdings file, at a coupon date (no accrued interest) and between
// coupon dates (negative accrued interest), and projects on as the base run.
func TestRolledNegativeResetFloater(t *testing.T) {
	d := newPoolDir(t)
	h := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread\nF,float,1000000,1000000,1000000,0.02,4,2028-01-31,3m,0\n"
	d.write("rates.csv", "scenario,time,3m\n1,0,0.02\n1,3,-0.01\n1,36,-0.01\n")
	rates, err := scenarios.LoadInterestRates(d.write("rates.yaml", "file: {path: rates.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors: [{tenor: 3m, column: 3m}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	assume := d.write("assets.yaml", "investment_expense: 0\ndefaults: {rate: 0, method: par_decrement}\n")
	p := oldSpec(oldPortfolio{Name: "negative_reset", Assumptions: assume, Holdings: []FileRef{d.holdings("b", RecordBondHoldings, h)}})
	c, err := LoadPool(d.spec(p), LoadOptions{InterestRates: &rates})
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{ValuationDate: c.ValuationDate, Months: 12, OpeningCash: 1000, MarketValues: true, SnapshotMonths: []int{3, 4, 9}}
	r, err := Project(c, opts)
	if err != nil {
		t.Fatal(err)
	}
	if r.Coupons[5] >= 0 {
		t.Fatalf("month 6 coupon %v: the fixture should reset below 0", r.Coupons[5])
	}
	for _, m := range []int{3, 4} {
		rollTrip(t, r, opts, m, "negative_reset", assume, &rates, 1, 1e-10)
	}
}
