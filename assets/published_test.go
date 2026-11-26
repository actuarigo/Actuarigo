package assets

// Reference tests outside the engine's own conventions: textbook figures
// and identities, so that a convention drift in the engine shows here.
//
// Sources:
//   - Price/yield: Fabozzi, Bond Markets, Analysis and Strategies (any
//     edition), the price of a 10-year 6% semiannual bond at an 8% yield:
//     86.4097 per 100. Also Fabozzi, Fixed Income Mathematics, ch. 5.
//   - Floater at forwards and its duration: the ALM review
//     (alm_review_findings.md, 3.1 and 3.2): margin 0.9092% for a 5y
//     quarterly floater at a 1.00% spread on its curve; duration about the
//     time to the next reset (here the 3m key-rate duration; see
//     TestFloaterDuration for the engine's coupon convention).
//   - The par decrement sale identity: an expected-value argument (a sale
//     at a market value that prices in defaults is worth what holding is),
//     e.g. Hull, Options, Futures and Other Derivatives, "Credit risk":
//     the risky discount factor (1 − Q)/(1 + y) a year.

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// flatScenarios is one interest rate scenario flat at r at every tenor.
func flatScenarios(r float64) *scenarios.InterestRates {
	return &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "3m", Months: 3}, {Label: "10y", Months: 120}},
		Scenarios: []scenarios.Scenario{{Number: 1, Rates: [][]float64{{r, r}}}}, LayoutFile: "flat"}
}

// tenYearBond puts c on one 10-year semiannual bullet of par, maturing on
// a month-end ten years after the valuation date, with no expenses.
func tenYearBond(t *testing.T, c *Config, par, coupon float64) *Bond {
	t.Helper()
	b := Bond{ID: "TEN", Par: par, BookValue: par, MarketValue: par, CouponRate: coupon, Frequency: 2, Maturity: date("2036-01-31")}
	c.Bonds = []Bond{b}
	c.InvestmentExpense = 0
	if err := c.Bonds[0].calibrate(c.ValuationDate, configCurve(c)); err != nil {
		t.Fatal(err)
	}
	return &c.Bonds[0]
}

func TestAssetPublishedExamples(t *testing.T) {
	t.Run("price at a bond-equivalent yield", func(t *testing.T) {
		// 8% bond-equivalent (semiannual) = 1.04² − 1 = 8.16% annual
		// effective; on a zero curve the spread is the yield. Coupon dates
		// fall on exact month-ends, so no accrued interest at the
		// valuation date.
		c := load(t)
		c.InterestRates = nil
		b := tenYearBond(t, c, 100, 0.06)
		if b.AccruedInterest() != 0 || len(b.couponMonths) != 20 || b.couponMonths[0] != 6 {
			t.Fatalf("schedule %v, accrued %v", b.couponMonths, b.AccruedInterest())
		}
		if got := b.dirtyValue(0, 1.04*1.04-1, 100, zeroCurve{}); math.Abs(got-86.4097) > 5e-5 {
			t.Fatalf("price %v, want 86.4097", got)
		}
	})

	t.Run("floater margin at forwards", func(t *testing.T) {
		if b := floater5y(0, reviewCurve()); math.Abs(b.Spread-0.009092) > 0.0002 {
			t.Fatalf("margin %v, want 0.9092%%", b.Spread)
		}
	})

	t.Run("floater duration", func(t *testing.T) {
		if a := floaterAnalytics(0); math.Abs(a.KRD[0]-0.25) > 0.02 || a.Duration > 0.25 || a.Duration <= 0 {
			t.Fatalf("duration %v, 3m KRD %v", a.Duration, a.KRD[0])
		}
	})

	t.Run("accrued interest", func(t *testing.T) {
		// 1,000,000 at 6% semiannual, last coupon 2025-09-15, valued
		// 2026-01-31: 138 days on a 30/360 basis of 180 is 22,666.67 (the
		// row's value, used as is); the engine's own rule, whole months,
		// counts 4 of 6: 20,000. Either way the next coupon pays 30,000.
		for accrued, want := range map[string]float64{"22666.67": 22666.67, "": 20000} {
			c := accruedFixture(t, accrued)
			r := project(t, c, nil)
			if c.Bonds[0].AccruedInterest() != want || !near(r.Coupons[1], 30000, 1e-12) {
				t.Fatalf("accrued %q: %v, first coupon %v", accrued, c.Bonds[0].AccruedInterest(), r.Coupons[1])
			}
		}
	})

	t.Run("par to spot bootstrap", func(t *testing.T) {
		// Semiannual par yields 2% at 6 months, 3% at 1 year (Hull,
		// "Determining zero rates", the bootstrap method): D(0.5) = 1/1.01,
		// D(1) = (1 − 0.015 D(0.5)) / 1.015, the 1-year spot 1/D(1) − 1.
		cv := definedCurve([]int{6, 12}, []float64{0.02, 0.03}, scenarios.RateDefinition{Type: scenarios.RatePar, Compounding: scenarios.CompoundSemiannual})
		d1 := 1 / 1.01
		d2 := (1 - 0.015*d1) / 1.015
		if got, want := cv.Rate(0, 12), 1/d2-1; math.Abs(got-want) > 1e-14 {
			t.Fatalf("1y spot %v, want %v", got, want)
		}
		if got := cv.Rate(0, 6); math.Abs(got-(1.01*1.01-1)) > 1e-15 {
			t.Fatalf("6m spot %v", got)
		}
	})

	t.Run("par decrement sale identity", func(t *testing.T) {
		// A flat curve at y and a market spread s pricing in the default
		// rate Q: 1 + y + s = (1 + y) / (1 − Q), so discounting at the
		// curve + s is discounting the expected (surviving) flows at y.
		// Then the expected proceeds of a sale at month 60 plus the cash
		// received before it, at y, are the market value of the holding.
		const y, Q = 0.04, 0.02
		s := (1+y)/(1-Q) - 1 - y
		for _, method := range []string{DefaultParDecrement, DefaultHaircut} {
			c := load(t)
			c.InterestRates, c.Scenario = flatScenarios(y), 1
			c.DefaultRate, c.DefaultMethod = Q, method
			b := tenYearBond(t, c, 1e6, 0.05)
			b.MarketValue = b.dirtyValue(0, s, b.Par, configCurve(c))
			if err := b.calibrateAt(0, configCurve(c)); err != nil {
				t.Fatal(err)
			}
			if math.Abs(b.MarketSpread()-s) > 1e-12 {
				t.Fatalf("market spread %v, want %v", b.MarketSpread(), s)
			}
			r := runWith(t, c, 60, 0, scripted{sales: func(m int, _ *State) []Sale {
				if m != 60 {
					return nil
				}
				return []Sale{{Holding: 0, Fraction: 1, Reason: ReasonShortfall}}
			}})
			got := 0.0
			for k := 0; k < 60; k++ {
				got += (r.Coupons[k] + r.Principal[k] + r.SalesProceeds[k]) * math.Pow(1+y, -float64(k+1)/12)
			}
			want := b.MarketValue + b.AccruedInterest()
			ok := math.Abs(got-want) <= 1e-6*want
			if method == DefaultParDecrement && !ok {
				t.Fatalf("par decrement: sale + cash before %v, holding's value %v", got, want)
			}
			// haircut sells the contractual par: the expected defaults on
			// the rest come back.
			if method == DefaultHaircut && (ok || got < want) {
				t.Fatalf("haircut: sale + cash before %v, holding's value %v: want more", got, want)
			}
		}
	})
}
