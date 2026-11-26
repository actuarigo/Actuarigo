package assets

import (
	"math"
	"os"
	"strings"
	"testing"
)

// AM2c: structured holdings, the structured_holdings record and shape
// window.

// structuredRow is a fixed 4% quarterly CMBS tranche's row at poolVal:
// par 1,000,000 at book and market, its window the four quarterly payment
// dates from month 3 to month 12; set overrides fields.
func structuredRow(set map[string]string) func(string) string {
	row := map[string]string{"asset_id": "S1", "structure": "cmbs", "coupon_type": "fixed", "par": "1000000", "book_value": "1000000",
		"market_value": "1000000", "coupon_rate": "0.04", "frequency": "4",
		"window_start_date": addMonths(poolVal, 3).Format("2006-01-02"), "window_end_date": addMonths(poolVal, 12).Format("2006-01-02")}
	for k, v := range set {
		row[k] = v
	}
	return func(k string) string { return row[k] }
}

// structured parses a row and calibrates it on cv, without defaults.
func structured(t *testing.T, get func(string) string, cv Curve) *Bond {
	t.Helper()
	b, err := parseStructured(get, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	b.HasDefault = true
	if err := b.calibrate(poolVal, cv); err != nil {
		t.Fatal(err)
	}
	return &b
}

// The closed-form benchmark: principal 250,000 at months 3, 6, 9 and 12;
// the book yield 0.04 / 12; book value the par outstanding; each coupon
// 0.04 / 4 of the par at the start of the quarter; the weighted average
// life of the analytics' flows (3 + 6 + 9 + 12) / 4 / 12 years.
func TestStructuredWindowBenchmark(t *testing.T) {
	flat := flatCurve{r: 0.04, tenors: []int{12, 60}}
	b := structured(t, structuredRow(nil), flat)
	const par, n = 1e6, 12
	if math.Abs(b.bookYield-0.04/12) > 1e-12 {
		t.Fatalf("book yield %v, want %v", b.bookYield, 0.04/12)
	}
	if b.Kind() != KindStructured || b.StatementSchedule != "D" || b.AssetClass != "cmbs" || b.MaturityMonth() != n {
		t.Fatalf("kind %s schedule %s class %s maturity %d", b.Kind(), b.StatementSchedule, b.AssetClass, b.MaturityMonth())
	}
	r := projectOne(t, b, n)
	const tol = 1e-8 * par
	out := par
	for k := 1; k <= n; k++ {
		wantPrin, wantCpn := 0.0, 0.0
		if k%3 == 0 {
			wantPrin, wantCpn = 250000, 0.01*out
		}
		out -= wantPrin
		if math.Abs(r.Principal[k-1]-wantPrin) > tol || math.Abs(r.Coupons[k-1]-wantCpn) > tol ||
			math.Abs(r.Par[k-1]-out) > tol || math.Abs(r.BookValue[k-1]-out) > tol {
			t.Fatalf("month %d: principal %v (want %v), coupon %v (want %v), par %v, book %v (want %v)",
				k, r.Principal[k-1], wantPrin, r.Coupons[k-1], wantCpn, r.Par[k-1], r.BookValue[k-1], out)
		}
	}

	// The analytics' flows: principal and coupon at the four dates only.
	h := Holding{Bond: b, Par: b.Par, ev: newEvents(b)}
	f := h.remainingFlows(0, flat)
	var wal, sum float64
	bal := par
	for k, cf := range f.CF {
		u := k + 1
		if u%3 != 0 {
			if cf != 0 {
				t.Fatalf("a flow %v at month %d, outside the payment dates", cf, u)
			}
			continue
		}
		prin := cf - 0.01*bal
		bal -= prin
		wal += prin * float64(u) / 12
		sum += prin
	}
	if want := float64(3+6+9+12) / 4 / 12; math.Abs(wal/sum-want) > 1e-12 || math.Abs(sum-par) > tol {
		t.Fatalf("weighted average life %v (want %v), principal %v", wal/sum, want, sum)
	}
	if v := h.value(0, b.mvSpread, flat); math.Abs(v-1e6) > 1e-6 {
		t.Fatalf("market value %v", v)
	}
}

// A window in progress (its start before the valuation date): the payment
// dates left share the current par equally. A window that starts between
// payment dates starts at the first on or after it.
func TestStructuredWindowInProgress(t *testing.T) {
	flat := flatCurve{r: 0.04, tenors: []int{12, 60}}
	b := structured(t, structuredRow(map[string]string{"window_start_date": addMonths(poolVal, -9).Format("2006-01-02")}), flat)
	for k, s := range b.sch.sched {
		want := 0.0
		if u := k + 1; u%3 == 0 {
			want = 1 / float64(4-u/3+1)
		}
		if s != want {
			t.Fatalf("month %d share %v, want %v", k+1, s, want)
		}
	}
	b = structured(t, structuredRow(map[string]string{"window_start_date": addMonths(poolVal, 4).Format("2006-01-02")}), flat)
	r := projectOne(t, b, 12)
	for k, want := range map[int]float64{3: 0, 6: 1e6 / 3, 9: 1e6 / 3, 12: 1e6 / 3} {
		if math.Abs(r.Principal[k-1]-want) > 1e-6 {
			t.Fatalf("month %d principal %v, want %v", k, r.Principal[k-1], want)
		}
	}
	if r.Coupons[2] != 0.01*1e6 {
		t.Fatalf("month 3 coupon %v", r.Coupons[2])
	}
}

// A one-date window is the same bond as a bullet maturing then.
func TestStructuredOneDateIsBullet(t *testing.T) {
	cv := flatCurve{r: 0.045, tenors: []int{12, 60}}
	end := addMonths(poolVal, 24).Format("2006-01-02")
	set := map[string]string{"coupon_rate": "0.05", "frequency": "2", "book_value": "990000", "market_value": "1010000",
		"window_start_date": end, "window_end_date": end}
	s := structured(t, structuredRow(set), cv)
	get := structuredRow(set)
	bond, err := parseBond(func(k string) string {
		if k == "maturity_date" {
			return end
		}
		return get(k)
	}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	bond.HasDefault = true
	if err := bond.calibrate(poolVal, cv); err != nil {
		t.Fatal(err)
	}
	if math.Abs(s.bookYield-bond.bookYield) > 1e-12 || math.Abs(s.mvSpread-bond.mvSpread) > 1e-12 || s.accrued != bond.accrued {
		t.Fatalf("book yield %v / %v, spread %v / %v", s.bookYield, bond.bookYield, s.mvSpread, bond.mvSpread)
	}
	rs, rb := projectOne(t, s, 24), projectOne(t, &bond, 24)
	const tol = 1e-12 * 1e6
	for k := range 24 {
		if math.Abs(rs.Par[k]-rb.Par[k]) > tol || math.Abs(rs.BookValue[k]-rb.BookValue[k]) > tol ||
			math.Abs(rs.Coupons[k]-rb.Coupons[k]) > tol || math.Abs(rs.Principal[k]-rb.Principal[k]) > tol {
			t.Fatalf("month %d: par %v / %v, book %v / %v, coupon %v / %v, principal %v / %v", k+1, rs.Par[k], rb.Par[k],
				rs.BookValue[k], rb.BookValue[k], rs.Coupons[k], rb.Coupons[k], rs.Principal[k], rb.Principal[k])
		}
	}
}

// A floating CLO-style tranche with a window: its coupons reset as a
// bond's do, and the balance-weighted amortisation of a discount reaches 0
// at the last payment.
func TestStructuredFloating(t *testing.T) {
	step := stepCurve{lo: 0.03, hi: 0.05}
	set := map[string]string{"structure": "clo", "coupon_type": "float", "index": "3m", "spread": "0.015", "coupon_rate": "0.045",
		"book_value": "980000", "market_value": "990000",
		"window_start_date": addMonths(poolVal, 12).Format("2006-01-02"), "window_end_date": addMonths(poolVal, 24).Format("2006-01-02")}
	s := structured(t, structuredRow(set), step)
	get := structuredRow(set)
	bond, err := parseBond(func(k string) string {
		if k == "maturity_date" {
			return get("window_end_date")
		}
		return get(k)
	}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	bond.HasDefault = true
	if err := bond.calibrate(poolVal, step); err != nil {
		t.Fatal(err)
	}
	for i := range s.periodRates {
		if s.periodRates[i] != bond.periodRates[i] {
			t.Fatalf("period %d rate %v, the bond's %v", i, s.periodRates[i], bond.periodRates[i])
		}
	}
	if s.AssetClass != "clo" || s.BookYield() != 0 {
		t.Fatalf("class %s book yield %v", s.AssetClass, s.BookYield())
	}
	r := projectOne(t, s, 24)
	prev := 1e6
	for k := 1; k <= 24; k++ {
		if k%3 == 0 {
			j := k/3 - 1
			if want := prev * s.periodRates[j] / 4; math.Abs(r.Coupons[k-1]-want) > 1e-6 {
				t.Fatalf("month %d coupon %v, want %v", k, r.Coupons[k-1], want)
			}
			if k < 12 && r.Principal[k-1] != 0 {
				t.Fatalf("principal %v at month %d, before the window", r.Principal[k-1], k)
			}
			prev = r.Par[k-1]
		}
		if k < 24 && !(r.BookValue[k-1] < r.Par[k-1]) {
			t.Fatalf("month %d: book %v not below par %v", k, r.BookValue[k-1], r.Par[k-1])
		}
	}
	if math.Abs(r.Principal[11]-2e5) > 1e-6 || r.Par[23] != 0 || r.BookValue[23] != 0 {
		t.Fatalf("first principal %v; at the end par %v book %v", r.Principal[11], r.Par[23], r.BookValue[23])
	}
}

// Row errors: start after end, legal final before the window end, an
// unknown structure, a value in a reserved field; the window end on or
// before the valuation date at calibration.
func TestStructuredRowErrors(t *testing.T) {
	for _, c := range []struct {
		set  map[string]string
		want string
	}{
		{map[string]string{"window_start_date": addMonths(poolVal, 13).Format("2006-01-02")}, "window_start_date 2027-02-28 is after window_end_date 2027-01-31"},
		{map[string]string{"legal_final_date": addMonths(poolVal, 11).Format("2006-01-02")}, "legal_final_date 2026-12-31 is before window_end_date 2027-01-31"},
		{map[string]string{"structure": "rmbs"}, "structure"},
		{map[string]string{"structure": ""}, "structure"},
		{map[string]string{"coupon_type": "step"}, "coupon_type"},
		{map[string]string{"coupon_type": "wac", "structure": "abs"}, "coupon_type wac is for CMBS tranches"},
		{map[string]string{"reinvestment_end_date": addMonths(poolVal, 1).Format("2006-01-02")}, "reinvestment_end_date is set on a cmbs tranche; it is a CLO's field (structure: clo)"},
		{map[string]string{"expected_call_date": addMonths(poolVal, 13).Format("2006-01-02")}, "expected_call_date 2027-02-28 is after window_end_date 2027-01-31"},
		{map[string]string{"expected_call_date": "31/01/2027"}, `expected_call_date "31/01/2027" must be YYYY-MM-DD`},
		{map[string]string{"window_end_date": "31/01/2027"}, `window_end_date "31/01/2027" must be YYYY-MM-DD`},
		{map[string]string{"window_start_date": ""}, "window_start_date"},
		{map[string]string{"frequency": ""}, "frequency"},
	} {
		if _, err := parseStructured(structuredRow(c.set), func(string) {}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.set, err, c.want)
		}
	}
	// A legal final on or after the window end is kept, read by nothing; a
	// given asset_class and statement_schedule are kept.
	b, err := parseStructured(structuredRow(map[string]string{"legal_final_date": "2040-01-31", "asset_class": "abs", "statement_schedule": "ba"}), func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if b.Structured.LegalFinal.Format("2006-01-02") != "2040-01-31" || b.AssetClass != "abs" || b.StatementSchedule != "BA" {
		t.Fatalf("legal final %v class %s schedule %s", b.Structured.LegalFinal, b.AssetClass, b.StatementSchedule)
	}
	// A 0% fixed tranche is not a zero coupon: it pays on its window.
	z := structured(t, structuredRow(map[string]string{"coupon_rate": "0"}), flatCurve{r: 0.04})
	if len(z.couponMonths) != 4 || z.sch.sched[2] != 0.25 {
		t.Fatalf("0%% tranche: coupon months %v", z.couponMonths)
	}
}

const structuredHead = "asset_id,structure,coupon_type,par,book_value,market_value,coupon_rate,frequency,index,spread,window_start_date,window_end_date,legal_final_date,rating\n"

// A portfolio reads a structured holdings file: the tranches are kind
// structured (rules on kind reach them), counted apart and by structure;
// a rating needs ratings.scheme; the window end on or before the
// valuation date is an error; principal or call schedule rows naming a
// tranche are errors; the snapshot row carries the structure and legal
// final, and the rolled snapshot refuses a tranche until AM4a.
func TestStructuredPool(t *testing.T) {
	d := newPoolDir(t)
	assume := d.write("a.yaml", "ratings: {scheme: letters}\ninvestment_expense: [{kind: structured, value: 0.003}, {value: 0.001}]\n"+
		"defaults: {method: haircut, rate: [{rating: AA, value: 0.004}, {value: 0.002}]}\n")
	load := func(assume, rows string, extra ...FileRef) (*Config, error) {
		p := oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: append([]FileRef{d.holdings("bonds", RecordBondHoldings, bondHead+bondA),
			d.holdings("tranches", RecordStructuredHoldings, structuredHead+rows)}, extra...)})
		return LoadPool(d.spec(p), LoadOptions{InterestRates: tradingRates(t)})
	}
	rows := "S1,cmbs,fixed,1000000,990000,980000,0.045,12,,,2027-01-31,2031-01-31,2045-01-31,aa\n" +
		"S2,clo,float,500000,500000,500000,0.06,4,3m,0.015,2025-07-31,2029-07-31,,\n" +
		"S3,cmbs,fixed,200000,200000,200000,0.05,2,,,2028-01-31,2028-01-31,,\n"
	c, err := load(assume, rows)
	if err != nil {
		t.Fatal(err)
	}
	p := c.Pool.Portfolios[0]
	if p.Bonds != 1 || p.Structured != 3 || p.Mortgages != 0 || p.StructuredBy["cmbs"] != 2 || p.StructuredBy["clo"] != 1 {
		t.Fatalf("counts bonds %d structured %d %v", p.Bonds, p.Structured, p.StructuredBy)
	}
	got := map[string]*Bond{}
	for i := range c.Bonds {
		got[c.Bonds[i].ID] = &c.Bonds[i]
	}
	s1 := got["S1"]
	if s1.Rating != "AA" || c.expenseRate(s1) != 0.003 || c.expenseRate(got["A1"]) != 0.001 || s1.assumed.defaultRate != 0.004 ||
		got["S2"].assumed.defaultRate != 0.002 || s1.AssetClass != "cmbs" || got["S2"].AssetClass != "clo" || s1.StatementSchedule != "D" {
		t.Fatalf("S1 rating %s expense %v default %v class %s", s1.Rating, c.expenseRate(s1), s1.assumed.defaultRate, s1.AssetClass)
	}
	noScheme := d.write("b.yaml", "investment_expense: 0.001\ndefaults: {method: haircut, rate: 0.002}\n")
	if _, err := load(noScheme, rows); err == nil || !strings.Contains(err.Error(), "asset S1") || !strings.Contains(err.Error(), "ratings.scheme") {
		t.Fatalf("a rating without ratings.scheme: %v", err)
	}
	if _, err := load(assume, "S4,abs,fixed,1000,1000,1000,0.05,12,,,2025-01-31,2026-01-31,,\n"); err == nil ||
		!strings.Contains(err.Error(), "asset S4: window_end_date 2026-01-31 is on or before the valuation date") {
		t.Fatalf("window ended: %v", err)
	}
	for _, x := range []struct{ record, body, want string }{
		{RecordPrincipalSchedule, schedHead + "S1,2030-06-30,100000\n", "asset S1: it is a structured holding, whose principal is its window schedule"},
		{RecordBondCallSchedule, "asset_id,call_date,call_price\nS1,2030-06-30,1.00\n", "asset S1: is a structured holding, and the call schedule gives it rows"},
	} {
		if _, err := load(assume, rows, d.holdings("extra", x.record, x.body)); err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s naming a tranche: %v", x.record, err)
		}
	}

	const m = 12
	opts := Options{ValuationDate: poolVal, Months: 72, Strategy: NoTrades{}, SnapshotMonths: []int{m}, MarketValues: true, Unscaled: true}
	r, err := Project(c, opts)
	if err != nil {
		t.Fatal(err)
	}
	var snap *HoldingRow
	for i := range r.Snapshots[0].Holdings {
		if r.Snapshots[0].Holdings[i].ID == "S1" {
			snap = &r.Snapshots[0].Holdings[i]
		}
	}
	if snap == nil || snap.Structure != "cmbs" || snap.LegalFinal.Format("2006-01-02") != "2045-01-31" || !(snap.MarketValue > 0) || !(snap.Par < 1e6) {
		t.Fatalf("snapshot row %+v", snap)
	}
	rollTrip(t, r, opts, m, "a", assume, tradingRates(t), 1, 1e-10)
}

