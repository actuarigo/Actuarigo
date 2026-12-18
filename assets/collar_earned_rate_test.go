package assets

import (
	"math"
	"strconv"
	"testing"
)

// The collar's earned-rate discount (VM-20 7.H.2–3): the reserve the
// collar takes at discount earned_rate, observation end, is the starting
// assets less the discounted assets at the last month. It equals the
// present value of the liability cash flows only when each month's rate is
// the rate the valued assets grew at: realized gains and losses in the
// numerator, the total assets (cash in them) in the base.

// earnedCollar is a collar at discount earned_rate, observation end.
func earnedCollar() *Collar {
	return &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountEarnedRate},
		EarnedBaseShare: CollarEarnedBaseShareDefault, Observation: ObserveEnd}
}

// collarReserve is the collar's reserve on projection r of config c with
// liabilities liab (one scenario).
func collarReserve(t *testing.T, c *Config, col *Collar, r *Result, liab []float64) float64 {
	t.Helper()
	if err := col.prepare([]*Config{c}, setOpts(c, liab)); err != nil {
		t.Fatal(err)
	}
	_, res, err := col.reserveAt([][]*Result{{r}})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// projectCash projects c over liab with opening cash.
func projectCash(t *testing.T, c *Config, liab []float64, cash float64) *Result {
	t.Helper()
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, OpeningCash: cash, Unscaled: true, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// callAt calls a bond at the end of month m at price p per 1 of par.
func callAt(m int, p float64) CallRule {
	return func(month int, _ Curve, _ *Holding) (bool, float64) { return month == m, p }
}

// TestCollarEarnedRateGains is the reproduction: a run-off portfolio with
// no liabilities (a zero-coupon bond of 1,000 at book, maturing at month
// 24, and cash of 500 earning 2%), the bond called away in month 6 at 98
// ($20 below book) or at 102 ($20 above). With no liabilities the reserve
// is 0; discounted at net investment income alone, the loss read as about
// +$20 of reserve and the gain as about −$20.
func TestCollarEarnedRateGains(t *testing.T) {
	for _, tc := range []struct {
		name  string
		price float64
	}{{"loss", 0.98}, {"gain", 1.02}} {
		t.Run(tc.name, func(t *testing.T) {
			c := solveFixture(t, "Z1,,fixed,1000,1000,1000,0,1,2028-01-31,,,,,,,\n", "", "strategy: none\ncash: {rate: 0.02}\n")
			c.Bonds[0].CallRule = callAt(6, tc.price)
			liab := make([]float64, 12)
			r := projectCash(t, c, liab, 500)
			if g := r.RecognizedGains[5]; math.Abs(g-(tc.price-1)*1000) > 1e-9 {
				t.Fatalf("month 6's realized gain %v, want %v", g, (tc.price-1)*1000)
			}
			a := r.TotalAssets(-1)
			if res := collarReserve(t, c, earnedCollar(), r, liab); math.Abs(res) > 1e-9*a {
				t.Errorf("reserve %v, want 0 (starting assets %v)", res, a)
			}
		})
	}
}

// TestCollarEarnedRateIdleCash: a bond of 1,000 at 6% (semiannual) and
// cash of 500 that earns nothing, no liabilities: the reserve is 0. With
// the earned rate's base the bonds alone, the idle cash was discounted as
// if it earned the bonds' rate.
func TestCollarEarnedRateIdleCash(t *testing.T) {
	c := solveFixture(t, "B1,,fixed,1000,1000,1000,0.06,2,2028-01-31,,,,,,,\n", "", "strategy: none\n")
	liab := make([]float64, 12)
	r := projectCash(t, c, liab, 500)
	if r.CashEarns {
		t.Fatal("cash earns interest; the fixture wants idle cash")
	}
	a := r.TotalAssets(-1)
	if res := collarReserve(t, c, earnedCollar(), r, liab); math.Abs(res) > 1e-9*a {
		t.Errorf("reserve %v, want 0 (starting assets %v)", res, a)
	}
}

// TestCollarEarnedRateClosedForm: a zero-coupon bond B = 1,000 at book
// (it earns nothing), cash C = 500 earning i = 3% (monthly m = (1+i)^(1/12)
// − 1 on the opening balance), one liability payment L = 100 at the end of
// month 3, and the bond called at 105 at the end of month 6 (a gain of 50).
// The month's rate is (cash interest + the gain) / (bond + cash at the
// start of the month), rolled here by hand; the reserve over 9 months,
// observed at the end, is L discounted through months 1 to 3.
func TestCollarEarnedRateClosedForm(t *testing.T) {
	const b0, c0, i, l, price = 1000.0, 500.0, 0.03, 100.0, 1.05
	c := solveFixture(t, "Z1,,fixed,1000,1000,1000,0,1,2028-01-31,,,,,,,\n", "", "strategy: none\ncash: {rate: "+strconv.FormatFloat(i, 'g', -1, 64)+"}\n")
	c.Bonds[0].CallRule = callAt(6, price)
	liab := flowAt(9, map[int]float64{3: -l})
	r := projectCash(t, c, liab, c0)

	m := math.Pow(1+i, 1.0/12) - 1
	bond, cash := b0, c0
	d := make([]float64, 9)
	df := 1.0
	for t := range 9 {
		income := cash * m
		gain := 0.0
		if t == 5 {
			gain = (price - 1) * b0
		}
		df /= 1 + (income+gain)/(bond+cash)
		d[t] = df
		cash += income
		if t == 2 {
			cash -= l
		}
		if t == 5 {
			cash += price * b0
			bond = 0
		}
	}
	if v := r.TotalAssets(8); math.Abs(v-(bond+cash)) > 1e-9 {
		t.Fatalf("assets at month 9 %v, the roll by hand %v", v, bond+cash)
	}
	want := l * d[2]
	if res := collarReserve(t, c, earnedCollar(), r, liab); math.Abs(res-want) > 1e-9 {
		t.Errorf("reserve %.12g, want L discounted through month 3 %.12g", res, want)
	}
}
