package assets

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Made-up NAIC tables for the VM-20 tests (never the published ones):
// PBR 9 varies by WAL, PBR 6 does not.
const (
	vmTableA = "# made up\nrating,wal_at_valuation,rate\n" +
		"PBR9,2,0.0010\nPBR9,5,0.0015\nPBR9,7,0.0020\nPBR9,10,0.0025\n" +
		"PBR6,2,0.0005\n"
	vmTableF = "rating,wal_at_valuation,spread\n" +
		"PBR9,2,0.0150\nPBR9,5,0.0170\nPBR9,7,0.0180\nPBR9,10,0.0190\n" +
		"PBR6,2,0.0120\n"
	vmTableH = "rating,wal_at_valuation,spread\nPBR9,2,0.0140\nPBR6,2,0.0100\n"
)

// vmDefaults writes the made-up tables (h for Table H when not "") and
// returns the defaults block reading them with the shipped Table K.
func vmDefaults(t *testing.T, h string) string {
	t.Helper()
	if h == "" {
		h = vmTableH
	}
	k, err := filepath.Abs(tableKPath)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("defaults: {method: vm20, pbr_rating_table: %s, baseline_table: %s, current_spread_table: %s, long_term_spread_table: %s}",
		k, writeTable(t, "a.csv", vmTableA), writeTable(t, "f.csv", vmTableF), writeTable(t, "h.csv", h))
}

const vmHeader = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate,oas\n"

// annual is a monthly rate's annual rate.
func annual(q float64) float64 { return 1 - math.Pow(1-q, 12) }

// TestVM20ComponentsBBB is US2a §7.2: a BBB bond (PBR 9), WAL 7.33 years
// (read at the table's 7), its three components by year 1 to 5 against
// values built by hand from the made-up tables: baseline 0.20% every year,
// spread related 25% × (1.80% − 1.40%) = 0.10% grading to 0 in year 4, no
// maximum net spread adjustment (its one asset has no OAS).
func TestVM20ComponentsBBB(t *testing.T) {
	c, err := costsFixture(t, vmHeader+"B1,fixed,1000,1000,1000,0.05,1,2034-04-30,,,BBB,,\n", vmDefaults(t, ""), "")
	if err != nil {
		t.Fatal(err)
	}
	b := &c.Bonds[0]
	if b.pbr != 9 {
		t.Fatalf("PBR rating %d, want 9", b.pbr)
	}
	wal := walAtValuation(b)
	if !near(wal, 88.0/12, 1e-12) {
		t.Fatalf("WAL %v, want 7.33", wal)
	}
	k := c.DefaultCosts
	if k.MaxNetSpreadAdjustment() != 0 {
		t.Errorf("M = %v, want 0", k.MaxNetSpreadAdjustment())
	}
	rates := k.vmRates(b, wal)
	baseline, spread := 0.0020, 0.25*(0.0180-0.0140)
	for y, g := range []float64{1, 2.0 / 3, 1.0 / 3, 0, 0} {
		want := baseline + spread*g
		if got := annual(rateIn(rates, 12*y+1)); !near(got, want, 1e-12) {
			t.Errorf("year %d: %v, want %v (A %v + S %v × %v)", y+1, got, want, baseline, spread, g)
		}
	}
	// The projection writes par down by them.
	r := project(t, c, nil)
	par := 1000.0
	for y, g := range []float64{1, 2.0 / 3, 1.0 / 3, 0, 0} {
		par *= 1 - (baseline + spread*g)
		if got := r.Par[12*(y+1)-1]; !near(got, par, 1e-6) {
			t.Errorf("par at the end of year %d: %v, want %v", y+1, got, par)
		}
	}
	// The spread related factor is bounded by 2A and −A in year one.
	for _, c := range []struct {
		h    string
		want float64
	}{
		{"rating,wal_at_valuation,spread\nPBR9,2,-0.0200\nPBR6,2,0.01\n", 2 * baseline}, // 25% × 3.80% = 0.95% above 2A
		{"rating,wal_at_valuation,spread\nPBR9,2,0.0400\nPBR6,2,0.01\n", -baseline},     // 25% × −2.20% below −A
	} {
		cb, err := costsFixture(t, vmHeader+"B1,fixed,1000,1000,1000,0.05,1,2034-04-30,,,BBB,,\n", vmDefaults(t, c.h), "")
		if err != nil {
			t.Fatal(err)
		}
		_, s, _, _ := cb.DefaultCosts.vmYearOne(9, wal)
		if !near(s, c.want, 1e-15) {
			t.Errorf("bounded spread related factor %v, want %v", s, c.want)
		}
	}
}