// AM3b: the CLO reinvestment period and the expected call.

// cloRow is a floating quarterly CLO AAA tranche at poolVal: par 1,000,000
// at book and market, its reinvestment period ending at month 24 and its
// window ending at month 48, no window_start_date; set overrides fields.
func cloRow(set map[string]string) func(string) string {
	row := map[string]string{"structure": "clo", "coupon_type": "float", "index": "3m", "spread": "0.013", "coupon_rate": "0.053",
		"window_start_date": "", "reinvestment_end_date": addMonths(poolVal, 24).Format("2006-01-02"),
		"window_end_date": addMonths(poolVal, 48).Format("2006-01-02")}
	for k, v := range set {
		row[k] = v
	}
	return structuredRow(row)
}

// The closed-form benchmark: no principal to month 24, then 1,000,000 / 8
// on each quarterly date from month 27 to 48; with the expected call at
// month 36, 125,000 at months 27, 30 and 33 and the 625,000 left at 36,
// nothing after. A floater at book = par stays at par.
func TestCLOBenchmark(t *testing.T) {
	flat := flatCurve{r: 0.04, tenors: []int{3, 12, 60}}
	for _, c := range []struct {
		call string
		want map[int]float64
		end  int
	}{
		{"", map[int]float64{27: 125000, 30: 125000, 33: 125000, 36: 125000, 39: 125000, 42: 125000, 45: 125000, 48: 125000}, 48},
		{addMonths(poolVal, 36).Format("2006-01-02"), map[int]float64{27: 125000, 30: 125000, 33: 125000, 36: 625000}, 36},
		// A call between payment dates is at the next one.
		{addMonths(poolVal, 34).Format("2006-01-02"), map[int]float64{27: 125000, 30: 125000, 33: 125000, 36: 625000}, 36},
		// A call in the reinvestment period: a bullet then.
		{addMonths(poolVal, 12).Format("2006-01-02"), map[int]float64{12: 1e6}, 12},
	} {
		b := structured(t, cloRow(map[string]string{"expected_call_date": c.call}), flat)
		h := Holding{Bond: b, Par: b.Par, ev: newEvents(b)}
		if h.MaturityMonth() != c.end {
			t.Fatalf("call %q: final month %d, want %d", c.call, h.MaturityMonth(), c.end)
		}
		r := projectOne(t, b, 48)
		out := 1e6
		for k := 1; k <= 48; k++ {
			want := c.want[k]
			out -= want
			if math.Abs(r.Principal[k-1]-want) > 1e-6 || math.Abs(r.Par[k-1]-out) > 1e-6 || math.Abs(r.BookValue[k-1]-out) > 1e-6 {
				t.Fatalf("call %q month %d: principal %v (want %v), par %v, book %v (want %v)", c.call, k, r.Principal[k-1], want, r.Par[k-1], r.BookValue[k-1], out)
			}
			if k > c.end && r.Coupons[k-1] != 0 {
				t.Fatalf("call %q: coupon %v at month %d, after the final principal", c.call, r.Coupons[k-1], k)
			}
		}
		if k := c.end; r.Coupons[k-1] == 0 {
			t.Fatalf("call %q: no coupon at the final month %d", c.call, k)
		}
	}
}

