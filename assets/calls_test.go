package assets

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// dropRates is one scenario of flat curves: 5% to month drop − 1, then low
// from month drop on (drop < 0: 5% throughout).
func dropRates(drop int, low float64) *scenarios.InterestRates {
	rows := [][]float64{{0.05}}
	if drop >= 0 {
		rows = make([][]float64, drop+1)
		for m := range rows {
			rows[m] = []float64{0.05}
		}
		rows[drop] = []float64{low}
	}
	return &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "1y", Months: 12}}, Scenarios: []scenarios.Scenario{{Number: 1, Rates: rows}}}
}

// semiValue is a 5% semi-annual bond's value per 1000 par with n coupons
// left, on a flat annual effective curve y: 25 Σ v^k + 1000 v^n, v the
// half-year discount (1 + y)^(−1/2).
func semiValue(n int, y float64) float64 {
	v := math.Pow(1+y, -0.5)
	pv := 0.0
	for k := 1; k <= n; k++ {
		pv += 25 * math.Pow(v, float64(k))
	}
	return pv + 1000*math.Pow(v, float64(n))
}

const (
	callAssumptions = "investment_expense: 0\ndefaults: {method: par_decrement, rate: 0}\n"
	callHead        = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,call_date,call_price\n"
)

// callBond is the benchmark bond's row: 10 years, 5% semi-annual, par
// 1000, book value par, market value its value on a flat 5% curve (so its
// calibrated spread is 0), callable at 1.00 from callDate.
func callBond(id, callDate, price string) string {
	return fmt.Sprintf("%s,fixed,1000,1000,%.17g,0.05,2,2036-01-31,%s,%s\n", id, semiValue(20, 0.05), callDate, price)
}

// loadCalls loads a one-portfolio pool of the given holdings files on
// rates, with the assumptions body.
func loadCalls(t *testing.T, d *poolDir, assumptions string, rates *scenarios.InterestRates, files ...FileRef) (*Config, error) {
	t.Helper()
	p := oldSpec(oldPortfolio{Name: "callable", Assumptions: d.write("a.yaml", assumptions), Holdings: files})
	return LoadPool(d.spec(p), LoadOptions{InterestRates: rates})
}

