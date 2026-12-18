package assets

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/scenarios"
)

// curveOf is a one-scenario curve with rates at tenors (in months), level
// over the projection, read as the engine reads a scenario file (linear in
// the term between tenors, flat outside).
func curveOf(tenors []int, rates []float64) scenarioCurve {
	r := scenarios.InterestRates{Scenarios: []scenarios.Scenario{{Number: 1, Rates: [][]float64{rates}}}}
	for _, m := range tenors {
		r.Tenors = append(r.Tenors, scenarios.Tenor{Label: "t", Months: m})
	}
	return mustCurve(newScenarioCurve(r, 1))
}

// reviewCurve is the ALM review's curve: 3m 3.0%, 1y 3.3%, 5y 4.0%, 10y
// 4.5%, 30y 5.0%.
func reviewCurve() scenarioCurve {
	return curveOf([]int{3, 12, 60, 120, 360}, []float64{0.030, 0.033, 0.040, 0.045, 0.050})
}

// floater5y is a 5-year quarterly floater on the 3m index at a 1.00%
// spread, bought at the end of month.
func floater5y(month int, cv Curve) Bond {
	s := 0.01
	tp := Template{Name: "f", TermYears: 5, TermMonths: 60, Frequency: 4, Rating: "A", Spread: &s, Floating: true, Index: "3m", IndexMonths: 3,
		val: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)}
	b := tp.Bond(month, cv, nil)
	b.Par, b.BookValue, b.MarketValue = 1e6, 1e6, 1e6
	b.purchased = month
	if err := b.calibrateAt(month, cv); err != nil {
		panic(err)
	}
	return b
}

func TestForward(t *testing.T) {
	cv := reviewCurve()
	if forward(cv, 0, 0, 3) != 0.03 {
		t.Fatal("a forward starting now is the spot rate")
	}
	// Investing for 12 months = 3 months, then the 3m forward for 9 more.
	f := forward(cv, 0, 3, 9)
	if got := math.Pow(1.03, 0.25) * math.Pow(1+f, 0.75); !near(got, 1.033, 1e-14) {
		t.Fatalf("1y by forwards %v, want 1.033", got)
	}
	// On a flat curve every forward is the rate.
	if f := forward(flatCurve{0.04, nil}, 5, 17, 3); !near(f, 0.04, 1e-14) {
		t.Fatalf("flat forward %v", f)
	}
}

func TestFloaterMarginAtForwards(t *testing.T) {
	// The review's figure: on its curve a 5y quarterly floater at a 1.00%
	// spread has a margin of 0.9092% (the engine's conventions: annual
	// effective spot rates and spread, the index used as a nominal
	// quarterly coupon rate).
	b := floater5y(0, reviewCurve())
	if math.Abs(b.Spread-0.009092) > 0.0002 {
		t.Fatalf("margin %v, want 0.9092%% within 0.02%%", b.Spread)
	}
	if !near(b.Spread, 0.00909223, 1e-6) {
		t.Fatalf("margin %v, want 0.00909223", b.Spread)
	}
	if !near(b.CouponRate, 0.03+b.Spread, 1e-15) {
		t.Fatalf("first coupon %v, want the index today + the margin", b.CouponRate)
	}
	// On a flat curve the forwards are the index, and the margin is the
	// fixed par yield less the index. The margin is not the spread itself:
	// coupons are nominal quarterly rates and the spread annual effective,
	// so on a flat 4% curve a 1.00% spread is a margin of
	// 4 × (1.05^(1/4) − 1) − 4% = 0.9089%.
	flat := flatCurve{0.04, nil}
	b = floater5y(0, flat)
	if want := 4*(math.Pow(1.05, 0.25)-1) - 0.04; math.Abs(b.Spread-want) > 1e-8 {
		t.Fatalf("flat curve margin %v, want %v", b.Spread, want)
	}
}

func TestPurchasedFloaterIsWorthPar(t *testing.T) {
	cv := reviewCurve()
	for _, month := range []int{0, 7} {
		b := floater5y(month, cv)
		if got := b.dirtyValue(month, b.marketSpread(month), b.Par, cv); math.Abs(got-1e6) > 1e-6*1e6 {
			t.Fatalf("month %d: market value at purchase %v, want par", month, got)
		}
	}
}

