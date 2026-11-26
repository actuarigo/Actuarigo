package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// dividend_interest_adjustment is written on lines with an interest
// adjustment only: in the line's aggregate and detail files and the
// company's, and it is the dividends declared less the scale's.
func TestRunParInterestAdjustmentColumn(t *testing.T) {
	run := func(block string) string {
		p := writeParProjection(t, false)
		basis := filepath.Join(filepath.Dir(p), "basis.yaml")
		src, err := os.ReadFile(basis)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(basis, []byte(strings.Replace(string(src), "  terminal_dividend_from_year: 10\n", "  terminal_dividend_from_year: 10\n"+block, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		out := t.TempDir()
		o := Options{Projection: p, Reserves: "none", Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "none",
			Out: out, Detail: "PAR_ACC_F45_OPEN"}
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		return out
	}
	const name = "dividend_interest_adjustment"
	scale, adjusted := run(""), run("  interest_adjustment: {dividend_rate: 0.06, scale_rate: 0.05}\n")
	for _, f := range []string{"wl_par/aggregate_cashflows.csv", "aggregate_cashflows.csv", "wl_par/PAR_ACC_F45_OPEN_cashflows.csv", "whole_life/aggregate_cashflows.csv"} {
		if slices.Contains(readCSV(t, filepath.Join(scale, f))[0], name) {
			t.Errorf("%s has %s without the block", f, name)
		}
		if has := slices.Contains(readCSV(t, filepath.Join(adjusted, f))[0], name); has == strings.HasPrefix(f, "whole_life") {
			t.Errorf("%s: %s %v with the block", f, name, has)
		}
	}
	sum := func(dir, col string) float64 {
		rows := readCSV(t, filepath.Join(dir, "wl_par", "aggregate_cashflows.csv"))
		c := slices.Index(rows[0], col)
		total := 0.0
		for _, r := range rows[1:] {
			if r[0] == "ALL" {
				x, err := strconv.ParseFloat(r[c], 64)
				if err != nil {
					t.Fatal(err)
				}
				total += x
			}
		}
		return total
	}
	if a := sum(adjusted, name); a <= 0 {
		t.Errorf("a dividend rate above the scale rate adds %v", a)
	}
	// With the cash option alone the declared dividends would differ only by
	// the adjustment; with PUAs bought the later scale dividends grow too, so
	// only the sign is checked: the dividends rise.
	if sum(adjusted, "dividends") <= sum(scale, "dividends") {
		t.Error("the adjustment did not raise the dividends")
	}
}
