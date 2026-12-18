package assets

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"

	"github.com/actuarigo/actuarigo/scenarios"
)

// AM1a: sinking funds (a row's sink fields) and principal schedules (a
// bond_principal_schedule file), solved and projected on the schedule.

const (
	sinkHead    = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,sink_start_date,sink_amount,sink_frequency,sink_basis,original_par\n"
	sinkNoFund  = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date\n"
	schedHead   = "asset_id,date,amount\n"
	sinkAssume  = "investment_expense: 0\ndefaults: {method: haircut, rate: 0}\n"
	flatSixYAML = "name: flat 6%\nfile: {path: flat6.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 1y, column: 1y}\n  - {tenor: 30y, column: 30y}\n"
)

// flatSix is a flat 6% curve (annual effective, as discount reads it).
func flatSix(t *testing.T, d *poolDir) *scenarios.InterestRates {
	t.Helper()
	d.write("flat6.csv", "scenario,time,1y,30y\n1,0,0.06,0.06\n1,600,0.06,0.06\n")
	r, err := scenarios.LoadInterestRates(d.write("flat6.yaml", flatSixYAML))
	if err != nil {
		t.Fatal(err)
	}
	return &r
}

// loadSinks loads one portfolio of bonds (in sinkHead's columns, or head's
// when given) and, when sched is not "", a principal schedule file.
func loadSinks(t *testing.T, d *poolDir, rates *scenarios.InterestRates, head, bonds, sched string, reject bool) (*Config, error) {
	t.Helper()
	if head == "" {
		head = sinkHead
	}
	p := oldPortfolio{Name: "p", Assumptions: d.write("a.yaml", sinkAssume), Holdings: []FileRef{d.holdings("bonds", RecordBondHoldings, head+bonds)}}
	if sched != "" {
		p.Holdings = append(p.Holdings, d.holdings("sched", RecordPrincipalSchedule, schedHead+sched))
	}
	spec := d.spec(oldSpec(p))
	spec.RejectRows = reject
	return LoadPool(spec, LoadOptions{InterestRates: rates})
}

