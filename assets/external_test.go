package assets

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

const (
	b1Row        = "B1,,fixed,1000000,980000,990000,0.05,2,2031-08-31,,,,,,,\n"
	holdingsHead = "asset_id,source,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate,accrued_interest,apply_defaults,cashflow_id\n"
)

// loadExternalFixture writes holdings, cash flows and an assets.yaml (on the three
// trading curves, extra appended) into a folder and loads it.
func loadExternalFixture(holdings, flows, extra string) (*Config, error) {
	dir, err := os.MkdirTemp("", "external")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	td, _ := filepath.Abs("../testdata/assets")
	os.WriteFile(filepath.Join(dir, "holdings.csv"), []byte(holdings), 0o644)
	os.WriteFile(filepath.Join(dir, "flows.csv"), []byte(flows), 0o644)
	body := "inforce: holdings.csv\nvaluation_date: \"2026-01-31\"\ninterest_scenarios: " + filepath.Join(td, "interest_scenarios_trading.yaml") + "\n"
	if !strings.Contains(extra, "investment_expense:") {
		body += "investment_expense: 0.001\n"
	}
	if !strings.Contains(extra, "defaults:") {
		body += "defaults: {rate: 0.002, method: " + methodFor(extra) + "}\n"
	}
	if !strings.Contains(extra, "external_cashflows:") {
		body += "external_cashflows: {file: flows.csv}\n"
	}
	if !strings.Contains(extra, "strategy:") {
		body += "strategy: none\n"
	}
	p := filepath.Join(dir, "assets.yaml")
	os.WriteFile(p, []byte(body+extra), 0o644)
	return legacyPool(p, LoadOptions{})
}

