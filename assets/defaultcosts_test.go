package assets

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// costsFixture writes a legacy asset file over holdings (a CSV body) on a
// flat 4% curve, with defaults (the block's YAML, its tables named by
// their shipped paths through {el}, {dg} and {cols}) and extra keys, and
// loads it.
func costsFixture(t *testing.T, holdings, defaults, extra string) (*Config, error) {
	t.Helper()
	dir := t.TempDir()
	abs, err := filepath.Abs(ddTables)
	if err != nil {
		t.Fatal(err)
	}
	defaults = strings.NewReplacer("{el}", filepath.Join(abs, "dd_sr_unsecured_expected_loss.csv"),
		"{dg}", filepath.Join(abs, "dd_sr_unsecured_downgrade.csv"), "{cols}", filepath.Join(abs, "dd_rating_columns.csv")).Replace(defaults)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("holdings.csv", holdings)
	write("rates.csv", "scenario,time,1y,30y\n1,0,0.04,0.04\n1,240,0.04,0.04\n")
	write("rates.yaml", "name: flat\nfile: {path: rates.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 1y, column: 1y}\n  - {tenor: 30y, column: 30y}\n")
	body := "inforce: holdings.csv\nvaluation_date: \"2026-12-31\"\ninvestment_expense: 0\ninterest_scenarios: rates.yaml\nratings: {scheme: letters}\n" + defaults + "\n" + extra
	if !strings.Contains(extra, "strategy:") {
		body += "strategy: none\n"
	}
	write("assets.yaml", body)
	return LoadConfig(filepath.Join(dir, "assets.yaml"))
}

const (
	costsHeader = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate\n"
	shippedBoth = "defaults: {method: nominal_by_year, expected_loss_table: {el}, downgrade_table: {dg}, rating_columns: {cols}}"
)

func TestDefaultCostsRejectTwoIndexes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "costs.csv")
	body := "rating,projection_year,wal_at_valuation,rate\nBBB,1,1,0.001\nBBB,1,3,0.002\nBBB,2,1,0.003\nBBB,2,3,0.004\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, errs := loadDefaultCosts(&defaultsFile{ExpectedLossTable: &path}, DefaultNominalByYear, func(path string) string { return path })
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "give one index column for default costs") {
		t.Fatalf("expected a default-cost index error, got %v", errs)
	}
}

// bmaNominal and bmaCash are the workbook's Simplified Example, method 1.B,
// held to maturity (EB1b §5, rows 46 to 49): the outstanding nominal at the
// end of each year 1 to 10 and the year's cash flow, per 1,000 of nominal.
var (
	bmaNominal = []float64{997.200000, 993.809610, 989.834641, 985.281938, 980.651508, 975.650776, 971.650608, 966.113291, 961.089852, 956.861056}
	bmaCash    = []float64{49.860000, 49.690480, 49.491732, 49.264097, 49.032575, 48.782539, 48.582530, 48.305665, 48.054493, 1004.704109}
)

// price6 is a 5% annual bond's price per 1 of nominal with years left, at
// a 6% annual yield (the flat 4% spot curve plus a 2% spread).
func price6(years int) float64 {
	p := 0.0
	for k := 1; k <= years; k++ {
		p += 0.05 / math.Pow(1.06, float64(k))
	}
	return p + 1/math.Pow(1.06, float64(years))
}