func projectSinks(t *testing.T, c *Config, months int) *Result {
	t.Helper()
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: months, Strategy: NoTrades{}, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The benchmark (closed form): coupon 6% annual, par 1,000,000, five equal
// annual sinks of 200,000 on the coupon dates (the last at maturity), book
// value = market value = par, a flat 6% curve. The monthly-accrual price
// telescopes to par, so the book yield is 0.06/12; the coupons and sinks
// discounted at 6% annual are par, so the market spread is 0.
func TestSinkingFundBenchmark(t *testing.T) {
	d := newPoolDir(t)
	c, err := loadSinks(t, d, flatSix(t, d), "", "S1,fixed,1000000,1000000,1000000,0.06,1,2031-01-31,2027-01-31,200000,1,,\n", "", false)
	if err != nil {
		t.Fatal(err)
	}
	b := &c.Bonds[0]
	if b.sch == nil || b.MaturityMonth() != 60 {
		t.Fatalf("schedule %v, maturity month %d", b.sch, b.MaturityMonth())
	}
	if math.Abs(b.bookYield-0.06/12) > 1e-12 || math.Abs(b.mvSpread) > 1e-10 {
		t.Fatalf("book yield %v (want %v), spread %v", b.bookYield, 0.06/12, b.mvSpread)
	}
	r := projectSinks(t, c, 60)
	par := 1e6
	for k := range 60 {
		const tol = 1e-12 * 1e6
		if math.Abs(r.InterestIncome[k]+r.Amortization[k]-0.06/12*par) > tol {
			t.Fatalf("month %d: income %v, want %v", k+1, r.InterestIncome[k]+r.Amortization[k], 0.06/12*par)
		}
		want := 0.0
		if (k+1)%12 == 0 {
			want = 200000
			par -= 200000
			if math.Abs(r.Coupons[k]-0.06*(par+200000)) > tol {
				t.Fatalf("month %d: coupon %v", k+1, r.Coupons[k])
			}
			if math.Abs(r.BookValue[k]-par) > tol || math.Abs(r.MarketValue[k]-par) > 1e-9*1e6 {
				t.Fatalf("year end %d: book %v, market %v, outstanding par %v", (k+1)/12, r.BookValue[k], r.MarketValue[k], par)
			}
		}
		if math.Abs(r.Principal[k]-want) > tol || math.Abs(r.Par[k]-par) > tol || r.RealizedGains[k] != 0 {
			t.Fatalf("month %d: principal %v (want %v), par %v", k+1, r.Principal[k], want, r.Par[k])
		}
	}
	if r.Par[59] != 0 || r.BookValue[59] != 0 {
		t.Fatalf("not retired: par %v, book %v", r.Par[59], r.BookValue[59])
	}
	// The analytics discount the remaining schedule: at the valuation date
	// the PV at the flat curve is the market value plus accrued (0).
	h := Holding{Bond: b, Par: b.Par, BookValue: b.BookValue, ev: newEvents(b)}
	f := h.remainingFlows(0, configCurve(c))
	if h.MaturityMonth() != 60 || len(f.CF) != 60 || f.CF[11] != 60000+200000 || f.CF[59] != 12000+200000 {
		t.Fatalf("remaining flows %v", f.CF)
	}
}

// A sink given as a share of original_par projects exactly as the same sink
// given as an amount.
func TestSinkBasisOriginalParShare(t *testing.T) {
	d := newPoolDir(t)
	rates := tradingRates(t)
	amount, err := loadSinks(t, d, rates, "", "S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,2026-08-31,200000,1,amount,\n", "", false)
	if err != nil {
		t.Fatal(err)
	}
	share, err := loadSinks(t, d, rates, "", "S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,2026-08-31,0.125,1,original_par_share,1600000\n", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(projectSinks(t, amount, 70), projectSinks(t, share, 70)) {
		t.Fatal("original_par_share and the same amount project differently")
	}
	for _, tc := range []struct{ row, want string }{
		{"S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,2026-08-31,0.125,1,original_par_share,\n", "original_par_share needs original_par"},
		{"S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,2026-08-31,0.125,1,original_par_share,900000\n", "original_par 900000 is less than par"},
		{"S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,2026-08-31,200000,1,,1600000\n", "original_par is for sink_basis original_par_share"},
		{"S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,2026-08-31,200000,1,shares,\n", "sink_basis"},
		{"S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,2026-08-31,200000,,,\n", "sink_frequency blank"},
		{"S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,2026-08-31,200000,3,,\n", "sink_frequency \"3\" must be 1, 2, 4 or 12"},
		{"S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,2032-08-31,200000,1,,\n", "sink_start_date 2032-08-31 is after maturity_date"},
		{"S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,2026-08-31,0,1,,\n", "sink_amount"},
		{"S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,,,,amount,\n", "sink_basis and original_par are for a sinking fund"},
	} {
		if _, err := loadSinks(t, d, rates, "", tc.row, "", false); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", strings.TrimSpace(tc.row), err, tc.want)
		}
	}
}

// Sinks beyond par: capped, the schedule ends early with the load report's
// line, and the coupons stop at the final principal month. Sinks on or
// before the valuation date are past.
func TestSinkCap(t *testing.T) {
	d := newPoolDir(t)
	rates := tradingRates(t)
	// 400,000 a year from 2025-01-31 (past) to 2030-01-31 on 1,000,000:
	// 2027 and 2028 take 400,000 each, 2029 the 200,000 left; 2030 is beyond.
	c, err := loadSinks(t, d, rates, "", "S1,fixed,1000000,1000000,1000000,0.05,1,2031-01-31,2025-01-31,400000,1,,\n", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(c.Warnings, "\n"), "asset S1: sinks repay par before the last sink date; the schedule ends on 2029-01-31") {
		t.Fatalf("warnings %q", c.Warnings)
	}
	r := projectSinks(t, c, 60)
	for k, want := range map[int]float64{11: 400000, 23: 400000, 35: 200000} {
		if !near(r.Principal[k], want, 1e-12) {
			t.Fatalf("month %d: principal %v, want %v", k+1, r.Principal[k], want)
		}
	}
	if !near(r.Par[34], 200000, 1e-15) || r.Coupons[35] == 0 || r.Par[35] != 0 || r.BookValue[35] != 0 {
		t.Fatalf("final principal month: par %v → %v, coupon %v", r.Par[34], r.Par[35], r.Coupons[35])
	}
	for k := 36; k < 60; k++ {
		if r.Coupons[k] != 0 || r.Principal[k] != 0 || r.Par[k] != 0 {
			t.Fatalf("month %d after the schedule ended: coupon %v, principal %v", k+1, r.Coupons[k], r.Principal[k])
		}
	}
	h := Holding{Bond: &c.Bonds[0], ev: newEvents(&c.Bonds[0])}
	if h.MaturityMonth() != 36 {
		t.Fatalf("the holding's final principal month %d, want 36", h.MaturityMonth())
	}
	// The last sink capped, with no sink after it, is noted too.
	c, err = loadSinks(t, d, rates, "", "S1,fixed,1000000,1000000,1000000,0.05,1,2031-01-31,2027-01-31,300000,1,,\n", "", false)
	if err != nil || !strings.Contains(strings.Join(c.Warnings, "\n"), "asset S1: the sinks add up to more than par; the last sink, on 2030-01-31, repays what is left") {
		t.Fatalf("capped last sink: %v, warnings %q", err, c.Warnings)
	}
	// Every sink past: a bullet.
	c, err = loadSinks(t, d, rates, "", "S1,fixed,1000000,1000000,1000000,0.05,4,2026-03-31,2025-01-31,100000,4,,\n", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if c.Bonds[0].sch != nil {
		t.Fatal("a sinking fund that is all past has a schedule")
	}
}

// An irregular schedule file projects as the same schedule given as a Go
// PrincipalSchedule; its errors are row errors naming the asset.
func TestPrincipalScheduleFile(t *testing.T) {
	d := newPoolDir(t)
	rates := tradingRates(t)
	const bond = "S1,fixed,1000000,980000,990000,0.06,2,2031-01-31\nS2,fixed,500000,500000,500000,0.05,2,2030-01-31\n"
	const rows = "S1,2028-10-31,150000\nS1,2026-07-31,100000\nS1,2027-03-15,250000\n"
	file, err := loadSinks(t, d, rates, sinkNoFund, bond, rows, false)
	if err != nil {
		t.Fatal(err)
	}
	hook, err := loadSinks(t, d, rates, sinkNoFund, bond, "", false)
	if err != nil {
		t.Fatal(err)
	}
	m := func(date string) int { return monthOf(poolVal, mustDate(t, date)) }
	shares := map[int]float64{m("2026-07-31"): 100000.0 / 1e6, m("2027-03-15"): 250000.0 / 900000, m("2028-10-31"): 150000.0 / 650000}
	hook.Bonds[0].PrincipalSchedule = func(month int) float64 { return shares[month] }
	got, want := projectSinks(t, file, 70), projectSinks(t, hook, 70)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("the schedule file and the same Go PrincipalSchedule project differently")
	}
	if got.Principal[m("2027-03-15")-1] != 250000 {
		t.Fatalf("principal %v", got.Principal[m("2027-03-15")-1])
	}
	if file.Pool.Portfolios[0].Files[1].Record != RecordPrincipalSchedule || file.Pool.Portfolios[0].Files[1].Stats.Accepted != 3 {
		t.Fatalf("files %+v", file.Pool.Portfolios[0].Files)
	}
	// A Go PrincipalSchedule on a bond with schedule rows.
	file.Bonds[0].PrincipalSchedule = hook.Bonds[0].PrincipalSchedule
	if _, err := Project(file, Options{ValuationDate: file.ValuationDate, Months: 12, Strategy: NoTrades{}}); err == nil ||
		!strings.Contains(err.Error(), "asset S1: it has a Go PrincipalSchedule and a sinking fund or principal schedule rows") {
		t.Fatalf("Go hook and rows: %v", err)
	}

	for _, tc := range []struct{ bonds, rows, want string }{
		{bond, "S1,2027-03-15,250000\nS1,2027-03-15,100000\n", "asset S1: date 2027-03-15 is given twice"},
		{bond, "S1,2027-03-15,700000\nS1,2028-03-15,400000\n", "asset S1: its principal schedule rows add up to 1.1e+06, more than its par 1e+06"},
		{bond, "S2,2030-03-15,100000\n", "asset S2: principal schedule date 2030-03-15 is after its maturity_date 2030-01-31"},
		{bond, "S1,2026-01-15,100000\n", "date 2026-01-15 is on or before the valuation date"},
		{bond, "S1,2027-03-15,-1\n", "amount"},
		{bond, "S9,2027-03-15,100000\n", "principal schedule rows of S9"},
	} {
		if _, err := loadSinks(t, d, rates, sinkNoFund, tc.bonds, tc.rows, false); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v, want %q", tc.rows, err, tc.want)
		}
	}
	// A bond with sink fields and schedule rows (D11).
	both := "S1,fixed,1000000,980000,990000,0.06,2,2031-01-31,2027-01-31,100000,1,,\n"
	if _, err := loadSinks(t, d, rates, "", both, "S1,2027-03-15,250000\n", false); err == nil ||
		!strings.Contains(err.Error(), "asset S1: it has sink fields and principal schedule rows") {
		t.Fatalf("both: %v", err)
	}
	// With reject_rows: the orphan in the load report, the bad bond rejected.
	c, err := loadSinks(t, d, rates, sinkNoFund, bond, "S9,2027-03-15,100000\nS2,2030-03-15,100000\n", true)
	if err != nil {
		t.Fatal(err)
	}
	f := c.Pool.Portfolios[0].Files[1]
	if !reflect.DeepEqual(f.Orphans, []string{"S9"}) || len(c.Bonds) != 1 || c.Bonds[0].ID != "S1" || len(c.Pool.Rejected) != 1 ||
		!strings.Contains(c.Pool.Rejected[0].Reason, "asset S2: principal schedule date 2030-03-15 is after") {
		t.Fatalf("orphans %v, bonds %d, rejected %+v", f.Orphans, len(c.Bonds), c.Pool.Rejected)
	}
}

