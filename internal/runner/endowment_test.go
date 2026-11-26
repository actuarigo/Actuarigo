package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// writeEndowmentProjection writes a projection YAML with the endowment test
// lines (cash value reserves on the base line; the run's otherwise) beside
// the term line, and, with par, the participating endowment line alone.
func writeEndowmentProjection(t *testing.T, par bool, extra string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	line := func(name, product, inforce, layout, basis, more string) string {
		return "  - name: " + name + "\n    product: " + product + "\n    inforce: " + filepath.Join(td, inforce) +
			"\n    inforce_layout: " + filepath.Join(td, "inforce", layout) + "\n    assumptions: " + filepath.Join(td, basis) + "\n" + more
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"
	if par {
		body += line("endowment_par", "endowment", "modelpoints_endowment_par.csv", "actuarigo_par.yaml", "endowment_par.yaml", extra)
	} else {
		body += line("endowment", "endowment", "modelpoints_endowment.csv", "actuarigo_standard.yaml", "liability_assumptions_endowment.yaml",
			"    reserves: "+filepath.Join(td, "reserves/cash_value.yaml")+"\n"+extra) +
			line("endowment_reduced", "endowment", "modelpoints_endowment.csv", "actuarigo_standard.yaml", "endowment_reduced.yaml", "") +
			line("endowment_pure", "endowment", "modelpoints_endowment.csv", "actuarigo_standard.yaml", "endowment_pure.yaml", "") +
			line("term", "term", "modelpoints_term.csv", "actuarigo_standard.yaml", "liability_assumptions_term.yaml", "")
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The endowment lines run with reserves (cash value and PV of cash flows),
// statements and a sensitivity, with the run's nonforfeiture basis set (an
// endowment does not use it); their files carry the endowment columns,
// which add up, and the term line's do not.
func TestRunEndowmentLines(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeEndowmentProjection(t, false, ""), Reserves: "../../testdata/reserves/reserves.yaml",
		Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "../../testdata/financials.yaml",
		Sensitivities: "../../testdata/sensitivities_endowment.yaml", Out: out, Detail: "all", Workers: 1}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	col := func(rows [][]string, name string) int {
		for i, h := range rows[0] {
			if h == name {
				return i
			}
		}
		return -1
	}
	num := func(s string) float64 {
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	sum := func(rows [][]string, name, group string) float64 {
		total, c := 0.0, col(rows, name)
		if c < 0 {
			t.Fatalf("no column %s", name)
		}
		for _, r := range rows[1:] {
			if r[0] == group {
				total += num(r[c])
			}
		}
		return total
	}
	for _, line := range []string{"endowment", "endowment_reduced", "endowment_pure"} {
		agg := readCSV(t, filepath.Join(out, line, "aggregate_cashflows.csv"))
		if sum(agg, "expiries", "ALL") != 0 || sum(agg, "matured_policies", "ALL") <= 0 || sum(agg, "survival_benefits", "MB20") <= 0 {
			t.Errorf("%s: expiries %v, matured %v, survival benefits %v", line, sum(agg, "expiries", "ALL"), sum(agg, "matured_policies", "ALL"), sum(agg, "survival_benefits", "MB20"))
		}
		if m, s := sum(agg, "maturities", "ALL"), sum(agg, "surrenders", "ALL"); m <= 0 || m > s*(1+1e-12) { // all of it with no cash values (pure)
			t.Errorf("%s: maturities %v, surrenders %v", line, m, s)
		}
		// The policies' detail adds up to the line's maturities.
		detail := 0.0
		files, _ := filepath.Glob(filepath.Join(out, line, "*_cashflows.csv"))
		for _, f := range files {
			if strings.HasSuffix(f, "aggregate_cashflows.csv") {
				continue
			}
			rows := readCSV(t, f)
			for _, r := range rows[1:] {
				detail += num(r[col(rows, "maturities")])
			}
		}
		if got := sum(agg, "maturities", "ALL"); detail == 0 || (got-detail)*(got-detail) > 1e-6 {
			t.Errorf("%s: maturities %v, policies' detail %v", line, got, detail)
		}
		summary := readCSV(t, filepath.Join(out, line, "aggregate_summary.csv"))
		pvm, pvs := num(summary[len(summary)-1][col(summary, "pv_maturities")]), num(summary[len(summary)-1][col(summary, "pv_survival_benefits")])
		pvSurr := num(summary[len(summary)-1][col(summary, "pv_surrenders")])
		if pvs <= 0 || pvm <= pvs || pvm > pvSurr*(1+1e-12) {
			t.Errorf("%s: pv_maturities %v, pv_survival_benefits %v, pv_surrenders %v", line, pvm, pvs, pvSurr)
		}
	}
	// The cash value reserve is the cash value in force, nothing once matured.
	summary := readCSV(t, filepath.Join(out, "endowment", "aggregate_summary.csv"))
	last := summary[len(summary)-1]
	if last[col(summary, "opening_reserve")] != last[col(summary, "opening_cash_value")] || !strings.Contains(last[col(summary, "reserve_basis")], "cash value") ||
		last[col(summary, "nonforfeiture_basis")] != "none" {
		t.Errorf("endowment line: reserve %s (%s), cash value %s, nonforfeiture %s", last[col(summary, "opening_reserve")],
			last[col(summary, "reserve_basis")], last[col(summary, "opening_cash_value")], last[col(summary, "nonforfeiture_basis")])
	}
	agg := readCSV(t, filepath.Join(out, "endowment", "aggregate_cashflows.csv"))
	if r := agg[len(agg)-1]; num(r[col(agg, "reserve_eom")]) != 0 || num(r[col(agg, "inforce_bom")]) != 0 {
		t.Errorf("after maturity: reserve %s, in force %s", r[col(agg, "reserve_eom")], r[col(agg, "inforce_bom")])
	}
	// The term line's files have no endowment columns; the company file
	// has them, zero for the term line.
	term := readCSV(t, filepath.Join(out, "term", "aggregate_cashflows.csv"))
	if col(term, "survival_benefits") >= 0 || col(readCSV(t, filepath.Join(out, "term", "aggregate_summary.csv")), "pv_maturities") >= 0 {
		t.Error("the term line's files have endowment columns")
	}
	company := readCSV(t, filepath.Join(out, "aggregate_cashflows.csv"))
	if sum(company, "maturities", "term") != 0 || sum(company, "maturities", "endowment") != sum(agg, "maturities", "ALL") {
		t.Errorf("company maturities: term %v, endowment %v (line %v)", sum(company, "maturities", "term"), sum(company, "maturities", "endowment"), sum(agg, "maturities", "ALL"))
	}
	for _, f := range []string{"income_statement_annual.csv", "balance_sheet_annual.csv", "sensitivity_summary.csv"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Error(err)
		}
	}
	sens := readCSV(t, filepath.Join(out, "sensitivity_summary.csv"))
	if !strings.Contains(strings.Join(sens[len(sens)-1], ","), "endowment_lapse_down_20") {
		t.Errorf("sensitivity summary: %v", sens[len(sens)-1])
	}
}

// A participating endowment line runs with PV of cash flows reserves and
// statements, and pays the maturing policies' paid-up additions and
// accumulations through maturities.
func TestRunParEndowmentLine(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeEndowmentProjection(t, true, ""), Reserves: "../../testdata/reserves/reserves.yaml",
		Nonforfeiture: "none", Financials: "none", Out: out, Detail: "all", Workers: 1}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	agg := readCSV(t, filepath.Join(out, "endowment_par", "aggregate_cashflows.csv"))
	idx := map[string]int{}
	for i, h := range agg[0] {
		idx[h] = i
	}
	var mat, div float64
	for _, r := range agg[1:] {
		if r[0] == "ALL" {
			m, _ := strconv.ParseFloat(r[idx["maturities"]], 64)
			d, _ := strconv.ParseFloat(r[idx["dividends"]], 64)
			mat, div = mat+m, div+d
		}
	}
	if mat <= 0 || div <= 0 {
		t.Fatalf("maturities %v, dividends %v", mat, div)
	}
	// With statements: assets = reserves + accumulations + surplus, the
	// change in surplus is pre-tax income, and the accumulation liability
	// is the balance, through the maturities (paid once: they draw it down).
	o.Financials, o.Out = "../../testdata/financials.yaml", t.TempDir()
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(o.Out, "endowment_par")
	is := statementRows(t, filepath.Join(dir, "income_statement_monthly.csv"), "ALL")
	bs := statementRows(t, filepath.Join(dir, "balance_sheet_monthly.csv"), "ALL")
	ag := statementRows(t, filepath.Join(dir, "aggregate_cashflows.csv"), "ALL")
	near := func(what string, m int, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-6*math.Max(1, math.Abs(want)) {
			t.Errorf("month %d %s: got %v, want %v", m, what, got, want)
		}
	}
	for m, b := range bs {
		a, l, s := num(t, b["assets"]), num(t, b["total_liabilities"]), num(t, b["capital_and_surplus"])
		near("assets", m, a, l+s)
		near("liabilities", m, l, num(t, b["reserves"])+num(t, b["dividend_accumulations"]))
		if m > 0 {
			near("surplus change", m, s-num(t, bs[m-1]["capital_and_surplus"]), num(t, is[m-1]["pretax_income"]))
			near("accumulations", m, num(t, b["dividend_accumulations"]), num(t, ag[m-1]["accumulations_eom"]))
		}
	}
}

// A participating endowment line runs a sensitivity (with no statements):
// a lower dividend scale pays less at maturity and on surrender.
func TestRunParEndowmentSensitivity(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeEndowmentProjection(t, true, ""), Reserves: "../../testdata/reserves/reserves.yaml",
		Nonforfeiture: "none", Financials: "none", Sensitivities: "../../testdata/sensitivities_endowment_par.yaml", Out: out, Workers: 1}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	sum := readCSV(t, filepath.Join(out, "sensitivity_summary.csv"))
	col := map[string]int{}
	for i, h := range sum[0] {
		col[h] = i
	}
	rows := map[string][]string{} // the line's row of each run
	for _, r := range sum[1:] {
		if r[col["line"]] == "endowment_par" {
			rows[r[col["sensitivity"]]] = r
		}
	}
	base, down := rows["base"], rows["endowment_par_dividend_down_20"]
	if base == nil || down == nil {
		t.Fatalf("rows %v", rows)
	}
	pv := func(r []string) float64 {
		x, err := strconv.ParseFloat(r[col["pv_surrenders"]], 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	if pv(down) >= pv(base) {
		t.Errorf("pv_surrenders %v with the dividend scale down 20%%, %v in the base", pv(down), pv(base))
	}
	if base[col["end_capital_and_surplus"]] != "" || down[col["end_capital_and_surplus"]] != "" {
		t.Errorf("end_capital_and_surplus %q, %q: want blank with no statements", base[col["end_capital_and_surplus"]], down[col["end_capital_and_surplus"]])
	}
}

// An endowment line takes a nonforfeiture basis it names (USL01_2b); the
// run's does not apply to it, and a line with nonforfeiture: none runs as
// before, byte for byte. Survival benefits are not valued on the basis:
// the money-back records are refused.
func TestEndowmentNonforfeiture(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	snfl := filepath.Join(td, "nonforfeiture/preneed_us_snfl.yaml")
	o := Options{Projection: writeEndowmentProjection(t, false, "    nonforfeiture: "+snfl+"\n"),
		Reserves: "none", Nonforfeiture: "none", Financials: "none"}
	if err := Check(o); err != nil {
		t.Fatalf("an endowment line naming a nonforfeiture basis: %v", err)
	}
	o.Out = t.TempDir()
	if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "does not value survival benefits") {
		t.Errorf("money-back records on the basis: %v", err)
	}

	outputs := func(extra, runNF string) map[string][]byte {
		o := Options{Projection: writeEndowmentProjection(t, false, extra), Reserves: "none", Nonforfeiture: runNF, Financials: "none", Out: t.TempDir()}
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		proj, err := os.ReadFile(o.Projection)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(proj) // the projection files differ, and their SHA-256 is in the summaries
		projSHA := []byte(hex.EncodeToString(sum[:]))
		files := map[string][]byte{}
		filepath.WalkDir(o.Out, func(p string, d os.DirEntry, err error) error {
			rel := strings.TrimPrefix(p, o.Out)
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".csv") || !strings.HasPrefix(rel, "/endowment") {
				return err // the endowment lines' files (the term line takes the run's basis)
			}
			b, err := os.ReadFile(p)
			files[rel] = bytes.ReplaceAll(b, projSHA, []byte("projection"))
			return err
		})
		return files
	}
	before := outputs("", "none")
	for _, c := range []struct{ name, extra, runNF string }{
		{"nonforfeiture: none", "    nonforfeiture: none\n", "none"},
		{"the run's basis", "", snfl},
	} {
		got := outputs(c.extra, c.runNF)
		if len(got) != len(before) || len(before) == 0 {
			t.Fatalf("%s: %d files, %d before", c.name, len(got), len(before))
		}
		for f, b := range before {
			if !bytes.Equal(got[f], b) {
				t.Errorf("%s: %s differs", c.name, f)
			}
		}
	}
}