func externalFixture(t *testing.T, holdings, flows, extra string) *Config {
	t.Helper()
	c, err := loadExternalFixture(holdings, flows, extra)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// bondFlows is the long-format cash flows (month form, no header) of a
// calibrated fixed bond: its coupons and its principal at maturity.
func bondFlows(b *Bond, id string, scenario string) string {
	var sb strings.Builder
	for i, u := range b.couponMonths {
		p := 0.0
		if i == len(b.couponMonths)-1 {
			p = b.Par
		}
		fmt.Fprintf(&sb, "%s,%d,%v,%v%s\n", id, u, p, b.Par*b.periodRates[i]/float64(b.Frequency), scenario)
	}
	return sb.String()
}

// b1 is bond B1 of the asset fixture, alone, on the trading curves.
func b1(t *testing.T) *Config {
	t.Helper()
	return b1With(t, "")
}

// b1With is b1 with extra appended (its own investment_expense or defaults
// in place of the fixture's).
func b1With(t *testing.T, extra string) *Config {
	t.Helper()
	return externalFixture(t, holdingsHead+b1Row, "", "external_cashflows: null\n"+extra)
}

// mirror holds B1 and X1, an external asset whose cash flows are B1's.
func mirror(t *testing.T, extra string) *Config {
	t.Helper()
	bond := b1(t).Bonds[0]
	accrued := bond.AccruedInterest()
	x1 := fmt.Sprintf("X1,external,,1000000,980000,990000,,,,,,,,%v,,\n", accrued)
	return externalFixture(t, holdingsHead+b1Row+x1, "cashflow_id,month,principal,interest\n"+bondFlows(&bond, "X1", ""), extra)
}

func TestExternalBookYieldIsTheBondsBookYield(t *testing.T) {
	c := mirror(t, "")
	b, x := &c.Bonds[0], &c.Bonds[1]
	if !x.IsExternal() || b.IsExternal() || x.ext.straight {
		t.Fatalf("sources: B1 %v, X1 %v (straight %v)", b.IsExternal(), x.IsExternal(), x.ext.straight)
	}
	if !near(x.BookYield(), b.BookYield(), 1e-12) || b.BookYield() < 0.05 {
		t.Fatalf("book yield: external %v, bond %v", x.BookYield(), b.BookYield())
	}
	if !near(x.MarketSpread(), b.MarketSpread(), 1e-12) || x.MaturityMonth() != b.MaturityMonth() || x.Par != b.Par {
		t.Fatalf("spread %v vs %v, last month %d vs %d, par %v", x.MarketSpread(), b.MarketSpread(), x.MaturityMonth(), b.MaturityMonth(), x.Par)
	}
	// Accrual spreads each coupon evenly over its period: par × coupon / 12.
	for m, a := range x.ext.accrual {
		if !near(a, 1e6*0.05/12, 1e-12) {
			t.Fatalf("month %d accrual %v", m+1, a)
		}
	}
	if notes := c.ExternalNotes(600); len(notes) != 1 || !strings.Contains(notes[0], "1 assets") {
		t.Fatalf("notes %q", notes)
	}
}

func TestExternalDateAndMonthForms(t *testing.T) {
	row := "X1,external,,300,295,290,,,,,,,,,,\n"
	months := "cashflow_id,month,principal,interest\nX1,1,100,3\nX1,3,100,2\nX1,3,0,0.5\nX1,6,100,1\n"
	// 2026-02-01 is month 1; 2026-04-30 and 2026-04-01 are month 3; 2026-07-31 month 6.
	dates := "cashflow_id,date,principal,interest\nX1,2026-02-01,100,3\nX1,2026-04-30,100,2\nX1,2026-04-01,0,0.5\nX1,2026-07-31,100,1\n"
	a := externalFixture(t, holdingsHead+row, months, "")
	b := externalFixture(t, holdingsHead+row, dates, "")
	wantP, wantI := []float64{100, 0, 100, 0, 0, 100}, []float64{3, 0, 2.5, 0, 0, 1}
	for _, c := range []*Config{a, b} {
		x := c.Bonds[0].ext
		if x.flows.Len() != len(wantP) || x.last != 6 || x.HasScenarios || x.flows.DefaultLoss != nil {
			t.Fatalf("flows %+v", x.flows)
		}
		for m := range wantP {
			if x.flows.Principal[m] != wantP[m] || x.flows.Interest[m] != wantI[m] {
				t.Fatalf("month %d: %v, %v, want %v, %v (missing months are 0, rows add)", m+1, x.flows.Principal[m], x.flows.Interest[m], wantP[m], wantI[m])
			}
		}
		// Accrual: 3 in month 1; 2.5 over months 2-3; 1 over months 4-6.
		acc := []float64{3, 1.25, 1.25, 1.0 / 3, 1.0 / 3, 1.0 / 3}
		for m := range acc {
			if !near(x.accrual[m], acc[m], 1e-15) {
				t.Fatalf("month %d accrual %v, want %v", m+1, x.accrual[m], acc[m])
			}
		}
		if c.Bonds[0].Par != 300 || c.Bonds[0].Maturity.Format(yamlx.DateLayout) != "2026-07-31" {
			t.Fatalf("par %v, last flow month ends %s", c.Bonds[0].Par, c.Bonds[0].Maturity.Format(yamlx.DateLayout))
		}
	}
}

func TestExternalHorizonOverflow(t *testing.T) {
	// A pool's cash flows of no holding are an error (the old single asset
	// file's were a note), so the fixture has none.
	c := externalFixture(t, holdingsHead+"X1,external,,300,300,300,,,,,,,,,,\nX2,external,,100,100,100,,,,,,,,,,\n",
		"cashflow_id,month,principal,interest\nX1,10,100,5\nX1,20,100,5\nX1,30,100,5\nX2,12,100,1\n", "")
	notes := c.ExternalNotes(15)
	if len(notes) != 2 ||
		!strings.Contains(notes[1], "after the 15-month horizon are not projected (book yields and market values still count them): X1 (15 months)") {
		t.Fatalf("notes %q", notes)
	}
	if n := c.ExternalNotes(30); len(n) != 1 {
		t.Fatalf("a 30-month horizon: %q", n)
	}
}

func TestExternalScenarioAlignment(t *testing.T) {
	row := holdingsHead + "X1,external,,100,100,100,,,,,,,,,,\n"
	head := "cashflow_id,month,principal,interest,scenario\n"
	three := head + "X1,12,100,5,1\nX1,12,100,6,2\nX1,6,100,4,3\n"
	c := externalFixture(t, row, three, "")
	if x := c.Bonds[0].ext; !x.HasScenarios || len(x.Paths) != 3 || x.last != 12 {
		t.Fatalf("scenario 1 path: %+v", x)
	}
	c3, err := c.ForScenario(3)
	if err != nil {
		t.Fatal(err)
	}
	if x := c3.Bonds[0].ext; x.last != 6 || c.Bonds[0].ext.last != 12 {
		t.Fatalf("scenario 3 path ends in month %d (scenario 1's in %d)", x.last, c.Bonds[0].ext.last)
	}
	// The market spread is scenario 1's in every scenario.
	if c3.Bonds[0].MarketSpread() != c.Bonds[0].MarketSpread() {
		t.Fatalf("spreads %v and %v", c3.Bonds[0].MarketSpread(), c.Bonds[0].MarketSpread())
	}
	for name, tc := range map[string]struct{ flows, extra, want string }{
		"too few":       {head + "X1,12,100,5,1\nX1,12,100,6,2\n", "", "has 2 scenarios, but"},
		"too many":      {three + "X1,12,100,5,4\n", "", "has scenario 4, but"},
		"mixed":         {three + "X1,12,1,0,\n", "", "mixes rows with and without a scenario"},
		"no scenarios":  {three, "interest_scenarios: none\n", "has a path per scenario, so give projection.scenarios.interest"},
		"zero scenario": {head + "X1,12,100,5,0\n", "", `scenario "0" must be`},
	} {
		_, err := loadExternalFixtureWith(row, tc.flows, tc.extra)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// loadExternalFixtureWith is loadExternalFixture, with no interest rate
// scenarios when extra says interest_scenarios: none.
func loadExternalFixtureWith(holdings, flows, extra string) (*Config, error) {
	if !strings.Contains(extra, "interest_scenarios: none") {
		return loadExternalFixture(holdings, flows, extra)
	}
	dir, err := os.MkdirTemp("", "external")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	os.WriteFile(filepath.Join(dir, "holdings.csv"), []byte(holdings), 0o644)
	os.WriteFile(filepath.Join(dir, "flows.csv"), []byte(flows), 0o644)
	body := "inforce: holdings.csv\nvaluation_date: \"2026-01-31\"\ninvestment_expense: 0.001\n" +
		"defaults: {rate: 0.002, method: haircut}\nexternal_cashflows: {file: flows.csv}\nstrategy: none\n"
	p := filepath.Join(dir, "assets.yaml")
	os.WriteFile(p, []byte(body), 0o644)
	return legacyPool(p, LoadOptions{})
}

func TestExternalStraightLineFallback(t *testing.T) {
	// Book value above the undiscounted flows (no yield above −40% a year
	// reproduces it) and a negative month: both straight-line, with a warning.
	for name, flows := range map[string]string{
		"book too high":  "cashflow_id,month,principal,interest\nX1,12,100,1\n",
		"negative month": "cashflow_id,month,principal,interest\nX1,1,-50,0\nX1,12,150,1\n",
	} {
		c := externalFixture(t, holdingsHead+"X1,external,,100,250,100,,,,,,,,,,\n", flows, "")
		if x := c.Bonds[0]; !x.ext.straight || x.BookYield() != 0 {
			t.Fatalf("%s: straight %v, book yield %v", name, x.ext.straight, x.BookYield())
		}
		if notes := append(c.ExternalNotes(600), c.Warnings...); len(notes) != 2 || !strings.Contains(notes[1], "amortizes straight-line") {
			t.Fatalf("%s: notes %q", name, notes)
		}
	}
}

func TestExternalLoadErrors(t *testing.T) {
	flows := "cashflow_id,month,principal,interest\nX1,12,100,5\n"
	ext := "X1,external,,100,100,100,,,,,,,,,,\n"
	for name, tc := range map[string]struct{ holdings, flows, extra, want string }{
		"bond column on external": {holdingsHead + "X1,external,fixed,100,100,100,,,,,,,,,,\n", flows, "", "coupon_type is for bonds"},
		"external column on bond": {holdingsHead + strings.Replace(b1Row, ",,,,,\n", ",,,,true,\n", 1), flows, "", "apply_defaults is for external rows"},
		"bad source":              {holdingsHead + "X1,vendor,,100,100,100,,,,,,,,,,\n", flows, "", `source "vendor"`},
		"bad apply_defaults":      {holdingsHead + "X1,external,,100,100,100,,,,,,,,,yes,\n", flows, "", `apply_defaults "yes"`},
		"shared id":               {holdingsHead + ext + "X2,external,,100,100,100,,,,,,,,,,X1\n", flows, "", "both use cashflow_id X1"},
		"defaults twice":          {holdingsHead + "X1,external,,100,100,100,,,,,,,,,true,\n", "cashflow_id,month,principal,interest,default_loss\nX1,12,90,5,10\n", "", "model defaults one way"},
		"accrued too big":         {holdingsHead + "X1,external,,100,100,100,,,,,,,,9,,\n", flows, "", "more than the first interest payment"},
		"date and month":          {holdingsHead + ext, "cashflow_id,date,month,principal,interest\n", "", "give one of the columns date"},
		"unknown column":          {holdingsHead + ext, "cashflow_id,month,principal,interest,cusip\n", "", `unknown column "cusip"`},
		"date before valuation":   {holdingsHead + ext, "cashflow_id,date,principal,interest\nX1,2026-01-31,100,5\n", "", "on or before the valuation date"},
		"bad month":               {holdingsHead + ext, "cashflow_id,month,principal,interest\nX1,0,100,5\n", "", `month "0"`},
		"negative loss":           {holdingsHead + ext, "cashflow_id,month,principal,interest,default_loss\nX1,3,100,5,-1\n", "", "default_loss = -1 must not be negative"},
		"no flows":                {holdingsHead + ext, "cashflow_id,month,principal,interest\nX1,3,0,0\n", "", "has no cash flows"},
		"bad spread":              {holdingsHead + "X1,external,,100,100,1e9,,,,,,,,,,\n", flows, "", "no spread"},
	} {
		_, err := loadExternalFixture(tc.holdings, tc.flows, tc.extra)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
	// A file of externals only may leave out the bond columns; a bond row
	// then needs them.
	only := "asset_id,source,par,book_value,market_value\n"
	if _, err := loadExternalFixture(only+"X1,external,100,100,100\n", flows, ""); err != nil {
		t.Errorf("externals only: %v", err)
	}
	if _, err := loadExternalFixture(only+"X1,external,100,100,100\nB1,bond,100,100,100\n", flows, ""); err == nil || !strings.Contains(err.Error(), "a bond row needs the columns") {
		t.Errorf("a bond row in an externals-only layout: %v", err)
	}
	if _, err := loadExternalFixture("asset_id,par,book_value,market_value\nX1,100,100,100\n", flows, ""); err == nil || !strings.Contains(err.Error(), `missing column "coupon_type"`) {
		t.Errorf("no source column: %v", err)
	}
	// A par that is not the file's principal is a warning; the file's is used.
	c := externalFixture(t, holdingsHead+"X1,external,,120,100,100,,,,,,,,,,\n", flows, "")
	if notes := append(c.ExternalNotes(600), c.Warnings...); len(notes) != 2 || !strings.Contains(notes[1], "par 120 is not the 100") || c.Bonds[0].Par != 100 {
		t.Errorf("par warning: %q, par %v", notes, c.Bonds[0].Par)
	}
	if math.IsNaN(c.Bonds[0].BookYield()) {
		t.Error("book yield NaN")
	}
}

// alone returns a copy of c holding only its i-th holding.
func alone(c *Config, i int) *Config {
	cp := *c
	cp.Bonds = []Bond{c.Bonds[i]}
	return &cp
}

// compareResults checks two projections month by month.
func compareResults(t *testing.T, what string, a, b *Result, tol float64) {
	t.Helper()
	cols := map[string][2][]float64{"par": {a.Par, b.Par}, "book": {a.BookValue, b.BookValue}, "accrued": {a.AccruedInterest, b.AccruedInterest},
		"market": {a.MarketValue, b.MarketValue}, "cash": {a.Cash, b.Cash}, "coupons": {a.Coupons, b.Coupons}, "principal": {a.Principal, b.Principal},
		"interest income": {a.InterestIncome, b.InterestIncome}, "amortization": {a.Amortization, b.Amortization},
		"expenses": {a.InvestmentExpenses, b.InvestmentExpenses}, "default losses": {a.DefaultLosses, b.DefaultLosses},
		"income": {a.NetInvestmentIncome, b.NetInvestmentIncome}}
	for name, v := range cols {
		for k := range v[0] {
			if !near(v[0][k], v[1][k], tol) {
				t.Fatalf("%s: month %d %s: %v and %v", what, k+1, name, v[0][k], v[1][k])
			}
		}
	}
}

// TestExternalReproducesTheBond is the central identity: an external asset
// whose cash flows are a fixed bond's reproduces that bond's book value,
// accrued interest, market value, income and cash month by month, in every
// scenario, with and without defaults.
func TestExternalReproducesTheBond(t *testing.T) {
	for _, defaults := range []bool{false, true} {
		c := mirror(t, "defaults: {rate: 0, method: haircut}\n")
		if defaults {
			c = mirror(t, "")
			c.Bonds[1].ext.ApplyDefaults = true // X1 cut by the haircut, as B1
		}
		for sc := 1; sc <= 3; sc++ {
			cs, err := c.ForScenario(sc)
			if err != nil {
				t.Fatal(err)
			}
			if cs.Bonds[1].ext.ApplyDefaults != defaults {
				t.Fatal("ForScenario lost apply_defaults")
			}
			opt := Options{ValuationDate: c.ValuationDate, Months: 80, OpeningCash: 1000, MarketValues: true}
			bond, err := Project(alone(cs, 0), opt)
			if err != nil {
				t.Fatal(err)
			}
			ext, err := Project(alone(cs, 1), opt)
			if err != nil {
				t.Fatal(err)
			}
			what := fmt.Sprintf("scenario %d, defaults %v", sc, defaults)
			compareResults(t, what, bond, ext, 1e-9)
			if bond.OpeningPar != ext.OpeningPar || bond.OpeningBookValue != ext.OpeningBookValue || bond.OpeningAccruedInterest != ext.OpeningAccruedInterest {
				t.Fatalf("%s: opening balances", what)
			}
			if defaults != (sum(ext.DefaultLosses) > 0) {
				t.Fatalf("%s: default losses %v", what, sum(ext.DefaultLosses))
			}
			checkRollForward(t, ext)
		}
	}
}

func sum(xs []float64) float64 {
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s
}

// TestExternalDefaultLoss: a default_loss in the file is written off book
// value and par and is the month's default loss; the cash is the file's.
func TestExternalDefaultLoss(t *testing.T) {
	head := "cashflow_id,month,principal,interest,default_loss\n"
	flows := head + "X1,6,0,3,\nX1,12,40,3,\nX1,18,0,1.8,\nX1,24,50,1.8,10\n"
	c := externalFixture(t, holdingsHead+"X1,external,,100,98,97,,,,,,,,,,\n", flows, "investment_expense: 0\n")
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 30})
	if err != nil {
		t.Fatal(err)
	}
	if r.OpeningPar != 100 || r.DefaultLosses[23] != 10 || sum(r.DefaultLosses) != 10 {
		t.Fatalf("opening par %v, default losses %v", r.OpeningPar, r.DefaultLosses)
	}
	if r.Par[22] != 60 || r.Par[23] != 0 || r.BookValue[23] != 0 || r.Cash[23] != sum(r.Coupons)+sum(r.Principal) || sum(r.Principal) != 90 {
		t.Fatalf("par %v, book %v, cash %v", r.Par[22], r.BookValue[23], r.Cash[23])
	}
	// Life income = cash received − opening book value and accrued.
	if !near(sum(r.NetInvestmentIncome), r.Cash[29]-98, 1e-12) {
		t.Fatalf("life income %v, cash %v", sum(r.NetInvestmentIncome), r.Cash[29])
	}
	checkRollForward(t, r)
}

func TestExternalCannotBeSold(t *testing.T) {
	c := mirror(t, "")
	_, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 12, Strategy: scripted{sales: func(m int, s *State) []Sale {
		if s.Sellable(1) || !s.Sellable(0) {
			t.Fatal("X1 is sellable, or B1 is not")
		}
		return []Sale{{Holding: 1, Fraction: 0.5}}
	}}})
	if err == nil || !strings.Contains(err.Error(), "external asset X1 cannot be sold in this version") {
		t.Fatalf("selling X1: %v", err)
	}
}

