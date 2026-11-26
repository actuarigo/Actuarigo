package assets

import (
	"strings"
	"testing"
)

// loadUniverse loads a pool whose strategy buys from a purchase universe
// with one row of the given coupon_type and index.
func loadUniverse(t *testing.T, couponType, index string) (*Config, error) {
	d := newPoolDir(t)
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", flatAssumptions), Holdings: []FileRef{d.holdings("a", RecordBondHoldings, bondHead+bondA)}}))
	d.write("u.csv", "name,term_years,coupon_type,frequency,rating,spread,index,weight\nc5,5,"+couponType+",2,A,0.01,"+index+",1\n")
	file := d.write("s.yaml", "kind: invest_new_money\nuniverse: {file: u.csv, layout: "+BuiltinPurchaseUniverse+"}\nshortfall: sell_pro_rata\n"+
		"cash: {rate: 0.02}\nbought_assets: {investment_expense: 0.001, defaults: {rate: 0.002}}\n")
	spec.Strategy = &StrategyRef{Name: "s", File: file}
	return LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
}

// reinvest-01: a purchase universe row's coupon_type is fixed or float
// (blank: fixed); anything else is refused, as on a holdings row.
func TestAuditUniverseCouponType(t *testing.T) {
	for _, bad := range []string{"floating", "variable", "Float rate"} {
		for _, index := range []string{"", "3m"} {
			_, err := loadUniverse(t, bad, index)
			if err == nil || !strings.Contains(err.Error(), "coupon_type") || !strings.Contains(err.Error(), "row c5") ||
				!strings.Contains(err.Error(), "fixed or float") {
				t.Errorf("coupon_type %q, index %q: got %v, want a refusal naming row c5 and fixed or float", bad, index, err)
			}
			if err != nil && strings.Contains(err.Error(), "index is for float rows") {
				t.Errorf("coupon_type %q, index %q: misleading message %v", bad, index, err)
			}
		}
	}
	for _, tc := range []struct {
		couponType, index string
		floating          bool
	}{
		{"fixed", "", false},
		{"", "", false},
		{"FIXED", "", false},
		{"float", "3m", true},
		{"FLOAT", "3m", true},
	} {
		c, err := loadUniverse(t, tc.couponType, tc.index)
		if err != nil {
			t.Errorf("coupon_type %q: %v", tc.couponType, err)
			continue
		}
		if got := c.Templates[0].Floating; got != tc.floating {
			t.Errorf("coupon_type %q: floating = %v, want %v", tc.couponType, got, tc.floating)
		}
	}
}

// reinvest-02: with cash.maximum_pct, a weights_by_projection_year step
// with all its weight in cash is refused, naming its year.
func TestAuditCapWithCashOnlyYear(t *testing.T) {
	const head = "strategy:\n  kind: invest_new_money\n  shortfall: sell_pro_rata\n  weights_by_projection_year:\n"
	_, err := loadTrading("cash: {rate: 0.02, maximum_pct: 0.02}\n" + head +
		"    - {from_year: 1, weights: {corp_a_10y: 1}}\n    - {from_year: 2, weights: {cash: 1}}\n")
	if err == nil || !strings.Contains(err.Error(), "cash.maximum_pct is set, but weights_by_projection_year from year 2 puts all the weight in cash") {
		t.Errorf("got %v, want the refusal naming year 2", err)
	}

	// Template weights in every year: loads, and cash stays at or under the cap.
	c, err := loadTrading("cash: {rate: 0.02, maximum_pct: 0.02}\n" + head +
		"    - {from_year: 1, weights: {corp_a_10y: 1}}\n    - {from_year: 2, weights: {cash: 0.5, corp_a_10y: 0.5}}\n")
	if err != nil {
		t.Fatal(err)
	}
	liab := make([]float64, 24)
	for k := range liab {
		liab[k] = 50000
	}
	r := runStrategy(t, c, 24, 2e6, liab)
	for k := 0; k < r.Len(); k++ {
		if limit := 0.02 * totalBefore(r, k); r.Cash[k] > limit*(1+1e-9) {
			t.Errorf("month %d: cash %.2f above the cap %.2f", k+1, r.Cash[k], limit)
		}
	}

	// No maximum_pct: a cash-only year loads.
	if _, err := loadTrading("cash: {rate: 0.02}\n" + head +
		"    - {from_year: 1, weights: {corp_a_10y: 1}}\n    - {from_year: 2, weights: {cash: 1}}\n"); err != nil {
		t.Errorf("no maximum_pct, cash-only year 2: %v", err)
	}
}