// The window_start_date and reinvestment_end_date together: a window
// start after the reinvestment end starts the window there; the same date
// as a payment date excludes that date (the window starts after the
// reinvestment end); before it, an error. On a fixed tranche the call is
// in the book yield: book = par still gives the coupon rate.
func TestCLOWindowStartAndCall(t *testing.T) {
	flat := flatCurve{r: 0.04, tenors: []int{3, 12, 60}}
	b := structured(t, cloRow(map[string]string{"window_start_date": addMonths(poolVal, 37).Format("2006-01-02")}), flat)
	if b.couponMonths[b.windowFirst] != 39 {
		t.Fatalf("window starts at month %d, want 39", b.couponMonths[b.windowFirst])
	}
	b = structured(t, cloRow(map[string]string{"window_start_date": addMonths(poolVal, 24).Format("2006-01-02")}), flat)
	if b.couponMonths[b.windowFirst] != 27 {
		t.Fatalf("window starts at month %d, want 27", b.couponMonths[b.windowFirst])
	}
	fixed := map[string]string{"structure": "abs", "coupon_type": "fixed", "index": "", "spread": "", "coupon_rate": "0.05", "reinvestment_end_date": "",
		"window_start_date": addMonths(poolVal, 27).Format("2006-01-02"), "expected_call_date": addMonths(poolVal, 36).Format("2006-01-02")}
	b = structured(t, cloRow(fixed), flat)
	if math.Abs(b.bookYield-0.05/12) > 1e-12 {
		t.Fatalf("book yield %v, want %v", b.bookYield, 0.05/12)
	}
	// The call moves the market spread: a discount bond called early is
	// worth more at the same spread, so its spread is wider.
	fixed["market_value"] = "950000"
	called := structured(t, cloRow(fixed), flat)
	fixed["expected_call_date"] = ""
	uncalled := structured(t, cloRow(fixed), flat)
	if !(called.mvSpread > uncalled.mvSpread) {
		t.Fatalf("spread called %v, uncalled %v", called.mvSpread, uncalled.mvSpread)
	}

	for _, c := range []struct {
		set  map[string]string
		want string
	}{
		{map[string]string{"window_start_date": addMonths(poolVal, 21).Format("2006-01-02")}, "window_start_date 2027-10-31 is before reinvestment_end_date 2028-01-31"},
		{map[string]string{"structure": "cmbs"}, "reinvestment_end_date is set on a cmbs tranche"},
		{map[string]string{"structure": "abs"}, "reinvestment_end_date is set on a abs tranche"},
		{map[string]string{"reinvestment_end_date": ""}, "window_start_date is blank; it is required, but for a CLO that gives reinvestment_end_date"},
		{map[string]string{"reinvestment_end_date": addMonths(poolVal, 48).Format("2006-01-02")}, "reinvestment_end_date 2030-01-31 is on or after window_end_date 2030-01-31"},
	} {
		if _, err := parseStructured(cloRow(c.set), func(string) {}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.set, err, c.want)
		}
	}
	b2, err := parseStructured(cloRow(map[string]string{"expected_call_date": poolVal.Format("2006-01-02")}), func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := b2.calibrate(poolVal, flat); err == nil || !strings.Contains(err.Error(), "expected_call_date 2026-01-31 is on or before the valuation date") {
		t.Fatalf("call at the valuation date: %v", err)
	}
}

