package assets

import (
	"math"
	"strings"
	"testing"
)

// scripted trades as told, by month.
type scripted struct {
	sales     func(month int, s *State) []Sale
	purchases func(month int, s *State) []Purchase
	reinvest  func(month int, s *State) []Purchase
}

func (x scripted) Sales(m int, s *State, _ *Context) []Sale {
	if x.sales == nil {
		return nil
	}
	return x.sales(m, s)
}
func (x scripted) Purchases(m int, s *State, _ *Context) []Purchase {
	if x.purchases == nil {
		return nil
	}
	return x.purchases(m, s)
}
func (x scripted) Reinvest(m int, s *State, _ *Context) []Purchase {
	if x.reinvest == nil {
		return nil
	}
	return x.reinvest(m, s)
}

func runWith(t *testing.T, c *Config, months int, cash float64, st Strategy) *Result {
	t.Helper()
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: months, OpeningCash: cash, Strategy: st})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// buy returns a purchase of par of template i at the month.
func buy(c *Config, i, month int, par float64) Purchase {
	b := c.Templates[i].Bond(month, configCurve(c), c.Spreads)
	b.Par = par
	return Purchase{Bond: b, Reason: "test"}
}

func checkRollForward(t *testing.T, r *Result) {
	t.Helper()
	for k := 0; k < r.Len(); k++ {
		want := r.TotalAssets(k-1) + r.NetInvestmentIncome[k] + r.RealizedGains[k] + r.LiabilityCashFlow[k]
		if !near(r.TotalAssets(k), want, 1e-11) {
			t.Fatalf("month %d: assets %v, want %v", k+1, r.TotalAssets(k), want)
		}
	}
}

func TestSellHalf(t *testing.T) {
	c := tradingFixtureRaw(t, "investment_expense: 0\ndefaults: {rate: 0, method: haircut, by_rating: {A: 0.0005, BBB: 0.0015}}\ntransaction_costs_bps: 10\n")
	c.Bonds = []Bond{c.Bonds[0]} // B1: 1m par, book 980k, 5% semiannual
	hold := runWith(t, c, 67, 0, nil)
	var before Holding
	r := runWith(t, c, 67, 0, scripted{sales: func(m int, s *State) []Sale {
		if m != 3 {
			return nil
		}
		before = s.Holdings[0]
		return []Sale{{Holding: 0, Fraction: 0.5, Reason: "test"}}
	}})
	costs := 0.001 * 0.5 * before.Par
	proceeds := 0.5*(before.MarketValue+before.AccruedInterest) - costs
	gain := 0.5 * (before.MarketValue - before.BookValue)
	if !near(r.SalesProceeds[2], proceeds, 1e-12) || !near(r.RealizedGains[2], gain, 1e-9) || !near(r.TransactionCosts[2], costs, 1e-12) {
		t.Fatalf("proceeds %v (want %v), gain %v (want %v), costs %v (want %v)", r.SalesProceeds[2], proceeds, r.RealizedGains[2], gain, r.TransactionCosts[2], costs)
	}
	if !near(r.Cash[2], hold.Cash[2]+proceeds, 1e-12) || !near(r.NetInvestmentIncome[2], hold.NetInvestmentIncome[2]-costs, 1e-12) {
		t.Fatalf("cash %v, NII %v after the sale", r.Cash[2], r.NetInvestmentIncome[2])
	}
	if !near(r.Par[2], 0.5*hold.Par[2], 1e-12) || !near(r.BookValue[2], 0.5*hold.BookValue[2], 1e-12) || !near(r.MarketValue[2], 0.5*before.MarketValue, 1e-12) {
		t.Fatalf("end of month: par %v, book %v", r.Par[2], r.BookValue[2])
	}
	// The rest rolls forward as half the bond: half the income, coupons and
	// principal from then on.
	for k := 3; k < 67; k++ {
		if !near(r.NetInvestmentIncome[k], 0.5*hold.NetInvestmentIncome[k], 1e-9) || !near(r.Coupons[k]+r.Principal[k], 0.5*(hold.Coupons[k]+hold.Principal[k]), 1e-12) {
			t.Fatalf("month %d: NII %v, cash flow %v; held: %v, %v", k+1, r.NetInvestmentIncome[k], r.Coupons[k]+r.Principal[k], hold.NetInvestmentIncome[k], hold.Coupons[k]+hold.Principal[k])
		}
	}
	if len(r.Trades) != 1 || r.Trades[0].Kind != KindSell || r.Trades[0].Holding != "B1" || r.Trades[0].Reason != "test" {
		t.Fatalf("trades %+v", r.Trades)
	}
	checkRollForward(t, r)
}