// TestVM20MaxNetSpread is US2a §7.3: the maximum net spread adjustment on a
// three-asset segment, B3 missing its OAS (left out, counted), by hand:
//
//	B1 BBB (PBR 9), WAL 7.33 → 7: A 0.20%, S 0.10%, OAS 2.50%: net 2.20%, weight 1000 × 3
//	B2 A (PBR 6), WAL 2: A 0.05%, S 0.05%, OAS 1.50%: net 1.40%, weight 2000 × 2
//	weighted net (3000 × 2.20% + 4000 × 1.40%) / 7000 = 1.742857%
//	threshold: PBR 9 at the average WAL 4.67 → 5: F 1.70% − A 0.15% − S 0.075% − 0.10% = 1.375%
//	M = 0.367857%, on every starting asset (B3 too), grading to 0 in year 4.
func TestVM20MaxNetSpread(t *testing.T) {
	holdings := vmHeader + "B1,fixed,1000,1000,1000,0.05,1,2034-04-30,,,BBB,,0.025\n" +
		"B2,fixed,2000,2000,2000,0.05,1,2028-12-31,,,A,,0.015\n" +
		"B3,fixed,500,500,500,0.05,1,2034-04-30,,,BBB,,\n"
	c, err := costsFixture(t, holdings, vmDefaults(t, ""), "")
	if err != nil {
		t.Fatal(err)
	}
	k := c.DefaultCosts
	wantM := (3000*0.022+4000*0.014)/7000 - (0.017 - 0.0015 - 0.25*(0.017-0.014) - 0.001)
	if got := k.MaxNetSpreadAdjustment(); !near(got, wantM, 1e-15) {
		t.Errorf("M = %v, want %v", got, wantM)
	}
	notes := strings.Join(k.Notes(), "\n")
	if !strings.Contains(notes, "from 2 starting assets; 1 asset has no option adjusted spread and is left out") {
		t.Errorf("notes %q", notes)
	}
	if !strings.Contains(strings.Join(c.Warnings, "\n"), "1 asset has no option adjusted spread") {
		t.Errorf("warnings %q", c.Warnings)
	}
	b3 := &c.Bonds[2]
	rates := k.vmRates(b3, walAtValuation(b3))
	for y, g := range []float64{1, 2.0 / 3, 1.0 / 3, 0} {
		want := 0.0020 + (0.0010+wantM)*g
		if got := annual(rateIn(rates, 12*y+1)); !near(got, want, 1e-12) {
			t.Errorf("B3 year %d: %v, want %v", y+1, got, want)
		}
	}
	// A bought asset takes no M (9.F.6).
	bought := c.Bonds[0]
	bought.purchased = 40
	if got := annual(k.vmRates(&bought, walAtValuation(&c.Bonds[0]))[0]); !near(got, 0.0030, 1e-12) {
		t.Errorf("bought: %v, want A + S alone", got)
	}
}

