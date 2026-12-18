package assets

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol*math.Max(1, math.Abs(b)) }

// load is the bond fixture (the buy-and-hold asset model's portfolio), with
// layers merged over its assumptions (fixturePool).
func load(t *testing.T, layers ...string) *Config {
	t.Helper()
	c, err := fixturePool("scaled", "asset_inforce", "assets", layers...)
	if err != nil {
		t.Fatal(err)
	}
	c.ScaleTo = ScaleNone // the holdings as given: the fixture's scaling is the statements'
	return c
}

func date(s string) time.Time {
	d, err := time.Parse(yamlx.DateLayout, s)
	if err != nil {
		panic(err)
	}
	return d
}

// project runs the fixture to the last maturity with the given default
// method and liability cash flows.
func project(t *testing.T, c *Config, liab []float64) *Result {
	t.Helper()
	n := 130
	if liab == nil {
		liab = make([]float64, n)
	}
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: n, LiabilityCashFlow: liab, OpeningCash: 1000, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLoadFixture(t *testing.T) {
	c := load(t)
	if len(c.Bonds) != 4 || c.expenseRate(&c.Bonds[0]) != 0.001 || c.annualDefault(&c.Bonds[0]) != 0.002 || c.DefaultMethod != DefaultHaircut {
		t.Fatalf("unexpected config %+v", c)
	}
	b1 := c.Bonds[0]
	// Matures 2031-08-31: month 67; semiannual coupons in months 67, 61, ..., 1 (2026-02-28).
	if b1.MaturityMonth() != 67 || b1.couponMonths[0] != 1 || len(b1.couponMonths) != 12 {
		t.Fatalf("B1 schedule %v", b1.couponMonths)
	}
	// Last coupon 2025-08-31: five months accrued at the valuation date.
	if !near(b1.AccruedInterest(), 1e6*0.05/12*5, 1e-12) {
		t.Fatalf("B1 accrued %v", b1.AccruedInterest())
	}
	// Bought at a discount: book yield above the coupon.
	if y := b1.BookYield(); y <= 0.05 || y > 0.06 {
		t.Fatalf("B1 book yield %v", y)
	}
	// The market spread reproduces the market value at the valuation date.
	cv := configCurve(c)
	for _, b := range c.Bonds {
		if got := b.dirtyValue(0, b.MarketSpread(), b.Par, cv) - b.AccruedInterest(); !near(got, b.MarketValue, 1e-9) {
			t.Fatalf("%s: market value %v, want %v", b.ID, got, b.MarketValue)
		}
	}
}

// noCosts is a layer setting the holdings' investment expense and default
// rate to 0.
const noCosts = "investment_expense: 0\ndefaults: {rate: 0}\n"

func TestParBondWithoutDefaultsOrExpenses(t *testing.T) {
	c := load(t, noCosts)
	c.Bonds = []Bond{c.Bonds[2]} // B3: par 250,000 at book, 4.5% annual, matures month 29
	r := project(t, c, nil)
	for k := 0; k < 29; k++ {
		if !near(r.NetInvestmentIncome[k], 250000*0.045/12, 1e-9) || !near(r.Amortization[k], 0, 1e-6) {
			t.Fatalf("month %d: NII %v amortization %v", k+1, r.NetInvestmentIncome[k], r.Amortization[k])
		}
	}
	// Coupons on 30 June: months 5, 17, 29; principal in month 29.
	for k := 0; k < 29; k++ {
		want := 0.0
		if k == 4 || k == 16 || k == 28 { // the first includes 7 months accrued at the valuation date
			want = 250000 * 0.045
		}
		if !near(r.Coupons[k], want, 1e-9) {
			t.Fatalf("month %d: coupon %v, want %v", k+1, r.Coupons[k], want)
		}
	}
	if r.Principal[28] != 250000 || r.Par[28] != 0 || r.BookValue[28] != 0 || r.NetInvestmentIncome[29] != 0 {
		t.Fatalf("maturity: principal %v par %v book %v", r.Principal[28], r.Par[28], r.BookValue[28])
	}
}

func TestBookValueReachesPar(t *testing.T) {
	c := load(t, noCosts)
	r := project(t, c, nil)
	for i := range c.Bonds {
		b := &c.Bonds[i]
		one := *c
		one.Bonds = []Bond{*b}
		r := project(t, &one, nil)
		m := b.MaturityMonth() - 1
		// The month before maturity, book value is within one month's
		// amortization of par.
		if !near(r.BookValue[m-1], b.Par, 0.002) {
			t.Fatalf("%s: book value %v the month before maturity, par %v", b.ID, r.BookValue[m-1], b.Par)
		}
		if !near(r.Principal[m], b.Par, 1e-12) {
			t.Fatalf("%s: principal %v", b.ID, r.Principal[m])
		}
	}
	// Over the whole life, income is cash received less what was paid in.
	cash, nii := 0.0, 0.0
	for k := 0; k < r.Len(); k++ {
		cash += r.Coupons[k] + r.Principal[k]
		nii += r.NetInvestmentIncome[k]
	}
	if !near(nii, cash-r.InvestedAssets(-1), 1e-9) {
		t.Fatalf("life income %v, cash less opening invested assets %v", nii, cash-r.InvestedAssets(-1))
	}
}

func TestBalanceRollForward(t *testing.T) {
	for _, method := range []string{DefaultHaircut, DefaultParDecrement} {
		c := load(t)
		c.DefaultMethod = method
		liab := make([]float64, 130)
		for k := range liab {
			liab[k] = 500 - 7*float64(k)
		}
		r := project(t, c, liab)
		for k := 0; k < r.Len(); k++ {
			want := r.TotalAssets(k-1) + r.NetInvestmentIncome[k] + liab[k]
			if !near(r.TotalAssets(k), want, 1e-12) {
				t.Fatalf("%s month %d: assets %v, want %v", method, k+1, r.TotalAssets(k), want)
			}
			// Cash moves by asset cash, expenses and liability cash.
			if k > 0 {
				prev := r.Cash[k-1]
				if !near(r.Cash[k], prev+r.Coupons[k]+r.Principal[k]-r.InvestmentExpenses[k]+liab[k], 1e-12) {
					t.Fatalf("%s month %d: cash does not roll forward", method, k+1)
				}
			}
		}
	}
}

func TestDefaultMethodsGiveTheSameExpectedCash(t *testing.T) {
	c := load(t, "investment_expense: 0\ndefaults: {rate: 0.02}\n")
	hc := project(t, c, nil)
	c.DefaultMethod = DefaultParDecrement
	pd := project(t, c, nil)
	for k := 0; k < hc.Len(); k++ {
		if !near(hc.Coupons[k]+hc.Principal[k], pd.Coupons[k]+pd.Principal[k], 1e-9) {
			t.Fatalf("month %d: haircut cash %v, par decrement cash %v", k+1, hc.Coupons[k]+hc.Principal[k], pd.Coupons[k]+pd.Principal[k])
		}
	}
	// Par decrement shrinks the holdings as it goes; haircut keeps them at
	// contractual par and takes most of the loss at maturity.
	if pd.Par[11] >= hc.Par[11] || hc.Par[11] != c.Bonds[0].Par+c.Bonds[1].Par+c.Bonds[2].Par+c.Bonds[3].Par {
		t.Fatalf("par after a year: par decrement %v, haircut %v", pd.Par[11], hc.Par[11])
	}
	if pd.DefaultLosses[0] <= hc.DefaultLosses[0] {
		t.Fatalf("month 1 losses: par decrement %v, haircut %v", pd.DefaultLosses[0], hc.DefaultLosses[0])
	}
	// The monthly default rate is 1 − 0.98^(1/12).
	q := 1 - math.Pow(0.98, 1.0/12)
	if want := q * (pd.InvestedAssets(-1)); !near(pd.DefaultLosses[0], want, 1e-12) {
		t.Fatalf("par decrement month 1 loss %v, want %v", pd.DefaultLosses[0], want)
	}
}

func TestInvestmentExpense(t *testing.T) {
	c := load(t, "defaults: {rate: 0}\n")
	r := project(t, c, nil)
	if want := 0.001 / 12 * r.OpeningBookValue; !near(r.InvestmentExpenses[0], want, 1e-12) {
		t.Fatalf("month 1 expense %v, want %v", r.InvestmentExpenses[0], want)
	}
	if want := 0.001 / 12 * r.BookValue[5]; !near(r.InvestmentExpenses[6], want, 1e-12) {
		t.Fatalf("month 7 expense %v, want %v", r.InvestmentExpenses[6], want)
	}
}

func TestFloaterResets(t *testing.T) {
	c := load(t, noCosts)
	f := c.Bonds[3] // quarterly, matures 2029-04-30 (month 39); coupons in months 3, 6, ...
	if f.couponMonths[0] != 3 || f.MaturityMonth() != 39 {
		t.Fatalf("F1 schedule %v", f.couponMonths)
	}
	// The current period pays the input rate; the next resets at the end of
	// month 3 on the month-0 3m rate (scenario rows are flat until month 12),
	// and the one after month 12 on the month-12 rate.
	want := []float64{0.0545, 0.040 + 0.012, 0.040 + 0.012, 0.040 + 0.012, 0.045 + 0.012}
	for i, w := range want {
		if !near(f.periodRates[i], w, 1e-12) {
			t.Fatalf("period %d rate %v, want %v", i, f.periodRates[i], w)
		}
	}
	c.Bonds = []Bond{f}
	r := project(t, c, nil)
	if !near(r.Coupons[5], 750000*0.052/4, 1e-12) || !near(r.Coupons[14], 750000*0.057/4, 1e-12) {
		t.Fatalf("coupons %v, %v", r.Coupons[5], r.Coupons[14])
	}
	// Straight-line: the discount accretes evenly over the 39 months.
	if !near(r.Amortization[0], 1000.0/39, 1e-9) || !near(r.BookValue[37], 750000-1000.0/39, 1e-12) {
		t.Fatalf("amortization %v, book value %v", r.Amortization[0], r.BookValue[37])
	}
}

func TestMarketValueMovesWithRates(t *testing.T) {
	c := load(t, "defaults: {rate: 0}\n")
	c.Bonds = []Bond{c.Bonds[1]} // B2, long fixed
	r := project(t, c, nil)
	// Rates rise at month 12, so the market value drops from month 11 to 12
	// by more than the pull to par.
	if r.MarketValue[11] >= r.MarketValue[10] {
		t.Fatalf("market value %v then %v as rates rise", r.MarketValue[10], r.MarketValue[11])
	}
	if m := c.Bonds[0].MaturityMonth(); r.MarketValue[m-1] != 0 {
		t.Fatalf("market value after maturity %v", r.MarketValue[m-1])
	}
}

func TestValuationDateMismatch(t *testing.T) {
	c := load(t)
	if _, err := Project(c, Options{ValuationDate: date("2026-02-28"), Months: 12}); err == nil || !strings.Contains(err.Error(), "differs") {
		t.Fatalf("valuation date mismatch: got %v", err)
	}
}

func TestLoadErrors(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	head := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread\n"
	write("ok.csv", head+"A,fixed,100,100,100,0.05,2,2030-01-31,,\n")
	write("float.csv", head+"F,float,100,100,100,0.05,4,2030-01-31,3m,0.01\n")
	write("matured.csv", head+"A,fixed,100,100,100,0.05,2,2026-01-31,,\n")
	write("badfixed.csv", head+"A,fixed,100,100,100,0.05,3,2030-01-31,3m,\n")
	write("extra.csv", "sector,"+head+"FIN,A,fixed,100,100,100,0.05,2,2030-01-31,,\n")
	write("rated.csv", "rating,"+head+"AA,A,fixed,100,100,100,0.05,2,2030-01-31,,\n")
	write("badrating.csv", "rating,"+head+"AA+,A,fixed,100,100,100,0.05,2,2030-01-31,,\n")
	write("spreads.csv", "rating,years_to_maturity,value\nA,1,0.01\nA,10,0.015\n")
	yaml := func(inforce, extra string) string {
		return "inforce: " + inforce + "\nvaluation_date: \"2026-01-31\"\ninvestment_expense: 0.001\ndefaults: {rate: 0.002, method: haircut}\nstrategy: none\n" + extra
	}
	cases := []struct{ body, want string }{
		{yaml("ok.csv", "strategy: reinvest\n"), "strategy"}, // duplicate key
		{strings.Replace(yaml("ok.csv", ""), "haircut", "recovery", 1), "par_decrement"},
		{strings.Replace(yaml("ok.csv", ""), "0.002", "20", 1), "looks wrong"},
		{yaml("float.csv", ""), "give projection.scenarios.interest"},
		{yaml("matured.csv", ""), "on or before the valuation date"},
		{yaml("badfixed.csv", ""), "frequency"},
		{yaml("badfixed.csv", ""), "leave them blank"},
		{yaml("extra.csv", ""), `unknown column "sector"`},
		{yaml("rated.csv", ""), "give ratings.scheme"},
		{yaml("badrating.csv", "ratings: {scheme: letters}\n"), `rating "AA+" must be AAA, AA, A, BBB, BB, B, CCC or NR (the letters scheme)`},
		{yaml("ok.csv", "ratings: {scheme: moodys}\n"), "letters or naic"},
		{strings.Replace(yaml("ok.csv", "ratings: {scheme: naic}\n"), "method: haircut", "method: haircut, by_rating: {A: 0.001}", 1), `rating A is in neither the naic scheme (1 … 6) nor the commercial mortgage scale (CM1 … CM5)`},
		{yaml("ok.csv", "spreads: {table: spreads.csv}\n"), "give ratings.scheme"},
		{yaml("ok.csv", "ratings: {scheme: letters}\ntemplates: [{name: t, term_years: 5, frequency: 2, rating: A}]\n"), "give a spread, or spreads.table"},
		{yaml("ok.csv", "ratings: {scheme: letters}\nspreads: {table: spreads.csv}\ntemplates: [{name: t, term_years: 5, frequency: 2, rating: BBB}]\n"), "no row for rating BBB"},
		{yaml("ok.csv", "ratings: {scheme: letters}\ntemplates: [{name: t, term_years: 5.1, frequency: 2, rating: A, spread: 0.01}]\n"), "whole number of months"},
		{yaml("ok.csv", "ratings: {scheme: letters}\ntemplates: [{name: t, term_years: 5, frequency: 2, rating: A, spread: 0.01, floating: {index: 3m}}]\n"), "a floater needs the interest rate scenarios: give projection.scenarios.interest"},
		{yaml("ok.csv", "ratings: {scheme: letters}\ntemplates: [{name: t, term_years: 5, frequency: 2, rating: A, spread: 0.01}, {name: t, term_years: 5, frequency: 2, rating: A, spread: 0.01}]\n"), "appears twice"},
	}
	for i, tc := range cases {
		_, err := legacyPool(write("a.yaml", tc.body), LoadOptions{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("case %d: got %v, want %q", i, err, tc.want)
		}
	}
	if _, err := legacyPool(write("a.yaml", yaml("ok.csv", "")), LoadOptions{}); err != nil {
		t.Fatalf("valid config: %v", err)
	}
}

func TestMonthOfAndAddMonths(t *testing.T) {
	v := date("2026-01-31")
	for d, want := range map[string]int{"2026-02-01": 1, "2026-02-28": 1, "2026-03-01": 2, "2026-07-31": 6, "2027-01-31": 12, "2027-02-01": 13} {
		if got := monthOf(v, date(d)); got != want {
			t.Errorf("monthOf %s = %d, want %d", d, got, want)
		}
	}
	if got := addMonths(date("2030-08-31"), -6).Format(yamlx.DateLayout); got != "2030-02-28" {
		t.Errorf("addMonths = %s", got)
	}
}

// TestSlashDates: assets.yaml's valuation_date and a holding's maturity_date
// take YYYY/MM/DD as the projection does, so 2025/12/31 in both files meets.
func TestSlashDates(t *testing.T) {
	dir := t.TempDir()
	head := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread\n"
	if err := os.WriteFile(filepath.Join(dir, "h.csv"), []byte(head+"A,fixed,100,100,100,0.05,2,2030/06/30,,\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "a.yaml")
	body := "inforce: h.csv\nvaluation_date: 2025/12/31\ninvestment_expense: 0.001\ndefaults: {rate: 0.002, method: haircut}\nstrategy: none\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := legacyPool(p, LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	val, err := yamlx.ParseDate("2025/12/31")
	if err != nil {
		t.Fatal(err)
	}
	if !c.ValuationDate.Equal(val) || !c.Bonds[0].Maturity.Equal(date("2030-06-30")) {
		t.Fatalf("valuation %v, maturity %v", c.ValuationDate, c.Bonds[0].Maturity)
	}
	if _, err := Project(c, Options{ValuationDate: val, Months: 12}); err != nil {
		t.Fatalf("projection on 2025/12/31: %v", err)
	}
}

// TestLegacyHeaderCase: the legacy holdings and cash flow files' headers
// match the built-in layouts without regard to case.
func TestLegacyHeaderCase(t *testing.T) {
	bonds, err := ReadBonds(strings.NewReader("Asset_ID,Coupon_Type,PAR,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread\nA,fixed,100,100,100,0.05,2,2030-01-31,,\n"))
	if err != nil || len(bonds) != 1 || bonds[0].ID != "A" || bonds[0].Par != 100 {
		t.Fatalf("bonds %+v, %v", bonds, err)
	}
	if _, err := ReadBonds(strings.NewReader("asset_id,Asset_ID\n")); err == nil || !strings.Contains(err.Error(), `column "asset_id" appears twice`) {
		t.Fatalf("a column twice: %v", err)
	}
	flows, err := ReadExternalCashFlows(strings.NewReader("CashFlow_ID,Month,Principal,Interest\nX,1,10,1\n"), date("2026-01-31"))
	if err != nil || flows["X"] == nil {
		t.Fatalf("flows %v, %v", flows, err)
	}
}

// TestValuationDateMonthEnd (SPEC_G2a): an asset file's valuation_date must be
// the last calendar day of its month, as a projection's must.
func TestValuationDateMonthEnd(t *testing.T) {
	dir := t.TempDir()
	head := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread\n"
	if err := os.WriteFile(filepath.Join(dir, "h.csv"), []byte(head+"A,fixed,100,100,100,0.05,12,2030-06-30,,\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	load := func(date string) error {
		p := filepath.Join(dir, "a.yaml")
		body := "inforce: h.csv\nvaluation_date: \"" + date + "\"\ninvestment_expense: 0.001\ndefaults: {rate: 0.002, method: haircut}\nstrategy: none\n"
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := legacyPool(p, LoadOptions{})
		return err
	}
	const want = "valuation_date 2026-01-15 is not the last day of its month: a projection is valued at a month-end (2026-01-31)"
	if err := load("2026-01-15"); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("2026-01-15: err = %v, want %q", err, want)
	}
	for _, d := range []string{"2026-02-28", "2028-02-29", "2026-04-30", "2026-12-31"} {
		if err := load(d); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}
	for d, end := range map[string]string{"2028-02-28": "2028-02-29", "2026-01-30": "2026-01-31"} {
		if err := load(d); err == nil || !strings.Contains(err.Error(), "a projection is valued at a month-end ("+end+")") {
			t.Errorf("%s: err = %v, want a refusal naming %s", d, err, end)
		}
	}
}