// TestBMAExampleOneB is the BMA Simplified Example's method 1.B (EB1b §5):
// one BBB bond, 10 years, 5% paid annually, nominal 1,000, the two shipped
// tables at downgrade share 1.
func TestBMAExampleOneB(t *testing.T) {
	holdings := costsHeader + fmt.Sprintf("BBB10,fixed,1000,1000,%.10f,0.05,1,2036-12-31,,,BBB,\n", 1000*price6(10))
	c, err := costsFixture(t, holdings, strings.Replace(shippedBoth, ", rating_columns: {cols}", ", downgrade_share: 1", 1), "")
	if err != nil {
		t.Fatal(err)
	}
	if c.DefaultMethod != DefaultNominalByYear || c.DefaultCosts == nil {
		t.Fatalf("method %q, costs %v", c.DefaultMethod, c.DefaultCosts)
	}
	// The rates for each year, to two places of a percent.
	wantRates := []float64{0.28, 0.34, 0.40, 0.46, 0.47, 0.51, 0.41, 0.57, 0.52, 0.44}
	for y, q := range c.DefaultCosts.AnnualRates("BBB", 10) {
		if got := math.Round(q*1e4) / 100; math.Abs(got-wantRates[y]) > 1e-9 {
			t.Errorf("year %d rate %.4f%%, want %.2f%%", y+1, q*100, wantRates[y])
		}
	}
	r := project(t, c, nil)
	nominal, cash := bmaNominal, bmaCash
	for y := 1; y <= 10; y++ {
		got := 0.0
		for m := 12 * (y - 1); m < 12*y; m++ {
			got += r.Coupons[m] + r.Principal[m]
		}
		if y < 10 && math.Abs(r.Par[12*y-1]-nominal[y-1]) > 1e-5 {
			t.Errorf("year %d: outstanding nominal %.6f, want %.6f", y, r.Par[12*y-1], nominal[y-1])
		}
		if math.Abs(got-cash[y-1]) > 1e-5 {
			t.Errorf("year %d: cash flow %.6f, want %.6f", y, got, cash[y-1])
		}
		t.Logf("year %2d: nominal %.6f, cash flow %.6f", y, r.Par[12*y-1], got)
	}
	t.Logf("market value at month 60 %.6f", r.MarketValue[59])
	if sold := r.MarketValue[59] + cash[4]; math.Abs(sold-988.375474) > 1e-5 {
		t.Errorf("sold at the end of year 5: the year's cash flow %.6f, want 988.375474", sold)
	}
	// Sold at the end of year 5: the market value of what is left.
	if got := r.MarketValue[59]; math.Abs(got-939.342899) > 1e-5 {
		t.Errorf("market value after the year-5 coupon %.6f, want 939.342899 (price %.6f per 100)", got, 100*got/r.Par[59])
	}
	if p := 100 * price6(5); math.Abs(p-95.787636) > 1e-6 {
		t.Errorf("price at 6%% %.6f, want 95.787636", p)
	}
	// The write-down is the month's default loss: the nominal written off
	// (1,000 less the last year's 956.861056) and, as under par_decrement,
	// the accrued interest written off with it, less than a year's coupon on
	// the nominal lost.
	loss := 0.0
	for _, l := range r.DefaultLosses[:120] {
		loss += l
	}
	if off := 1000 - 956.861056; loss <= off || loss >= off*1.05 {
		t.Errorf("default losses %.6f, want the nominal written off %.6f and its accrued interest", loss, off)
	}
}

// TestDefaultCostShare: the downgrade share multiplies the downgrade table
// only, each rate rounded to a whole basis point, halves up (P6); the
// expected loss is never scaled.
func TestDefaultCostShare(t *testing.T) {
	bbb := []float64{0.0017, 0.0018, 0.0018, 0.0018, 0.0018, 0.0018, 0.0017, 0.0017, 0.0017, 0.0016}
	want := []float64{10, 11, 11, 11, 11, 11, 10, 10, 10, 10}
	for y, g := range bbb {
		if got := phaseIn(g, 0.6) * 1e4; math.Abs(got-want[y]) > 1e-9 {
			t.Errorf("BBB year %d: %v bps at 0.6 is %v, want %v", y+1, g*1e4, got, want[y])
		}
	}
	if got := phaseIn(0.0005, 0.5); got != 0.0003 {
		t.Errorf("AA year 5: 5 bps at 0.5 is %v, want 0.0003 (2.5 rounds up)", got)
	}
	if got := phaseIn(0.0015, 0.7); got != 0.0011 {
		t.Errorf("15 bps at 0.7 is %v, want 0.0011 (10.5 rounds up)", got)
	}
	holdings := costsHeader + "B1,fixed,1000,1000,1000,0.05,1,2036-12-31,,,BBB,\n"
	c, err := costsFixture(t, holdings, strings.Replace(shippedBoth, "{cols}}", "{cols}, downgrade_share: 0.6}", 1), "")
	if err != nil {
		t.Fatal(err)
	}
	// The year-1 rate is the year-1 cost; the costs are 21, 24, 27, 30, 32,
	// 34, 34, 36, 37, 38 basis points.
	costs := []float64{21, 24, 27, 30, 32, 34, 34, 36, 37, 38}
	rates := c.DefaultCosts.AnnualRates("BBB", 10)
	prev := 1.0
	for y := range costs {
		share := math.Pow(1-costs[y]/1e4, float64(y+1))
		if q := 1 - share/prev; math.Abs(rates[y]-q) > 1e-12 {
			t.Errorf("year %d at share 0.6: rate %v, want %v (cost %v bps)", y+1, rates[y], q, costs[y])
		}
		prev = share
	}
}

