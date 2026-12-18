package runner

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeParStatementsProjection writes a projection YAML with par whole life
// lines cut from the test records by dividend option (par_cash: the cash
// option only; par_acc: accumulate only; par_all: every record), the par
// basis with a zero scale on the non-par whole life records (par_zero), and
// the non-par whole life line.
func writeParStatementsProjection(t *testing.T) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	src, err := os.ReadFile(filepath.Join(td, "liability_assumptions_wl_par.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	basis := strings.NewReplacer("../tables/", filepath.Join(td, "../tables")+"/", "table: par/", "table: "+td+"/par/").Replace(string(src))
	zero := strings.Replace(basis, "    - {value: 1.0}\n  first_dividend_year", "    - {value: 0}\n  first_dividend_year", 1)
	if zero == basis {
		t.Fatal("scale scalar not found")
	}
	for name, b := range map[string]string{"basis.yaml": basis, "zero.yaml": zero} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	recs := readCSV(t, filepath.Join(td, "modelpoints_wl_par.csv"))
	opt := colOf(t, recs[0], "dividend_option")
	cut := func(name string, keep func(string) bool) string {
		var b strings.Builder
		b.WriteString(strings.Join(recs[0], ",") + "\n")
		for _, r := range recs[1:] {
			if keep(r[opt]) {
				b.WriteString(strings.Join(r, ",") + "\n")
			}
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	line := func(name, inforce, layout, assumptions string) string {
		return "  - name: " + name + "\n    product: whole_life\n    inforce: " + inforce + "\n    inforce_layout: " + layout +
			"\n    assumptions: " + assumptions + "\n"
	}
	parLayout, stdLayout := filepath.Join(td, "inforce/actuarigo_par.yaml"), filepath.Join(td, "inforce/actuarigo_standard.yaml")
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		line("par_cash", cut("cash.csv", func(o string) bool { return o == "cash" }), parLayout, "basis.yaml")+
		line("par_acc", cut("acc.csv", func(o string) bool { return o == "accumulate" }), parLayout, "basis.yaml")+
		line("par_all", filepath.Join(td, "modelpoints_wl_par.csv"), parLayout, "basis.yaml")+
		line("par_zero", filepath.Join(td, "modelpoints_wl.csv"), stdLayout, "zero.yaml")+
		line("whole_life", filepath.Join(td, "modelpoints_wl.csv"), stdLayout, filepath.Join(td, "liability_assumptions_wl.yaml"))), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

// statementRows reads a statement file's rows for one group, by column name.
func statementRows(t *testing.T, path, group string) []map[string]string {
	t.Helper()
	rows := readCSV(t, path)
	var out []map[string]string
	for _, r := range rows[1:] {
		if r[0] != group {
			continue
		}
		m := map[string]string{}
		for i, h := range rows[0] {
			m[h] = r[i]
		}
		out = append(out, m)
	}
	return out
}

// Participating lines in the statements, under both reserve methods that
// hold the accumulations and with none: every month assets = reserves +
// dividend accumulations + surplus and the change in surplus is pre-tax
// income; a cash-option line's policyholder dividends are its cash
// dividends; an accumulate line's liability is its accumulation balance; a
// par line with a zero scale has the non-par line's statements.
func TestParStatements(t *testing.T) {
	for _, method := range []string{"pv_cash_flows", "cash_value", "none"} {
		t.Run(method, func(t *testing.T) {
			proj := writeParStatementsProjection(t)
			if method != "none" {
				proj = withReserveKeys(t, proj, "reserve_method: "+method)
			}
			out := t.TempDir()
			// The bases elect reduced paid-up: the SNFL nonforfeiture basis.
			o := Options{Projection: proj, Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "../../testdata/financials.yaml", Out: out}
			if err := Run(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			near := func(what string, got, want float64) {
				t.Helper()
				if math.Abs(got-want) > 1e-6*math.Max(1, math.Abs(want)) {
					t.Errorf("%s: got %v, want %v", what, got, want)
				}
			}
			for _, line := range []string{"par_cash", "par_acc", "par_all", "par_zero"} {
				dir := filepath.Join(out, line)
				is := statementRows(t, filepath.Join(dir, "income_statement_monthly.csv"), "ALL")
				bs := statementRows(t, filepath.Join(dir, "balance_sheet_monthly.csv"), "ALL")
				agg := statementRows(t, filepath.Join(dir, "aggregate_cashflows.csv"), "ALL")
				for m, b := range bs {
					a, r, acc, s, l := num(t, b["assets"]), num(t, b["reserves"]), num(t, b["dividend_accumulations"]), num(t, b["capital_and_surplus"]), num(t, b["total_liabilities"])
					near(line+" liabilities", l, r+acc)
					near(line+" assets", a, l+s)
					if m == 0 {
						continue
					}
					near(line+" surplus change", s-num(t, bs[m-1]["capital_and_surplus"]), num(t, is[m-1]["pretax_income"]))
					near(line+" accumulation liability", acc, num(t, agg[m-1]["accumulations_eom"]))
					if line == "par_cash" {
						near(line+" dividends", num(t, is[m-1]["policyholder_dividends"]), num(t, agg[m-1]["dividends_cash"]))
					}
				}
				if line == "par_acc" && num(t, bs[len(bs)/10]["dividend_accumulations"]) <= 0 {
					t.Error("par_acc holds no accumulations")
				}
			}
			// A zero scale: the non-par line's statements, column for column.
			for _, f := range []string{"income_statement_monthly.csv", "balance_sheet_monthly.csv", "income_statement_annual.csv", "balance_sheet_annual.csv"} {
				zero, base := readCSV(t, filepath.Join(out, "par_zero", f)), readCSV(t, filepath.Join(out, "whole_life", f))
				if len(zero) != len(base) {
					t.Fatalf("%s: %d rows, want %d", f, len(zero), len(base))
				}
				for i := range base {
					for j, h := range base[0] {
						k := slices.Index(zero[0], h)
						if k < 0 || zero[i][k] != base[i][j] {
							t.Fatalf("%s row %d column %s: zero-scale par %v, non-par %v", f, i, h, zero[i], base[i])
						}
					}
				}
			}
		})
	}
}

// A sensitivity can add financial statements to a run with a par line.
func TestParSensitivityStatements(t *testing.T) {
	fin, _ := filepath.Abs("../../testdata/financials.yaml")
	sens := filepath.Join(t.TempDir(), "sensitivities.yaml")
	if err := os.WriteFile(sens, []byte("sensitivities:\n  - name: nier\n    financials: "+fin+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: writeParProjection(t, false), Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "none",
		Sensitivities: sens, Out: t.TempDir()}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
}
