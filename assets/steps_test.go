package assets

import (
	"strings"
	"testing"
)

func TestWeightsByProjectionYear(t *testing.T) {
	liab := make([]float64, 84)
	for k := range liab {
		liab[k] = 50000
	}
	cash := "cash: {rate: 0.02}\n"
	byYear := cash + "strategy:\n  kind: invest_new_money\n  shortfall: sell_pro_rata\n  weights_by_projection_year:\n" +
		"    - {from_year: 1, weights: {corp_a_10y: 0.6, corp_bbb_5y: 0.3, cash: 0.1}}\n    - {from_year: 6, weights: {corp_a_10y: 0.8, cash: 0.2}}\n"
	r := runStrategy(t, tradingFixture(t, byYear), 84, 1e5, liab)
	bought := map[int]map[string]float64{}
	for _, tr := range r.Trades {
		if tr.Kind == KindBuy {
			if bought[tr.Month] == nil {
				bought[tr.Month] = map[string]float64{}
			}
			bought[tr.Month][tr.Template] += tr.Par
		}
	}
	// Month 60 (year 5) buys 0.6 : 0.3; month 61 (year 6) only corp_a_10y.
	if m := bought[60]; m["corp_bbb_5y"] == 0 || !near(m["corp_a_10y"]/m["corp_bbb_5y"], 2, 1e-12) {
		t.Fatalf("month 60 bought %v", m)
	}
	if m := bought[61]; m["corp_bbb_5y"] != 0 || m["corp_a_10y"] == 0 {
		t.Fatalf("month 61 bought %v", m)
	}
	// One entry is weights, to the bit.
	one := cash + "strategy:\n  kind: invest_new_money\n  shortfall: sell_pro_rata\n  weights_by_projection_year:\n" +
		"    - {from_year: 1, weights: {corp_a_10y: 0.6, corp_bbb_5y: 0.3, cash: 0.1}}\n"
	plain := cash + "strategy: {kind: invest_new_money, shortfall: sell_pro_rata, weights: {corp_a_10y: 0.6, corp_bbb_5y: 0.3, cash: 0.1}}\n"
	a, b := runStrategy(t, tradingFixture(t, one), 84, 1e5, liab), runStrategy(t, tradingFixture(t, plain), 84, 1e5, liab)
	if !same(a.Cash, b.Cash) || !same(a.BookValue, b.BookValue) || !same(a.NetInvestmentIncome, b.NetInvestmentIncome) || len(a.Trades) != len(b.Trades) {
		t.Fatal("a single weights_by_projection_year entry differs from weights")
	}
	for extra, want := range map[string]string{
		strings.Replace(byYear, "shortfall: sell_pro_rata", "shortfall: sell_pro_rata\n  weights: {cash: 1}", 1): "not both",
		strings.Replace(byYear, "from_year: 1,", "from_year: 2,", 1):                                             "must be from_year: 1",
		strings.Replace(byYear, "from_year: 6,", "from_year: 1,", 1):                                             "must be after 1",
		strings.Replace(byYear, "corp_a_10y: 0.8", "corp_a_10y: 0.7", 1):                                         "weights_by_projection_year[1].weights sum to",
		cash + "strategy: {kind: none, weights_by_projection_year: [{from_year: 1, weights: {cash: 1}}]}\n":      "is not used by kind none",
	} {
		if _, err := loadTrading(extra); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", extra, err, want)
		}
	}
}

func TestTargetsByProjectionYear(t *testing.T) {
	liab := make([]float64, 36)
	for k := range liab {
		liab[k] = 30000 - 1500*float64(k)
	}
	mix := "cash: {rate: 0.02}\n" + strings.Replace(mixYAML, "%s", "0.02", 1)
	steps := strings.Replace(mix, "  targets: {short: 0.4, long: 0.6}\n",
		"  targets_by_projection_year:\n    - {from_year: 1, targets: {short: 0.4, long: 0.6}}\n    - {from_year: 2, targets: {short: 0.8, long: 0.2}}\n", 1)
	one := strings.Replace(mix, "  targets: {short: 0.4, long: 0.6}\n", "  targets_by_projection_year:\n    - {from_year: 1, targets: {short: 0.4, long: 0.6}}\n", 1)
	base := runStrategy(t, tradingFixture(t, mix), 36, 1e5, liab)
	if a := runStrategy(t, tradingFixture(t, one), 36, 1e5, liab); !same(a.Cash, base.Cash) || !same(a.BookValue, base.BookValue) || len(a.Trades) != len(base.Trades) {
		t.Fatal("a single targets_by_projection_year entry differs from targets")
	}
	c := tradingFixture(t, steps)
	if c.Strategy.targetAt(0, 12) != 0.4 || c.Strategy.targetAt(0, 13) != 0.8 || c.Strategy.targetAt(1, 36) != 0.2 {
		t.Fatalf("targets %v", c.Strategy.TargetSteps)
	}
	// Year 2's rebalance (month 18) moves towards 80% short.
	r := runStrategy(t, c, 36, 1e5, liab)
	sells := 0
	for _, tr := range r.Trades {
		if tr.Month == 18 && tr.Reason == ReasonRebalance && tr.Kind == KindSell {
			sells++
		}
	}
	if sells == 0 {
		t.Fatal("no rebalance towards the year 2 targets")
	}
	if _, err := loadTrading(strings.Replace(steps, "  tolerance:", "  targets: {short: 0.4, long: 0.6}\n  tolerance:", 1)); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Errorf("targets and targets_by_projection_year: %v", err)
	}
}