// TestDefaultCostYears: year 25 reads year 20; a holding at the valuation
// date reads the projection year whatever its purchase date (EF P1); a bond
// bought during the projection reads the tables from its purchase, its
// first twelve months held their year 1 (EF D1, P2).
func TestDefaultCostYears(t *testing.T) {
	holdings := costsHeader + "B1,fixed,1000,1000,1000,0.05,1,2036-12-31,,,BBB,\n"
	c, err := costsFixture(t, holdings, shippedBoth, "")
	if err != nil {
		t.Fatal(err)
	}
	k := c.DefaultCosts
	c20 := 0.0028 + 0.0016 // BBB's year 20 cost (the 10 to 20 row)
	if q := k.AnnualRates("BBB", 25)[24]; math.Abs(q-c20) > 1e-12 {
		t.Errorf("year 25 rate %v, want year 20's cost %v", q, c20)
	}
	year := func(y int) float64 { return k.monthlyAt("BBB", 12*(y-1)+1) }
	if year(1) == year(2) || year(1) == year(9) {
		t.Fatal("the fixture's years 1, 2 and 9 do not differ")
	}
	// Bought at the end of month 100: held from month 101, so months 101 to
	// 112 are its year 1 and month 113 starts its year 2. (Month 100, which
	// a projection never steps it in, reads year 1 too.)
	bought := c.Bonds[0]
	bought.purchased = 100
	h := Holding{Bond: &bought}
	for _, tc := range []struct{ month, year int }{{100, 1}, {101, 1}, {112, 1}, {113, 2}, {124, 2}, {125, 3}} {
		if got := c.scaledDefault(&h, tc.month); got != year(tc.year) {
			t.Errorf("a bond bought in month 100 reads %v in month %d, want its year %d's %v", got, tc.month, tc.year, year(tc.year))
		}
	}
	old := c.Bonds[0]
	old.setPurchaseDate(time.Date(2021, 12, 31, 0, 0, 0, 0, time.UTC))
	h = Holding{Bond: &old}
	if got := c.scaledDefault(&h, 1); got != year(1) {
		t.Errorf("a holding bought five years before the valuation date reads %v in month 1, want year 1's %v", got, year(1))
	}
	if got := c.scaledDefault(&h, 100); got != year(9) {
		t.Errorf("a holding at the valuation date reads %v in month 100, want projection year 9's %v", got, year(9))
	}
}