// AM3c: ABS collateral and card windows.

// A card ABS row with a blank window start equals the same row with the
// start at the window end, and the same bond as a bullet, to 1e-12.
func TestStructuredCardBullet(t *testing.T) {
	cv := flatCurve{r: 0.045, tenors: []int{12, 60}}
	end := addMonths(poolVal, 24).Format("2006-01-02")
	base := map[string]string{"structure": "abs", "collateral": "card", "coupon_rate": "0.05", "frequency": "2", "book_value": "990000",
		"market_value": "1010000", "window_end_date": end}
	with := func(start string) map[string]string {
		m := map[string]string{"window_start_date": start}
		for k, v := range base {
			m[k] = v
		}
		return m
	}
	blank := structured(t, structuredRow(with("")), cv)
	given := structured(t, structuredRow(with(end)), cv)
	if !blank.Structured.CardBullet || given.Structured.CardBullet || !blank.Structured.WindowStart.Equal(blank.Maturity) ||
		blank.Structured.Collateral != "card" || blank.AssetClass != "abs" {
		t.Fatalf("blank start: %+v; given: %+v", blank.Structured, given.Structured)
	}
	get := structuredRow(with(""))
	bond, err := parseBond(func(k string) string {
		if k == "maturity_date" {
			return end
		}
		return get(k)
	}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	bond.HasDefault = true
	if err := bond.calibrate(poolVal, cv); err != nil {
		t.Fatal(err)
	}
	const tol = 1e-12
	rb := projectOne(t, &bond, 24)
	for _, s := range []*Bond{given, &bond} {
		if math.Abs(blank.bookYield-s.bookYield) > tol || math.Abs(blank.mvSpread-s.mvSpread) > tol || blank.accrued != s.accrued {
			t.Fatalf("book yield %v / %v, spread %v / %v", blank.bookYield, s.bookYield, blank.mvSpread, s.mvSpread)
		}
	}
	rk, rg := projectOne(t, blank, 24), projectOne(t, given, 24)
	for _, r := range []*Result{rg, rb} {
		for k := range 24 {
			if math.Abs(rk.Par[k]-r.Par[k]) > tol*1e6 || math.Abs(rk.BookValue[k]-r.BookValue[k]) > tol*1e6 ||
				math.Abs(rk.Coupons[k]-r.Coupons[k]) > tol*1e6 || math.Abs(rk.Principal[k]-r.Principal[k]) > tol*1e6 {
				t.Fatalf("month %d: par %v / %v, book %v / %v, coupon %v / %v, principal %v / %v", k+1, rk.Par[k], r.Par[k],
					rk.BookValue[k], r.BookValue[k], rk.Coupons[k], r.Coupons[k], rk.Principal[k], r.Principal[k])
			}
		}
	}
	// A card row with a start is a controlled-accumulation window as given.
	acc := structured(t, structuredRow(with(addMonths(poolVal, 12).Format("2006-01-02"))), cv)
	if acc.Structured.CardBullet || len(acc.couponMonths[acc.windowFirst:]) != 3 {
		t.Fatalf("accumulation window: %d payment dates", len(acc.couponMonths[acc.windowFirst:]))
	}
}

// The collateral label: abs only, one of the choices, blank other; a blank
// window start is an error for any row but a card ABS.
func TestStructuredCollateral(t *testing.T) {
	for _, c := range []struct {
		set  map[string]string
		want string
	}{
		{map[string]string{"collateral": "auto"}, `collateral "auto" is set, but structure is cmbs: collateral is for ABS (structure abs) only`},
		{map[string]string{"structure": "clo", "collateral": "card", "window_start_date": ""}, "collateral \"card\" is set, but structure is clo"},
		{map[string]string{"structure": "abs", "collateral": "boat"}, "collateral \"boat\" must be auto, card, student, equipment or other"},
		{map[string]string{"structure": "abs", "collateral": "auto", "window_start_date": ""}, "window_start_date"},
		{map[string]string{"structure": "abs", "window_start_date": ""}, "window_start_date"},
	} {
		if _, err := parseStructured(structuredRow(c.set), func(string) {}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.set, err, c.want)
		}
	}
	for set, want := range map[string]string{"": "other", "Student": "student", "equipment": "equipment"} {
		b, err := parseStructured(structuredRow(map[string]string{"structure": "abs", "collateral": set}), func(string) {})
		if err != nil || b.Structured.Collateral != want {
			t.Errorf("collateral %q: %v, %q", set, err, b.Structured.Collateral)
		}
	}
	if b, err := parseStructured(structuredRow(nil), func(string) {}); err != nil || b.Structured.Collateral != "" {
		t.Errorf("cmbs: %v, collateral %q", err, b.Structured.Collateral)
	}
}

