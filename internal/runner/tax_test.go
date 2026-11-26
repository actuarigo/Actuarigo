package runner

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A run whose financials give a tax rate writes the tax columns last in the
// statement files; the
// same run without the key writes none, and its other columns are the taxed
// run's but for the assets and surplus the tax paid leaves.
func TestRunIncomeTax(t *testing.T) {
	projection := writeChargebackProjection(t, "fda")
	base, err := os.ReadFile("../../testdata/financials.yaml")
	if err != nil {
		t.Fatal(err)
	}
	run := func(extra string) string {
		fin := filepath.Join(t.TempDir(), "financials.yaml")
		if err := os.WriteFile(fin, []byte(string(base)+extra), 0o644); err != nil {
			t.Fatal(err)
		}
		out := t.TempDir()
		o := Options{Projection: projection, Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none", Financials: fin, Out: out}
		if err := Check(o); err != nil {
			t.Fatal(err)
		}
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		return out
	}
	with, without := run("tax: {rate: 0.21, tax_reserve_factor: 0.9281}\n"), run("")
	income, balance := []string{"taxable_income", "income_tax", "net_income"}, []string{"tax_reserves"}
	for file, cols := range map[string][]string{"income_statement_monthly.csv": income, "income_statement_annual.csv": income,
		"balance_sheet_monthly.csv": balance, "balance_sheet_annual.csv": balance} {
		head := readCSV(t, filepath.Join(with, file))[0]
		if !slices.Equal(head[len(head)-len(cols):], cols) {
			t.Errorf("%s: header ends %v, want %v", file, head[len(head)-len(cols):], cols)
		}
		if plain := readCSV(t, filepath.Join(without, file))[0]; !slices.Equal(plain, head[:len(head)-len(cols)]) {
			t.Errorf("%s without a tax rate: header %v", file, plain)
		}
	}
	is, bs := readTable(t, filepath.Join(with, "income_statement_monthly.csv")), readTable(t, filepath.Join(with, "balance_sheet_monthly.csv"))
	plain := readTable(t, filepath.Join(without, "income_statement_monthly.csv"))
	at := map[string][]string{} // the balance sheet's rows by group and month (0: the valuation date)
	for _, b := range bs.rows {
		at[b[0]+"|"+b[1]] = b
	}
	surplus, reserve, taxed := 0.0, 0.0, 0.0
	for i, r := range is.rows {
		b := at[r[0]+"|"+r[1]]
		if b == nil || r[0] != plain.rows[i][0] || r[1] != plain.rows[i][1] {
			t.Fatalf("row %d: %s month %s has no balance sheet row or untaxed row", i, r[0], r[1])
		}
		if r[1] == "1" { // a group's first month: its opening position
			open := at[r[0]+"|0"]
			surplus, reserve = bs.num(t, open, "capital_and_surplus"), bs.num(t, open, "net_reserves")
		}
		pre, res := is.num(t, r, "pretax_income"), bs.num(t, b, "net_reserves")
		if pre != plain.num(t, plain.rows[i], "pretax_income") {
			t.Fatalf("%s month %s: the tax moved pre-tax income", r[0], r[1])
		}
		taxable := pre + (1-0.9281)*(res-reserve)
		tax := is.num(t, r, "income_tax")
		if math.Abs(is.num(t, r, "taxable_income")-taxable) > 1e-4 || math.Abs(tax-0.21*taxable) > 1e-4 ||
			math.Abs(is.num(t, r, "net_income")-(pre-tax)) > 1e-4 || math.Abs(bs.num(t, b, "tax_reserves")-0.9281*res) > 1e-4 {
			t.Fatalf("%s month %s: taxable %v (want %v), tax %v, tax reserve %v", r[0], r[1], is.num(t, r, "taxable_income"), taxable, tax, bs.num(t, b, "tax_reserves"))
		}
		if s := bs.num(t, b, "capital_and_surplus"); math.Abs(s-surplus-(pre-tax)) > 1e-4 {
			t.Fatalf("%s month %s: surplus change %v, net income %v", r[0], r[1], s-surplus, pre-tax)
		}
		surplus, reserve = bs.num(t, b, "capital_and_surplus"), res
		taxed += math.Abs(tax)
	}
	if taxed == 0 {
		t.Fatal("no tax in the run")
	}
}
