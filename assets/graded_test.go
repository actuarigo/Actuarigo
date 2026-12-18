package assets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gradedFixture loads the trading fixture's templates on a current and a
// long-term spread table (extra replaces the spreads block's tail).
func gradedFixture(spreads string) (*Config, error) {
	dir, err := os.MkdirTemp("", "graded")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	os.WriteFile(filepath.Join(dir, "now.csv"), []byte("rating,years_to_maturity,value\nA,1,0.010\nA,10,0.020\nBBB,1,0.020\nBBB,10,0.030\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "long.csv"), []byte("rating,years_to_maturity,value\nA,1,0.014\nA,10,0.012\nBBB,1,0.030\nBBB,10,0.040\n"), 0o644)
	td, _ := filepath.Abs("../testdata/assets")
	body := "inforce: " + filepath.Join(td, "asset_inforce.csv") + "\nvaluation_date: \"2026-01-31\"\ninvestment_expense: 0.001\n" +
		"defaults: {rate: 0.002, method: par_decrement}\ninterest_scenarios: " + filepath.Join(td, "interest_scenarios.yaml") + "\n" +
		"ratings: {scheme: letters}\n" + spreads +
		"templates:\n  - {name: a10, term_years: 10, frequency: 2, rating: A}\n  - {name: own, term_years: 10, frequency: 2, rating: A, spread: 0.005}\nstrategy: none\n"
	p := filepath.Join(dir, "assets.yaml")
	os.WriteFile(p, []byte(body), 0o644)
	return legacyPool(p, LoadOptions{})
}

func TestGradedSpreads(t *testing.T) {
	c, err := gradedFixture("spreads: {table: now.csv, long_term_table: long.csv, grade_months: 36}\n")
	if err != nil {
		t.Fatal(err)
	}
	a10 := &c.Templates[0]
	for month, want := range map[int]float64{0: 0.020, 18: 0.016, 36: 0.012, 120: 0.012} {
		if got := a10.spread(c.Spreads, month); !near(got, want, 1e-15) {
			t.Errorf("month %d: 10y A spread %v, want %v", month, got, want)
		}
	}
	// Bought at month 18, at the midpoint; then repriced off the graded
	// table at its remaining term (at month 60, the long-term 6.5y A).
	cv := configCurve(c)
	b := a10.Bond(18, cv, c.Spreads)
	if !near(b.marketSpread(18), 0.016, 1e-15) {
		t.Fatalf("purchase spread %v", b.marketSpread(18))
	}
	if want := 0.014 + (0.012-0.014)*(5.5/9); !near(b.marketSpread(60), want, 1e-15) {
		t.Fatalf("month 60 spread %v, want %v", b.marketSpread(60), want)
	}
	// A template's own spread stays fixed.
	if s := c.Templates[1].spread(c.Spreads, 18); s != 0.005 {
		t.Fatalf("own spread %v", s)
	}
	// Without a long-term table, the current table at every month.
	c, err = gradedFixture("spreads: {table: now.csv}\n")
	if err != nil {
		t.Fatal(err)
	}
	if s := c.Templates[0].spread(c.Spreads, 50); s != 0.020 {
		t.Fatalf("no long-term table: %v", s)
	}
	// grade_months with no long-term table grades nothing: the current table
	// at every month.
	c, err = gradedFixture("spreads: {table: now.csv, grade_months: 36}\n")
	if err != nil {
		t.Fatal(err)
	}
	if s := c.Templates[0].spread(c.Spreads, 50); s != 0.020 {
		t.Fatalf("grade_months with no long-term table: %v", s)
	}
	for spreads, want := range map[string]string{
		"spreads: {table: now.csv, long_term_table: long.csv}\n":                  `"spreads.grade_months"`,
		"spreads: {table: now.csv, long_term_table: long.csv, grade_months: 0}\n": "spreads.grade_months = 0 must be at least 1",
	} {
		if _, err := gradedFixture(spreads); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", spreads, err, want)
		}
	}
}