func projectCalls(t *testing.T, c *Config, months int) *Result {
	t.Helper()
	r, err := Project(c, Options{ValuationDate: poolVal, Months: months, Strategy: NoTrades{}, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The benchmark (closed form): the curve drops from 5% to 3% at month 30;
// the bond is first callable at month 36, its 6th coupon month. It is not
// called before; at month 36 its clean value is the 7-year 5% bond at 3%,
// above 1.01 × par, so it is called at par: principal 1000, gain 0 (book
// value par), nothing after. On the base 5% curve its value stays about
// par, below 1.01 × par, and it runs to maturity.
func TestParCallBenchmark(t *testing.T) {
	d := newPoolDir(t)
	holdings := d.holdings("bonds", RecordBondHoldings, callHead+callBond("C1", "2029-01-31", "1.00"))
	c, err := loadCalls(t, d, callAssumptions, dropRates(30, 0.03), holdings)
	if err != nil {
		t.Fatal(err)
	}
	b := &c.Bonds[0]
	if math.Abs(b.mvSpread) > 1e-10 || math.Abs(b.bookYield-0.05/12) > 1e-12 || b.call.threshold != DefaultCallThreshold {
		t.Fatalf("spread %v, book yield %v, threshold %v", b.mvSpread, b.bookYield, b.call.threshold)
	}
	cv, err := c.curve()
	if err != nil {
		t.Fatal(err)
	}
	want := semiValue(14, 0.03)
	if v := b.value(36, b.mvSpread, 1000, cv); math.Abs(v-want) > 1e-9*want || !(want > 1010) {
		t.Fatalf("clean value at month 36 %v, closed form %v", v, want)
	}
	r := projectCalls(t, c, 120)
	for k := range 35 {
		if r.Par[k] != 1000 || r.Principal[k] != 0 || r.CalledPrincipal[k] != 0 {
			t.Fatalf("month %d: par %v, principal %v before the first call date", k+1, r.Par[k], r.Principal[k])
		}
	}
	k := 35
	if r.Par[k] != 0 || r.BookValue[k] != 0 || !near(r.Principal[k], 1000, 1e-12) || r.CalledPrincipal[k] != r.Principal[k] ||
		math.Abs(r.RealizedGains[k]) > 1e-9 || r.CallGains[k] != r.RealizedGains[k] || !near(r.Coupons[k], 25, 1e-12) {
		t.Fatalf("month 36: par %v, principal %v, called %v, gain %v, coupons %v", r.Par[k], r.Principal[k], r.CalledPrincipal[k], r.RealizedGains[k], r.Coupons[k])
	}
	for k := 36; k < 120; k++ {
		if r.Par[k] != 0 || r.Coupons[k] != 0 || r.Principal[k] != 0 {
			t.Fatalf("month %d after the call: par %v, coupons %v, principal %v", k+1, r.Par[k], r.Coupons[k], r.Principal[k])
		}
	}

	// The base curve: never called, par at maturity.
	base, err := loadCalls(t, newPoolDir(t), callAssumptions, dropRates(-1, 0), holdings)
	if err != nil {
		t.Fatal(err)
	}
	if v := base.Bonds[0].value(36, 0, 1000, flatCurve{r: 0.05}); !(v > 1000 && v < 1010) {
		t.Fatalf("base value at month 36 %v: not about par", v)
	}
	rb := projectCalls(t, base, 120)
	for k := range 119 {
		if rb.Par[k] != 1000 || rb.CalledPrincipal[k] != 0 {
			t.Fatalf("base month %d: par %v, called %v", k+1, rb.Par[k], rb.CalledPrincipal[k])
		}
	}
	if !near(rb.Principal[119], 1000, 1e-12) || rb.CalledPrincipal[119] != 0 {
		t.Fatalf("base maturity: principal %v, called %v", rb.Principal[119], rb.CalledPrincipal[119])
	}
}

// The trigger is strict: a value exactly the call price × par × (1 +
// threshold) is not a call. In the projection, a threshold just above the
// month-36 value's keeps the bond; just below calls it.
func TestParCallThresholdBoundary(t *testing.T) {
	if callPays(125, 1, 100, 0.25) || !callPays(math.Nextafter(125, 200), 1, 100, 0.25) {
		t.Fatal("the trigger is not a strict >")
	}
	v := semiValue(14, 0.03)
	for _, tc := range []struct {
		threshold float64
		called    bool
	}{{v/1000 - 1 + 1e-9, false}, {v/1000 - 1 - 1e-9, true}} {
		d := newPoolDir(t)
		body := fmt.Sprintf("%scalls: {threshold: %.17g}\n", callAssumptions, tc.threshold)
		c, err := loadCalls(t, d, body, dropRates(30, 0.03), d.holdings("bonds", RecordBondHoldings, callHead+callBond("C1", "2029-01-31", "1")))
		if err != nil {
			t.Fatal(err)
		}
		r := projectCalls(t, c, 40)
		if got := r.CalledPrincipal[35] > 0; got != tc.called || c.Bonds[0].call.threshold != tc.threshold {
			t.Fatalf("threshold %v: called %v, want %v", tc.threshold, got, tc.called)
		}
	}
}

// A drop between two coupon dates calls at the next coupon month, not
// before: first callable at month 12, the curve drops at month 26, the
// call is at month 30.
func TestParCallOnlyOnCouponMonths(t *testing.T) {
	d := newPoolDir(t)
	c, err := loadCalls(t, d, callAssumptions, dropRates(26, 0.03), d.holdings("bonds", RecordBondHoldings, callHead+callBond("C1", "2027-01-31", "1")))
	if err != nil {
		t.Fatal(err)
	}
	r := projectCalls(t, c, 40)
	for k := range 29 {
		if r.Par[k] != 1000 {
			t.Fatalf("month %d: par %v, called before the coupon month", k+1, r.Par[k])
		}
	}
	if r.Par[29] != 0 || !near(r.CalledPrincipal[29], 1000, 1e-12) {
		t.Fatalf("month 30: par %v, called %v", r.Par[29], r.CalledPrincipal[29])
	}
}

// Step-down prices from a call schedule file: the price in effect is the
// latest row on or before the month; the call is tested on coupon months
// from the first row's date, never at maturity. A premium call pays par ×
// price and realizes the premium over book value.
func TestParCallSchedule(t *testing.T) {
	d := newPoolDir(t)
	holdings := d.holdings("bonds", RecordBondHoldings, callHead+callBond("C1", "", ""))
	sched := d.holdings("calls", RecordBondCallSchedule, "asset_id,call_date,call_price\nC1,2032-01-31,1.00\nC1,2028-01-31,1.03\nC1,2030-02-15,1.02\n")
	c, err := loadCalls(t, d, callAssumptions, dropRates(30, 0.03), holdings, sched)
	if err != nil {
		t.Fatal(err)
	}
	b := &c.Bonds[0]
	price := map[int]float64{}
	for i, m := range b.couponMonths {
		price[m] = b.callPrices[i]
	}
	// 2028-01-31 is month 24, 2030-02-15 month 49 (after the coupon month
	// 48), 2032-01-31 month 72.
	for m, want := range map[int]float64{18: 0, 24: 1.03, 30: 1.03, 48: 1.03, 54: 1.02, 66: 1.02, 72: 1, 114: 1, 120: 0} {
		if price[m] != want {
			t.Errorf("month %d: price %v, want %v", m, price[m], want)
		}
	}
	if c.Pool.Portfolios[0].Files[1].Record != RecordBondCallSchedule || c.Pool.Portfolios[0].Files[1].Stats.Accepted != 3 {
		t.Fatalf("files %+v", c.Pool.Portfolios[0].Files)
	}
	// At month 30, the drop's coupon month, the clean value (about 1.13 ×
	// par) beats 1.03 × 1.01: called at 103.
	r := projectCalls(t, c, 40)
	if r.Par[28] != 1000 || r.Par[29] != 0 || !near(r.CalledPrincipal[29], 1030, 1e-12) || !near(r.CallGains[29], 30, 1e-9) || r.RealizedGains[29] != r.CallGains[29] {
		t.Fatalf("month 30: par %v, called %v, gain %v", r.Par[29], r.CalledPrincipal[29], r.CallGains[29])
	}
}

// make_whole_spread loads, with one note per portfolio, and the projection
// equals the same bond's without it.
func TestMakeWholeLoadsAndIsIgnored(t *testing.T) {
	head := strings.TrimSuffix(callHead, "\n") + ",make_whole_spread\n"
	row := strings.TrimSuffix(callBond("C1", "2029-01-31", "1"), "\n")
	run := func(body string) (*Config, *Result) {
		d := newPoolDir(t)
		c, err := loadCalls(t, d, callAssumptions, dropRates(30, 0.03), d.holdings("bonds", RecordBondHoldings, body))
		if err != nil {
			t.Fatal(err)
		}
		return c, projectCalls(t, c, 120)
	}
	cw, with := run(head + row + ",0.0025\n" + strings.Replace(row, "C1", "C2", 1) + ",0.003\n")
	co, without := run(head + row + ",\n" + strings.Replace(row, "C1", "C2", 1) + ",\n")
	note := "portfolio callable: 2 bonds give make_whole_spread; make-whole calls are not modeled (priced so that the issuer rarely gains by calling), so these bonds are projected without them"
	if n := strings.Count(strings.Join(cw.Warnings, "\n"), "make_whole_spread"); n != 1 || !strings.Contains(strings.Join(cw.Warnings, "\n"), note) {
		t.Fatalf("warnings %q", cw.Warnings)
	}
	if strings.Contains(strings.Join(co.Warnings, "\n"), "make_whole") {
		t.Fatalf("a note without make_whole_spread: %q", co.Warnings)
	}
	for k := range with.Par {
		if with.Par[k] != without.Par[k] || with.Principal[k] != without.Principal[k] || with.MarketValue[k] != without.MarketValue[k] || with.CallGains[k] != without.CallGains[k] {
			t.Fatalf("month %d moved with make_whole_spread", k+1)
		}
	}
}

// The call fields' errors.
func TestParCallErrors(t *testing.T) {
	bad := func(t *testing.T, want string, files func(d *poolDir) []FileRef) {
		t.Helper()
		d := newPoolDir(t)
		_, err := loadCalls(t, d, callAssumptions, dropRates(-1, 0), files(d)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("error %v, want %q", err, want)
		}
	}
	bonds := func(rows ...string) func(d *poolDir) []FileRef {
		return func(d *poolDir) []FileRef {
			return []FileRef{d.holdings("bonds", RecordBondHoldings, callHead+strings.Join(rows, ""))}
		}
	}
	withSched := func(row, sched string) func(d *poolDir) []FileRef {
		return func(d *poolDir) []FileRef {
			return []FileRef{d.holdings("bonds", RecordBondHoldings, callHead+row), d.holdings("calls", RecordBondCallSchedule, "asset_id,call_date,call_price\n"+sched)}
		}
	}
	t.Run("price without date", func(t *testing.T) {
		bad(t, "call_price is set without call_date", bonds(callBond("C1", "", "1.02")))
	})
	t.Run("date on maturity", func(t *testing.T) {
		bad(t, "call_date 2036-01-31 must be before maturity_date 2036-01-31", bonds(callBond("C1", "2036-01-31", "1")))
	})
	t.Run("date without price", func(t *testing.T) {
		bad(t, "gives call_date without call_price", bonds(callBond("C1", "2029-01-31", "")))
	})
	t.Run("price over 2", func(t *testing.T) {
		bad(t, "call_price = 2.5 must be above 0 and at most 2: a price per 1 of par", bonds(callBond("C1", "2029-01-31", "2.5")))
	})
	t.Run("row price and schedule", func(t *testing.T) {
		bad(t, "gives call_price and has rows in the call schedule", withSched(callBond("C1", "2029-01-31", "1"), "C1,2029-01-31,1.01\n"))
	})
	t.Run("call_date not the first row", func(t *testing.T) {
		bad(t, "call_date 2029-01-31 is not its first call schedule row's date, 2028-01-31", withSched(callBond("C1", "2029-01-31", ""), "C1,2028-01-31,1.01\n"))
	})
	t.Run("duplicate row", func(t *testing.T) {
		bad(t, "call_date 2028-01-31 is given twice", withSched(callBond("C1", "", ""), "C1,2028-01-31,1.01\nC1,2028-01-31,1.02\n"))
	})
	t.Run("row after maturity", func(t *testing.T) {
		bad(t, "call schedule dates 2036-01-31 (line 3) are on or after its maturity_date", withSched(callBond("C1", "", ""), "C1,2028-01-31,1.01\nC1,2036-01-31,1\n"))
	})
	t.Run("orphan", func(t *testing.T) {
		bad(t, "call schedule rows of X9 are for no bond holding", withSched(callBond("C1", "", ""), "C1,2028-01-31,1.01\nX9,2028-01-31,1\n"))
	})
	t.Run("threshold", func(t *testing.T) {
		d := newPoolDir(t)
		_, err := loadCalls(t, d, callAssumptions+"calls: {threshold: 1}\n", dropRates(-1, 0), bonds(callBond("C1", "2029-01-31", "1"))(d)...)
		if err == nil || !strings.Contains(err.Error(), "calls.threshold = 1 looks wrong: use a decimal") {
			t.Fatalf("error %v", err)
		}
	})
	t.Run("blank threshold", func(t *testing.T) { // DefaultCallThreshold, as with no calls block
		for _, calls := range []string{"", "calls: {}\n", "calls: {threshold: ~}\n"} {
			d := newPoolDir(t)
			c, err := loadCalls(t, d, callAssumptions+calls, dropRates(-1, 0), bonds(callBond("C1", "2029-01-31", "1"))(d)...)
			if err != nil {
				t.Fatalf("%q: %v", calls, err)
			}
			if got := c.Bonds[0].call.threshold; got != DefaultCallThreshold {
				t.Errorf("%q: threshold %v, want %v", calls, got, DefaultCallThreshold)
			}
		}
	})
	t.Run("Go hook and call fields", func(t *testing.T) {
		d := newPoolDir(t)
		c, err := loadCalls(t, d, callAssumptions, dropRates(-1, 0), bonds(callBond("C1", "2029-01-31", "1"))(d)...)
		if err != nil {
			t.Fatal(err)
		}
		c.Bonds[0].CallRule = func(int, Curve, *Holding) (bool, float64) { return false, 1 }
		if _, err := Project(c, Options{ValuationDate: poolVal, Months: 12, Strategy: NoTrades{}}); err == nil || !strings.Contains(err.Error(), "has a Go CallRule and call fields") {
			t.Fatalf("error %v", err)
		}
	})
}

// With reject_rows, an orphan call schedule row is left out and listed on
// its file; a bad callable bond is rejected.
func TestParCallRejectRows(t *testing.T) {
	d := newPoolDir(t)
	p := oldSpec(oldPortfolio{Name: "callable", Assumptions: d.write("a.yaml", callAssumptions), Holdings: []FileRef{
		d.holdings("bonds", RecordBondHoldings, callHead+callBond("C1", "", "")+callBond("C2", "2029-01-31", "")),
		d.holdings("calls", RecordBondCallSchedule, "asset_id,call_date,call_price\nC1,2028-01-31,1.01\nX9,2028-01-31,1\n")}})
	spec := d.spec(p)
	spec.RejectRows = true
	c, err := LoadPool(spec, LoadOptions{InterestRates: dropRates(-1, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Bonds) != 1 || c.Bonds[0].ID != "C1" || len(c.Pool.Rejected) != 1 || !strings.Contains(c.Pool.Rejected[0].Reason, "C2: gives call_date without call_price") {
		t.Fatalf("bonds %d, rejected %+v", len(c.Bonds), c.Pool.Rejected)
	}
	if f := c.Pool.Portfolios[0].Files[1]; len(f.Orphans) != 1 || f.Orphans[0] != "X9" {
		t.Fatalf("orphans %+v", f)
	}
}

// The rolled snapshot writes a callable bond's call fields (AM4a): rolled
// at month 12, it is called at month 36 as in the base run.
func TestParCallRolled(t *testing.T) {
	d := newPoolDir(t)
	rates := dropRates(30, 0.03)
	c, err := loadCalls(t, d, callAssumptions, rates, d.holdings("bonds", RecordBondHoldings, callHead+callBond("C1", "2029-01-31", "1")))
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{ValuationDate: poolVal, Months: 60, Strategy: NoTrades{}, MarketValues: true, SnapshotMonths: []int{12}}
	r, err := Project(c, opts)
	if err != nil {
		t.Fatal(err)
	}
	got := rollTrip(t, r, opts, 12, "callable", c.Pool.Portfolios[0].Assumptions.SourceFile, rates, 1, 1e-10)
	if r.CalledPrincipal[35] == 0 || got.CalledPrincipal[23] != r.CalledPrincipal[35] {
		t.Fatalf("called %v at month 36, rolled %v", r.CalledPrincipal[35], got.CalledPrincipal[23])
	}
}

// A scheduled bond (the step's vector mode) is called by the same rule:
// the bullet written as a schedule calls at month 36 as the bullet does.
func TestParCallScheduledBond(t *testing.T) {
	d := newPoolDir(t)
	c, err := loadCalls(t, d, callAssumptions, dropRates(30, 0.03), d.holdings("bonds", RecordBondHoldings, callHead+callBond("C1", "2029-01-31", "1")))
	if err != nil {
		t.Fatal(err)
	}
	want := projectCalls(t, c, 40)
	b := &c.Bonds[0]
	cv, err := c.curve()
	if err != nil {
		t.Fatal(err)
	}
	b.sch = &schedule{sched: bulletShares(b.MaturityMonth())}
	if err := b.calibrate(poolVal, cv); err != nil {
		t.Fatal(err)
	}
	if e := newEvents(b); e == nil || e.mode != principalVector || e.call == nil {
		t.Fatal("not a vector step with a call")
	}
	got := projectCalls(t, c, 40)
	if got.Par[34] != 1000 || got.Par[35] != 0 || !near(got.CalledPrincipal[35], want.CalledPrincipal[35], 1e-12) || !near(got.Coupons[35], want.Coupons[35], 1e-12) {
		t.Fatalf("month 36: par %v, called %v (bullet %v)", got.Par[35], got.CalledPrincipal[35], want.CalledPrincipal[35])
	}
}

// A callable sinker (AM1a): the sinks repay par on their dates, and the
// call retires what is left. Sinks of 100 a year from month 12; at month
// 36 the third sink is repaid, then the call takes the 700 left at par.
func TestParCallSinker(t *testing.T) {
	d := newPoolDir(t)
	head := strings.TrimSuffix(callHead, "\n") + ",sink_start_date,sink_amount,sink_frequency\n"
	row := strings.TrimSuffix(callBond("C1", "2029-01-31", "1"), "\n") + ",2027-01-31,100,1\n"
	c, err := loadCalls(t, d, callAssumptions, dropRates(30, 0.03), d.holdings("bonds", RecordBondHoldings, head+row))
	if err != nil {
		t.Fatal(err)
	}
	r := projectCalls(t, c, 40)
	if !near(r.Par[34], 800, 1e-12) || r.Par[35] != 0 || !near(r.CalledPrincipal[35], 700, 1e-12) || !near(r.Principal[35], 800, 1e-12) {
		t.Fatalf("month 36: par before %v, after %v, called %v, principal %v", r.Par[34], r.Par[35], r.CalledPrincipal[35], r.Principal[35])
	}
	for k := 36; k < 40; k++ {
		if r.Par[k] != 0 || r.Principal[k] != 0 {
			t.Fatalf("month %d after the call: par %v", k+1, r.Par[k])
		}
	}
}