func TestInforceFloaterReproducesItsMarketValue(t *testing.T) {
	c := load(t)
	cv := configCurve(c)
	for i := range c.Bonds {
		b := &c.Bonds[i]
		if !b.Floating {
			continue
		}
		if got := b.dirtyValue(0, b.MarketSpread(), b.Par, cv) - b.AccruedInterest(); !near(got, b.MarketValue, 1e-9) {
			t.Fatalf("%s: model market value %v, input %v", b.ID, got, b.MarketValue)
		}
		return
	}
	t.Fatal("no floater in the fixture")
}

// floaterAnalytics measures a 5y quarterly floater bought at month 0, at
// the end of month.
func floaterAnalytics(month int) Analytics {
	cv := reviewCurve()
	b := floater5y(0, cv)
	h := Holding{Bond: &b, Par: b.Par}
	return Analyze(month, cv, cv.Tenors(), DefaultBump, h.stream(month, cv))
}

func TestFloaterDuration(t *testing.T) {
	// Freshly reset, the rate-reset part of the duration is the time to the
	// next reset, a quarter (/(1 + r): a modified duration), all at the 3m
	// key rate. The total is less: the index (an annual effective rate) is
	// paid as a nominal quarterly coupon rate and the spread is added to
	// annual effective discount rates, so a rise in rates raises the later
	// coupons by a little more than it raises their discount, a negative
	// duration of about 0.16 at the 5y key rate on this curve. 0.0902 is
	// the same bond priced independently (by hand: coupons at the bumped
	// curve's forwards + the margin, at the bumped curve + 1%).
	a := floaterAnalytics(0)
	if math.Abs(a.KRD[0]-0.25) > 0.02 {
		t.Fatalf("fresh floater 3m KRD %v, want 0.25 within 0.02 (KRDs %v)", a.KRD[0], a.KRD)
	}
	if math.Abs(a.Duration-0.0902352) > 1e-6 {
		t.Fatalf("fresh floater duration %v, want 0.0902352", a.Duration)
	}
	sum := 0.0
	for _, k := range a.KRD {
		sum += k
	}
	if !near(sum, a.Duration, 1e-4) {
		t.Fatalf("KRDs %v add to %v, duration %v", a.KRD, sum, a.Duration)
	}
	// A month before the reset the rate-reset part is a month; once it
	// resets (month 3), a quarter again.
	if k := floaterAnalytics(2).KRD[0]; math.Abs(k-1.0/12) > 0.01 {
		t.Fatalf("a month before the reset: 3m KRD %v, want about 1/12", k)
	}
	if k := floaterAnalytics(3).KRD[0]; math.Abs(k-0.25) > 0.02 {
		t.Fatalf("after the next reset: 3m KRD %v, want 0.25 within 0.02", k)
	}
	// Without rebuilding the flows on each bump (the coupons held at
	// today's index), the floater had a fixed bond's duration.
	cv := reviewCurve()
	b := floater5y(0, cv)
	h := Holding{Bond: &b, Par: b.Par}
	if static := Analyze(0, cv, cv.Tenors(), DefaultBump, Static(h.remainingFlows(0, cv))); static.Duration < 4 {
		t.Fatalf("static flows: duration %v", static.Duration)
	}
}

func TestFixedBondAnalyticsUnchangedByStreams(t *testing.T) {
	// A fixed bond's flows do not depend on the curve: discounting them on
	// each bump, as before streams, gives the same bits.
	c := load(t)
	cv := configCurve(c)
	tenors := curveTenors(cv)
	for i := range c.Bonds {
		b := &c.Bonds[i]
		if b.Floating {
			continue
		}
		h := Holding{Bond: b, Par: b.Par}
		fl := []Flows{h.remainingFlows(0, cv)}
		a := Analyze(0, cv, tenors, DefaultBump, h.stream(0, cv))
		none := func(int) float64 { return 0 }
		up := pv(0, cv, func(int) float64 { return DefaultBump }, fl)
		down := pv(0, cv, func(int) float64 { return -DefaultBump }, fl)
		if a.PV != pv(0, cv, none, fl) || a.DollarDuration != (down-up)/(2*DefaultBump) {
			t.Fatalf("%s: analytics moved", b.ID)
		}
		for k := range tenors {
			up := pv(0, cv, func(term int) float64 { return DefaultBump * krdWeight(tenors, k, term) }, fl)
			down := pv(0, cv, func(term int) float64 { return -DefaultBump * krdWeight(tenors, k, term) }, fl)
			if a.DollarKRD[k] != (down-up)/(2*DefaultBump) {
				t.Fatalf("%s: KRD %d moved", b.ID, k)
			}
		}
	}
}

