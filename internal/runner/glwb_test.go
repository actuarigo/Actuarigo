package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// writeGLWBProjection writes a projection YAML with the GLWB test lines (an
// FIA on account value reserves, an FDA on PV of cash flows, coinsured 50%)
// and the plain FDA line beside them.
func writeGLWBProjection(t *testing.T) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "projection.yaml")
	os.WriteFile(filepath.Join(dir, "reserves_av.yaml"), []byte("method: account_value\n"), 0o644)
	line := func(name, product, mps, layout, basis, reserves, treaty string) string {
		s := "  - name: " + name + "\n    product: " + product + "\n    inforce: " + filepath.Join(td, mps) +
			"\n    inforce_layout: " + filepath.Join(td, "inforce", layout) + "\n    assumptions: " + filepath.Join(td, basis) +
			"\n    reserves: " + reserves + "\n"
		if treaty != "" {
			s += "    reinsurance: " + filepath.Join(td, treaty) + "\n"
		}
		return s
	}
	pv := filepath.Join(td, "reserves", "reserves.yaml")
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		line("fia_glwb", "fia", "modelpoints_fia_glwb.csv", "actuarigo_fia_glwb.yaml", "fia_glwb.yaml", "reserves_av.yaml", "") +
		line("fda_glwb", "fda", "modelpoints_fda_glwb.csv", "actuarigo_fda_glwb.yaml", "fda_glwb.yaml", pv, "reinsurance_fda_glwb.yaml") +
		line("fda", "fda", "modelpoints_fda.csv", "actuarigo_fda.yaml", "liability_assumptions_fda.yaml", pv, "")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The GLWB lines run end to end with reserves, reinsurance and statements:
// their files have the GLWB columns, the aggregates add up the policies',
// the payments are annuity payments (half of them ceded), and a line
// without a rider has none of the columns.
func TestRunGLWBLines(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeGLWBProjection(t), Reserves: "none", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: out, Detail: "all"}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	num := func(s string) float64 {
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, line := range []string{"fia_glwb", "fda_glwb"} {
		agg := readCSV(t, filepath.Join(out, line, "aggregate_cashflows.csv"))
		cols := map[string]int{}
		for _, c := range []string{"group", "glwb_withdrawals", "glwb_fees", "glwb_payments", "glwb_benefit_base_eom", "glwb_inforce_zero_av", "annuity_payments", "ceded_annuity_payments"} {
			cols[c] = column(t, agg, c)
		}
		ids, err := filepath.Glob(filepath.Join(out, line, "*_cashflows.csv"))
		if err != nil {
			t.Fatal(err)
		}
		pays := map[int]float64{}
		for _, path := range ids {
			if b := filepath.Base(path); b == "aggregate_cashflows.csv" || b == "reinsurance_cashflows.csv" {
				continue
			}
			d := readCSV(t, path)
			for _, c := range []string{"glwb_benefit_base", "glwb_guaranteed_amount", "glwb_withdrawals", "glwb_fee", "glwb_payments", "glwb_utilisation", "glwb_moneyness"} {
				column(t, d, c)
			}
			pc := column(t, d, "glwb_payments")
			for m, r := range d[1:] {
				pays[m] += num(r[pc])
			}
		}
		paid, ceded := 0.0, 0.0
		m := 0
		for _, r := range agg[1:] {
			if r[cols["group"]] != "ALL" {
				continue
			}
			if p := num(r[cols["glwb_payments"]]); abs(p-pays[m]) > 1e-4 || abs(num(r[cols["annuity_payments"]])-p) > 1e-6 {
				t.Fatalf("%s month %d: glwb payments %v, annuity payments %v, the policies' %v", line, m+1, p, r[cols["annuity_payments"]], pays[m])
			}
			paid += num(r[cols["glwb_payments"]])
			ceded += num(r[cols["ceded_annuity_payments"]])
			m++
		}
		if paid <= 0 {
			t.Fatalf("%s: no GLWB payments", line)
		}
		if want := map[string]float64{"fia_glwb": 0, "fda_glwb": 0.5}[line] * paid; abs(ceded-want) > 1e-6*paid {
			t.Fatalf("%s: ceded annuity payments %v, want %v", line, ceded, want)
		}
		sum := readCSV(t, filepath.Join(out, line, "aggregate_summary.csv"))
		column(t, sum, "pv_glwb_payments")
	}
	for _, f := range []string{"aggregate_cashflows.csv", "aggregate_summary.csv", "SP7_M60_A_cashflows.csv"} {
		rows := readCSV(t, filepath.Join(out, "fda", f))
		if slices.ContainsFunc(rows[0], func(c string) bool { return len(c) > 5 && c[:5] == "glwb_" || c == "pv_glwb_payments" }) {
			t.Fatalf("fda/%s has GLWB columns: %v", f, rows[0])
		}
	}
}

// A record withdrawing under a GLWB without its minimum cash value goes to
// rejected_records.csv under reject_rows, and the run log warns of records
// whose minimum cash value at the valuation date is above 1.5 × their
// account value.
func TestGLWBMinimumChecks(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join(td, "modelpoints_fda_glwb.csv"))
	if err != nil {
		t.Fatal(err)
	}
	// STARTED_F70 without its minimum; EXHAUST_M78's 30,000 on 12,000.
	s := strings.NewReplacer(",92600.00,70500.00,", ",92600.00,,", ",12000.00,9800.00,", ",12000.00,30000.00,").Replace(string(data))
	mps := filepath.Join(dir, "mps.csv")
	os.WriteFile(mps, []byte(s), 0o644)
	p := filepath.Join(dir, "projection.yaml")
	os.WriteFile(p, []byte("valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+
		"  - name: fda_glwb\n    product: fda\n    inforce: "+mps+"\n    inforce_layout: "+filepath.Join(td, "inforce", "actuarigo_fda_glwb.yaml")+
		"\n    assumptions: "+filepath.Join(td, "fda_glwb.yaml")+"\n"), 0o644)
	out := t.TempDir()
	var log bytes.Buffer
	o := Options{Projection: p, Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: out, RejectRows: true, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rej := readCSV(t, filepath.Join(out, "fda_glwb", "rejected_records.csv"))
	if len(rej) != 2 || !strings.Contains(strings.Join(rej[1], ","), "STARTED_F70: minimum_cash_value is required when glwb_withdrawals_started is Y") {
		t.Fatalf("rejected records %v", rej)
	}
	if want := "warning     1 records (15 policies) have a minimum cash value at the valuation date above 1.5 × their account value: 450000.00 in total on an account value of 180000.00"; !strings.Contains(log.String(), want) {
		t.Fatalf("log has no %q:\n%s", want, log.String())
	}
}
