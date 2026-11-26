package assets

import (
	"fmt"
	"math"
	"testing"
)

func TestScheduledPrincipalAccrualMarketValue(t *testing.T) {
	d := newPoolDir(t)
	hold := d.holdings("bonds", RecordBondHoldings, "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date\nS1,fixed,1000,1000,1056.25,0.05,2,2028-01-31\n")
	sched := d.holdings("principal", RecordPrincipalSchedule, "asset_id,date,amount\nS1,2026-04-30,500\n")
	c, err := loadCalls(t, d, callAssumptions, dropRates(0, 0), hold, sched)
	if err != nil {
		t.Fatal(err)
	}
	r := projectCalls(t, c, 24)
	// Forward cash sums at zero curve, taken only after t, independently identify
	// remaining contractual coupon and principal cash. They include already accrued
	// coupon amounts that remain unpaid, so subtract the actual ledger accrual once.
	for _, m := range []int{3, 4, 5, 6} {
		dirty := 0.
		for k := m; k < 24; k++ {
			dirty += r.Coupons[k] + r.Principal[k]
		}
		clean := dirty - r.AccruedInterest[m-1]
		t.Logf("month=%d par=%.9f accrued=%.9f reported_clean_MV=%.9f actual_remaining_cash_PV=%.9f expected_clean_MV=%.9f deficit=%.9f", m, r.Par[m-1], r.AccruedInterest[m-1], r.MarketValue[m-1], dirty, clean, clean-r.MarketValue[m-1])
		if math.Abs(r.MarketValue[m-1]-clean) > 1e-8 {
			t.Errorf("month%d scheduled bond dirty valuation loses accrued interest before principal reduction", m)
		}
	}
}

// Coupon and principal cash are typed independently of schedFlows: the first
// coupon earns three months on 1,000 and three on 500, then three coupons on 500.
func TestScheduledAccrualClosedForm(t *testing.T) {
	d := newPoolDir(t)
	hold := d.holdings("bonds", RecordBondHoldings, "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date\nS1,fixed,1000,1000,1056.25,0.05,2,2028-01-31\n")
	sched := d.holdings("principal", RecordPrincipalSchedule, "asset_id,date,amount\nS1,2026-04-30,500\n")
	c, err := loadCalls(t, d, callAssumptions, dropRates(0, 0), hold, sched)
	if err != nil {
		t.Fatal(err)
	}
	r := projectCalls(t, c, 24)
	first := 1000*.05*3/12 + 500*.05*3/12
	later := 500 * .05 / 2
	for _, m := range []int{3, 4, 5, 6} {
		accrued := 1000*.05*3/12 + 500*.05*float64(m-3)/12
		dirty := 500 + first + 3*later
		if m == 6 {
			accrued = 0
			dirty = 500 + 3*later
		}
		want := dirty - accrued
		if math.Abs(r.MarketValue[m-1]-want) > 1e-8 {
			t.Fatalf("month %d got %v want %v", m, r.MarketValue[m-1], want)
		}
	}
}

type scheduledAccrualSale struct{ NoTrades }

func (scheduledAccrualSale) Sales(month int, _ *State, _ *Context) []Sale {
	if month == 4 {
		return []Sale{{Holding: 0, Fraction: 1, Reason: ReasonShortfall}}
	}
	return nil
}