// TestDefaultCostFromPurchase is EF1a's benchmark: on a level curve, a
// ten-year BBB bullet bought at par in projection month 60 loses over its
// life exactly what the same bond held from the valuation date loses under
// the workbook's Simplified Example, method 1.B (TestBMAExampleOneB): the
// same outstanding nominal at the end of each of its years and the same
// cash flow in each. (Reading the projection year, it would start on the
// tables' year 6.)
func TestDefaultCostFromPurchase(t *testing.T) {
	holdings := costsHeader + fmt.Sprintf("BBB10,fixed,1000,1000,%.10f,0.05,1,2036-12-31,,,BBB,\n", 1000*price6(10))
	// The template's 1% spread on the flat 4% curve is a 5% annual coupon
	// at par: the held bond's.
	c, err := costsFixture(t, holdings, strings.Replace(shippedBoth, ", rating_columns: {cols}", ", downgrade_share: 1", 1),
		"templates: [{name: bbb10, term_years: 10, frequency: 1, rating: BBB, spread: 0.01}]\n")
	if err != nil {
		t.Fatal(err)
	}
	const at, life = 60, 120
	held := runWith(t, c, at+life, 1000, NoTrades{})
	both := runWith(t, c, at+life, 1000, scripted{purchases: func(month int, _ *State) []Purchase {
		if month != at {
			return nil
		}
		return []Purchase{buy(c, 0, at, 1000)}
	}})
	if len(both.Trades) != 1 || both.Trades[0].Month != at || both.Trades[0].Par != 1000 {
		t.Fatalf("trades %+v, want one purchase of 1,000 in month %d", both.Trades, at)
	}
	// The bought bond alone: the portfolio with it less the portfolio
	// without, k months after its purchase (from 1).
	par := func(k int) float64 { return both.Par[at+k-1] - held.Par[at+k-1] }
	flow := func(r *Result, m int) float64 { return r.Coupons[m-1] + r.Principal[m-1] }
	for k := 1; k <= life; k++ {
		if k < life && !near(par(k), held.Par[k-1], 1e-9) {
			t.Errorf("month %d held: nominal %.9f, want the holding's %.9f in projection month %d", k, par(k), held.Par[k-1], k)
		}
		if got, want := flow(both, at+k)-flow(held, at+k), flow(held, k); !near(got, want, 1e-9) {
			t.Errorf("month %d held: cash flow %.9f, want the holding's %.9f in projection month %d", k, got, want, k)
		}
	}
	// The workbook's figures, as the holding's.
	for y := 1; y <= 10; y++ {
		got := 0.0
		for k := 12*(y-1) + 1; k <= 12*y; k++ {
			got += flow(both, at+k) - flow(held, at+k)
		}
		if y < 10 && math.Abs(par(12*y)-bmaNominal[y-1]) > 1e-5 {
			t.Errorf("year %d held: outstanding nominal %.6f, want %.6f", y, par(12*y), bmaNominal[y-1])
		}
		if math.Abs(got-bmaCash[y-1]) > 1e-5 {
			t.Errorf("year %d held: cash flow %.6f, want %.6f", y, got, bmaCash[y-1])
		}
	}
}

// TestDefaultCostRatings: NAIC 2 and CM2 read BBB, NR and the blank rating
// B (P5); a rating with neither a row of the reading nor of its own is an
// error naming the rating and the file.
func TestDefaultCostRatings(t *testing.T) {
	holdings := costsHeader + "B1,fixed,1000,1000,1000,0.05,1,2036-12-31,,,BBB,\n"
	c, err := costsFixture(t, holdings, shippedBoth, "")
	if err != nil {
		t.Fatal(err)
	}
	k := c.DefaultCosts
	same := func(a, b string) {
		t.Helper()
		x, y := k.AnnualRates(a, 20), k.AnnualRates(b, 20)
		if x == nil || y == nil || fmt.Sprint(x) != fmt.Sprint(y) {
			t.Errorf("rating %q reads %v, want %q's %v", a, x, b, y)
		}
	}
	same("2", "BBB")
	same("CM2", "BBB")
	if fmt.Sprint(k.AnnualRates("6", 3)) == fmt.Sprint(k.AnnualRates("CCC", 3)) {
		t.Error("NAIC 6 reads CCC, want CC/C")
	}
	same("NR", "B")
	same("", "B")
	// Without the reading, NR has no row of its own.
	nr := costsHeader + "B1,fixed,1000,1000,1000,0.05,1,2036-12-31,,,NR,\n"
	_, err = costsFixture(t, nr, strings.Replace(shippedBoth, ", rating_columns: {cols}", "", 1), "")
	if err == nil || !strings.Contains(err.Error(), "rating NR has no row in") || !strings.Contains(err.Error(), "dd_sr_unsecured_expected_loss.csv") {
		t.Errorf("NR without rating_columns: %v", err)
	}
}