const tradingExtra = "ratings: {scheme: letters}\nspreads: {table: %s}\ntransaction_costs_bps: 10\n" +
	"cash: {rate: 0.03, minimum: 50000, minimum_pct: 0.01}\n" +
	"templates:\n  - {name: corp_a_10y,  term_years: 10, frequency: 2, rating: A}\n  - {name: corp_bbb_5y, term_years: 5,  frequency: 2, rating: BBB}\n" +
	"  - {name: corp_aa_30y, term_years: 30, frequency: 2, rating: AA}\n"

// TestStrategiesNeverTradeExternals: with large outflows and rebalancing,
// invest_new_money and target_mix sell and buy around the external assets
// and never trade them; cash still reconciles.
func TestStrategiesNeverTradeExternals(t *testing.T) {
	spreads, _ := filepath.Abs("../testdata/assets/spreads_by_rating_term.csv")
	holdings := holdingsHead +
		"C1,,fixed,1000000,980000,990000,0.0500,2,2031-08-31,,,A,,,,\n" +
		"C2,,fixed,500000,520000,515000,0.0600,2,2036-03-15,,,BBB,,,,\n" +
		"C4,,fixed,800000,790000,770000,0.0550,2,2045-11-15,,,A,,,,\n" +
		"X1,external,,600000,600000,590000,,,,,,A,,,,\n" +
		"X2,external,,400000,410000,405000,,,,,,BBB,,,true,\n"
	var sb strings.Builder
	sb.WriteString("cashflow_id,month,principal,interest,scenario\n")
	for m := 1; m <= 120; m++ {
		bal := 600000 * float64(120-m+1) / 120
		for sc := 1; sc <= 3; sc++ {
			fmt.Fprintf(&sb, "X1,%d,%v,%v,%d\n", m, 5000*(1+0.1*float64(sc-1)*float64(m%2)), bal*0.004, sc)
		}
	}
	// X1 has a path per scenario (faster principal in scenarios 2 and 3,
	// whose principal then adds up to more than its par: a warning); X2 one
	// path, with apply_defaults.
	for m := 6; m <= 96; m += 6 {
		fmt.Fprintf(&sb, "X2,%d,%v,%v,\n", m, 25000.0, 9000.0)
	}
	flows := sb.String()
	strategies := map[string]string{
		"fixed": "strategy: {kind: invest_new_money, weights: {corp_a_10y: 0.5, corp_bbb_5y: 0.3, cash: 0.2}, shortfall: sell_pro_rata, min_trade: 1000}\n",
		"mix": "strategy:\n  kind: target_mix\n  weights: {corp_a_10y: 0.4, corp_bbb_5y: 0.3, corp_aa_30y: 0.3}\n  shortfall: sell_shortest\n  min_trade: 1000\n" +
			"  targets: {short: 0.3, medium: 0.4, long: 0.3}\n  buckets:\n    - {name: short,  term_band: [0, 5],   templates: [corp_bbb_5y]}\n" +
			"    - {name: medium, term_band: [5, 12],  templates: [corp_a_10y]}\n    - {name: long,   term_band: [12, 100], templates: [corp_aa_30y]}\n" +
			"  tolerance: 0.05\n  rebalance_months: 12\n",
	}
	for name, st := range strategies {
		c, err := loadExternalFixture(holdings, flows, fmt.Sprintf(tradingExtra, spreads)+st)
		if err != nil {
			t.Fatal(err)
		}
		liab := make([]float64, 120)
		for k := range liab {
			liab[k] = 20000
			if k >= 36 {
				liab[k] = -60000 // outflows that force sales
			}
		}
		for sc := 1; sc <= 3; sc++ {
			cs, err := c.ForScenario(sc)
			if err != nil {
				t.Fatal(err)
			}
			r, err := Project(cs, Options{ValuationDate: c.ValuationDate, Months: 120, LiabilityCashFlow: liab, OpeningCash: 200000, SnapshotMonths: []int{0, 12}})
			if err != nil {
				t.Fatalf("%s scenario %d: %v", name, sc, err)
			}
			kinds := map[string]int{}
			for _, tr := range r.Trades {
				if strings.HasPrefix(tr.Holding, "X") {
					t.Fatalf("%s scenario %d: traded %s: %+v", name, sc, tr.Holding, tr)
				}
				kinds[tr.Kind+" "+tr.Reason]++
			}
			if kinds["sell shortfall"] == 0 || kinds["buy reinvest"] == 0 || (name == "mix" && kinds["sell rebalance"]+kinds["buy rebalance"] == 0) {
				t.Fatalf("%s scenario %d: trades %v", name, sc, kinds)
			}
			checkCash(t, r)
			if x := r.Snapshots[0].ALM.External; x == nil || !x.Defined() || x.HasVendor {
				t.Fatalf("%s: external ALM %+v", name, x)
			}
			src := map[string]string{}
			for _, h := range r.Snapshots[1].Holdings {
				src[h.ID] = h.Source
			}
			if src["X1"] != SourceExternal || src["C1"] != SourceBond {
				t.Fatalf("snapshot sources %v", src)
			}
		}
	}
}

