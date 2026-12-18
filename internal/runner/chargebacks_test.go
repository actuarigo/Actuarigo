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

// writeChargebackProjection writes a projection YAML with the FDA
// chargeback test line and, beside it, the FDA line without chargebacks
// (with only, the one line named).
func writeChargebackProjection(t *testing.T, only string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	lines := map[string]string{
		"fda_cb": "  - {name: fda_cb, product: fda, inforce: " + filepath.Join(td, "modelpoints_fda_chargebacks.csv") + ", inforce_layout: " +
			filepath.Join(td, "inforce/actuarigo_fda_chargebacks.yaml") + ", assumptions: " + filepath.Join(td, "chargebacks_fda.yaml") + "}\n",
		"fda": "  - {name: fda, product: fda, inforce: " + filepath.Join(td, "modelpoints_fda.csv") + ", inforce_layout: " +
			filepath.Join(td, "inforce/actuarigo_fda.yaml") + ", assumptions: " + filepath.Join(td, "liability_assumptions_fda.yaml") + "}\n",
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"
	for _, name := range []string{"fda_cb", "fda"} {
		if only == "" || only == name {
			body += lines[name]
		}
	}
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

func runChargebacks(t *testing.T, projection string) string {
	t.Helper()
	out := t.TempDir()
	o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, projection)), Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml",
		Financials: "../../testdata/financials.yaml", Out: out, Detail: "all", PolicySummary: true}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return out
}

// A run with a chargeback line has the chargeback columns in every file,
// last; a run without one has none.
func TestRunChargebackLines(t *testing.T) {
	with := runChargebacks(t, writeChargebackProjection(t, ""))
	without := runChargebacks(t, writeChargebackProjection(t, "fda"))
	for _, c := range []struct {
		file string
		cols []string
	}{
		{"fda_cb/aggregate_cashflows.csv", []string{"commission_chargebacks", "commissions_net"}},
		{"fda_cb/aggregate_summary.csv", []string{"pv_commission_chargebacks", "pv_commissions_net"}},
		{"fda_cb/policy_summary.csv", []string{"pv_commission_chargebacks", "pv_commissions_net"}},
		{"fda_cb/SP7_F55_B_cashflows.csv", []string{"commission_chargebacks", "chargeback_rate_death", "chargeback_rate_lapse", "commission_base_per_policy"}},
		{"income_statement_monthly.csv", []string{"commission_chargebacks"}},
		{"income_statement_annual.csv", []string{"commission_chargebacks"}},
	} {
		// The items' columns come last.
		head := withoutItems(readCSV(t, filepath.Join(with, c.file))[0])
		if strings.HasSuffix(c.file, "aggregate_summary.csv") { // the scenario files' and format version columns come last
			head = head[:len(head)-3]
		}
		if !slices.Equal(head[len(head)-len(c.cols):], c.cols) {
			t.Errorf("%s: header ends %v, want %v", c.file, head[len(head)-len(c.cols):], c.cols)
		}
		if f := strings.Replace(c.file, "fda_cb/", "fda/", 1); !strings.Contains(f, "SP7_F55_B") {
			for _, col := range readCSV(t, filepath.Join(without, f))[0] {
				if strings.Contains(col, "chargeback") || strings.HasSuffix(col, "commissions_net") {
					t.Errorf("%s without chargebacks has column %s", f, col)
				}
			}
		}
	}
	// Each line's own files: the line without chargebacks has none, even in
	// a run with them.
	for _, col := range readCSV(t, filepath.Join(with, "fda/aggregate_summary.csv"))[0] {
		if strings.Contains(col, "chargeback") {
			t.Errorf("fda beside fda_cb: aggregate_summary.csv has %s", col)
		}
	}
	// The statements carry them.
	sum := 0.0
	for _, r := range readCSV(t, filepath.Join(with, "income_statement_monthly.csv"))[1:] {
		if r[0] == "fda_cb" {
			x, _ := strconv.ParseFloat(r[len(r)-1], 64)
			sum += x
		}
	}
	if sum <= 0 {
		t.Fatalf("no chargebacks in the statements (%v)", sum)
	}
}

// A payout annuity line with a lapse chargeback is refused when it loads.
func TestSPIAChargebackLapseRefused(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	basis := filepath.Join(dir, "spia_cb.yaml")
	os.WriteFile(basis, []byte("extends: "+filepath.Join(td, "liability_assumptions_spia.yaml")+
		"\ncommissions:\n  chargebacks:\n    death_by_policy_year: [1]\n    lapse_by_policy_year: [0.5]\n"), 0o644)
	p := filepath.Join(dir, "projection.yaml")
	os.WriteFile(p, []byte("valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: spia, product: spia, inforce: "+filepath.Join(td, "modelpoints_spia.csv")+", inforce_layout: "+
		filepath.Join(td, "inforce/actuarigo_spia.yaml")+", assumptions: "+basis+"}\n"), 0o644)
	o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, p)), Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml",
		Financials: "../../testdata/financials.yaml", Out: t.TempDir()}
	err = Check(o)
	if err == nil {
		err = Run(context.Background(), o)
	}
	if err == nil || !strings.Contains(err.Error(), "has no lapses") {
		t.Fatalf("an SPIA lapse chargeback: %v", err)
	}
}