// TestDefaultCostOwnRates: a holding's own default_rate wins unless
// replaces_holding_rates, which the load counts.
func TestDefaultCostOwnRates(t *testing.T) {
	holdings := costsHeader + "B1,fixed,1000,1000,1000,0.05,1,2036-12-31,,,BBB,0.01\nB2,fixed,1000,1000,1000,0.05,1,2036-12-31,,,BBB,\n"
	off, err := costsFixture(t, holdings, shippedBoth, "")
	if err != nil {
		t.Fatal(err)
	}
	on, err := costsFixture(t, holdings, strings.Replace(shippedBoth, "{cols}}", "{cols}, replaces_holding_rates: true}", 1), "")
	if err != nil {
		t.Fatal(err)
	}
	if off.costsOf(&off.Bonds[0]) != nil || off.costsOf(&off.Bonds[1]) == nil {
		t.Error("off: the holding with its own rate reads the tables, or the other does not")
	}
	if on.costsOf(&on.Bonds[0]) == nil {
		t.Error("on: the holding with its own rate does not read the tables")
	}
	note := "1 holding carries its own default rate; the default cost tables are used instead"
	if !strings.Contains(strings.Join(on.Warnings, "\n"), note) || strings.Contains(strings.Join(off.Warnings, "\n"), note) {
		t.Errorf("warnings on %q, off %q", on.Warnings, off.Warnings)
	}
	ro, rn := project(t, off, nil), project(t, on, nil)
	// Off, B1 writes down at its own 1%: month 1's loss is its q × 1,000
	// beside B2's table rate.
	q := 1 - math.Pow(1-0.01, 1.0/12)
	tab := off.DefaultCosts.monthlyAt("BBB", 1)
	if !near(ro.DefaultLosses[0], (q+tab)*1000, 1e-9) || !near(rn.DefaultLosses[0], 2*tab*1000, 1e-9) {
		t.Errorf("month 1 losses off %v on %v, want %v and %v", ro.DefaultLosses[0], rn.DefaultLosses[0], (q+tab)*1000, 2*tab*1000)
	}
}

