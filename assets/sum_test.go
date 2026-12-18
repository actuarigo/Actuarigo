package assets

import (
	"reflect"
	"testing"
)

// Two projections summed: every monthly column and opening balance is the
// sum of the two, holdings concatenated, ALM present values added; one
// result is returned as it is.
func TestSum(t *testing.T) {
	c, err := fixturePool("trading", "asset_inforce_external", "assets_external")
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

// notSummed are the Result's monthly series that Sum deliberately does not
// add, each with its reason. Every other []float64 field of Result is added
// by Sum: a new series that is on neither side fails this test (TD1d).
var notSummed = map[string]string{}

// Every monthly series on a Result is added up by Sum, or is listed above
// with its reason: a series left out of Sum is zero in the total of a run
// with more than one portfolio and right in a run with one.
func TestSumCoversEverySeries(t *testing.T) {
	const n = 3
	full := func(v float64) *Result {
		r := &Result{}
		rv := reflect.ValueOf(r).Elem()
		for i := 0; i < rv.NumField(); i++ {
			f := rv.Field(i)
			if f.Type() == reflect.TypeOf([]float64(nil)) && f.CanSet() {
				s := make([]float64, n)
				for k := range s {
					s[k] = v
				}
				f.Set(reflect.ValueOf(s))
			}
		}
		return r
	}
	got := Sum(full(1), full(2))
	gv := reflect.ValueOf(got).Elem()
	rt := gv.Type()
	for i := 0; i < rt.NumField(); i++ {
		name := rt.Field(i).Name
		if rt.Field(i).Type != reflect.TypeOf([]float64(nil)) || !rt.Field(i).IsExported() {
			continue
		}
		reason, listed := notSummed[name]
		s, _ := gv.Field(i).Interface().([]float64)
		added := len(s) == n && s[0] == 3 && s[n-1] == 3
		switch {
		case added && listed:
			t.Errorf("Result.%s is added by Sum but is listed in notSummed (%s): remove it from the list", name, reason)
		case !added && !listed:
			t.Errorf("Result.%s is a monthly series Sum (assets/sum.go) does not add: add it to Sum, or to notSummed in sum_test.go with its reason (and check its column in asset_cashflows.csv, internal/runner/asset_output.go)", name)
		}
	}
}