// A portfolio's load report counts the card rows taken as bullets; the
// snapshot row carries the collateral; rules key on it through an
// attribute on the same column.
func TestStructuredCardPool(t *testing.T) {
	d := newPoolDir(t)
	assume := d.write("a.yaml", "investment_expense: [{abs_collateral: card, value: 0.003}, {value: 0.001}]\ndefaults: {method: haircut, rate: 0.002}\n")
	head := "asset_id,structure,coupon_type,par,book_value,market_value,coupon_rate,frequency,window_start_date,window_end_date,collateral\n"
	rows := "C1,abs,fixed,100000,100000,100000,0.05,12,,2028-01-31,card\n" +
		"C2,abs,fixed,100000,100000,100000,0.05,12,,2029-01-31,card\n" +
		"C3,abs,fixed,100000,100000,100000,0.05,12,2027-01-31,2028-01-31,card\n" +
		"A1,abs,fixed,100000,100000,100000,0.05,12,2026-06-30,2028-01-31,\n"
	// The collateral column is mapped as the field and read again as the
	// attribute abs_collateral, which the expense rule keys on.
	lay := d.layout("tranches", RecordStructuredHoldings, head)
	lay = d.write("tranches_layout.yaml", strings.Replace(string(must(os.ReadFile(lay))), "fields:\n", "attributes:\n  abs_collateral: {column: collateral}\nfields:\n", 1))
	p := oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{{File: d.write("tranches.csv", head+rows), Layout: lay}}})
	c, err := LoadPool(d.spec(p), LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	note := "portfolio a: 2 card ABS rows leave window_start_date blank, taken as window_end_date: a bullet at the expected maturity"
	if !strings.Contains(strings.Join(c.Warnings, "\n"), note) {
		t.Fatalf("warnings %q", c.Warnings)
	}
	got := map[string]*Bond{}
	for i := range c.Bonds {
		got[c.Bonds[i].ID] = &c.Bonds[i]
	}
	if got["A1"].Structured.Collateral != "other" || got["C1"].Structured.WindowStart.Format("2006-01-02") != "2028-01-31" ||
		c.expenseRate(got["C1"]) != 0.003 || c.expenseRate(got["A1"]) != 0.001 {
		t.Fatalf("A1 %+v, C1 %+v", got["A1"].Structured, got["C1"].Structured)
	}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: 12, Strategy: NoTrades{}, SnapshotMonths: []int{6}, Unscaled: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range r.Snapshots[0].Holdings {
		if want := map[string]string{"C1": "card", "A1": "other"}[h.ID]; want != "" && h.Collateral != want {
			t.Fatalf("%s snapshot collateral %q", h.ID, h.Collateral)
		}
	}
}
