package assets

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// loadRated is the bond fixture (load) with the holdings rated and given
// their own default rates (ratings and rates by holding, "" for none),
// defaults written as given, as an old single asset file the test writes
// (legacyPool).
func loadRated(t *testing.T, ratings, rates [4]string, defaults string) *Config {
	t.Helper()
	td, _ := filepath.Abs("../testdata/assets")
	raw, err := os.ReadFile(filepath.Join(td, "asset_inforce.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	rows[0] += ",rating,default_rate"
	for i := range 4 {
		rows[i+1] += "," + ratings[i] + "," + rates[i]
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "asset_inforce.csv"), []byte(strings.Join(rows, "\n")+"\n"), 0o644)
	p := filepath.Join(dir, "assets.yaml")
	os.WriteFile(p, []byte("inforce: asset_inforce.csv\nvaluation_date: \"2026-01-31\"\nratings: {scheme: letters}\n"+defaults+
		"interest_scenarios: "+filepath.Join(td, "interest_scenarios.yaml")+"\nstrategy: none\n"), 0o644)
	c, err := legacyPool(p, LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPerAssetDefaultsMatchThePortfolioRate(t *testing.T) {
	for _, method := range []string{DefaultHaircut, DefaultParDecrement} {
		c := load(t)
		c.DefaultMethod = method
		base := project(t, c, nil)
		// Every asset at the portfolio rate, by three routes: its own column,
		// its rating, and the fallback (0.3, used by nobody).
		c = loadRated(t, [4]string{"", "A", "A", "A"}, [4]string{"0.002", "", "", ""},
			"investment_expense: 0.0010\ndefaults: {rate: 0.3, method: "+method+", by_rating: {A: 0.002}}\n")
		r := project(t, c, nil)
		if !same(r.DefaultLosses, base.DefaultLosses) || !same(r.Cash, base.Cash) || !same(r.Par, base.Par) {
			t.Fatalf("%s: per-asset defaults at the portfolio rate moved the projection", method)
		}
	}
}

func TestPerAssetDefaultRates(t *testing.T) {
	c := loadRated(t, [4]string{"", "BBB", "", ""}, [4]string{"", "", "0.05", ""},
		"investment_expense: 0\ndefaults: {rate: 0.002, method: par_decrement, by_rating: {BBB: 0.01}}\n")
	r := project(t, c, nil)
	q := func(a float64) float64 { return 1 - math.Pow(1-a, 1.0/12) }
	b := c.Bonds
	want := q(0.002)*(b[0].BookValue+b[0].AccruedInterest()) + q(0.01)*(b[1].BookValue+b[1].AccruedInterest()) +
		q(0.05)*(b[2].BookValue+b[2].AccruedInterest()) + q(0.002)*(b[3].BookValue+b[3].AccruedInterest())
	if !near(r.DefaultLosses[0], want, 1e-12) {
		t.Fatalf("month 1 losses %v, want %v", r.DefaultLosses[0], want)
	}
}

// spreadTable reads body as a spread table.
func spreadTable(t *testing.T, body string) (*SpreadTable, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "spreads.csv")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadSpreadTable(path, "table")
}

func TestSpreadTable(t *testing.T) {
	st, err := spreadTable(t, "rating,years_to_maturity,value\nA,1,0.010\nA,5,0.012\nA,10,0.016\nBBB,1,0.015\nBBB,5,0.020\nBBB,10,0.025\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		rating string
		term   float64
		want   float64
	}{{"A", 0.5, 0.010}, {"A", 1, 0.010}, {"A", 3, 0.011}, {"A", 7.5, 0.014}, {"A", 30, 0.016}, {"BBB", 10, 0.025}} {
		if got, ok := st.At(tc.rating, tc.term); !ok || !near(got, tc.want, 1e-12) {
			t.Errorf("At(%s, %v) = %v, want %v", tc.rating, tc.term, got, tc.want)
		}
	}
	if _, ok := st.At("BB", 5); ok {
		t.Error("a rating with no row was found")
	}
	const head = "rating,years_to_maturity,value\n"
	for body, want := range map[string]string{
		head + "A+,5,0.01\n":                `rating "A+": it is in none of the letters scheme`,
		head + "A,5,1.5\n":                  "looks wrong",
		head + "A,5,0.01\nA,5,0.02\n":       "twice",
		head + "a,5,0.01\nA,10,0.02\n":      "rating A is given twice (as a and as A)",
		head + "A,-1,0.01\n":                "below 0",
		head + "A,5,x\n":                    "x",
		head + "A,5\n":                      "want 3 cells",
		"term,value\nA,0.01\n":              "a spread table has one row for each rating and years to maturity",
		"rating,value\nA,0.01\n":            "a spread table has one row for each rating and years to maturity",
		"years_to_maturity,value\n5,0.01\n": "a spread table has one row for each rating and years to maturity",
		"rating,sector,years_to_maturity,value\nA,FIN,5,0.01\n": "a spread table has one row for each rating and years to maturity",
		"rating,time_held,value\nA,5,0.01\n":                    "years to maturity",
		"":                                                      "header",
	} {
		if _, err := spreadTable(t, body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// The layout read before spread tables were holdings tables (one line per
// rating, the years across the top) is refused with one message saying
// what the layout is now (EF1b, P4).
func TestSpreadTableOldLayout(t *testing.T) {
	const want = "spreads.table "
	const says = "this file has one line for each rating with the years across the top, a layout that is no longer read: " +
		"a spread table has one row for each rating and years to maturity (the columns rating, years_to_maturity or tenor, and value, the value the annual spread as a decimal)"
	for _, body := range []string{"rating,1,5,10\nA,0.010,0.012,0.016\n", "Rating, 1 ,5\nA,0.010,0.012\n", "rating,5\nA,0.01\n"} {
		_, err := spreadTable(t, body)
		if err == nil || !strings.HasPrefix(err.Error(), want) || !strings.HasSuffix(err.Error(), says) || strings.Contains(err.Error(), "\n") {
			t.Errorf("%q: got %v", body, err)
		}
	}
}

// oldAt is the lookup as it stood before spread tables were holdings
// tables (main at ff4aef7, SpreadTable.At over one line per rating): flat
// at or before the first term and at or past the last, linear between.
func oldAt(terms, row []float64, x float64) float64 {
	n := len(terms)
	if x <= terms[0] {
		return row[0]
	}
	if x >= terms[n-1] {
		return row[n-1]
	}
	k := 1
	for terms[k] < x {
		k++
	}
	w := (x - terms[k-1]) / (terms[k] - terms[k-1])
	return (1-w)*row[k-1] + w*row[k]
}

// A spread table read through the holdings table reader answers exactly
// as the old reader's did for the same data (EF1b, P3): rows out of order,
// a rating with one row, a lookup below the first row, past the last,
// exactly on a row and between rows; letters, NAIC and commercial mortgage
// rows sharing one table, a rating in any case, the header in any case.
func TestSpreadTableAsBefore(t *testing.T) {
	st, err := spreadTable(t, "Rating,Years_To_Maturity,Value\n"+
		"BBB,30,0.0190\nBBB,1,0.0120\nBBB,10,0.0175\nBBB,5,0.0150\n"+ // out of order
		"aa,7,0.0065\n"+ // one row, lower case
		"A,1,0.0070\nA,5,0.0090\nA,10,0.0110\nA,30,0.0125\n"+
		"2,2,0.011\n2,20,0.019\nCM3,3,0.02\nCM3,12,0.03\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"AA", "A", "BBB", "2", "CM3"}; !slices.Equal(st.Ratings, want) {
		t.Errorf("ratings %q, want %q", st.Ratings, want)
	}
	old := map[string][2][]float64{
		"BBB": {{1, 5, 10, 30}, {0.0120, 0.0150, 0.0175, 0.0190}},
		"AA":  {{7}, {0.0065}},
		"A":   {{1, 5, 10, 30}, {0.0070, 0.0090, 0.0110, 0.0125}},
		"2":   {{2, 20}, {0.011, 0.019}},
		"CM3": {{3, 12}, {0.02, 0.03}},
	}
	for rating, o := range old {
		for _, x := range []float64{0, 0.25, 1, 1.0 / 12, 2, 3, 37.0 / 12, 5, 7, 7.5, 119.0 / 12, 10, 12, 20, 29.99, 30, 31, 100} {
			got, ok := st.At(rating, x)
			if want := oldAt(o[0], o[1], x); !ok || got != want {
				t.Errorf("At(%s, %v) = %v, %v; the old reader gave %v", rating, x, got, ok, want)
			}
		}
	}
	for _, rating := range []string{"AAA", "BB", "1", "CM1", "aa", ""} {
		if got, ok := st.At(rating, 5); ok || got != 0 {
			t.Errorf("At(%s, 5) = %v, %v; a rating with no rows reads 0, false", rating, got, ok)
		}
	}
}

// tradingFixture writes a config with templates and a spread table next to
// the asset test fixture's files.
func tradingFixture(t *testing.T, extra string) *Config {
	t.Helper()
	c, err := loadTrading(extra)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// tradingFixtureRaw is tradingFixture with extra giving the defaults block
// (loadTradingRaw).
func tradingFixtureRaw(t *testing.T, extra string) *Config {
	t.Helper()
	c, err := loadTradingRaw(extra)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// methodFor is the default method of a test fixture: haircut, unless extra
// gives a strategy that may sell (anything but none and invest_new_money
// with shortfall: borrow), which needs par_decrement.
func methodFor(extra string) string {
	holds := strings.Contains(extra, "kind: none") || strings.Contains(extra, "shortfall: borrow") && !strings.Contains(extra, "target_mix") && !strings.Contains(extra, "beyond_limit")
	if strings.Contains(extra, "strategy:") && !holds {
		return DefaultParDecrement
	}
	return DefaultHaircut
}

func loadTrading(extra string) (*Config, error) {
	return loadTradingRaw("defaults: {rate: 0.002, method: " + methodFor(extra) + ", by_rating: {A: 0.0005, BBB: 0.0015}}\n" + extra)
}

// loadTradingRaw is loadTrading with extra giving the defaults block.
func loadTradingRaw(extra string) (*Config, error) {
	dir, err := os.MkdirTemp("", "assets")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	os.WriteFile(filepath.Join(dir, "spreads.csv"), []byte("rating,years_to_maturity,value\nAAA,1,0.004\nAAA,5,0.005\nAAA,10,0.006\nA,1,0.010\nA,5,0.012\nA,10,0.016\nBBB,1,0.015\nBBB,5,0.020\nBBB,10,0.025\n"), 0o644)
	td, _ := filepath.Abs("../testdata/assets")
	expense := "investment_expense: 0.001\n"
	if strings.Contains(extra, "investment_expense:") {
		expense = ""
	}
	body := "inforce: " + filepath.Join(td, "asset_inforce.csv") + "\nvaluation_date: \"2026-01-31\"\n" + expense +
		"interest_scenarios: " + filepath.Join(td, "interest_scenarios.yaml") + "\n" +
		"ratings: {scheme: letters}\nspreads: {table: spreads.csv}\n" +
		"templates:\n  - {name: corp_a_10y, term_years: 10, frequency: 2, rating: A}\n  - {name: corp_bbb_5y, term_years: 5, frequency: 2, rating: BBB}\n" +
		"  - {name: float_3m_5y, term_years: 5, frequency: 4, rating: A, floating: {index: 3m}}\n  - {name: aaa_2y, term_years: 2, frequency: 1, rating: AAA, spread: 0.003}\n" + extra
	if !strings.Contains(extra, "strategy:") {
		body += "strategy: none\n"
	} else if !strings.HasPrefix(extra, "cash:") && !strings.Contains(extra, "\ncash:") {
		body += "cash: {borrowing_rate: 0.06}\n" // a trading strategy needs a borrowing rate
	}
	p := filepath.Join(dir, "assets.yaml")
	os.WriteFile(p, []byte(body), 0o644)
	return legacyPool(p, LoadOptions{})
}

func TestTemplateBondAtPar(t *testing.T) {
	c := tradingFixture(t, "")
	cv := configCurve(c)
	for _, tp := range c.Templates {
		for _, month := range []int{0, 7, 30} {
			b := tp.Bond(month, cv, c.Spreads)
			b.Par, b.BookValue, b.MarketValue = 1e6, 1e6, 1e6
			if err := b.calibrateAt(month, cv); err != nil {
				t.Fatalf("%s at %d: %v", tp.Name, month, err)
			}
			// Priced at par at the purchase spread: the market spread is the
			// table's (or the template's own).
			spread := tp.spread(c.Spreads, month)
			if b.mvSpread != spread || b.marketSpread(month) != spread {
				t.Fatalf("%s at %d: market spread %v, purchase spread %v", tp.Name, month, b.mvSpread, spread)
			}
			if got := b.dirtyValue(month, spread, b.Par, cv); !near(got, 1e6, 1e-12) {
				t.Fatalf("%s at %d: priced %v at the purchase spread, want par", tp.Name, month, got)
			}
			if b.MaturityMonth() != month+tp.TermMonths || b.couponMonths[0] != month+12/tp.Frequency {
				t.Fatalf("%s at %d: schedule %v", tp.Name, month, b.couponMonths)
			}
			// A fixed coupon is the par yield at curve + spread: f (1 − D_n) / Σ D_k.
			sum, dn := 0.0, 0.0
			for m := month + 12/tp.Frequency; m <= month+tp.TermMonths; m += 12 / tp.Frequency {
				dn = math.Pow(1+cv.Rate(month, m-month)+spread, -float64(m-month)/12)
				sum += dn
			}
			if want := float64(tp.Frequency) * (1 - dn) / sum; !tp.Floating && !near(b.CouponRate, want, 1e-12) {
				t.Fatalf("%s at %d: coupon %v, want the par yield %v", tp.Name, month, b.CouponRate, want)
			}
			// A floater's first coupon is the index today + its margin.
			if tp.Floating && !near(b.CouponRate, cv.Rate(month, tp.IndexMonths)+b.Spread, 1e-15) {
				t.Fatalf("%s at %d: coupon %v, margin %v", tp.Name, month, b.CouponRate, b.Spread)
			}
			// At par, a fixed bond's book yield is its coupon: no amortization.
			if !tp.Floating && !near(b.bookYield, b.CouponRate/12, 1e-12) {
				t.Fatalf("%s: book yield %v, coupon %v", tp.Name, b.bookYield*12, b.CouponRate)
			}
		}
	}
	// The spread table interpolates in the term: 5y A is 0.012; 10y A 0.016.
	if s := c.Templates[0].spread(c.Spreads, 0); s != 0.016 {
		t.Fatalf("corp_a_10y spread %v", s)
	}
	if s := c.Templates[3].spread(c.Spreads, 0); s != 0.003 {
		t.Fatalf("aaa_2y spread %v, want its own", s)
	}
	// After purchase a template bond is repriced from the table at its
	// remaining term: corp_a_10y bought at month 0 discounts at the 5y A
	// spread (0.012) once 5 years are left; aaa_2y keeps its own spread.
	b := c.Templates[0].Bond(0, cv, c.Spreads)
	if s := b.marketSpread(60); !near(s, 0.012, 1e-15) {
		t.Fatalf("corp_a_10y at 5 years left: spread %v, want 0.012", s)
	}
	if s := c.Templates[3].Bond(0, cv, c.Spreads); s.marketSpread(12) != 0.003 {
		t.Fatalf("aaa_2y repriced off its own spread: %v", s.marketSpread(12))
	}
}

func TestTenorSpreadDeclaredBetweenRows(t *testing.T) {
	for _, tc := range []struct {
		comment string
		want    float64
	}{
		{"", .02},
		{"# actuarigo table: 1\n# between rows: step\n", .01},
	} {
		p := filepath.Join(t.TempDir(), "spread.csv")
		if err := os.WriteFile(p, []byte(tc.comment+"rating,tenor,value\nA,1y,0.01\nA,3y,0.03\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := LoadSpreadTable(p, "table")
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := s.At("A", 2); !ok || got != tc.want {
			t.Errorf("header %q: at 2 years = %g, present %t, want %g", tc.comment, got, ok, tc.want)
		}
	}
}
