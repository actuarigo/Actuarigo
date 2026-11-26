package assets

import (
	"strings"
	"testing"
)

func TestFirstTradeAtValuation(t *testing.T) {
	strategy := "cash: {rate: 0.02, minimum: 50000, minimum_pct: 0.01, maximum_pct: 0.03}\n" +
		"strategy: {kind: invest_new_money, weights: {corp_a_10y: 0.7, corp_bbb_5y: 0.3}, shortfall: sell_pro_rata%s}\n"
	liab := make([]float64, 36)
	for k := range liab {
		liab[k] = 20000 - 1000*float64(k)
	}
	run := func(first string) *Result {
		return runStrategy(t, tradingFixture(t, strings.Replace(strategy, "%s", first, 1)), 36, 3e6, liab)
	}
	def, month1, val := run(""), run(", first_trade: month_1"), run(", first_trade: valuation")
	// month_1 is the default, to the bit.
	if !same(def.Cash, month1.Cash) || !same(def.BookValue, month1.BookValue) || !same(def.NetInvestmentIncome, month1.NetInvestmentIncome) || len(def.Trades) != len(month1.Trades) {
		t.Fatal("first_trade: month_1 differs from the default")
	}
	// valuation: a round at month 0 leaves cash in the band at the end of
	// month 0, at the floor and cap set from the total assets then.
	cash, bought := val.OpeningCash, 0.0
	for _, tr := range val.Trades {
		if tr.Month == 0 {
			cash += tr.Proceeds
			bought += tr.Par
		}
	}
	total := val.TotalAssets(-1)
	floor, capAt := max(50000, 0.01*total), max(50000, 0.03*total)
	if bought == 0 || cash < floor*(1-1e-9) || cash > capAt*(1+1e-9) {
		t.Fatalf("end of month 0: cash %v (bought %v), want within [%v, %v]", cash, bought, floor, capAt)
	}
	// Month 0's trades count in month 1's totals: the assets still roll
	// forward, and month 1 pays the month-0 costs.
	checkRollForward(t, val)
	if val.Purchases[0] < bought || val.CashInterest[0] >= def.CashInterest[0] {
		t.Fatalf("month 1 purchases %v (month 0 bought %v); cash interest %v vs %v", val.Purchases[0], bought, val.CashInterest[0], def.CashInterest[0])
	}
	// Not with kind none.
	if _, err := loadTrading("strategy: {kind: none, first_trade: valuation}\n"); err == nil || !strings.Contains(err.Error(), "first_trade is not used by kind none") {
		t.Fatalf("kind none: %v", err)
	}
	if _, err := loadTrading(strings.Replace(strategy, "%s", ", first_trade: now", 1)); err == nil || !strings.Contains(err.Error(), "month_1 or valuation") {
		t.Fatalf("bad value: %v", err)
	}
}
