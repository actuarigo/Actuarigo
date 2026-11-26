package assets

import "testing"

// Two projections summed: every monthly column and opening balance is the
// sum of the two, holdings concatenated, ALM present values added; one
// result is returned as it is.
func TestSum(t *testing.T) {
	c, err := LoadConfig("../testdata/assets/assets_external.yaml")
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{ValuationDate: c.ValuationDate, Months: 120, Strategy: NoTrades{}, MarketValues: true, SnapshotMonths: []int{0, 12}, ByPortfolio: true}
	a, err := Project(c, opt)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Project(c.Scale(0.25), opt)
	if err != nil {
		t.Fatal(err)
	}
	if Sum(a) != a {
		t.Fatal("Sum of one result is not that result")
	}
	s := Sum(a, b)
	for name, p := range map[string][3][]float64{"par": {a.Par, b.Par, s.Par}, "book": {a.BookValue, b.BookValue, s.BookValue},
		"cash": {a.Cash, b.Cash, s.Cash}, "income": {a.NetInvestmentIncome, b.NetInvestmentIncome, s.NetInvestmentIncome},
		"coupons": {a.Coupons, b.Coupons, s.Coupons}, "principal": {a.Principal, b.Principal, s.Principal}} {
		for k := range p[0] {
			if p[2][k] != p[0][k]+p[1][k] {
				t.Fatalf("%s month %d: sum %v, want %v + %v", name, k+1, p[2][k], p[0][k], p[1][k])
			}
		}
	}
	if s.OpeningBookValue != a.OpeningBookValue+b.OpeningBookValue || s.OpeningCash != a.OpeningCash+b.OpeningCash {
		t.Fatal("opening balances not summed")
	}
	if len(s.ByPortfolio) == 0 || s.ByPortfolio[0].BookValue[5] != a.ByPortfolio[0].BookValue[5]+b.ByPortfolio[0].BookValue[5] {
		t.Fatal("by-portfolio values not summed by name")
	}
	if len(s.Snapshots) != 2 || len(s.Snapshots[1].Holdings) != len(a.Snapshots[1].Holdings)+len(b.Snapshots[1].Holdings) {
		t.Fatal("snapshot holdings not concatenated")
	}
	sa, sb, ss := a.Snapshots[1].ALM.Assets, b.Snapshots[1].ALM.Assets, s.Snapshots[1].ALM.Assets
	if !near(ss.PV, sa.PV+sb.PV, 1e-14) || !near(ss.DollarDuration, sa.DollarDuration+sb.DollarDuration, 1e-14) {
		t.Fatal("ALM present values and dollar durations not added")
	}
	if sa.Defined() && !near(ss.Duration, sa.Duration, 1e-9) { // b is a scaled copy of a: the same duration
		t.Fatalf("summed duration %v, want %v", ss.Duration, sa.Duration)
	}
}