func TestHaircutOnlyWithoutSales(t *testing.T) {
	mix := strings.Replace(mixYAML, "%s", "0.02", 1)
	for _, tc := range []struct {
		extra string
		bad   bool
	}{
		{"cash: {rate: 0.02}\nstrategy: {kind: invest_new_money, weights: {corp_a_10y: 1}, shortfall: sell_pro_rata}\n", true},
		{"cash: {rate: 0.02}\n" + mix, true},
		{"strategy: {kind: none}\n", false},
		{"cash: {rate: 0.02}\nstrategy: {kind: invest_new_money, weights: {corp_a_10y: 1}, shortfall: borrow}\n", false},
	} {
		body := strings.Replace(tc.extra, "strategy:", "defaults: {rate: 0.002, method: haircut}\nstrategy:", 1)
		_, err := loadTradingRaw(body)
		if got := err != nil && strings.Contains(err.Error(), "haircut keeps every bond") && strings.Contains(err.Error(), "par_decrement"); got != tc.bad {
			t.Errorf("%q: error %v", tc.extra, err)
		}
		if !tc.bad && err != nil {
			t.Errorf("%q: %v", tc.extra, err)
		}
	}
}

func TestDefaultMethodsHeldToMaturity(t *testing.T) {
	// The review's 10y 5% semiannual bond at 2% defaults, held to maturity:
	// the same total cash, 1,267,519, under both methods.
	for _, method := range []string{DefaultHaircut, DefaultParDecrement} {
		c := load(t, "investment_expense: 0\ndefaults: {rate: 0.02}\n")
		c.DefaultMethod = method
		b := c.Bonds[0]
		b.Par, b.BookValue, b.MarketValue, b.CouponRate, b.Floating = 1e6, 1e6, 1e6, 0.05, false
		b.Maturity = date("2036-01-31")
		if err := b.calibrate(c.ValuationDate, configCurve(c)); err != nil {
			t.Fatal(err)
		}
		c.Bonds = []Bond{b}
		r := project(t, c, nil)
		if got := sum(r.Coupons) + sum(r.Principal); math.Abs(got-1267519.47) > 0.01 {
			t.Fatalf("%s: total cash %v, want 1,267,519.47", method, got)
		}
	}
}

func TestForwardRefusesInvalidSpotRate(t *testing.T) {
	for _, bad := range []float64{-1.1, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		for _, tc := range []struct {
			start int
			spots []float64
		}{
			{0, []float64{bad, .04}},
			{12, []float64{bad, .04}},
			{12, []float64{.04, bad}},
		} {
			cv := curveOf([]int{12, 24}, tc.spots)
			if f := forward(cv, 0, tc.start, 12); !math.IsNaN(f) {
				t.Errorf("forward starting at %d on spots %v: got %g, want a refused rate", tc.start, tc.spots, f)
			}
		}
	}
}

func TestProjectionRefusesInvalidFloaterForward(t *testing.T) {
	d := newPoolDir(t)
	hold := d.holdings("bonds", RecordBondHoldings, "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread\nS1,float,1000,1000,1000,0.05,2,2028-01-31,1y,0.01\n")
	rates := dropRates(1, -1.10)
	c, err := loadCalls(t, d, callAssumptions, rates, hold)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Project(c, Options{ValuationDate: poolVal, Months: 24, Strategy: NoTrades{}, MarketValues: true}); err == nil || !strings.Contains(err.Error(), "asset S1, month 1: cannot value") {
		t.Fatalf("expected invalid forward on month 1's curve to be refused, got %v", err)
	}
}
