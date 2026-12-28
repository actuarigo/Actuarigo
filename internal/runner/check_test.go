package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Check sets a single-scenario line up as Run does: a crediting earned_rate
// with no financials fails Check with Run's message, not only Run.
func TestCheckEarnedNeedsFinancials(t *testing.T) {
	raw, _ := os.ReadFile("../../testdata/liability_assumptions_fda.yaml")
	start, end := strings.Index(string(raw), "  crediting:"), strings.Index(string(raw), "  contract:")
	path := writeFDABasis(t, raw, start, end, "  crediting: {guarantee_months: 12, stub: {rate: 0.04}, renewal: {earned_rate: portfolio}, floor: 0.01}\n")
	o := Options{Projection: writeProjection(t, "fda", path), Nonforfeiture: "none", Financials: "none"}
	runErr := Run(context.Background(), o)
	if runErr == nil {
		t.Fatal("Run passed")
	}
	if !strings.Contains(runErr.Error(), "a product's crediting follows the portfolio's earned rate") {
		t.Fatalf("Run: %v", runErr)
	}
	if err := Check(o); err == nil || err.Error() != runErr.Error() {
		t.Errorf("Check: %v, want Run's %v", err, runErr)
	}
}

// Check fails on a treaty error the engine finds (a treaty taking effect on
// the valuation date but recaptured before it), as Run does. A recapture
// date before the valuation date alone is no longer one (ACT-175).
func TestCheckTreatyEngineError(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	treaty := strings.Replace(mustReadFile(t, td+"/reinsurance_preneed.yaml"), "    recapture_after_policy_year: 10",
		"    recapture_date: 2020-01-31\n    effective: valuation_date", 1)
	treaty = strings.ReplaceAll(treaty, "table: yrt_rates_made_up.csv", "table: "+td+"/yrt_rates_made_up.csv")
	tp := filepath.Join(dir, "treaty.yaml")
	if err := os.WriteFile(tp, []byte(treaty), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := `valuation_date: 2026-01-31
horizon_years: 30
time_step: monthly
lines_of_business:
  - name: preneed
    product: preneed
    inforce: ` + td + `/modelpoints.csv
    inforce_layout: ` + td + `/inforce/actuarigo_standard.yaml
    assumptions: ` + td + `/liability_assumptions.yaml
    reserve_method: pv_cash_flows
    reinsurance: ` + tp + `
`
	pp := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(pp, []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: pp, Nonforfeiture: "none", Financials: "none"}
	err := Check(o)
	if err == nil || !strings.Contains(err.Error(), "takes effect on the valuation date 2026-01-31, but its recapture date 2020-01-31 is not after it") {
		t.Errorf("Check: %v", err)
	}
}