// TestVM20Unrated: a holding with no designation reads no table (9.F.5 is
// the company's): its own default rate, else none (counted); a blank table
// is none, said once; WAL reads the nearest row.
func TestVM20Unrated(t *testing.T) {
	holdings := vmHeader + "B1,fixed,1000,1000,1000,0.05,1,2034-04-30,,,NR,0.004,\nB2,fixed,1000,1000,1000,0.05,1,2034-04-30,,,BBB,,\n" +
		"B3,fixed,1000,1000,1000,0.05,1,2034-04-30,,,,,\n"
	c, err := costsFixture(t, holdings, vmDefaults(t, ""), "")
	if err != nil {
		t.Fatal(err)
	}
	if c.costsOf(&c.Bonds[0]) != nil || c.annualDefault(&c.Bonds[0]) != 0.004 {
		t.Error("an NR holding should keep its own default rate")
	}
	if c.costsOf(&c.Bonds[2]) != nil || c.annualDefault(&c.Bonds[2]) != 0 {
		t.Error("an unrated holding with no rate of its own should have none")
	}
	if !strings.Contains(strings.Join(c.DefaultCosts.Notes(), "\n"), "1 holding has no NAIC designation or agency rating") {
		t.Errorf("notes %q", c.DefaultCosts.Notes())
	}
	// A blank table is none, said once: here no baseline, so B2's year
	// one is the spread related factor alone.
	k, _ := filepath.Abs(tableKPath)
	blank, err := costsFixture(t, holdings, fmt.Sprintf("defaults: {method: vm20, pbr_rating_table: %s, baseline_table: , current_spread_table: %s, long_term_spread_table: %s}",
		k, writeTable(t, "f.csv", vmTableF), writeTable(t, "h.csv", vmTableH)), "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(blank.DefaultCosts.Notes(), "\n"), "no file is given for NAIC Table A, the baseline annual default costs, so the baseline default cost is none") {
		t.Errorf("notes %q", blank.DefaultCosts.Notes())
	}
	b2 := &blank.Bonds[1]
	if a, s, _, _ := blank.DefaultCosts.vmYearOne(9, walAtValuation(b2)); a != 0 || s != 0 {
		t.Errorf("no baseline: A %v, S %v (bounded by 2A = 0)", a, s)
	}
	s := &assumptions.IndexSchedule{At: []float64{5, 7, 10, 30, 40}, Values: []float64{1, 2, 3, 4, 5}}
	for wal, want := range map[float64]float64{7.3: 2, 8.6: 3, 8.5: 3, 1: 1, 31: 4, 99: 4} {
		if got := nearestWAL(s, wal); got != want {
			t.Errorf("WAL %v reads %v, want %v", wal, got, want)
		}
	}
}

// TestVM20ReinvestmentSpreads is US2a §7.4: spreads.method vm20 reads a
// purchase's PBR rating (BBB: 9) at its term's nearest WAL, the current
// benchmark (Table F) in year one, the long-term (Table H) from year four,
// linear in yearly steps between; a template without a spread reads it.
func TestVM20ReinvestmentSpreads(t *testing.T) {
	k, _ := filepath.Abs(tableKPath)
	extra := fmt.Sprintf("spreads: {method: vm20, table: %s, long_term_table: %s, pbr_rating_table: %s}\ntemplates: [{name: c7, term_years: 7, frequency: 2, rating: BBB}]\n",
		writeTable(t, "f.csv", vmTableF), writeTable(t, "h.csv", vmTableH), k)
	c, err := costsFixture(t, costsHeader+"B1,fixed,1000,1000,1000,0.05,1,2034-04-30,,,BBB,\n", "defaults: {method: par_decrement, rate: 0}", extra)
	if err != nil {
		t.Fatal(err)
	}
	s := c.Spreads
	cur, long := 0.0180, 0.0140
	for month, w := range map[int]float64{0: 0, 1: 0, 12: 0, 13: 1.0 / 3, 24: 1.0 / 3, 25: 2.0 / 3, 36: 2.0 / 3, 37: 1, 48: 1, 200: 1} {
		want := cur + (long-cur)*w
		if got, ok := s.AtMonth("BBB", 7, month); !ok || !near(got, want, 1e-15) {
			t.Errorf("month %d: %v, want %v", month, got, want)
		}
		if got := c.Templates[0].spread(s, month); !near(got, want, 1e-15) {
			t.Errorf("template, month %d: %v, want %v", month, got, want)
		}
	}
	// The nearest WAL: 8.6 years reads 10; A is PBR 6; AA (PBR 3) has no row.
	if got, _ := s.At("BBB", 8.6); got != 0.0190 {
		t.Errorf("BBB at 8.6 years: %v, want the 10-year 1.90%%", got)
	}
	if got, ok := s.At("A", 30); !ok || got != 0.0120 {
		t.Errorf("A: %v %v", got, ok)
	}
	if _, ok := s.At("AA", 5); ok {
		t.Error("AA has a row")
	}
	if !slices.Contains(c.TableFiles(), k) {
		t.Errorf("TableFiles %q lacks Table K", c.TableFiles())
	}
	// grade_months is not read under the method.
	_, err = costsFixture(t, costsHeader+"B1,fixed,1000,1000,1000,0.05,1,2034-04-30,,,BBB,\n", "defaults: {method: par_decrement, rate: 0}",
		strings.Replace(extra, "method: vm20,", "method: vm20, grade_months: 36,", 1))
	if err == nil || !strings.Contains(err.Error(), "spreads.grade_months is not read") {
		t.Errorf("grade_months under vm20: %v", err)
	}
}

