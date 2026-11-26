package assets

import (
	"math"
	"strings"
	"testing"
)

const fixedYAML = "strategy:\n  kind: invest_new_money\n  weights: {corp_a_10y: 0.6, corp_bbb_5y: 0.3, cash: 0.1}\n  shortfall: %s\n"

func strategyFixture(t *testing.T, shortfall, extra string) *Config {
	t.Helper()
	return tradingFixture(t, strings.Replace(fixedYAML, "%s", shortfall, 1)+extra)
}

// cashOnly keeps all new money in cash, so only the in-force bonds trade.
func cashOnly(t *testing.T, shortfall, extra string) *Config {
	t.Helper()
	return tradingFixture(t, "strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: "+shortfall+"}\n"+extra)
}

func runStrategy(t *testing.T, c *Config, months int, cash float64, liab []float64) *Result {
	t.Helper()
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: months, OpeningCash: cash, LiabilityCashFlow: liab})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// checkCash checks that cash moves by the month's cash flows and trades.
func checkCash(t *testing.T, r *Result) {
	t.Helper()
	saleCosts := make([]float64, r.Len())
	for _, tr := range r.Trades {
		if tr.Kind == KindSell {
			saleCosts[tr.Month-1] += tr.Costs
		}
	}
	prev := r.OpeningCash
	for k := 0; k < r.Len(); k++ {
		buyCosts := r.TransactionCosts[k] - saleCosts[k]
		want := prev + r.CashInterest[k] - r.BorrowingCost[k] + r.Coupons[k] + r.Principal[k] - r.InvestmentExpenses[k] +
			r.LiabilityCashFlow[k] + r.SalesProceeds[k] - r.Purchases[k] - buyCosts
		if !near(r.Cash[k], want, 1e-9) {
			t.Fatalf("month %d: cash %v, want %v", k+1, r.Cash[k], want)
		}
		prev = r.Cash[k]
	}
	checkRollForward(t, r)
}

func TestNewMoneyInvestsByWeight(t *testing.T) {
	c := strategyFixture(t, ShortfallSellProRata, "transaction_costs_bps: 10\ncash: {rate: 0.02, minimum: 5000}\n")
	r := runStrategy(t, c, 120, 1e6, nil)
	// Month 1: investable = opening cash + interest + the month's asset cash − 5000.
	investable := 1e6 + r.CashInterest[0] + r.Coupons[0] + r.Principal[0] - r.InvestmentExpenses[0] - 5000
	byTemplate := map[string]float64{}
	for _, tr := range r.Trades {
		if tr.Month == 1 {
			byTemplate[tr.Template] += tr.Par
		}
	}
	if !near(byTemplate["corp_a_10y"], 0.6*investable/1.001, 1e-12) || !near(byTemplate["corp_bbb_5y"], 0.3*investable/1.001, 1e-12) || len(byTemplate) != 2 {
		t.Fatalf("month 1 purchases %v, investable %v", byTemplate, investable)
	}
	// The cash weight stays in cash.
	if !near(r.Cash[0], 5000+0.1*investable, 1e-9) {
		t.Fatalf("cash %v, want %v", r.Cash[0], 5000+0.1*investable)
	}
	// Every month cash ends at the minimum plus the cash weight's share.
	for k := 1; k < r.Len(); k++ {
		prev := r.Cash[k-1]
		before := r.Cash[k] + r.Purchases[k]*1.001 // cash before the purchases
		if !near(r.Cash[k], 5000+0.1*(before-5000), 1e-9) {
			t.Fatalf("month %d: cash %v after investing %v (previous %v)", k+1, r.Cash[k], before, prev)
		}
	}
	checkCash(t, r)
}