func TestSellAllClosesTheHolding(t *testing.T) {
	c := tradingFixture(t, "")
	r := runWith(t, c, 24, 0, scripted{sales: func(m int, s *State) []Sale {
		if m != 1 {
			return nil
		}
		return []Sale{{Holding: 1, Fraction: 1}}
	}})
	if r.Par[0] != c.Bonds[0].Par+c.Bonds[2].Par+c.Bonds[3].Par || r.Trades[0].Holding != "B2" {
		t.Fatalf("par after selling B2: %v", r.Par[0])
	}
	// B2's first coupon (month 2) never comes.
	if hold := runWith(t, c, 24, 0, nil); !near(r.Coupons[1], hold.Coupons[1]-500000*0.06/2*math.Pow(1-c.monthlyDefault(&c.Bonds[1]), 2), 1e-9) {
		t.Fatalf("month 2 coupons %v, held %v", r.Coupons[1], hold.Coupons[1])
	}
	checkRollForward(t, r)
}

func TestBuyTemplateMaturesAtPar(t *testing.T) {
	c := tradingFixtureRaw(t, "investment_expense: 0\ndefaults: {rate: 0, method: haircut}\n")
	c.Bonds = []Bond{c.Bonds[2]} // B3, matures month 29
	tp := c.Templates[1]         // corp_bbb_5y, semiannual
	r := runWith(t, c, 100, 2e6, scripted{reinvest: func(m int, s *State) []Purchase {
		if m != 4 {
			return nil
		}
		return []Purchase{buy(c, 1, 4, 1e6)}
	}})
	coupon := tp.Bond(4, configCurve(c), c.Spreads).CouponRate // the par yield at purchase
	if r.Purchases[3] != 1e6 || !near(r.Cash[3], r.Cash[2]+r.Coupons[3]+r.Principal[3]-1e6, 1e-12) {
		t.Fatalf("purchase %v, cash %v", r.Purchases[3], r.Cash[3])
	}
	// Coupons every six months from month 10, maturity at 64.
	for k := 4; k < 100; k++ {
		m := k + 1
		want := 0.0
		if m > 4 && m <= 64 && (m-4)%6 == 0 {
			want = 1e6 * coupon / 2
		}
		if m == 5 || m == 17 || m == 29 { // B3's coupons
			want += 250000 * 0.045
		}
		if !near(r.Coupons[k], want, 1e-9) {
			t.Fatalf("month %d: coupons %v, want %v", m, r.Coupons[k], want)
		}
	}
	if !near(r.Principal[63], 1e6, 1e-12) || r.Par[63] != 0 || r.BookValue[63] != 0 {
		t.Fatalf("maturity: principal %v, par %v", r.Principal[63], r.Par[63])
	}
	// Bought at par: book value stays at par, income is the coupon accrual.
	if !near(r.BookValue[30], 1e6, 1e-9) || !near(r.NetInvestmentIncome[30], 1e6*coupon/12, 1e-9) {
		t.Fatalf("book %v, NII %v", r.BookValue[30], r.NetInvestmentIncome[30])
	}
	if len(r.Trades) != 1 || r.Trades[0].Holding != "corp_bbb_5y@4" || r.Trades[0].Price != 100 {
		t.Fatalf("trades %+v", r.Trades)
	}
	checkRollForward(t, r)
}

func TestBuyChargesCostsAndHaircutsFromPurchase(t *testing.T) {
	c := tradingFixture(t, "investment_expense: 0\ntransaction_costs_bps: 25\n")
	// The fixture holds to maturity (strategy none), so no bought_assets
	// resolve the templates' rates: a bond the test buys defaults at the
	// config's, the fixture's defaults.
	c.DefaultRate, c.DefaultsByRating = 0.002, map[string]float64{"A": 0.0005, "BBB": 0.0015}
	c.Bonds = []Bond{c.Bonds[2]}
	r := runWith(t, c, 30, 2e6, scripted{reinvest: func(m int, s *State) []Purchase {
		if m != 6 {
			return nil
		}
		return []Purchase{buy(c, 3, 6, 1e6)} // aaa_2y, annual: first coupon at month 18
	}})
	if !near(r.TransactionCosts[5], 2500, 1e-12) || !near(r.Cash[5], r.Cash[4]+r.Coupons[5]-1e6-2500, 1e-12) {
		t.Fatalf("costs %v, cash %v", r.TransactionCosts[5], r.Cash[5])
	}
	// Haircut defaults count from the purchase: AAA has no by_rating, so the
	// portfolio rate, over the 12 months since month 6.
	q := 1 - math.Pow(1-0.002, 1.0/12)
	coupon := 1e6 * c.Templates[3].Bond(6, configCurve(c), c.Spreads).CouponRate
	if got := r.Coupons[17]; !near(got, coupon*math.Pow(1-q, 12), 1e-9) {
		t.Fatalf("month 18 coupon %v, want %v", got, coupon*math.Pow(1-q, 12))
	}
	checkRollForward(t, r)
}

