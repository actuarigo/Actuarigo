package assets

import "testing"

func TestScaleHoldingsAndExternalFlows(t *testing.T) {
	c, err := fixturePool("trading", "asset_inforce_external", "assets_external")
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{ValuationDate: c.ValuationDate, Months: 120, Strategy: NoTrades{}, MarketValues: true}
	base, err := Project(c, opt)
	if err != nil {
		t.Fatal(err)
	}
	half, err := Project(c.Scale(0.5), opt)
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string][2][]float64{"par": {base.Par, half.Par}, "book": {base.BookValue, half.BookValue},
		"market": {base.MarketValue, half.MarketValue}, "accrued": {base.AccruedInterest, half.AccruedInterest},
		"coupons": {base.Coupons, half.Coupons}, "principal": {base.Principal, half.Principal}, "income": {base.NetInvestmentIncome, half.NetInvestmentIncome}} {
		for k := range p[0] {
			if !near(p[1][k], 0.5*p[0][k], 1e-12) {
				t.Fatalf("%s month %d: scaled %v, want half of %v", name, k+1, p[1][k], p[0][k])
			}
		}
	}
	if !near(half.OpeningBookValue+half.OpeningAccruedInterest, 0.5*(base.OpeningBookValue+base.OpeningAccruedInterest), 1e-15) {
		t.Fatal("opening assets not halved")
	}
	// The original is untouched (Scale copies the external flows).
	again, _ := Project(c, opt)
	if !same(again.Coupons, base.Coupons) {
		t.Fatal("Scale changed the config it copied")
	}
	// Every scenario's path is scaled.
	cs, _ := c.Scale(0.5).ForScenario(2)
	b2, _ := c.ForScenario(2)
	r1, _ := Project(b2, opt)
	r2, err := Project(cs, opt)
	if err != nil {
		t.Fatal(err)
	}
	for k := range r1.Principal {
		if !near(r2.Principal[k], 0.5*r1.Principal[k], 1e-12) {
			t.Fatalf("scenario 2 month %d: principal %v, want half of %v", k+1, r2.Principal[k], r1.Principal[k])
		}
	}
}