func TestShortfallRules(t *testing.T) {
	liab := make([]float64, 24)
	liab[2] = -600000 // a large outflow in month 3
	for _, rule := range []string{ShortfallSellProRata, ShortfallSellShortest, ShortfallSellLongest, ShortfallBorrow} {
		c := cashOnly(t, rule, "cash: {rate: 0.02, minimum: 1000}\n")
		r := runStrategy(t, c, 24, 1000, liab)
		var sold []Trade
		for _, tr := range r.Trades {
			if tr.Month == 3 && tr.Kind == KindSell {
				sold = append(sold, tr)
			}
		}
		switch rule {
		case ShortfallBorrow:
			if len(sold) != 0 || r.Cash[2] >= 0 || r.BorrowingCost[3] <= 0 {
				t.Fatalf("borrow: sales %v, cash %v", sold, r.Cash[2])
			}
		default:
			if !near(r.Cash[2], 1000, 1e-9) {
				t.Fatalf("%s: cash %v after the shortfall sales, want the minimum", rule, r.Cash[2])
			}
			for _, tr := range sold {
				if tr.Reason != ReasonShortfall {
					t.Fatalf("%s: reason %s", rule, tr.Reason)
				}
			}
		}
		switch rule {
		case ShortfallSellProRata:
			if len(sold) != 4 {
				t.Fatalf("pro rata sold %d holdings", len(sold))
			}
			f := sold[0].Par / 1e6 // B1, par 1m
			if !near(sold[1].Par, f*500000, 1e-9) || !near(sold[2].Par, f*250000, 1e-9) {
				t.Fatalf("pro rata fractions differ: %+v", sold)
			}
		case ShortfallSellShortest:
			// B3 (month 29), then F1 (39), the last in part (par after
			// three months of par decrement defaults).
			if len(sold) != 2 || sold[0].Holding != "B3" || sold[1].Holding != "F1" || math.Abs(sold[0].Par-250000) > 1000 || sold[1].Par >= 740000 {
				t.Fatalf("shortest sold %+v", sold)
			}
		case ShortfallSellLongest:
			// B2 (2036) first, then B1 in part.
			if len(sold) != 2 || sold[0].Holding != "B2" || sold[1].Holding != "B1" || sold[1].Par >= 1e6 {
				t.Fatalf("longest sold %+v", sold)
			}
		}
		checkCash(t, r)
	}
	// A shortfall bigger than the whole portfolio sells everything and
	// borrows the rest.
	liab[2] = -1e8
	c := cashOnly(t, ShortfallSellProRata, "cash: {rate: 0.02}\n")
	r := runStrategy(t, c, 24, 0, liab)
	if r.Par[2] != 0 || r.Cash[2] >= 0 {
		t.Fatalf("par %v, cash %v", r.Par[2], r.Cash[2])
	}
	checkCash(t, r)
}

func TestMinTrade(t *testing.T) {
	c := strategyFixture(t, ShortfallSellProRata, "  min_trade: 400000\n")
	r := runStrategy(t, c, 3, 1e6, nil)
	// About 0.6m of corp_a_10y is bought; 0.3m of corp_bbb_5y is under
	// min_trade, so it stays in cash with the cash weight.
	if len(r.Trades) != 1 || r.Trades[0].Template != "corp_a_10y" || !near(r.Cash[0], r.Trades[0].Par/0.6*0.4, 1e-12) {
		t.Fatalf("trades %+v, cash %v", r.Trades, r.Cash[0])
	}
}

func TestCashWeightOneIsNoneWithCashInterest(t *testing.T) {
	liab := make([]float64, 130)
	for k := range liab {
		liab[k] = 2000 - 50*float64(k)
	}
	none := runStrategy(t, tradingFixture(t, "cash: {rate: 0.03}\n"), 130, 1e5, liab)
	all := runStrategy(t, tradingFixture(t, "cash: {rate: 0.03}\nstrategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow}\n"), 130, 1e5, liab)
	for name, p := range map[string][2][]float64{"cash": {none.Cash, all.Cash}, "nii": {none.NetInvestmentIncome, all.NetInvestmentIncome},
		"book": {none.BookValue, all.BookValue}, "par": {none.Par, all.Par}, "interest": {none.CashInterest, all.CashInterest}} {
		if !same(p[0], p[1]) {
			t.Fatalf("%s differs between none and invest_new_money with all in cash", name)
		}
	}
	if len(all.Trades) != 0 {
		t.Fatalf("trades %+v", all.Trades)
	}
	// none in the mapping form is the string form.
	m := runStrategy(t, tradingFixture(t, "cash: {rate: 0.03}\nstrategy: {kind: none}\n"), 130, 1e5, liab)
	if !same(m.Cash, none.Cash) || !same(m.MarketValue, none.MarketValue) {
		t.Fatal("kind: none differs from strategy: none")
	}
}

const mixYAML = `strategy:
  kind: target_mix
  weights: {corp_a_10y: 0.5, corp_bbb_5y: 0.5}
  shortfall: sell_pro_rata
  targets: {short: 0.4, long: 0.6}
  buckets:
    - {name: short, term_band: [0, 5], templates: [corp_bbb_5y]}
    - {name: long, term_band: [5, 100], templates: [corp_a_10y]}
  tolerance: %s
  rebalance_months: 6
`

func TestTargetMixInsideTheBandIsNewMoney(t *testing.T) {
	liab := make([]float64, 60)
	for k := range liab {
		liab[k] = 30000 - 1500*float64(k)
	}
	fixed := runStrategy(t, tradingFixture(t, "strategy: {kind: invest_new_money, weights: {corp_a_10y: 0.5, corp_bbb_5y: 0.5}, shortfall: sell_pro_rata}\n"), 60, 1e5, liab)
	mix := runStrategy(t, tradingFixture(t, strings.Replace(mixYAML, "%s", "0.99", 1)), 60, 1e5, liab)
	if !same(fixed.Cash, mix.Cash) || !same(fixed.BookValue, mix.BookValue) || len(fixed.Trades) != len(mix.Trades) {
		t.Fatal("target_mix with every bucket inside the band differs from invest_new_money")
	}
	for _, tr := range mix.Trades {
		if tr.Reason == ReasonRebalance {
			t.Fatalf("rebalanced inside the band: %+v", tr)
		}
	}
}

