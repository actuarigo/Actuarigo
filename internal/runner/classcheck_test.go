package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// classRun writes a preneed line on testdata's records (20 male and 9
// female, standard nonsmoker) whose mortality table has a block for male
// preferred nonsmokers only, and returns its options.
func classRun(t *testing.T) Options {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	var tbl strings.Builder
	tbl.WriteString("sex,smoker,uw_class,attained_age,rate\n")
	for age := 0; age <= 120; age++ {
		fmt.Fprintf(&tbl, "M,NS,preferred,%d,0.01\n", age)
	}
	files := map[string]string{
		"mort.csv":         tbl.String(),
		"assumptions.yaml": "extends: " + td + "/liability_assumptions.yaml\nmortality:\n  table: mort.csv\n",
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n" +
			"  - {name: x, product: preneed, inforce: " + td + "/modelpoints.csv, inforce_layout: " + td + "/inforce/actuarigo_standard.yaml, assumptions: assumptions.yaml}\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return Options{Projection: filepath.Join(dir, "projection.yaml"), Reserves: "none", Nonforfeiture: "none", Financials: "none",
		Out: filepath.Join(dir, "out"), Workers: 1}
}

// A run whose file holds two combinations its mortality table has no
// block for stops before any projection, with both listed and counted
// (EM_2b); Check says the same.
func TestClassCheckStopsRun(t *testing.T) {
	o := classRun(t)
	want := []string{"line x: mortality.table", "mort.csv has no rates for 29 records", "male nonsmoker standard (20)", "female nonsmoker standard (9)"}
	check := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: no error", what)
		}
		for _, w := range want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %v\nwant %q", what, err, w)
			}
		}
	}
	check("Check", Check(o))
	check("Run", Run(context.Background(), o))
	if _, err := os.Stat(filepath.Join(o.Out, "x", "aggregate_cashflows.csv")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a line was projected: %v", err)
	}
	// With reject_rows each record is rejected on its own instead.
	o.RejectRows = true
	if err := checkClasses(o, shared{}, nil); err != nil {
		t.Errorf("reject_rows: %v", err)
	}
}