// TestRejectMaturedEndowment: a record the projection refuses (an
// endowment matured before the valuation date, still in the extract) is
// rejected under reject_rows, with its reason, and the run goes on; without
// it the run stops naming the record (A7 item 5).
func TestRejectMaturedEndowment(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(td, "modelpoints_endowment.csv"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	inforce := filepath.Join(dir, "inforce.csv")
	matured := "E20_MATURED,E20,M,35,2005-03-01,50000,0.00,10,annual,20,2150.00,N,,,N,,20,,standard,nonsmoker,endow\n"
	if err := os.WriteFile(inforce, append(src, matured...), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(dir, "projection.yaml")
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n  - name: endowment\n    product: endowment\n    inforce: " + inforce +
		"\n    inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_standard.yaml") + "\n    assumptions: " + filepath.Join(td, "liability_assumptions_endowment.yaml") + "\n"
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: filepath.Join(dir, "out"), Workers: 2, Batch: 2}
	if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "E20_MATURED") {
		t.Fatalf("without reject_rows: %v, want the matured record's error", err)
	}
	o.RejectRows, o.Out = true, filepath.Join(dir, "out_rejected")
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(o.Out, "endowment", "rejected_records.csv"))
	if len(rows) != 2 || !strings.Contains(strings.Join(rows[1], ","), "E20_MATURED") || !strings.Contains(strings.Join(rows[1], ","), "ended") {
		t.Fatalf("rejected_records.csv = %v", rows)
	}
}