func TestTargetMixRebalances(t *testing.T) {
	c := tradingFixture(t, strings.Replace(mixYAML, "%s", "0.02", 1)+"transaction_costs_bps: 5\n")
	r := runStrategy(t, c, 36, 0, nil)
	mix := c.NewStrategy().(*TargetMix)
	months := map[int]bool{}
	for _, tr := range r.Trades {
		if tr.Reason == ReasonRebalance {
			months[tr.Month] = true
			if tr.Month%6 != 0 {
				t.Fatalf("rebalanced in month %d", tr.Month)
			}
		}
	}
	if len(months) == 0 {
		t.Fatal("never rebalanced")
	}
	// After a rebalance every bucket is inside its band, unless the
	// purchases were scaled to cash.
	s, x := replay(t, c, r, 6)
	v, _, total := mix.values(s, x)
	for k, b := range mix.Spec.Buckets {
		if w := v[k] / total; math.Abs(w-b.Target) > 0.02+1e-9 {
			t.Fatalf("bucket %s at %v after rebalancing, target %v", b.Name, w, b.Target)
		}
	}
	checkCash(t, r)
}

// replay reruns c to the end of month and returns the state after the
// month's rebalance trades (in Reinvest, before the reinvestment, which
// keeps the bucket weights inside the band only up to the new cash).
func replay(t *testing.T, c *Config, r *Result, month int) (*State, *Context) {
	t.Helper()
	var got *State
	var ctx *Context
	spy := &spyStrategy{Strategy: c.NewStrategy(), at: month, got: &got, ctx: &ctx}
	if _, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: month + 1, Strategy: spy}); err != nil {
		t.Fatal(err)
	}
	return got, ctx
}

type spyStrategy struct {
	Strategy
	at  int
	got **State
	ctx **Context
}

func (s *spyStrategy) Reinvest(m int, st *State, x *Context) []Purchase {
	if m == s.at {
		cp := *st
		cp.Holdings = append([]Holding(nil), st.Holdings...)
		*s.got, *s.ctx = &cp, x
	}
	return s.Strategy.Reinvest(m, st, x)
}

func TestStrategyLoadErrors(t *testing.T) {
	for _, tc := range []struct{ extra, want string }{
		{"strategy: {kind: invest_new_money, weights: {corp_a_10y: 0.5}, shortfall: borrow}\n", "sum to 0.5"},
		{"strategy: {kind: invest_new_money, weights: {nope: 1}, shortfall: borrow}\n", "no template of that name"},
		{"strategy: {kind: invest_new_money, weights: {cash: 1}}\n", `"shortfall"`},
		{"strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: sell_all}\n", `shortfall "sell_all" must be sell_pro_rata`},
		{"strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow, tolerance: 0.1}\n", "tolerance is not used"},
		{"strategy: {kind: invest_new_money, weights: {cash: 1}, shortfall: borrow, rebalance: 3}\n", "rebalance"},
		{"strategy: {kind: buy_and_hold}\n", `kind "buy_and_hold" must be none, invest_new_money`},
		// The names before the 2026-11 rename are refused, not read as the new kinds.
		{"strategy: {kind: fixed_allocation, weights: {cash: 1}, shortfall: borrow}\n", `kind "fixed_allocation" must be none, invest_new_money, target_mix`},
		{"strategy: {kind: constant_mix, weights: {cash: 1}, shortfall: borrow}\n", `kind "constant_mix" must be none, invest_new_money, target_mix`},
		{"strategy: {weights: {cash: 1}}\n", `"kind"`},
		{"strategy: hold\n", "give strategy: {kind"},
		{strings.Replace(mixYAML, "%s", "0.02", 1) + "  measure: fair\n", "measure"},
		{strings.Replace(strings.Replace(mixYAML, "%s", "0.02", 1), "long: 0.6", "long: 0.5", 1), "targets sum"},
		{strings.Replace(strings.Replace(mixYAML, "%s", "0.02", 1), "templates: [corp_a_10y]", "templates: [x]", 1), "no template x"},
		{strings.Replace(strings.Replace(mixYAML, "%s", "0.02", 1), "[5, 100]", "[5, 1]", 1), "term_band"},
		{strings.Replace(strings.Replace(mixYAML, "%s", "0.02", 1), "{short: 0.4, long: 0.6}", "{short: 0.4, long: 0.5, mid: 0.1}", 1), "no bucket of that name"},
		{strings.Replace(strings.Replace(mixYAML, "%s", "0.02", 1), "term_band: [0, 5]", "ratings: [AA+], term_band: [0, 5]", 1), "bucket short: rating AA+ is in neither the letters scheme (AAA … NR) nor the commercial mortgage scale (CM1 … CM5)"},
	} {
		_, err := loadTrading(tc.extra)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want %q", tc.extra, err, tc.want)
		}
	}
}
