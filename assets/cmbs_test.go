package assets

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// AM3a: CMBS, WAC coupons and window extension.

// stepRates is a flat curve at 0.04 at the valuation date and r from
// month 1 on.
func stepRates(r float64) *scenarios.InterestRates {
	return &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "1y", Months: 12}},
		Scenarios: []scenarios.Scenario{{Number: 1, Rates: [][]float64{{0.04}, {r}}}}}
}

// cmbsTranche is the benchmark's row: AM2c's fixed 4% quarterly tranche,
// par 1,000,000 at book, its window the four quarterly dates from month 3
// to month 12, its market value the PV on a flat 4% curve (calibrated
// spread 0).
func cmbsTranche(id, structure, couponType string) string {
	mv, bal := 0.0, 1e6
	for u := 3; u <= 12; u += 3 {
		mv += (0.01*bal + 250000) * math.Pow(1.04, -float64(u)/12)
		bal -= 250000
	}
	return fmt.Sprintf("%s,%s,%s,1000000,1000000,%.17g,0.04,4,,,%s,%s,,\n", id, structure, couponType, mv,
		addMonths(poolVal, 3).Format("2006-01-02"), addMonths(poolVal, 12).Format("2006-01-02"))
}

// loadCMBS loads a one-portfolio pool of structured rows on rates, with the
// assumptions body.
func loadCMBS(t *testing.T, body string, rates *scenarios.InterestRates, rows string) (*Config, error) {
	t.Helper()
	d := newPoolDir(t)
	p := oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", extAssumptions+body),
		Holdings: []FileRef{d.holdings("tranches", RecordStructuredHoldings, structuredHead+rows)}})
	return LoadPool(d.spec(p), LoadOptions{InterestRates: rates})
}

// The benchmark (closed form): under 5% flat from month 1 the trigger holds
// at the window end, month 12 (0.05 + 0 − 0.04 ≥ 0): months 3, 6 and 9 pay
// 250,000 each, the last 250,000 extends and is paid 125,000 at month 15
// and 125,000 at month 18, keeping its 4% coupon. Book value is par
// throughout, no gain or loss. Under 3.5%: AM2c's benchmark. With share
// 0.5, half the 250,000 is paid at month 12 and half extends.
func TestCMBSWindowExtensionBenchmark(t *testing.T) {
	const rule = "extension: {trigger: 0, share: 1, months: 6, refinance_term_years: 10}\n"
	c, err := loadCMBS(t, rule, stepRates(0.05), cmbsTranche("S1", "cmbs", "fixed"))
	if err != nil {
		t.Fatal(err)
	}
	b := &c.Bonds[0]
	if math.Abs(b.mvSpread) > 1e-10 || b.extension == nil || *b.extension != (extensionRule{trigger: 0, share: 1, months: 6, refi: 120}) {
		t.Fatalf("spread %v, rule %+v", b.mvSpread, b.extension)
	}
	r := projectExt(t, c, 24, nil)
	type month struct{ prin, cpn, par float64 }
	want := map[int]month{3: {250000, 10000, 750000}, 6: {250000, 7500, 500000}, 9: {250000, 5000, 250000},
		12: {0, 2500, 250000}, 15: {125000, 2500, 125000}, 18: {125000, 1250, 0}}
	par := 1e6
	for k := 1; k <= 24; k++ {
		w, ok := want[k]
		if !ok {
			w = month{0, 0, par}
		}
		par = w.par
		ext := 0.0
		if k >= 12 && k < 18 {
			ext = par
		}
		if !near(r.Principal[k-1], w.prin, 1e-12) || !near(r.Coupons[k-1], w.cpn, 1e-12) || !near(r.Par[k-1], w.par, 1e-12) ||
			!near(r.BookValue[k-1], w.par, 1e-9) || !near(r.ExtendedBalance[k-1], ext, 1e-12) || r.RealisedGains[k-1] != 0 {
			t.Fatalf("month %d: principal %v coupons %v par %v book %v extended %v gain %v, want %+v", k, r.Principal[k-1], r.Coupons[k-1],
				r.Par[k-1], r.BookValue[k-1], r.ExtendedBalance[k-1], r.RealisedGains[k-1], w)
		}
		wantX := 0.0
		if k == 12 {
			wantX = 250000
		}
		if !near(r.ExtendedPrincipal[k-1], wantX, 1e-12) {
			t.Fatalf("month %d: extended principal %v", k, r.ExtendedPrincipal[k-1])
		}
	}
	// Valued after T on its new schedule at the curve plus its spread (0):
	// at month 15, 125,000 × 1.01 at month 18 on 5%.
	if want := 125000 * 1.01 * math.Pow(1.05, -0.25); !near(r.MarketValue[14], want, 1e-9) {
		t.Fatalf("market value at month 15 %v, closed form %v", r.MarketValue[14], want)
	}
	// The config's bond is untouched.
	if b.MaturityMonth() != 12 || b.sch.sched[11] != 1 {
		t.Fatalf("the shared bond moved: maturity %d", b.MaturityMonth())
	}

	// Share 0.5: 125,000 at month 12, 62,500 at months 15 and 18.
	half, err := loadCMBS(t, "extension: {trigger: 0, share: 0.5, months: 6}\n", stepRates(0.05), cmbsTranche("S1", "cmbs", "fixed"))
	if err != nil {
		t.Fatal(err)
	}
	if got := half.Bonds[0].extension.refi; got != 120 {
		t.Fatalf("default refinance term %d months, want 120", got)
	}
	rh := projectExt(t, half, 24, nil)
	for k, w := range map[int]float64{12: 125000, 15: 62500, 18: 62500} {
		if !near(rh.Principal[k-1], w, 1e-12) {
			t.Fatalf("share 0.5: month %d principal %v, want %v", k, rh.Principal[k-1], w)
		}
	}
	if !near(rh.ExtendedPrincipal[11], 125000, 1e-12) || !near(rh.Par[11], 125000, 1e-12) {
		t.Fatalf("share 0.5: extended %v par %v", rh.ExtendedPrincipal[11], rh.Par[11])
	}

	// 3.5%: 0.035 − 0.04 < 0, no extension: AM2c's benchmark.
	low, err := loadCMBS(t, rule, stepRates(0.035), cmbsTranche("S1", "cmbs", "fixed"))
	if err != nil {
		t.Fatal(err)
	}
	rl := projectExt(t, low, 24, nil)
	for k := 1; k <= 24; k++ {
		w := 0.0
		if k%3 == 0 && k <= 12 {
			w = 250000
		}
		if !near(rl.Principal[k-1], w, 1e-12) || rl.ExtendedBalance[k-1] != 0 || rl.ExtendedPrincipal[k-1] != 0 {
			t.Fatalf("3.5%%: month %d principal %v (want %v), extended %v", k, rl.Principal[k-1], w, rl.ExtendedBalance[k-1])
		}
	}
}