// TestVM20ShippedTableK: a blank pbr_rating_table reads the shipped Table
// K (tables.Prescribed), under the default costs and the spreads alike,
// and nothing else left blank refuses the load.
func TestVM20ShippedTableK(t *testing.T) {
	f, h := writeTable(t, "f.csv", vmTableF), writeTable(t, "h.csv", vmTableH)
	defaults := fmt.Sprintf("defaults: {method: vm20, pbr_rating_table: , baseline_table: %s, current_spread_table: %s, long_term_spread_table: %s}",
		writeTable(t, "a.csv", vmTableA), f, h)
	extra := fmt.Sprintf("spreads: {method: vm20, table: %s, long_term_table: %s, pbr_rating_table: , rating_columns: }\ntemplates: [{name: c7, term_years: 7, frequency: 2, rating: BBB}]\n", f, h)
	c, err := costsFixture(t, vmHeader+"B1,fixed,1000,1000,1000,0.05,1,2034-04-30,,,BBB,,\n", defaults, extra)
	if err != nil {
		t.Fatal(err)
	}
	if c.Bonds[0].pbr != 9 || c.Templates[0].pbr != 9 || c.costsOf(&c.Bonds[0]) == nil {
		t.Errorf("PBR ratings %d %d: want the shipped Table K's 9", c.Bonds[0].pbr, c.Templates[0].pbr)
	}
	if s, ok := c.Spreads.AtMonth("BBB", 7, 1); !ok || s != 0.0180 {
		t.Errorf("spread %v %v", s, ok)
	}
	// Every key blank: loads, reads no table.
	if _, err := costsFixture(t, vmHeader+"B1,fixed,1000,1000,1000,0.05,1,2034-04-30,,,BBB,,\n",
		"defaults: {method: vm20, pbr_rating_table: , baseline_table: , current_spread_table: , long_term_spread_table: , rating_columns: , replaces_holding_rates: }",
		"spreads: {method: vm20, table: , long_term_table: , pbr_rating_table: , rating_columns: }\n"); err != nil {
		t.Errorf("every key blank: %v", err)
	}
	// A rating reading's error names its own key once.
	bad := writeTable(t, "bad.csv", "rating,column\nPBR99,X\n")
	_, err = costsFixture(t, vmHeader+"B1,fixed,1000,1000,1000,0.05,1,2034-04-30,,,BBB,,\n", "defaults: {method: par_decrement, rate: 0}",
		strings.Replace(extra, "rating_columns: }", "rating_columns: "+bad+"}", 1))
	if err == nil || !strings.Contains(err.Error(), "spreads.rating_columns") || strings.Contains(err.Error(), "defaults.rating_columns") {
		t.Errorf("a bad spread rating reading: %v", err)
	}
}