// TestDefaultCostExternalAndSelling: the method loads with a strategy that
// sells (sell_pro_rata), and an external asset with apply_defaults is cut
// by the survival the tables' monthly rates build; one without keeps its
// vendor's flows.
func TestDefaultCostExternalAndSelling(t *testing.T) {
	src, err := os.ReadFile("../testdata/assets/assets_external.yaml")
	if err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs(ddTables)
	td, _ := filepath.Abs("../testdata/assets")
	body := string(src)
	old := "defaults: {method: par_decrement, rate: 0.0020, by_rating: {AAA: 0.0001, AA: 0.0002, A: 0.0005, BBB: 0.0015, BB: 0.0060}}"
	if !strings.Contains(body, old) || !strings.Contains(body, "shortfall: sell_pro_rata") {
		t.Fatal("the fixture's defaults or strategy moved")
	}
	load := func(defaults string) *Config {
		t.Helper()
		b := strings.Replace(body, old, defaults, 1)
		for _, k := range []string{"inforce: ", "external_cashflows: {file: ", "interest_scenarios: ", "spreads: {table: "} {
			b = strings.Replace(b, k, k+td+"/", 1)
		}
		p := filepath.Join(t.TempDir(), "assets.yaml")
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
		c, err := LoadConfig(p)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	// One holding on its own, held: its cash received by month.
	flows := func(c *Config, id string) []float64 {
		t.Helper()
		cp := *c
		cp.Bonds = nil
		for _, b := range c.Bonds {
			if b.ID == id {
				cp.Bonds = append(cp.Bonds, b)
			}
		}
		r, err := Project(&cp, Options{ValuationDate: c.ValuationDate, Months: 24, Strategy: NoTrades{}})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]float64, 24)
		for m := range out {
			out[m] = r.Coupons[m] + r.Principal[m]
		}
		return out
	}
	tables := fmt.Sprintf("defaults: {method: nominal_by_year, expected_loss_table: %s, downgrade_table: %s, rating_columns: %s}",
		filepath.Join(abs, "dd_sr_unsecured_expected_loss.csv"), filepath.Join(abs, "dd_sr_unsecured_downgrade.csv"), filepath.Join(abs, "dd_rating_columns.csv"))
	nominal, none := load(tables), load("defaults: {method: par_decrement, rate: 0}")
	if !nominal.Strategy.sells() {
		t.Fatal("the fixture's strategy does not sell")
	}
	k := nominal.DefaultCosts
	cut, held := flows(nominal, "PP1"), flows(none, "PP1")
	surv := 1.0
	for m := range 24 {
		surv *= 1 - k.monthlyAt("BBB", m+1)
		if !near(cut[m], held[m]*surv, 1e-9*max(1, held[m])) {
			t.Errorf("PP1 month %d: received %v, want the vendor's %v × survival %v", m+1, cut[m], held[m], surv)
		}
	}
	if !near(surv, (1-0.0028)*(1-k.AnnualRates("BBB", 2)[1]), 1e-12) {
		t.Errorf("survival after two years %v", surv)
	}
	a, b := flows(nominal, "RMBS1"), flows(none, "RMBS1")
	for m := range a {
		if a[m] != b[m] {
			t.Errorf("RMBS1 (no apply_defaults) month %d: %v, want the vendor's %v", m+1, a[m], b[m])
		}
	}
	// Only a holding that reads the tables needs a row: RMBS1 (AAA, no
	// apply_defaults) loads on a table with BBB alone; with apply_defaults
	// it is an error naming it.
	bbb := writeTable(t, "bbb.csv", "rating,projection_year,rate\nBBB,1,0.002\n")
	only, errs := loadDefaultCosts(&defaultsFile{ExpectedLossTable: &bbb}, DefaultNominalByYear, func(p string) string { return p })
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	cp := *nominal
	cp.DefaultCosts, cp.Warnings, cp.Bonds, cp.Templates = only, nil, nil, nil
	for _, b := range nominal.Bonds {
		if b.ID == "RMBS1" || b.ID == "PP1" {
			cp.Bonds = append(cp.Bonds, b)
		}
	}
	if errs := cp.checkDefaultCosts(); len(errs) > 0 {
		t.Errorf("an external asset without apply_defaults was checked: %v", errs)
	}
	for i := range cp.Bonds {
		if cp.Bonds[i].ID == "RMBS1" {
			x := *cp.Bonds[i].ext
			x.ApplyDefaults = true
			cp.Bonds[i].ext = &x
		}
	}
	if errs := cp.checkDefaultCosts(); len(errs) != 1 || !strings.Contains(errs[0].Error(), "RMBS1") {
		t.Errorf("RMBS1 with apply_defaults and no row: %v", errs)
	}
}

// TestDefaultCostFloor: a year's rate below zero is zero (P7). The shipped
// CC/C row falls fast enough for it: its year-5 cost, 13.69%, leaves more
// nominal outstanding over five years than year 4's 16.81% over four.
func TestDefaultCostFloor(t *testing.T) {
	holdings := costsHeader + "B1,fixed,1000,1000,1000,0.05,1,2036-12-31,,,BBB,\n"
	c, err := costsFixture(t, holdings, shippedBoth, "")
	if err != nil {
		t.Fatal(err)
	}
	rates := c.DefaultCosts.AnnualRates("6", 10) // NAIC 6 reads CC/C
	if s4, s5 := math.Pow(1-0.1681, 4), math.Pow(1-0.1369, 5); s5 <= s4 {
		t.Fatalf("the CC/C shares %v, %v do not rise", s4, s5)
	}
	if rates[4] != 0 {
		t.Errorf("CC/C year 5 rate %v, want 0", rates[4])
	}
	for y, q := range rates {
		if q < 0 {
			t.Errorf("CC/C year %d rate %v below 0", y+1, q)
		}
	}
}