// A wac row projects exactly as the same row fixed; the load report says
// how it is projected; the snapshot row keeps the label.
func TestCMBSWAC(t *testing.T) {
	fixed, err := loadCMBS(t, "", stepRates(0.05), cmbsTranche("S1", "cmbs", "fixed"))
	if err != nil {
		t.Fatal(err)
	}
	wac, err := loadCMBS(t, "", stepRates(0.05), cmbsTranche("S1", "cmbs", "wac")+cmbsTranche("S2", "cmbs", "wac"))
	if err != nil {
		t.Fatal(err)
	}
	if b := &wac.Bonds[0]; !b.Structured.WAC || b.Floating || b.CouponType() != "wac" || fixed.Bonds[0].CouponType() != "fixed" {
		t.Fatalf("wac %v floating %v type %s", b.Structured.WAC, b.Floating, b.CouponType())
	}
	note := "portfolio a: 2 CMBS tranches give coupon_type wac; a WAC coupon is projected as fixed at the current coupon_rate (the collateral's WAC drift is not modelled)"
	if !slices.Contains(wac.Warnings, note) || slices.ContainsFunc(fixed.Warnings, func(w string) bool { return strings.Contains(w, "wac") }) {
		t.Fatalf("warnings %q / %q", wac.Warnings, fixed.Warnings)
	}
	opts := Options{ValuationDate: poolVal, Months: 24, Strategy: NoTrades{}, MarketValues: true, SnapshotMonths: []int{6}}
	rf, err := Project(fixed, opts)
	if err != nil {
		t.Fatal(err)
	}
	wac.Bonds = wac.Bonds[:1]
	rw, err := Project(wac, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range [][2][]float64{{rf.Principal, rw.Principal}, {rf.Coupons, rw.Coupons}, {rf.BookValue, rw.BookValue}, {rf.MarketValue, rw.MarketValue}} {
		if !slices.Equal(s[0], s[1]) {
			t.Fatalf("wac differs from fixed: %v / %v", s[0], s[1])
		}
	}
	if row := rw.Snapshots[0].Holdings[0]; !row.WAC || row.Floating || rf.Snapshots[0].Holdings[0].WAC {
		t.Fatalf("snapshot rows %+v", row)
	}
}

// Errors: wac on a CLO or ABS tranche or on a bond row, wac with a floater's
// fields; an extension rule reaching an ABS or CLO tranche.
func TestCMBSErrors(t *testing.T) {
	for _, x := range []struct{ body, rows, want string }{
		{"", cmbsTranche("C1", "clo", "wac"), "asset C1: coupon_type wac is for CMBS tranches (structure cmbs); a clo tranche's coupon type is fixed or float"},
		{"", strings.Replace(cmbsTranche("S1", "cmbs", "wac"), ",,", ",3m,0.01", 1), "index and spread are for floaters"},
		{"extension: {trigger: 0, share: 1, months: 6}\n", cmbsTranche("S1", "cmbs", "fixed") + cmbsTranche("A1", "abs", "fixed"),
			"tranches.csv) is an ABS tranche, and the extension rules reach it: extension applies to mortgage and CMBS holdings"},
		{"extension: {trigger: 0, share: 1, months: 6}\n", cmbsTranche("C1", "clo", "fixed"), "extension applies to mortgage and CMBS holdings"},
	} {
		_, err := loadCMBS(t, x.body, stepRates(0.05), x.rows)
		if err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v, want %q", strings.TrimSpace(x.rows), err, x.want)
		}
	}
	// A rule by sector reaches the CMBS tranche only.
	c, err := loadCMBS(t, "extension: {trigger: [{sector: cmbs, value: 0}], share: [{sector: cmbs, value: 1}], months: [{sector: cmbs, value: 6}]}\n",
		stepRates(0.05), cmbsTranche("S1", "cmbs", "fixed")+cmbsTranche("A1", "abs", "fixed"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Bonds[0].extension == nil || c.Bonds[1].extension != nil {
		t.Fatalf("rules %+v / %+v", c.Bonds[0].extension, c.Bonds[1].extension)
	}
	// wac on a bond row is not a coupon type.
	if _, err := parseBond(func(k string) string {
		return map[string]string{"asset_id": "B1", "coupon_type": "wac", "par": "1", "book_value": "1", "market_value": "1", "coupon_rate": "0.04",
			"frequency": "2", "maturity_date": "2030-01-31"}[k]
	}, func(string) {}); err == nil || !strings.Contains(err.Error(), "coupon_type") {
		t.Fatalf("wac on a bond: %v", err)
	}
}