func TestScheduledAccrualShapesAndSale(t *testing.T) {
	for _, shape := range []string{"file", "sink", "floater"} {
		t.Run(shape, func(t *testing.T) {
			d := newPoolDir(t)
			head := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date"
			row := "S1,fixed,1000,1000,1056.25,0.05,2,2028-01-31"
			if shape == "sink" {
				head += ",sink_start_date,sink_amount,sink_frequency"
				row += ",2026-04-30,500,1"
			}
			if shape == "floater" {
				head += ",index,spread"
				row = "S1,float,1000,1000,1056.25,0.05,2,2028-01-31,1y,0.05"
			}
			files := []FileRef{d.holdings("bonds", RecordBondHoldings, head+"\n"+row+"\n")}
			if shape != "sink" {
				files = append(files, d.holdings("principal", RecordPrincipalSchedule, "asset_id,date,amount\nS1,2026-04-30,500\n"))
			}
			c, err := loadCalls(t, d, callAssumptions, dropRates(0, 0), files...)
			if err != nil {
				t.Fatal(err)
			}
			// Isolate the zero-discount invariant, including a floater's known current
			// period coupon and the same forward coupon on the flat zero curve.
			c.Bonds[0].mvSpread = 0
			r := projectCalls(t, c, 24)
			for m := 1; m <= 24; m++ {
				cash := 0.
				for k := m; k < 24; k++ {
					cash += r.Coupons[k] + r.Principal[k]
				}
				if math.Abs(r.MarketValue[m-1]+r.AccruedInterest[m-1]-cash) > 1e-8 {
					t.Fatalf("month %d dirty %v future cash %v", m, r.MarketValue[m-1]+r.AccruedInterest[m-1], cash)
				}
			}
			if shape == "file" {
				sold, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 24, MarketValues: true, Strategy: scheduledAccrualSale{}})
				if err != nil {
					t.Fatal(err)
				}
				want := 500 + (1000*.05*3/12 + 500*.05*3/12) + 3*(500*.05/2)
				if math.Abs(sold.SalesProceeds[3]-want) > 1e-8 {
					t.Fatalf("month4 sale %v want dirty proceeds %v", sold.SalesProceeds[3], want)
				}
			}
		})
	}
}

func TestScheduledAccrualSupplied(t *testing.T) {
	for _, tc := range []struct {
		input                 string
		accrued, first, dirty float64
	}{
		{"", 0, 18.75, 1056.25},
		{"5", 5, 20, 1057.5},
		{"12.5", 12.5, 21.875, 1059.375},
	} {
		t.Run(fmt.Sprintf("accrued_%s", tc.input), func(t *testing.T) {
			d := newPoolDir(t)
			hold := d.holdings("bonds", RecordBondHoldings, fmt.Sprintf("asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,accrued_interest\nS1,fixed,1000,1000,%g,0.05,2,2028-01-31,%s\n", tc.dirty-tc.accrued, tc.input))
			sched := d.holdings("principal", RecordPrincipalSchedule, "asset_id,date,amount\nS1,2026-04-30,500\n")
			c, err := loadCalls(t, d, callAssumptions, dropRates(0, 0), hold, sched)
			if err != nil {
				t.Fatal(err)
			}
			b := &c.Bonds[0]
			h := Holding{Bond: b, Par: b.Par, AccruedInterest: b.AccruedInterest(), ev: newEvents(b)}
			var opening float64
			for _, cf := range h.remainingFlows(0, zeroCurve{}).CF {
				opening += cf
			}
			r := projectCalls(t, c, 24)
			// Half the par sinks after three of six accrual months. The accrual
			// earned after valuation is therefore three quarters of the unpaid
			// portion of the contractual 25, followed by three coupons of 12.5.
			if !near(opening, tc.dirty, 1e-12) || !near(b.MarketSpread(), 0, 1e-12) || !near(r.Coupons[5], tc.first, 1e-12) {
				t.Fatalf("opening flows %g, spread %g, first coupon %g; want %g, 0, %g", opening, b.MarketSpread(), r.Coupons[5], tc.dirty, tc.first)
			}
			cash := tc.dirty
			for m := range r.Coupons {
				cash -= r.Coupons[m] + r.Principal[m]
				if got := r.MarketValue[m] + r.AccruedInterest[m]; !near(got, cash, 1e-12) {
					t.Fatalf("month %d dirty value %g, remaining contractual cash %g", m+1, got, cash)
				}
			}
		})
	}
}

func TestScheduledAccrualSuppliedCall(t *testing.T) {
	d := newPoolDir(t)
	hold := d.holdings("bonds", RecordBondHoldings, "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,accrued_interest,call_date,call_price\nS1,fixed,1000,1000,1046.875,0.05,2,2028-01-31,12.5,2026-07-31,1\n")
	sched := d.holdings("principal", RecordPrincipalSchedule, "asset_id,date,amount\nS1,2026-04-30,500\n")
	c, err := loadCalls(t, d, callAssumptions, dropRates(0, 0), hold, sched)
	if err != nil {
		t.Fatal(err)
	}
	r := projectCalls(t, c, 24)
	if got := r.CalledPrincipal[5]; got != 500 || !near(r.Coupons[5], 21.875, 1e-12) || r.Par[5] != 0 {
		t.Fatalf("first call: principal %g, coupon %g, remaining par %g", got, r.Coupons[5], r.Par[5])
	}
}