// roundTrip buys a template at the end of month 7 and sells it in the same
// month, at the same curve, through the executor.
func TestRoundTripLosesOnlyCosts(t *testing.T) {
	for _, bps := range []string{"0", "15"} {
		c := tradingFixture(t, "transaction_costs_bps: "+bps+"\n")
		for i := range c.Templates {
			f := func() []float64 { return make([]float64, 7) }
			r := &Result{Purchases: f(), SalesProceeds: f(), RealizedGains: f(), RecognizedGains: f(), TransactionCosts: f()}
			s := &State{Cash: 3e6}
			e := &executor{c: c, cv: configCurve(c), r: r, s: s, ids: map[string]int{}}
			if err := e.buy(7, 6, buy(c, i, 7, 1e6)); err != nil {
				t.Fatal(err)
			}
			if err := e.sell(7, 6, Sale{Holding: 0, Fraction: 1}); err != nil {
				t.Fatal(err)
			}
			costs := 2 * 1e6 * c.costRate()
			if !near(s.Cash, 3e6-costs, 1e-12) || !near(r.RealizedGains[6], 0, 1e-9) || !near(r.TransactionCosts[6], costs, 1e-12) {
				t.Fatalf("%s, %s bps: cash %v, gain %v, costs %v", c.Templates[i].Name, bps, s.Cash, r.RealizedGains[6], r.TransactionCosts[6])
			}
		}
	}
}

func TestTradeErrors(t *testing.T) {
	c := tradingFixture(t, "")
	for name, tc := range map[string]struct {
		st   Strategy
		want string
	}{
		"empty purchase": {scripted{reinvest: func(int, *State) []Purchase { return []Purchase{{}} }}, "par = 0 must be positive"},
		"no schedule":    {scripted{reinvest: func(int, *State) []Purchase { return []Purchase{{Bond: Bond{ID: "X", Par: 1}}} }}, "no coupon schedule"},
		"short of cash": {scripted{purchases: func(m int, s *State) []Purchase {
			return []Purchase{buy(c, 0, m, s.Cash+1)}
		}}, "month 1: buying corp_a_10y@1"},
		"fraction": {scripted{sales: func(int, *State) []Sale { return []Sale{{Holding: 0, Fraction: 1.5}} }}, "sale fraction = 1.5 is outside [0, 1]"},
		"sold twice": {scripted{sales: func(m int, s *State) []Sale {
			return []Sale{{Holding: 0, Fraction: 1}, {Holding: 0, Fraction: 0.5}}
		}}, "matured or been sold"},
	} {
		_, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 12, OpeningCash: 1000, Strategy: tc.st})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

// halfDeferral recognizes half of each month's realized gain.
type halfDeferral struct{ held float64 }

func (h *halfDeferral) Recognize(_ int, g float64) float64 { h.held += g / 2; return g / 2 }

func TestRealizedGainsHook(t *testing.T) {
	sell := scripted{sales: func(m int, s *State) []Sale {
		if m == 2 {
			return []Sale{{Holding: 1, Fraction: 0.5}}
		}
		return nil
	}}
	c := tradingFixture(t, "")
	c.RealizedGains = GainsHook // a Go hook only: the YAML value is an error
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 6, Strategy: sell, GainsTreatment: &halfDeferral{}})
	if err != nil {
		t.Fatal(err)
	}
	if r.RealizedGains[1] == 0 || !near(r.RecognizedGains[1], r.RealizedGains[1]/2, 1e-12) {
		t.Fatalf("realized %v, recognized %v", r.RealizedGains[1], r.RecognizedGains[1])
	}
	// immediate ignores the treatment.
	c = tradingFixture(t, "")
	r, _ = Project(c, Options{ValuationDate: c.ValuationDate, Months: 6, Strategy: sell, GainsTreatment: &halfDeferral{}})
	if r.RecognizedGains[1] != r.RealizedGains[1] {
		t.Fatalf("immediate: realized %v, recognized %v", r.RealizedGains[1], r.RecognizedGains[1])
	}
}

func TestRealizedGainsHookRejected(t *testing.T) {
	for extra, want := range map[string]string{
		"realized_gains: hook\n":     "realized_gains: hook is not implemented; use immediate (or omit the key)",
		"realized_gains: deferred\n": `realized_gains "deferred" must be immediate`,
	} {
		if _, err := loadTrading(extra); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", extra, err, want)
		}
	}
	if _, err := loadTrading("realized_gains: immediate\n"); err != nil {
		t.Errorf("immediate: %v", err)
	}
}