// TestTargetMixCountsExternalsInT: external assets count in the mix's
// total T at their measure, in no bucket.
func TestTargetMixCountsExternalsInT(t *testing.T) {
	m := &TargetMix{NewMoney{Spec: &StrategySpec{Measure: MeasureMarket, Buckets: []Bucket{{Name: "all", TermHi: math.Inf(1)}}}}}
	b := &Bond{ID: "B", couponMonths: []int{60}}
	s := &State{Cash: 100, Holdings: []Holding{
		{Bond: b, Par: 1000, MarketValue: 900, AccruedInterest: 10},
		{Bond: &Bond{ID: "X", couponMonths: []int{60}}, Par: 500, MarketValue: 480, AccruedInterest: 5, External: &ExternalAsset{}},
	}}
	v, of, total := m.values(s, &Context{Month: 1, CashMinimum: 40})
	if total != 100-40+910+485 || v[0] != 910 || of[0] != 0 || of[1] != -1 {
		t.Fatalf("T %v, bucket %v, of %v", total, v, of)
	}
}

// TestExternalAnalytics: an external holding's PV at the valuation date is
// its market value plus accrued interest, as a bond's; vendor durations are
// reported at the valuation date when every external gives one.
func TestExternalAnalytics(t *testing.T) {
	bond := b1(t).Bonds[0]
	x1 := fmt.Sprintf("X1,external,,1000000,980000,990000,,,,,,,,%v,,\n", bond.AccruedInterest())
	h := strings.Replace(holdingsHead, "cashflow_id", "cashflow_id,vendor_duration", 1)
	c := externalFixture(t, h+strings.Replace(b1Row, "\n", ",\n", 1)+strings.Replace(x1, "\n", ",4.2\n", 1),
		"cashflow_id,month,principal,interest\n"+bondFlows(&bond, "X1", ""), "")
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 24, SnapshotMonths: []int{0, 12}, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	x := r.Snapshots[0].ALM.External
	if x == nil || !near(x.PV, 990000+bond.AccruedInterest(), 1e-12) || !x.HasVendor || x.VendorDuration != 4.2 {
		t.Fatalf("external ALM %+v", x)
	}
	// B1 and X1 are the same cash flows: the external duration is the
	// portfolio's (no cash).
	if a := r.Snapshots[0].ALM.Assets; !near(x.Duration, a.Duration, 1e-12) || r.Snapshots[1].ALM.External.HasVendor {
		t.Fatalf("durations %v and %v", x.Duration, a.Duration)
	}
}