// The rolled snapshot writes a sinker's row and its remaining schedule
// (AM4a): projected from them, the base's months from 12 on.
func TestRolledSinkers(t *testing.T) {
	d := newPoolDir(t)
	c, err := loadSinks(t, d, tradingRates(t), "", "S1,fixed,1000000,980000,990000,0.05,2,2031-08-31,2026-08-31,200000,1,,\n", "", false)
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{ValuationDate: c.ValuationDate, Months: 72, Strategy: NoTrades{}, MarketValues: true, SnapshotMonths: []int{12}}
	r, err := Project(c, opts)
	if err != nil {
		t.Fatal(err)
	}
	rollTrip(t, r, opts, 12, "p", c.Pool.Portfolios[0].Assumptions.SourceFile, tradingRates(t), 1, 1e-10)
}

// The legacy holdings file takes no sink columns (D17).
func TestLegacyHoldingsTakeNoSinks(t *testing.T) {
	_, err := ReadBonds(strings.NewReader(strings.TrimSuffix(sinkNoFund, "\n") + ",index,spread,sink_start_date\nS1,fixed,1000000,980000,990000,0.05,2,2031-08-31,,,2026-08-31\n"))
	if err == nil || !strings.Contains(err.Error(), "sink_start_date") {
		t.Fatalf("legacy sink column: %v", err)
	}
}

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := yamlx.ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
